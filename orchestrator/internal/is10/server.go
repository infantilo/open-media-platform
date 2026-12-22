// Package is10 ist der Autorisierungsserver nach AMWA IS-10 v1.0 (OAuth 2.0 mit JWT, RS512) und BCP-003-02:
// Metadaten (RFC 8414), JWKS, Token (client_credentials, authorization_code mit PKCE, refresh_token), Authorize,
// Client-Registrierung (RFC 7591, nur mit Registrierungs-Token des Betreibers) und Widerruf (RFC 7009).
package is10

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// BasePath ist der gemeinsame Pfad der Endpunkte.
const BasePath = "/x-nmos/auth/v1.0"

// Scopes sind die NMOS-APIs, für die Tokens ausgestellt werden (Scope = API-Name, IS-10).
var Scopes = []string{"channelmapping", "configuration", "connection", "events", "ncp", "node", "query", "registration"}

// Schreibrechte auf Konfiguration und Steuerprotokoll ändern das Gerät selbst und verlangen mehr als den Betrieb.
var configScopes = []string{"configuration", "ncp"}

const (
	accessTTL  = time.Hour // IS-10: höchstens eine Stunde
	codeTTL    = time.Minute
	refreshTTL = 30 * 24 * time.Hour
	initialTTL = 24 * time.Hour

	kindClient  = "client"
	kindInitial = "initial"
	kindCode    = "code"
	kindRefresh = "refresh"
	kindJTI     = "jti"
)

// Rights ist, was ein angemeldeter Mensch darf.
type Rights struct{ Read, Write, Configure bool }

// Users prüft Anmeldungen am Authorize-Endpunkt.
type Users interface {
	// Verify meldet bei falschen Daten einen Fehler; name ist der kanonische Nutzername.
	Verify(ctx context.Context, username, password string) (name string, rights Rights, err error)
}

// Limiter drosselt Fehlanmeldungen (auth.LoginLockout).
type Limiter interface {
	Locked(username string) bool
	RecordFailure(username string)
	RecordSuccess(username string)
}

// Config richtet den Server ein.
type Config struct {
	// Issuer: die öffentliche Basis-URL ohne Schrägstrich am Ende, z. B. https://auth.example:8443.
	Issuer string
	// Audience kommt als aud in jedes Token; leer = ["*"].
	Audience []string
	Store    Store
	Users    Users
	Limiter  Limiter
	Sealer   Sealer
	// Audit protokolliert Registrierungen, Freigaben und Token-Ausgaben (ohne Geheimnisse).
	Audit func(subject, event string)
}

// Server ist der Autorisierungsserver.
type Server struct {
	cfg Config
	now func() time.Time

	mu     sync.Mutex
	parsed map[string]rsaKey
}

// New baut den Server.
func New(cfg Config) *Server {
	cfg.Issuer = strings.TrimRight(cfg.Issuer, "/")
	if len(cfg.Audience) == 0 {
		cfg.Audience = []string{"*"}
	}
	if cfg.Audit == nil {
		cfg.Audit = func(string, string) {}
	}
	return &Server{cfg: cfg, now: time.Now, parsed: map[string]rsaKey{}}
}

// Client ist ein registrierter OAuth-Client.
type Client struct {
	ID           string          `json:"client_id"`
	SecretHash   string          `json:"secret_hash,omitempty"`
	Name         string          `json:"client_name,omitempty"`
	AuthMethod   string          `json:"token_endpoint_auth_method"`
	GrantTypes   []string        `json:"grant_types"`
	RedirectURIs []string        `json:"redirect_uris,omitempty"`
	Scope        []string        `json:"scope"`
	Write        bool            `json:"write"`
	JWKS         json.RawMessage `json:"jwks,omitempty"`
	JWKSURI      string          `json:"jwks_uri,omitempty"`
	Issued       time.Time       `json:"issued"`
}

type initialToken struct {
	Scope     []string  `json:"scope"`
	Write     bool      `json:"write"`
	CreatedBy string    `json:"createdBy"`
	Expires   time.Time `json:"expires"`
}

type grantData struct {
	ClientID  string   `json:"clientId"`
	Subject   string   `json:"sub"`
	Scope     []string `json:"scope"`
	WriteFor  []string `json:"write"`
	Redirect  string   `json:"redirect,omitempty"`
	Challenge string   `json:"challenge,omitempty"`
	Method    string   `json:"method,omitempty"`
}

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // ohne Zufall gibt es keine Geheimnisse
	}
	return b64.EncodeToString(b)
}

