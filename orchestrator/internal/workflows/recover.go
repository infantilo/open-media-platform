package workflows

import (
	"errors"
	"fmt"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/operations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/opsmetrics"
	"log/slog"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
)

// stopLeftovers beendet die Instanzen eines gescheiterten Starts, bevor neu gestartet wird (Review 2026-12-23 F6).
// Lässt sich eine nicht beenden, bleibt sie in der Runtime und der Start scheitert.
func (s *Service) stopLeftovers(wf *Workflow) error {
	if err := s.stopJournaled(*wf); err != nil {
		return err
	}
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

// stopStrays beendet Instanzen, die ein Start dieses Workflows angelegt hat, die aber nicht (mehr) in seiner Runtime
// stehen: der Orchestrator fiel zwischen Start und Speichern aus (Kap. 150). Erkannt an Workflow-ID und Rollenmerkmal —
// von Hand in den Workflow gestartete Instanzen tragen keines und bleiben.
func (s *Service) stopStrays(wf Workflow) error {
	lister, ok := s.launcher.(interface{ List() []launcher.Instance })
	if !ok {
		return nil
	}
	seeds := map[string]bool{}
	for _, role := range wf.Definition.Roles {
		seeds[withRoleSeed(map[string]string{}, wf.ID, role.Name)[roleSeedEnvKey]] = true
	}
	owned := map[string]bool{}
	for _, rt := range wf.Runtime {
		owned[rt.InstanceID] = true
		if rt.MigratingTo != "" {
			return nil // Umzug läuft: dessen Instanzen räumt reconcileMigrationJournal
		}
	}
	for _, in := range lister.List() {
		if owned[in.ID] || in.ExtraEnv[workflowIDEnvKey] != wf.ID || !seeds[in.ExtraEnv[roleSeedEnvKey]] {
			continue
		}
		slog.Warn("workflows: stopping instance left behind by an interrupted start", "workflow", wf.ID, "instance", in.ID, "role", in.Label)
		if err := s.launcher.Stop(in.ID); err != nil && !errors.Is(err, launcher.ErrUnknownInstance) {
			return fmt.Errorf("leftover instance %s not stopped: %w", in.ID, err)
		}
	}
	return nil
}

// stopJournaled beendet die Instanzen, die ein Umzug noch offen hat: die neue, auf die nie umgeschaltet wurde, oder
// die alte, die nach dem Umschalten noch läuft. Beim Stoppen eines Workflows genügt die aktuelle Instanz der Rolle
// nicht: fiel der Leader mitten im Umzug aus, liefe die andere sonst weiter (Kap. 151).
func (s *Service) stopJournaled(wf Workflow) error {
	var errs []error
	for role, rt := range wf.Runtime {
		ids := []string{rt.MigratingTo}
		if rt.MigratedFrom != nil {
			ids = append(ids, rt.MigratedFrom.InstanceID)
		}
		for _, id := range ids {
			if id == "" || id == rt.InstanceID {
				continue
			}
			if err := s.launcher.Stop(id); err != nil && !errors.Is(err, launcher.ErrUnknownInstance) && !errors.Is(err, launcher.ErrStopDeferred) {
				errs = append(errs, fmt.Errorf("role %s: migration instance %s not stopped: %w", role, id, err))
			}
		}
	}
	return errors.Join(errs...)
}

var processStart = time.Now()

// interruptedAfter: so lange ohne Fortschritt gilt ein Übergangszustand als verwaist, auch wenn er nach dem Start
// dieses Prozesses entstand (gescheitertes letztes Speichern, anderes Cluster-Mitglied).
const interruptedAfter = 10 * time.Minute

// takeoverGrace: nach einem Führungswechsel gilt ein Übergang aus der Zeit davor nach dieser Frist als verwaist. Alle
// Anfragen laufen auf dem Leader (Kap. 149), was vorher begonnen wurde, bearbeitet also niemand mehr. Die Frist lässt
// einem abgelösten, aber noch lebenden Leader Zeit fertig zu werden.
const takeoverGrace = 10 * time.Second

// recoverInterrupted führt Übergänge zu Ende, die niemand mehr bearbeitet (Review 2026-12-23 F5): „stopping“ und
// „pausing“ werden fertig gestoppt, „starting“ wird „failed“ (von dort per Start oder Stop weiter). Nur auf dem Leader.
func (s *Service) recoverInterrupted(wfs []Workflow) {
	s.closeOrphanOperations(wfs)
	for _, wf := range wfs {
		if wf.Status != StatusStopping && wf.Status != StatusPausing && wf.Status != StatusStarting {
			continue
		}
		if s.running(wf.ID) || !orphaned(wf.UpdatedAt, processStart, s.ledSince.Load(), time.Now()) {
			continue
		}
		slog.Warn("workflows: finishing interrupted transition", "workflow", wf.ID, "status", wf.Status)
		opsmetrics.Operation("recover", "ok", time.Now())
		if err := s.stopStrays(wf); err != nil {
			slog.Warn("workflows: cleanup after interrupted transition failed", "workflow", wf.ID, "error", err)
			continue // nächster Takt
		}
		switch wf.Status {
		case StatusStarting:
			failed, err := s.store.Mutate(wf.ID, func(w *Workflow) error {
				if w.Status != StatusStarting {
					return errSuperseded
				}
				w.Status, w.Error = StatusFailed, startInterrupted
				return nil
			})
			if err == nil {
				if s.opLog != nil {
					if id, ok, err := s.opLog.Adopt(opStart, wf.ID, s.opOwner()); err == nil && ok {
						if err := s.opLog.Finish(id, operations.Failed, startInterrupted); err != nil {
							slog.Warn("workflows: operation end not recorded", "workflow", wf.ID, "error", err)
						}
					}
				}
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

// orphaned: bearbeitet den zuletzt zu updated gespeicherten Übergang niemand mehr? ledSince nil = unbekannt.
func orphaned(updated, started time.Time, ledSince *time.Time, now time.Time) bool {
	if updated.Before(started) || now.Sub(updated) >= interruptedAfter {
		return true
	}
	return ledSince != nil && updated.Before(*ledSince) && now.Sub(*ledSince) >= takeoverGrace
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
