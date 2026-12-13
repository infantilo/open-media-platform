package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/consoles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
)

// KI-Anträge (UMSETZUNG.md Kap. 119.12, ARCHITECTURE.md §41.6). Ein KI-Zugang kann nur beantragen. Freigeben kann ausschließlich
// die Cookie-Sitzung eines Menschen; ausgeführt wird genau die gespeicherte Anfrage, über den normalen Router mit den Rechten
// der freigebenden Person, nachdem die Rechte der antragstellenden Person und die Vorbedingungen erneut geprüft sind.

const agentNeedsOrigin = "[OMP-6004] AI actions need the separate UI origin (OMP_UI_ORIGIN_LISTEN)"

type agentInstancesSource interface {
	Catalog() []launcher.CatalogEntry
	List() []launcher.Instance
}

type agentActions struct {
	g        *authGate
	a        *AgentAccess
	mux      *http.ServeMux
	launcher agentInstancesSource
	isolated bool
	audit    DomainAuditLogger
}

func (h *agentActions) register(mux *http.ServeMux) {
	h.mux = mux
	people := &agentProposals{g: h.g}
	mux.HandleFunc("GET /api/v1/agent-actions", people.personOrAgent(h.list))
	mux.HandleFunc("POST /api/v1/agent-actions", people.personOrAgent(h.create))
	mux.HandleFunc("POST /api/v1/agent-actions/{id}/approve", h.g.humanSession(h.approve))
	mux.HandleFunc("POST /api/v1/agent-actions/{id}/reject", h.g.humanSession(h.reject))
}

