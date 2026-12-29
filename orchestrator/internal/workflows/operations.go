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
	opStart   = "start"
	opStop    = "stop"
	opPause   = "pause"
	opMigrate = "migrate"
	opRestart = "restart"

	startInterrupted = "Start durch Neustart oder Ausfall des Orchestrators unterbrochen"
)

// heldOp: der Vorgang, den dieser Prozess für einen Workflow führt.
type heldOp struct {
	id   int64
	kind string
}

// preempts: Stopp und Pause brechen Umzug und Rollen-Neustart jederzeit ab; alles andere wartet.
func preempts(kind, held string) bool {
	return (kind == opStop || kind == opPause) && (held == opMigrate || held == opRestart)
}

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

// opBegin reserviert den Workflow in diesem Prozess und legt den Vorgang an; die Kennung beendet ihn (opEndID). Eine
// gestörte Datenbank verhindert den Ablauf nicht zusätzlich: er scheitert dann an seinem eigenen Speichern.
func (s *Service) opBegin(kind, workflowID, trigger string) (int64, error) {
	if s.opLog == nil {
		return 0, nil
	}
	if prev, busy := s.opHeld.LoadOrStore(workflowID, heldOp{kind: kind}); busy {
		p := prev.(heldOp)
		if !preempts(kind, p.kind) {
			return 0, ErrOperationRunning
		}
		s.opEndID(workflowID, p.id, operations.Interrupted, "durch Stopp abgebrochen")
		s.opHeld.Store(workflowID, heldOp{kind: kind})
	}
	id, err := s.opLog.Begin(kind, workflowID, trigger, s.opOwner())
	if err != nil {
		slog.Warn("workflows: operation not recorded", "workflow", workflowID, "kind", kind, "error", err)
		s.opHeld.Delete(workflowID)
		return 0, nil
	}
	s.opHeld.Store(workflowID, heldOp{id: id, kind: kind})
	return id, nil
}

// opResume: wie opBegin, übernimmt aber einen verwaisten Vorgang derselben Art. Hält der Prozess ihn schon, passiert nichts.
func (s *Service) opResume(kind, workflowID string) {
	if s.opLog == nil {
		return
	}
	if v, held := s.opHeld.Load(workflowID); held && v.(heldOp).kind == kind {
		return
	}
	id, ok, err := s.opLog.Adopt(kind, workflowID, s.opOwner())
	if err == nil && ok {
		s.opHeld.Store(workflowID, heldOp{id: id, kind: kind})
		s.opStep(workflowID, "nach Ausfall übernommen")
		return
	}
	_, _ = s.opBegin(kind, workflowID, "recover")
}

func (s *Service) opHolds(workflowID string) (heldOp, bool) {
	v, ok := s.opHeld.Load(workflowID)
	if !ok {
		return heldOp{}, false
	}
	return v.(heldOp), true
}

func (s *Service) opStepID(id int64, name string) {
	if id != 0 {
		if err := s.opLog.Step(id, name); err != nil {
			slog.Warn("workflows: operation step not recorded", "operation", id, "error", err)
		}
	}
}

// opStep: Schritt des Vorgangs, den dieser Prozess für den Workflow führt (Start, Stopp).
func (s *Service) opStep(workflowID, name string) {
	if h, ok := s.opHolds(workflowID); ok {
		s.opStepID(h.id, name)
	}
}

// opEndID schließt genau diesen Vorgang ab: ein inzwischen abgelöster lässt den neueren unberührt.
func (s *Service) opEndID(workflowID string, id int64, state, errText string) {
	if id == 0 {
		return
	}
	if err := s.opLog.Finish(id, state, errText); err != nil {
		slog.Warn("workflows: operation end not recorded", "workflow", workflowID, "error", err)
	}
	if h, ok := s.opHolds(workflowID); ok && h.id == id {
		s.opHeld.Delete(workflowID)
	}
}

func (s *Service) opEnd(workflowID, state, errText string) {
	if h, ok := s.opHolds(workflowID); ok {
		s.opEndID(workflowID, h.id, state, errText)
	}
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
