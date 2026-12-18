package newscut

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/playlistdoc"
)

// Ausgänge ohne Rendern: Liste für das Playout („direkt sendbar“) und OpenTimelineIO.

// PlayoutEvent ist ein Clip der Schnittliste als Playout-Ereignis mit Marken in der Originaldatei (Millisekunden).
type PlayoutEvent struct {
	Title string `json:"title"`
	Ref   string `json:"ref"`
	File  string `json:"file"`
	SomMs int64  `json:"somMs"`
	EomMs int64  `json:"eomMs"`
}

// directPlayout liefert die Ereignisse oder die Gründe, warum erst gerendert werden muss.
func directPlayout(d Doc, rate review.Rate, sources map[string]Source) ([]PlayoutEvent, []string) {
	var why []string
	seen := map[string]bool{}
	reason := func(s string) {
		if !seen[s] {
			seen[s] = true
			why = append(why, s)
		}
	}
	video := d.Track(TrackV)
	if len(video) == 0 {
		return nil, []string{"Kein Bildclip auf der Zeitleiste"}
	}
	if len(d.Track(TrackA2)) > 0 {
		reason("Voice-over/Atmo auf Spur A2")
	}
	if len(withTemplate(d.Graphics)) > 0 {
		reason("Grafiken auf der Zeitleiste")
	}
	ton := map[string]Clip{}
	a1 := d.Track(TrackA1)
	for _, a := range a1 {
		ton[fmt.Sprintf("%s|%d|%d|%d", a.Ref, a.In, a.Out, a.At)] = a
	}
	if len(a1) != len(video) {
		reason("Bild und O-Ton sind nicht deckungsgleich (J-/L-Schnitt, stumm oder zusätzlicher Ton)")
	}
	var out []PlayoutEvent
	pos := int64(0)
	for _, c := range video {
		if c.At != pos {
			reason("Lücke in der Zeitleiste")
		}
		pos = c.End()
		a, ok := ton[fmt.Sprintf("%s|%d|%d|%d", c.Ref, c.In, c.Out, c.At)]
		if !ok {
			reason("Bild und O-Ton sind nicht deckungsgleich (J-/L-Schnitt, stumm oder zusätzlicher Ton)")
		} else if a.GainDB != 0 || a.FadeIn != 0 || a.FadeOut != 0 {
			reason("Pegeländerung oder Tonblende")
		}
		s, ok := sources[c.Ref]
		if !ok || s.Growing {
			reason("Material fehlt oder wird noch aufgenommen")
			continue
		}
		ms := func(f int64) int64 { return (f*1000*rate.Den + rate.Num/2) / rate.Num }
		out = append(out, PlayoutEvent{Title: s.Title, Ref: c.Ref, File: s.Path, SomMs: ms(c.In), EomMs: ms(c.Out)})
	}
	if len(why) > 0 {
		return nil, why
	}
	return out, nil
}

// playlistDocument baut aus der direkt sendbaren Schnittliste ein Dokument für `playlist.import` der Playout-Automation
// (Format „omp-playlist“ Version 1, Felder wie in omp-playout-automation). Die Datei holt sich die Automation über den
// Asset-Bezug; Clips ohne Asset können nicht geladen werden.
func playlistDocument(events []PlayoutEvent, sources map[string]Source) (string, []string) {
	items := []playlistdoc.Item{}
	var why []string
	for i, e := range events {
		s := sources[e.Ref]
		if s.AssetID == "" {
			why = append(why, "Material „"+e.Title+"“ ist kein Asset")
			continue
		}
		som, eom := e.SomMs, e.EomMs
		items = append(items, playlistdoc.Item{ID: fmt.Sprintf("nc%d", i+1), Label: e.Title, Path: filepath.Base(e.File),
			DurationMs: e.EomMs - e.SomMs, AssetID: s.AssetID, SomMs: &som, EomMs: &eom})
	}
	if len(why) > 0 {
		return "", why
	}
	b, err := json.Marshal(playlistdoc.Build(items))
	if err != nil {
		return "", []string{err.Error()}
	}
	return string(b), nil
}

