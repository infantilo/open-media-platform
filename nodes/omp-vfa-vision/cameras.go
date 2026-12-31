package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	// idleInterval: Takt, solange der Automat ausgeschaltet ist (nur Anzeige und Einrichtung).
	idleInterval = time.Second
	// ownerGone: Meldet sich ein Automat so lange nicht (er tut es alle 5 s), wird für ihn nicht weitergerechnet.
	ownerGone = 20 * time.Second
	// helloEvery: Lebenszeichen; danach wählt jeder Automat genau eine Gesichtserkennung.
	helloEvery   = 2 * time.Second
	helloSubject = "vfa.vision.hello"
)

// cameraSet hält je Automat („owner“) und Kamera eine Erkennungsschleife und gleicht sie mit der zuletzt gemeldeten
// Liste ab: neue Kameras starten, geänderte URLs werden neu aufgebaut, entfallene beendet. Mehrere Studios am selben
// NATS haben getrennte Listen, auch wenn ihre Kameras gleich heißen.
type cameraSet struct {
	ctx      context.Context
	nc       *nats.Conn
	det      *Detector
	id       string // eigene Kennung; eine Vorgabe für eine andere Gesichtserkennung wird nicht ausgeführt
	interval time.Duration
	// slots begrenzt gleichzeitige Erkennungen: viele Kameras sollen den Rechner nicht im selben Moment belasten.
	slots chan struct{}

	mu     sync.Mutex
	owners map[string]*ownerCams
}

type ownerCams struct {
	running map[string]*runningCam
	every   atomic.Int64 // Takt in ns, wirkt ohne Neustart der Schleifen
	seen    time.Time
	fixed   bool // feste Vorgabe aus der Umgebung: läuft nicht ab
}

type runningCam struct {
	url    string
	cancel context.CancelFunc
	done   chan struct{}
}

type camConfig struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

func newCameraSet(ctx context.Context, nc *nats.Conn, det *Detector, id string, interval time.Duration) *cameraSet {
	return &cameraSet{ctx: ctx, nc: nc, det: det, id: id, interval: interval, slots: make(chan struct{}, 2), owners: map[string]*ownerCams{}}
}

// onConfig verarbeitet `{"owner":"…","vision":"…","active":true,"cameras":[{"id":"cam-1","name":"…","url":"http://…/preview"}]}`.
func (s *cameraSet) onConfig(data []byte) {
	c := struct {
		Owner   string      `json:"owner"`
		Vision  string      `json:"vision"`
		Active  bool        `json:"active"`
		Cameras []camConfig `json:"cameras"`
	}{Active: true}
	if json.Unmarshal(data, &c) != nil {
		return
	}
	if c.Vision != "" && c.Vision != s.id {
		c.Cameras = nil // eine andere Gesichtserkennung ist beauftragt
	}
	s.apply(c.Owner, c.Cameras, c.Active, false)
}

func (s *cameraSet) apply(owner string, want []camConfig, active, fixed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.owners[owner]
	if o == nil {
		if len(want) == 0 {
			return
		}
		o = &ownerCams{running: map[string]*runningCam{}, fixed: fixed}
		s.owners[owner] = o
	}
	o.seen = time.Now()
	every := s.interval
	if !active {
		every = max(every, idleInterval)
	}
	o.every.Store(int64(every))
	urls := map[string]camConfig{}
	for _, c := range want {
		if c.ID != "" && c.URL != "" {
			urls[c.ID] = c
		}
	}
	for id, rc := range o.running {
		if c, ok := urls[id]; !ok || c.URL != rc.url {
			rc.cancel()
			<-rc.done
			delete(o.running, id)
			status.remove(camKey{owner, id})
			slog.Info("kamera entfernt", "owner", owner, "camera", id)
		}
	}
	for id, c := range urls {
		key := camKey{owner, id}
		if _, ok := o.running[id]; ok {
			status.rename(key, c.Name)
			continue
		}
		cctx, cancel := context.WithCancel(s.ctx)
		rc := &runningCam{url: c.URL, cancel: cancel, done: make(chan struct{})}
		o.running[id] = rc
		status.add(key, c.Name, c.URL)
		go func() {
			defer close(rc.done)
			s.runCamera(cctx, key, newPreviewSource(c.URL), &o.every)
		}()
		slog.Info("kamera gestartet", "owner", owner, "camera", id, "url", c.URL)
	}
	if len(o.running) == 0 {
		delete(s.owners, owner)
	}
}

// expire beendet die Kameras verstummter Automaten.
func (s *cameraSet) expire(now time.Time) {
	s.mu.Lock()
	var gone []string
	for id, o := range s.owners {
		if !o.fixed && now.Sub(o.seen) > ownerGone {
			gone = append(gone, id)
		}
	}
	s.mu.Unlock()
	for _, id := range gone {
		slog.Info("automat meldet sich nicht mehr", "owner", id)
		s.apply(id, nil, false, false)
	}
}

// housekeeping meldet Lebenszeichen und räumt auf, bis ctx endet.
func (s *cameraSet) housekeeping(workflow string) {
	hello, _ := json.Marshal(map[string]string{"id": s.id, "workflow": workflow})
	t := time.NewTicker(helloEvery)
	defer t.Stop()
	for {
		_ = s.nc.Publish(helloSubject, hello)
		select {
		case <-s.ctx.Done():
			return
		case now := <-t.C:
			s.expire(now)
		}
	}
}

func (s *cameraSet) stopAll() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.owners))
	for id := range s.owners {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.apply(id, nil, false, false)
	}
}
