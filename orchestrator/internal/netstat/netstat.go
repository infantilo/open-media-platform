// Package netstat merkt sich je Node die zuletzt gemeldeten Netz-Messwerte (Health-Ereignis omp.health.<id>, Feld `net`;
// Kapitel 115: ST 2022-7 je Weg). Es wird nichts bewertet und nichts gespeichert: Zustand und Zahlen kommen vom Node.
package netstat

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

// StaleAfter: so lange ohne Meldung, dann gilt der Eintrag als veraltet und verschwindet (Node beendet oder stumm).
const StaleAfter = 30 * time.Second

// Leg sind die Zähler eines Weges seit Start des Node-Prozesses.
type Leg struct {
	Up        bool   `json:"up"`
	Packets   uint64 `json:"packets"`
	Lost      uint64 `json:"lost"`
	Reordered uint64 `json:"reordered"`
	Restarts  uint64 `json:"restarts"`
}

// Essence ist der Redundanzstand einer Essenz eines Nodes.
type Essence struct {
	NodeID       string `json:"nodeId"`
	Node         string `json:"node"`
	Essence      string `json:"essence"` // video | audio
	State        string `json:"state"`   // Protected | Degraded | SingleA | SingleB | Down
	SSRCMismatch bool   `json:"ssrcMismatch"`
	// Laufzeit Weg B − A in Mikrosekunden; nil = in diesem Takt nicht gemessen.
	DiffDelayUs    *int64 `json:"diffDelayUs"`
	DiffDelayMinUs *int64 `json:"diffDelayMinUs"`
	DiffDelayMaxUs *int64 `json:"diffDelayMaxUs"`
	LegA           Leg    `json:"legA"`
	LegB           Leg    `json:"legB"`
}

type entry struct {
	at   time.Time
	list []Essence
	ptp  *PTPNode
}

// Store ist nebenläufig sicher.
type Store struct {
	mu    sync.Mutex
	nodes map[string]entry
	now   func() time.Time
}

// New legt einen leeren Speicher an.
func New() *Store { return &Store{nodes: map[string]entry{}, now: time.Now} }

// Observe wertet ein Bus-Ereignis aus; alles außer Health-Ereignissen mit `net.redundancy` wird übergangen.
func (s *Store) Observe(ev sse.Event) {
	const prefix = "omp.health."
	if !strings.HasPrefix(ev.Type, prefix) {
		return
	}
	var p struct {
		Label string `json:"label"`
		Net   *struct {
			Redundancy map[string]Essence `json:"redundancy"`
			PTP        *PTPNode           `json:"ptp"`
		} `json:"net"`
	}
	if json.Unmarshal(ev.Data, &p) != nil || p.Net == nil {
		return
	}
	id := strings.TrimPrefix(ev.Type, prefix)
	var list []Essence
	for _, name := range []string{"video", "audio"} {
		if e, ok := p.Net.Redundancy[name]; ok {
			e.NodeID, e.Node, e.Essence = id, p.Label, name
			list = append(list, e)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Net.PTP != nil {
		p.Net.PTP.NodeID, p.Net.PTP.Node = id, p.Label
	}
	s.nodes[id] = entry{at: s.now(), list: list, ptp: p.Net.PTP}
}

// Snapshot liefert alle aktuellen Einträge, stabil nach Node-Name, Node-ID und Essenz (Video zuerst).
func (s *Store) Snapshot() []Essence {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Essence{}
	for id, e := range s.nodes {
		if s.now().Sub(e.at) > StaleAfter {
			delete(s.nodes, id)
			continue
		}
		out = append(out, e.list...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Node != b.Node {
			return a.Node < b.Node
		}
		if a.NodeID != b.NodeID {
			return a.NodeID < b.NodeID
		}
		return a.Essence > b.Essence
	})
	return out
}
