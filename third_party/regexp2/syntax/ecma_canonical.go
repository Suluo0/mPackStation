package syntax

import "unicode"

// ECMACanonical implements the non-unicode Canonicalize operation on one
// UTF-16 code unit. Full uppercase expansions retain the original unit; Go's
// simple uppercase table already retains those characters. Non-ASCII units
// cannot be canonicalized to ASCII without the JavaScript u flag.
func ECMACanonical(ch rune) rune {
	upper := unicode.ToUpper(ch)
	if ch >= 128 && upper < 128 {
		return ch
	}
	return upper
}
