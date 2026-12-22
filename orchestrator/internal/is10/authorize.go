package is10

import (
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Die Seite kommt ohne Skript und ohne fremde Quellen aus (CSP).
var loginPage = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>OpenMediaPlatform: authorize access</title>
<style>body{font-family:sans-serif;background:#14171a;color:#e6e6e6;display:flex;justify-content:center;padding:3em 1em}
form,div{max-width:26em;background:#1d2126;border:1px solid #333;padding:1.5em}input{display:block;width:100%;box-sizing:border-box;margin:.3em 0 1em;padding:.5em;background:#14171a;color:inherit;border:1px solid #444}
button{padding:.6em 1.2em;margin-right:.5em}.err{color:#ff8a80}code{color:#9cc4ff}</style></head><body>
{{if .Fatal}}<div><h1>Request rejected</h1><p class="err">{{.Fatal}}</p></div>{{else}}
<form method="post" action="">
<h1>Authorize access</h1>
<p><code>{{.Client}}</code> asks for access to: <code>{{.Scope}}</code></p>
<p>After signing in you are sent back to <code>{{.Redirect}}</code>.</p>
{{if .Error}}<p class="err">{{.Error}}</p>{{end}}
<label>User<input name="username" autocomplete="username"></label>
<label>Password<input name="password" type="password" autocomplete="current-password"></label>
<button name="decision" value="allow">Sign in and allow</button><button name="decision" value="deny">Deny</button>
</form>{{end}}</body></html>`))

func page(w http.ResponseWriter, status int, data map[string]string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	_ = loginPage.Execute(w, data)
}

func redirectWith(w http.ResponseWriter, r *http.Request, target string, params map[string]string) {
	u, err := url.Parse(target)
	if err != nil {
		page(w, 400, map[string]string{"Fatal": "invalid redirect URI"})
		return
	}
	q := u.Query()
	for k, v := range params {
		if v != "" {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// handleAuthorize: Authorization-Code-Grant mit PKCE. Die Parameter der Anfrage stehen in der URL, Anmeldung und
// Zustimmung kommen als Formular.
func (s *Server) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	c, found, err := s.client(r.Context(), q.Get("client_id"))
	if err != nil {
		page(w, 500, map[string]string{"Fatal": "internal error"})
		return
	}
	redirect := q.Get("redirect_uri")
	if redirect == "" && found && len(c.RedirectURIs) == 1 {
		redirect = c.RedirectURIs[0]
	}
	// Ohne gültigen Client und registrierte Rücksprungadresse wird nie weitergeleitet (RFC 6749 §4.1.2.1).
	if !found || !slices.Contains(c.RedirectURIs, redirect) || !slices.Contains(c.GrantTypes, "authorization_code") {
		page(w, 400, map[string]string{"Fatal": "unknown client or redirect URI"})
		return
	}
	state := q.Get("state")
	fail := func(code string) {
		redirectWith(w, r, redirect, map[string]string{"error": code, "state": state})
	}
	if q.Get("response_type") != "code" {
		fail("unsupported_response_type")
		return
	}
	scope, ok := restrict(q.Get("scope"), c.Scope)
	if !ok {
		fail("invalid_scope")
		return
	}
	challenge, method := q.Get("code_challenge"), q.Get("code_challenge_method")
	if challenge != "" && method == "" {
		method = "plain"
	}
	if (challenge == "" && c.AuthMethod == "none") || (challenge != "" && method != "S256" && method != "plain") {
		fail("invalid_request")
		return
	}
	form := map[string]string{"Client": c.Name, "Scope": strings.Join(scope, " "), "Redirect": redirect}
	if form["Client"] == "" {
		form["Client"] = c.ID
	}
	if r.Method != http.MethodPost {
		page(w, 200, form)
		return
	}
	if r.PostFormValue("decision") == "deny" {
		fail("access_denied")
		return
	}
	// Formular nur von der eigenen Seite annehmen.
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		page(w, 403, map[string]string{"Fatal": "cross-site form submission"})
		return
	}
	user := r.PostFormValue("username")
	if s.cfg.Limiter != nil && s.cfg.Limiter.Locked(user) {
		form["Error"] = "Too many failed attempts. Try again later."
		page(w, 429, form)
		return
	}
	name, rights, err := s.cfg.Users.Verify(r.Context(), user, r.PostFormValue("password"))
	if err != nil {
		if s.cfg.Limiter != nil {
			s.cfg.Limiter.RecordFailure(user)
		}
		s.cfg.Audit(user, "authorization failed: wrong credentials client="+c.ID)
		form["Error"] = "Wrong user or password."
		page(w, 401, form)
		return
	}
	if s.cfg.Limiter != nil {
		s.cfg.Limiter.RecordSuccess(user)
	}
	if !rights.Read {
		fail("access_denied")
		return
	}
	var write []string
	for _, sc := range scope {
		if c.Write && (rights.Configure || (rights.Write && !slices.Contains(configScopes, sc))) {
			write = append(write, sc)
		}
	}
	code := randomToken(32)
	g := grantData{ClientID: c.ID, Subject: name, Scope: scope, WriteFor: write, Redirect: q.Get("redirect_uri"), Challenge: challenge, Method: method}
	if err := s.cfg.Store.Put(r.Context(), kindCode, hashSecret(code), g, s.now().Add(codeTTL)); err != nil {
		fail("server_error")
		return
	}
	s.cfg.Audit(name, "authorization granted client="+c.ID+" scope="+strings.Join(scope, " "))
	redirectWith(w, r, redirect, map[string]string{"code": code, "state": state})
}
