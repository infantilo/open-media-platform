package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/consoles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

// KI-Schranke (UMSETZUNG.md Kap. 119.4, ARCHITECTURE.md §41): alles, was mit einem KI-Zugang (`ompai_`) kommt, geht durch diese
// Stelle. Standard ist verweigern: erlaubt sind nur die unten aufgeführten Routen-Muster; Antworten werden auf die Feldliste
// gefiltert (§41.10); jede Anfrage steht mit dem Zugang im Audit-Log. Die Rechte der Person prüft danach wie gewohnt der Router.

// AgentVerifier ist, was die Schranke vom Zugangsspeicher braucht (implementiert von *agentaccess.Store).
type AgentVerifier interface {
	Verify(ctx context.Context, token, remoteIP string) (agentaccess.Grant, error)
	Touch(ctx context.Context, id, ip string)
}

type viaAuditLogger interface {
	LogVia(username, method, path, nodeID string, status int, via string)
}

type agentGrantKey struct{}

// agentGrantFrom liefert den KI-Zugang einer Anfrage (nur innerhalb der Schranke gesetzt).
func agentGrantFrom(ctx context.Context) (agentaccess.Grant, bool) {
	g, ok := ctx.Value(agentGrantKey{}).(agentaccess.Grant)
	return g, ok
}

type agentScopeKind int

const (
	agentGlobal    agentScopeKind = iota // nur ohne Objektgrenze
	agentStatic                          // ohne Objektbezug, auch mit Grenze (fester Katalog)
	agentNode                            // ein Node ({id} im Pfad)
	agentWorkflow                        // ein Workflow ({id} im Pfad)
	agentNodeList                        // Liste, auf die Grenze gefiltert
	agentInstances                       //
	agentGraph                           //
	agentWorkflows                       //
	agentOwn                             // eigene Objekte (Vorschläge/Anträge); die Handler prüfen die Grenze selbst
)

type agentRoute struct {
	stage int
	logs  bool // braucht das Funktionsrecht agent.logs
	scope agentScopeKind
	shape agentaccess.Rule // nil = Antwort des eigenen Handlers (nur Stufe 2/3)
	query []string         // erlaubte Query-Parameter; alle anderen werden entfernt
}

// agentRoutes ist die Freigabeliste: Muster des Routers → Regel. Eine neue Route ist gesperrt, bis sie hier steht.
var agentRoutes = map[string]agentRoute{
	"GET /api/v1/nodes":                             {stage: 1, scope: agentNodeList, shape: agentaccess.NodesShape},
	"GET /api/v1/nodes/{id}/descriptor":             {stage: 1, scope: agentNode, shape: agentaccess.DescriptorShape},
	"GET /api/v1/nodes/{id}/state":                  {stage: 1, scope: agentNode, shape: agentaccess.StateShape},
	"GET /api/v1/nodes/{id}/params/{name}":          {stage: 1, scope: agentNode, shape: agentaccess.ParamShape},
	"GET /api/v1/nodes/{id}/diagnosis":              {stage: 1, scope: agentNode, shape: agentaccess.DiagnosisShape, query: []string{"lang"}},
	"GET /api/v1/nodes/{id}/why":                    {stage: 1, scope: agentNode, shape: agentaccess.WhyShape, query: []string{"lang"}},
	"GET /api/v1/catalog":                           {stage: 1, scope: agentStatic, shape: agentaccess.CatalogShape, query: []string{"lang"}},
	"GET /api/v1/workflows/templates":               {stage: 1, scope: agentStatic, shape: agentaccess.StaticShape},
	"GET /api/v1/schemas/{kind}":                    {stage: 1, scope: agentStatic, shape: agentaccess.StaticShape},
	"GET /api/v1/process-definitions":               {stage: 1, scope: agentGlobal, shape: agentaccess.ProcessDefinitionsShape},
	"GET /api/v1/process-definitions/{id}/versions": {stage: 1, scope: agentGlobal, shape: agentaccess.ProcessVersionsShape},
	"GET /api/v1/process-executions":                {stage: 1, scope: agentGlobal, shape: agentaccess.ProcessRunsShape, query: []string{"definitionId", "status", "limit"}},
	"GET /api/v1/process-executions/{id}":           {stage: 1, scope: agentGlobal, shape: agentaccess.ProcessRunShape},
	"GET /api/v1/process-executions/{id}/steps":     {stage: 1, scope: agentGlobal, shape: agentaccess.ProcessStepsShape},
	"GET /api/v1/playout/channels":                  {stage: 1, scope: agentGlobal, shape: agentaccess.ChannelsShape},
	"GET /api/v1/playout/channels/{id}/pull-list":   {stage: 1, scope: agentGlobal, shape: agentaccess.PullListShape, query: []string{"hours"}},
	"GET /api/v1/incidents":                         {stage: 1, scope: agentGlobal, shape: agentaccess.IncidentsShape, query: []string{"lang"}},
	"GET /api/v1/instances":                         {stage: 1, scope: agentInstances, shape: agentaccess.InstancesShape},
	"GET /api/v1/graph":                             {stage: 1, scope: agentGraph, shape: agentaccess.GraphShape},
	"GET /api/v1/workflows":                         {stage: 1, scope: agentWorkflows, shape: agentaccess.WorkflowsShape},
	"GET /api/v1/workflows/{id}":                    {stage: 1, scope: agentWorkflow, shape: agentaccess.WorkflowShape},
	"GET /api/v1/hosts":                             {stage: 1, scope: agentGlobal, shape: agentaccess.HostsShape},
	"GET /api/v1/alarms/acks":                       {stage: 1, scope: agentGlobal, shape: agentaccess.AlarmAcksShape},
	"GET /api/v1/errorcodes":                        {stage: 1, scope: agentStatic, shape: agentaccess.ErrorCodesShape, query: []string{"lang"}},
	"GET /api/v1/mcr/alarms/history":                {stage: 1, scope: agentGlobal, shape: agentaccess.McrAlarmsShape, query: []string{"days", "event", "kind", "line", "severity", "state"}},
	"GET /api/v1/logs":                              {stage: 1, logs: true, scope: agentGlobal, shape: agentaccess.LogsShape, query: []string{"level", "nodeId", "hostId", "source", "code", "before", "limit", "since", "until"}},
	"GET /api/v1/playout/channels/{id}/as-run":      {stage: 1, logs: true, scope: agentGlobal, shape: agentaccess.AsRunShape, query: []string{"from", "to", "kind", "limit"}},
	// Stufe 2: eigene Vorschläge (die Handler prüfen Person, Zugang und Objektgrenze selbst).
	"GET /api/v1/agent-proposals":               {stage: 2, scope: agentOwn},
	"POST /api/v1/agent-proposals":              {stage: 2, scope: agentOwn},
	"POST /api/v1/agent-proposals/validate":     {stage: 2, scope: agentOwn},
	"POST /api/v1/agent-proposals/{id}/discard": {stage: 2, scope: agentOwn},
	// Stufe 3: nur beantragen und den Stand lesen. Freigeben und Ablehnen stehen bewusst nicht hier.
	"GET /api/v1/agent-actions":  {stage: 3, scope: agentOwn},
	"POST /api/v1/agent-actions": {stage: 3, scope: agentOwn},
}