func hashSecret(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// NewInitialToken stellt ein einmal verwendbares Registrierungs-Token aus (Freigabe durch den Betreiber, IS-10).
func (s *Server) NewInitialToken(ctx context.Context, scope []string, write bool, by string) (string, time.Time, error) {
	if len(scope) == 0 {
		return "", time.Time{}, fmt.Errorf("scope required")
	}
	for _, sc := range scope {
		if !slices.Contains(Scopes, sc) {
			return "", time.Time{}, fmt.Errorf("unknown scope %q", sc)
		}
	}
	tok := randomToken(32)
	exp := s.now().Add(initialTTL)
	err := s.cfg.Store.Put(ctx, kindInitial, hashSecret(tok), initialToken{Scope: scope, Write: write, CreatedBy: by, Expires: exp}, exp)
	s.cfg.Audit(by, "initial access token created scope="+strings.Join(scope, ","))
	return tok, exp, err
}

// Clients listet die registrierten Clients (ohne Geheimnis-Prüfsumme).
func (s *Server) Clients(ctx context.Context) ([]Client, error) {
	raw, err := s.cfg.Store.List(ctx, kindClient)
	if err != nil {
		return nil, err
	}
	out := []Client{}
	for _, r := range raw {
		var c Client
		if err := json.Unmarshal(r, &c); err != nil {
			return nil, err
		}
		c.SecretHash = ""
		out = append(out, c)
	}
	return out, nil
}

// DeleteClient entfernt einen Client; seine Refresh-Tokens werden damit wertlos. Ausgestellte Access-Tokens laufen ab.
func (s *Server) DeleteClient(ctx context.Context, id, by string) error {
	s.cfg.Audit(by, "client deleted "+id)
	return s.cfg.Store.Delete(ctx, kindClient, id)
}

// Metadata ist die Antwort von /.well-known/oauth-authorization-server.
func (s *Server) Metadata() map[string]any {
	base := s.cfg.Issuer + BasePath
	return map[string]any{
		"issuer":                                           s.cfg.Issuer,
		"authorization_endpoint":                           base + "/authorize",
		"token_endpoint":                                   base + "/token",
		"jwks_uri":                                         base + "/jwks",
		"registration_endpoint":                            base + "/register",
		"revocation_endpoint":                              base + "/revoke",
		"scopes_supported":                                 Scopes,
		"response_types_supported":                         []string{"code"},
		"grant_types_supported":                            []string{"authorization_code", "client_credentials", "refresh_token"},
		"code_challenge_methods_supported":                 []string{"S256", "plain"},
		"token_endpoint_auth_methods_supported":            []string{"client_secret_basic", "private_key_jwt", "none"},
		"token_endpoint_auth_signing_alg_values_supported": []string{"RS256", "RS384", "RS512"},
	}
}

// Handler liefert alle öffentlichen Endpunkte.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	meta := func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, s.Metadata()) }
	list := func(v ...string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, v) }
	}
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", meta)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server"+BasePath, meta)
	mux.HandleFunc("GET /x-nmos/{$}", list("auth/"))
	mux.HandleFunc("GET /x-nmos/auth/{$}", list("v1.0/"))
	mux.HandleFunc("GET "+BasePath+"/{$}", list("authorize/", "jwks/", "register/", "revoke/", "token/"))
	mux.HandleFunc("GET "+BasePath+"/jwks", s.handleJWKS)
	mux.HandleFunc("POST "+BasePath+"/token", s.handleToken)
	mux.HandleFunc("GET "+BasePath+"/authorize", s.handleAuthorize)
	mux.HandleFunc("POST "+BasePath+"/authorize", s.handleAuthorize)
	mux.HandleFunc("POST "+BasePath+"/register", s.handleRegister)
	mux.HandleFunc("POST "+BasePath+"/revoke", s.handleRevoke)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			w.WriteHeader(http.StatusOK)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Cache-Control", "no-store")
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Basic realm="nmos-auth"`)
	}
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

func serverError(w http.ResponseWriter) {
	oauthError(w, http.StatusInternalServerError, "invalid_request", "internal error")
}

func (s *Server) handleJWKS(w http.ResponseWriter, r *http.Request) {
	keys, err := s.keys(r.Context())
	if err != nil {
		serverError(w)
		return
	}
	out := []map[string]string{}
	for _, k := range keys {
		out = append(out, jwk(k))
	}
	writeJSON(w, 200, map[string]any{"keys": out})
}

func (s *Server) client(ctx context.Context, id string) (Client, bool, error) {
	var c Client
	ok, err := s.cfg.Store.Get(ctx, kindClient, id, &c)
	return c, ok, err
}

// authenticateClient prüft die Anmeldung des Clients am Token- bzw. Widerrufs-Endpunkt nach seiner registrierten Methode.
func (s *Server) authenticateClient(r *http.Request) (Client, bool) {
	ctx := r.Context()
	if typ := r.PostFormValue("client_assertion_type"); typ != "" {
		return s.clientFromAssertion(ctx, typ, r.PostFormValue("client_assertion"))
	}
	if id, secret, ok := r.BasicAuth(); ok {
		// RFC 6749 §2.3.1: ID und Geheimnis sind im Basic-Header URL-kodiert.
		if v, err := url.QueryUnescape(id); err == nil {
			id = v
		}
		if v, err := url.QueryUnescape(secret); err == nil {
			secret = v
		}
		c, found, err := s.client(ctx, id)
		if err != nil || !found || c.AuthMethod != "client_secret_basic" ||
			subtle.ConstantTimeCompare([]byte(c.SecretHash), []byte(hashSecret(secret))) != 1 {
			return Client{}, false
		}
		return c, true
	}
	// Öffentlicher Client (kein Geheimnis): nur mit PKCE nutzbar.
	c, found, err := s.client(ctx, r.PostFormValue("client_id"))
	if err != nil || !found || c.AuthMethod != "none" {
		return Client{}, false
	}
	return c, true
}

func splitScope(s string) []string {
	f := strings.Fields(s)
	slices.Sort(f)
	return slices.Compact(f)
}

// restrict: die angeforderten Scopes, sofern alle erlaubt sind; ohne Anforderung alle erlaubten.
func restrict(requested string, allowed []string) ([]string, bool) {
	req := splitScope(requested)
	if len(req) == 0 {
		return allowed, true
	}
	for _, r := range req {
		if !slices.Contains(allowed, r) {
			return nil, false
		}
	}
	return req, true
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope"`
}

