// Package sanitize neutralizes control characters in text that comes from
// untrusted sources (hub metadata, charts, registries, bundles) before it
// reaches a terminal, where escape sequences could rewrite what the user sees.
package sanitize

import (
	"strings"
	"unicode"
)

// Line returns s as a single printable line: every control or bidirectional
// override character, newlines and tabs included, becomes a space.
func Line(s string) string {
	return strings.Map(func(r rune) rune {
		if unsafeRune(r) {
			return ' '
		}
		return r
	}, s)
}

// Text is Line for multi-line output: newlines and tabs are kept.
func Text(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unsafeRune(r) {
			return ' '
		}
		return r
	}, s)
}

// HasControl reports whether s holds a character Line would replace.
func HasControl(s string) bool {
	return strings.IndexFunc(s, unsafeRune) >= 0
}

// Error wraps err so that its message is printable. errors.Is and errors.As
// still reach err.
func Error(err error) error {
	if err == nil {
		return nil
	}
	return safeError{err}
}

type safeError struct{ err error }

func (e safeError) Error() string { return Text(e.err.Error()) }

func (e safeError) Unwrap() error { return e.err }

func unsafeRune(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
}
