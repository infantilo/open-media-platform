// Kap. 156: Abgleich Soll/Ist auf dem Leader. Fehlt in einem gestarteten Workflow die Instanz einer Rolle länger als die
// Schonfrist, geht ein Alarm hinaus; geheilt wird nur, wenn der Workflow es erlaubt (Settings.Healing, Standard: nie).
package workflows

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/operations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
)

const (
	HealingOff    = "off"
	HealingOffAir = "offair"
	HealingAlways = "always"

	missingGrace = 60 * time.Second
	healPause    = 5 * time.Minute
	healAttempts = 3 // je Ausfall; danach bleibt es beim Alarm
)

type missingRole struct {
	since, healedAt time.Time
	alerted         bool
	attempts        int
}

func validateHealing(v string) error {
	switch v {
	case "", HealingOff, HealingOffAir, HealingAlways:
		return nil
	}
	return fmt.Errorf("%w: healing must be %q, %q or %q", ErrValidation, HealingOff, HealingOffAir, HealingAlways)
}

// SetOnAir verdrahtet die Auskunft, ob eine der Quellen auf Sendung ist; sie muss im Zweifel true melden.
// Ohne Verdrahtung heilt „offair“ nie.
func (s *Service) SetOnAir(fn func(nodeIDs []string) bool) { s.onAir = fn }

// reconcileMissing läuft nur im Failover-Takt (ein Aufrufer), s.missing braucht daher keine Sperre.
func (s *Service) reconcileMissing(wfs []Workflow, now time.Time) {
	lister, ok := s.launcher.(interface{ List() []launcher.Instance })
	if !ok {
		return
	}
	running := map[string]bool{}
	for _, in := range lister.List() {
		if !in.Crashed {
			running[in.ID] = true
		}
	}
	if s.missing == nil {
		s.missing = map[string]*missingRole{}
	}
	seen := map[string]bool{}
	for _, wf := range wfs {
		for _, role := range FindMissingRoles(wf, running) {
			key := wf.ID + "|" + role
			seen[key] = true
			m := s.missing[key]
			if m == nil {
				m = &missingRole{since: now}
				s.missing[key] = m
			}
			if now.Sub(m.since) < missingGrace {
				continue
			}
			if !m.alerted {
				m.alerted = true
				slog.Warn("workflows: role has no running instance", "workflow", wf.ID, "role", role)
				if s.alert != nil {
					s.alert("role-missing", wf.ID, wf.Name, fmt.Sprintf("Rolle %s hat seit %d s keine laufende Instanz", role, int(now.Sub(m.since).Seconds())))
				}
			}
			s.heal(wf, role, m, now)
		}
	}
	for key, m := range s.missing {
		// Ein Heilversuch kann die Rolle kurz wie vorhanden aussehen lassen: den Zähler bis nach der Pause behalten.
		if !seen[key] && now.Sub(m.healedAt) >= healPause {
			delete(s.missing, key)
		}
	}
}

// mayHeal: erlaubt der Workflow jetzt einen Neustart dieser Rolle?
func (s *Service) mayHeal(wf Workflow) bool {
	switch wf.Definition.Settings.Healing {
	case HealingAlways:
		return true
	case HealingOffAir:
		var ids []string
		for role, rt := range wf.Runtime {
			if rt.NodeID != "" {
				ids = append(ids, rt.NodeID)
			}
			if n, ok := s.nodeForRole(wf, role); ok {
				ids = append(ids, n.ID)
			}
		}
		return s.onAir != nil && !s.onAir(ids)
	}
	return false
}

func (s *Service) heal(wf Workflow, role string, m *missingRole, now time.Time) {
	if m.attempts >= healAttempts || (m.attempts > 0 && now.Sub(m.healedAt) < healPause) || !s.mayHeal(wf) {
		return
	}
	// Rollen mit Standby gehören der Übernahme (failover.go); laufende Vorgänge gehen vor.
	if _, busy := s.opHolds(wf.ID); busy || s.running(wf.ID) || s.standbyRoleFor(wf, role) != "" {
		return
	}
	op, err := s.opBegin(opRestart, wf.ID, "healing")
	if err != nil {
		return
	}
	m.attempts, m.healedAt = m.attempts+1, now
	s.opStepID(op, "fehlende Rolle neu starten: "+role)
	old := wf.Runtime[role].InstanceID
	runCtx, finish := s.trackRun(wf.ID)
	safego.Go("workflows.healRole", func() {
		defer finish()
		s.runRestartRole(runCtx, wf, role)
		if cur, err := s.store.Get(wf.ID); err == nil && cur.Runtime[role].InstanceID != "" && cur.Runtime[role].InstanceID != old {
			s.opEndID(wf.ID, op, operations.Done, "")
		} else {
			s.opEndID(wf.ID, op, operations.Failed, "Rolle "+role+" wurde nicht neu gestartet")
		}
	})
}
