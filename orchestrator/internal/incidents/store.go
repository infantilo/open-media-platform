package incidents

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrUnknown = errors.New("incidents: unknown incident")

// Entry ist ein Eintrag zum Fall (Notiz, Rückmeldung, Übergabe, Schließen).
type Entry struct {
	At    time.Time      `json:"at"`
	Actor string         `json:"actor,omitempty"`
	Kind  string         `json:"kind"`
	Data  map[string]any `json:"data,omitempty"`
}

// Feedback: wie oft die Handgriffe zu einer Regel geholfen haben.
type Feedback struct {
	Helped int `json:"helped"`
	Total  int `json:"total"`
}

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

const columns = `id, rule, root_node, root_label, severity, state, opened_at, last_seen_at, closed_at, closed_by, occurrences, affected, result`

func scan(row interface{ Scan(...any) error }) (Incident, error) {
	var i Incident
	var closed sql.NullTime
	var affected, result []byte
	err := row.Scan(&i.ID, &i.Rule, &i.Root, &i.RootLabel, &i.Severity, &i.State, &i.OpenedAt, &i.LastSeenAt, &closed, &i.ClosedBy, &i.Occurrences, &affected, &result)
	if err != nil {
		return i, err
	}
	i.ClosedAt = closed.Time
	if err := json.Unmarshal(affected, &i.Affected); err != nil {
		return i, err
	}
	return i, json.Unmarshal(result, &i.Result)
}

func (s *Store) query(ctx context.Context, where string, args ...any) ([]Incident, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM incidents `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Incident{}
	for rows.Next() {
		i, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// Active: nicht geschlossene Fälle und seit since gesehene.
func (s *Store) Active(ctx context.Context, since time.Time) ([]Incident, error) {
	return s.query(ctx, `WHERE state <> 'closed' OR last_seen_at >= $1`, since.UTC())
}

// List: offene zuerst, dann die zuletzt gesehenen.
func (s *Store) List(ctx context.Context, limit int) ([]Incident, error) {
	return s.query(ctx, `ORDER BY (state = 'closed'), last_seen_at DESC LIMIT $1`, limit)
}

func (s *Store) Get(ctx context.Context, id int64) (Incident, error) {
	i, err := scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM incidents WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return i, ErrUnknown
	}
	return i, err
}

// Save legt an (ID 0) oder schreibt fort.
func (s *Store) Save(ctx context.Context, i Incident) (int64, error) {
	affected, _ := json.Marshal(i.Affected)
	result, err := json.Marshal(i.Result)
	if err != nil {
		return 0, err
	}
	var closed any
	if !i.ClosedAt.IsZero() {
		closed = i.ClosedAt.UTC()
	}
	args := []any{i.Rule, i.Root, i.RootLabel, i.Severity, i.State, i.OpenedAt.UTC(), i.LastSeenAt.UTC(), closed, i.ClosedBy, i.Occurrences, affected, result}
	if i.ID == 0 {
		var id int64
		err := s.db.QueryRowContext(ctx, `INSERT INTO incidents (rule, root_node, root_label, severity, state, opened_at, last_seen_at, closed_at, closed_by, occurrences, affected, result)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`, args...).Scan(&id)
		return id, err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE incidents SET rule=$1, root_node=$2, root_label=$3, severity=$4, state=$5, opened_at=$6, last_seen_at=$7, closed_at=$8, closed_by=$9, occurrences=$10, affected=$11, result=$12 WHERE id=$13`, append(args, i.ID)...)
	return i.ID, err
}

func (s *Store) AddEntry(ctx context.Context, id int64, e Entry) error {
	data, _ := json.Marshal(e.Data)
	if e.Data == nil {
		data = []byte("{}")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO incident_entries (incident_id, actor, kind, data) VALUES ($1,$2,$3,$4)`, id, e.Actor, e.Kind, data)
	return err
}

func (s *Store) Entries(ctx context.Context, id int64) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT at, actor, kind, data FROM incident_entries WHERE incident_id = $1 ORDER BY at, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		var data []byte
		if err := rows.Scan(&e.At, &e.Actor, &e.Kind, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &e.Data); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// FeedbackByRule zählt je Fall die letzte Rückmeldung.
func (s *Store) FeedbackByRule(ctx context.Context) (map[string]Feedback, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT rule, count(*) FILTER (WHERE helped), count(*) FROM (
		SELECT DISTINCT ON (e.incident_id) i.rule, (e.data->>'helped')::boolean AS helped
		FROM incident_entries e JOIN incidents i ON i.id = e.incident_id WHERE e.kind = 'step' ORDER BY e.incident_id, e.at DESC) f GROUP BY rule`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Feedback{}
	for rows.Next() {
		var rule string
		var f Feedback
		if err := rows.Scan(&rule, &f.Helped, &f.Total); err != nil {
			return nil, err
		}
		out[rule] = f
	}
	return out, rows.Err()
}

// Purge löscht geschlossene Fälle, die älter als days sind (<= 0 = nie).
func (s *Store) Purge(ctx context.Context, days int) error {
	if days <= 0 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM incidents WHERE state = 'closed' AND last_seen_at < now() - make_interval(days => $1)`, days)
	return err
}
