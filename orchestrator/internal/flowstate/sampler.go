package flowstate

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxlflows"
)

// Interval ist der Abstand zweier Abtastungen.
const Interval = 2 * time.Second

// Flow ist der Stand eines Flows für Diagnose und Leitungen.
type Flow struct {
	ID            string  `json:"flowId"`
	Domain        string  `json:"domain"`
	Format        string  `json:"format,omitempty"`
	Head          uint64  `json:"head"`
	Writer        bool    `json:"writer"`
	LastMoveAgoMs int64   `json:"lastMoveAgoMs"`
	ValidPct      float64 `json:"validPct,omitempty"`
	Media         Media   `json:"media"`
}

type track struct {
	head      uint64
	movedAt   time.Time
	seenMove  bool
	lastRead  uint64
	readAt    time.Time
	ratios    []float64
	published Media
	pending   string // Zustand+Grund, der auf seine Haltezeit wartet
	count     int
	flow      Flow
}

// Probe ist eine Momentaufnahme eines Flows (lokal gelesen oder von einem Host-Agent gemeldet).
type Probe struct {
	ID     string `json:"id"`
	Head   Head   `json:"head"`
	Writer bool   `json:"writer"`
	Bad    bool   `json:"bad,omitempty"`
	Valid  int    `json:"valid,omitempty"`
	Total  int    `json:"total,omitempty"`
	Domain string `json:"-"`
}

// Sampler tastet alle Flows aller Domains ab.
type Sampler struct {
	// Domains liefert die Domain-Verzeichnisse dieses Rechners (Name → Pfad).
	Domains func(context.Context) map[string]string
	// Remote liefert die zuletzt gemeldeten Stände anderer Rechner (darf nil sein).
	Remote func() []Probe
	// Now und Proc sind für Tests austauschbar.
	Now  func() time.Time
	Proc string

	mu     sync.RWMutex
	tracks map[string]*track // Schlüssel: Flow-ID (bei Spiegelung in mehreren Domains zählt der beschriebene)
	last   time.Time
}

// Run tastet ab, bis ctx endet, und ruft nach jeder Abtastung after auf.
func (s *Sampler) Run(ctx context.Context, after func()) {
	t := time.NewTicker(Interval)
	defer t.Stop()
	for {
		s.Sample(ctx)
		if after != nil {
			after()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Sampler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Sample führt eine Abtastung aus.
func (s *Sampler) Sample(ctx context.Context) {
	now := s.now()
	locks := mxlflows.ReadLocks(s.Proc)
	flows := map[string]Probe{}
	// Bei Spiegelung zählt der Flow, den jemand schreibt; lokal vor entfernt.
	add := func(p Probe) {
		if prev, ok := flows[p.ID]; !ok || (!prev.Writer && p.Writer) {
			flows[p.ID] = p
		}
	}
	for name, path := range s.Domains(ctx) {
		entries, err := os.ReadDir(path)
		if err != nil {
			continue
		}
		for _, e := range entries {
			id, ok := strings.CutSuffix(e.Name(), ".mxl-flow")
			if !ok || !e.IsDir() {
				continue
			}
			dir := filepath.Join(path, e.Name())
			head, err := ReadHead(dir)
			p := Probe{ID: id, Domain: name, Head: head, Bad: err != nil, Writer: locks.Held(filepath.Join(dir, "data"))}
			if err == nil && head.Format == FormatVideo && p.Writer && head.Index > 0 {
				p.Valid, p.Total = SampleRing(dir, head)
			}
			add(p)
		}
	}
	if s.Remote != nil {
		for _, p := range s.Remote() {
			add(p)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tracks == nil {
		s.tracks = map[string]*track{}
	}
	s.last = now
	for id := range s.tracks {
		if _, ok := flows[id]; !ok {
			delete(s.tracks, id)
		}
	}
	for id, p := range flows {
		t := s.tracks[id]
		head := p.Head
		var err error
		if p.Bad || head.Format < FormatVideo || head.Format > FormatData {
			err = ErrLayout
		}
		if t == nil {
			t = &track{head: head.Index, movedAt: now, lastRead: head.LastRead, readAt: now, published: Media{State: Unmeasured, Since: now}}
			s.tracks[id] = t
		} else if head.Index != t.head {
			t.head, t.movedAt, t.seenMove = head.Index, now, true
		}
		if head.LastRead != t.lastRead {
			t.lastRead, t.readAt = head.LastRead, now
		}
		o := observation{unread: head.Format == FormatVideo && now.Sub(t.readAt) >= StallAfter, head: head, headErr: err, writer: p.Writer, stillFor: now.Sub(t.movedAt), seenMove: t.seenMove}
		t.flow = Flow{ID: id, Domain: p.Domain, Head: head.Index, Writer: o.writer, LastMoveAgoMs: o.stillFor.Milliseconds()}
		var rate *Rate
		if err == nil {
			t.flow.Format = [...]string{"", "video", "audio", "data"}[head.Format]
			if head.Format == FormatVideo && o.writer && head.Index > 0 && o.stillFor < StallAfter {
				if p.Total >= 3 {
					t.ratios = append(t.ratios, float64(p.Valid)/float64(p.Total))
					t.ratios = t.ratios[max(0, len(t.ratios)-rateSamples):]
				}
			} else {
				t.ratios = nil
			}
			if len(t.ratios) == rateSamples {
				mean := 0.0
				for _, r := range t.ratios {
					mean += r / rateSamples
				}
				t.flow.ValidPct = mean * 100
				rate = &Rate{Nominal: head.Rate(), Effective: float64(int(head.Rate()*mean*10+0.5)) / 10, Basis: "ring"}
			}
		}
		o.ringRatio = t.ratios
		if state, reason, ok := evaluate(o); ok {
			t.apply(state, reason, now)
		}
		t.published.Rate = rate
		t.published.Witness = []string{"head"}
		if rate != nil {
			t.published.Witness = append(t.published.Witness, "ring")
		}
		t.flow.Media = t.published
	}
}

// apply übernimmt einen neuen Zustand erst nach der Haltezeit (Verschlechterung schnell, Besserung zögernder).
func (t *track) apply(state, reason string, now time.Time) {
	if state == t.published.State && reason == t.published.Reason {
		t.pending, t.count = "", 0
		return
	}
	if key := state + "/" + reason; key != t.pending {
		t.pending, t.count = key, 0
	}
	t.count++
	need := improveAfter
	if rank[state] > rank[t.published.State] {
		need = worsenAfter
	}
	// Die erste Aussage gilt sofort; Stillstand hat seine Haltezeit schon in StallAfter.
	if t.published.State == Unmeasured || state == Stalled || t.count >= need {
		t.published = Media{State: state, Reason: reason, Since: now}
		t.pending, t.count = "", 0
	}
}

// Media liefert den Zustand eines Flows; false, wenn er in keiner Domain dieses Rechners liegt.
func (s *Sampler) Media(flowID string) (Media, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tracks[flowID]
	if !ok {
		return Media{}, false
	}
	return t.flow.Media, true
}

// Flows liefert alle Stände, sortiert nach Domain und Flow.
func (s *Sampler) Flows() (time.Time, []Flow) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Flow, 0, len(s.tracks))
	for _, t := range s.tracks {
		out = append(out, t.flow)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain+out[i].ID < out[j].Domain+out[j].ID })
	return s.last, out
}
