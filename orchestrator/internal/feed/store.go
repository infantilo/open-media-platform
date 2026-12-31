package feed

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var (
	ErrNotFound = errors.New("feed part not found")
	// ErrRevision: ältere Revision, oder gleiche Revision mit anderem Inhalt.
	ErrRevision = errors.New("revision conflict")
)

// Invalid: das Dokument wurde abgelehnt.
type Invalid []Problem

func (i Invalid) Error() string { return "validation failed" }

// PartInfo beschreibt einen gespeicherten Abschnitt.
type PartInfo struct {
	Part      string    `json:"part"`
	Source    string    `json:"source"`
	Revision  int64     `json:"revision"`
	StartAt   time.Time `json:"startAt"`
	Events    int       `json:"events"`
	UpdatedBy string    `json:"updatedBy"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// State ist der Zustellstand eines Kanals.
type State struct {
	Seq          int64 `json:"seq"`
	DeliveredSeq int64 `json:"deliveredSeq"`
	// LastError: warum der letzte Zustellversuch scheiterte (leer = kein offener Fehler).
	LastError string `json:"lastError,omitempty"`
}

// Result einer Änderung. Unchanged: gleiche Revision, gleicher Inhalt.
type Result struct {
	State
	Unchanged bool `json:"unchanged,omitempty"`
}

type Store struct {
	db  *sql.DB
	now func() time.Time
}

func NewStore(db *sql.DB) *Store { return &Store{db: db, now: time.Now} }

// ValidPart: erlaubter Abschnittsname.
func ValidPart(name string) bool { return partRule.MatchString(name) }

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func documents(ctx context.Context, q queryer, channel string) (map[string]Document, error) {
	rows, err := q.QueryContext(ctx, `SELECT part, document FROM feed_parts WHERE channel_id=$1`, channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Document{}
	for rows.Next() {
		var name string
		var raw []byte
		if err := rows.Scan(&name, &raw); err != nil {
			return nil, err
		}
		var d Document
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, fmt.Errorf("feed: part %s: %w", name, err)
		}
		out[name] = d
	}
	return out, rows.Err()
}

// Documents: alle Abschnitte eines Kanals.
func (s *Store) Documents(ctx context.Context, channel string) (map[string]Document, error) {
	return documents(ctx, s.db, channel)
}

// lock serialisiert Änderungen je Kanal (auch über mehrere Orchestratoren).
func lock(ctx context.Context, tx *sql.Tx, channel string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('feed:' || $1))`, channel)
	return err
}

func bump(ctx context.Context, tx *sql.Tx, channel string) (State, error) {
	var st State
	err := tx.QueryRowContext(ctx, `INSERT INTO feed_delivery (channel_id, seq) VALUES ($1, 1)
		ON CONFLICT (channel_id) DO UPDATE SET seq = feed_delivery.seq + 1 RETURNING seq, delivered_seq`, channel).Scan(&st.Seq, &st.DeliveredSeq)
	return st, err
}

// State: Zustellstand; Null, solange nie etwas geliefert wurde.
func (s *Store) State(ctx context.Context, channel string) (State, error) {
	var st State
	err := s.db.QueryRowContext(ctx, `SELECT seq, delivered_seq, last_error FROM feed_delivery WHERE channel_id=$1`, channel).Scan(&st.Seq, &st.DeliveredSeq, &st.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return State{}, nil
	}
	return st, err
}

