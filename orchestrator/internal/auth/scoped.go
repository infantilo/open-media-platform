package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Eng begrenzte, kurzlebige Tokens (Fachdienste N2/N3): „Medien-URL“ (eine bestimmte Datei lesen) und „Vollmacht“ (ein Dienst
// handelt für eine Person). Sie werden mit dem Schlüssel der Anmeldetokens signiert (damit jeder Orchestrator des Clusters sie
// prüfen kann), sind aber nie als Anmeldetoken gültig: anderer Aufbau (`s1.<art>.<nutzlast>.<signatur>`, kein JWT), die Art steckt
// in der Signatur, und `Verify` verlangt die erwartete Art.

var (
	// ErrScopedInvalid: Aufbau, Signatur oder Art stimmen nicht.
	ErrScopedInvalid = errors.New("auth: scoped token invalid")
	// ErrScopedExpired: abgelaufen.
	ErrScopedExpired = errors.New("auth: scoped token expired")
)

type scopedEnvelope struct {
	Exp int64           `json:"exp"`
	Iat int64           `json:"iat"`
	D   json.RawMessage `json:"d"`
}

// IssueScoped stellt ein Token der Art `kind` für `payload` aus; es gilt `ttl` ab jetzt.
func (s *Signer) IssueScoped(kind string, payload any, ttl time.Duration, now time.Time) (string, error) {
	if kind == "" || strings.ContainsAny(kind, ". ") || ttl <= 0 {
		return "", ErrScopedInvalid
	}
	d, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	env, err := json.Marshal(scopedEnvelope{Exp: now.Add(ttl).Unix(), Iat: now.Unix(), D: d})
	if err != nil {
		return "", err
	}
	unsigned := "s1." + kind + "." + base64.RawURLEncoding.EncodeToString(env)
	return unsigned + "." + s.sign(unsigned), nil
}

// VerifyScoped prüft Signatur, Art und Ablauf und schreibt die Nutzlast nach `out`.
func (s *Signer) VerifyScoped(kind, token string, out any, now time.Time) error {
	parts := strings.Split(token, ".")
	if len(parts) != 4 || parts[0] != "s1" || parts[1] != kind {
		return ErrScopedInvalid
	}
	unsigned := strings.Join(parts[:3], ".")
	if !s.signedByUs(unsigned, parts[3]) {
		return ErrScopedInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return ErrScopedInvalid
	}
	var env scopedEnvelope
	if json.Unmarshal(raw, &env) != nil {
		return ErrScopedInvalid
	}
	if now.Unix() > env.Exp {
		return ErrScopedExpired
	}
	if json.Unmarshal(env.D, out) != nil {
		return ErrScopedInvalid
	}
	return nil
}

// IssueScoped / VerifyScoped: dieselben Funktionen am Dienst (er hält den Signierer).
func (s *Service) IssueScoped(kind string, payload any, ttl time.Duration) (string, error) {
	return s.signer.IssueScoped(kind, payload, ttl, time.Now())
}

func (s *Service) VerifyScoped(kind, token string, out any) error {
	return s.signer.VerifyScoped(kind, token, out, time.Now())
}

// PrincipalFor liefert den Principal des Nutzerkontos `username` (frisch aus dem Speicher) — für Vollmachten, bei denen ein Dienst
// im Namen der Person handelt. Gelöschte Konten ergeben einen Fehler.
func (s *Service) PrincipalFor(ctx context.Context, username string) (Principal, error) {
	u, ok, err := s.cachedByUsername(ctx, username)
	if err != nil {
		return Principal{}, err
	}
	if !ok {
		return Principal{}, ErrTokenRevoked
	}
	return Principal{UserID: u.ID, Username: u.Username, Epoch: u.SessionsEpoch, OrgID: u.OrgID}, nil
}