const (
	agentMaxResponse = 1 << 20
	agentMaxRaw      = 16 << 20
	agentMaxBody     = 1 << 20
)

// agentGuard bündelt die Abhängigkeiten der Schranke.
type agentGuard struct {
	verifier   AgentVerifier
	settings   *agentaccess.SettingsStore
	pseudonyms *agentaccess.Pseudonyms
	limiter    *agentaccess.Limiter
	// names liefert bekannte Benutzer- und Rechnernamen, die auch in erlaubten Texten ersetzt werden.
	names func(ctx context.Context) (users, hosts []string)

	denied recentSet

	mu      sync.Mutex
	users   []string
	hosts   []string
	namesAt time.Time
}

func (a *agentGuard) knownNames(ctx context.Context) ([]string, []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.names != nil && time.Since(a.namesAt) > 10*time.Second {
		a.users, a.hosts = a.names(ctx)
		a.namesAt = time.Now()
	}
	return a.users, a.hosts
}

// agentToken liest ein KI-Token; misplaced=true, wenn es anderswo als im Authorization-Kopf steht (Query, Cookie).
func agentToken(r *http.Request) (token string, misplaced bool) {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer "+agentaccess.TokenPrefix) {
		return strings.TrimPrefix(h, "Bearer "), false
	}
	if strings.HasPrefix(r.URL.Query().Get("access_token"), agentaccess.TokenPrefix) {
		return "", true
	}
	if c, err := r.Cookie(sessionCookieName); err == nil && strings.HasPrefix(c.Value, agentaccess.TokenPrefix) {
		return "", true
	}
	return "", false
}

func agentError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg, "status": status})
}