// Put ersetzt einen Abschnitt vollständig. dryRun prüft alles und speichert nichts.
func (s *Store) Put(ctx context.Context, channel, part string, d Document, by string, dryRun bool) (Result, error) {
	if !ValidPart(part) {
		return Result{}, Invalid{{Path: "part", Code: "format", Message: "1 to 64 characters: A-Z, a-z, 0-9, . _ -"}}
	}
	// Geprüft wird mit den Vorgaben der Medien (z. B. Dauer aus den Metadaten); gespeichert wird das Gelieferte.
	media, err := s.Media(ctx)
	if err != nil {
		return Result{}, err
	}
	if problems := d.WithDefaults(media).Check(); len(problems) > 0 {
		return Result{}, Invalid(problems)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return Result{}, err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback() //nolint:errcheck // nach Commit wirkungslos
	if err := lock(ctx, tx, channel); err != nil {
		return Result{}, err
	}
	var rev int64
	var old string
	switch err := tx.QueryRowContext(ctx, `SELECT revision, hash FROM feed_parts WHERE channel_id=$1 AND part=$2`, channel, part).Scan(&rev, &old); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return Result{}, err
	case d.Revision == rev && hash == old:
		st, err := s.State(ctx, channel)
		return Result{State: st, Unchanged: true}, err
	case d.Revision <= rev:
		return Result{}, fmt.Errorf("%w: stored revision is %d", ErrRevision, rev)
	}
	all, err := documents(ctx, tx, channel)
	if err != nil {
		return Result{}, err
	}
	all[part] = d
	if problems := Combine(all); len(problems) > 0 {
		return Result{}, Invalid(problems)
	}
	if dryRun {
		st, err := s.State(ctx, channel)
		return Result{State: st}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO feed_parts (channel_id, part, revision, start_at, hash, document, updated_by, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (channel_id, part) DO UPDATE SET revision=$3, start_at=$4, hash=$5, document=$6, updated_by=$7, updated_at=$8`,
		channel, part, d.Revision, d.StartAt, hash, raw, by, s.now().UTC()); err != nil {
		return Result{}, err
	}
	st, err := bump(ctx, tx, channel)
	if err != nil {
		return Result{}, err
	}
	return Result{State: st}, tx.Commit()
}

// Delete zieht einen Abschnitt zurück.
func (s *Store) Delete(ctx context.Context, channel, part string) (State, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := lock(ctx, tx, channel); err != nil {
		return State{}, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM feed_parts WHERE channel_id=$1 AND part=$2`, channel, part)
	if err != nil {
		return State{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return State{}, ErrNotFound
	}
	st, err := bump(ctx, tx, channel)
	if err != nil {
		return State{}, err
	}
	return st, tx.Commit()
}

// Parts listet die Abschnitte nach Startzeit.
func (s *Store) Parts(ctx context.Context, channel string) ([]PartInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT part, document->>'source', revision, start_at, jsonb_array_length(document->'events'), updated_by, updated_at
		FROM feed_parts WHERE channel_id=$1 ORDER BY start_at, part`, channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PartInfo{}
	for rows.Next() {
		var p PartInfo
		if err := rows.Scan(&p.Part, &p.Source, &p.Revision, &p.StartAt, &p.Events, &p.UpdatedBy, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Part: ein gespeicherter Abschnitt.
func (s *Store) Part(ctx context.Context, channel, part string) (Document, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT document FROM feed_parts WHERE channel_id=$1 AND part=$2`, channel, part).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, ErrNotFound
	}
	if err != nil {
		return Document{}, err
	}
	var d Document
	return d, json.Unmarshal(raw, &d)
}

// Channels: alle Kanäle, für die je geliefert wurde.
func (s *Store) Channels(ctx context.Context) (map[string]State, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT channel_id, seq, delivered_seq, last_error FROM feed_delivery`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]State{}
	for rows.Next() {
		var id string
		var st State
		if err := rows.Scan(&id, &st.Seq, &st.DeliveredSeq, &st.LastError); err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}

// Delivered vermerkt den zugestellten Stand.
func (s *Store) Delivered(ctx context.Context, channel string, seq int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE feed_delivery SET delivered_seq=$2, last_error='', delivered_at=$3 WHERE channel_id=$1`, channel, seq, s.now().UTC())
	return err
}

// Failed vermerkt, warum die Zustellung scheiterte.
func (s *Store) Failed(ctx context.Context, channel, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE feed_delivery SET last_error=$2 WHERE channel_id=$1`, channel, reason)
	return err
}

// Ahead hebt den Zähler über den Stand des Nodes (z. B. nach dem Einspielen einer älteren Datenbank).
func (s *Store) Ahead(ctx context.Context, channel string, nodeSeq int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE feed_delivery SET seq=GREATEST(seq, $2 + 1) WHERE channel_id=$1`, channel, nodeSeq)
	return err
}
