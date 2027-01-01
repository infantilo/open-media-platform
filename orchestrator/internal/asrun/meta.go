package asrun

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
)

// Asset-Metadaten im As-Run (Kapitel 196): je Kanal wird eingestellt, welche Felder zum Sendezeitpunkt festgehalten werden
// (Regie, Musikliste für die Verwertungsgesellschaft, …). Der Stand steht in `detail.metadata` und ändert sich nicht mehr,
// wenn das Asset später bearbeitet wird.

// MaxMetaFields begrenzt die Auswahl je Kanal.
const MaxMetaFields = 40

const maxMetaBytes = 64 << 10

// MetaEntry ist ein festgehaltenes Feld.
type MetaEntry struct {
	Key     string   `json:"key"` // kategorie.schlüssel
	Label   string   `json:"label"`
	Columns []string `json:"columns,omitempty"` // nur Tabellenfelder
	Value   any      `json:"value"`
}

// SelectedFields liest `asrunFields` aus der Kanal-Konfiguration.
func SelectedFields(config json.RawMessage) []string {
	var c struct {
		AsRunFields []string `json:"asrunFields"`
	}
	if json.Unmarshal(config, &c) != nil {
		return nil
	}
	if len(c.AsRunFields) > MaxMetaFields {
		c.AsRunFields = c.AsRunFields[:MaxMetaFields]
	}
	return c.AsRunFields
}

// Snapshot sammelt die gewählten Felder in der Reihenfolge der Auswahl; leere Werte entfallen.
func Snapshot(selected []string, fields []asset.Field, m asset.Metadata) []MetaEntry {
	var out []MetaEntry
	size := 0
	for _, full := range selected {
		cat, key, ok := strings.Cut(full, ".")
		if !ok {
			continue
		}
		v := m.Value(cat, key)
		if v == nil || v == "" {
			continue
		}
		if l, isList := v.([]any); isList && len(l) == 0 {
			continue
		}
		e := MetaEntry{Key: full, Label: key, Value: v}
		for _, f := range fields {
			if f.Category == cat && f.Key == key {
				e.Label = f.Label
				if f.DataType == asset.FieldTable {
					e.Columns = f.EnumValues
				}
				break
			}
		}
		b, err := json.Marshal(e)
		if err != nil || size+len(b) > maxMetaBytes {
			e.Value, e.Columns = "(zu groß für das Sendeprotokoll)", nil
		}
		size += len(b)
		out = append(out, e)
	}
	return out
}

// WithMetadata hängt die Einträge an `detail` an.
func WithMetadata(detail json.RawMessage, entries []MetaEntry) json.RawMessage {
	d := map[string]any{}
	if len(detail) > 0 && json.Unmarshal(detail, &d) != nil {
		return detail
	}
	if d == nil {
		d = map[string]any{}
	}
	d["metadata"] = entries
	b, err := json.Marshal(d)
	if err != nil {
		return detail
	}
	return b
}

// MetadataOf liest die festgehaltenen Felder einer Zeile.
func MetadataOf(r Record) []MetaEntry {
	var d struct {
		Metadata []MetaEntry `json:"metadata"`
	}
	if len(r.Detail) == 0 || json.Unmarshal(r.Detail, &d) != nil {
		return nil
	}
	return d.Metadata
}

// cellText macht aus einem Wert eine CSV-Zelle; Tabellenzeilen werden „Spalte: Wert, …“, getrennt durch „ | “.
func cellText(e MetaEntry, v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []any:
		parts := make([]string, 0, len(x))
		sep := "; "
		for _, it := range x {
			if row, ok := it.(map[string]any); ok {
				var cells []string
				for _, col := range e.Columns {
					if s := cellText(e, row[col]); s != "" {
						cells = append(cells, col+": "+s)
					}
				}
				parts, sep = append(parts, strings.Join(cells, ", ")), " | "
				continue
			}
			parts = append(parts, cellText(e, it))
		}
		return strings.Join(parts, sep)
	}
	return fmt.Sprint(v)
}

// safeCell verhindert, dass eine Tabellenkalkulation Metadatentext als Formel ausführt.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
