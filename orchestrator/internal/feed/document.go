// Package feed nimmt Sendelisten externer Systeme an (Format „omp-feed/1“, docs/contracts/CONTRACT-SCHEDULE-FEED.md): prüfen,
// je Abschnitt speichern und zur neutralen Liste der Playout-Automation zusammensetzen.
package feed

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"
)

const (
	Schema      = "omp-feed/1"
	MaxEvents   = 2000
	MaxBytes    = 4 << 20
	maxMetadata = 4 << 10
	// MaxDurationMs: längste Dauer eines Events (24 h).
	MaxDurationMs = 24 * 3600 * 1000
)

var (
	// Audio und Aspect: erlaubte Namen; die Automation ordnet sie ihren Mischer- und Skalierungs-Einstellungen zu.
	Audio      = []string{"stereo", "mono-1", "mono-2", "surround51"}
	Aspect     = []string{"fit", "stretch", "zoom"}
	types      = []string{"clip", "live", "hold"}
	blockKinds = []string{"commercial", "promo", "other"}
	partRule   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	keyRule    = regexp.MustCompile(`^[^\x00-\x1f\x7f]{1,128}$`)
	mediaRule  = regexp.MustCompile(`^[^\x00-\x1f\x7f/\\]{1,200}$`)
	timecodeRe = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d):([0-5]\d):(\d\d)$`)
	assetRule  = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,100}$`)
	sourceRule = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
)

type Fps struct {
	Num int `json:"num"`
	Den int `json:"den"`
}

type Start struct {
	Mode string     `json:"mode,omitempty"`
	At   *time.Time `json:"at,omitempty"`
}

// Marks: Wiedergabebereich. EOM ist exklusiv (erster Frame, der nicht mehr gespielt wird).
type Marks struct {
	Reference string `json:"reference" api:"required"`
	Som       string `json:"som,omitempty"`
	Eom       string `json:"eom,omitempty"`
	SomMs     *int64 `json:"somMs,omitempty"`
	EomMs     *int64 `json:"eomMs,omitempty"`
}

type Event struct {
	ExternalKey string          `json:"externalKey" api:"required"`
	Type        string          `json:"type" api:"required"`
	Title       string          `json:"title,omitempty"`
	MediaID     string          `json:"mediaId,omitempty"`
	LiveSource  string          `json:"liveSource,omitempty"`
	Start       *Start          `json:"start,omitempty"`
	DurationMs  int64           `json:"durationMs,omitempty"`
	Marks       *Marks          `json:"marks,omitempty"`
	Audio       string          `json:"audio,omitempty"`
	Aspect      string          `json:"aspect,omitempty"`
	Transition  string          `json:"transition,omitempty"`
	BlockKey    string          `json:"blockKey,omitempty"`
	Metadata    json.RawMessage `json:"metadata,omitempty"`
	// AssetID: fest zugeordnetes Asset dieser Plattform (sonst wird über die mediaId gesucht).
	AssetID string `json:"assetId,omitempty"`
	// Segment (ab 1): nur dieses abgesteckte Sendesegment spielen (Marken aus der Eingangskontrolle).
	Segment int `json:"segment,omitempty"`
	// Replaceable: dieses eine Event darf kurzfristig ersetzt werden.
	Replaceable bool `json:"replaceable,omitempty"`
	// group: Kennung eines ohne Block ersetzten Events; der Ersatz muss für die Automation derselbe „Block“ bleiben.
	group string
}

type Block struct {
	BlockKey    string `json:"blockKey" api:"required"`
	Kind        string `json:"kind" api:"required"`
	Replaceable bool   `json:"replaceable,omitempty"`
	LockMs      int    `json:"lockMs,omitempty"`
	ToleranceMs int    `json:"toleranceMs,omitempty"`
}

// Document ist ein Abschnitt (z. B. ein Sendetag).
type Document struct {
	Schema   string    `json:"schema" api:"required"`
	Source   string    `json:"source" api:"required"`
	Revision int64     `json:"revision" api:"required"`
	StartAt  time.Time `json:"startAt" api:"required"`
	// Fps: Bildrate der Timecodes, Vorgabe 25/1. Timecode-Marken brauchen eine ganzzahlige Bildrate.
	Fps    *Fps    `json:"fps,omitempty"`
	Events []Event `json:"events" api:"required"`
	Blocks []Block `json:"blocks,omitempty"`
}

