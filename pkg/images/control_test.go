package images

import "testing"

func TestExtractDropsControlCharacters(t *testing.T) {
	got := Extract("image: \"evil.io/a\\e[2J:1\"\n---\nimage: nginx:1.27\n")
	if len(got) != 1 || got[0].Ref != "nginx:1.27" {
		t.Errorf("Extract = %v", got)
	}
}
