package launcher

import "testing"

// Das Feld `provides` des mitgelieferten Katalogs wird gelesen; Einträge ohne das Feld bleiben unverändert gültig.
func TestLoadCatalogProvides(t *testing.T) {
	entries, err := LoadCatalog("../../../deploy/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"omp-normalizer": "normalizer", "omp-avdelay": "avdelay", "omp-audio-split": "splitter", "omp-audio-matrix": "matrix", "omp-scaler": "converter", "omp-normalizer-copy": "normalizer", "omp-audio-delay": "audiodelay", "omp-scope": "monitor", "omp-multiviewer-custom": "multiviewer"}
	got := map[string]string{}
	for _, e := range entries {
		if len(e.Provides) > 0 {
			got[e.Type] = e.Provides[0].Slot
		}
	}
	for typ, slot := range want {
		if got[typ] != slot {
			t.Errorf("%s: provides %q, erwartet %q", typ, got[typ], slot)
		}
	}
	if len(got) != len(want) {
		t.Errorf("unerwartete Einträge mit provides: %v", got)
	}
}

func TestLoadCatalogShellHost(t *testing.T) {
	entries, err := LoadCatalog("../../../deploy/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range entries {
		if e.ShellHost {
			got[e.Type] = true
		}
	}
	for _, typ := range []string{"omp-intercom", "omp-channel-desk", "omp-xy-panel", "omp-audio-monitor"} {
		if !got[typ] {
			t.Errorf("%s ohne shellHost", typ)
		}
	}
}
