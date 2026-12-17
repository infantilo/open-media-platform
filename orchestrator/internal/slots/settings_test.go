package slots

import "testing"

func fields() []Field {
	return []Field{
		{Key: "n", Type: "integer", Min: Num(5), Max: Num(10), Default: 7.0},
		{Key: "b", Type: "boolean", Default: true},
		{Key: "m", Type: "string", Enum: []string{"a", "b"}},
	}
}

func TestValidateFeldgenau(t *testing.T) {
	if e := Validate(fields(), map[string]any{"n": 6.0, "b": false, "m": "a", "x-herst": map[string]any{"q": 1.0}}); len(e) != 0 {
		t.Fatal(e)
	}
	e := Validate(fields(), map[string]any{"n": 4.0, "b": "ja", "m": "c", "zzz": 1.0})
	for _, k := range []string{"n", "b", "m", "zzz"} {
		if e[k] == "" {
			t.Errorf("Fehler für %q fehlt: %v", k, e)
		}
	}
	if e := Validate(fields(), map[string]any{"n": 7.5}); e["n"] == "" {
		t.Error("keine ganze Zahl")
	}
	if e := Validate(fields(), map[string]any{"n": 11.0}); e["n"] == "" {
		t.Error("über dem Höchstwert")
	}
}

func TestMergeVorgaben(t *testing.T) {
	m := Merge(fields(), map[string]any{"n": 9.0})
	if m["n"] != 9.0 || m["b"] != true {
		t.Fatal(m)
	}
	if _, ok := m["m"]; ok {
		t.Fatal("kein Standard für m")
	}
}
