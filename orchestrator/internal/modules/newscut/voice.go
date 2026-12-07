package newscut

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/tracing"
)

// Voice-over: im Browser aufgenommen, als WAV (48 kHz, Mono → Stereo beim Mischen) im Datenverzeichnis abgelegt.

const maxVoiceBytes = 64 << 20

// voiceLoudnorm: Lautheitsziel der Voice-over-Aufnahmen (ITU-R BS.1770 / EBU R 128).
const voiceLoudnorm = "loudnorm=I=-23:TP=-2:LRA=11"

type voiceMeta struct {
	Frames int64       `json:"frames"`
	Rate   review.Rate `json:"rate"`
	// Normalized: Lautheit angeglichen (voiceLoudnorm). Ältere Aufnahmen ohne den Vermerk werden beim ersten Zugriff angeglichen.
	Normalized bool `json:"normalized,omitempty"`
}

type voiceStore struct {
	dir   string
	tools *tools
	mu    sync.Mutex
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
	if err := v.tools.run(ctx, callerRender, "News Cut: Voice-over aufbereiten", []string{"-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file", "-f", format, "-i", "file:" + tmp,
		// Lautheit angleichen (EBU R 128: −23 LUFS, True Peak ≤ −2 dBTP): Browser-Mikrofone liefern ohne Pegelautomatik
		// oft 10 dB und mehr unter dem O-Ton — dann ist der Sprecher in der Mischung kaum zu hören.
		"-vn", "-af", voiceLoudnorm, "-ac", "1", "-ar", "48000", "-c:a", "pcm_s16le", wav}); err != nil {
		return Source{}, fmt.Errorf("%w: Aufnahme nicht lesbar (%v)", ErrValidation, err)
	}
	st, err := os.Stat(wav)
	if err != nil {
		return Source{}, err
	}
	smp := max(0, (st.Size()-78)/2) // abzüglich WAV-Kopf (höchstens wenige Dutzend Bytes)
	m := voiceMeta{Frames: smp * rate.Num / (48000 * rate.Den), Rate: rate, Normalized: true}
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
	if !m.Normalized {
		v.normalize(id, m)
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

// normalize gleicht eine ältere Aufnahme nachträglich an (gleiche Länge: Schnitte bleiben bildgenau). Schlägt es fehl,
// bleibt die Datei unverändert und es wird beim nächsten Zugriff erneut versucht.
func (v *voiceStore) normalize(id string, m voiceMeta) {
	v.mu.Lock()
	defer v.mu.Unlock()
	metaPath, wav := filepath.Join(v.dir, id+".json"), filepath.Join(v.dir, id+".wav")
	if b, err := os.ReadFile(metaPath); err == nil {
		var now voiceMeta
		if json.Unmarshal(b, &now) == nil && now.Normalized {
			return // inzwischen von einem anderen Aufruf erledigt
		}
	}
	tmp := filepath.Join(v.dir, id+".norm.wav")
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := v.tools.run(ctx, callerRender, "News Cut: Voice-over angleichen", []string{"-nostdin", "-v", "error", "-y", "-i", "file:" + wav, "-af", voiceLoudnorm,
		"-ac", "1", "-ar", "48000", "-c:a", "pcm_s16le", "file:" + tmp}); err != nil {
		slog.Warn("newscut: Voice-over nicht angeglichen", "id", id, "error", err)
		return
	}
	if err := os.Rename(tmp, wav); err != nil {
		return
	}
	m.Normalized = true
	if b, err := json.Marshal(m); err == nil {
		_ = os.WriteFile(metaPath, b, 0o644)
	}
}
