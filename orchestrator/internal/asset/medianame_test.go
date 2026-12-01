package asset

import (
	"errors"
	"testing"
)

func TestFindByMediaName(t *testing.T) {
	s := NewStore(testDB(t))
	add := func(title, uri string) string {
		a, err := s.CreateAsset("video", title, "", "t", "")
		if err != nil {
			t.Fatal(err)
		}
		if uri != "" {
			v, err := s.CreateVersion(a.ID, "", "t", "t")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.CreateRepresentation(Representation{AssetVersionID: v.ID, Type: "source", Storage: StorageLocation{Provider: "filesystem", URI: uri}}); err != nil {
				t.Fatal(err)
			}
		}
		return a.ID
	}
	byFile := add("Irgendein Titel", "/media/CLIP_0001.mxf")
	byTitle := add("NURTITEL", "")
	add("x", "/media/CLIPX0001.mxf") // `_` ist kein Platzhalter
	add("DOPPELT", "")
	add("DOPPELT", "")
	for name, want := range map[string]string{"CLIP_0001": byFile, "NURTITEL": byTitle} {
		got, err := s.FindByMediaName(name)
		if err != nil || got != want {
			t.Fatalf("%s: %q %v", name, got, err)
		}
	}
	for _, name := range []string{"DOPPELT", "FEHLT", "", "../x", "%"} {
		if _, err := s.FindByMediaName(name); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%q: %v", name, err)
		}
	}
}
