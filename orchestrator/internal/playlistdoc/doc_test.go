package playlistdoc

import (
	"encoding/json"
	"testing"
)

func TestBuiltDocumentPassesCheck(t *testing.T) {
	som, eom := int64(1000), int64(6000)
	b, _ := json.Marshal(Build([]Item{{ID: "a", Label: "Clip", Path: "a.mxf", DurationMs: 5000, AssetID: "x", SomMs: &som, EomMs: &eom}, {ID: "b", Label: "Halt", Kind: "hold"}}))
	if p := Check(b); len(p) != 0 {
		t.Fatal(p)
	}
	for name, raw := range map[string]string{
		"kein JSON": "x", "Format": `{"format":"x","version":1,"items":[]}`, "leer": `{"format":"omp-playlist","version":1,"items":[]}`,
		"doppelt": `{"format":"omp-playlist","version":1,"items":[{"id":"a","meta":{}},{"id":"a","meta":{}}]}`,
	} {
		if len(Check([]byte(raw))) == 0 {
			t.Errorf("%s: angenommen", name)
		}
	}
}