// call ruft eine Route des eigenen Routers mit der Identität der laufenden Anfrage (KI-Zugang bzw. Cookie-Sitzung).
func (h *agentActions) call(r *http.Request, method, path string, body []byte) (int, []byte) {
	req, err := http.NewRequestWithContext(r.Context(), method, path, bytes.NewReader(body))
	if err != nil {
		return http.StatusInternalServerError, nil
	}
	req.RemoteAddr, req.Host, req.TLS = r.RemoteAddr, r.Host, r.TLS
	for _, k := range []string{"Cookie", "Origin", "Sec-Fetch-Site"} {
		if v := r.Header.Get(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := &agentRecorder{header: http.Header{}, status: http.StatusOK}
	h.mux.ServeHTTP(rec, req)
	out, _ := io.ReadAll(io.LimitReader(&rec.body, agentMaxResponse))
	return rec.status, out
}

// state liest Selbstbeschreibung und, für Parameter, den aktuellen Wert.
type agentNodeState struct {
	desc   agentaccess.Descriptor
	pre    agentaccess.Preconditions
	label  string
	typ    string
	native bool
}

func (h *agentActions) state(r *http.Request, nodeID, kind, name string) (agentNodeState, int, error) {
	var s agentNodeState
	node, ok := h.g.nodes.Get(nodeID)
	if !ok {
		return s, http.StatusNotFound, errors.New("unknown node")
	}
	s.label, s.pre.InstanceID = node.Label, node.InstanceID
	for _, i := range h.launcher.List() {
		if i.ID == node.InstanceID {
			s.typ, s.pre.PID, s.pre.Restarts = i.Type, i.PID, i.RestartCount
		}
	}
	for _, c := range h.launcher.Catalog() {
		if s.typ != "" && c.Type == s.typ {
			s.native = c.Origin == "native"
		}
	}
	base := "/api/v1/nodes/" + url.PathEscape(nodeID)
	status, raw := h.call(r, http.MethodGet, base+"/descriptor", nil)
	if status != http.StatusOK || json.Unmarshal(raw, &s.desc) != nil {
		if status == http.StatusOK {
			status = http.StatusBadGateway
		}
		return s, status, errors.New("node description not available")
	}
	sum := sha256.Sum256(raw)
	s.pre.Descriptor = hex.EncodeToString(sum[:])
	if kind == agentaccess.ActionParam {
		status, raw = h.call(r, http.MethodGet, base+"/params/"+url.PathEscape(name), nil)
		var v struct {
			Value any `json:"value"`
		}
		if status != http.StatusOK || json.Unmarshal(raw, &v) != nil {
			if status == http.StatusOK {
				status = http.StatusBadGateway
			}
			return s, status, errors.New("current value not available")
		}
		b, err := json.Marshal(v.Value)
		if err != nil {
			return s, http.StatusBadGateway, errors.New("current value not available")
		}
		s.pre.Value = string(b)
	}
	return s, http.StatusOK, nil
}

// mayOperate prüft wie requireVerbOnNode, ob die Person den Node bedienen darf.
func (h *agentActions) mayOperate(username, pathID string) bool {
	roleID, raw := pathID, pathID
	if node, ok := h.g.nodes.Get(pathID); ok {
		roleID, raw = consoles.NodeRoleID(consoles.NodeInfo{ID: node.ID, InstanceID: node.InstanceID}), node.ID
	}
	ok, err := h.g.authz.Check(username, roleID, authz.VerbOperate)
	if err == nil && !ok && h.g.workflows != nil {
		if wf, _, role, found := h.g.workflows.FindRoleForNode(raw); found {
			ok, err = h.g.authz.CheckWorkflow(username, wf, role, authz.VerbOperate)
		}
	}
	return err == nil && ok
}

func agentActionView(a agentaccess.Action) map[string]any {
	return map[string]any{"id": a.ID, "status": a.Status, "class": a.Class, "createdAt": a.CreatedAt, "expiresAt": a.ExpiresAt,
		"note": "a person must approve this in the OMP web UI"}
}

func (h *agentActions) create(w http.ResponseWriter, r *http.Request) {
	grant, ok := agentGrantFrom(r.Context())
	if !ok {
		http.Error(w, "actions are requested by an AI access", http.StatusForbidden)
		return
	}
	if !h.isolated {
		http.Error(w, agentNeedsOrigin, http.StatusConflict)
		return
	}
	var req struct {
		NodeID string         `json:"nodeId"`
		Kind   string         `json:"kind"`
		Name   string         `json:"name"`
		Value  any            `json:"value"`
		Args   map[string]any `json:"args"`
		Reason string         `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.NodeID == "" || req.Name == "" || len(req.Name) > 120 ||
		utf8.RuneCountInString(req.Reason) > 500 || strings.ContainsAny(req.Name, "/?#%\\") || strings.Trim(req.Name, ".") == "" {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if grant.Scope.Limited() && !h.g.agentNodeAllowed(grant, req.NodeID) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	// Platzhalter aus gefilterten Antworten vor dem Bilden der kanonischen Form auflösen.
	payload, unknown, withheld := agentaccess.ResolvePlaceholders(h.a.Pseudonyms, grant.ID, []any{req.Value, req.Args})
	if unknown || withheld {
		http.Error(w, "the request contains withheld or unknown placeholders", http.StatusBadRequest)
		return
	}
	req.Value = payload.([]any)[0]
	req.Args, _ = payload.([]any)[1].(map[string]any)
	if req.Kind == agentaccess.ActionParam {
		req.Args = nil
	} else {
		req.Value = nil
	}
	if !h.mayOperate(grant.Username, req.NodeID) {
		http.Error(w, "missing operate permission on this node", http.StatusForbidden)
		return
	}
	st, status, err := h.state(r, req.NodeID, req.Kind, req.Name)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	spec, err := agentaccess.CheckAction(st.desc, st.native, st.typ, h.a.Settings.Get(), req.Kind, req.Name, req.Value, req.Args)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	canonical, hash, err := agentaccess.Canonical{Access: grant.ID, NodeID: req.NodeID, Kind: req.Kind, Name: req.Name, Value: req.Value, Args: req.Args}.Encode()
	if err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	a := agentaccess.Action{Username: grant.Username, OrgID: grant.OrgID, AccessID: grant.ID, NodeID: req.NodeID, NodeLabel: st.label, Kind: req.Kind,
		Name: req.Name, Unit: spec.Unit, Canonical: canonical, Hash: hash, Preconditions: st.pre, Class: spec.Class, Reason: req.Reason}
	if req.Kind == agentaccess.ActionParam {
		a.OldValue = json.RawMessage(st.pre.Value)
	}
	saved, err := h.a.Store.AddAction(r.Context(), a)
	if errors.Is(err, agentaccess.ErrTooMany) {
		http.Error(w, "too many waiting actions", http.StatusTooManyRequests)
		return
	}
	if err != nil {
		writeAgentError(w, err)
		return
	}
	h.log(grant.Username, saved, "requested", map[string]any{"via": grant.ID})
	writeJSON(w, http.StatusOK, agentActionView(saved))
}

func (h *agentActions) log(by string, a agentaccess.Action, what string, extra map[string]any) {
	if h.audit == nil {
		return
	}
	if extra == nil {
		extra = map[string]any{}
	}
	extra["nodeId"], extra["name"], extra["hash"], extra["owner"] = a.NodeID, a.Name, a.Hash, a.Username
	h.audit.Log(by, "agent_action", a.ID, what, extra)
}

// visible: eigene Anträge, fremde nur mit operate am Node (derselben Organisation).
func (h *agentActions) visible(r *http.Request, a agentaccess.Action) bool {
	if a.Username == currentUser(r) {
		return true
	}
	org := callerOrgID(r)
	return (org == "" || a.OrgID == org) && h.mayOperate(currentUser(r), a.NodeID)
}

func (h *agentActions) mayApprove(username string, a agentaccess.Action) bool {
	ok, err := h.a.Store.HasFeature(username, agentaccess.FeatureApprove)
	if err != nil || !ok || !h.mayOperate(username, a.NodeID) {
		return false
	}
	if username != a.Username {
		return true
	}
	s := h.a.Settings.Get()
	if a.Class == agentaccess.ClassOnAir {
		return s.SelfApproveOnAir
	}
	return s.SelfApproveConfig
}

type agentActionPerson struct {
	agentaccess.Action
	CanApprove bool `json:"canApprove"`
}

func (h *agentActions) list(w http.ResponseWriter, r *http.Request) {
	if grant, ok := agentGrantFrom(r.Context()); ok {
		list, err := h.a.Store.Actions(r.Context(), grant.Username, grant.ID)
		if err != nil {
			writeAgentError(w, err)
			return
		}
		out := []map[string]any{}
		for _, a := range list {
			out = append(out, agentActionView(a))
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": out})
		return
	}
	list, err := h.a.Store.Actions(r.Context(), "", "")
	if err != nil {
		writeAgentError(w, err)
		return
	}
	out := []agentActionPerson{}
	for _, a := range list {
		if h.visible(r, a) {
			out = append(out, agentActionPerson{Action: a, CanApprove: a.Status == agentaccess.ActionWaiting && h.mayApprove(currentUser(r), a)})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *agentActions) reject(w http.ResponseWriter, r *http.Request) {
	a, err := h.a.Store.Action(r.Context(), r.PathValue("id"))
	by := currentUser(r)
	if err != nil || !h.visible(r, a) {
		http.Error(w, "action not found", http.StatusNotFound)
		return
	}
	// Ablehnen darf, wer freigeben dürfte, und immer die antragstellende Person selbst.
	if by != a.Username && !h.mayApprove(by, a) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := h.a.Store.ClaimAction(r.Context(), a.ID, agentaccess.ActionRejected, by); err != nil {
		http.Error(w, "action is no longer waiting", http.StatusConflict)
		return
	}
	h.log(by, a, "rejected", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (h *agentActions) approve(w http.ResponseWriter, r *http.Request) {
	if !h.isolated {
		http.Error(w, agentNeedsOrigin, http.StatusConflict)
		return
	}
	// Nur die eigene Seite: ein Kopf, den der Browser bei fremder Herkunft anders setzt, lässt die Sitzung nicht gelten.
	if !cookieRequestAllowed(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct {
		Hash string `json:"hash"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	by := currentUser(r)
	a, err := h.a.Store.Action(r.Context(), r.PathValue("id"))
	// Fehlende Rechte meldet mayApprove unten mit 403; fremde Organisationen sehen den Antrag gar nicht.
	if org := callerOrgID(r); err != nil || (org != "" && a.OrgID != org) {
		http.Error(w, "action not found", http.StatusNotFound)
		return
	}
	switch {
	case a.Status == agentaccess.ActionExpired:
		http.Error(w, "action has expired", http.StatusGone)
		return
	case a.Status != agentaccess.ActionWaiting:
		http.Error(w, "action is no longer waiting", http.StatusConflict)
		return
	case !h.mayApprove(by, a):
		http.Error(w, "you may not approve this action", http.StatusForbidden)
		return
	case req.Hash != a.Hash:
		http.Error(w, "the shown action does not match", http.StatusConflict)
		return
	}
	var c agentaccess.Canonical
	sum := sha256.Sum256([]byte(a.Canonical))
	if hex.EncodeToString(sum[:]) != a.Hash || json.Unmarshal([]byte(a.Canonical), &c) != nil {
		http.Error(w, "stored action is damaged", http.StatusConflict)
		return
	}
	if h.a.Settings.Get().KillSwitch {
		http.Error(w, "AI access is switched off", http.StatusConflict)
		return
	}
	// Die antragstellende Person und ihr Zugang müssen noch berechtigt sein.
	if !h.a.Store.Active(r.Context(), a.AccessID) || !h.mayOperate(a.Username, c.NodeID) {
		http.Error(w, "the requesting access is no longer valid", http.StatusConflict)
		return
	}
	st, status, err := h.state(r, c.NodeID, c.Kind, c.Name)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	if st.pre != a.Preconditions {
		http.Error(w, "the node has changed since the request", http.StatusConflict)
		return
	}
	if err := h.a.Store.ClaimAction(r.Context(), a.ID, agentaccess.ActionDone, by); err != nil {
		http.Error(w, "action is no longer waiting", http.StatusConflict)
		return
	}
	h.log(by, a, "approved", nil)
	path, payload := "/api/v1/nodes/"+url.PathEscape(c.NodeID)+"/params/"+url.PathEscape(c.Name), any(map[string]any{"value": c.Value})
	method := http.MethodPatch
	if c.Kind == agentaccess.ActionMethod {
		path, method = "/api/v1/nodes/"+url.PathEscape(c.NodeID)+"/methods/"+url.PathEscape(c.Name), http.MethodPost
		if c.Args == nil {
			c.Args = map[string]any{}
		}
		payload = c.Args
	}
	body, err := json.Marshal(payload)
	code := http.StatusInternalServerError
	if err == nil {
		code, _ = h.call(r, method, path, body)
	}
	result, what := agentaccess.ActionDone, "executed"
	if code >= 300 {
		result, what = agentaccess.ActionFailed, "failed"
	}
	_ = h.a.Store.FinishAction(r.Context(), a.ID, result, http.StatusText(code))
	h.log(by, a, what, map[string]any{"status": code})
	writeJSON(w, http.StatusOK, map[string]any{"status": result, "httpStatus": code})
}
