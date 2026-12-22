package is10

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type fakeUsers map[string]Rights

func (f fakeUsers) Verify(_ context.Context, u, p string) (string, Rights, error) {
	r, ok := f[u]
	if !ok || p != "pw" {
		return "", Rights{}, errors.New("no")
	}
	return u, r, nil
}

func setup(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	s := New(Config{Issuer: "https://auth.test", Store: NewMemStore(), Users: fakeUsers{
		"op":     {Read: true, Write: true},
		"viewer": {Read: true},
	}})
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func call(t *testing.T, ts *httptest.Server, path string, form url.Values, basic []string) (int, map[string]any, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("POST", ts.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if basic != nil {
		req.SetBasicAuth(basic[0], basic[1])
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body := map[string]any{}
	b, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(b, &body)
	return res.StatusCode, body, res.Header
}

func register(t *testing.T, s *Server, ts *httptest.Server, scope []string, write bool, meta string) (map[string]any, int, string) {
	t.Helper()
	tok, _, err := s.NewInitialToken(context.Background(), scope, write, "admin")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", ts.URL+BasePath+"/register", strings.NewReader(meta))
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&body)
	return body, res.StatusCode, tok
}

// claimsOf prüft die Signatur gegen den veröffentlichten JWKS und liefert die Claims.
func claimsOf(t *testing.T, ts *httptest.Server, token string) map[string]any {
	t.Helper()
	res, err := http.Get(ts.URL + BasePath + "/jwks")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var set jwkSet
	if err := json.NewDecoder(res.Body).Decode(&set); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	var head map[string]string
	hb, _ := b64.DecodeString(parts[0])
	_ = json.Unmarshal(hb, &head)
	if head["alg"] != "RS512" || head["typ"] != "JWT" {
		t.Fatalf("header %v", head)
	}
	sig, _ := b64.DecodeString(parts[2])
	sum := sha512.Sum512([]byte(parts[0] + "." + parts[1]))
	for _, k := range set.Keys {
		if k.Kid != head["kid"] {
			continue
		}
		n, _ := b64.DecodeString(k.N)
		e, _ := b64.DecodeString(k.E)
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if err := rsa.VerifyPKCS1v15(pub, crypto.SHA512, sum[:], sig); err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		cb, _ := b64.DecodeString(parts[1])
		_ = json.Unmarshal(cb, &out)
		return out
	}
	t.Fatal("kid not in jwks")
	return nil
}

func TestMetadataHasRequiredFields(t *testing.T) {
	_, ts := setup(t)
	res, err := http.Get(ts.URL + "/.well-known/oauth-authorization-server")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(res.Body).Decode(&m)
	for _, k := range []string{"issuer", "authorization_endpoint", "token_endpoint", "jwks_uri", "registration_endpoint", "response_types_supported", "code_challenge_methods_supported"} {
		if m[k] == nil {
			t.Errorf("missing %s", k)
		}
	}
}

func TestClientCredentials(t *testing.T) {
	s, ts := setup(t)
	reg, code, initial := register(t, s, ts, []string{"connection", "node"}, false, `{"client_name":"panel","grant_types":["client_credentials"]}`)
	if code != 201 {
		t.Fatal(code, reg)
	}
	id, secret := reg["client_id"].(string), reg["client_secret"].(string)
	if len(id) < 20 {
		t.Fatal("client_id too short")
	}
	// Das Registrierungs-Token gilt nur einmal.
	req, _ := http.NewRequest("POST", ts.URL+BasePath+"/register", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+initial)
	res, _ := http.DefaultClient.Do(req)
	if res.StatusCode != 401 {
		t.Fatal("initial token reused:", res.StatusCode)
	}

	form := url.Values{"grant_type": {"client_credentials"}, "scope": {"connection"}}
	st, body, hdr := call(t, ts, BasePath+"/token", form, []string{id, secret})
	if st != 200 || hdr.Get("Cache-Control") != "no-store" || body["refresh_token"] != nil {
		t.Fatal(st, body)
	}
	c := claimsOf(t, ts, body["access_token"].(string))
	perm := c["x-nmos-connection"].(map[string]any)
	if c["iss"] != "https://auth.test" || c["client_id"] != id || perm["read"] == nil || perm["write"] != nil || c["x-nmos-node"] != nil {
		t.Fatal(c)
	}
	if exp := c["exp"].(float64) - c["iat"].(float64); exp > 3600 || exp < 30 {
		t.Fatal("lifetime", exp)
	}

	for name, tc := range map[string]struct {
		form  url.Values
		basic []string
		st    int
		err   string
	}{
		"wrong secret":  {form, []string{id, "x"}, 401, "invalid_client"},
		"no auth":       {form, nil, 401, "invalid_client"},
		"more scope":    {url.Values{"grant_type": {"client_credentials"}, "scope": {"query"}}, []string{id, secret}, 400, "invalid_scope"},
		"unknown grant": {url.Values{"grant_type": {"password"}}, []string{id, secret}, 400, "unsupported_grant_type"},
		"wrong grant":   {url.Values{"grant_type": {"authorization_code"}}, []string{id, secret}, 400, "unauthorized_client"},
	} {
		st, body, _ := call(t, ts, BasePath+"/token", tc.form, tc.basic)
		if st != tc.st || body["error"] != tc.err {
			t.Errorf("%s: %d %v", name, st, body)
		}
	}
	if err := s.DeleteClient(context.Background(), id, "admin"); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := call(t, ts, BasePath+"/token", form, []string{id, secret}); st != 401 {
		t.Fatal("deleted client still works")
	}
}

func TestRegistrationRejects(t *testing.T) {
	s, ts := setup(t)
	for name, meta := range map[string]string{
		"scope beyond token":        `{"grant_types":["client_credentials"],"scope":"registration"}`,
		"public client_credentials": `{"grant_types":["client_credentials"],"token_endpoint_auth_method":"none"}`,
		"no redirect":               `{"grant_types":["authorization_code"]}`,
		"http redirect elsewhere":   `{"redirect_uris":["http://evil.example/cb"]}`,
		"implicit":                  `{"grant_types":["implicit"],"redirect_uris":["https://a.example/cb"]}`,
	} {
		body, st, _ := register(t, s, ts, []string{"node"}, false, meta)
		if st != 400 {
			t.Errorf("%s: %d %v", name, st, body)
		}
	}
	res, _ := http.Post(ts.URL+BasePath+"/register", "application/json", strings.NewReader(`{}`))
	if res.StatusCode != 401 {
		t.Fatal("registration without token:", res.StatusCode)
	}
}

func authorize(t *testing.T, ts *httptest.Server, q url.Values, user, pass string) (int, url.Values) {
	t.Helper()
	res, err := noRedirect.PostForm(ts.URL+BasePath+"/authorize?"+q.Encode(), url.Values{"username": {user}, "password": {pass}, "decision": {"allow"}})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	loc, _ := url.Parse(res.Header.Get("Location"))
	return res.StatusCode, loc.Query()
}

func TestAuthorizationCodeWithPKCEAndRefresh(t *testing.T) {
	s, ts := setup(t)
	reg, code, _ := register(t, s, ts, []string{"configuration", "connection"}, true,
		`{"redirect_uris":["https://app.example/cb"],"token_endpoint_auth_method":"none","grant_types":["authorization_code"]}`)
	if code != 201 || reg["client_secret"] != nil {
		t.Fatal(code, reg)
	}
	id := reg["client_id"].(string)
	verifier := strings.Repeat("v", 50)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {id}, "redirect_uri": {"https://app.example/cb"}, "state": {"xyz"},
		"code_challenge": {b64.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}

	if st, _ := authorize(t, ts, q, "op", "wrong"); st != 401 {
		t.Fatal("wrong password:", st)
	}
	bad := url.Values{"response_type": {"code"}, "client_id": {id}, "redirect_uri": {"https://evil.example/cb"}}
	if st, _ := authorize(t, ts, bad, "op", "pw"); st != 400 {
		t.Fatal("foreign redirect must not redirect:", st)
	}
	noPKCE := url.Values{"response_type": {"code"}, "client_id": {id}, "redirect_uri": {"https://app.example/cb"}}
	if _, p := authorize(t, ts, noPKCE, "op", "pw"); p.Get("error") != "invalid_request" {
		t.Fatal("public client without PKCE:", p)
	}

	st, p := authorize(t, ts, q, "op", "pw")
	if st != 302 || p.Get("code") == "" || p.Get("state") != "xyz" {
		t.Fatal(st, p)
	}
	exchange := url.Values{"grant_type": {"authorization_code"}, "client_id": {id}, "redirect_uri": {"https://app.example/cb"},
		"code": {p.Get("code")}, "code_verifier": {verifier}}
	st, body, _ := call(t, ts, BasePath+"/token", exchange, nil)
	if st != 200 {
		t.Fatal(st, body)
	}
	c := claimsOf(t, ts, body["access_token"].(string))
	// Operator: Verbindungen ja, Konfiguration nur lesen.
	if c["sub"] != "op" || c["x-nmos-connection"].(map[string]any)["write"] == nil || c["x-nmos-configuration"].(map[string]any)["write"] != nil {
		t.Fatal(c)
	}
	if st, _, _ := call(t, ts, BasePath+"/token", exchange, nil); st != 400 {
		t.Fatal("code reused:", st)
	}

	refresh := body["refresh_token"].(string)
	if len(refresh) < 40 {
		t.Fatal("refresh token too short")
	}
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {id}, "refresh_token": {refresh}}
	st, body, _ = call(t, ts, BasePath+"/token", form, nil)
	if st != 200 || body["refresh_token"] == refresh {
		t.Fatal(st, body)
	}
	if st, _, _ := call(t, ts, BasePath+"/token", form, nil); st != 400 {
		t.Fatal("old refresh token still valid")
	}
	next := body["refresh_token"].(string)
	if st, _, _ := call(t, ts, BasePath+"/revoke", url.Values{"client_id": {id}, "token": {next}}, nil); st != 200 {
		t.Fatal("revoke:", st)
	}
	form.Set("refresh_token", next)
	if st, _, _ := call(t, ts, BasePath+"/token", form, nil); st != 400 {
		t.Fatal("revoked refresh token still valid")
	}

	// Viewer bekommt nirgends Schreibrecht.
	_, p = authorize(t, ts, q, "viewer", "pw")
	exchange.Set("code", p.Get("code"))
	_, body, _ = call(t, ts, BasePath+"/token", exchange, nil)
	c = claimsOf(t, ts, body["access_token"].(string))
	if c["x-nmos-connection"].(map[string]any)["write"] != nil {
		t.Fatal(c)
	}
}

func TestKeyRotationPublishesBeforeUse(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	first, err := s.keys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Now().Add(time.Minute) }
	if err := s.Rotate(ctx); err != nil {
		t.Fatal(err)
	}
	keys, _ := s.keys(ctx)
	if len(keys) != 2 || signer(keys, s.now()).kid != first[0].kid {
		t.Fatal("new key must not sign immediately")
	}
	if signer(keys, s.now().Add(publishLead)).kid == first[0].kid {
		t.Fatal("new key must sign after the lead time")
	}
}
