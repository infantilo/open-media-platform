package billing

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

var (
	errNotFound  = errors.New("nicht gefunden")
	errDuplicate = errors.New("diese Nummer gibt es schon")
)

// Store: die Tabellen des Moduls.
type Store struct{ db *sql.DB }

// CostCenter ist eine Kostenstelle oder Produktionsnummer.
type CostCenter struct {
	ID     string `json:"id"`
	Number string `json:"number"`
	Name   string `json:"name"`
	Kind   string `json:"kind"` // costcenter | production
	Active bool   `json:"active"`
}

// Item ist ein Posten Allgemeinkosten.
type Item struct {
	ID           string  `json:"id"`
	CostCenterID string  `json:"costCenterId"`
	Day          string  `json:"day"`
	Label        string  `json:"label"`
	Amount       float64 `json:"amount"`
	Monthly      bool    `json:"monthly"`
	// Split: "" = auf die Kostenstelle gebucht; sonst nach Nutzung auf alle Verursacher umgelegt.
	Split string `json:"split,omitempty"`
	Until string `json:"until,omitempty"`
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Store) CostCenters(ctx context.Context) ([]CostCenter, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, number, name, kind, active FROM billing_cost_centers ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CostCenter{}
	for rows.Next() {
		var c CostCenter
		if err := rows.Scan(&c.ID, &c.Number, &c.Name, &c.Kind, &c.Active); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveCostCenter legt an (ID leer) oder ändert.
func (s *Store) SaveCostCenter(ctx context.Context, c CostCenter) (CostCenter, error) {
	var taken bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_cost_centers WHERE number=$1 AND id<>$2)`, c.Number, c.ID).Scan(&taken); err != nil {
		return c, err
	}
	if taken {
		return c, errDuplicate
	}
	if c.ID == "" {
		c.ID = newID()
		_, err := s.db.ExecContext(ctx, `INSERT INTO billing_cost_centers (id, number, name, kind, active) VALUES ($1,$2,$3,$4,$5)`, c.ID, c.Number, c.Name, c.Kind, c.Active)
		return c, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE billing_cost_centers SET number=$2, name=$3, kind=$4, active=$5 WHERE id=$1`, c.ID, c.Number, c.Name, c.Kind, c.Active)
	if err != nil {
		return c, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return c, errNotFound
	}
	return c, nil
}

// DeleteCostCenter löscht nur ungenutzte: was schon gebucht ist, bleibt nachvollziehbar (dann deaktivieren).
func (s *Store) DeleteCostCenter(ctx context.Context, id string) (bool, error) {
	var used bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_usage WHERE cost_center_id=$1) OR EXISTS(SELECT 1 FROM billing_items WHERE cost_center_id=$1)`, id).Scan(&used); err != nil || used {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM billing_cost_centers WHERE id=$1`, id)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, errNotFound
	}
	return true, nil
}

func (s *Store) Assignments(ctx context.Context) (map[[2]string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT subject_type, subject_id, cost_center_id FROM billing_assignments`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[2]string]string{}
	for rows.Next() {
		var t, id, cc string
		if err := rows.Scan(&t, &id, &cc); err != nil {
			return nil, err
		}
		out[[2]string{t, id}] = cc
	}
	return out, rows.Err()
}

// Assign ordnet zu (leere Kostenstelle = Zuordnung entfernen); `from` schreibt auch schon Erfasstes ab dann um.
func (s *Store) Assign(ctx context.Context, subjectType, subjectID, costCenter string, from *time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if costCenter == "" {
		_, err = tx.ExecContext(ctx, `DELETE FROM billing_assignments WHERE subject_type=$1 AND subject_id=$2`, subjectType, subjectID)
	} else {
		var ok bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_cost_centers WHERE id=$1)`, costCenter).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errNotFound
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO billing_assignments (subject_type, subject_id, cost_center_id) VALUES ($1,$2,$3)
			ON CONFLICT (subject_type, subject_id) DO UPDATE SET cost_center_id=EXCLUDED.cost_center_id`, subjectType, subjectID, costCenter)
	}
	if err != nil {
		return err
	}
	if from != nil {
		// Umbuchen führt Zeilen derselben Stunde zusammen; aus Zeitplänen festgelegte bleiben.
		if _, err := tx.ExecContext(ctx, `WITH moved AS (DELETE FROM billing_usage WHERE subject_type=$1 AND subject_id=$2 AND hour>=$4 AND NOT fixed RETURNING *)
			INSERT INTO billing_usage (hour, subject_type, subject_id, subject_name, cost_center_id, fixed, seconds, node_seconds, core_seconds, energy_wh, energy_est_wh, runs)
			SELECT hour, subject_type, subject_id, max(subject_name), $3, false, sum(seconds), sum(node_seconds), sum(core_seconds), sum(energy_wh), sum(energy_est_wh), sum(runs)
			FROM moved GROUP BY hour, subject_type, subject_id`, subjectType, subjectID, costCenter, *from); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func addUsage(ctx context.Context, x execer, at time.Time, u usage, runs int) error {
	_, err := x.ExecContext(ctx, `INSERT INTO billing_usage (hour, subject_type, subject_id, subject_name, cost_center_id, seconds, node_seconds, core_seconds, energy_wh, energy_est_wh, runs, fixed)
		VALUES ($1,$2,$3,$4, COALESCE((SELECT id FROM billing_cost_centers WHERE id=$11), (SELECT cost_center_id FROM billing_assignments WHERE subject_type=$2 AND subject_id=$3), ''), $5,$6,$7,$8,$9,$10,
		EXISTS(SELECT 1 FROM billing_cost_centers WHERE id=$11))
		ON CONFLICT (hour, subject_type, subject_id, cost_center_id, fixed) DO UPDATE SET subject_name=EXCLUDED.subject_name,
		seconds=billing_usage.seconds+EXCLUDED.seconds, node_seconds=billing_usage.node_seconds+EXCLUDED.node_seconds,
		core_seconds=billing_usage.core_seconds+EXCLUDED.core_seconds, energy_wh=billing_usage.energy_wh+EXCLUDED.energy_wh,
		energy_est_wh=billing_usage.energy_est_wh+EXCLUDED.energy_est_wh, runs=billing_usage.runs+EXCLUDED.runs`,
		at.UTC().Truncate(time.Hour), u.Subject.Type, u.Subject.ID, u.Subject.Name, u.Seconds, u.NodeSeconds, u.CoreSeconds, u.Energy, u.Guess, runs, u.CostCenter)
	return err
}

// AddUsage addiert einen Abschnitt in die Stunde, getrennt nach Kostenstelle.
func (s *Store) AddUsage(ctx context.Context, at time.Time, u usage, runs int) error {
	return addUsage(ctx, s.db, at, u, runs)
}

// BookRun bucht einen beendeten Prozesslauf genau einmal.
func (s *Store) BookRun(ctx context.Context, f Finished) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO billing_booked_runs (execution_id) VALUES ($1) ON CONFLICT DO NOTHING`, f.ExecutionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	if err := addUsage(ctx, tx, f.CompletedAt, usage{Subject: f.Process, Seconds: f.Duration.Seconds()}, 1); err != nil {
		return err
	}
	return tx.Commit()
}

