// Package hostrestart startet einen Host (Rechner) oder dessen Host-Agent geordnet neu: Wartungsmodus einschalten, Workflow-Rollen
// umziehen, anhalten, falls etwas nicht umzugsfähig ist und die Unterbrechung nicht ausdrücklich hingenommen wurde, dann den Befehl
// schicken, auf Ausfall und Rückkehr warten und den Wartungsmodus wieder verlassen. Der Stand liegt nur im Speicher: startet der
// Orchestrator währenddessen neu, bleibt der Host im Wartungsmodus (persistiert) und wird von Hand zurückgenommen.
package hostrestart

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/maintenance"
)

// Mode: was neu startet.
type Mode string

const (
	ModeAgent  Mode = "agent"  // nur der Host-Agent-Dienst
	ModeReboot Mode = "reboot" // der ganze Rechner
)

// Zustände eines Laufs.
const (
	StateDraining   = "draining"   // Rollen werden umgezogen
	StateBlocked    = "blocked"    // Reste auf dem Host, Unterbrechung nicht bestätigt — nichts neu gestartet
	StateRestarting = "restarting" // Befehl geschickt, warte auf den Ausfall
	StateReturning  = "returning"  // warte, bis der Host wieder da ist
	StateDone       = "done"
	StateFailed     = "failed"
)

// ErrBusy: für diesen Host läuft bereits ein Neustart.
var ErrBusy = errors.New("für diesen Host läuft bereits ein Neustart")

// Maintenance ist der benötigte Teil von maintenance.Manager.
type Maintenance interface {
	Enter(hostID string) error
	Leave(hostID string) error
	Status(hostID string) (maintenance.Status, bool)
}

// Run ist der Stand eines Neustarts.
type Run struct {
	HostID    string             `json:"hostId"`
	Mode      Mode               `json:"mode"`
	State     string             `json:"state"`
	Detail    string             `json:"detail,omitempty"`
	Remaining []maintenance.Item `json:"remaining,omitempty"`
	Started   time.Time          `json:"started"`

	keep bool // Host war schon vor dem Lauf in Wartung
}

// Manager führt Neustarts aus (höchstens einen je Host).
type Manager struct {
	Maint Maintenance
	Send  func(hostID string, mode Mode) error // Befehl an den Host-Agent; Fehler = nicht ausgeführt
	// Started: Startzeit des Host-Agents; Fehler = nicht erreichbar. Eine neue Zeit beweist den Neustart.
	Started func(hostID string) (time.Time, error)

	// Fristen; 0 = Standard.
	Poll, DrainTimeout, UpTimeout time.Duration

	mu   sync.Mutex
	runs map[string]*Run
}

func def(d, fallback time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return fallback
}

// Runs liefert alle bekannten Läufe.
func (m *Manager) Runs() []Run {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Run, 0, len(m.runs))
	for _, r := range m.runs {
		out = append(out, *r)
	}
	return out
}

// Start beginnt einen Neustart. acceptOutage: auch dann neu starten, wenn Instanzen auf dem Host bleiben (sie werden unterbrochen).
// wasInMaintenance: der Host war schon vorher in Wartung und bleibt es danach.
func (m *Manager) Start(hostID string, mode Mode, acceptOutage, wasInMaintenance bool) error {
	if mode != ModeAgent && mode != ModeReboot {
		return errors.New("mode: agent oder reboot")
	}
	m.mu.Lock()
	if m.runs == nil {
		m.runs = map[string]*Run{}
	}
	if r := m.runs[hostID]; r != nil && r.State != StateDone && r.State != StateFailed && r.State != StateBlocked {
		m.mu.Unlock()
		return ErrBusy
	}
	// Nach "blocked" ist der Host durch den ersten Versuch in Wartung: die Ausgangslage von damals gilt weiter.
	if r := m.runs[hostID]; r != nil && r.State == StateBlocked {
		wasInMaintenance = r.keep
	}
	run := &Run{HostID: hostID, Mode: mode, State: StateDraining, Started: time.Now().UTC(), keep: wasInMaintenance}
	m.runs[hostID] = run
	m.mu.Unlock()

	if err := m.Maint.Enter(hostID); err != nil {
		m.set(run, StateFailed, err.Error(), nil)
		return err
	}
	go m.run(context.Background(), run, acceptOutage, wasInMaintenance)
	return nil
}

func (m *Manager) set(r *Run, state, detail string, remaining []maintenance.Item) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r.State, r.Detail = state, detail
	if remaining != nil {
		r.Remaining = remaining
	}
}

func (m *Manager) wait(ctx context.Context, timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(def(m.Poll, time.Second)):
		}
	}
}

func (m *Manager) run(ctx context.Context, r *Run, acceptOutage, keepMaintenance bool) {
	var st maintenance.Status
	drained := m.wait(ctx, def(m.DrainTimeout, 10*time.Minute), func() bool {
		s, ok := m.Maint.Status(r.HostID)
		st = s
		return ok && s.State != "evacuating"
	})
	if !drained {
		m.set(r, StateFailed, "Umziehen nicht rechtzeitig beendet; der Host bleibt im Wartungsmodus", st.Remaining)
		return
	}
	left := append(append([]maintenance.Item{}, st.Remaining...), st.Failed...)
	if len(left) > 0 && !acceptOutage {
		m.set(r, StateBlocked, "Auf dem Host läuft noch etwas, das nicht umgezogen werden kann", left)
		return
	}
	m.set(r, StateRestarting, "", left)
	before, err := m.Started(r.HostID)
	if err == nil {
		err = m.Send(r.HostID, r.Mode)
	}
	if err != nil {
		// Erst aus der Wartung, dann „fehlgeschlagen“ melden: sonst könnte ein sofortiger neuer Versuch wieder herausfallen.
		if !keepMaintenance {
			_ = m.Maint.Leave(r.HostID)
		}
		m.set(r, StateFailed, err.Error(), nil)
		return
	}
	m.set(r, StateReturning, "", nil)
	if !m.wait(ctx, def(m.UpTimeout, 10*time.Minute), func() bool {
		now, err := m.Started(r.HostID)
		return err == nil && !now.Equal(before)
	}) {
		m.set(r, StateFailed, "Kein Neustart festgestellt oder Host nicht zurück; er bleibt im Wartungsmodus", nil)
		return
	}
	if !keepMaintenance {
		if err := m.Maint.Leave(r.HostID); err != nil {
			m.set(r, StateFailed, "Host ist zurück, Wartungsmodus ließ sich nicht beenden: "+err.Error(), nil)
			return
		}
	}
	m.set(r, StateDone, "", nil)
}

// AgentInfo spiegelt die Antwort des Host-Agents auf "agent-info" (host-agent/internal/commands.AgentInfo).
type AgentInfo struct {
	StartedAt       time.Time `json:"startedAt"`
	CanRestartAgent bool      `json:"canRestartAgent"`
	CanReboot       bool      `json:"canReboot"`
}
