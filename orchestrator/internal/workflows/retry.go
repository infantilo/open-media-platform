package workflows

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// Wiederholung gescheiterter Verbindungen nach einer Übernahme (Review 2026-12-23): vorher blieb es bei einer
// Log-Zeile, die Rolle lief unverkabelt weiter.
var connectionRetryDelays = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second}

// SetAlert verdrahtet Alarme für Fehler, die sonst nur im Log stünden (nil = nur Log).
func (s *Service) SetAlert(fn func(kind, workflowID, name, message string)) { s.alert = fn }

// retryConnections setzt die Verbindungen erneut, solange instanceID die Rolle noch erfüllt; bleiben welche offen,
// wird alarmiert.
func (s *Service) retryConnections(workflowID, role, instanceID string, open []Connection) {
	var wf Workflow
	for _, delay := range connectionRetryDelays {
		time.Sleep(delay)
		var ok bool
		if wf, ok = s.stillBacks(workflowID, role, instanceID); !ok || wf.Status != StatusStarted {
			return
		}
		var still []Connection
		for _, conn := range open {
			from, okFrom := s.nodeForRole(wf, conn.FromRole)
			to, okTo := s.nodeForRole(wf, conn.ToRole)
			if !okFrom || !okTo {
				still = append(still, conn)
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), registrationTimeout.Load())
			err := s.applyConnection(ctx, conn, from, to, roleNodeType(wf, conn.ToRole))
			cancel()
			if err != nil {
				slog.Warn("workflows: retry connection failed", "workflow", workflowID, "connection", conn, "error", err)
				still = append(still, conn)
			}
		}
		if open = still; len(open) == 0 {
			slog.Info("workflows: connections restored by retry", "workflow", workflowID, "role", role)
			return
		}
	}
	msg := fmt.Sprintf("Rolle %s: %d Verbindung(en) nach der Übernahme nicht hergestellt", role, len(open))
	slog.Error("workflows: connections still missing", "workflow", workflowID, "role", role, "count", len(open))
	if s.alert != nil {
		s.alert("failover-connection", workflowID, wf.Name, msg)
	}
}