// agentGate greift nur bei KI-Tokens; alle anderen Anfragen laufen unverändert durch. guard == nil: Modul nicht eingeschaltet.
func agentGate(g *authGate, guard *agentGuard, mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, misplaced := agentToken(r)
		if misplaced {
			agentError(w, http.StatusUnauthorized, "AI access token only in the Authorization header")
			return
		}
		if token == "" {
			next.ServeHTTP(w, r)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") || guard == nil {
			agentError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		ip := clientIP(r)
		grant, err := guard.verifier.Verify(r.Context(), token, ip)
		if err != nil {
			status, msg := http.StatusUnauthorized, "unauthorized"
			switch {
			case errors.Is(err, agentaccess.ErrExpired):
				msg = "access expired"
			case errors.Is(err, agentaccess.ErrRevoked):
				msg = "access revoked"
			case errors.Is(err, agentaccess.ErrDisabled):
				msg = "AI access is switched off"
			}
			agentError(w, status, msg)
			return
		}
		guard.verifier.Touch(r.Context(), grant.ID, ip)

		nodeAudit := ""
		audit := func(status int) {
			if l, ok := g.audit.(viaAuditLogger); ok {
				l.LogVia(grant.Username, r.Method, r.URL.Path, nodeAudit, status, grant.ID)
			} else {
				g.audit.Log(grant.Username+" (via "+grant.ID+")", r.Method, r.URL.Path, nodeAudit, status)
			}
		}
		deny := func(status int, msg string) {
			audit(status)
			agentError(w, status, msg)
		}

		_, pattern := mux.Handler(r)
		route, known := agentRoutes[pattern]
		if !known || path.Clean(r.URL.Path) != r.URL.Path || grant.Stage < route.stage || (route.logs && !grant.Logs) {
			deny(http.StatusForbidden, "not allowed for this AI access")
			return
		}

		settings := guard.settings.Get()
		release, retry, ok := guard.limiter.Acquire(grant.ID, settings)
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(max(retry, 1)))
			if guard.denied.first("429 "+grant.ID, time.Now()) {
				audit(http.StatusTooManyRequests)
			}
			agentError(w, http.StatusTooManyRequests, "rate limit reached")
			return
		}
		defer release()

		ids := pathIDs(pattern, r.URL.Path)
		if grant.Scope.Limited() {
			switch route.scope {
			case agentGlobal:
				deny(http.StatusNotFound, "not available with an object limit")
				return
			case agentNode:
				if !g.agentNodeAllowed(grant, ids["id"]) {
					deny(http.StatusNotFound, "not found")
					return
				}
			case agentWorkflow:
				if !grant.Scope.HasWorkflow(ids["id"]) {
					deny(http.StatusNotFound, "not found")
					return
				}
			}
		}
		if route.scope == agentNode {
			nodeAudit = ids["id"]
		}

		req := r.Clone(context.WithValue(r.Context(), agentGrantKey{}, grant))
		req.Header.Del("Cookie")
		req.Header.Del("X-OMP-User")
		req.Header.Del("X-OMP-Panel")
		req.URL.RawQuery = agentQuery(r.URL.Query(), route, settings).Encode()
		if req.Body != nil {
			req.Body = http.MaxBytesReader(w, req.Body, agentMaxBody)
		}

		rec := &agentRecorder{header: http.Header{}, status: http.StatusOK}
		next.ServeHTTP(rec, req)

		w.Header().Set("Cache-Control", "no-store")
		if rec.status >= 400 {
			// Fehlertexte können fremde Inhalte tragen: nur der Status.
			audit(rec.status)
			agentError(w, rec.status, http.StatusText(rec.status))
			return
		}
		if rec.overflow {
			audit(http.StatusRequestEntityTooLarge)
			agentError(w, http.StatusRequestEntityTooLarge, "response too large, narrow the request (limit)")
			return
		}
		var data any
		if rec.body.Len() > 0 {
			if err := json.Unmarshal(rec.body.Bytes(), &data); err != nil {
				audit(http.StatusBadGateway)
				agentError(w, http.StatusBadGateway, "response cannot be filtered")
				return
			}
		}
		if route.shape != nil {
			users, hosts := guard.knownNames(r.Context())
			fc := &agentaccess.Ctx{AccessID: grant.ID, Settings: settings, Pseudonyms: guard.pseudonyms, Users: users, Hosts: hosts}
			if grant.Scope.Limited() {
				data = g.agentRestrict(grant, route.scope, data)
			}
			if route.scope == agentNode && pattern == "GET /api/v1/nodes/{id}/diagnosis" && !grant.Logs {
				if m, ok := data.(map[string]any); ok {
					delete(m, "logs")
				}
			}
			data = agentaccess.Apply(route.shape, data, fc)
		}
		out, err := json.Marshal(data)
		if err != nil {
			audit(http.StatusInternalServerError)
			agentError(w, http.StatusInternalServerError, "encoding failed")
			return
		}
		if len(out) > agentMaxResponse {
			audit(http.StatusRequestEntityTooLarge)
			agentError(w, http.StatusRequestEntityTooLarge, "response too large, narrow the request (limit)")
			return
		}
		audit(rec.status)
		if rec.status == http.StatusNoContent {
			w.WriteHeader(rec.status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rec.status)
		_, _ = w.Write(out)
	})
}

