package newscut

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

type tools struct{ ffmpeg, ffprobe string }

func newTools(ffmpeg, ffprobe string) *tools {
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	if ffprobe == "" {
		ffprobe = "ffprobe"
	}
	return &tools{ffmpeg: ffmpeg, ffprobe: ffprobe}
}

// probe liest die Streams einer Datei (auch einer noch wachsenden).
func (t *tools) probe(ctx context.Context, path string) (Source, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, t.ffprobe, "-v", "error", "-show_streams", "-of", "json", "file:"+path).Output()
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

func (t *tools) run(ctx context.Context, args []string) error {
	cmd := exec.CommandContext(ctx, t.ffmpeg, args...)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if len(msg) > 600 {
			msg = msg[len(msg)-600:]
		}
		return fmt.Errorf("ffmpeg: %w: %s", err, msg)
	}
	return nil
}

// stereoSource liefert den Filteranfang, der aus Eingang n ein Stereosignal (48 kHz) mit Beginn bei 0 macht.
// Genommen werden die ersten beiden Monospuren, sonst die erste Tonspur.
func stereoSource(n int, s Source) string {
	const tail = "aresample=48000:async=1:first_pts=0,aformat=sample_fmts=fltp:channel_layouts=stereo"
	if s.MonoPair {
		return fmt.Sprintf("[%d:a:0][%d:a:1]amerge=inputs=2,%s", n, n, tail)
	}
	return fmt.Sprintf("[%d:a:0]%s", n, tail)
}
