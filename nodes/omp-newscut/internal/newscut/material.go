package newscut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Source ist schnittfähiges Material, wie die Materialschnittstelle der Plattform es meldet (`GET /api/v1/material/sources/{ref}`,
// Vertrag docs/contracts/CONTRACT-NEWSCUT.md §4.1) — mit den Feldern, die ein Render später ohne Rückfrage braucht. Das Ergebnis
// einer Auflösung wird mit dem Auftrag gespeichert (`Render.Sources`): ein Render läuft Minuten nach der Anfrage, wenn die Vollmacht
// der Person längst abgelaufen ist.
type Source struct {
	Ref          string `json:"ref"`
	Title        string `json:"title"`
	Growing      bool   `json:"growing,omitempty"`
	Frames       int64  `json:"frames"`
	Rate         Rate   `json:"rate"`
	StartFrames  int64  `json:"startFrames,omitempty"`
	DropFrame    bool   `json:"dropFrame,omitempty"`
	HasVideo     bool   `json:"hasVideo"`
	AudioStreams int    `json:"audioStreams"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	Interlaced   bool   `json:"interlaced,omitempty"`
	// Die folgenden Felder kommen aus `access`, nicht aus `source`; sie gehen nie zum Browser (nur `stored` schreibt sie auf die Platte).
	MonoPair bool   `json:"-"`
	Path     string `json:"-"`
	Rev      string `json:"-"`
	AssetID  string `json:"-"`
}

// stored: ein Quellenstand mit allen Feldern, so wie er mit einem Auftrag auf die Platte geht.
type stored struct {
	Source
	MonoPairD bool   `json:"monoPair,omitempty"`
	PathD     string `json:"path,omitempty"`
	RevD      string `json:"rev,omitempty"`
	AssetIDD  string `json:"assetId,omitempty"`
}

func storeSources(m map[string]Source) map[string]stored {
	out := make(map[string]stored, len(m))
	for k, s := range m {
		out[k] = stored{Source: s, MonoPairD: s.MonoPair, PathD: s.Path, RevD: s.Rev, AssetIDD: s.AssetID}
	}
	return out
}

func loadSources(m map[string]stored) map[string]Source {
	out := make(map[string]Source, len(m))
	for k, s := range m {
		s.Source.MonoPair, s.Source.Path, s.Source.Rev, s.Source.AssetID = s.MonoPairD, s.PathD, s.RevD, s.AssetIDD
		out[k] = s.Source
	}
	return out
}

// ErrNotReady: die Quelle gibt es, sie ist aber noch nicht schnittfähig.
var ErrNotReady = errors.New("Quelle noch nicht bereit")
var errNotReady = ErrNotReady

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

func parseRate(v string) Rate {
	n, d, ok := strings.Cut(v, "/")
	if !ok {
		d = "1"
	}
	num, e1 := strconv.ParseInt(n, 10, 64)
	den, e2 := strconv.ParseInt(d, 10, 64)
	if e1 != nil || e2 != nil || num <= 0 || den <= 0 {
		return Rate{}
	}
	return Rate{Num: num, Den: den}
}
