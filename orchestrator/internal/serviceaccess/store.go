// Package serviceaccess verwaltet Dienstzugänge: langlebige, widerrufbare Token für externe Systeme. Gespeichert wird nur der
// Hashwert; was ein Token darf, bestimmen Freigaben (Scopes), Kanäle und Netze. Die erlaubten Routen stehen in httpapi.
package serviceaccess

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	TokenPrefix = "ompsv_"
	// MaxLifetime begrenzt die Laufzeit (24 Monate); RotationGrace gilt der alte Token nach einem Wechsel noch.
	MaxLifetime   = 731 * 24 * time.Hour
	RotationGrace = 24 * time.Hour

	ScheduleRead  = "schedule.read"
	ScheduleWrite = "schedule.write"
	AdsWrite      = "ads.write"
	AsRunRead     = "asrun.read"
	MediaWrite    = "media.write"
)

// Scopes: alle Freigaben. channelBound braucht mindestens einen Kanal.
var (
	Scopes       = []string{ScheduleRead, ScheduleWrite, AdsWrite, AsRunRead, MediaWrite}
	channelBound = []string{ScheduleRead, ScheduleWrite, AdsWrite, AsRunRead}
	nameRule     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)
)

var (
	ErrInvalid  = errors.New("unauthorized")
	ErrNotFound = errors.New("service access not found")
	ErrExists   = errors.New("a service access with this name already exists")
)

// InputError nennt das beanstandete Feld.
type InputError struct{ Field, Message string }

func (e InputError) Error() string { return e.Field + ": " + e.Message }

