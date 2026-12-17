package launcher

import "testing"

// Das Feld `provides` des mitgelieferten Katalogs wird gelesen; Einträge ohne das Feld bleiben unverändert gültig.
func TestLoadCatalogProvides(t *testing.T) {
	entries, err := LoadCatalog("../../../deploy/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"omp-normalizer": "normalizer", "omp-avdelay": "avdelay", "omp-audio-split": "splitter", "omp-audio-matrix": "matrix"}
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
