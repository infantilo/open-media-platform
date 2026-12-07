package podmanrun

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Der Puffer je Fluss landet als MXL-Domänenoption (Nanosekunden) in options.json; fremde Schlüssel bleiben erhalten.
func TestWriteDomainOptions(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "options.json"), []byte(`{"andere": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteDomainOptions(dir, 120); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, "options.json"))
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["urn:x-mxl:option:history_duration/v1.0"] != 120e6 || got["andere"] != 1.0 {
		t.Errorf("%s", b)
	}
	st1, _ := os.Stat(filepath.Join(dir, "options.json"))
	if err := WriteDomainOptions(dir, 120); err != nil { // unverändert: nicht neu schreiben
		t.Fatal(err)
	}
	st2, _ := os.Stat(filepath.Join(dir, "options.json"))
	if !st1.ModTime().Equal(st2.ModTime()) {
		t.Error("ohne Änderung neu geschrieben")
	}
}

func TestApplyDomainEnvWritesHistory(t *testing.T) {
	base := t.TempDir()
	t.Setenv("OMP_MXL_DOMAIN", filepath.Join(base, "omp-mxl"))
	m := map[string]string{DomainNameKey: "studio", HistoryKey: "300"}
	ApplyDomainEnv(m)
	b, err := os.ReadFile(filepath.Join(base, "omp-mxl-studio", "options.json"))
	if err != nil || len(b) == 0 {
		t.Fatalf("options.json fehlt: %v", err)
	}
	// Standarddomain ohne Namen
	m2 := map[string]string{HistoryKey: "300"}
	ApplyDomainEnv(m2)
	if _, err := os.Stat(filepath.Join(base, "omp-mxl", "options.json")); err != nil {
		t.Errorf("Standarddomain: %v", err)
	}
}