// Access ist ein Dienstzugang ohne Token.
type Access struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"`
	Channels  []string   `json:"channels"`
	CIDRs     []string   `json:"cidrs"`
	OrgID     string     `json:"orgId"`
	CreatedBy string     `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
	LastUsed  *time.Time `json:"lastUsedAt,omitempty"`
	LastIP    string     `json:"lastIp,omitempty"`
}

// Params: Angaben beim Anlegen.
type Params struct {
	Name      string    `json:"name" api:"required"`
	Scopes    []string  `json:"scopes" api:"required"`
	Channels  []string  `json:"channels"`
	CIDRs     []string  `json:"cidrs"`
	ExpiresAt time.Time `json:"expiresAt" api:"required"`
}

// Has: Freigabe vorhanden?
func (a Access) Has(scope string) bool { return slices.Contains(a.Scopes, scope) }

// OnChannel: Kanal freigegeben?
func (a Access) OnChannel(id string) bool { return slices.Contains(a.Channels, id) }

type Store struct {
	db  *sql.DB
	now func() time.Time
}

func NewStore(db *sql.DB) *Store { return &Store{db: db, now: time.Now} }

func (p *Params) check(now time.Time) error {
	if !nameRule.MatchString(p.Name) {
		return InputError{"name", "2 to 40 characters: a-z, 0-9 and -"}
	}
	if len(p.Scopes) == 0 {
		return InputError{"scopes", "at least one of " + strings.Join(Scopes, ", ")}
	}
	for _, s := range p.Scopes {
		if !slices.Contains(Scopes, s) {
			return InputError{"scopes", "allowed: " + strings.Join(Scopes, ", ")}
		}
	}
	if len(p.Channels) > 50 {
		return InputError{"channels", "at most 50"}
	}
	if len(p.Channels) == 0 && slices.ContainsFunc(p.Scopes, func(s string) bool { return slices.Contains(channelBound, s) }) {
		return InputError{"channels", "at least one channel is required for these scopes"}
	}
	if len(p.CIDRs) > 20 {
		return InputError{"cidrs", "at most 20"}
	}
	for _, c := range p.CIDRs {
		if _, _, err := net.ParseCIDR(c); err != nil {
			return InputError{"cidrs", "not a network in CIDR notation (e.g. 10.0.0.0/8)"}
		}
	}
	if !p.ExpiresAt.After(now) || p.ExpiresAt.After(now.Add(MaxLifetime)) {
		return InputError{"expiresAt", "must be in the future and at most 24 months ahead"}
	}
	return nil
}

func random(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newToken() (string, error) {
	s, err := random(32)
	return TokenPrefix + s, err
}

func list(v []string) []byte {
	if v == nil {
		v = []string{}
	}
	b, _ := json.Marshal(v)
	return b
}

// Create legt einen Zugang an und gibt den Token zurück — nur dieses eine Mal.
func (s *Store) Create(ctx context.Context, createdBy, orgID string, p Params) (Access, string, error) {
	now := s.now().UTC()
	if err := p.check(now); err != nil {
		return Access{}, "", err
	}
	id, err := random(9)
	if err != nil {
		return Access{}, "", err
	}
	token, err := newToken()
	if err != nil {
		return Access{}, "", err
	}
	a := Access{ID: "svc-" + id, Name: p.Name, Scopes: p.Scopes, Channels: append([]string{}, p.Channels...), CIDRs: append([]string{}, p.CIDRs...), OrgID: orgID, CreatedBy: createdBy, CreatedAt: now, ExpiresAt: p.ExpiresAt.UTC()}
	res, err := s.db.ExecContext(ctx, `INSERT INTO service_access (id, name, token_hash, scopes, channels, cidrs, org_id, created_by, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (name) WHERE revoked_at IS NULL DO NOTHING`,
		a.ID, a.Name, hashToken(token), list(a.Scopes), list(a.Channels), list(a.CIDRs), a.OrgID, a.CreatedBy, a.CreatedAt, a.ExpiresAt)
	if err != nil {
		return Access{}, "", fmt.Errorf("serviceaccess: create: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Access{}, "", ErrExists
	}
	return a, token, nil
}

const columns = `id, name, scopes, channels, cidrs, org_id, created_by, created_at, expires_at, revoked_at, last_used_at, last_ip`

func scan(row interface{ Scan(...any) error }) (Access, error) {
	var a Access
	var scopes, channels, cidrs []byte
	if err := row.Scan(&a.ID, &a.Name, &scopes, &channels, &cidrs, &a.OrgID, &a.CreatedBy, &a.CreatedAt, &a.ExpiresAt, &a.RevokedAt, &a.LastUsed, &a.LastIP); err != nil {
		return a, err
	}
	return a, errors.Join(json.Unmarshal(scopes, &a.Scopes), json.Unmarshal(channels, &a.Channels), json.Unmarshal(cidrs, &a.CIDRs))
}

// List: alle Zugänge einer Organisation, auch widerrufene (Nachvollziehbarkeit).
func (s *Store) List(ctx context.Context, orgID string) ([]Access, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM service_access WHERE org_id=$1 ORDER BY created_at DESC`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Access{}
	for rows.Next() {
		a, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Verify prüft Token, Laufzeit und Absendernetz und vermerkt die Benutzung.
func (s *Store) Verify(ctx context.Context, token, remoteIP string) (Access, error) {
	if !strings.HasPrefix(token, TokenPrefix) || len(token) > 200 {
		return Access{}, ErrInvalid
	}
	h, now := hashToken(token), s.now().UTC()
	a, err := scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM service_access
		WHERE (token_hash=$1 OR (prev_hash=$1 AND prev_until > $2)) AND revoked_at IS NULL AND expires_at > $2`, h, now))
	if errors.Is(err, sql.ErrNoRows) {
		return Access{}, ErrInvalid
	}
	if err != nil {
		return Access{}, err
	}
	if len(a.CIDRs) > 0 {
		ip := net.ParseIP(remoteIP)
		if ip == nil || !slices.ContainsFunc(a.CIDRs, func(c string) bool { _, n, err := net.ParseCIDR(c); return err == nil && n.Contains(ip) }) {
			return Access{}, ErrInvalid
		}
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE service_access SET last_used_at=$2, last_ip=$3 WHERE id=$1`, a.ID, now, remoteIP)
	return a, nil
}

// Rotate erzeugt einen neuen Token; der bisherige gilt noch RotationGrace.
func (s *Store) Rotate(ctx context.Context, id, orgID string) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE service_access SET prev_hash=token_hash, prev_until=$3, token_hash=$4 WHERE id=$1 AND org_id=$2 AND revoked_at IS NULL`,
		id, orgID, s.now().UTC().Add(RotationGrace), hashToken(token))
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	return token, nil
}

// Revoke sperrt den Zugang sofort (auch den alten Token nach einem Wechsel).
func (s *Store) Revoke(ctx context.Context, id, orgID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE service_access SET revoked_at=$3 WHERE id=$1 AND org_id=$2 AND revoked_at IS NULL`, id, orgID, s.now().UTC())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
