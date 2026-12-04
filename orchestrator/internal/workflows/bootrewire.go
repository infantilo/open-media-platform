package workflows

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
)

// bootRewireAttempts: so oft wird eine Verbindung nach dem Rechnerneustart versucht (Wartezeit je Versuch: die
// Registrierungsfrist) — beim Hochfahren sind Nodes und ihre Ports unterschiedlich schnell bereit.
const bootRewireAttempts = 3

// RewireRespawned wendet nach Neustart/Reboot des Rechners die Verbindungen laufender Workflows neu an: die vom
// Launcher wieder gestarteten Nodes kommen unverbunden hoch, und anders als nach einem Absturz ruft dabei niemand
// InstanceRestarted. Den gespeicherten Node-Zustand stellt getrennt davon die Sicherungsrunde wieder her
// (MarkRespawned), deshalb hier kein Festhalten wie nach einem Absturz. Läuft im Hintergrund; der Kanal schließt,
// wenn alle Workflows bearbeitet sind.
func (s *Service) RewireRespawned(instanceIDs []string) <-chan struct{} {
	done := make(chan struct{})
	var running sync.WaitGroup
	finish := func() {
		safego.Go("workflows.rewireRespawnedDone", func() { running.Wait(); close(done) })
	}
	defer finish()
	if len(instanceIDs) == 0 {
		return done
	}
	fresh := make(map[string]bool, len(instanceIDs))
	for _, id := range instanceIDs {
		fresh[id] = true
	}
	wfs, err := s.store.List()
	if err != nil {
		slog.Warn("workflows: rewire after boot: list failed", "error", err)
		return done
	}
	for _, wf := range wfs {
		if wf.Status != StatusStarted {
			continue
		}
		roles := map[string]string{} // Rolle -> frisch gestartete Instanz
		for role, rt := range wf.Runtime {
			if fresh[rt.InstanceID] {
				roles[role] = rt.InstanceID
			}
		}
		if len(roles) > 0 {
			id := wf.ID
			running.Add(1)
			safego.Go("workflows.rewireRespawned", func() { defer running.Done(); s.rewireRespawnedWorkflow(id, roles) })
		}
	}
	return done
}

func (s *Service) rewireRespawnedWorkflow(workflowID string, roles map[string]string) {
	// Erst alle Rollen wieder anmelden lassen: eine Verbindung braucht beide Enden.
	for role, instanceID := range roles {
		wf, ok := s.stillBacks(workflowID, role, instanceID)
		if !ok {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), bootRewireAttempts*registrationTimeout.Load())
		node, err := s.awaitRestartedRegistration(ctx, instanceID, wf.Runtime[role].NodeID)
		cancel()
		if err != nil {
			slog.Warn("workflows: rewire after boot: registration timed out", "workflow", workflowID, "role", role, "error", err)
			continue
		}
		if wf, ok = s.stillBacks(workflowID, role, instanceID); !ok {
			continue
		}
		rt := wf.Runtime[role]
		rt.NodeID = node.ID
		wf.Runtime[role] = rt
		if err := s.store.UpdateRuntime(wf); err != nil {
			slog.Warn("workflows: rewire after boot: persist failed", "workflow", workflowID, "error", err)
		}
		s.publish(wf)
	}

	wf, err := s.store.Get(workflowID)
	if err != nil || wf.Status != StatusStarted {
		return
	}
	pending := []Connection{}
	for _, conn := range wf.Definition.Connections {
		if roles[conn.FromRole] != "" || roles[conn.ToRole] != "" {
			pending = append(pending, conn)
		}
	}
	for attempt := 1; attempt <= bootRewireAttempts && len(pending) > 0; attempt++ {
		var failed []Connection
		for _, conn := range pending {
			// Je Verbindung neu laden: Stoppen oder Neustarten durch den Bediener geht vor.
			cur, err := s.store.Get(workflowID)
			if err != nil || cur.Status != StatusStarted {
				return
			}
			fromNode, okFrom := s.nodeForRole(cur, conn.FromRole)
			toNode, okTo := s.nodeForRole(cur, conn.ToRole)
			if !okFrom || !okTo {
				failed = append(failed, conn)
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), registrationTimeout.Load())
			err = s.applyConnection(ctx, conn, fromNode, toNode, roleNodeType(cur, conn.ToRole))
			cancel()
			if err != nil {
				slog.Warn("workflows: rewire after boot: connect failed", "workflow", workflowID, "connection", conn, "attempt", attempt, "error", err)
				failed = append(failed, conn)
			}
		}
		pending = failed
		if len(pending) > 0 && attempt < bootRewireAttempts {
			time.Sleep(registrationPollInterval.Load() * 10)
		}
	}
	if len(pending) > 0 {
		slog.Warn("workflows: rewire after boot: connections still missing", "workflow", workflowID, "missing", pending)
		return
	}
	slog.Info("workflows: rewired after boot", "workflow", workflowID, "roles", len(roles))
}
