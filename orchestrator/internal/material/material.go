// Package material ist die Materialschnittstelle der Plattform (Kapitel 49 / Fachdienste S11, Schritt N1): schnittfähiges Material —
// fertige Dateien des Eingangs und laufende Aufnahmen — mit Zeitachse, Bildrate und Tonspuren. Der eingebaute News Cut nutzt sie
// intern; ein fremder Schnittdienst ruft dieselben Daten über `/api/v1/material/…` ab (Vertrag: docs/contracts/CONTRACT-NEWSCUT.md §4).
package material

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/ingest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

// Source ist schnittfähiges Material.
type Source struct {
	Ref          string      `json:"ref"`
	Title        string      `json:"title"`
	Growing      bool        `json:"growing,omitempty"`
	Frames       int64       `json:"frames"`
	Rate         review.Rate `json:"rate"`
	StartFrames  int64       `json:"startFrames,omitempty"`
	DropFrame    bool        `json:"dropFrame,omitempty"`
	HasVideo     bool        `json:"hasVideo"`
	AudioStreams int         `json:"audioStreams"`
	Width        int         `json:"width,omitempty"`
	Height       int         `json:"height,omitempty"`
	Interlaced   bool        `json:"interlaced,omitempty"`
	// MonoPair: die ersten beiden Tonspuren sind Mono und werden als linker/rechter Kanal genommen.
	MonoPair bool   `json:"-"`
	Path     string `json:"-"`
	// AssetID: Asset hinter der Quelle (leer bei Voice-over und laufender Aufnahme); darüber lädt das Playout die Datei.
	AssetID string `json:"-"`
	Rev     string `json:"-"`
}

// Media löst Quellverweise auf. In Tests durch eine Attrappe ersetzbar.
type Media interface {
	// List: wählbare Quellen (ohne Streams-Angaben; die kommen erst mit Resolve).
	List(ctx context.Context, query string) ([]Source, error)
	Resolve(ctx context.Context, ref string) (Source, error)
}

// ErrNotReady: die Quelle gibt es, sie ist aber noch nicht schnittfähig.
var ErrNotReady = errors.New("Quelle noch nicht bereit")

// ErrInvalid: fachlich ungültige Eingabe (z. B. unbekannter Quellverweis).
var ErrInvalid = errors.New("ungültig")

// Prober liest die Streams einer Datei (auch einer noch wachsenden).
type Prober func(ctx context.Context, path string) (Source, error)

// Platform verbindet Eingang (fertige Dateien) und Aufnahmen (wachsende Dateien).
type Platform struct {
	review *review.Module
	ingest *ingest.Module
	probe  Prober
}

// NewPlatform: Quellen aus Eingang und Aufnahmen; `probe` liest die Dateien.
func NewPlatform(r *review.Module, i *ingest.Module, probe Prober) *Platform {
	return &Platform{review: r, ingest: i, probe: probe}
}

func (m *Platform) List(ctx context.Context, query string) ([]Source, error) {
	var out []Source
	if m.ingest != nil {
		jobs, err := m.ingest.ExternalRecordings(ctx)
		if err == nil {
			for _, j := range jobs {
				if j.FilePath != "" && (query == "" || strings.Contains(strings.ToLower(j.Name), strings.ToLower(query))) {
					out = append(out, Source{Ref: "rec:" + j.ID, Title: j.Name, Growing: true, HasVideo: true})
				}
			}
		}
	}
	items, err := m.review.ExternalItems(ctx, query, 200)
	if err != nil {
		return out, err
	}
	for _, it := range items {
		if it.Timeline == nil || it.State == review.StateArchived {
			continue
		}
		title := it.Title
		if title == "" {
			title = it.FileName
		}
		out = append(out, Source{Ref: "asset:" + it.AssetID, Title: title, Frames: it.Timeline.DurationFrames, Rate: it.Timeline.Rate,
			StartFrames: it.Timeline.StartFrames, DropFrame: it.Timeline.DropFrame, HasVideo: true})
	}
	return out, nil
}

