package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

// degraded.go: Aussetzer-Signal für den Sendeschutz der Job-Ausführung (jobrun.Dispatcher.Degraded): auf welchem Host hat
// gerade ein Live-Node Probleme? Quellen: media_ready fällt auf false (nachdem es true war) und auf dem
// Orchestrator-Rechner anhaltend zu späte MXL-Leser.

const (
	// degradedAfter: kurze Lücken (Umschaltung, Neustart) zählen nicht.
	degradedAfter = 5 * time.Second
	// degradedFor: so lange nach Beginn gilt das Signal. Bleibt der Node danach ohne Medien (Quelle gestoppt, Kabel),
	// liegt es nicht an den Jobs — sie dürfen den Host wieder nutzen, statt endlos abgebrochen zu werden.
	degradedFor = 60 * time.Second
)

type degradedNode struct {
	everReady bool
	since     time.Time // Beginn von media_ready=false, null = bereit
}

type degradedTracker struct {
	mu    sync.Mutex
	nodes map[string]*degradedNode // Node-ID
	late  map[string]time.Time     // Host-ID → zuletzt zu später Leser
	now   func() time.Time
	// hostOfNode liefert den Host, auf dem der Node läuft ("local" = Orchestrator-Rechner).
	hostOfNode func(nodeID string) (string, bool)
}

func newDegradedTracker(hostOfNode func(string) (string, bool)) *degradedTracker {
	return &degradedTracker{nodes: map[string]*degradedNode{}, late: map[string]time.Time{}, now: time.Now, hostOfNode: hostOfNode}
}

func (t *degradedTracker) run(ctx context.Context, hub *sse.Hub) {
	ch, cancel := hub.Subscribe()
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			t.observe(ev)
		}
	}
}

func (t *degradedTracker) observe(ev sse.Event) {
	id, ok := strings.CutPrefix(ev.Type, "omp.health.")
	if !ok {
		return
	}
	var p struct {
		MediaReady *bool `json:"media_ready"`
	}
	if json.Unmarshal(ev.Data, &p) != nil || p.MediaReady == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.nodes[id]
	if n == nil {
		n = &degradedNode{}
		t.nodes[id] = n
	}
	switch {
	case *p.MediaReady:
		n.everReady, n.since = true, time.Time{}
	case n.everReady && n.since.IsZero():
		n.since = t.now()
	}
}

// lateReader meldet einen anhaltend zu späten Leser auf hostID.
func (t *degradedTracker) lateReader(hostID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.late[hostID] = t.now()
}

// Degraded meldet, ob auf hostID gerade ein Live-Node Aussetzer hat.
func (t *degradedTracker) Degraded(hostID string) bool {
	now := t.now()
	t.mu.Lock()
	if at, ok := t.late[hostID]; ok && now.Sub(at) < degradedFor {
		t.mu.Unlock()
		return true
	}
	var ids []string
	for id, n := range t.nodes {
		if age := now.Sub(n.since); !n.since.IsZero() && age >= degradedAfter && age < degradedFor {
			ids = append(ids, id)
		}
	}
	t.mu.Unlock()
	for _, id := range ids {
		if h, ok := t.hostOfNode(id); ok && h == hostID {
			return true
		}
	}
	return false
}
