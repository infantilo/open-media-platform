package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

func okHandler(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }

func TestRequireAuthBypassesWhenNoUsersExist(t *testing.T) {
	g := &authGate{auth: fakeAuthSvc{userCount: 0}, authz: fakeAuthzSvc{}, audit: &fakeAuditSvc{}, nodes: fakeNodeLister{}}

	rec := httptest.NewRecorder()
	g.requireAuth(okHandler)(rec, localReq(http.MethodGet, "/x"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (bootstrap bypass)", rec.Code)
	}
}

func localReq(method, path string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	r.RemoteAddr = "127.0.0.1:50000"
	return r
}

// Audit 2026-10-23 H2: im Bootstrap-Modus (kein Nutzer) war die API für jeden im Netz offen.
func TestBootstrapBypassOnlyForLocalRequests(t *testing.T) {
	mk := func(open bool, token string) *authGate {
		return &authGate{auth: fakeAuthSvc{userCount: 0}, authz: fakeAuthzSvc{}, audit: &fakeAuditSvc{}, nodes: fakeNodeLister{}, bootstrapOpen: open, bootstrapToken: token}
	}
	do := func(g *authGate, r *http.Request) int {
		rec := httptest.NewRecorder()
		g.requireAuth(okHandler)(rec, r)
		return rec.Code
	}
	remote := httptest.NewRequest(http.MethodGet, "/x", nil) // 192.0.2.1
	if c := do(mk(false, ""), remote); c != http.StatusUnauthorized {
		t.Errorf("entfernt ohne Freigabe: %d, want 401", c)
	}
	if c := do(mk(false, ""), localReq(http.MethodGet, "/x")); c != http.StatusOK {
		t.Errorf("Loopback: %d, want 200", c)
	}
	v6 := localReq(http.MethodGet, "/x")
	v6.RemoteAddr = "[::1]:50000"
	if c := do(mk(false, ""), v6); c != http.StatusOK {
		t.Errorf("Loopback IPv6: %d, want 200", c)
	}
	for _, h := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "X-Forwarded-Host"} {
		r := localReq(http.MethodGet, "/x") // Reverse-Proxy auf demselben Rechner
		r.Header.Set(h, "203.0.113.9")
		if c := do(mk(false, ""), r); c != http.StatusUnauthorized {
			t.Errorf("über Proxy (%s): %d, want 401", h, c)
		}
	}
	if c := do(mk(true, ""), remote); c != http.StatusOK {
		t.Errorf("OMP_BOOTSTRAP_OPEN: %d, want 200", c)
	}
	withTok := httptest.NewRequest(http.MethodGet, "/x", nil)
	withTok.Header.Set("X-Bootstrap-Token", "geheim")
	if c := do(mk(false, "geheim"), withTok); c != http.StatusOK {
		t.Errorf("richtiges Bootstrap-Token: %d, want 200", c)
	}
	withTok.Header.Set("X-Bootstrap-Token", "falsch")
	if c := do(mk(false, "geheim"), withTok); c != http.StatusUnauthorized {
		t.Errorf("falsches Token: %d, want 401", c)
	}
	noTok := httptest.NewRequest(http.MethodGet, "/x", nil)
	if c := do(mk(false, ""), noTok); c != http.StatusUnauthorized {
		t.Errorf("leeres Token darf nie passen: %d", c)
	}
}

