// Package term makes untrusted text safe to print and reads answers from the user.
package term

import (
	"fmt"
	"strings"
	"unicode"
)

// Clean escapes characters that could move the cursor, recolour or reorder terminal output.
func Clean(s string) string {
	if strings.IndexFunc(s, unsafeRune) < 0 {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case !unsafeRune(r):
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

// CleanJSON escapes the same characters inside marshalled JSON, where they only occur in strings.
func CleanJSON(b []byte) []byte {
	var out strings.Builder
	for _, r := range string(b) {
		if r != '\n' && unsafeRune(r) {
			fmt.Fprintf(&out, `\u%04x`, r)
		} else {
			out.WriteRune(r)
		}
	}
	return []byte(out.String())
}

func unsafeRune(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || unicode.Is(unicode.Bidi_Control, r)
}
