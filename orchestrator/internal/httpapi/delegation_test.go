package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

type delegTokens struct{ s *auth.Signer }

func (t delegTokens) IssueScoped(kind string, p any, ttl time.Duration) (string, error) {
	return t.s.IssueScoped(kind, p, ttl, time.Now())
}
func (t delegTokens) VerifyScoped(kind, tok string, out any) error {
	return t.s.VerifyScoped(kind, tok, out, time.Now())
}

// delegAuth kennt zwei Konten; Anmeldetokens gelten hier nie (Authenticate schlägt fehl), nur Vollmachten.
type delegAuth struct{ fakeAuthSvc }

func (delegAuth) Authenticate(context.Context, string) (auth.Principal, error) {
	return auth.Principal{}, auth.ErrTokenInvalid
}
func (delegAuth) PrincipalFor(_ context.Context, u string) (auth.Principal, error) {
	if u == "anna" || u == "bob" {
		return auth.Principal{UserID: "id-" + u, Username: u}, nil
	}
	return auth.Principal{}, auth.ErrTokenRevoked
}

// delegAuthz: nur anna hat `configure`.
type delegAuthz struct{ fakeAuthzSvc }

func (delegAuthz) Check(subject, _ string, _ authz.Verb) (bool, error) { return subject == "anna", nil }

type auditSpy struct{ calls []string }

func (a *auditSpy) Log(user, method, path, node string, status int) {
	a.calls = append(a.calls, strings.Join([]string{user, method, path, node}, "|"))
}

