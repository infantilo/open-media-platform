// Package problems hält die anstehenden Probleme der Nodes (z. B. „Bildformat passt nicht“), wie sie im Zustandsereignis
// (omp.health.<id>, Feld problems) gemeldet werden. Anders als ein Alarm-Ereignis bleibt ein Problem sichtbar, bis der Node es
// nicht mehr meldet: an der Kachel, an der Leitung, in der Alarmliste und in der Node-Diagnose.
package problems

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

// EventType wird an die Oberflächen gesendet, sobald sich die Probleme eines Nodes ändern.
const EventType = "node.problem"

// staleAfter: ohne Zustandsereignis (alle 5 s) verfällt die Meldung — der Ausfall selbst wird anderswo gemeldet.
const staleAfter = 30 * time.Second

// Problem: Port ist die ID des betroffenen Ein-/Ausgangs, leer für den ganzen Node.
type Problem struct {
	Port    string `json:"port,omitempty"`
	Message string `json:"message"`
}

type entry struct {
	list []Problem
	at   time.Time
}

type Tracker struct {
	mu    sync.Mutex
	nodes map[string]entry
	now   func() time.Time
}

func NewTracker() *Tracker { return &Tracker{nodes: map[string]entry{}, now: time.Now} }

// Observe wertet ein Bus-Ereignis aus und meldet, ob sich dabei die Probleme eines Nodes geändert haben.
func (t *Tracker) Observe(ev sse.Event) bool {
	id, ok := strings.CutPrefix(ev.Type, "omp.health.")
	if !ok {
		return false
	}
	var p struct {
		Problems []Problem `json:"problems"`
	}
	if json.Unmarshal(ev.Data, &p) != nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	changed := !slices.Equal(t.nodes[id].list, p.Problems)
	if len(p.Problems) == 0 {
		delete(t.nodes, id)
	} else {
		t.nodes[id] = entry{p.Problems, t.now()}
	}
	return changed
}

// Get liefert die anstehenden Probleme eines Nodes (nil: keine).
func (t *Tracker) Get(nodeID string) []Problem {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.nodes[nodeID]
	if !ok || t.now().Sub(e.at) > staleAfter {
		return nil
	}
	return e.list
}
