package mcr

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// Tally-gesteuerte Fehlererkennung: Mit `monitoring.activation = onAir` ruht die Signalprüfung der Scopes, bis irgendein
// Tally-Geber außerhalb des MCR eine Leitung des Events auf Sendung meldet. Alarme des Normalizers und der Datenspur sind davon
// nicht betroffen. Im Zweifel (Stand unbekannt) ist die Prüfung aktiv.

const (
	ActivationAlways = "always"
	ActivationOnAir  = "onAir"

	// tallyGrace: nach dem Start gilt die Prüfung als aktiv, bis alle Geber ihren Stand gemeldet haben (alle 10 s, OMP-Vorgabe).
	tallyGrace = 25 * time.Second
	// tallyOffHold: so lange nach dem letzten „on“ bleibt die Prüfung aktiv, damit kurze Schnitte sie nicht an- und abschalten.
	tallyOffHold = 10 * time.Second
)

// TallyBoard: Zustand je Quelle (Node-ID) und Geber, wie `ui/graph/tally-logic.ts`.
type TallyBoard struct {
	mu     sync.Mutex
	givers map[string]map[string]bool // Quelle → Geber
	since  time.Time
	now    func() time.Time
}

func NewTallyBoard() *TallyBoard {
	return &TallyBoard{givers: map[string]map[string]bool{}, since: time.Now(), now: time.Now}
}

// Apply übernimmt ein Ereignis `omp.tally.<target>`.
func (b *TallyBoard) Apply(target, giver string, on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.set(target, giver, on)
}

func (b *TallyBoard) set(target, giver string, on bool) {
	if on {
		if b.givers[target] == nil {
			b.givers[target] = map[string]bool{}
		}
		b.givers[target][giver] = true
		return
	}
	delete(b.givers[target], giver)
	if len(b.givers[target]) == 0 {
		delete(b.givers, target)
	}
}

// Snapshot ersetzt alles, was ein Geber auf Sendung hat (`omp.tallystate.<giver>`).
func (b *TallyBoard) Snapshot(giver string, on []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for target := range b.givers {
		if !slices.Contains(on, target) {
			b.set(target, giver, false)
		}
	}
	for _, target := range on {
		b.set(target, giver, true)
	}
}

// Givers nennt die Geber, die eine Quelle auf Sendung haben ("" = unbenannt).
func (b *TallyBoard) Givers(target string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for g := range b.givers[target] {
		out = append(out, g)
	}
	return out
}

// Settled: true, sobald alle Geber ihren Stand gemeldet haben konnten.
func (b *TallyBoard) Settled() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.settled()
}

func (b *TallyBoard) settled() bool { return b.now().Sub(b.since) >= tallyGrace }

// Ingest liest ein Bus-Ereignis; andere Ereignisse werden übergangen.
func (b *TallyBoard) Ingest(ev sse.Event) {
	if target, ok := strings.CutPrefix(ev.Type, "omp.tally."); ok {
		var p struct {
			On  *bool  `json:"on"`
			Src string `json:"src"`
		}
		if json.Unmarshal(ev.Data, &p) == nil && p.On != nil {
			b.Apply(target, p.Src, *p.On)
		}
		return
	}
	if giver, ok := strings.CutPrefix(ev.Type, "omp.tallystate."); ok {
		var p struct {
			On []string `json:"on"`
		}
		if json.Unmarshal(ev.Data, &p) == nil {
			b.Snapshot(giver, p.On)
		}
	}
}

// Watch hört den Bus ab, bis ctx endet.
func (b *TallyBoard) Watch(ctx context.Context, hub Subscriber) {
	ch, cancel := hub.Subscribe()
	defer cancel()
	b.mu.Lock()
	b.since = b.now()
	b.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b.Ingest(ev)
		}
	}
}

// ArmedParams: Scope-Parameter je nach Aktivierung. Ruht die Prüfung, steht das Profil auf `off`; beim Wiedereinschalten muss
// das Profil ausdrücklich gesetzt werden, auch wenn keines gewählt ist.
func ArmedParams(c MonCfg, armed bool) []ParamSet {
	if c.Activation != ActivationOnAir {
		return c.ScopeParams()
	}
	if !armed {
		return []ParamSet{{"qc.profile", "off"}}
	}
	if c.Profile == "" {
		c.Profile = "standard"
	}
	return c.ScopeParams()
}

type armState struct {
	armed  bool
	lastOn time.Time
	onAir  []string // IDs der Leitungen auf Sendung
}