// Problem ist ein Befund mit Fundstelle.
type Problem struct {
	Path    string   `json:"path"`
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Allowed []string `json:"allowed,omitempty"`
}

func (d Document) fps() Fps {
	if d.Fps != nil {
		return *d.Fps
	}
	return Fps{25, 1}
}

// timecodeMs rechnet HH:MM:SS:FF bei ganzzahliger Bildrate in Millisekunden um.
func timecodeMs(tc string, fps Fps) (int64, bool) {
	m := timecodeRe.FindStringSubmatch(tc)
	if m == nil || fps.Den != 1 || fps.Num <= 0 {
		return 0, false
	}
	num := func(v string) int64 { return int64(v[0]-'0')*10 + int64(v[1]-'0') }
	h, mi, s, f := num(m[1]), num(m[2]), num(m[3]), num(m[4])
	if f >= int64(fps.Num) {
		return 0, false
	}
	return (h*3600+mi*60+s)*1000 + int64(math.Round(float64(f)*1000/float64(fps.Num))), true
}

// MarksMs liefert Anfang und Ende in Millisekunden; 0 beim Ende = bis zum Schluss.
func (m Marks) MarksMs(fps Fps) (som, eom int64, ok bool) {
	switch m.Reference {
	case "file":
		if m.SomMs != nil {
			som = *m.SomMs
		}
		if m.EomMs != nil {
			eom = *m.EomMs
		}
		return som, eom, m.Som == "" && m.Eom == ""
	case "timecode":
		ok = m.SomMs == nil && m.EomMs == nil
		if m.Som != "" {
			v, good := timecodeMs(m.Som, fps)
			som, ok = v, ok && good
		}
		if m.Eom != "" {
			v, good := timecodeMs(m.Eom, fps)
			eom, ok = v, ok && good
		}
		return som, eom, ok
	}
	return 0, 0, false
}

