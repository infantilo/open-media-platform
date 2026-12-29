// Package operations führt Buch über lange, ändernde Abläufe je Workflow (Kapitel 156): Art, Auslöser, Schritte, Ausgang.
// Die Datenbank lässt höchstens einen laufenden Vorgang je Workflow zu.
package operations

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	Running     = "running"
	Done        = "done"
	Failed      = "failed"
	Interrupted = "interrupted"

	keepPerWorkflow = 100
)

// Step: ein begonnener Schritt.
type Step struct {
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

// Operation: ein Vorgang.
type Operation struct {
	ID         int64      `json:"id"`
	Kind       string     `json:"kind"`
	WorkflowID string     `json:"workflowId"`
	Trigger    string     `json:"trigger,omitempty"`
	State      string     `json:"state"`
	Steps      []Step     `json:"steps"`
	Error      string     `json:"error,omitempty"`
	Owner      string     `json:"owner,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// Begin legt einen laufenden Vorgang an. Ein noch als laufend geführter desselben Workflows wird als abgebrochen
// abgeschlossen: der Aufrufer hat ihn nicht (mehr) in Arbeit. Legt ein anderes Cluster-Mitglied gleichzeitig einen an,
// lehnt die Datenbank den zweiten ab.
func (s *Store) Begin(kind, workflowID, trigger, owner string) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("operations: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE operations SET state = 'interrupted', error = 'durch einen neuen Vorgang abgelöst', updated_at = now(), finished_at = now()
		WHERE workflow_id = $1 AND state = 'running'`, workflowID); err != nil {
		return 0, fmt.Errorf("operations: begin: %w", err)
	}
	var id int64
	if err := tx.QueryRow(`INSERT INTO operations (kind, workflow_id, trigger, owner) VALUES ($1, $2, $3, $4) RETURNING id`,
		kind, workflowID, trigger, owner).Scan(&id); err != nil {
		return 0, fmt.Errorf("operations: begin %s: %w", kind, err)
	}
	if _, err := tx.Exec(`DELETE FROM operations WHERE workflow_id = $1 AND id NOT IN
		(SELECT id FROM operations WHERE workflow_id = $1 ORDER BY id DESC LIMIT $2)`, workflowID, keepPerWorkflow); err != nil {
		return 0, fmt.Errorf("operations: prune: %w", err)
	}
	return id, tx.Commit()
}

// Adopt übernimmt den laufenden Vorgang dieser Art (nach Führungswechsel); ok=false, wenn keiner läuft.
func (s *Store) Adopt(kind, workflowID, owner string) (id int64, ok bool, err error) {
	err = s.db.QueryRow(`UPDATE operations SET owner = $3, updated_at = now() WHERE workflow_id = $1 AND kind = $2 AND state = 'running' RETURNING id`,
		workflowID, kind, owner).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("operations: adopt: %w", err)
	}
	return id, true, nil
}

// Step hängt einen Schritt an.
func (s *Store) Step(id int64, name string) error {
	_, err := s.db.Exec(`UPDATE operations SET steps = steps || jsonb_build_array(jsonb_build_object('name', $2::text, 'at', now())), updated_at = now()
		WHERE id = $1 AND state = 'running'`, id, name)
	return err
}

// Finish schließt einen laufenden Vorgang ab; ein bereits abgeschlossener bleibt, wie er ist.
func (s *Store) Finish(id int64, state, errText string) error {
	_, err := s.db.Exec(`UPDATE operations SET state = $2, error = $3, updated_at = now(), finished_at = now() WHERE id = $1 AND state = 'running'`,
		id, state, errText)
	return err
}

const columns = `id, kind, workflow_id, trigger, state, steps, error, owner, started_at, updated_at, finished_at`

func (s *Store) query(tail string, args ...any) ([]Operation, error) {
	rows, err := s.db.Query(`SELECT `+columns+` FROM operations `+tail, args...)
	if err != nil {
		return nil, fmt.Errorf("operations: read: %w", err)
	}
	defer rows.Close()
	out := []Operation{}
	for rows.Next() {
		var o Operation
		var steps []byte
		if err := rows.Scan(&o.ID, &o.Kind, &o.WorkflowID, &o.Trigger, &o.State, &steps, &o.Error, &o.Owner, &o.StartedAt, &o.UpdatedAt, &o.FinishedAt); err != nil {
			return nil, fmt.Errorf("operations: read: %w", err)
		}
		if err := json.Unmarshal(steps, &o.Steps); err != nil {
			return nil, fmt.Errorf("operations: steps: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// List: die Vorgänge eines Workflows, neueste zuerst.
func (s *Store) List(workflowID string, limit int) ([]Operation, error) {
	return s.query(`WHERE workflow_id = $1 ORDER BY id DESC LIMIT $2`, workflowID, limit)
}

// Latest: je Workflow der jüngste Vorgang.
func (s *Store) Latest() (map[string]Operation, error) {
	list, err := s.query(`WHERE id IN (SELECT max(id) FROM operations GROUP BY workflow_id)`)
	out := make(map[string]Operation, len(list))
	for _, o := range list {
		out[o.WorkflowID] = o
	}
	return out, err
}

// RunningAll: alle laufenden Vorgänge.
func (s *Store) RunningAll() ([]Operation, error) {
	return s.query(`WHERE state = 'running' ORDER BY id`)
}