// buildOTIO erzeugt eine OpenTimelineIO-Datei (Schemas Timeline.1, Stack.1, Track.1, Clip.2, Gap.1, ExternalReference.1,
// RationalTime.1, TimeRange.1 laut docs/tutorials/otio-serialized-schema.md; Spurarten „Video“/„Audio“ und der Schlüssel
// „DEFAULT_MEDIA“ laut src/opentimelineio/track.h und clip.h, Stand main am 2026-12-04). Zeiten der Quelle zählen ab deren
// Start-Timecode. Pegel und Blenden stehen nur in metadata.omp — andere Programme übernehmen sie nicht.
func buildOTIO(title string, d Doc, rate review.Rate, sources map[string]Source) map[string]any {
	fps := float64(rate.Num) / float64(rate.Den)
	rt := func(v int64) map[string]any {
		return map[string]any{"OTIO_SCHEMA": "RationalTime.1", "rate": fps, "value": v}
	}
	tr := func(start, dur int64) map[string]any {
		return map[string]any{"OTIO_SCHEMA": "TimeRange.1", "start_time": rt(start), "duration": rt(dur)}
	}
	var tracks []any
	for _, t := range []struct{ id, name, kind string }{{TrackV, "V1", "Video"}, {TrackA1, "A1", "Audio"}, {TrackA2, "A2", "Audio"}} {
		children := []any{}
		pos := int64(0)
		for _, c := range d.Track(t.id) {
			if c.At > pos {
				children = append(children, map[string]any{"OTIO_SCHEMA": "Gap.1", "name": "", "source_range": tr(0, c.At-pos)})
			}
			s := sources[c.Ref]
			ref := map[string]any{"OTIO_SCHEMA": "ExternalReference.1", "name": s.Title,
				"target_url": (&url.URL{Scheme: "file", Path: s.Path}).String(), "available_range": tr(s.StartFrames, s.Frames)}
			children = append(children, map[string]any{"OTIO_SCHEMA": "Clip.2", "name": s.Title, "source_range": tr(s.StartFrames+c.In, c.Len()),
				"media_references": map[string]any{"DEFAULT_MEDIA": ref}, "active_media_reference_key": "DEFAULT_MEDIA",
				"metadata": map[string]any{"omp": map[string]any{"ref": c.Ref, "gainDb": c.GainDB, "fadeInFrames": c.FadeIn, "fadeOutFrames": c.FadeOut, "link": c.Link}}})
			pos = c.End()
		}
		tracks = append(tracks, map[string]any{"OTIO_SCHEMA": "Track.1", "name": t.name, "kind": t.kind, "children": children})
	}
	if gs := withTemplate(d.Graphics); len(gs) > 0 {
		// Grafikspur: Gap/Clip ohne Medium; die Vorlage steht in metadata.omp.graphic und lässt sich anderswo neu erzeugen.
		// (Platzhalter ohne Vorlage fehlen hier.)
		sort.SliceStable(gs, func(i, j int) bool { return gs[i].At < gs[j].At })
		children := []any{}
		pos := int64(0)
		for _, g := range gs {
			if g.At < pos {
				continue // überlagerte Grafiken passen nicht auf eine Spur; sie stehen unten in den Metadaten der Zeitleiste
			}
			if g.At > pos {
				children = append(children, map[string]any{"OTIO_SCHEMA": "Gap.1", "name": "", "source_range": tr(0, g.At-pos)})
			}
			var data any
			_ = json.Unmarshal(g.Data, &data)
			name := g.Label
			if name == "" {
				name = g.Ref
			}
			children = append(children, map[string]any{"OTIO_SCHEMA": "Clip.2", "name": name, "source_range": tr(0, g.Len),
				"media_references":           map[string]any{"DEFAULT_MEDIA": map[string]any{"OTIO_SCHEMA": "MissingReference.1", "name": name}},
				"active_media_reference_key": "DEFAULT_MEDIA",
				"metadata":                   map[string]any{"omp": map[string]any{"graphic": map[string]any{"ref": g.Ref, "version": g.Version, "data": data, "steps": g.Steps}}}})
			pos = g.End()
		}
		tracks = append(tracks, map[string]any{"OTIO_SCHEMA": "Track.1", "name": "G1", "kind": "Video", "children": children})
	}
	return map[string]any{"OTIO_SCHEMA": "Timeline.1", "name": title, "tracks": map[string]any{"OTIO_SCHEMA": "Stack.1", "name": "tracks", "children": tracks}}
}
