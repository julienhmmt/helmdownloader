package bundle

import "testing"

func TestSafeEntryName(t *testing.T) {
	for name, want := range map[string]bool{
		"load.sh":        true,
		"images/a.tar":   true,
		"../x":           false,
		"images/../../x": false,
		"/etc/passwd":    false,
		"./load.sh":      false,
		"images/":        false,
		"":               false,
	} {
		if got := safeEntryName(name); got != want {
			t.Errorf("safeEntryName(%q) = %v, want %v", name, got, want)
		}
	}
}