func TestRequireAuthRejectsMissingToken(t *testing.T) {
	g := &authGate{auth: fakeAuthSvc{userCount: 1}, authz: fakeAuthzSvc{}, audit: &fakeAuditSvc{}, nodes: fakeNodeLister{}}

	rec := httptest.NewRecorder()
	g.requireAuth(okHandler)(rec, httptest.NewRequest(http.MethodGet, "/x", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestRequireAuthRejectsInvalidToken(t *testing.T) {
	g := &authGate{
		auth:  fakeAuthSvc{userCount: 1, authenticateErr: auth.ErrTokenInvalid},
		authz: fakeAuthzSvc{},
		audit: &fakeAuditSvc{},
		nodes: fakeNodeLister{},
	}

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer bogus")
	rec := httptest.NewRecorder()
	g.requireAuth(okHandler)(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestRequireAuthAcceptsValidTokenAndSetsPrincipal(t *testing.T) {
	g := &authGate{
		auth:  fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "alice"}},
		authz: fakeAuthzSvc{},
		audit: &fakeAuditSvc{},
		nodes: fakeNodeLister{},
	}

	var gotUsername string
	next := func(w http.ResponseWriter, r *http.Request) {
		p, _ := principalFromContext(r)
		gotUsername = p.Username
		w.WriteHeader(http.StatusOK)
	}

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireAuth(next)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotUsername != "alice" {
		t.Errorf("principal username = %q, want alice", gotUsername)
	}
}

func TestRequireAuthAcceptsQueryParamTokenForSSE(t *testing.T) {
	g := &authGate{
		auth:  fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "alice"}},
		authz: fakeAuthzSvc{},
		audit: &fakeAuditSvc{},
		nodes: fakeNodeLister{},
	}

	rec := httptest.NewRecorder()
	g.requireAuth(okHandler)(rec, httptest.NewRequest(http.MethodGet, "/api/v1/events?access_token=valid-token", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (query-param token for EventSource)", rec.Code)
	}
}

// TestBearerTokenQueryParamAllowlist (Sicherheits-Härtung 2026-08-10,
// ARCHITECTURE.md §20.4): der ?access_token=-Fallback darf NUR für die
// dokumentierten Browser-API-ohne-eigene-Header-Routen greifen
// (queryTokenAllowedPath), nicht für jeden beliebigen Endpunkt — sonst
// vergrößert sich die Token-Leck-Fläche (Browser-Historie/Server-Logs)
// unnötig auf alle anderen, auch schreibenden Endpunkte.
func TestBearerTokenQueryParamAllowlist(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/api/v1/events", true},
		{"/api/v1/newscut/media/abc/0.mp4", false}, // News Cut ist ein Dienst: Medien über signierte Adressen, nie über ?token=
		{"/api/v1/nodes/inst-1/ui/bundle.js", true},
		{"/api/v1/nodes/inst-1/stream/previewUrl", true},
		{"/api/v1/nodes/inst-1/stream/levelsUrl", true},
		// omp-webrtc-gateway-Bedienoberfläche (Nachtrag 278/live gefundener
		// Nachtrag: der QR-Code lief als kaputtes Bild, weil <img> hier
		// zunächst fehlte).
		{"/api/v1/nodes/inst-1/invites/qr", true},
		// nicht erlaubt: alles andere, auch innerhalb von /api/v1/nodes/ —
		// insbesondere NICHT /invites selbst (Anlegen/Widerrufen läuft
		// über echten fetch() mit Authorization-Header, braucht den
		// Fallback nicht und soll ihn auch nicht bekommen).
		{"/api/v1/nodes/inst-1/invites", false},
		// Review-Player (Kapitel 43): nur die lesenden Medien-Routen.
		{"/api/v1/review/media/a1/proxy", true},
		{"/api/v1/review/media/a1/frame/10.jpg", true},
		{"/api/v1/review/items/a1/claim", false},
		{"/api/v1/review/config", false},
		{"/api/v1/instances", false},
		{"/api/v1/nodes/inst-1/params/gain", false},
		{"/api/v1/admin/audit-log", false},
		{"/api/v1/auth/users", false},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path+"?access_token=valid-token", nil)
		token, ok := bearerToken(req)
		if ok != tc.want {
			t.Errorf("bearerToken(%s?access_token=...) ok = %v, want %v", tc.path, ok, tc.want)
		}
		if tc.want && token != "valid-token" {
			t.Errorf("bearerToken(%s?access_token=...) token = %q, want valid-token", tc.path, token)
		}
	}
}

// TestBearerTokenAuthorizationHeaderAlwaysWins (Sicherheits-Härtung
// 2026-08-10): der Authorization-Header muss unabhängig vom Pfad
// weiterhin funktionieren — die Allowlist betrifft ausschließlich den
// Query-Param-Fallback.
func TestBearerTokenAuthorizationHeaderAlwaysWins(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/instances", nil)
	req.Header.Set("Authorization", "Bearer header-token")
	token, ok := bearerToken(req)
	if !ok || token != "header-token" {
		t.Errorf("bearerToken() = (%q, %v), want (header-token, true)", token, ok)
	}
}

func TestRequireVerbOnNodeForbidsInsufficientVerbAndAudits(t *testing.T) {
	auditLog := &fakeAuditSvc{}
	g := &authGate{
		auth:  fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "operator1"}},
		authz: fakeAuthzSvc{allowed: false},
		audit: auditLog,
		nodes: fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", InstanceID: "inst-mixer"}}},
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/node-1/params/gain", nil)
	req.SetPathValue("id", "node-1")
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireVerbOnNode(authz.VerbOperate, okHandler)(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(auditLog.logged) != 1 || auditLog.logged[0].Status != http.StatusForbidden || auditLog.logged[0].NodeID != "inst-mixer" {
		t.Fatalf("audit log = %+v, want one 403 entry for inst-mixer", auditLog.logged)
	}
}

