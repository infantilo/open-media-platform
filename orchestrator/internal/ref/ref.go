// Package ref: undurchsichtige Kennung eines Gegenstands bei einem austauschbaren Dienst (z. B. Teilnehmer oder Kanal eines
// Intercoms). Die Plattform wertet sie nicht aus: Ein Dienst darf Zahlen oder Text vergeben. Aus Gründen der Verträglichkeit mit
// gespeicherten Daten und Anbietern, die Zahlen erwarten, liest `Ref` JSON-Zahlen und -Texte und schreibt eine rein dezimale Kennung
// (ohne führende Null) wieder als Zahl, jede andere als Text. Alte Daten bleiben damit lesbar und, solange sie Zahlen waren,
// unverändert.
package ref

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// Ref ist die Kennung als Text.
type Ref string

// numeric: nur Ziffern, nicht leer, ohne führende Null (außer „0“), in int-Bereich.
func numeric(s string) (int, bool) {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// MarshalJSON: Zahl bei rein dezimaler Kennung, sonst Text; leer = leerer Text.
func (r Ref) MarshalJSON() ([]byte, error) {
	if n, ok := numeric(string(r)); ok {
		return []byte(strconv.Itoa(n)), nil
	}
	return json.Marshal(string(r))
}

// UnmarshalJSON liest Zahl oder Text; `null` ergibt die leere Kennung.
func (r *Ref) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case string(b) == "null":
		*r = ""
	case len(b) > 0 && b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*r = Ref(s)
	default:
		var n json.Number
		if err := json.Unmarshal(b, &n); err != nil {
			return fmt.Errorf("Kennung: weder Zahl noch Text")
		}
		if _, err := n.Int64(); err != nil {
			return fmt.Errorf("Kennung: nur ganze Zahlen")
		}
		*r = Ref(n.String())
	}
	return nil
}

// Int: die Kennung als Zahl, wenn sie eine ist.
func (r Ref) Int() (int, bool) { return numeric(string(r)) }

// FromInt wandelt eine Zahl in eine Kennung (0 = leer).
func FromInt(n int) Ref {
	if n == 0 {
		return ""
	}
	return Ref(strconv.Itoa(n))
}

// FromInts wandelt eine Liste.
func FromInts(ns []int) []Ref {
	if ns == nil {
		return nil
	}
	out := make([]Ref, len(ns))
	for i, n := range ns {
		out[i] = Ref(strconv.Itoa(n))
	}
	return out
}
