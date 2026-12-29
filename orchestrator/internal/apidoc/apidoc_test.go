package apidoc

import (
	"testing"
)

type oldT struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}
type addedT struct {
	Name string `json:"name"`
	N    int    `json:"n"`
	More bool   `json:"more"`
}
type renamedT struct {
	Title string `json:"title"`
	N     int    `json:"n"`
}

// Kap. 154: ergänzen ist erlaubt, umbenennen nicht.
func TestBreaking(t *testing.T) {
	doc := func(v any) []byte {
		// gleiche Komponentennamen erzwingen: anonyme Hülle mit eingebettetem Inhalt
		out, err := Document("t", "1", []Op{{Method: "GET", Path: "/x", ID: "x", Response: v}})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	old := doc(struct{ oldT }{})
	if got, err := Breaking(old, doc(struct{ addedT }{})); err != nil || len(got) != 0 {
		t.Errorf("added field: %v %v", got, err)
	}
	if got, err := Breaking(old, doc(struct{ renamedT }{})); err != nil || len(got) != 1 {
		t.Errorf("renamed field: %v %v", got, err)
	}
}
