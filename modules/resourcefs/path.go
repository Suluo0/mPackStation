package resourcefs

import (
	"io/fs"
	"strings"
	"unicode"
)

// ValidatePath accepts portable slash-separated project paths, not OS paths.
// The root itself is permitted only by listing APIs.
func ValidatePath(name string) error {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, `\:*?"<>|`) {
		return ErrPath
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") {
			return ErrPath
		}
		for _, c := range part {
			if unicode.IsControl(c) {
				return ErrPath
			}
		}
		base := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
		runes := []rune(base)
		if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" || base == "CONIN$" || base == "CONOUT$" ||
			(len(runes) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && strings.ContainsRune("123456789¹²³", runes[3])) {
			return ErrPath
		}
		if strings.Contains(part, ".resourcefs-") {
			return ErrPath
		}
	}
	return nil
}

// parentOf reports the directory a project path sits in, or "." for a root-level name.
func parentOf(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[:i]
	}
	return "."
}
