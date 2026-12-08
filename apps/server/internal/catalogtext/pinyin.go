// Package catalogtext prepares search projections at publication time. It has
// no MC, database, HTTP, filesystem or task dependencies.
package catalogtext

import (
	"errors"
	"strings"
	"unicode/utf8"

	pinyinpro "github.com/yngpiu/pinyin-pro-go"
)

// PinyinVersion fingerprints the fixed converter used to publish syllables.
const PinyinVersion = "pinyin-pro-go-30549cfd9d96"

// PinyinForm contains the same Han-only full/initial/syllable projections used
// by the existing frontend. Query execution never calls the converter.
type PinyinForm struct {
	Full, Initials string
	Syllables      []string
}

// Pinyin converts a bounded display/translation name during indexing. ASCII,
// punctuation and numbers are removed before conversion, matching the current
// frontend. Unknown Han characters stay in their sequence rather than joining
// unrelated syllables into false mixed matches.
func Pinyin(name string) (PinyinForm, error) {
	var out PinyinForm
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 1024 {
		return out, errors.New("catalog name exceeds pinyin projection budget")
	}
	var han strings.Builder
	for _, r := range name {
		if r >= '\u4e00' && r <= '\u9fff' {
			han.WriteRune(r)
		}
	}
	if han.Len() == 0 {
		return out, nil
	}
	syllables, ok := pinyinpro.Pinyin(han.String(), pinyinpro.Options{Type: "array", ToneType: pinyinpro.ToneTypeNone}).([]string)
	if !ok || len(syllables) != utf8.RuneCountInString(han.String()) {
		return out, errors.New("pinyin converter returned an invalid sequence")
	}
	var initials strings.Builder
	for _, syllable := range syllables {
		if syllable == "" {
			return out, errors.New("pinyin converter returned an empty syllable")
		}
		syllable = strings.ToLower(syllable)
		r, _ := utf8.DecodeRuneInString(syllable)
		initials.WriteRune(r)
		out.Syllables = append(out.Syllables, syllable)
	}
	out.Full, out.Initials = strings.Join(out.Syllables, ""), initials.String()
	return out, nil
}
