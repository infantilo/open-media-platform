package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCatalog(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestLoadCatalogDefaultsRunnerToProcess(t *testing.T) {
	path := writeCatalog(t, `[{"type":"omp-source","label":"Source","command":["true"],"env":{}}]`)

	entries, err := LoadCatalog(path)
	if err != nil {
		t.Fatalf("LoadCatalog() error = %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("len(entries) = %d, want 1", len(entries))
	}
	if entries[0].Runner != "process" {
		t.Errorf("Runner = %q, want %q", entries[0].Runner, "process")
	}
}

func TestLoadCatalogPreservesExplicitRunner(t *testing.T) {
	// "quadlet" statt "podman": seit Kapitel 17 Teil 4 ist "podman" ein
	// echter, validierter Runner (braucht ein Image, s.
	// TestLoadCatalogRejectsPodmanWithoutImage) — dieser Test prüft
	// weiterhin die generische "ein noch unbekannter Runner-String wird
	// unverändert durchgereicht"-Eigenschaft, ARCHITECTURE.md §6.2 nennt
	// Quadlets als mögliches künftiges Runner-Ziel.
	path := writeCatalog(t, `[{"type":"x","label":"X","runner":"quadlet","command":["true"]}]`)

	entries, err := LoadCatalog(path)
	if err != nil {
		t.Fatalf("LoadCatalog() error = %v", err)
	}
	if entries[0].Runner != "quadlet" {
		t.Errorf("Runner = %q, want %q", entries[0].Runner, "quadlet")
	}
}

func TestLoadCatalogRejectsPodmanWithoutImage(t *testing.T) {
	path := writeCatalog(t, `[{"type":"x","label":"X","runner":"podman"}]`)

	if _, err := LoadCatalog(path); err == nil {
		t.Fatal("LoadCatalog() error = nil, want error for podman entry without image")
	}
}

func TestLoadCatalogRejectsMissingType(t *testing.T) {
	path := writeCatalog(t, `[{"label":"X","command":["true"]}]`)

	if _, err := LoadCatalog(path); err == nil {
		t.Fatal("LoadCatalog() error = nil, want error for missing type")
	}
}

func TestLoadCatalogRejectsEmptyCommand(t *testing.T) {
	path := writeCatalog(t, `[{"type":"x","label":"X","command":[]}]`)

	if _, err := LoadCatalog(path); err == nil {
		t.Fatal("LoadCatalog() error = nil, want error for empty command")
	}
}

func TestLoadCatalogResolvesRelativePathCommandsAgainstCatalogDir(t *testing.T) {
	path := writeCatalog(t, `[{"type":"omp-source","label":"Source","command":["../nodes/target/debug/omp-source","--flag"],"env":{}}]`)

	entries, err := LoadCatalog(path)
	if err != nil {
		t.Fatalf("LoadCatalog() error = %v", err)
	}
	want := filepath.Join(filepath.Dir(path), "../nodes/target/debug/omp-source")
	if entries[0].Command[0] != want {
		t.Errorf("Command[0] = %q, want %q", entries[0].Command[0], want)
	}
	if entries[0].Command[1] != "--flag" {
		t.Errorf("Command[1] = %q, want unchanged %q", entries[0].Command[1], "--flag")
	}
}

func TestLoadCatalogLeavesBareCommandsUnchanged(t *testing.T) {
	path := writeCatalog(t, `[{"type":"x","label":"X","command":["true"]}]`)

	entries, err := LoadCatalog(path)
	if err != nil {
		t.Fatalf("LoadCatalog() error = %v", err)
	}
	if entries[0].Command[0] != "true" {
		t.Errorf("Command[0] = %q, want unchanged %q", entries[0].Command[0], "true")
	}
}

func TestLoadCatalogLeavesAbsolutePathCommandsUnchanged(t *testing.T) {
	path := writeCatalog(t, `[{"type":"x","label":"X","command":["/usr/bin/true"]}]`)

	entries, err := LoadCatalog(path)
	if err != nil {
		t.Fatalf("LoadCatalog() error = %v", err)
	}
	if entries[0].Command[0] != "/usr/bin/true" {
		t.Errorf("Command[0] = %q, want unchanged %q", entries[0].Command[0], "/usr/bin/true")
	}
}

func TestLoadCatalogMissingFileReturnsError(t *testing.T) {
	if _, err := LoadCatalog(filepath.Join(t.TempDir(), "does-not-exist.json")); err == nil {
		t.Fatal("LoadCatalog() error = nil, want error for missing file")
	}
}

func TestLoadCatalogInvalidJSONReturnsError(t *testing.T) {
	path := writeCatalog(t, `not json`)
	if _, err := LoadCatalog(path); err == nil {
		t.Fatal("LoadCatalog() error = nil, want error for invalid JSON")
	}
}

func TestCatalogEntryLocalized(t *testing.T) {
	e := CatalogEntry{Type: "x", Label: "Kanal", Description: "Beschreibung", ExpectedResources: "gering",
		I18n: map[string]CatalogText{"en": {Label: "Channel", Description: "Description"}}}
	en := e.Localized("en")
	if en.Label != "Channel" || en.Description != "Description" || en.ExpectedResources != "gering" {
		t.Fatalf("en = %+v (leere Übersetzungsfelder müssen den Grundtext behalten)", en)
	}
	if got := e.Localized("de"); got.Label != "Kanal" {
		t.Fatalf("de = %+v", got)
	}
}

// Die mitgelieferten Katalogeinträge für Fremdfunktionen (mxl-stack) müssen ladbar und fest gepinnt sein.
func TestMxlStackCatalogLoads(t *testing.T) {
	entries, err := LoadCatalog("../../../deploy/mxl-stack/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("leer")
	}
	for _, e := range entries {
		if e.Runner != runnerPodman || !e.HostNetwork || !e.MxlAccess || e.MxlMountPath == "" {
			t.Errorf("%s: Podman-/Host-Netz-/MXL-Felder fehlen", e.Type)
		}
		if i := strings.LastIndex(e.Image, ":"); i < 0 || strings.HasSuffix(e.Image, ":latest") {
			t.Errorf("%s: Image nicht gepinnt: %s", e.Type, e.Image)
		}
	}
}
