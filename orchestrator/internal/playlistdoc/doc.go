// Package playlistdoc baut und prüft das Playlisten-Dokument „omp-playlist“ Version 1, das omp-playout-automation mit
// `playlist.import` liest (Gegenstück: nodes/omp-playout-automation/src/playlistfile.rs).
package playlistdoc

import (
	"encoding/json"
	"fmt"
)

const (
	Format  = "omp-playlist"
	Version = 1
	// MaxItems begrenzt ein Dokument.
	MaxItems = 2000
)

// Item ist ein Eintrag. Path ist der Dateiname (Clip) oder leer; Kind "" = Datei.
type Item struct {
	ID         string
	Label      string
	Kind       string // "" bzw. "file" | "hold"
	Path       string
	DurationMs int64
	AssetID    string
	SomMs      *int64
	EomMs      *int64
}

// Build liefert das Dokument als JSON-Wert.
func Build(items []Item) map[string]any {
	out := []map[string]any{}
	for _, it := range items {
		media := map[string]any{"kind": "file", "path": it.Path}
		if it.Kind == "hold" {
			media = map[string]any{"kind": "hold"}
		}
		meta := map[string]any{
			"label": it.Label, "media": media, "duration_ms": it.DurationMs, "start_type": "sequence", "fixtime_hms": nil,
			"transition": "cut", "transition_rate_frames": nil, "children": []any{},
		}
		if it.AssetID != "" {
			meta["asset"] = map[string]any{"assetId": it.AssetID}
		}
		if it.SomMs != nil {
			meta["somMs"] = *it.SomMs
		}
		if it.EomMs != nil {
			meta["eomMs"] = *it.EomMs
		}
		out = append(out, map[string]any{"id": it.ID, "meta": meta})
	}
	return map[string]any{"format": Format, "version": Version, "items": out}
}

// Check prüft ein Dokument nach den Regeln des Lesers: Format, eindeutige IDs, Bezeichnung, Medienart, Dauer, Marken.
func Check(raw []byte) []string {
	var d struct {
		Format  string `json:"format"`
		Version int    `json:"version"`
		Items   []struct {
			ID   string `json:"id"`
			Meta struct {
				Label string `json:"label"`
				Media struct {
					Kind     string `json:"kind"`
					Path     string `json:"path"`
					TargetID string `json:"target_id"`
				} `json:"media"`
				DurationMs *int64 `json:"duration_ms"`
				StartType  string `json:"start_type"`
				Transition string `json:"transition"`
				SomMs      *int64 `json:"somMs"`
				EomMs      *int64 `json:"eomMs"`
				Asset      *struct {
					AssetID string `json:"assetId"`
				} `json:"asset"`
			} `json:"meta"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return []string{"keine gültige Playlist-Datei"}
	}
	var out []string
	if d.Format != Format || d.Version != Version {
		return []string{fmt.Sprintf("Format wird nicht unterstützt (erwartet %s Version %d)", Format, Version)}
	}
	if len(d.Items) == 0 || len(d.Items) > MaxItems {
		return []string{fmt.Sprintf("1 bis %d Einträge", MaxItems)}
	}
	ids := map[string]bool{}
	for i, it := range d.Items {
		bad := func(msg string) { out = append(out, fmt.Sprintf("Eintrag %d: %s", i+1, msg)) }
		if it.ID == "" || ids[it.ID] {
			bad("ID fehlt oder doppelt")
		}
		ids[it.ID] = true
		m := it.Meta
		if m.Label == "" {
			bad("Bezeichnung fehlt")
		}
		if m.StartType == "" || m.Transition == "" || m.DurationMs == nil || *m.DurationMs < 0 {
			bad("start_type, transition oder duration_ms fehlt")
		}
		switch m.Media.Kind {
		case "file", "image":
			if m.Media.Path == "" && (m.Asset == nil || m.Asset.AssetID == "") {
				bad("weder Datei noch Asset")
			}
		case "test_pattern", "live", "live_select", "hold", "jump":
		default:
			bad("Medienart unbekannt")
		}
		if m.SomMs != nil && m.EomMs != nil && *m.EomMs <= *m.SomMs {
			bad("Ende liegt vor dem Anfang")
		}
	}
	return out
}
