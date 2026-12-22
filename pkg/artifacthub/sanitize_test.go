package artifacthub

import "testing"

func TestHubMetadataIsPrintable(t *testing.T) {
	raw := rawPackage{Name: "a\x1b[2J", Description: "b\rc", Repository: rawRepository{DisplayName: "d\x07"}}
	p := raw.toPackage()
	if p.Name != "a [2J" || p.Description != "b c" || p.RepoDisplayName != "d " {
		t.Errorf("toPackage = %+v", p)
	}
	if v := (rawVersion{Version: "1\x1b"}).toVersion(); v.Version != "1 " {
		t.Errorf("toVersion = %+v", v)
	}
}
