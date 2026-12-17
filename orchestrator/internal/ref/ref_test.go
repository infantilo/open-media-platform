package ref

import (
	"encoding/json"
	"testing"
)

func TestRoundtripZahlUndText(t *testing.T) {
	type doc struct {
		A Ref   `json:"a"`
		B Ref   `json:"b,omitempty"`
		L []Ref `json:"l"`
	}
	in := `{"a":3,"b":"party-7","l":[1,"x2",0,"007"]}`
	var d doc
	if err := json.Unmarshal([]byte(in), &d); err != nil {
		t.Fatal(err)
	}
	if d.A != "3" || d.B != "party-7" || len(d.L) != 4 || d.L[1] != "x2" || d.L[3] != "007" {
		t.Fatalf("%+v", d)
	}
	out, _ := json.Marshal(d)
	if string(out) != `{"a":3,"b":"party-7","l":[1,"x2",0,"007"]}` {
		t.Fatalf("Ausgabe %s", out)
	}
}

func TestAlteZahlenBleibenZahlen(t *testing.T) {
	var r Ref
	if err := json.Unmarshal([]byte(`12`), &r); err != nil || r != "12" {
		t.Fatalf("%v %q", err, r)
	}
	b, _ := json.Marshal(r)
	if string(b) != "12" {
		t.Fatalf("%s", b)
	}
	if n, ok := r.Int(); !ok || n != 12 {
		t.Fatal("Int")
	}
	if _, ok := Ref("a1").Int(); ok {
		t.Fatal("Text ist keine Zahl")
	}
}

func TestFehlerfaelleUndNull(t *testing.T) {
	var r Ref = "x"
	if err := json.Unmarshal([]byte(`null`), &r); err != nil || r != "" {
		t.Fatalf("null: %v %q", err, r)
	}
	for _, bad := range []string{`1.5`, `true`, `{"a":1}`, `[1]`} {
		if err := json.Unmarshal([]byte(bad), &r); err == nil {
			t.Errorf("%s müsste abgelehnt werden", bad)
		}
	}
	if FromInt(0) != "" || FromInt(5) != "5" {
		t.Fatal("FromInt")
	}
}
