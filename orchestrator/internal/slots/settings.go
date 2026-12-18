package slots

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
)

// Einstellungs-Kern eines Platzes (Dienstvertrag Teil 3). Das Schema ist eine Teilmenge von JSON Schema (Draft 2020-12:
// `type` integer|number|boolean|string, `minimum`, `maximum`, `enum`, `default`, `additionalProperties:false`), gebaut ohne
// zusätzliche Bibliothek, weil die Plattform nur diese wenigen Felder prüft. Felder jenseits des Kerns gehören dem Anbieter
// (Präfix `x-<anbieter>`) und werden von ihm geprüft.

// Field: ein Feld des Kerns.
type Field struct {
	Key     string            `json:"key"`
	Type    string            `json:"type"` // integer | number | boolean | string
	Label   map[string]string `json:"label"`
	Min     *float64          `json:"minimum,omitempty"`
	Max     *float64          `json:"maximum,omitempty"`
	Enum    []string          `json:"enum,omitempty"`
	Default any               `json:"default,omitempty"`
	// Format "uri": absolute http(s)-Adresse ohne Zugangsdaten (leer erlaubt = nicht eingerichtet).
	Format string `json:"format,omitempty"`
	// Secret: Geheimnis (z. B. Token). Wird verschlüsselt getrennt gespeichert, nur geschrieben und nie ausgeliefert; die Plattform
	// meldet nur, ob es gesetzt ist. Nur für Type "string".
	Secret bool `json:"secret,omitempty"`
}

// Num hilft beim Schreiben der Definitionen.
func Num(v float64) *float64 { return &v }

// Defaults: die Vorgabewerte aller Felder.
func Defaults(fields []Field) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		if f.Default != nil {
			out[f.Key] = f.Default
		}
	}
	return out
}

// Merge: Vorgaben, darüber die gespeicherten Werte.
func Merge(fields []Field, stored map[string]any) map[string]any {
	out := Defaults(fields)
	for k, v := range stored {
		out[k] = v
	}
	return out
}

// Validate prüft ein Dokument gegen den Kern und liefert Fehler **je Feld** (leer = in Ordnung). Unbekannte Felder werden
// abgelehnt; ausgenommen sind Felder mit dem Präfix `x-` (Anbieter-Schicht).
func Validate(fields []Field, doc map[string]any) map[string]string {
	errs := map[string]string{}
	known := map[string]Field{}
	for _, f := range fields {
		known[f.Key] = f
	}
	keys := make([]string, 0, len(doc))
	for k := range doc {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := doc[k]
		f, ok := known[k]
		if !ok {
			if len(k) > 2 && k[:2] == "x-" {
				continue
			}
			errs[k] = "unbekanntes Feld"
			continue
		}
		if msg := checkField(f, v); msg != "" {
			errs[k] = msg
		}
	}
	return errs
}

func checkField(f Field, v any) string {
	switch f.Type {
	case "boolean":
		if _, ok := v.(bool); !ok {
			return "muss wahr oder falsch sein"
		}
	case "string":
		s, ok := v.(string)
		if !ok {
			return "muss ein Text sein"
		}
		if len(f.Enum) > 0 {
			for _, e := range f.Enum {
				if e == s {
					return ""
				}
			}
			return fmt.Sprintf("muss eines von %v sein", f.Enum)
		}
		if f.Format == "uri" && s != "" {
			u, err := url.Parse(s)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
				return "muss eine http(s)-Adresse ohne Zugangsdaten sein"
			}
		}
	case "integer", "number":
		var n float64
		switch x := v.(type) {
		case float64:
			n = x
		case json.Number:
			var err error
			if n, err = x.Float64(); err != nil {
				return "muss eine Zahl sein"
			}
		case int:
			n = float64(x)
		default:
			return "muss eine Zahl sein"
		}
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return "muss eine Zahl sein"
		}
		if f.Type == "integer" && n != math.Trunc(n) {
			return "muss eine ganze Zahl sein"
		}
		if f.Min != nil && n < *f.Min {
			return fmt.Sprintf("mindestens %v", *f.Min)
		}
		if f.Max != nil && n > *f.Max {
			return fmt.Sprintf("höchstens %v", *f.Max)
		}
	default:
		return "unbekannter Feldtyp " + f.Type
	}
	return ""
}
