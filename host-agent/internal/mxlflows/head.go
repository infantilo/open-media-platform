package mxlflows

// Kopie des Lesers aus orchestrator/internal/flowstate/head.go (eigene Go-Module): Kopfdaten der Flows für die Messung der
// Leitungen. Nur lesend, `access` wird nie geöffnet, es wird nie gesperrt.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Kopf von `<flow>/data` (MXL 1.x, little endian), s. docs/decisions.md 2026-12-25.
const (
	headBytes   = 224
	headVersion = 1
	headSize    = 2048

	FormatVideo = 1
	FormatAudio = 2
	FormatData  = 3

	grainHeadBytes = 28
	grainInvalid   = 1
	maxGrains      = 4096
	// sampleSlots: so viele Ringplätze werden je Abtastung höchstens gelesen (die jüngsten).
	sampleSlots = 8
)

// ErrLayout: der Kopf sieht nicht so aus wie erwartet — dann wird nicht geraten.
var ErrLayout = errors.New("mxlflows: unbekanntes Speicherlayout")

// Head sind die gelesenen Kopfdaten eines Flows.
type Head struct {
	Format     uint32
	RateNum    int64
	RateDen    int64
	GrainCount uint32
	Index      uint64
	// LastRead: letzter Lesezugriff (nur Bild/Daten); nur auf Veränderung prüfen, nie gegen die eigene Uhr rechnen.
	LastRead uint64
}

// Rate: Nennrate in Einheiten je Sekunde (Bilder, Samples).
func (h Head) Rate() float64 { return float64(h.RateNum) / float64(h.RateDen) }

// ReadHead liest den Kopf des Flows im Verzeichnis flowDir (`…/<id>.mxl-flow`).
func ReadHead(flowDir string) (Head, error) {
	b, err := readAt(filepath.Join(flowDir, "data"), headBytes)
	if err != nil {
		return Head{}, err
	}
	le := binary.LittleEndian
	id := strings.TrimSuffix(filepath.Base(flowDir), ".mxl-flow")
	if le.Uint32(b[0:]) != headVersion || le.Uint32(b[4:]) != headSize || fmt.Sprintf("%x-%x-%x-%x-%x", b[8:12], b[12:14], b[14:16], b[16:18], b[18:24]) != strings.ToLower(id) {
		return Head{}, ErrLayout
	}
	h := Head{Format: le.Uint32(b[24:]), RateNum: int64(le.Uint64(b[32:])), RateDen: int64(le.Uint64(b[40:])), Index: le.Uint64(b[200:]), LastRead: le.Uint64(b[216:])}
	if h.Format < FormatVideo || h.Format > FormatData || h.RateNum <= 0 || h.RateDen <= 0 {
		return Head{}, ErrLayout
	}
	if h.Format != FormatAudio {
		if h.GrainCount = le.Uint32(b[152:]); h.GrainCount == 0 || h.GrainCount > maxGrains {
			return Head{}, ErrLayout
		}
	}
	return h, nil
}

// SampleRing sieht in den jüngsten Ringplätzen nach, wie viele Bilder wirklich geschrieben wurden. Ein Platz, den der
// Schreiber gerade für das nächste Bild benutzt, zählt nicht mit.
func SampleRing(flowDir string, h Head) (valid, total int) {
	n := min(uint64(h.GrainCount), sampleSlots)
	for k := uint64(0); k < n && k <= h.Index; k++ {
		idx := h.Index - k
		b, err := readAt(filepath.Join(flowDir, "grains", fmt.Sprintf("data.%d", idx%uint64(h.GrainCount))), grainHeadBytes)
		if err != nil {
			continue
		}
		le := binary.LittleEndian
		got := le.Uint64(b[8:])
		if le.Uint32(b[0:]) != headVersion || got > h.Index {
			continue
		}
		total++
		if got == idx && le.Uint32(b[16:])&grainInvalid == 0 && le.Uint16(b[26:]) == le.Uint16(b[24:]) {
			valid++
		}
	}
	return valid, total
}

func readAt(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, n)
	if _, err := io.ReadFull(f, b); err != nil {
		return nil, ErrLayout
	}
	return b, nil
}

// Probe ist eine Momentaufnahme eines Flows; bewertet wird im Orchestrator.
type Probe struct {
	ID     string `json:"id"`
	Head   Head   `json:"head"`
	Writer bool   `json:"writer"`
	Bad    bool   `json:"bad,omitempty"` // Kopf nicht lesbar
	Valid  int    `json:"valid,omitempty"`
	Total  int    `json:"total,omitempty"`
}

// Probes liest alle Flows einer Domain.
func Probes(domain string, o Options) []Probe {
	entries, err := os.ReadDir(domain)
	if err != nil {
		return nil
	}
	locks := lockHolders(o.proc())
	out := []Probe{}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".mxl-flow")
		if !ok || !e.IsDir() {
			continue
		}
		dir := filepath.Join(domain, e.Name())
		p := Probe{ID: id}
		if fi, err := os.Stat(filepath.Join(dir, "data")); err == nil {
			if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
				p.Writer = len(locks[lockKey{dev: uint64(sys.Dev), ino: sys.Ino}]) > 0
			}
		}
		h, err := ReadHead(dir)
		if p.Head, p.Bad = h, err != nil; err == nil && h.Format == FormatVideo && p.Writer && h.Index > 0 {
			p.Valid, p.Total = SampleRing(dir, h)
		}
		out = append(out, p)
	}
	return out
}