// Line ist die Summe eines Verursachers je Kostenstelle.
type Line struct {
	CostCenterID string  `json:"costCenterId"`
	Type         string  `json:"type"`
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Hours        float64 `json:"hours"`
	NodeHours    float64 `json:"nodeHours"`
	CoreHours    float64 `json:"coreHours"`
	KWh          float64 `json:"kWh"`
	KWhEstimated float64 `json:"kWhEstimated"`
	Runs         int     `json:"runs"`
	// Share: im Betrag enthaltener Anteil an umgelegten Anlagenkosten.
	Share  float64 `json:"share"`
	Amount float64 `json:"amount"`
}

// Sums liefert die Summen für [from, to).
func (s *Store) Sums(ctx context.Context, from, to time.Time) ([]Line, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cost_center_id, subject_type, subject_id, max(subject_name), sum(seconds)/3600, sum(node_seconds)/3600, sum(core_seconds)/3600,
		sum(energy_wh)/1000, sum(energy_est_wh)/1000, sum(runs) FROM billing_usage WHERE hour>=$1 AND hour<$2 GROUP BY cost_center_id, subject_type, subject_id ORDER BY cost_center_id, subject_type, max(subject_name)`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Line{}
	for rows.Next() {
		var l Line
		if err := rows.Scan(&l.CostCenterID, &l.Type, &l.ID, &l.Name, &l.Hours, &l.NodeHours, &l.CoreHours, &l.KWh, &l.KWhEstimated, &l.Runs); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) Items(ctx context.Context) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, cost_center_id, to_char(day,'YYYY-MM-DD'), label, amount, monthly, split, COALESCE(to_char(until,'YYYY-MM-DD'),'') FROM billing_items ORDER BY day DESC, label`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var i Item
		if err := rows.Scan(&i.ID, &i.CostCenterID, &i.Day, &i.Label, &i.Amount, &i.Monthly, &i.Split, &i.Until); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Store) AddItem(ctx context.Context, i Item, actor string) (Item, error) {
	i.ID = newID()
	var until any
	if i.Until != "" {
		until = i.Until
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO billing_items (id, cost_center_id, day, label, amount, monthly, until, created_by, split) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		i.ID, i.CostCenterID, i.Day, i.Label, i.Amount, i.Monthly, until, actor, i.Split)
	return i, err
}

func (s *Store) DeleteItem(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM billing_items WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

// Rates: abweichende Stundensätze je Verursacher.
func (s *Store) Rates(ctx context.Context) (map[[2]string]float64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT subject_type, subject_id, per_hour FROM billing_rates`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[2]string]float64{}
	for rows.Next() {
		var t, id string
		var v float64
		if err := rows.Scan(&t, &id, &v); err != nil {
			return nil, err
		}
		out[[2]string{t, id}] = v
	}
	return out, rows.Err()
}

// SetRate setzt den Stundensatz; 0 = wieder der allgemeine.
func (s *Store) SetRate(ctx context.Context, subjectType, subjectID string, perHour float64) error {
	if perHour == 0 {
		_, err := s.db.ExecContext(ctx, `DELETE FROM billing_rates WHERE subject_type=$1 AND subject_id=$2`, subjectType, subjectID)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO billing_rates (subject_type, subject_id, per_hour) VALUES ($1,$2,$3)
		ON CONFLICT (subject_type, subject_id) DO UPDATE SET per_hour=EXCLUDED.per_hour`, subjectType, subjectID, perHour)
	return err
}