// armed: ohne Eintrag (Aktivierung „immer“, noch nicht abgeglichen, Folge-Instanz) ist die Prüfung aktiv.
func (rt *Runtime) armed(eventID string) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	a, ok := rt.arm[eventID]
	return !ok || a.armed
}

// onAirLines nennt die Leitungen des Events, die ein fremder Geber auf Sendung hat: geprüft werden alle Instanzen der Leitung und
// bei vorhandenen Quellen deren Nodes. Geber des MCR selbst (Event-Workflow, Alarm-PiP, Abhörstation) zählen nicht — sonst
// schaltete das Alarm-PiP die Leitung auf Sendung.
func (rt *Runtime) onAirLines(e Event, wf workflows.Workflow, roles map[string]LineRoles) []string {
	foreign := func(giver string) bool {
		if giver == "" {
			return true
		}
		if rt.NodeAlive != nil && !rt.NodeAlive(giver) {
			return false // verschwundener Geber
		}
		if rt.Resolve == nil {
			return true
		}
		wid, _, ok := rt.Resolve(giver)
		if !ok {
			return true
		}
		if wid == e.WorkflowID {
			return false
		}
		w, err := rt.Wf.Get(wid)
		return err != nil || !strings.HasPrefix(w.Definition.Description, MonPrefix)
	}
	out := []string{}
	for _, l := range e.Lines {
		lr, ok := roles[l.ID]
		if !ok {
			continue
		}
		var targets []string
		names := []string{lr.Input, lr.Normalizer, lr.VideoOut(), lr.AudioOut()}
		for _, sr := range lr.ChainRoles() {
			names = append(names, sr.Role)
		}
		for _, role := range names {
			if inst := instanceOf(wf, role); inst != "" && rt.Monitor != nil {
				if node, ok := rt.Monitor.NodeID(inst); ok {
					targets = append(targets, node)
				}
			}
		}
		if ex := ExistingSourceOf(l); ex != nil {
			targets = append(targets, ex.NodeID, ex.VideoNodeID, ex.AudioNodeID)
		}
		if slices.ContainsFunc(targets, func(t string) bool { return t != "" && slices.ContainsFunc(rt.Tally.Givers(t), foreign) }) {
			out = append(out, l.ID)
		}
	}
	return out
}

// updateArming bestimmt, ob die Signalprüfung des Events jetzt läuft.
func (rt *Runtime) updateArming(e Event, wf workflows.Workflow, roles map[string]LineRoles) bool {
	if mustMon(e).Activation != ActivationOnAir || rt.Tally == nil {
		rt.mu.Lock()
		delete(rt.arm, e.ID)
		rt.mu.Unlock()
		return true
	}
	lines := rt.onAirLines(e, wf, roles)
	now := rt.Tally.now()
	settled := rt.Tally.settled()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	a := rt.arm[e.ID]
	if len(lines) > 0 {
		a.lastOn = now
	}
	a.onAir = lines
	a.armed = !settled || (!a.lastOn.IsZero() && now.Sub(a.lastOn) < tallyOffHold) || len(lines) > 0
	if rt.arm == nil {
		rt.arm = map[string]armState{}
	}
	rt.arm[e.ID] = a
	return a.armed
}

// fromScope: stammt die Meldung von einem Überwachungs-Scope?
func (rt *Runtime) fromScope(nodeID string) bool {
	if rt.Resolve == nil {
		return false
	}
	wid, _, ok := rt.Resolve(nodeID)
	if !ok {
		return false
	}
	w, err := rt.Wf.Get(wid)
	return err == nil && strings.HasPrefix(w.Definition.Description, MonPrefix)
}

// closeScopeAlarms beendet die offenen Scope-Alarme eines Events, dessen Prüfung ruht (der Scope meldet beim Abschalten keine
// Entwarnung); Reaktionen (Kontakte) werden zurückgenommen.
func (rt *Runtime) closeScopeAlarms(ctx context.Context, s *Service, e Event) {
	open, err := s.St.EventAlarms(ctx, e.ID, true)
	if err != nil {
		return
	}
	for _, a := range open {
		if !rt.fromScope(a.NodeID) {
			continue
		}
		if cleared, ok, err := s.St.ClearAlarm(ctx, e.ID, a.LineID, a.Kind); err == nil && ok {
			rt.onAlarm(ctx, s, e, cleared, false)
		}
	}
}
