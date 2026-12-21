package newscut

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/material"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

// Spuren: eine Bildspur, O-Ton und Voice-over/Atmo.
const (
	TrackV  = "v"
	TrackA1 = "a1"
	TrackA2 = "a2"
)

const (
	minGainDB = -60.0
	maxGainDB = 12.0
	maxClips  = 500
	// maxFrames begrenzt Positionen (gut 23 Stunden bei 60 Bildern/s).
	maxFrames = int64(5_000_000)
)

// Clip ist ein Ausschnitt [In, Out) einer Quelle an Position At der Zeitleiste (Projektframes).
// Quell- und Projektbildrate sind gleich (abweichendes Material wird abgelehnt), die Länge ist daher Out-In.
type Clip struct {
	ID      string  `json:"id"`
	Track   string  `json:"track"`
	Ref     string  `json:"ref"` // asset:<id> | rec:<Aufnahmeauftrag> | vo:<id>
	In      int64   `json:"in"`
	Out     int64   `json:"out"`
	At      int64   `json:"at"`
	GainDB  float64 `json:"gainDb,omitempty"`
	FadeIn  int64   `json:"fadeIn,omitempty"`
	FadeOut int64   `json:"fadeOut,omitempty"`
	Link    string  `json:"link,omitempty"` // gleiche Kennung = Bild und Ton gehören zusammen
}

func (c Clip) Len() int64 { return c.Out - c.In }
func (c Clip) End() int64 { return c.At + c.Len() }

// Gfx ist eine Grafik auf der Grafikspur: Vorlage (Platz „graphics“), ihre Felder und die Länge auf der Zeitleiste.
// Steps sind die „Fortsetzen“-Marken (Bild-Abstand ab At) mehrstufiger Vorlagen, Out die Aus-Marke (Beginn der Ausblendung,
// Bild-Abstand ab At; 0 = automatisch, die Ausblendung endet am letzten Bild). Grafiken dürfen sich überlagern (obere zuletzt).
// Welcher Anbieter die Vorlage zeichnet, gilt je Vorlage (providers.go).
type Gfx struct {
	ID      string          `json:"id"`
	Ref     string          `json:"ref"`               // Vorlagenkennung des Anbieters
	Version string          `json:"version,omitempty"` // Version der Vorlage beim Anlegen (Wiedererzeugung)
	Label   string          `json:"label,omitempty"`
	At      int64           `json:"at"`
	Len     int64           `json:"len"`
	Data    json.RawMessage `json:"data,omitempty"` // Objekt mit den Feldwerten
	Steps   []int64         `json:"steps,omitempty"`
	Out     int64           `json:"out,omitempty"`
}

func (g Gfx) End() int64 { return g.At + g.Len }

const (
	maxGraphics = 100
	maxGfxData  = 64 << 10
)

// Doc ist der Inhalt eines Schnittprojekts.
type Doc struct {
	Clips    []Clip `json:"clips"`
	Graphics []Gfx  `json:"graphics,omitempty"`
}

// Length: Ende des letzten Clips.
func (d Doc) Length() int64 {
	var n int64
	for _, c := range d.Clips {
		n = max(n, c.End())
	}
	return n
}

