package federation

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

var ErrInput = errors.New("federation: ungültige Eingabe")

type Identity struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Epoch string `json:"epoch"`
	Clock string `json:"clock"`
}

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// Identity liefert die Kennung der Anlage und legt sie beim ersten Aufruf an.
func (s *Store) Identity(ctx context.Context) (Identity, error) {
	var system string
	// Ohne Recht auf pg_control_system bleibt die Erkennung aus; die Kennung gilt trotzdem.
	_ = s.db.QueryRowContext(ctx, `SELECT system_identifier::text FROM pg_control_system()`).Scan(&system)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO federation_identity (id, epoch, db_system) VALUES ($1,$2,$3) ON CONFLICT (one) DO NOTHING`, newID(), newID(), system); err != nil {
		return Identity{}, fmt.Errorf("federation: Kennung anlegen: %w", err)
	}
	if system != "" {
		if _, err := s.db.ExecContext(ctx, `UPDATE federation_identity SET epoch=$1, db_system=$2 WHERE db_system<>$2`, newID(), system); err != nil {
			return Identity{}, fmt.Errorf("federation: Epoche: %w", err)
		}
	}
	var i Identity
	err := s.db.QueryRowContext(ctx, `SELECT id, name, epoch, clock FROM federation_identity`).Scan(&i.ID, &i.Name, &i.Epoch, &i.Clock)
	return i, err
}

// SetIdentity ändert Anzeigename und Taktquelle.
func (s *Store) SetIdentity(ctx context.Context, name, clock string) (Identity, error) {
	name = strings.TrimSpace(name)
	switch clock {
	case ClockPTP, ClockNTP, ClockFree, ClockUnknown:
	default:
		return Identity{}, fmt.Errorf("%w: Taktquelle", ErrInput)
	}
	if utf8.RuneCountInString(name) > 80 || strings.ContainsFunc(name, func(r rune) bool { return r < 32 }) {
		return Identity{}, fmt.Errorf("%w: Name", ErrInput)
	}
	if _, err := s.Identity(ctx); err != nil {
		return Identity{}, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE federation_identity SET name=$1, clock=$2`, name, clock); err != nil {
		return Identity{}, err
	}
	return s.Identity(ctx)
}

// Reset vergibt eine neue Kennung: für eine Anlage, die als Kopie einer anderen entstanden ist. Partner müssen neu gekoppelt werden.
func (s *Store) Reset(ctx context.Context) (Identity, error) {
	if _, err := s.Identity(ctx); err != nil {
		return Identity{}, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE federation_identity SET id=$1, epoch=$2, own_fp='', next_fp=''`, newID(), newID()); err != nil {
		return Identity{}, err
	}
	return s.Identity(ctx)
}
