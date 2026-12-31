// omp-vfa-vision zählt Gesichter je Kamera und meldet Position und Größe per
// NATS (`vfa.vision.state`) an omp-vfa. Es bestimmt keine Identitäten.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	subject       = "vfa.vision.state"
	configSubject = "vfa.vision.config"
	// defaultIntervalMs: omp-vfa überbrückt 1,5 s ohne Treffer; zwei Bilder je Sekunde reichen dafür.
	defaultIntervalMs = 500
)

// State ist die NATS-Nachricht je Kamera und Abtastung.
type State struct {
	Owner    string `json:"owner,omitempty"` // Automat, für den die Kamera läuft
	CameraID string `json:"camera_id"`
	Faces    []Face `json:"faces"`
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	natsURL := env("OMP_NATS_URL", "nats://localhost:4222")
	interval := time.Duration(envInt("OMP_VFA_INTERVAL_MS", defaultIntervalMs)) * time.Millisecond
	minQ := float32(envInt("OMP_VFA_MIN_QUALITY", 5))
	// Format: "cam-1=http://host:port/preview,cam-2=…"
	cams := parseCameras(env("OMP_VFA_CAMERAS", ""))
	sim := env("OMP_VFA_SIM", "") == "1"

	det, err := NewDetector(minQ)
	if err != nil {
		slog.Error("detektor", "error", err)
		os.Exit(1)
	}
	nc, err := nats.Connect(natsURL, nats.MaxReconnects(-1), nats.ReconnectWait(2*time.Second))
	if err != nil {
		slog.Error("nats", "error", err)
		os.Exit(1)
	}
	defer nc.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var wg sync.WaitGroup
	if sim {
		wg.Add(1)
		go func() { defer wg.Done(); runSim(ctx, nc, interval) }()
	}
	// Kameras kommen normalerweise von omp-vfa (`vfa.vision.config`); die
	// Umgebungsvariable bleibt als feste Vorgabe für Tests ohne omp-vfa.
	set := newCameraSet(ctx, nc, det, env("OMP_INSTANCE_ID", "vision"), interval)
	set.apply("", cams, true, true)
	if _, err := nc.Subscribe(configSubject, func(m *nats.Msg) { set.onConfig(m.Data) }); err != nil {
		slog.Error("nats subscribe", "error", err)
		os.Exit(1)
	}
	go set.housekeeping(env("OMP_WORKFLOW_ID", ""))
	slog.Info("omp-vfa-vision läuft", "intervall", interval, "sim", sim)
	serveNode(ctx, natsURL)
	wg.Wait()
	set.stopAll()
}

// runCamera: Bild holen → Gesichter → publizieren. Eine Kamera ohne Bild
// (Quelle weg) meldet nichts statt „0 Gesichter“, damit omp-vfa den Ausfall
// vom leeren Bild unterscheiden kann (Zustand läuft dort nach Zeit ab).
func (s *cameraSet) runCamera(ctx context.Context, key camKey, src FrameSource, every *atomic.Int64) {
	failing := false
	var last []byte
	var faces []Face
	next := time.Now()
	for {
		// Fester Takt; nach einem langsamen Bild wird nicht nachgeholt.
		next = next.Add(time.Duration(every.Load()))
		if now := time.Now(); next.Before(now) {
			next = now
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
		data, err := src.Frame(ctx)
		if err == nil && (last == nil || !bytes.Equal(data, last)) { // Standbild: Ergebnis gilt weiter
			s.slots <- struct{}{}
			faces, err = s.det.DetectJPEG(data)
			<-s.slots
			last = data
		}
		if err == nil {
			failing = false
			status.report(key, faces, nil)
			publish(s.nc, State{Owner: key.owner, CameraID: key.id, Faces: faces})
			continue
		}
		last = nil
		if ctx.Err() != nil {
			return
		}
		status.report(key, nil, err)
		if !failing {
			slog.Warn("kamera ohne Bild", "owner", key.owner, "camera", key.id, "error", err)
			failing = true
		}
	}
}

func publish(nc *nats.Conn, s State) {
	if s.Faces == nil {
		s.Faces = []Face{}
	}
	if nc == nil {
		return // Test ohne NATS
	}
	b, _ := json.Marshal(s)
	if err := nc.Publish(subject, b); err != nil {
		slog.Warn("publish", "error", err)
	}
}

// runSim ersetzt die Kameras durch ein Drehbuch (Inbetriebnahme ohne Studio):
// zwei Kameras, die Person wandert alle 6 s von Kamera 1 zu Kamera 2.
func runSim(ctx context.Context, nc *nats.Conn, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for n := 0; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		onFirst := (n*int(every/time.Millisecond)/6000)%2 == 0
		a, b := []Face{}, []Face{}
		if onFirst {
			a = []Face{{CenterX: 0.25, CenterY: 0.4, SizePercent: 15}}
		} else {
			b = []Face{{CenterX: 0.7, CenterY: 0.4, SizePercent: 22}}
		}
		publish(nc, State{CameraID: "cam-1", Faces: a})
		publish(nc, State{CameraID: "cam-2", Faces: b})
	}
}

func parseCameras(s string) []camConfig {
	var out []camConfig
	for _, part := range strings.Split(s, ",") {
		id, url, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && id != "" && url != "" {
			out = append(out, camConfig{ID: id, URL: url})
		}
	}
	return out
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil && n > 0 {
		return n
	}
	return def
}