func (s *Server) accessToken(ctx context.Context, g grantData) (string, error) {
	keys, err := s.keys(ctx)
	if err != nil {
		return "", err
	}
	now := s.now()
	claims := map[string]any{
		"iss": s.cfg.Issuer, "sub": g.Subject, "aud": s.cfg.Audience, "client_id": g.ClientID,
		"iat": now.Unix(), "exp": now.Add(accessTTL).Unix(), "scope": strings.Join(g.Scope, " "),
	}
	for _, sc := range g.Scope {
		perm := map[string][]string{"read": {"*"}}
		if slices.Contains(g.WriteFor, sc) {
			perm["write"] = []string{"*"}
		}
		claims["x-nmos-"+sc] = perm
	}
	return signJWT(signer(keys, now), claims)
}

func (s *Server) respondToken(w http.ResponseWriter, r *http.Request, g grantData, withRefresh bool) {
	tok, err := s.accessToken(r.Context(), g)
	if err != nil {
		serverError(w)
		return
	}
	resp := tokenResponse{AccessToken: tok, TokenType: "Bearer", ExpiresIn: int(accessTTL.Seconds()), Scope: strings.Join(g.Scope, " ")}
	if withRefresh {
		resp.RefreshToken = randomToken(32) // 43 Zeichen, IS-10 verlangt mindestens 40
		g.Redirect, g.Challenge, g.Method = "", "", ""
		if err := s.cfg.Store.Put(r.Context(), kindRefresh, hashSecret(resp.RefreshToken), g, s.now().Add(refreshTTL)); err != nil {
			serverError(w)
			return
		}
	}
	s.cfg.Audit(g.Subject, "token issued client="+g.ClientID+" scope="+resp.Scope)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, resp)
}

