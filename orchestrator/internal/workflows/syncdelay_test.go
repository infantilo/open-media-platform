package workflows

import "testing"

func TestSyncEnv(t *testing.T) {
	def := Definition{Settings: Settings{SyncOutputMs: 120}}
	if env := syncEnv(def, "omp-recorder"); env != nil {
		t.Fatalf("ohne syncDelayMs keine Umgebung, got %v", env)
	}
	def.Settings.SyncDelayMs = 80
	if env := syncEnv(def, "omp-video-mixer-me"); env != nil {
		t.Fatalf("Mischer werden per Methode gestellt, got %v", env)
	}
	if env := syncEnv(def, "omp-recorder"); env["OMP_SYNC_ALIGN"] != "1" || env["OMP_SYNC_OUTPUT_MS"] != "120" {
		t.Fatalf("Ausgang: %v", env)
	}
	if env := syncEnv(def, "omp-failover"); env["OMP_SYNC_ALIGN"] != "1" || env["OMP_SYNC_OUTPUT_MS"] != "" {
		t.Fatalf("Mitte der Kette ohne Untergrenze: %v", env)
	}
}

func TestValidateSync(t *testing.T) {
	for _, s := range []Settings{{}, {SyncDelayMs: 80, SyncDelayFixed: true, SyncOutputMs: 100}} {
		if err := validateSync(s); err != nil {
			t.Fatalf("%+v: %v", s, err)
		}
	}
	for _, s := range []Settings{{SyncDelayMs: 10}, {SyncDelayMs: 900}, {SyncDelayFixed: true}, {SyncOutputMs: 100}} {
		if validateSync(s) == nil {
			t.Fatalf("%+v muss abgelehnt werden", s)
		}
	}
}