// Track liefert die Clips einer Spur in Zeitfolge.
func (d Doc) Track(t string) []Clip {
	var out []Clip
	for _, c := range d.Clips {
		if c.Track == t {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

// Refs: alle verwendeten Quellen, ohne Doppelte.
func (d Doc) Refs() []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range d.Clips {
		if !seen[c.Ref] {
			seen[c.Ref] = true
			out = append(out, c.Ref)
		}
	}
	return out
}

// ErrValidation kennzeichnet fachlich ungültige Eingaben.
var ErrValidation = material.ErrInvalid

// Validate prüft ein Dokument gegen die Quellen. sources enthält jede auflösbare Quelle; fehlt eine, ist das ein Fehler.
func Validate(d Doc, rate review.Rate, sources map[string]Source) []string {
	var p []string
	if len(d.Clips) > maxClips {
		return []string{fmt.Sprintf("zu viele Clips (höchstens %d)", maxClips)}
	}
	ids := map[string]bool{}
	for i, c := range d.Clips {
		n := fmt.Sprintf("Clip %d", i+1)
		if c.ID == "" || ids[c.ID] {
			p = append(p, n+": Kennung fehlt oder ist doppelt")
		}
		ids[c.ID] = true
		if c.Track != TrackV && c.Track != TrackA1 && c.Track != TrackA2 {
			p = append(p, n+": unbekannte Spur")
			continue
		}
		if c.In < 0 || c.Out <= c.In || c.At < 0 || c.Out > maxFrames || c.At > maxFrames {
			p = append(p, n+": ungültiger Bereich")
			continue
		}
		if math.IsNaN(c.GainDB) || c.GainDB < minGainDB || c.GainDB > maxGainDB {
			p = append(p, fmt.Sprintf("%s: Pegel außerhalb %.0f…+%.0f dB", n, minGainDB, maxGainDB))
		}
		if c.FadeIn < 0 || c.FadeOut < 0 || c.FadeIn+c.FadeOut > c.Len() {
			p = append(p, n+": Blenden länger als der Clip")
		}
		s, ok := sources[c.Ref]
		if !ok {
			p = append(p, n+": Quelle nicht verfügbar")
			continue
		}
		if c.Track == TrackV && !s.HasVideo {
			p = append(p, n+": Quelle hat kein Bild")
		}
		if c.Track != TrackV && s.AudioStreams == 0 {
			p = append(p, n+": Quelle hat keinen Ton")
		}
		if s.HasVideo && !sameRate(s.Rate, rate) {
			p = append(p, fmt.Sprintf("%s: Bildrate %d/%d passt nicht zum Projekt (%d/%d)", n, s.Rate.Num, s.Rate.Den, rate.Num, rate.Den))
		}
		if c.Out > s.Frames {
			p = append(p, fmt.Sprintf("%s: Out %d liegt hinter dem verfügbaren Material (%d Bilder)", n, c.Out, s.Frames))
		}
	}
	p = append(p, validateGraphics(d.Graphics)...)
	for _, t := range []string{TrackV, TrackA1, TrackA2} {
		cl := d.Track(t)
		for i := 1; i < len(cl); i++ {
			if cl[i].At < cl[i-1].End() {
				p = append(p, fmt.Sprintf("Spur %s: Clips überlappen bei Bild %d", strings.ToUpper(t), cl[i].At))
			}
		}
	}
	return p
}

func sameRate(a, b review.Rate) bool { return a.Num*b.Den == b.Num*a.Den }

// withTemplate: die Grafiken mit gewählter Vorlage (Reihenfolge bleibt). Platzhalter zeichnen nichts und werden beim Rendern übergangen.
func withTemplate(gs []Gfx) []Gfx {
	var out []Gfx
	for _, g := range gs {
		if g.Ref != "" {
			out = append(out, g)
		}
	}
	return out
}

func validateGraphics(gs []Gfx) []string {
	var p []string
	if len(gs) > maxGraphics {
		return []string{fmt.Sprintf("zu viele Grafiken (höchstens %d)", maxGraphics)}
	}
	ids := map[string]bool{}
	for i, g := range gs {
		n := fmt.Sprintf("Grafik %d", i+1)
		if g.ID == "" || ids[g.ID] {
			p = append(p, n+": Kennung fehlt oder ist doppelt")
		}
		ids[g.ID] = true
		// leere Vorlage = Platzhalter (mit „＋ Grafik“ angelegt, Vorlage wird im Grafikfenster gewählt): speicherbar, nicht renderbar
		if len(g.Ref) > 200 || len(g.Label) > 200 || len(g.Version) > 50 {
			p = append(p, n+": Vorlage zu lang benannt")
		}
		if g.At < 0 || g.Len <= 0 || g.At > maxFrames || g.End() > maxFrames {
			p = append(p, n+": ungültiger Bereich")
			continue
		}
		if len(g.Data) > maxGfxData {
			p = append(p, n+": Felderdaten zu groß")
		} else if len(g.Data) > 0 {
			var o map[string]any
			if json.Unmarshal(g.Data, &o) != nil || o == nil {
				p = append(p, n+": Felderdaten sind kein Objekt")
			}
		}
		prev := int64(0)
		for _, st := range g.Steps {
			if st <= prev || st >= g.Len {
				p = append(p, n+": „Fortsetzen“-Marken müssen aufsteigend innerhalb der Grafik liegen")
				break
			}
			prev = st
		}
		if g.Out != 0 && (g.Out <= prev || g.Out >= g.Len) {
			p = append(p, n+": die Aus-Marke muss hinter den „Fortsetzen“-Marken und innerhalb der Grafik liegen")
		}
	}
	return p
}
