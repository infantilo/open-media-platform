package is10

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/json"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type rsaKey = *rsa.PrivateKey

type registerRequest struct {
	Name         string          `json:"client_name"`
	AuthMethod   string          `json:"token_endpoint_auth_method"`
	GrantTypes   []string        `json:"grant_types"`
	Responses    []string        `json:"response_types"`
	RedirectURIs []string        `json:"redirect_uris"`
	Scope        string          `json:"scope"`
	JWKS         json.RawMessage `json:"jwks"`
	JWKSURI      string          `json:"jwks_uri"`
}

func registerError(w http.ResponseWriter, code, desc string) {
	writeJSON(w, 400, map[string]string{"error": code, "error_description": desc})
}

// validRedirect: absolute URI ohne Fragment; http nur für die eigene Maschine (RFC 8252 §7.3).
func validRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Fragment != "" {
		return false
	}
	switch u.Scheme {
	case "http":
		h := u.Hostname()
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	case "javascript", "data", "file", "vbscript":
		return false
	}
	return true
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	var init initialToken
	var found bool
	var err error
	if ok {
		found, err = s.cfg.Store.Get(ctx, kindInitial, hashSecret(tok), &init)
	}
	if err != nil {
		serverError(w)
		return
	}
	if !found {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		writeJSON(w, 401, map[string]string{"error": "invalid_client", "error_description": "initial access token required"})
		return
	}
	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		registerError(w, "invalid_client_metadata", "JSON body expected")
		return
	}
	if len(req.GrantTypes) == 0 {
		req.GrantTypes = []string{"authorization_code"}
	}
	if req.AuthMethod == "" {
		req.AuthMethod = "client_secret_basic"
	}
	for _, g := range req.GrantTypes {
		if !slices.Contains([]string{"authorization_code", "client_credentials", "refresh_token"}, g) {
			registerError(w, "invalid_client_metadata", "grant type not supported: "+g)
			return
		}
	}
	switch req.AuthMethod {
	case "client_secret_basic":
	case "private_key_jwt":
		if (len(req.JWKS) == 0) == (req.JWKSURI == "") {
			registerError(w, "invalid_client_metadata", "private_key_jwt needs exactly one of jwks and jwks_uri")
			return
		}
		if req.JWKSURI != "" && !strings.HasPrefix(req.JWKSURI, "https://") {
			registerError(w, "invalid_client_metadata", "jwks_uri must use https")
			return
		}
	case "none":
		if slices.Contains(req.GrantTypes, "client_credentials") {
			registerError(w, "invalid_client_metadata", "public clients cannot use client_credentials")
			return
		}
	default:
		registerError(w, "invalid_client_metadata", "authentication method not supported")
		return
	}
	needsRedirect := slices.Contains(req.GrantTypes, "authorization_code")
	if needsRedirect && len(req.RedirectURIs) == 0 {
		registerError(w, "invalid_redirect_uri", "redirect_uris required for authorization_code")
		return
	}
	for _, u := range req.RedirectURIs {
		if !validRedirect(u) {
			registerError(w, "invalid_redirect_uri", "not an acceptable redirect URI: "+u)
			return
		}
	}
	scope, ok := restrict(req.Scope, init.Scope)
	if !ok {
		registerError(w, "invalid_client_metadata", "scope exceeds the initial access token")
		return
	}
	// Erst jetzt verbrauchen: eine abgelehnte Anfrage kostet das Token nicht.
	if taken, err := s.cfg.Store.Take(ctx, kindInitial, hashSecret(tok), &init); err != nil || !taken {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		writeJSON(w, 401, map[string]string{"error": "invalid_client", "error_description": "initial access token already used"})
		return
	}
	c := Client{ID: randomToken(24), Name: req.Name, AuthMethod: req.AuthMethod, GrantTypes: req.GrantTypes, RedirectURIs: req.RedirectURIs,
		Scope: scope, Write: init.Write, JWKS: req.JWKS, JWKSURI: req.JWKSURI, Issued: s.now()}
	secret := ""
	if c.AuthMethod == "client_secret_basic" {
		secret = randomToken(32)
		c.SecretHash = hashSecret(secret)
	}
	if err := s.cfg.Store.Put(ctx, kindClient, c.ID, c, time.Time{}); err != nil {
		serverError(w)
		return
	}
	s.cfg.Audit(init.CreatedBy, "client registered "+c.ID+" name="+c.Name)
	resp := map[string]any{
		"client_id": c.ID, "client_id_issued_at": c.Issued.Unix(), "client_name": c.Name, "token_endpoint_auth_method": c.AuthMethod,
		"grant_types": c.GrantTypes, "scope": strings.Join(c.Scope, " "),
	}
	if needsRedirect {
		resp["redirect_uris"], resp["response_types"] = c.RedirectURIs, []string{"code"}
	}
	if secret != "" {
		resp["client_secret"], resp["client_secret_expires_at"] = secret, 0
	}
	if len(c.JWKS) > 0 {
		resp["jwks"] = c.JWKS
	}
	if c.JWKSURI != "" {
		resp["jwks_uri"] = c.JWKSURI
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, resp)
}

