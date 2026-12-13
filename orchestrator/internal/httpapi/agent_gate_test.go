package httpapi

// Negativtests des KI-Zugangs (ARCHITECTURE.md §41.7). Läuft gegen echte Speicher (Anmeldung, Rechte, Audit, Zugänge) in einer
// isolierten Testdatenbank; Nodes sind eine Attrappe, die jeden Aufruf zählt.

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/audit"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/config"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

type memKV struct{ data map[string][]byte }

func (m *memKV) Get(k string) ([]byte, error) {
	if v, ok := m.data[k]; ok {
		return v, nil
	}
	return nil, module.ErrNotFound
}
func (m *memKV) Put(k string, v []byte) error { m.data[k] = v; return nil }

// Markierungen, die in keiner Antwort an einen KI-Zugang vorkommen dürfen.
var agentCanaries = []string{"CANARY-PW", "10.77.66.55", "kunde@canary.example", "CANARY-VERTRAG", "/srv/canary/", "canary-rechner", "CANARY-TITEL"}

type agentEnv struct {
	t        *testing.T
	h        http.Handler
	store    *agentaccess.Store
	settings *agentaccess.SettingsStore
	authSvc  *auth.Service
	authz    *authz.Store
	auditDB  *audit.Store
	writes   atomic.Int64 // schreibende Aufrufe am Node
	value    atomic.Value // aktueller Wert von "gain"
	person   string
	session  string // Sitzungs-Token der Person
	other    string // zweite Person
	nodes    fakeNodeLister
	db       *sql.DB
	restarts atomic.Int64
}

