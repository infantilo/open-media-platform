package federation

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrNotFound = errors.New("federation: unbekannter Partner")
	ErrInvite   = errors.New("federation: Einladung ungültig oder verbraucht")
	ErrExists   = errors.New("federation: diese Anlage ist bereits gekoppelt")
)

// Stufen eines Partners: lesen oder buchen (mit Zustimmung).
const (
	LevelRead = "read"
	LevelBook = "book"
)

type Partner struct {
	ID              string     `json:"id"`
	SiteID          string     `json:"siteId"`
	Name            string     `json:"name"`
	Fingerprint     string     `json:"fingerprint"`
	NextFingerprint string     `json:"nextFingerprint,omitempty"`
	URLs            []string   `json:"urls"`
	Level           string     `json:"level"`
	LocalConfirmed  bool       `json:"localConfirmed"`
	RemoteConfirmed bool       `json:"remoteConfirmed"`
	RevokedAt       *time.Time `json:"revokedAt,omitempty"`
	LastContact     *time.Time `json:"lastContact,omitempty"`
	LastError       string     `json:"lastError,omitempty"`
}

// Active: beide Verwaltungen haben den Fingerabdruck bestätigt und die Kopplung besteht.
func (p Partner) Active() bool { return p.RevokedAt == nil && p.LocalConfirmed && p.RemoteConfirmed }

// cleanText kürzt fremde Texte und entfernt Steuerzeichen.
func cleanText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return strings.TrimSpace(s)
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Store) CreateInvite(ctx context.Context, token, by string, ttl time.Duration) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM federation_invites WHERE expires_at < now()`); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO federation_invites (token_hash, expires_at, created_by) VALUES ($1,$2,$3)`, tokenHash(token), time.Now().Add(ttl).UTC(), by)
	return err
}

// Redeem verbraucht eine Einladung und legt den Partner an — beides oder keines.
func (s *Store) Redeem(ctx context.Context, token string, p Partner) (Partner, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE federation_invites SET used_at=now() WHERE token_hash=$1 AND used_at IS NULL AND expires_at > now()`, tokenHash(token))
	if err != nil {
		return p, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return p, ErrInvite
	}
	if p, err = insertPartner(ctx, tx, p); err != nil {
		return p, err
	}
	return p, tx.Commit()
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func insertPartner(ctx context.Context, db execer, p Partner) (Partner, error) {
	p.ID, p.Name = newID(), cleanText(p.Name, 80)
	if p.Level == "" {
		p.Level = LevelRead
	}
	if p.URLs == nil {
		p.URLs = []string{}
	}
	urls, _ := json.Marshal(p.URLs)
	res, err := db.ExecContext(ctx, `INSERT INTO federation_partners (id, site_id, name, fingerprint, urls, level) VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`,
		p.ID, p.SiteID, p.Name, p.Fingerprint, urls, p.Level)
	if err != nil {
		return p, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return p, ErrExists
	}
	return p, nil
}

func (s *Store) AddPartner(ctx context.Context, p Partner) (Partner, error) {
	return insertPartner(ctx, s.db, p)
}

const partnerCols = `id, site_id, name, fingerprint, next_fingerprint, urls, level, local_confirmed, remote_confirmed, revoked_at, last_contact, last_error`

func scanPartner(r interface{ Scan(...any) error }) (Partner, error) {
	var p Partner
	var urls []byte
	var rev, last sql.NullTime
	if err := r.Scan(&p.ID, &p.SiteID, &p.Name, &p.Fingerprint, &p.NextFingerprint, &urls, &p.Level, &p.LocalConfirmed, &p.RemoteConfirmed, &rev, &last, &p.LastError); err != nil {
		return p, err
	}
	_ = json.Unmarshal(urls, &p.URLs)
	if rev.Valid {
		p.RevokedAt = &rev.Time
	}
	if last.Valid {
		p.LastContact = &last.Time
	}
	return p, nil
}

func (s *Store) Partners(ctx context.Context) ([]Partner, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+partnerCols+` FROM federation_partners ORDER BY revoked_at IS NOT NULL, name, created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Partner{}
	for rows.Next() {
		p, err := scanPartner(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) Partner(ctx context.Context, id string) (Partner, error) {
	p, err := scanPartner(s.db.QueryRowContext(ctx, `SELECT `+partnerCols+` FROM federation_partners WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// ByFingerprint findet den gültigen Partner zu einem vorgelegten Zertifikat (auch das angekündigte nächste).
func (s *Store) ByFingerprint(ctx context.Context, fp string) (Partner, error) {
	p, err := scanPartner(s.db.QueryRowContext(ctx, `SELECT `+partnerCols+` FROM federation_partners WHERE revoked_at IS NULL AND (fingerprint=$1 OR next_fingerprint=$1) ORDER BY (fingerprint=$1) DESC LIMIT 1`, fp))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// Confirm bestätigt den verglichenen Fingerabdruck.
func (s *Store) Confirm(ctx context.Context, id, fp string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE federation_partners SET local_confirmed=TRUE WHERE id=$1 AND fingerprint=$2 AND revoked_at IS NULL`, id, strings.ToLower(strings.TrimSpace(fp)))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

// Revoke wirkt sofort und ohne Verbindung zum Partner.
func (s *Store) Revoke(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE federation_partners SET revoked_at=now(), local_confirmed=FALSE, next_fingerprint='' WHERE id=$1 AND revoked_at IS NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetLevel(ctx context.Context, id, level string) error {
	if level != LevelRead && level != LevelBook {
		return ErrInput
	}
	res, err := s.db.ExecContext(ctx, `UPDATE federation_partners SET level=$2 WHERE id=$1 AND revoked_at IS NULL`, id, level)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

// Seen übernimmt, was der Partner über die gesicherte Verbindung über sich sagt. `used` ist das Zertifikat dieser Verbindung:
// war es das angekündigte nächste, gilt es ab jetzt.
func (s *Store) Seen(ctx context.Context, id, used string, h Hello) error {
	next := strings.ToLower(h.NextFingerprint)
	if len(next) != 64 {
		next = ""
	}
	_, err := s.db.ExecContext(ctx, `UPDATE federation_partners SET name=$2, remote_confirmed=$3, last_contact=now(), last_error='',
		fingerprint=CASE WHEN next_fingerprint=$4 THEN $4 ELSE fingerprint END,
		next_fingerprint=CASE WHEN $5=$4 THEN '' ELSE $5 END
		WHERE id=$1 AND revoked_at IS NULL`, id, cleanText(h.Name, 80), h.Confirmed, used, next)
	return err
}

func (s *Store) Failed(ctx context.Context, id, msg string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE federation_partners SET last_error=$2 WHERE id=$1`, id, cleanText(msg, 300))
	return err
}

// ownCert merkt den Fingerabdruck der Anlage und lehnt ein abweichendes Zertifikat ab (Cluster-Rechner mit eigener Datei).
func (s *Store) ownCert(ctx context.Context, fp, next string) error {
	if _, err := s.Identity(ctx); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE federation_identity SET own_fp=$1, next_fp=$2 WHERE own_fp IN ('', $1) OR next_fp=$1`, fp, next)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("federation: dieses Zertifikat ist nicht das der Anlage (auf allen Rechnern dieselben Dateien verwenden)")
	}
	return nil
}
