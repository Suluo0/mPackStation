package catalogtext

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/dlclark/regexp2/v2"
	"github.com/dlclark/regexp2/v2/syntax"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// RegexVersion identifies the host's ECMAScript, non-unicode, ignore-case rule.
// This is an execution contract, not a persisted projection or parser version.
const RegexVersion = "ecmascript-regexp2-2.8.4-mps1-xtext-0.43.0"

// NormalizeRegexQuery mirrors JavaScript trim().toLowerCase(), including the
// dotted-I expansion and contextual sigma. Each call owns its stateful caser.
func NormalizeRegexQuery(value string) string {
	value = strings.TrimFunc(value, func(ch rune) bool {
		return ch == 0xfeff || (ch != 0x85 && unicode.IsSpace(ch))
	})
	return cases.Lower(language.Und).String(value)
}

// Regex owns one query's compiled matcher. Invalid expressions match nothing,
// as the existing frontend does; execution limits return errors, never false.
type Regex struct {
	pattern *regexp2.Regexp
	literal string
}

// CompileRegex accepts an already-normalized expression without the / prefix.
// It uses UTF-16 code units, matching new RegExp(pattern, 'i') without a u flag.
func CompileRegex(expression string) *Regex {
	r := &Regex{}
	if !javascriptGroups(expression) {
		return r
	}
	expression = regexUTF16Pattern(expression)
	pattern, err := regexp2.Compile(expression, regexp2.ECMAScript|regexp2.IgnoreCase, regexp2.OptionMaxBacktrackingStackSize(8192), regexp2.OptionMaxCachedRuneBufferLength(2048))
	if err != nil {
		return r
	}
	pattern.MatchTimeout = 10 * time.Millisecond
	r.pattern = pattern
	if tree, err := syntax.Parse(expression, syntax.ParseOptions{RegexOptions: syntax.ECMAScript}); err == nil {
		r.literal = regexRequiredLiteral(tree.Root)
	}
	return r
}

// Valid reports syntactic validity only, not whether an expression will match.
func (r *Regex) Valid() bool { return r.pattern != nil }

// RequiredLiteral is a proven, case-normalized ASCII substring of every match.
// It is only a candidate filter; the full expression must still be evaluated.
func (r *Regex) RequiredLiteral() string { return r.literal }

// Match receives original labels; normalized/trimmed index terms are not text.
func (r *Regex) Match(value string) (bool, error) {
	if r.pattern == nil {
		return false, nil
	}
	units := utf16.Encode([]rune(value))
	runes := make([]rune, len(units))
	for i, unit := range units {
		runes[i] = rune(unit)
	}
	match, err := r.pattern.FindRunesMatch(runes)
	return match != nil, err
}

// regexp2 also supports .NET group constructs. Reject those rather than turn
// expressions which JavaScript rejects into successful matches.
func javascriptGroups(expression string) bool {
	escaped, inClass := false, false
	for i, ch := range expression {
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '[' && !inClass {
			inClass = true
			continue
		}
		if ch == ']' && inClass {
			inClass = false
			continue
		}
		if !inClass && ch == '(' && i+1 < len(expression) && expression[i+1] == '?' {
			if i+2 >= len(expression) {
				return false
			}
			if !strings.ContainsRune(":=!<", rune(expression[i+2])) {
				// ECMAScript scoped modifiers allow only i/m/s, at most once
				// across the enable/disable lists, and require a colon.
				seen, dash, found := map[byte]bool{}, false, false
				for j := i + 2; j < len(expression); j++ {
					flag := expression[j]
					if flag == ':' {
						found = len(seen) > 0
						break
					}
					if flag == '-' && !dash {
						dash = true
						continue
					}
					if !strings.ContainsRune("ims", rune(flag)) || seen[flag] {
						return false
					}
					seen[flag] = true
				}
				if !found {
					return false
				}
			}
		}
	}
	return true
}

func regexUTF16Pattern(expression string) string {
	var out strings.Builder
	for _, ch := range expression {
		if ch <= 0xffff {
			out.WriteRune(ch)
			continue
		}
		// A non-unicode identity escape before an actual supplementary character
		// escapes its first code unit. Keep the resulting surrogate pair literal.
		prefix := out.String()
		backslashes := 0
		for i := len(prefix) - 1; i >= 0 && prefix[i] == '\\'; i-- {
			backslashes++
		}
		if backslashes%2 == 1 {
			out.Reset()
			out.WriteString(prefix[:len(prefix)-1])
		}
		high, low := utf16.EncodeRune(ch)
		fmt.Fprintf(&out, "\\u%04x\\u%04x", high, low)
	}
	return regexIdentityAnchors(out.String())
}

// Upstream intentionally keeps .NET anchors even in its ECMAScript mode.
// JavaScript without u treats these escapes as literal letters. Recode only
// unescaped backslash-letter pairs, preserving escaped backslashes and classes.
func regexIdentityAnchors(expression string) string {
	var out strings.Builder
	for i := 0; i < len(expression); i++ {
		if expression[i] == '\\' && i+1 < len(expression) {
			i++
			if strings.ContainsRune("AGZz", rune(expression[i])) {
				fmt.Fprintf(&out, "\\u%04x", expression[i])
			} else {
				out.WriteByte('\\')
				out.WriteByte(expression[i])
			}
		} else {
			out.WriteByte(expression[i])
		}
	}
	return out.String()
}

// Use only mandatory consuming nodes. Optional/alternative/assertion nodes
// yield no constraint; guessing their literals could exclude valid matches.
func regexRequiredLiteral(n *syntax.RegexNode) string {
	if n == nil {
		return ""
	}
	longest := func(nodes []*syntax.RegexNode) string {
		best := ""
		for _, child := range nodes {
			if text := regexRequiredLiteral(child); len(text) > len(best) {
				best = text
			}
		}
		return best
	}
	switch n.T {
	case syntax.NtMulti:
		// ASCII non-whitespace runs survive index trimming and case normalization.
		best, run := "", ""
		for _, ch := range n.Str {
			if ch > 32 && ch < 127 {
				run += string(ch)
				if len(run) > len(best) {
					best = run
				}
			} else {
				run = ""
			}
		}
		if len(best) >= 3 {
			return strings.ToLower(best)
		}
	case syntax.NtConcatenate, syntax.NtCapture, syntax.NtGroup:
		return longest(n.Children)
	case syntax.NtLoop, syntax.NtLazyloop:
		if n.M > 0 {
			return longest(n.Children)
		}
	}
	return ""
}
