package workflows

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Änderungen an Status und Runtime laufen als Lesen-Ändern-Schreiben mit Zeilensperre (Review 2026-12-23 F9): vorher
// schrieb jeder Hintergrundlauf seinen ganzen, beim eigenen Start gelesenen Stand zurück und überschrieb damit
// parallele Änderungen (zweiter Rollen-Neustart, Übernahme, Umzug, zweites Cluster-Mitglied).

// errSuperseded: der Stand, auf dem die Änderung beruht, gilt nicht mehr — nichts schreiben.
var errSuperseded = errors.New("workflows: superseded by a newer change")

// Mutate liest den Workflow unter Zeilensperre, wendet fn an und speichert. Ein Fehler von fn bricht ohne Schreiben ab.
func (s *Store) Mutate(id string, fn func(*Workflow) error) (Workflow, error) {
	defer s.invalidateRoleIndex()
	tx, err := s.db.Begin()
	if err != nil {
		return Workflow{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var data []byte
	var folder string
	err = tx.QueryRow(`SELECT data, folder FROM workflows WHERE id = $1 FOR UPDATE`, id).Scan(&data, &folder)
	if errors.Is(err, sql.ErrNoRows) {
		return Workflow{}, ErrNotFound
	}
	if err != nil {
		return Workflow{}, err
	}
	var wf Workflow
	if err := json.Unmarshal(data, &wf); err != nil {
		return Workflow{}, err
	}
	wf.Folder = folder // eigene Spalte, nur für Aufrufer und Ereignisse
	wf.fillDerived()
	if err := fn(&wf); err != nil {
		return wf, err
	}
	wf.UpdatedAt = time.Now()
	out, err := json.Marshal(wf)
	if err != nil {
		return Workflow{}, err
	}
	if _, err := tx.Exec(`UPDATE workflows SET status = $2, updated_at = $3, data = $4 WHERE id = $1`, id, wf.Status, wf.UpdatedAt, out); err != nil {
		return Workflow{}, err
	}
	return wf, tx.Commit()
}

// setRole speichert die Zuordnung einer Rolle, solange sie noch von instanceID erfüllt wird ("" = Rolle noch leer).
func (s *Service) setRole(workflowID, role, instanceID string, rt RoleRuntime) (Workflow, error) {
	return s.store.Mutate(workflowID, func(w *Workflow) error {
		if w.Runtime[role].InstanceID != instanceID {
			return errSuperseded
		}
		if w.Runtime == nil {
			w.Runtime = map[string]RoleRuntime{}
		}
		w.Runtime[role] = rt
		return nil
	})
}

// saveStart speichert den Stand eines laufenden Starts; hat inzwischen etwas anderes den Workflow übernommen
// (Stop, Wiederanlauf-Aufräumen), wird nichts geschrieben.
func (s *Service) saveStart(wf Workflow) error {
	_, err := s.store.Mutate(wf.ID, func(w *Workflow) error {
		if w.Status != StatusStarting {
			return errSuperseded
		}
		w.Runtime, w.Status, w.Error = wf.Runtime, wf.Status, wf.Error
		return nil
	})
	return err
}