func TestRequireVerbOnNodeAllowsSufficientVerbAndAuditsWrites(t *testing.T) {
	auditLog := &fakeAuditSvc{}
	g := &authGate{
		auth:  fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "operator1"}},
		authz: fakeAuthzSvc{allowed: true},
		audit: auditLog,
		nodes: fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", InstanceID: "inst-mixer"}}},
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/node-1/params/gain", nil)
	req.SetPathValue("id", "node-1")
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireVerbOnNode(authz.VerbOperate, okHandler)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(auditLog.logged) != 1 || auditLog.logged[0].Status != http.StatusOK || auditLog.logged[0].NodeID != "inst-mixer" {
		t.Fatalf("audit log = %+v, want one 200 entry for inst-mixer", auditLog.logged)
	}
}

func TestRequireVerbOnNodeDoesNotAuditReads(t *testing.T) {
	auditLog := &fakeAuditSvc{}
	g := &authGate{
		auth:  fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "operator1"}},
		authz: fakeAuthzSvc{allowed: true},
		audit: auditLog,
		nodes: fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", InstanceID: "inst-mixer"}}},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/params/gain", nil)
	req.SetPathValue("id", "node-1")
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireVerbOnNode(authz.VerbView, okHandler)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(auditLog.logged) != 0 {
		t.Fatalf("audit log = %+v, want no entries for a read", auditLog.logged)
	}
}

func TestRequireVerbGlobalChecksWildcardScope(t *testing.T) {
	g := &authGate{
		auth:  fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "engineer1"}},
		authz: fakeAuthzSvc{allowed: true},
		audit: &fakeAuditSvc{},
		nodes: fakeNodeLister{},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/graph/edges", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireVerbGlobal(authz.VerbConfigure, okHandler)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestRequireVerbOnNodeFallsBackToRawIDForUnknownNode(t *testing.T) {
	auditLog := &fakeAuditSvc{}
	var checkedNodeID string
	g := &authGate{
		auth:  fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "operator1"}},
		authz: recordingAuthz{fakeAuthzSvc{allowed: true}, &checkedNodeID},
		audit: auditLog,
		nodes: fakeNodeLister{},
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/does-not-exist/params/gain", nil)
	req.SetPathValue("id", "does-not-exist")
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireVerbOnNode(authz.VerbOperate, okHandler)(rec, req)

	if checkedNodeID != "does-not-exist" {
		t.Errorf("checked nodeID = %q, want raw path id as fallback", checkedNodeID)
	}
}

// recordingAuthz wraps fakeAuthzSvc to capture the nodeID passed to Check.
type recordingAuthz struct {
	fakeAuthzSvc
	got *string
}

func (r recordingAuthz) Check(subject, nodeID string, minVerb authz.Verb) (bool, error) {
	*r.got = nodeID
	return r.fakeAuthzSvc.allowed, nil
}

// --- Kapitel 12 Teil 4: Workflow-Scope-AuthZ ---

// fakeWorkflowRoleFinder ist ein Test-Double für WorkflowRoleFinder.
type fakeWorkflowRoleFinder struct {
	workflowID, workflowName, role string
	found                          bool
	calls                          int
}

func (f *fakeWorkflowRoleFinder) FindRoleForNode(nodeID string) (string, string, string, bool) {
	f.calls++
	return f.workflowID, f.workflowName, f.role, f.found
}

func TestRequireVerbOnNodeAllowsViaWorkflowScopeWhenGlobalCheckFails(t *testing.T) {
	auditLog := &fakeAuditSvc{}
	g := &authGate{
		auth:      fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "bildmeister"}},
		authz:     fakeAuthzSvc{allowed: false, workflowAllowed: true},
		audit:     auditLog,
		nodes:     fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", InstanceID: "inst-mixer"}}},
		workflows: &fakeWorkflowRoleFinder{workflowID: "wf-1", role: "mixer", found: true},
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/node-1/params/gain", nil)
	req.SetPathValue("id", "node-1")
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireVerbOnNode(authz.VerbOperate, okHandler)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (workflow-scoped binding must grant access even though the global check failed)", rec.Code)
	}
}

func TestRequireVerbOnNodeForbidsWhenNeitherScopeMatches(t *testing.T) {
	g := &authGate{
		auth:      fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "bildmeister"}},
		authz:     fakeAuthzSvc{allowed: false, workflowAllowed: false},
		audit:     &fakeAuditSvc{},
		nodes:     fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", InstanceID: "inst-mixer"}}},
		workflows: &fakeWorkflowRoleFinder{workflowID: "wf-1", role: "mixer", found: true},
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/node-1/params/gain", nil)
	req.SetPathValue("id", "node-1")
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireVerbOnNode(authz.VerbOperate, okHandler)(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (neither global nor workflow-scoped binding matches)", rec.Code)
	}
}

