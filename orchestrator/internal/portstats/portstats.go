// Package portstats wertet die Zähler je Ein-/Ausgang aus dem Health-Ereignis der Nodes aus (`ports`). Die Zähler laufen
// seit Prozessstart; ausgewertet wird der Zuwachs der letzten Minute. Ein kleinerer Wert als zuvor ist ein Neustart.
package portstats

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

const (
	window     = time.Minute
	staleAfter = 30 * time.Second
)

// Port sind die gemeldeten Zählerstände.
type Port struct {
	Dir       string `json:"dir"`
	Flow      string `json:"flow"`
	Units     uint64 `json:"units"`
	Missed    uint64 `json:"missed"`
	Rejected  uint64 `json:"rejected"`
	Overrun   uint64 `json:"overrun"`
	SkippedOk uint64 `json:"skippedOk"`
	LastAgoMs uint64 `json:"lastAgoMs,omitempty"`
}

func (p Port) lost() uint64 { return p.Missed + p.Rejected + p.Overrun }

type step struct {
	at   time.Time
	lost uint64 // Zuwachs seit der vorigen Meldung
}

type track struct {
	last  Port
	at    time.Time
	steps []step
}

// NodePort ist ein Port mit seinem Node.
type NodePort struct {
	Node string `json:"node"`
	Port
	Lost1m uint64 `json:"lost1m"`
}

type Tracker struct {
	mu    sync.Mutex
	ports map[[3]string]*track // Node, Richtung, Flow
	now   func() time.Time
}

func NewTracker() *Tracker { return &Tracker{ports: map[[3]string]*track{}, now: time.Now} }

// Observe wertet ein Bus-Ereignis aus.
func (t *Tracker) Observe(ev sse.Event) {
	node, ok := strings.CutPrefix(ev.Type, "omp.health.")
	if !ok {
		return
	}
	var p struct {
		Ports []Port `json:"ports"`
	}
	if json.Unmarshal(ev.Data, &p) != nil {
		return
	}
	now := t.now()
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, port := range p.Ports {
		k := [3]string{node, port.Dir, port.Flow}
		tr := t.ports[k]
		if tr == nil {
			tr = &track{}
			t.ports[k] = tr
		} else if port.lost() > tr.last.lost() && port.Units >= tr.last.Units {
			tr.steps = append(tr.steps, step{now, port.lost() - tr.last.lost()})
		}
		tr.last, tr.at = port, now
	}
	for k, tr := range t.ports {
		if now.Sub(tr.at) > staleAfter {
			delete(t.ports, k)
		}
	}
}

func (tr *track) recent(now time.Time) (n uint64) {
	for len(tr.steps) > 0 && now.Sub(tr.steps[0].at) > window {
		tr.steps = tr.steps[1:]
	}
	for _, s := range tr.steps {
		n += s.lost
	}
	return n
}

// Lost liefert die in der letzten Minute verlorenen Einheiten eines Ports; false ohne (frische) Meldung.
func (t *Tracker) Lost(node, dir, flow string) (uint64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tr := t.ports[[3]string{node, dir, flow}]
	if tr == nil || t.now().Sub(tr.at) > staleAfter {
		return 0, false
	}
	return tr.recent(t.now()), true
}

// All liefert alle frischen Ports, stabil sortiert.
func (t *Tracker) All() []NodePort {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []NodePort{}
	for k, tr := range t.ports {
		if t.now().Sub(tr.at) <= staleAfter {
			out = append(out, NodePort{Node: k[0], Port: tr.last, Lost1m: tr.recent(t.now())})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.Node+a.Dir+a.Flow < b.Node+b.Dir+b.Flow
	})
	return out
}