// agentQuery lässt nur die erlaubten Parameter durch. Eine Textsuche wäre bei zurückgehaltenem Freitext ein Orakel (Treffer
// verraten den Inhalt) und ist deshalb nur mit freigegebenen Protokolltexten erlaubt.
func agentQuery(q url.Values, route agentRoute, s agentaccess.Settings) url.Values {
	out := url.Values{}
	for _, k := range route.query {
		if v, ok := q[k]; ok {
			out[k] = v
		}
	}
	if route.logs && s.Released(agentaccess.TextLogs) {
		if v, ok := q["q"]; ok {
			out["q"] = v
		}
	}
	return out
}

// pathIDs liest die Platzhalter des Musters aus dem Pfad (vor dem Routing gibt es PathValue noch nicht).
func pathIDs(pattern, p string) map[string]string {
	_, pat, _ := strings.Cut(pattern, " ")
	ps, got := strings.Split(pat, "/"), strings.Split(p, "/")
	out := map[string]string{}
	for i, seg := range ps {
		if i < len(got) && strings.HasPrefix(seg, "{") {
			out[strings.Trim(seg, "{}")] = got[i]
		}
	}
	return out
}

// agentNodeAllowed: liegt der Node in der Objektgrenze (ausdrücklich oder als Rolle eines erlaubten Workflows)?
func (g *authGate) agentNodeAllowed(grant agentaccess.Grant, pathID string) bool {
	raw, instance, roleID := pathID, "", pathID
	var node registry.NodeView
	found := false
	if n, ok := g.nodes.(interface {
		Get(string) (registry.NodeView, bool)
	}); ok {
		node, found = n.Get(pathID)
	}
	if found {
		raw, instance = node.ID, node.InstanceID
		roleID = consoles.NodeRoleID(consoles.NodeInfo{ID: node.ID, InstanceID: node.InstanceID})
	}
	if grant.Scope.HasNode(raw) || grant.Scope.HasNode(instance) || grant.Scope.HasNode(roleID) || grant.Scope.HasNode(pathID) {
		return true
	}
	if g.workflows != nil {
		if wf, _, _, ok := g.workflows.FindRoleForNode(raw); ok && grant.Scope.HasWorkflow(wf) {
			return true
		}
	}
	return false
}

// agentRestrict entfernt aus Listen alles außerhalb der Objektgrenze.
func (g *authGate) agentRestrict(grant agentaccess.Grant, kind agentScopeKind, data any) any {
	str := func(m any, k string) string {
		o, _ := m.(map[string]any)
		s, _ := o[k].(string)
		return s
	}
	keep := func(list any, ok func(any) bool) []any {
		a, _ := list.([]any)
		out := []any{}
		for _, e := range a {
			if ok(e) {
				out = append(out, e)
			}
		}
		return out
	}
	switch kind {
	case agentNodeList:
		return keep(data, func(e any) bool { return g.agentNodeAllowed(grant, str(e, "id")) })
	case agentWorkflows:
		return keep(data, func(e any) bool { return grant.Scope.HasWorkflow(str(e, "id")) })
	case agentInstances:
		nodesOf := map[string]string{}
		for _, n := range g.nodes.List() {
			if n.InstanceID != "" {
				nodesOf[n.InstanceID] = n.ID
			}
		}
		return keep(data, func(e any) bool {
			id := str(e, "id")
			return grant.Scope.HasNode(id) || (nodesOf[id] != "" && g.agentNodeAllowed(grant, nodesOf[id]))
		})
	case agentGraph:
		m, _ := data.(map[string]any)
		if m == nil {
			return nil
		}
		ports := map[string]bool{}
		nodes := keep(m["nodes"], func(e any) bool { return g.agentNodeAllowed(grant, str(e, "id")) })
		for _, n := range nodes {
			for _, k := range []string{"inputs", "outputs"} {
				list, _ := n.(map[string]any)[k].([]any)
				for _, p := range list {
					ports[str(p, "id")] = true
				}
			}
		}
		return map[string]any{"nodes": nodes, "edges": keep(m["edges"], func(e any) bool { return ports[str(e, "fromSender")] && ports[str(e, "toReceiver")] })}
	}
	return data
}

// agentPrincipal ist die Person hinter einem KI-Zugang; ihre Rechte gelten unverändert.
func agentPrincipal(g agentaccess.Grant) auth.Principal {
	return auth.Principal{UserID: g.UserID, Username: g.Username, OrgID: g.OrgID, Epoch: g.Epoch}
}

// agentRecorder sammelt die Antwort, damit sie vor dem Senden gefiltert werden kann.
type agentRecorder struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	overflow bool
}

func (b *agentRecorder) Header() http.Header { return b.header }

func (b *agentRecorder) WriteHeader(code int) { b.status = code }

func (b *agentRecorder) Write(p []byte) (int, error) {
	if b.body.Len()+len(p) > agentMaxRaw {
		b.overflow = true
		return len(p), nil
	}
	return b.body.Write(p)
}