func TestRequireVerbOnNodeSkipsWorkflowCheckWhenNodeBelongsToNoWorkflow(t *testing.T) {
	finder := &fakeWorkflowRoleFinder{found: false}
	g := &authGate{
		auth:      fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "operator1"}},
		authz:     fakeAuthzSvc{allowed: false, workflowAllowed: true}, // würde fälschlich erlauben, falls doch aufgerufen
		audit:     &fakeAuditSvc{},
		nodes:     fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", InstanceID: "inst-mixer"}}},
		workflows: finder,
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/node-1/params/gain", nil)
	req.SetPathValue("id", "node-1")
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireVerbOnNode(authz.VerbOperate, okHandler)(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (node belongs to no workflow, must not fall back to CheckWorkflow's stray true)", rec.Code)
	}
	if finder.calls != 1 {
		t.Fatalf("FindRoleForNode calls = %d, want exactly 1", finder.calls)
	}
}

func TestRequireVerbOnNodeNilWorkflowsFieldSkipsWorkflowCheck(t *testing.T) {
	// g.workflows bleibt nil (Zero-Value) — muss nicht panicen und darf
	// nur die globale Prüfung anwenden (Rückwärtskompatibilität für
	// Aufrufer, die authGate ohne WorkflowRoleFinder konstruieren).
	g := &authGate{
		auth:  fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "operator1"}},
		authz: fakeAuthzSvc{allowed: false},
		audit: &fakeAuditSvc{},
		nodes: fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", InstanceID: "inst-mixer"}}},
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/node-1/params/gain", nil)
	req.SetPathValue("id", "node-1")
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireVerbOnNode(authz.VerbOperate, okHandler)(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (nil workflows field must not panic, no workflow-scope match possible)", rec.Code)
	}
}

func TestRequireVerbOnReceiverAllowsOperatorViaWorkflowRole(t *testing.T) {
	g := &authGate{
		auth:      fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "operator1"}},
		authz:     fakeAuthzSvc{allowed: false, workflowAllowed: true},
		audit:     &fakeAuditSvc{},
		nodes:     fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", Receivers: []registry.ReceiverView{{ID: "rx-1"}}}}},
		workflows: &fakeWorkflowRoleFinder{workflowID: "wf", role: "viewer", found: true},
	}
	post := func(to string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/graph/edges", strings.NewReader(`{"from":"tx","to":"`+to+`"}`))
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		g.requireVerbOnReceiver(authz.VerbOperate, okHandler)(rec, req)
		return rec.Code
	}
	if c := post("rx-1"); c != http.StatusOK {
		t.Fatalf("Ziel im eigenen Workflow: status = %d, want 200", c)
	}
	if c := post("rx-unknown"); c != http.StatusForbidden {
		t.Fatalf("unbekanntes Ziel: status = %d, want 403", c)
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/graph/edges/rx-1", nil)
	req.SetPathValue("id", "rx-1")
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	g.requireVerbOnReceiver(authz.VerbOperate, okHandler)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE: status = %d, want 200", rec.Code)
	}
}

// panelAuthz erlaubt nur `operate` auf genau einem Node (dem Panel).
type panelAuthz struct {
	fakeAuthzSvc
	node string
}

func (p panelAuthz) Check(_, nodeID string, v authz.Verb) (bool, error) {
	return nodeID == p.node && v == authz.VerbOperate, nil
}

type grantLayouts struct{ doc string }

func (l grantLayouts) Get(string) (json.RawMessage, error) { return json.RawMessage(l.doc), nil }
func (l grantLayouts) Put(string, json.RawMessage) error   { return nil }

func TestRequireVerbOnReceiverPanelGrant(t *testing.T) {
	mk := func(doc string) *authGate {
		return &authGate{
			auth:    fakeAuthSvc{userCount: 1, principal: auth.Principal{UserID: "u1", Username: "operator1"}},
			authz:   panelAuthz{node: "inst-panel"},
			audit:   &fakeAuditSvc{},
			nodes:   fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", Receivers: []registry.ReceiverView{{ID: "rx-1"}}}, {ID: "panel-node", InstanceID: "inst-panel"}}},
			layouts: grantLayouts{doc: doc},
		}
	}
	post := func(g *authGate, panel string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/graph/edges", strings.NewReader(`{"from":"tx","to":"rx-1"}`))
		req.Header.Set("Authorization", "Bearer valid-token")
		if panel != "" {
			req.Header.Set("X-OMP-Panel", panel)
		}
		rec := httptest.NewRecorder()
		g.requireVerbOnReceiver(authz.VerbOperate, okHandler)(rec, req)
		return rec.Code
	}
	granted := mk(`{"grants":{"inst-panel":true}}`)
	if c := post(granted, "inst-panel"); c != http.StatusOK {
		t.Fatalf("freigegebenes Panel: status = %d, want 200", c)
	}
	if c := post(granted, ""); c != http.StatusForbidden {
		t.Fatalf("ohne Panel-Header: status = %d, want 403", c)
	}
	if c := post(mk(`{"grants":{}}`), "inst-panel"); c != http.StatusForbidden {
		t.Fatalf("Panel nicht freigegeben: status = %d, want 403", c)
	}
}