// Rechte-Matrix (Fachdienste N3): eine Vollmacht gibt einem Dienst nie mehr als die Person darf und nie mehr als er im Manifest
// beantragt hat.
func TestDelegationIsTheIntersectionOfPersonAndService(t *testing.T) {
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(extsvc.Manifest{
			Name: "cutter", Version: 1, Base: "/service",
			Features: []module.FeatureDef{{ID: "cutter.edit", Label: map[string]string{"de": "x"}}},
			Routes:   []extsvc.RouteDef{{Method: "GET", Path: "/ping", Features: []string{"cutter.edit"}}},
			Delegate: []extsvc.DelegateRule{{Method: "POST", Path: "/api/v1/assets"}, {Method: "GET", Path: "/api/v1/material/**"}},
		})
	}))
	defer node.Close()
	signer := auth.NewSigner([]byte("k"))
	mod := extsvc.New(extsvc.Services{Nodes: extNodes{{ID: "n1", Online: true, APIBaseURL: node.URL, InstanceID: "i1"}}, Secrets: extSecrets{}, Tokens: delegTokens{signer}})
	mod.Mount(moduleRoutes{mux: http.NewServeMux(), g: featureGate(&featureAuthz{}, 1)}, module.Deps{})
	mod.RefreshForTest(context.Background())

	spy := &auditSpy{}
	g := &authGate{auth: delegAuth{fakeAuthSvc{userCount: 1}}, authz: delegAuthz{}, audit: spy, nodes: fakeNodeLister{}, delegation: mod}
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
	create := g.requireVerbGlobal(authz.VerbConfigure, ok)
	material := g.requireAuth(ok)

	issue := func(svc, user string) string {
		tok, err := signer.IssueScoped("deleg", map[string]string{"s": svc, "u": user}, time.Minute, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	call := func(h http.HandlerFunc, method, path, token string) int {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h(w, r)
		return w.Code
	}

	if c := call(create, "POST", "/api/v1/assets", issue("cutter", "anna")); c != http.StatusNoContent {
		t.Errorf("anna (configure) via cutter: %d, want 204", c)
	}
	if c := call(create, "POST", "/api/v1/assets", issue("cutter", "bob")); c != http.StatusForbidden {
		t.Errorf("bob (no configure) via cutter: %d, want 403 — the service must not exceed the person", c)
	}
	if c := call(material, "GET", "/api/v1/material/sources", issue("cutter", "bob")); c != http.StatusNoContent {
		t.Errorf("declared + delegable read: %d, want 204", c)
	}
	if c := call(create, "POST", "/api/v1/jobs", issue("cutter", "anna")); c != http.StatusUnauthorized {
		t.Errorf("platform allows it but the service did not declare it: %d, want 401", c)
	}
	if c := call(create, "DELETE", "/api/v1/users/anna", issue("cutter", "anna")); c != http.StatusUnauthorized {
		t.Errorf("route outside the platform allowlist: %d, want 401", c)
	}
	if c := call(create, "POST", "/api/v1/assets", issue("other", "anna")); c != http.StatusUnauthorized {
		t.Errorf("token of an unknown service: %d, want 401", c)
	}
	if c := call(create, "POST", "/api/v1/assets", issue("cutter", "ghost")); c != http.StatusUnauthorized {
		t.Errorf("deleted/unknown person: %d, want 401", c)
	}
	if tok, _ := signer.IssueScoped("media", map[string]string{"s": "cutter", "u": "anna"}, time.Minute, time.Now()); call(create, "POST", "/api/v1/assets", tok) != http.StatusUnauthorized {
		t.Error("a token of another kind was accepted as delegation")
	}
	if tok, _ := signer.IssueScoped("deleg", map[string]string{"s": "cutter", "u": "anna"}, time.Minute, time.Now().Add(-time.Hour)); call(create, "POST", "/api/v1/assets", tok) != http.StatusUnauthorized {
		t.Error("expired delegation accepted")
	}
	found := false
	for _, c := range spy.calls {
		if c == "anna|POST|/api/v1/assets|via:cutter" {
			found = true
		}
	}
	if !found {
		t.Errorf("audit must name person and service, got %v", spy.calls)
	}
}

func TestDelegationPrefixMatchesTheExtsvcConstant(t *testing.T) {
	if delegationPrefix != extsvc.DelegationPrefix {
		t.Fatalf("%q != %q", delegationPrefix, extsvc.DelegationPrefix)
	}
}

// Ohne eingerichtete Vollmachten (nil) ist ein solches Token einfach ungültig.
func TestDelegationTokenWithoutResolverIsRejected(t *testing.T) {
	g := &authGate{auth: delegAuth{fakeAuthSvc{userCount: 1}}, authz: delegAuthz{}, audit: &auditSpy{}, nodes: fakeNodeLister{}}
	r := httptest.NewRequest("GET", "/api/v1/material/sources", nil)
	r.Header.Set("Authorization", "Bearer s1.deleg.x.y")
	w := httptest.NewRecorder()
	g.requireAuth(func(http.ResponseWriter, *http.Request) {})(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("= %d, want 401", w.Code)
	}
	_ = registry.NodeView{}
}

// Ergebniskarte: langlebig, aber nur für den einen vereinbarten Aufruf.
func TestResultTicketOpensExactlyOneCall(t *testing.T) {
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(extsvc.Manifest{
			Name: "cutter", Version: 1, Base: "/service",
			Features: []module.FeatureDef{{ID: "cutter.edit", Label: map[string]string{"de": "x"}}},
			Routes:   []extsvc.RouteDef{{Method: "GET", Path: "/ping", Features: []string{"cutter.edit"}}},
			Delegate: []extsvc.DelegateRule{{Method: "POST", Path: "/api/v1/material/results"}, {Method: "POST", Path: "/api/v1/material/result-tickets"}},
		})
	}))
	defer node.Close()
	signer := auth.NewSigner([]byte("k"))
	mod := extsvc.New(extsvc.Services{Nodes: extNodes{{ID: "n1", Online: true, APIBaseURL: node.URL, InstanceID: "i1"}}, Secrets: extSecrets{}, Tokens: delegTokens{signer}})
	mod.Mount(moduleRoutes{mux: http.NewServeMux(), g: featureGate(&featureAuthz{}, 1)}, module.Deps{})
	mod.RefreshForTest(context.Background())

	tick, err := mod.IssueResultTicket("cutter", "anna")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := mod.ResolveDelegation(tick, "POST", "/api/v1/material/results"); err != nil {
		t.Errorf("the one agreed call: %v", err)
	}
	for _, c := range [][2]string{{"POST", "/api/v1/material/result-tickets"}, {"GET", "/api/v1/material/sources"}, {"POST", "/api/v1/jobs"}, {"POST", "/api/v1/assets"}} {
		if _, _, err := mod.ResolveDelegation(tick, c[0], c[1]); err == nil {
			t.Errorf("a ticket must not open %s %s", c[0], c[1])
		}
	}
	if _, err := mod.IssueResultTicket("unbekannt", "anna"); err == nil {
		t.Error("ticket for an unknown service")
	}
	// ein Dienst, der den Aufruf nicht beantragt hat, bekommt keine Karte
	node2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(extsvc.Manifest{Name: "plain", Version: 1, Base: "/service",
			Features: []module.FeatureDef{{ID: "plain.x", Label: map[string]string{"de": "x"}}},
			Routes:   []extsvc.RouteDef{{Method: "GET", Path: "/p", Features: []string{"plain.x"}}}})
	}))
	defer node2.Close()
	mod2 := extsvc.New(extsvc.Services{Nodes: extNodes{{ID: "n2", Online: true, APIBaseURL: node2.URL, InstanceID: "i2"}}, Secrets: extSecrets{}, Tokens: delegTokens{signer}})
	mod2.Mount(moduleRoutes{mux: http.NewServeMux(), g: featureGate(&featureAuthz{}, 1)}, module.Deps{})
	mod2.RefreshForTest(context.Background())
	if _, err := mod2.IssueResultTicket("plain", "anna"); err == nil {
		t.Error("a service that did not ask for it got a ticket")
	}
}
