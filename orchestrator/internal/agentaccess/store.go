package agentaccess

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
)

// TokenPrefix kennzeichnet ein KI-Zugangs-Token (auch für Geheimnis-Scanner).
const TokenPrefix = "ompai_"

// Funktionsrechte.
const (
	FeatureUse     = "agent.use"
	FeatureStage2  = "agent.stage2"
	FeatureStage3  = "agent.stage3"
	FeatureApprove = "agent.approve"
	FeatureLogs    = "agent.logs"
)

const (
	DefaultTTL     = 8 * time.Hour
	MinTTL         = 5 * time.Minute
	maxActive      = 10
	maxNoteRunes   = 200
	maxScope       = 100
	verifyCache    = 3 * time.Second
	touchEveryTime = time.Minute
)

var (
	ErrInvalid   = errors.New("agentaccess: invalid token")
	ErrExpired   = errors.New("agentaccess: access expired")
	ErrRevoked   = errors.New("agentaccess: access revoked")
	ErrDisabled  = errors.New("agentaccess: AI access is switched off")
	ErrForbidden = errors.New("agentaccess: missing permission")
	ErrNetwork   = errors.New("agentaccess: address not allowed")
	ErrTooMany   = errors.New("agentaccess: too many active accesses")
	ErrBadInput  = errors.New("agentaccess: invalid input")
	ErrUnknown   = errors.New("agentaccess: unknown access")
)

// Scope begrenzt einen Zugang auf Workflows und Nodes; beides leer = keine Grenze.
type Scope struct {
	Workflows []string `json:"workflows,omitempty"`
	Nodes     []string `json:"nodes,omitempty"`
}

// Limited meldet, ob eine Objektgrenze gesetzt ist.
func (s Scope) Limited() bool { return len(s.Workflows) > 0 || len(s.Nodes) > 0 }

// HasWorkflow meldet, ob der Workflow ausdrücklich in der Grenze steht.
func (s Scope) HasWorkflow(id string) bool { return contains(s.Workflows, id) }

// HasNode meldet, ob der Node ausdrücklich in der Grenze steht.
func (s Scope) HasNode(id string) bool { return contains(s.Nodes, id) }

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v && v != "" {
			return true
		}
	}
	return false
}

// Grant ist ein KI-Zugang (ohne Token).
type Grant struct {
	ID         string     `json:"id"`
	Username   string     `json:"username"`
	UserID     string     `json:"-"`
	Epoch      int64      `json:"-"`
	Stage      int        `json:"stage"`
	Scope      Scope      `json:"scope"`
	CIDR       string     `json:"cidr,omitempty"`
	Note       string     `json:"note,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"` // nil = unbegrenzt
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	LastUsedIP string     `json:"lastUsedIp,omitempty"`
	UseCount   int64      `json:"useCount"`
	// Vom Prüfen gefüllt (nicht gespeichert): Person und Organisation, Logs-Recht.
	OrgID string `json:"-"`
	Logs  bool   `json:"logs"`
}

// Status: "active", "expired" oder "revoked".
func (g Grant) Status(now time.Time) string {
	switch {
	case g.RevokedAt != nil:
		return "revoked"
	case g.ExpiresAt != nil && !now.Before(*g.ExpiresAt):
		return "expired"
	}
	return "active"
}

// Users liefert die Person zu einem Namen (implementiert von *auth.Store).
type Users interface {
	ByUsername(ctx context.Context, username string) (auth.User, bool, error)
}

// Features prüft Funktionsrechte (implementiert von *authz.Store).
type Features interface {
	HasFeature(username, feature string) (bool, error)
}

// Store verwaltet die Zugänge.
type Store struct {
	db       *sql.DB
	users    Users
	features Features
	Settings *SettingsStore
	now      func() time.Time

	mu      sync.Mutex
	cache   map[string]cached
	touched map[string]time.Time
}

type cached struct {
	g   Grant
	err error
	at  time.Time
}

