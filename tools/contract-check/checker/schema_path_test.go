package checker

import (
	"os"
	"path/filepath"
	"testing"
)

// Ein installiertes Programm findet die Schemas über seine Installation, nicht über den Pfad des Build-Rechners.
func TestFirstDocFindsInstalledFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "docs", "x.json")
	if err := os.WriteFile(want, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	roots := appendWithParents([]string{"/work/src"}, filepath.Join(root, "bin"))
	if got := firstDoc(roots, "x.json"); got != want {
		t.Fatalf("firstDoc = %q, want %q", got, want)
	}
}

func TestDefaultSchemaPathsExist(t *testing.T) {
	for _, p := range []string{DefaultSchemaPath(), DefaultMxlSenderTransportSchemaPath(), DefaultMxlReceiverTransportSchemaPath()} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
}
