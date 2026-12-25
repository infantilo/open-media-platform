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
	window = time.Minute
	// current: ein Verlust in diesem Zeitraum gilt als noch andauernd (drei Meldungen im 5-s-Takt).
	current    = 15 * time.Second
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
	// Bild- und Tonhinweise (billig beim Lesen/Schreiben gemessen); nil = nicht gemessen.
	Content *Content `json:"content,omitempty"`
	Audio   *Audio   `json:"audio,omitempty"`
}

type Content struct {
	DarkPct    int    `json:"darkPct"`
	SameForSec uint64 `json:"sameForSec"`
}

type Audio struct {
	PeakDb       []float64 `json:"peakDb"`
	RmsDb        []float64 `json:"rmsDb"`
	SilentForSec uint64    `json:"silentForSec"`
	Clips        uint64    `json:"clips"`
	Corr         *float64  `json:"corr,omitempty"`
}

func (p Port) lost() uint64 { return p.Missed + p.Rejected + p.Overrun }

// Work ist die Rechenzeit eines Arbeitsschritts je Bild gegen sein Budget.
type Work struct {
	Name     string  `json:"name"`
	BudgetMs float64 `json:"budgetMs"`
	WallP50  float64 `json:"wallP50"`
	WallP99  float64 `json:"wallP99"`
	WallMax  float64 `json:"wallMax"`
}

// NodeWork ist ein Arbeitsschritt mit seinem Node.
type NodeWork struct {
	Node string `json:"node"`
	Work
	// Over: so viele Meldungen in Folge lag der 99-%-Wert über dem Budget.
	Over int `json:"over,omitempty"`
}

type workTrack struct {
	last Work
	at   time.Time
	over int
}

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
	work  map[[2]string]*workTrack
	now   func() time.Time
}

func NewTracker() *Tracker {
	return &Tracker{ports: map[[3]string]*track{}, work: map[[2]string]*workTrack{}, now: time.Now}
}

// Observe wertet ein Bus-Ereignis aus.
func (t *Tracker) Observe(ev sse.Event) {
	node, ok := strings.CutPrefix(ev.Type, "omp.health.")
	if !ok {
		return
	}
	var p struct {
		Ports []Port `json:"ports"`
		Work  []Work `json:"work"`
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
	for _, w := range p.Work {
		k := [2]string{node, w.Name}
		tr := t.work[k]
		if tr == nil {
			tr = &workTrack{}
			t.work[k] = tr
		}
		if tr.last, tr.at = w, now; w.BudgetMs > 0 && w.WallP99 > w.BudgetMs {
			tr.over++
		} else {
			tr.over = 0
		}
	}
	for k, tr := range t.work {
		if now.Sub(tr.at) > staleAfter {
			delete(t.work, k)
		}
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

// Overloaded: Arbeitsschritte eines Nodes, die zweimal in Folge ihr Budget überschritten haben.
func (t *Tracker) Overloaded(node string) (out []Work) {
	for _, w := range t.AllWork() {
		if w.Node == node && w.Over >= 2 {
			out = append(out, w.Work)
		}
	}
	return out
}

// AllWork liefert alle frischen Arbeitsschritte, stabil sortiert.
func (t *Tracker) AllWork() []NodeWork {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []NodeWork{}
	for k, tr := range t.work {
		if t.now().Sub(tr.at) <= staleAfter {
			out = append(out, NodeWork{Node: k[0], Work: tr.last, Over: tr.over})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Node+out[i].Name < out[j].Node+out[j].Name })
	return out
}

// Lost liefert die in der letzten Minute verlorenen Einheiten eines Ports und ob der Verlust noch andauert; ohne frische
// Meldung 0 und false.
func (t *Tracker) Lost(node, dir, flow string) (uint64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tr := t.ports[[3]string{node, dir, flow}]
	if tr == nil || t.now().Sub(tr.at) > staleAfter {
		return 0, false
	}
	n := tr.recent(t.now())
	return n, n > 0 && t.now().Sub(tr.steps[len(tr.steps)-1].at) <= current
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
