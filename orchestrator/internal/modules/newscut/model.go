package newscut

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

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

// Doc ist der Inhalt eines Schnittprojekts.
type Doc struct {
	Clips []Clip `json:"clips"`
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
var ErrValidation = errors.New("ungültig")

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
