package feed

import (
	"cmp"
	"fmt"
	"slices"
)

// Die neutrale Liste der Playout-Automation (nodes/omp-playout-automation/src/foreign/mod.rs, ForeignList). Die Feldnamen
// müssen dort gleich lauten; testdata/composed.json hält beide Seiten zusammen.

type ForeignKind struct {
	T string `json:"t"`
}

type ForeignEvent struct {
	UID            string            `json:"uid"`
	ReconcileKey   string            `json:"reconcile_key"`
	Kind           ForeignKind       `json:"kind"`
	Enabled        bool              `json:"enabled"`
	Title          string            `json:"title"`
	MediaName      *string           `json:"media_name"`
	SomMs          *int64            `json:"som_ms"`
	EomMs          *int64            `json:"eom_ms"`
	MarksReference string            `json:"marks_reference,omitempty"`
	BlockKey       string            `json:"block_key,omitempty"`
	AdClass        string            `json:"ad_class,omitempty"`
	AssetID        string            `json:"asset_id,omitempty"`
	Source         *string           `json:"source"`
	StartMode      string            `json:"start_mode"`
	EndMode        string            `json:"end_mode"`
	StartMs        *int64            `json:"start_ms"`
	DurationMs     *int64            `json:"duration_ms"`
	Transition     *string           `json:"transition"`
	State          string            `json:"state"`
	Features       map[string]string `json:"features"`
	Meta           map[string]string `json:"meta"`
	Children       []ForeignEvent    `json:"children"`
}

type ForeignList struct {
	Format        string         `json:"format"`
	Channel       string         `json:"channel"`
	Fps           Fps            `json:"fps"`
	LocalOffsetMs int64          `json:"local_offset_ms"`
	ListState     string         `json:"list_state"`
	Events        []ForeignEvent `json:"events"`
	Warnings      []string       `json:"warnings"`
}

func optional[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

// Combine prüft die Abschnitte eines Kanals gemeinsam: Schlüssel eindeutig, Gesamtzahl begrenzt.
func Combine(parts map[string]Document) []Problem {
	var out []Problem
	keys := map[string]string{}
	blocks := map[string]string{}
	total := 0
	names := make([]string, 0, len(parts))
	for n := range parts {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		d := parts[n]
		total += len(d.Events)
		for _, e := range d.Events {
			if other, ok := keys[e.ExternalKey]; ok && other != n && len(out) < 20 {
				out = append(out, Problem{Path: "events", Code: "duplicate", Message: "externalKey " + e.ExternalKey + " is already used in part " + other})
			}
			keys[e.ExternalKey] = n
		}
		for _, b := range d.Blocks {
			if other, ok := blocks[b.BlockKey]; ok && other != n && len(out) < 20 {
				out = append(out, Problem{Path: "blocks", Code: "duplicate", Message: "blockKey " + b.BlockKey + " is already used in part " + other})
			}
			blocks[b.BlockKey] = n
		}
	}
	if total > MaxEvents {
		out = append(out, Problem{Path: "events", Code: "range", Message: "more than 2000 events for this channel"})
	}
	return out
}

// Compose setzt die Abschnitte nach ihrer Startzeit zur wirksamen Liste zusammen.
func Compose(channel string, parts map[string]Document) ForeignList {
	names := make([]string, 0, len(parts))
	for n := range parts {
		names = append(names, n)
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(parts[a].StartAt.Compare(parts[b].StartAt), cmp.Compare(a, b))
	})
	list := ForeignList{Format: "feed", Channel: channel, Fps: Fps{25, 1}, ListState: "", Events: []ForeignEvent{}, Warnings: []string{}}
	for i, n := range names {
		d := parts[n]
		fps := d.fps()
		if i == 0 {
			list.Fps = fps
		}
		blockKinds := map[string]string{}
		for _, b := range d.Blocks {
			blockKinds[b.BlockKey] = b.Kind
		}
		for j, e := range d.Events {
			f := ForeignEvent{UID: e.ExternalKey, ReconcileKey: e.ExternalKey, Enabled: true, Title: e.Title, BlockKey: e.BlockKey,
				StartMode: "Sequential", EndMode: "Duration", State: "", Features: map[string]string{}, Meta: map[string]string{}, Children: []ForeignEvent{},
				DurationMs: optional(e.DurationMs), Transition: optional(e.Transition)}
			switch e.Type {
			case "live":
				f.Kind, f.Source = ForeignKind{"Live"}, optional(e.LiveSource)
			case "hold":
				f.Kind, f.EndMode = ForeignKind{"Hold"}, "Hold"
			default:
				f.Kind, f.MediaName = ForeignKind{"Clip"}, optional(e.MediaID)
			}
			if e.Start != nil && e.Start.Mode == "fixed" && e.Start.At != nil {
				ms := e.Start.At.UnixMilli()
				f.StartMode, f.StartMs = "Fixed", &ms
			} else if j == 0 {
				ms := d.StartAt.UnixMilli()
				f.StartMs = &ms
			}
			if m := e.Marks; m != nil {
				som, eom, _ := m.MarksMs(fps)
				f.MarksReference = m.Reference
				f.SomMs, f.EomMs = &som, optional(eom)
				if e.DurationMs == 0 && eom > som {
					v := eom - som
					f.DurationMs = &v
				}
			}
			f.AssetID = e.AssetID
			if e.Segment > 0 {
				// Gleiche Schreibweise wie im Mitlauf: die Automation löst die Marken über das Asset auf.
				f.Meta["segment"] = fmt.Sprintf("Markup feed %d", e.Segment)
			}
			// Einzeln ersetzbar ohne Block: eigene Kennung, damit die Automation es nur ganz tauscht.
			if e.Replaceable && e.BlockKey == "" {
				f.BlockKey = cmp.Or(e.group, "ev:"+e.ExternalKey)
			}
			// Werbeklasse der Automation (readiness::AD_CLASSES); „other“ hat keine.
			if k := blockKinds[e.BlockKey]; k == "commercial" || k == "promo" {
				f.AdClass = k
			}
			if e.Audio != "" {
				f.Features["AudioShuffle"] = e.Audio
			}
			if e.Aspect != "" {
				f.Features["AFD"] = e.Aspect
			}
			list.Events = append(list.Events, f)
		}
	}
	return list
}