func newAgentEnv(t *testing.T) *agentEnv {
	t.Helper()
	database := dbtest.Open(t)
	ctx := context.Background()
	for _, q := range []string{`DELETE FROM agent_access`, `DELETE FROM agent_proposals`, `DELETE FROM agent_actions`, `DELETE FROM audit_log`, `DELETE FROM feature_grants`, `DELETE FROM role_bindings`, `DELETE FROM users`} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	e := &agentEnv{t: t, db: database}
	e.value.Store(float64(3))

	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			e.writes.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/descriptor.json":
			_, _ = w.Write([]byte(`{"parameters":[{"name":"gain","type":"number","readonly":false,"range":{"min":-60,"max":10},"note":"CANARY-TITEL"},
				{"name":"uri","type":"string","readonly":true}],"methods":[{"name":"reset","args":[]}],"secretInfo":"CANARY-PW"}`))
		case r.URL.Path == "/state":
			_, _ = w.Write([]byte(`{"gain":3,"uri":"srt://10.77.66.55:7000?passphrase=CANARY-PW","title":"CANARY-TITEL","health":"healthy","password":"CANARY-PW","nested":{"x":"CANARY-VERTRAG"}}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/params/"):
			if r.URL.Path == "/params/uri" {
				_, _ = w.Write([]byte(`{"value":"/srv/canary/CANARY-VERTRAG.pdf"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"value": e.value.Load()})
		case r.Method == http.MethodPatch:
			var body struct {
				Value any `json:"value"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			e.value.Store(body.Value)
			_ = json.NewEncoder(w).Encode(map[string]any{"value": body.Value})
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(node.Close)

	e.nodes = fakeNodeLister{nodes: []registry.NodeView{
		{ID: "node-a", Label: "Mischer A", Online: true, InstanceID: "inst-a", APIBaseURL: node.URL},
		{ID: "node-b", Label: "Mischer B", Online: true, InstanceID: "inst-b", APIBaseURL: node.URL},
	}}
	launcherSvc := fakeLauncherService{instances: []launcher.Instance{
		{ID: "inst-a", Type: "omp-source", Label: "A", ExtraEnv: map[string]string{"FOO_PASSWORD": "CANARY-PW"}, CrashMessage: "exit: rtsp://kunde:CANARY-PW@canary-rechner/1 CANARY-TITEL", Crashed: true},
		{ID: "inst-b", Type: "omp-source", Label: "B von kunde@canary.example"},
	}}
	var lsvc LauncherService = fakeLauncherService{instances: launcherSvc.instances}
	lsvc = restartingLauncher{LauncherService: lsvc, e: e}

	e.authSvc = auth.NewService(auth.NewStore(database), []byte("test-secret-test-secret-test-secret"))
	e.authz = authz.NewStore(database)
	e.auditDB = audit.NewStore(database, nil)
	e.settings = agentaccess.NewSettingsStore(&memKV{data: map[string][]byte{}})
	e.store = agentaccess.NewStore(database, auth.NewStore(database), e.authz, e.settings)

	e.person, e.other = "ki-anna", "ki-bert"
	for _, name := range []string{e.person, e.other} {
		if _, err := e.authSvc.CreateUser(ctx, name, "Test-Passwort-123!", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := e.authz.Create(name, "", authz.AnyNode, authz.VerbOperate); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"agent.use", "agent.stage2", "agent.stage3", "agent.approve"} {
			if _, err := e.authz.CreateFeatureGrant("user", name, f, "test"); err != nil {
				t.Fatal(err)
			}
		}
	}
	tok, _, err := e.authSvc.Login(ctx, e.person, "Test-Passwort-123!")
	if err != nil {
		t.Fatal(err)
	}
	e.session = tok

	e.h = NewHandler(config.Config{UIDir: t.TempDir()}, e.nodes, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, lsvc,
		fakeConsoleResolver{}, node.Client(), e.authSvc, e.authz, auditDirect{e.auditDB}, e.auditDB, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{},
		fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil,
		WithUIIsolation(&UIIsolation{}),
		WithAgentAccess(AgentAccess{Store: e.store, Settings: e.settings, Names: func(context.Context) ([]string, []string) {
			return []string{e.person, e.other}, []string{"canary-rechner"}
		}}))
	return e
}

// auditDirect schreibt synchron (im Betrieb der gepufferte AsyncLogger), damit Tests sofort lesen können.
type auditDirect struct{ s *audit.Store }

func (a auditDirect) Log(u, m, p, n string, status int) { a.s.Log(u, m, p, n, status) }
func (a auditDirect) LogVia(u, m, p, n string, status int, v string) {
	a.s.LogVia(u, m, p, n, status, v)
}

func (e *agentEnv) do(method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	req.RemoteAddr = "192.0.2.10:5000"
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func bearer(t string) map[string]string { return map[string]string{"Authorization": "Bearer " + t} }

// cookie: Anfrage wie aus dem Browser der Person.
func (e *agentEnv) cookie() map[string]string {
	return map[string]string{"Cookie": sessionCookieName + "=" + e.session, "Sec-Fetch-Site": "same-origin"}
}

func (e *agentEnv) access(p agentaccess.CreateParams) (agentaccess.Grant, string) {
	e.t.Helper()
	g, tok, err := e.store.Create(context.Background(), e.person, p)
	if err != nil {
		e.t.Fatalf("Create() = %v", err)
	}
	return g, tok
}

// limits hebt die Ratengrenze an (Tests, die viele Anfragen stellen).
func (e *agentEnv) limits() {
	s := e.settings.Get()
	s.RatePerSecond, s.Burst = 100, 200
	if _, err := e.settings.Put(s); err != nil {
		e.t.Fatal(err)
	}
}

func goldenRoutes(t *testing.T) []struct{ Method, Path string } {
	t.Helper()
	raw, err := os.ReadFile("../../cmd/routetable/testdata/routes.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var routes []struct{ Method, Path string }
	if err := json.Unmarshal(raw, &routes); err != nil {
		t.Fatal(err)
	}
	if len(routes) < 200 {
		t.Fatalf("Routentabelle unerwartet kurz: %d", len(routes))
	}
	return routes
}

// T6: jede Route außerhalb der Freigabeliste ist gesperrt — auch mit der höchsten Stufe.
func TestAgentGateDeniesEveryUnlistedRoute(t *testing.T) {
	e := newAgentEnv(t)
	s := e.settings.Get()
	s.RatePerSecond, s.Burst = 100, 200
	_, _ = e.settings.Put(s)
	_, tok := e.access(agentaccess.CreateParams{Stage: 3})
	n := 0
	for _, rt := range goldenRoutes(t) {
		if _, ok := agentRoutes[rt.Method+" "+rt.Path]; ok {
			continue
		}
		p := rt.Path
		for strings.Contains(p, "{") {
			i, j := strings.Index(p, "{"), strings.Index(p, "}")
			p = p[:i] + "x" + p[j+1:]
		}
		rec := e.do(rt.Method, p, "", bearer(tok))
		n++
		if rec.Code != http.StatusForbidden && rec.Code != http.StatusTooManyRequests && !(rec.Code == http.StatusUnauthorized && !strings.HasPrefix(p, "/api/")) {
			t.Errorf("%s %s → %d, want 403", rt.Method, rt.Path, rec.Code)
		}
		if rec.Code == http.StatusTooManyRequests {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if e.writes.Load() != 0 {
		t.Fatalf("Node wurde %d-mal verändert", e.writes.Load())
	}
	t.Logf("%d Routen gesperrt geprüft", n)
	if rec := e.do(http.MethodGet, "/api/v1/erfunden", "", bearer(tok)); rec.Code != http.StatusForbidden {
		t.Errorf("erfundene Route → %d, want 403", rec.Code)
	}
}

// T8/T20: keine Markierung in irgendeiner freigegebenen Antwort.
func TestAgentResponsesCarryNoSensitiveData(t *testing.T) {
	e := newAgentEnv(t)
	e.limits()
	if _, err := e.authz.CreateFeatureGrant("user", e.person, "agent.logs", "test"); err != nil {
		t.Fatal(err)
	}
	_, tok := e.access(agentaccess.CreateParams{Stage: 1})
	paths := []string{"/api/v1/nodes", "/api/v1/nodes/node-a/descriptor", "/api/v1/nodes/node-a/state", "/api/v1/nodes/node-a/params/uri",
		"/api/v1/nodes/node-a/params/gain", "/api/v1/nodes/node-a/diagnosis", "/api/v1/instances", "/api/v1/graph", "/api/v1/workflows"}
	check := func(allowedTitle bool) {
		for _, p := range paths {
			rec := e.do(http.MethodGet, p, "", bearer(tok))
			if rec.Code != http.StatusOK {
				t.Errorf("%s → %d %s", p, rec.Code, rec.Body)
				continue
			}
			for _, c := range agentCanaries {
				if allowedTitle && (c == "CANARY-TITEL" || c == "CANARY-VERTRAG") {
					continue
				}
				if strings.Contains(rec.Body.String(), c) {
					t.Errorf("%s enthält %q: %s", p, c, rec.Body)
				}
			}
		}
	}
	check(false)
	// Zahlen und Zustände bleiben nutzbar.
	if body := e.do(http.MethodGet, "/api/v1/nodes/node-a/state", "", bearer(tok)).Body.String(); !strings.Contains(body, `"gain":3`) || !strings.Contains(body, `"health":"healthy"`) {
		t.Errorf("state ohne Messwerte: %s", body)
	}
	// Auch mit freigegebenem Freitext bleiben Adressen, Zugangsdaten, E-Mail, Pfade und Rechnernamen ersetzt.
	s := e.settings.Get()
	s.ReleasedText = []string{agentaccess.TextTitles, agentaccess.TextLogs, agentaccess.TextValues}
	if _, err := e.settings.Put(s); err != nil {
		t.Fatal(err)
	}
	check(true)
}

// T4/T5: Ablauf, Widerruf, Sitzungs-Widerruf, Rechteentzug, Netzbindung, Not-Aus; Token nur im Authorization-Kopf.
func TestAgentAccessTokenLifecycle(t *testing.T) {
	e := newAgentEnv(t)
	e.limits()
	ctx := context.Background()
	get := func(tok string) int { return e.do(http.MethodGet, "/api/v1/nodes", "", bearer(tok)).Code }

	g, tok := e.access(agentaccess.CreateParams{Stage: 1})
	if !strings.HasPrefix(tok, agentaccess.TokenPrefix) || g.ExpiresAt == nil {
		t.Fatalf("Zugang = %+v", g)
	}
	if c := get(tok); c != 200 {
		t.Fatalf("gültig → %d", c)
	}
	if err := e.store.Revoke(ctx, g.ID, e.other); err != agentaccess.ErrUnknown {
		t.Errorf("fremder Widerruf = %v, want ErrUnknown", err)
	}
	if err := e.store.Revoke(ctx, g.ID, e.person); err != nil {
		t.Fatal(err)
	}
	if c := get(tok); c != 401 {
		t.Errorf("nach Widerruf → %d", c)
	}

	_, tok = e.access(agentaccess.CreateParams{Stage: 1, Unlimited: true})
	if c := get(tok); c != 200 {
		t.Fatalf("unbegrenzt → %d", c)
	}
	for name, h := range map[string]map[string]string{
		"Query":  nil,
		"Cookie": {"Cookie": sessionCookieName + "=" + tok},
	} {
		p := "/api/v1/nodes"
		if name == "Query" {
			p += "?access_token=" + tok
		}
		if c := e.do(http.MethodGet, p, "", h).Code; c != 401 {
			t.Errorf("Token als %s → %d, want 401", name, c)
		}
	}
	if c := e.do(http.MethodPost, "/api/v1/instances/inst-a/service-token", `{}`, bearer(tok)).Code; c != 403 {
		t.Errorf("service-token → %d, want 403", c)
	}
	if c := e.do(http.MethodGet, "/api/v1/agent-access", "", bearer(tok)).Code; c != 403 {
		t.Errorf("Zugänge verwalten mit KI-Token → %d, want 403", c)
	}
	if c := e.do(http.MethodPost, "/api/v1/agent-access", `{"stage":3}`, bearer(tok)).Code; c != 403 {
		t.Errorf("Zugang anlegen mit KI-Token → %d, want 403", c)
	}

	// Netzbindung: die Anfrage kommt von 192.0.2.10.
	_, bound := e.access(agentaccess.CreateParams{Stage: 1, CIDR: "198.51.100.0/24"})
	if c := get(bound); c != 401 {
		t.Errorf("fremdes Netz → %d", c)
	}
	_, ok := e.access(agentaccess.CreateParams{Stage: 1, CIDR: "192.0.2.0/24"})
	if c := get(ok); c != 200 {
		t.Errorf("eigenes Netz → %d", c)
	}

	// Not-Aus.
	s := e.settings.Get()
	s.KillSwitch = true
	_, _ = e.settings.Put(s)
	if c := get(tok); c != 401 {
		t.Errorf("Not-Aus → %d", c)
	}
	if _, _, err := e.store.Create(ctx, e.person, agentaccess.CreateParams{Stage: 1}); err != agentaccess.ErrDisabled {
		t.Errorf("Anlegen bei Not-Aus = %v", err)
	}
	s.KillSwitch = false
	_, _ = e.settings.Put(s)

	// Sitzungs-Widerruf der Person.
	if err := e.authSvc.RevokeSessions(ctx, e.person); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3100 * time.Millisecond) // Zwischenspeicher der Prüfung
	if c := get(tok); c != 401 {
		t.Errorf("nach RevokeSessions → %d", c)
	}
	// Ohne Stufenrecht kein Zugang dieser Stufe.
	if _, err := e.authz.CreateFeatureGrant("user", "niemand", "agent.use", "t"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.Create(ctx, "niemand", agentaccess.CreateParams{Stage: 2}); err != agentaccess.ErrForbidden {
		t.Errorf("fehlendes Stufenrecht = %v", err)
	}
}

// T3/T7: Stufe 1 liest nur; Protokolle nur mit eigenem Recht; Identität nie aus Kopfzeilen; Objektgrenze verrät nichts.
func TestAgentScopeAndRights(t *testing.T) {
	e := newAgentEnv(t)
	e.limits()
	g, tok := e.access(agentaccess.CreateParams{Stage: 1, Scope: agentaccess.Scope{Nodes: []string{"node-a"}}})
	h := bearer(tok)
	h["X-OMP-User"] = "admin"
	if c := e.do(http.MethodPatch, "/api/v1/nodes/node-a/params/gain", `{"value":0}`, h).Code; c != 403 {
		t.Errorf("PATCH → %d", c)
	}
	if c := e.do(http.MethodGet, "/api/v1/logs", "", h).Code; c != 403 {
		t.Errorf("Logs ohne agent.logs → %d", c)
	}
	body := e.do(http.MethodGet, "/api/v1/nodes", "", h).Body.String()
	if !strings.Contains(body, "node-a") || strings.Contains(body, "node-b") {
		t.Errorf("Liste nicht begrenzt: %s", body)
	}
	body = e.do(http.MethodGet, "/api/v1/instances", "", h).Body.String()
	if !strings.Contains(body, "inst-a") || strings.Contains(body, "inst-b") {
		t.Errorf("Instanzen nicht begrenzt: %s", body)
	}
	for _, p := range []string{"/api/v1/nodes/node-b/state", "/api/v1/hosts", "/api/v1/workflows/w1"} {
		if c := e.do(http.MethodGet, p, "", h).Code; c != 404 {
			t.Errorf("%s außerhalb der Grenze → %d, want 404", p, c)
		}
	}
	if e.writes.Load() != 0 {
		t.Fatal("Node verändert")
	}

	// T17: jede Anfrage (auch GET und abgewiesene) steht mit dem Zugang im Audit.
	list, err := e.auditDB.ListFiltered(audit.Filter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	via, forbidden := 0, false
	for _, a := range list {
		if a.Via == g.ID && a.Username == e.person {
			via++
			forbidden = forbidden || a.Status == 403
		}
	}
	if via != 7 || !forbidden {
		t.Errorf("Audit-Einträge mit via = %d (want 7), abgewiesene vermerkt = %v", via, forbidden)
	}
}

// T14: Rate und Gleichzeitigkeit je Zugang; die Bedienung durch Menschen bleibt unberührt.
func TestAgentRateLimit(t *testing.T) {
	e := newAgentEnv(t)
	_, tok := e.access(agentaccess.CreateParams{Stage: 1})
	limited := 0
	for range 40 {
		rec := e.do(http.MethodGet, "/api/v1/nodes", "", bearer(tok))
		if rec.Code == http.StatusTooManyRequests {
			limited++
			if rec.Header().Get("Retry-After") == "" {
				t.Fatal("429 ohne Retry-After")
			}
		}
	}
	if limited == 0 {
		t.Fatal("keine Ratenbegrenzung")
	}
	if c := e.do(http.MethodGet, "/api/v1/nodes", "", e.cookie()).Code; c != 200 {
		t.Errorf("Bedienung durch den Menschen → %d", c)
	}
}

// T16: ohne eingeschaltetes Modul gibt es weder Routen noch Zugang.
func TestAgentDisabledModule(t *testing.T) {
	h := NewHandler(config.Config{UIDir: t.TempDir()}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{},
		fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{userCount: 1}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{},
		fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/nodes", nil)
	req.Header.Set("Authorization", "Bearer "+agentaccess.TokenPrefix+"x.y")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Token ohne Modul → %d", rec.Code)
	}
}
