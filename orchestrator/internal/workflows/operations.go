// Kap. 156: Start und Stop werden als Vorgänge geführt, damit sie nach einem Führungswechsel eindeutig enden und Bediener
// Schritt und Ursache sehen. Ohne Buchführung (nil) ändert sich nichts.
package workflows

import (
	"errors"
	"log/slog"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/operations"
)

// ErrOperationRunning: für den Workflow läuft bereits ein ändernder Vorgang.
var ErrOperationRunning = errors.New("workflows: another operation is already running for this workflow")

const (
	opStart = "start"
	opStop  = "stop"
	opPause = "pause"

	startInterrupted = "Start durch Neustart oder Ausfall des Orchestrators unterbrochen"
)

// OperationLog: Buchführung (internal/operations.Store).
type OperationLog interface {
	Begin(kind, workflowID, trigger, owner string) (int64, error)
	Adopt(kind, workflowID, owner string) (int64, bool, error)
	Step(id int64, name string) error
	Finish(id int64, state, errText string) error
	List(workflowID string, limit int) ([]operations.Operation, error)
	Latest() (map[string]operations.Operation, error)
	RunningAll() ([]operations.Operation, error)
}

// SetOperations verdrahtet die Buchführung.
func (s *Service) SetOperations(l OperationLog) { s.opLog = l }

func (s *Service) opOwner() string { return s.identity + "/" + s.processNonce() }

// opBegin reserviert den Workflow in diesem Prozess und legt den Vorgang an. Eine gestörte Datenbank verhindert den
// Ablauf nicht zusätzlich: er scheitert dann an seinem eigenen Speichern.
func (s *Service) opBegin(kind, workflowID, trigger string) error {
	if s.opLog == nil {
		return nil
	}
	if _, busy := s.opHeld.LoadOrStore(workflowID, int64(0)); busy {
		return ErrOperationRunning
	}
	id, err := s.opLog.Begin(kind, workflowID, trigger, s.opOwner())
	if err != nil {
		slog.Warn("workflows: operation not recorded", "workflow", workflowID, "kind", kind, "error", err)
		return nil
	}
	s.opHeld.Store(workflowID, id)
	return nil
}

// opResume: wie opBegin, übernimmt aber einen verwaisten Vorgang derselben Art. Hält der Prozess ihn schon, passiert nichts.
func (s *Service) opResume(kind, workflowID string) {
	if s.opLog == nil {
		return
	}
	if _, held := s.opHeld.Load(workflowID); held {
		return
	}
	id, ok, err := s.opLog.Adopt(kind, workflowID, s.opOwner())
	if err == nil && ok {
		s.opHeld.Store(workflowID, id)
		s.opStep(workflowID, "nach Ausfall übernommen")
		return
	}
	_ = s.opBegin(kind, workflowID, "recover")
}

func (s *Service) opID(workflowID string) int64 {
	if v, ok := s.opHeld.Load(workflowID); ok {
		return v.(int64)
	}
	return 0
}

func (s *Service) opStep(workflowID, name string) {
	if id := s.opID(workflowID); id != 0 {
		if err := s.opLog.Step(id, name); err != nil {
			slog.Warn("workflows: operation step not recorded", "workflow", workflowID, "error", err)
		}
	}
}

func (s *Service) opEnd(workflowID, state, errText string) {
	id := s.opID(workflowID)
	if id != 0 {
		if err := s.opLog.Finish(id, state, errText); err != nil {
			slog.Warn("workflows: operation end not recorded", "workflow", workflowID, "error", err)
		}
	}
	s.opHeld.Delete(workflowID)
}

// Operations: die Vorgänge eines Workflows, neueste zuerst.
func (s *Service) Operations(workflowID string) ([]operations.Operation, error) {
	if s.opLog == nil {
		return []operations.Operation{}, nil
	}
	return s.opLog.List(workflowID, 50)
}

// LatestOperations: je Workflow der jüngste Vorgang (Anzeige in der Liste).
func (s *Service) LatestOperations() map[string]operations.Operation {
	if s.opLog == nil {
		return nil
	}
	out, err := s.opLog.Latest()
	if err != nil {
		slog.Warn("workflows: operations not readable", "error", err)
	}
	return out
}

// closeOrphanOperations schließt Vorgänge ab, deren Workflow in keinem Übergang mehr ist, die aber niemand führt
// (Ausfall zwischen Statuswechsel und Abschluss).
func (s *Service) closeOrphanOperations(wfs []Workflow) {
	if s.opLog == nil {
		return
	}
	open, err := s.opLog.RunningAll()
	if err != nil {
		slog.Warn("workflows: operations not readable", "error", err)
		return
	}
	byID := map[string]Workflow{}
	for _, wf := range wfs {
		byID[wf.ID] = wf
	}
	for _, o := range open {
		if _, held := s.opHeld.Load(o.WorkflowID); held || !orphaned(o.UpdatedAt, processStart, s.ledSince.Load(), time.Now()) {
			continue
		}
		wf, ok := byID[o.WorkflowID]
		state, errText := operations.Interrupted, "Orchestrator während des Vorgangs ausgefallen"
		switch {
		case !ok:
		case wf.Status == StatusStarting || wf.Status == StatusStopping || wf.Status == StatusPausing:
			continue // recoverInterrupted führt den Übergang zu Ende
		case wf.Status == StatusFailed:
			state, errText = operations.Failed, wf.Error
		case (o.Kind == opStart && wf.Status == StatusStarted) || (o.Kind == opStop && wf.Status == StatusStopped) || (o.Kind == opPause && wf.Status == StatusPaused):
			state, errText = operations.Done, ""
		}
		if err := s.opLog.Finish(o.ID, state, errText); err != nil {
			slog.Warn("workflows: orphaned operation not closed", "workflow", o.WorkflowID, "error", err)
		}
	}
}