// NewStore legt den Speicher an.
func NewStore(db *sql.DB, users Users, features Features, settings *SettingsStore) *Store {
	return &Store{db: db, users: users, features: features, Settings: settings, now: time.Now, cache: map[string]cached{}, touched: map[string]time.Time{}}
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// RandomID liefert n Zufallsbytes als URL-taugliche Zeichenkette.
func RandomID(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CreateParams sind die Angaben für einen neuen Zugang.
type CreateParams struct {
	Stage     int
	Scope     Scope
	CIDR      string
	Note      string
	TTL       time.Duration // 0 = Vorgabe (8 h)
	Unlimited bool
}

func stageFeatures(stage int) []string {
	f := []string{FeatureUse}
	if stage >= 2 {
		f = append(f, FeatureStage2)
	}
	if stage >= 3 {
		f = append(f, FeatureStage3)
	}
	return f
}

func (s *Store) hasAll(username string, features []string) (bool, error) {
	for _, f := range features {
		ok, err := s.features.HasFeature(username, f)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// Create legt einen Zugang für username an und liefert das Token (nur jetzt im Klartext).
func (s *Store) Create(ctx context.Context, username string, p CreateParams) (Grant, string, error) {
	if s.Settings.Get().KillSwitch {
		return Grant{}, "", ErrDisabled
	}
	if p.Stage < 1 || p.Stage > 3 || len(p.Scope.Workflows)+len(p.Scope.Nodes) > maxScope {
		return Grant{}, "", ErrBadInput
	}
	if p.TTL == 0 {
		p.TTL = DefaultTTL
	}
	if !p.Unlimited && p.TTL < MinTTL {
		return Grant{}, "", ErrBadInput
	}
	p.CIDR = strings.TrimSpace(p.CIDR)
	if p.CIDR != "" {
		if _, _, err := net.ParseCIDR(p.CIDR); err != nil {
			return Grant{}, "", ErrBadInput
		}
	}
	if r := []rune(strings.TrimSpace(p.Note)); len(r) > maxNoteRunes {
		p.Note = string(r[:maxNoteRunes])
	}
	ok, err := s.hasAll(username, stageFeatures(p.Stage))
	if err != nil {
		return Grant{}, "", err
	}
	if !ok {
		return Grant{}, "", ErrForbidden
	}
	u, found, err := s.users.ByUsername(ctx, username)
	if err != nil {
		return Grant{}, "", err
	}
	if !found {
		return Grant{}, "", ErrForbidden
	}
	var active int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM agent_access WHERE username = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())`, username).Scan(&active); err != nil {
		return Grant{}, "", err
	}
	if active >= maxActive {
		return Grant{}, "", ErrTooMany
	}
	id, err := RandomID(9)
	if err != nil {
		return Grant{}, "", err
	}
	secret, err := RandomID(32)
	if err != nil {
		return Grant{}, "", err
	}
	token := TokenPrefix + id + "." + secret
	now := s.now().UTC()
	g := Grant{ID: id, Username: username, UserID: u.ID, Epoch: u.SessionsEpoch, Stage: p.Stage, Scope: p.Scope, CIDR: p.CIDR, Note: strings.TrimSpace(p.Note), CreatedAt: now}
	var expires any
	if !p.Unlimited {
		e := now.Add(p.TTL)
		g.ExpiresAt, expires = &e, e
	}
	scope, err := json.Marshal(p.Scope)
	if err != nil {
		return Grant{}, "", err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO agent_access (id, token_hash, username, user_id, epoch, stage, scope, cidr, note, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, g.ID, hashToken(token), username, u.ID, u.SessionsEpoch, g.Stage, string(scope), g.CIDR, g.Note, g.CreatedAt, expires)
	if err != nil {
		return Grant{}, "", err
	}
	return g, token, nil
}

const grantCols = `id, username, user_id, epoch, stage, scope, cidr, note, created_at, expires_at, revoked_at, last_used_at, last_used_ip, use_count`

func scanGrant(row interface{ Scan(...any) error }) (Grant, error) {
	var g Grant
	var scope []byte
	var expires, revoked, last sql.NullTime
	if err := row.Scan(&g.ID, &g.Username, &g.UserID, &g.Epoch, &g.Stage, &scope, &g.CIDR, &g.Note, &g.CreatedAt, &expires, &revoked, &last, &g.LastUsedIP, &g.UseCount); err != nil {
		return Grant{}, err
	}
	if err := json.Unmarshal(scope, &g.Scope); err != nil {
		return Grant{}, err // eine unlesbare Grenze darf nie zu „keine Grenze“ werden
	}
	if expires.Valid {
		g.ExpiresAt = &expires.Time
	}
	if revoked.Valid {
		g.RevokedAt = &revoked.Time
	}
	if last.Valid {
		g.LastUsedAt = &last.Time
	}
	return g, nil
}

// List liefert Zugänge, neueste zuerst; username leer = alle (Administration).
func (s *Store) List(ctx context.Context, username string) ([]Grant, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+grantCols+` FROM agent_access WHERE ($1 = '' OR username = $1) ORDER BY created_at DESC LIMIT 200`, username)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Grant{}
	for rows.Next() {
		g, err := scanGrant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) dropCache() {
	s.mu.Lock()
	s.cache = map[string]cached{}
	s.mu.Unlock()
}

// Revoke beendet einen Zugang; owner leer = beliebiger (Administration). Fremde Zugänge sind für owner unbekannt.
func (s *Store) Revoke(ctx context.Context, id, owner string) error {
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM agent_access WHERE id = $1 AND ($2 = '' OR username = $2))`, id, owner).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrUnknown
	}
	_, err := s.db.ExecContext(ctx, `UPDATE agent_access SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, id)
	s.dropCache()
	return err
}

// RevokeAllOf widerruft alle Zugänge einer Person (Löschen, Sitzungs-Widerruf).
func (s *Store) RevokeAllOf(ctx context.Context, username string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE agent_access SET revoked_at = now() WHERE username = $1 AND revoked_at IS NULL`, username)
	s.dropCache()
	return err
}

// Verify prüft ein Token bei jeder Anfrage: Hash, Ablauf, Widerruf, Not-Aus, Person, Sitzungs-Epoch, Funktionsrechte, Netz.
// Datenbank-Ergebnisse werden höchstens wenige Sekunden zwischengespeichert.
func (s *Store) Verify(ctx context.Context, token, remoteIP string) (Grant, error) {
	if !strings.HasPrefix(token, TokenPrefix) || len(token) > 200 {
		return Grant{}, ErrInvalid
	}
	if s.Settings.Get().KillSwitch {
		return Grant{}, ErrDisabled
	}
	h := hashToken(token)
	now := s.now()
	s.mu.Lock()
	c, ok := s.cache[h]
	s.mu.Unlock()
	if !ok || now.Sub(c.at) >= verifyCache {
		g, err := s.load(ctx, h)
		if err != nil && !isDenial(err) {
			return Grant{}, err // Störung: nicht zwischenspeichern
		}
		c = cached{g: g, err: err, at: now}
		s.mu.Lock()
		if len(s.cache) > 512 {
			s.cache = map[string]cached{}
		}
		s.cache[h] = c
		s.mu.Unlock()
	}
	if c.err != nil {
		return Grant{}, c.err
	}
	switch c.g.Status(now) {
	case "revoked":
		return Grant{}, ErrRevoked
	case "expired":
		return Grant{}, ErrExpired
	}
	if c.g.CIDR != "" {
		_, n, err := net.ParseCIDR(c.g.CIDR)
		ip := net.ParseIP(remoteIP)
		if err != nil || ip == nil || !n.Contains(ip) {
			return Grant{}, ErrNetwork
		}
	}
	return c.g, nil
}

func isDenial(err error) bool {
	return errors.Is(err, ErrInvalid) || errors.Is(err, ErrRevoked) || errors.Is(err, ErrForbidden)
}

func (s *Store) load(ctx context.Context, h string) (Grant, error) {
	var stored string
	row := s.db.QueryRowContext(ctx, `SELECT `+grantCols+` FROM agent_access WHERE token_hash = $1`, h)
	g, err := scanGrant(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Grant{}, ErrInvalid
	}
	if err != nil {
		return Grant{}, err
	}
	stored = h
	if subtle.ConstantTimeCompare([]byte(h), []byte(stored)) != 1 {
		return Grant{}, ErrInvalid
	}
	u, found, err := s.users.ByUsername(ctx, g.Username)
	if err != nil {
		return Grant{}, err
	}
	if !found || u.ID != g.UserID || u.SessionsEpoch != g.Epoch {
		return Grant{}, ErrRevoked
	}
	ok, err := s.hasAll(g.Username, stageFeatures(g.Stage))
	if err != nil {
		return Grant{}, err
	}
	if !ok {
		return Grant{}, ErrForbidden
	}
	g.OrgID = u.OrgID
	if g.Logs, err = s.features.HasFeature(g.Username, FeatureLogs); err != nil {
		return Grant{}, err
	}
	return g, nil
}

// Touch vermerkt Nutzung (Zeit/Adresse höchstens einmal pro Minute; die Adresse bei Wechsel sofort).
func (s *Store) Touch(ctx context.Context, id, ip string) {
	now := s.now()
	key := id + "|" + ip
	s.mu.Lock()
	if last, ok := s.touched[key]; ok && now.Sub(last) < touchEveryTime {
		s.mu.Unlock()
		return
	}
	if len(s.touched) > 512 {
		s.touched = map[string]time.Time{}
	}
	s.touched[key] = now
	s.mu.Unlock()
	_, _ = s.db.ExecContext(ctx, `UPDATE agent_access SET last_used_at = now(), last_used_ip = $2, use_count = use_count + 1 WHERE id = $1`, id, ip)
}

// ExpiringUnnotified liefert aktive Zugänge, deren Ablauf innerhalb von lead liegt und die noch nicht gemeldet sind, und
// markiert sie als gemeldet (jeder Zugang genau einmal). Bei kurzen Laufzeiten gilt höchstens ein Achtel der Laufzeit,
// mindestens eine Stunde.
func (s *Store) ExpiringUnnotified(ctx context.Context, lead time.Duration) ([]Grant, error) {
	rows, err := s.db.QueryContext(ctx, `UPDATE agent_access SET notified_at = now()
		WHERE notified_at IS NULL AND revoked_at IS NULL AND expires_at IS NOT NULL AND expires_at > now()
		  AND expires_at - now() <= LEAST(make_interval(secs => $1), GREATEST(interval '1 hour', (expires_at - created_at) / 8))
		RETURNING `+grantCols, lead.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Grant
	for rows.Next() {
		g, err := scanGrant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