type jwkSet struct {
	Keys []struct {
		Kty string `json:"kty"`
		Kid string `json:"kid"`
		N   string `json:"n"`
		E   string `json:"e"`
	} `json:"keys"`
}

var jwksClient = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// clientFromAssertion prüft private_key_jwt (RFC 7523): iss = sub = client_id, aud = Token-Endpunkt oder Issuer,
// noch gültig, jti nur einmal.
func (s *Server) clientFromAssertion(ctx context.Context, typ, assertion string) (Client, bool) {
	parts := strings.Split(assertion, ".")
	if typ != "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" || len(parts) != 3 {
		return Client{}, false
	}
	var head struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	var claims struct {
		Iss string  `json:"iss"`
		Sub string  `json:"sub"`
		Aud any     `json:"aud"`
		Exp float64 `json:"exp"`
		Jti string  `json:"jti"`
	}
	decode := func(p string, v any) bool {
		b, err := b64.DecodeString(p)
		return err == nil && json.Unmarshal(b, v) == nil
	}
	sig, err := b64.DecodeString(parts[2])
	if err != nil || !decode(parts[0], &head) || !decode(parts[1], &claims) {
		return Client{}, false
	}
	c, found, err := s.client(ctx, claims.Sub)
	if err != nil || !found || c.AuthMethod != "private_key_jwt" || claims.Iss != c.ID {
		return Client{}, false
	}
	now := float64(s.now().Unix())
	var auds []string
	switch a := claims.Aud.(type) {
	case string:
		auds = []string{a}
	case []any:
		for _, v := range a {
			if str, ok := v.(string); ok {
				auds = append(auds, str)
			}
		}
	}
	if claims.Exp <= now || claims.Exp > now+3600 || claims.Jti == "" ||
		!(slices.Contains(auds, s.cfg.Issuer) || slices.Contains(auds, s.cfg.Issuer+BasePath+"/token")) {
		return Client{}, false
	}
	raw := []byte(c.JWKS)
	if c.JWKSURI != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.JWKSURI, nil)
		if err != nil {
			return Client{}, false
		}
		res, err := jwksClient.Do(req)
		if err != nil {
			return Client{}, false
		}
		defer res.Body.Close()
		if res.StatusCode != 200 || json.NewDecoder(http.MaxBytesReader(nil, res.Body, 64<<10)).Decode(&raw) != nil {
			return Client{}, false
		}
	}
	var set jwkSet
	if json.Unmarshal(raw, &set) != nil {
		return Client{}, false
	}
	signing := []byte(parts[0] + "." + parts[1])
	var hash crypto.Hash
	var sum []byte
	switch head.Alg {
	case "RS256":
		h := sha256.Sum256(signing)
		hash, sum = crypto.SHA256, h[:]
	case "RS384":
		h := sha512.Sum384(signing)
		hash, sum = crypto.SHA384, h[:]
	case "RS512":
		h := sha512.Sum512(signing)
		hash, sum = crypto.SHA512, h[:]
	default:
		return Client{}, false
	}
	for _, k := range set.Keys {
		if k.Kty != "RSA" || (head.Kid != "" && k.Kid != "" && k.Kid != head.Kid) {
			continue
		}
		n, err1 := b64.DecodeString(k.N)
		e, err2 := b64.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(n) < 256 {
			continue
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if rsa.VerifyPKCS1v15(pub, hash, sum, sig) != nil {
			continue
		}
		var used bool
		jti := hashSecret(c.ID + "\x00" + claims.Jti)
		if seen, err := s.cfg.Store.Get(ctx, kindJTI, jti, &used); err != nil || seen {
			return Client{}, false
		}
		if s.cfg.Store.Put(ctx, kindJTI, jti, true, time.Unix(int64(claims.Exp), 0)) != nil {
			return Client{}, false
		}
		return c, true
	}
	return Client{}, false
}