func (m *Platform) Resolve(ctx context.Context, ref string) (Source, error) {
	kind, id, _ := strings.Cut(ref, ":")
	switch kind {
	case "asset":
		return m.asset(ctx, ref, id)
	case "rec":
		if m.ingest == nil {
			return Source{}, ErrNotReady
		}
		j, err := m.ingest.ExternalJob(ctx, id)
		if err != nil {
			return Source{}, err
		}
		switch j.State {
		case ingest.StStarting, ingest.StRecording, ingest.StFinalizing:
			if j.FilePath == "" {
				return Source{}, ErrNotReady
			}
			if _, err := os.Stat(j.FilePath); err != nil {
				return Source{}, ErrNotReady
			}
			s, err := m.probe(ctx, j.FilePath)
			if err != nil {
				return Source{}, ErrNotReady
			}
			// Die Länge einer wachsenden Datei kennt erst der Mitleser.
			s.Ref, s.Title, s.Growing, s.Frames, s.Rev = ref, j.Name, true, 0, "growing"
			return s, nil
		}
		if j.AssetID != "" {
			if s, err := m.asset(ctx, ref, j.AssetID); err == nil {
				return s, nil
			}
		}
		return Source{}, ErrNotReady
	}
	return Source{}, fmt.Errorf("%w: unbekannter Quellverweis %q", ErrInvalid, ref)
}

func (m *Platform) asset(ctx context.Context, ref, id string) (Source, error) {
	sm, err := m.review.ExternalSource(ctx, id)
	if err != nil {
		return Source{}, err
	}
	if sm.Item.Timeline == nil {
		return Source{}, ErrNotReady
	}
	s, err := m.probe(ctx, sm.Path)
	if err != nil {
		return Source{}, err
	}
	tl := sm.Item.Timeline
	s.Ref, s.Frames, s.Rate, s.StartFrames, s.DropFrame, s.Rev = ref, tl.DurationFrames, tl.Rate, tl.StartFrames, tl.DropFrame, sm.Item.SourceRev
	s.Title = sm.Item.Title
	if s.Title == "" {
		s.Title = filepath.Base(sm.Path)
	}
	out := s
	out.AssetID = id
	return out, nil
}

// ProbeFile liest die Streams einer Datei (auch einer noch wachsenden).
func ProbeFile(ctx context.Context, ffprobe, path string) (Source, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ffprobe, "-v", "error", "-show_streams", "-of", "json", "file:"+path).Output()
	if err != nil {
		return Source{}, fmt.Errorf("Datei nicht lesbar: %w", err)
	}
	var pr struct {
		Streams []struct {
			Type       string `json:"codec_type"`
			Rate       string `json:"r_frame_rate"`
			Width      int    `json:"width"`
			Height     int    `json:"height"`
			FieldOrder string `json:"field_order"`
			Channels   int    `json:"channels"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &pr); err != nil {
		return Source{}, err
	}
	s := Source{Path: path}
	mono := 0
	for _, st := range pr.Streams {
		switch st.Type {
		case "video":
			if s.HasVideo {
				continue
			}
			s.HasVideo, s.Width, s.Height = true, st.Width, st.Height
			s.Rate = parseRate(st.Rate)
			switch st.FieldOrder {
			case "tt", "tb", "bb", "bt":
				s.Interlaced = true
			}
		case "audio":
			if s.AudioStreams < 2 && st.Channels == 1 {
				mono++
			}
			s.AudioStreams++
		}
	}
	s.MonoPair = mono == 2
	if s.HasVideo && s.Rate.Num <= 0 {
		return Source{}, fmt.Errorf("Bildrate unbekannt")
	}
	return s, nil
}

func parseRate(v string) review.Rate {
	n, d, ok := strings.Cut(v, "/")
	if !ok {
		d = "1"
	}
	num, e1 := strconv.ParseInt(n, 10, 64)
	den, e2 := strconv.ParseInt(d, 10, 64)
	if e1 != nil || e2 != nil || num <= 0 || den <= 0 {
		return review.Rate{}
	}
	return review.Rate{Num: num, Den: den}
}
