package httpapi

import (
	"bytes"
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/apidoc"
)

var updateAPIDoc = flag.Bool("update-api", false, "docs/api/openapi.json neu schreiben")

const apiDocFile = "../../../docs/api/openapi.json"

// Kap. 154: die Beschreibung entspricht dem Code; unverträgliche Änderungen lassen sich nicht einfach übernehmen.
func TestStableAPIDescription(t *testing.T) {
	got, err := apidoc.Document("OpenMediaPlatform (stabile Routen)", "1", StableOps())
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(apiDocFile)
	if err != nil && !(*updateAPIDoc && os.IsNotExist(err)) {
		t.Fatal(err)
	}
	if old != nil {
		breaking, err := apidoc.Breaking(old, got)
		if err != nil {
			t.Fatal(err)
		}
		if len(breaking) > 0 {
			t.Fatalf("unverträgliche Änderung an stabilen Routen (Zusage, docs/api/README.md):\n%s", strings.Join(breaking, "\n"))
		}
	}
	if *updateAPIDoc {
		if err := os.WriteFile(apiDocFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if !bytes.Equal(old, got) {
		t.Fatal("docs/api/openapi.json ist veraltet: go test ./internal/httpapi -run StableAPI -update-api")
	}
}