// Check prüft ein Dokument für sich. Die Prüfung über alle Abschnitte (eindeutige Schlüssel, Gesamtzahl) macht Combine.
func (d Document) Check() []Problem {
	var out []Problem
	add := func(path, code, message string, allowed ...string) {
		if len(out) < 100 {
			out = append(out, Problem{Path: path, Code: code, Message: message, Allowed: allowed})
		}
	}
	if d.Schema != Schema {
		add("schema", "not-allowed", "unknown schema", Schema)
	}
	if !sourceRule.MatchString(d.Source) {
		add("source", "format", "1 to 40 characters: a-z, 0-9 and -")
	}
	if d.Revision < 1 {
		add("revision", "range", "revision must be at least 1")
	}
	if d.StartAt.IsZero() {
		add("startAt", "missing", "startAt is required (RFC 3339)")
	}
	fps := d.fps()
	if fps.Num < 1 || fps.Den < 1 || fps.Num/max(fps.Den, 1) > 60 {
		add("fps", "range", "fps must be a fraction up to 60")
	}
	if len(d.Events) == 0 || len(d.Events) > MaxEvents {
		add("events", "range", fmt.Sprintf("1 to %d events; delete the part to withdraw it", MaxEvents))
	}
	blocks := map[string]bool{}
	for i, b := range d.Blocks {
		p := fmt.Sprintf("blocks[%d].", i)
		if !keyRule.MatchString(b.BlockKey) || blocks[b.BlockKey] {
			add(p+"blockKey", "format", "blockKey must be unique, 1 to 128 characters")
		}
		blocks[b.BlockKey] = true
		if !slices.Contains(blockKinds, b.Kind) {
			add(p+"kind", "not-allowed", "unknown block kind", blockKinds...)
		}
		if b.LockMs != 0 && (b.LockMs < 10_000 || b.LockMs > 300_000) {
			add(p+"lockMs", "range", "10000 to 300000")
		}
		if b.ToleranceMs < 0 || b.ToleranceMs > 10_000 {
			add(p+"toleranceMs", "range", "0 to 10000")
		}
	}
	keys, used, last := map[string]bool{}, map[string]bool{}, ""
	for i, e := range d.Events {
		p := fmt.Sprintf("events[%d].", i)
		if !keyRule.MatchString(e.ExternalKey) {
			add(p+"externalKey", "format", "1 to 128 characters")
		} else if keys[e.ExternalKey] {
			add(p+"externalKey", "duplicate", "externalKey is used twice")
		}
		keys[e.ExternalKey] = true
		if !slices.Contains(types, e.Type) {
			add(p+"type", "not-allowed", "unknown event type", types...)
		}
		if utf8.RuneCountInString(e.Title) > 200 {
			add(p+"title", "range", "at most 200 characters")
		}
		if e.Type == "clip" && !mediaRule.MatchString(e.MediaID) {
			add(p+"mediaId", "missing", "a clip needs a media id (a name, not a path)")
		}
		if e.Type == "live" && !keyRule.MatchString(e.LiveSource) {
			add(p+"liveSource", "missing", "a live event needs a source name")
		}
		if e.DurationMs < 0 || e.DurationMs > MaxDurationMs {
			add(p+"durationMs", "range", "0 to 24 h")
		}
		if e.DurationMs == 0 && e.Type != "hold" && e.Marks == nil {
			add(p+"durationMs", "missing", "durationMs is required unless the event is a hold or has marks")
		}
		if s := e.Start; s != nil {
			switch s.Mode {
			case "", "sequence":
				if s.At != nil {
					add(p+"start.at", "not-allowed", "only with mode fixed")
				}
			case "fixed":
				if s.At == nil {
					add(p+"start.at", "missing", "mode fixed needs a time (RFC 3339)")
				}
			default:
				add(p+"start.mode", "not-allowed", "unknown start mode", "sequence", "fixed")
			}
		}
		if m := e.Marks; m != nil {
			som, eom, ok := m.MarksMs(fps)
			switch {
			case !ok:
				add(p+"marks", "format", "reference \"timecode\" with som/eom as HH:MM:SS:FF (whole frame rate), or \"file\" with somMs/eomMs")
			case som < 0 || eom < 0 || som > MaxDurationMs || eom > MaxDurationMs:
				add(p+"marks", "range", "marks must lie within 24 h")
			case eom != 0 && eom <= som:
				add(p+"marks", "range", "eom must be after som")
			case e.DurationMs == 0 && eom == 0:
				add(p+"durationMs", "missing", "without eom the duration is needed")
			}
		}
		if e.Audio != "" && !slices.Contains(Audio, e.Audio) {
			add(p+"audio", "not-allowed", "unknown audio layout", Audio...)
		}
		if e.Aspect != "" && !slices.Contains(Aspect, e.Aspect) {
			add(p+"aspect", "not-allowed", "unknown aspect mode", Aspect...)
		}
		if e.AssetID != "" && (e.Type != "clip" || !assetRule.MatchString(e.AssetID)) {
			add(p+"assetId", "format", "only on clips: 1 to 100 characters: A-Z, a-z, 0-9, . _ : -")
		}
		if e.Segment != 0 {
			switch {
			case e.Type != "clip" || e.Segment < 0 || e.Segment > 999:
				add(p+"segment", "range", "only on clips: 1 to 999")
			case e.Marks != nil:
				add(p+"segment", "not-allowed", "either marks or segment")
			}
		}
		if len(e.Transition) > 32 {
			add(p+"transition", "range", "at most 32 characters")
		}
		if len(e.Metadata) > maxMetadata {
			add(p+"metadata", "range", "at most 4 KiB")
		}
		if e.BlockKey != "" {
			if !blocks[e.BlockKey] {
				add(p+"blockKey", "unknown", "no entry in blocks for this blockKey")
			} else if used[e.BlockKey] && last != e.BlockKey {
				add(p+"blockKey", "not-contiguous", "the events of a block must follow each other")
			}
			used[e.BlockKey] = true
		}
		last = e.BlockKey
	}
	for i, b := range d.Blocks {
		if b.BlockKey != "" && !used[b.BlockKey] {
			add(fmt.Sprintf("blocks[%d].blockKey", i), "unused", "no event belongs to this block")
		}
	}
	return out
}
