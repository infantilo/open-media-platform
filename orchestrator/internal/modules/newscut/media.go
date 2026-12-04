package newscut

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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

// errNotReady: die Quelle gibt es, sie ist aber noch nicht schnittfähig.
var errNotReady = errors.New("Quelle noch nicht bereit")

// platformMedia verbindet Eingang (fertige Dateien) und Aufnahmen (wachsende Dateien).
type platformMedia struct {
	review *review.Module
	ingest *ingest.Module
	tools  *tools
}

func (m *platformMedia) List(ctx context.Context, query string) ([]Source, error) {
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

func (m *platformMedia) Resolve(ctx context.Context, ref string) (Source, error) {
	kind, id, _ := strings.Cut(ref, ":")
	switch kind {
	case "asset":
		return m.asset(ctx, ref, id)
	case "rec":
		if m.ingest == nil {
			return Source{}, errNotReady
		}
		j, err := m.ingest.ExternalJob(ctx, id)
		if err != nil {
			return Source{}, err
		}
		switch j.State {
		case ingest.StStarting, ingest.StRecording, ingest.StFinalizing:
			if j.FilePath == "" {
				return Source{}, errNotReady
			}
			if _, err := os.Stat(j.FilePath); err != nil {
				return Source{}, errNotReady
			}
			s, err := m.tools.probe(ctx, j.FilePath)
			if err != nil {
				return Source{}, errNotReady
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
		return Source{}, errNotReady
	}
	return Source{}, fmt.Errorf("%w: unbekannter Quellverweis %q", ErrValidation, ref)
}

func (m *platformMedia) asset(ctx context.Context, ref, id string) (Source, error) {
	sm, err := m.review.ExternalSource(ctx, id)
	if err != nil {
		return Source{}, err
	}
	if sm.Item.Timeline == nil {
		return Source{}, errNotReady
	}
	s, err := m.tools.probe(ctx, sm.Path)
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
