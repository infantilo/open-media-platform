package is10

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

// Store hält den Zustand des Autorisierungsservers. Alle Orchestrator-Instanzen eines Clusters teilen ihn (Postgres).
type Store interface {
	// Put legt an oder ersetzt; expires null = läuft nicht ab.
	Put(ctx context.Context, kind, id string, v any, expires time.Time) error
	// Get liest ein nicht abgelaufenes Objekt.
	Get(ctx context.Context, kind, id string, v any) (bool, error)
	// Take liest und löscht in einem Schritt (Einmal-Code, Refresh-Token: nur ein Aufrufer gewinnt).
	Take(ctx context.Context, kind, id string, v any) (bool, error)
	Delete(ctx context.Context, kind, id string) error
	// List liefert alle nicht abgelaufenen Objekte einer Art, nach id sortiert.
	List(ctx context.Context, kind string) ([]json.RawMessage, error)
}

// PGStore ist der Store auf der Tabelle is10_objects.
type PGStore struct{ db *sql.DB }

// NewPGStore baut den Postgres-Store.
func NewPGStore(db *sql.DB) *PGStore { return &PGStore{db: db} }

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func (s *PGStore) Put(ctx context.Context, kind, id string, v any, expires time.Time) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	// Abgelaufenes räumt sich beim Schreiben mit ab.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM is10_objects WHERE expires_at < now()`); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO is10_objects (kind, id, data, expires_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (kind, id) DO UPDATE SET data = EXCLUDED.data, expires_at = EXCLUDED.expires_at`, kind, id, string(data), nullTime(expires))
	return err
}

func scanOne(row *sql.Row, v any) (bool, error) {
	var data []byte
	if err := row.Scan(&data); errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, json.Unmarshal(data, v)
}

func (s *PGStore) Get(ctx context.Context, kind, id string, v any) (bool, error) {
	return scanOne(s.db.QueryRowContext(ctx, `SELECT data FROM is10_objects WHERE kind = $1 AND id = $2 AND (expires_at IS NULL OR expires_at > now())`, kind, id), v)
}

func (s *PGStore) Take(ctx context.Context, kind, id string, v any) (bool, error) {
	return scanOne(s.db.QueryRowContext(ctx, `DELETE FROM is10_objects WHERE kind = $1 AND id = $2 AND (expires_at IS NULL OR expires_at > now()) RETURNING data`, kind, id), v)
}

func (s *PGStore) Delete(ctx context.Context, kind, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM is10_objects WHERE kind = $1 AND id = $2`, kind, id)
	return err
}

func (s *PGStore) List(ctx context.Context, kind string) ([]json.RawMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM is10_objects WHERE kind = $1 AND (expires_at IS NULL OR expires_at > now()) ORDER BY id`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		out = append(out, data)
	}
	return out, rows.Err()
}

// MemStore ist der Store im Arbeitsspeicher (Tests).
type MemStore struct {
	mu sync.Mutex
	m  map[[2]string]memItem
}

type memItem struct {
	data    []byte
	expires time.Time
}

// NewMemStore baut einen leeren Speicher.
func NewMemStore() *MemStore { return &MemStore{m: map[[2]string]memItem{}} }

func (s *MemStore) Put(_ context.Context, kind, id string, v any, expires time.Time) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[[2]string{kind, id}] = memItem{data, expires}
	return nil
}

func (s *MemStore) read(kind, id string, v any, remove bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := [2]string{kind, id}
	it, ok := s.m[k]
	if !ok || (!it.expires.IsZero() && time.Now().After(it.expires)) {
		return false, nil
	}
	if remove {
		delete(s.m, k)
	}
	return true, json.Unmarshal(it.data, v)
}

func (s *MemStore) Get(_ context.Context, kind, id string, v any) (bool, error) {
	return s.read(kind, id, v, false)
}

func (s *MemStore) Take(_ context.Context, kind, id string, v any) (bool, error) {
	return s.read(kind, id, v, true)
}

func (s *MemStore) Delete(_ context.Context, kind, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, [2]string{kind, id})
	return nil
}

func (s *MemStore) List(_ context.Context, kind string) ([]json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for k, it := range s.m {
		if k[0] == kind && (it.expires.IsZero() || time.Now().Before(it.expires)) {
			ids = append(ids, k[1])
		}
	}
	sort.Strings(ids)
	var out []json.RawMessage
	for _, id := range ids {
		out = append(out, s.m[[2]string{kind, id}].data)
	}
	return out, nil
}