func (s *Server) handleToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, 400, "invalid_request", "form body expected")
		return
	}
	c, ok := s.authenticateClient(r)
	if !ok {
		s.cfg.Audit(r.PostFormValue("client_id"), "token request rejected: client authentication failed")
		oauthError(w, http.StatusUnauthorized, "invalid_client", "client authentication failed")
		return
	}
	grant := r.PostFormValue("grant_type")
	switch grant {
	case "client_credentials", "authorization_code", "refresh_token":
	default:
		oauthError(w, 400, "unsupported_grant_type", "grant type not supported")
		return
	}
	// refresh_token folgt aus authorization_code und muss nicht eigens registriert sein.
	need := grant
	if grant == "refresh_token" {
		need = "authorization_code"
	}
	if !slices.Contains(c.GrantTypes, need) {
		oauthError(w, 400, "unauthorized_client", "grant type not registered for this client")
		return
	}
	switch grant {
	case "client_credentials":
		if c.AuthMethod == "none" {
			oauthError(w, 400, "unauthorized_client", "client_credentials needs a confidential client")
			return
		}
		scope, ok := restrict(r.PostFormValue("scope"), c.Scope)
		if !ok {
			oauthError(w, 400, "invalid_scope", "scope not allowed for this client")
			return
		}
		g := grantData{ClientID: c.ID, Subject: c.ID, Scope: scope}
		if c.Write {
			g.WriteFor = scope
		}
		s.respondToken(w, r, g, false)
	case "authorization_code":
		var g grantData
		found, err := s.cfg.Store.Take(r.Context(), kindCode, hashSecret(r.PostFormValue("code")), &g)
		if err != nil {
			serverError(w)
			return
		}
		if !found || g.ClientID != c.ID || g.Redirect != r.PostFormValue("redirect_uri") || !pkceOK(g, r.PostFormValue("code_verifier")) {
			oauthError(w, 400, "invalid_grant", "authorization code invalid, expired or already used")
			return
		}
		s.respondToken(w, r, g, true)
	case "refresh_token":
		var g grantData
		key := hashSecret(r.PostFormValue("refresh_token"))
		found, err := s.cfg.Store.Get(r.Context(), kindRefresh, key, &g)
		if err != nil {
			serverError(w)
			return
		}
		if !found || g.ClientID != c.ID {
			oauthError(w, 400, "invalid_grant", "refresh token invalid")
			return
		}
		scope, ok := restrict(r.PostFormValue("scope"), g.Scope)
		if !ok {
			oauthError(w, 400, "invalid_scope", "scope exceeds the original grant")
			return
		}
		// Rotation: das alte Token gilt nur einmal.
		if taken, err := s.cfg.Store.Take(r.Context(), kindRefresh, key, &g); err != nil || !taken {
			oauthError(w, 400, "invalid_grant", "refresh token already used")
			return
		}
		g.Scope = scope
		s.respondToken(w, r, g, true)
	}
}

func pkceOK(g grantData, verifier string) bool {
	if g.Challenge == "" {
		return verifier == ""
	}
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	if g.Method == "S256" {
		sum := sha256.Sum256([]byte(verifier))
		verifier = b64.EncodeToString(sum[:])
	}
	return subtle.ConstantTimeCompare([]byte(verifier), []byte(g.Challenge)) == 1
}

func (s *Server) handleRevoke(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, 400, "invalid_request", "form body expected")
		return
	}
	c, ok := s.authenticateClient(r)
	if !ok {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "client authentication failed")
		return
	}
	// RFC 7009 nennt den Parameter „token“, das RAML von IS-10 „access_token“.
	tok := r.PostFormValue("token")
	if tok == "" {
		tok = r.PostFormValue("access_token")
	}
	if tok == "" {
		oauthError(w, 400, "invalid_request", "token required")
		return
	}
	var g grantData
	key := hashSecret(tok)
	if found, err := s.cfg.Store.Get(r.Context(), kindRefresh, key, &g); err != nil {
		serverError(w)
		return
	} else if found && g.ClientID == c.ID {
		if err := s.cfg.Store.Delete(r.Context(), kindRefresh, key); err != nil {
			serverError(w)
			return
		}
		s.cfg.Audit(g.Subject, "refresh token revoked client="+c.ID)
	}
	// Access-Tokens sind selbsttragend und laufen ab; RFC 7009 §2.2: auch dann 200.
	w.WriteHeader(http.StatusOK)
}
