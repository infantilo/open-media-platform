package workflows

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
)

// stopLeftovers beendet die Instanzen eines gescheiterten Starts, bevor neu gestartet wird (Review 2026-12-23 F6).
// Lässt sich eine nicht beenden, bleibt sie in der Runtime und der Start scheitert.
func (s *Service) stopLeftovers(wf *Workflow) error {
	for role, rt := range wf.Runtime {
		if rt.InstanceID != "" {
			if err := s.launcher.Stop(rt.InstanceID); err != nil && !errors.Is(err, launcher.ErrUnknownInstance) {
				return fmt.Errorf("role %s: previous instance not stopped: %w", role, err)
			}
			if s.authz != nil {
				if err := s.authz.DeleteInstanceBinding(rt.InstanceID, wf.ID); err != nil {
					slog.Warn("workflows: failed to clean up instance role binding", "workflow", wf.ID, "role", role, "error", err)
				}
			}
		}
		delete(wf.Runtime, role)
	}
	return nil
}

var processStart = time.Now()

// interruptedAfter: so lange ohne Fortschritt gilt ein Übergangszustand als verwaist, auch wenn er nach dem Start
// dieses Prozesses entstand (gescheitertes letztes Speichern, anderes Cluster-Mitglied).
const interruptedAfter = 10 * time.Minute

// recoverInterrupted führt Übergänge zu Ende, die niemand mehr bearbeitet (Review 2026-12-23 F5): „stopping“ und
// „pausing“ werden fertig gestoppt, „starting“ wird „failed“ (von dort per Start oder Stop weiter). Nur auf dem Leader.
func (s *Service) recoverInterrupted(wfs []Workflow) {
	for _, wf := range wfs {
		if wf.Status != StatusStopping && wf.Status != StatusPausing && wf.Status != StatusStarting {
			continue
		}
		if s.running(wf.ID) || (!wf.UpdatedAt.Before(processStart) && time.Since(wf.UpdatedAt) < interruptedAfter) {
			continue
		}
		slog.Warn("workflows: finishing interrupted transition", "workflow", wf.ID, "status", wf.Status)
		switch wf.Status {
		case StatusStarting:
			failed, err := s.store.Mutate(wf.ID, func(w *Workflow) error {
				if w.Status != StatusStarting {
					return errSuperseded
				}
				w.Status, w.Error = StatusFailed, "Start durch Neustart oder Ausfall des Orchestrators unterbrochen"
				return nil
			})
			if err == nil {
				s.runClose(wf.ID, RunEndFailed)
				s.publish(failed)
			}
		default:
			target := StatusStopped
			if wf.Status == StatusPausing {
				target = StatusPaused
			}
			wf := wf
			safego.Go("workflows.runStop.recover", func() { s.runStop(wf, target) })
		}
	}
}

// running: bearbeitet dieser Prozess den Workflow gerade (Start oder Stop)?
func (s *Service) running(workflowID string) bool {
	if _, ok := s.stopping.Load(workflowID); ok {
		return true
	}
	found := false
	s.starts.Range(func(_, v any) bool {
		found = v.(string) == workflowID
		return !found
	})
	return found
}
