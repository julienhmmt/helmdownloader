package sanitize

import (
	"errors"
	"testing"
)

func TestSanitize(t *testing.T) {
	const hostile = "a\x1b]0;x\x07b\r\n\tc\u202ed é"
	if got, want := Line(hostile), "a ]0;x b   c d é"; got != want {
		t.Errorf("Line = %q, want %q", got, want)
	}
	if got, want := Text(hostile), "a ]0;x b \n\tc d é"; got != want {
		t.Errorf("Text = %q, want %q", got, want)
	}
	if !HasControl(hostile) || HasControl("nginx:1.27") {
		t.Error("HasControl mismatch")
	}
}

func TestError(t *testing.T) {
	base := errors.New("bad\x1b[2J")
	err := Error(base)
	if err.Error() != "bad [2J" || !errors.Is(err, base) {
		t.Errorf("Error = %q", err)
	}
	if Error(nil) != nil {
		t.Error("Error(nil) != nil")
	}
}
