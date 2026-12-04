package newscut

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/tracing"
)

// Voice-over: im Browser aufgenommen, als WAV (48 kHz, Mono → Stereo beim Mischen) im Datenverzeichnis abgelegt.

const maxVoiceBytes = 64 << 20

type voiceMeta struct {
	Frames int64       `json:"frames"`
	Rate   review.Rate `json:"rate"`
}

type voiceStore struct {
	dir   string
	tools *tools
}

func validVoiceID(id string) bool {
	return len(id) > 0 && len(id) <= 64 && strings.Trim(id, "0123456789abcdefABCDEF-") == ""
}

// Add wandelt die hochgeladene Aufnahme in WAV und liefert den Quellverweis.
func (v *voiceStore) Add(ctx context.Context, body io.Reader, rate review.Rate) (Source, error) {
	if err := os.MkdirAll(v.dir, 0o755); err != nil {
		return Source{}, err
	}
	id := tracing.NewID()
	tmp := filepath.Join(v.dir, id+".upload")
	defer os.Remove(tmp)
	f, err := os.Create(tmp)
	if err != nil {
		return Source{}, err
	}
	n, err := io.Copy(f, io.LimitReader(body, maxVoiceBytes+1))
	f.Close()
	if err != nil {
		return Source{}, err
	}
	if n == 0 || n > maxVoiceBytes {
		return Source{}, fmt.Errorf("%w: Aufnahme leer oder größer als %d MB", ErrValidation, maxVoiceBytes>>20)
	}
	// Das Format wird am Dateianfang bestimmt und ffmpeg vorgegeben: sonst könnte eine hochgeladene Wiedergabeliste
	// andere Dateien des Rechners einbinden.
	format, err := audioContainer(tmp)
	if err != nil {
		return Source{}, err
	}
	wav := filepath.Join(v.dir, id+".wav")
	if err := v.tools.run(ctx, []string{"-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file", "-f", format, "-i", "file:" + tmp,
		"-vn", "-ac", "1", "-ar", "48000", "-c:a", "pcm_s16le", wav}); err != nil {
		return Source{}, fmt.Errorf("%w: Aufnahme nicht lesbar (%v)", ErrValidation, err)
	}
	st, err := os.Stat(wav)
	if err != nil {
		return Source{}, err
	}
	smp := max(0, (st.Size()-78)/2) // abzüglich WAV-Kopf (höchstens wenige Dutzend Bytes)
	m := voiceMeta{Frames: smp * rate.Num / (48000 * rate.Den), Rate: rate}
	if m.Frames < 1 {
		_ = os.Remove(wav)
		return Source{}, fmt.Errorf("%w: Aufnahme kürzer als ein Bild", ErrValidation)
	}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(v.dir, id+".json"), b, 0o644); err != nil {
		return Source{}, err
	}
	return v.Resolve("vo:" + id)
}

func (v *voiceStore) Resolve(ref string) (Source, error) {
	id := strings.TrimPrefix(ref, "vo:")
	if !validVoiceID(id) {
		return Source{}, fmt.Errorf("%w: unbekannte Aufnahme", ErrValidation)
	}
	b, err := os.ReadFile(filepath.Join(v.dir, id+".json"))
	if err != nil {
		return Source{}, ErrNotFound
	}
	var m voiceMeta
	if err := json.Unmarshal(b, &m); err != nil {
		return Source{}, err
	}
	return Source{Ref: ref, Title: "Voice-over", Frames: m.Frames, Rate: m.Rate, AudioStreams: 1, Path: filepath.Join(v.dir, id+".wav"), Rev: id}, nil
}

// audioContainer erkennt die Aufnahmeformate der Browser.
func audioContainer(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 12)
	_, _ = io.ReadFull(f, head)
	switch {
	case string(head[:4]) == "\x1a\x45\xdf\xa3":
		return "matroska", nil // WebM
	case string(head[:4]) == "OggS":
		return "ogg", nil
	case string(head[4:8]) == "ftyp":
		return "mp4", nil
	case string(head[:4]) == "RIFF" && string(head[8:]) == "WAVE":
		return "wav", nil
	}
	return "", fmt.Errorf("%w: unbekanntes Audioformat", ErrValidation)
}
