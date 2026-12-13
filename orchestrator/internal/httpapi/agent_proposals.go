package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/playlistdoc"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/version"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// KI-Vorschläge (UMSETZUNG.md Kap. 119.9). Ablegen und Verwerfen ändern nichts an der Anlage; übernommen wird ausschließlich von
// einem Menschen über die vorhandenen Routen (Workflow-Import, playlist.import). „accept“ vermerkt das nur.

type agentProposals struct {
	g         *authGate
	a         *AgentAccess
	workflows WorkflowService
	audit     DomainAuditLogger
}

func (h *agentProposals) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/agent-proposals", h.personOrAgent(h.list))
	mux.HandleFunc("POST /api/v1/agent-proposals", h.personOrAgent(h.create))
	mux.HandleFunc("GET /api/v1/agent-proposals/{id}", h.g.humanSession(h.get))
	mux.HandleFunc("POST /api/v1/agent-proposals/{id}/accept", h.g.humanSession(h.decide(agentaccess.ProposalAccepted)))
	mux.HandleFunc("POST /api/v1/agent-proposals/{id}/discard", h.personOrAgent(h.discard))
}

// personOrAgent: ein KI-Zugang (bereits von der Schranke geprüft) oder die Cookie-Sitzung eines Menschen.
func (h *agentProposals) personOrAgent(next http.HandlerFunc) http.HandlerFunc {
	human := h.g.humanSession(next)
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := agentGrantFrom(r.Context()); ok {
			next(w, r)
			return
		}
		human(w, r)
	}
}

// agentProposalView ist, was ein KI-Zugang über seine Vorschläge erfährt: Stand und Befund-Kennungen, keine Meldungstexte.
func agentProposalView(p agentaccess.Proposal) map[string]any {
	issues := []map[string]string{}
	for _, i := range p.Issues {
		issues = append(issues, map[string]string{"level": i.Level, "code": i.Code})
	}
	return map[string]any{"id": p.ID, "kind": p.Kind, "status": p.Status, "valid": p.Valid, "issues": issues, "createdAt": p.CreatedAt, "expiresAt": p.ExpiresAt}
}

// seesAll: ein Mensch mit configure sieht und entscheidet auch die Vorschläge anderer (derselben Organisation).
func (h *agentProposals) seesAll(r *http.Request) bool {
	ok, err := h.g.authz.Check(currentUser(r), authz.AnyNode, authz.VerbConfigure)
	return err == nil && ok
}

func (h *agentProposals) visible(r *http.Request, p agentaccess.Proposal) bool {
	if p.Username == currentUser(r) {
		return true
	}
	org := callerOrgID(r)
	return h.seesAll(r) && (org == "" || p.OrgID == org)
}

func (h *agentProposals) list(w http.ResponseWriter, r *http.Request) {
	if grant, ok := agentGrantFrom(r.Context()); ok {
		list, err := h.a.Store.Proposals(r.Context(), grant.Username, grant.ID)
		if err != nil {
			writeAgentError(w, err)
			return
		}
		out := []map[string]any{}
		for _, p := range list {
			out = append(out, agentProposalView(p))
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": out})
		return
	}
	list, err := h.a.Store.Proposals(r.Context(), "", "")
	if err != nil {
		writeAgentError(w, err)
		return
	}
	out := []agentaccess.Proposal{}
	for _, p := range list {
		if h.visible(r, p) {
			out = append(out, p)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *agentProposals) get(w http.ResponseWriter, r *http.Request) {
	p, err := h.a.Store.Proposal(r.Context(), r.PathValue("id"))
	if err != nil || !h.visible(r, p) {
		http.Error(w, "proposal not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

type proposalRequest struct {
	Kind    string          `json:"kind"`
	Name    string          `json:"name"`
	Target  string          `json:"target"`
	Content json.RawMessage `json:"content"`
}

func (h *agentProposals) create(w http.ResponseWriter, r *http.Request) {
	grant, ok := agentGrantFrom(r.Context())
	if !ok {
		http.Error(w, "proposals are filed by an AI access", http.StatusForbidden)
		return
	}
	var req proposalRequest
	var content any
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Content) == 0 || json.Unmarshal(req.Content, &content) != nil ||
		utf8.RuneCountInString(req.Name) > 120 || len(req.Target) > 120 {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	content, unknown, withheld := agentaccess.ResolvePlaceholders(h.a.Pseudonyms, grant.ID, content)
	p := agentaccess.Proposal{Username: grant.Username, OrgID: grant.OrgID, AccessID: grant.ID, Kind: req.Kind, Name: strings.TrimSpace(req.Name), Target: req.Target}
	issue := func(level, code, msg string) {
		p.Issues = append(p.Issues, agentaccess.ProposalIssue{Level: level, Code: code, Message: msg})
	}
	if unknown {
		issue("warn", "unknown-placeholder", "Der Inhalt enthält Platzhalter, die nicht (mehr) zugeordnet werden können.")
	}
	if withheld {
		issue("error", "withheld-values", "Der Inhalt enthält zurückgehaltene Werte aus einer gefilterten Antwort; er würde echte Werte überschreiben.")
	}
	var err error
	switch req.Kind {
	case agentaccess.ProposalWorkflow:
		if req.Target != "" && grant.Scope.Limited() && !grant.Scope.HasWorkflow(req.Target) {
			http.Error(w, "outside the object limit", http.StatusNotFound)
			return
		}
		p.Content, err = h.checkWorkflow(p.Name, content, issue)
	case agentaccess.ProposalPlaylist:
		if req.Target == "" || (grant.Scope.Limited() && !h.g.agentNodeAllowed(grant, req.Target)) {
			http.Error(w, "target node missing or outside the object limit", http.StatusNotFound)
			return
		}
		p.Content, err = h.checkPlaylist(content, issue)
	default:
		http.Error(w, "kind must be workflow or playlist", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "content cannot be read", http.StatusBadRequest)
		return
	}
	p.Valid = true
	for _, i := range p.Issues {
		if i.Level == "error" {
			p.Valid = false
		}
	}
	saved, err := h.a.Store.AddProposal(r.Context(), p)
	if errors.Is(err, agentaccess.ErrTooMany) {
		http.Error(w, "too many open proposals", http.StatusTooManyRequests)
		return
	}
	if err != nil {
		writeAgentError(w, err)
		return
	}
	if h.audit != nil {
		h.audit.Log(grant.Username, "agent_proposal", saved.ID, "filed", map[string]any{"via": grant.ID, "kind": saved.Kind, "valid": saved.Valid})
	}
	writeJSON(w, http.StatusOK, agentProposalView(saved))
}

// checkWorkflow übernimmt nur Name und Definition (keine Rechtebindungen, keine Alarmregeln) und prüft wie der Import.
func (h *agentProposals) checkWorkflow(name string, content any, issue func(level, code, msg string)) (json.RawMessage, error) {
	raw, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	var in struct {
		Name       string               `json:"name"`
		Definition workflows.Definition `json:"definition"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = name
	}
	doc := workflows.ExportedWorkflow{Version: 1, Name: in.Name, Definition: in.Definition}
	doc.Meta.OrchestratorVersion = version.Version
	clean, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	if h.workflows == nil {
		issue("error", "no-workflows", "Workflows stehen hier nicht zur Verfügung.")
		return clean, nil
	}
	// raw (mit allen Feldern der KI) für die Erkennung unbekannter Felder.
	rep, err := h.workflows.Preview(doc, raw)
	if err != nil {
		return nil, err
	}
	for _, i := range rep.Issues {
		issue(i.Level, i.Code, i.Message)
	}
	if len(in.Definition.Schedules) > 0 {
		issue("warn", "has-schedules", "Der Entwurf enthält Zeitpläne; sie starten und stoppen nach dem Speichern von selbst.")
	}
	return clean, nil
}

// checkPlaylist baut aus der einfachen Eingabe das Dokument „omp-playlist“ und prüft es.
func (h *agentProposals) checkPlaylist(content any, issue func(level, code, msg string)) (json.RawMessage, error) {
	raw, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	var in struct {
		Items []struct {
			Label      string `json:"label"`
			Kind       string `json:"kind"`
			AssetID    string `json:"assetId"`
			DurationMs int64  `json:"durationMs"`
			SomMs      *int64 `json:"somMs"`
			EomMs      *int64 `json:"eomMs"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	items := make([]playlistdoc.Item, 0, len(in.Items))
	for n, it := range in.Items {
		item := playlistdoc.Item{ID: fmt.Sprintf("ki%d", n+1), Label: it.Label, DurationMs: it.DurationMs, SomMs: it.SomMs, EomMs: it.EomMs}
		switch {
		case it.Kind == "hold":
			item.Kind = "hold"
		case it.AssetID != "":
			item.AssetID = it.AssetID
			title, ok := "", false
			if h.a.Asset != nil {
				title, ok = h.a.Asset(it.AssetID)
			}
			if !ok {
				issue("error", "unknown-asset", fmt.Sprintf("Eintrag %d: Dieses Asset gibt es nicht.", n+1))
			}
			if item.Label == "" {
				item.Label = title
			}
		default:
			issue("error", "no-asset", fmt.Sprintf("Eintrag %d: nur Assets (assetId) oder Haltepunkte (kind hold).", n+1))
		}
		items = append(items, item)
	}
	doc, err := json.Marshal(playlistdoc.Build(items))
	if err != nil {
		return nil, err
	}
	for _, msg := range playlistdoc.Check(doc) {
		issue("error", "invalid-playlist", msg)
	}
	return doc, nil
}

func (h *agentProposals) discard(w http.ResponseWriter, r *http.Request) {
	p, err := h.a.Store.Proposal(r.Context(), r.PathValue("id"))
	grant, isAgent := agentGrantFrom(r.Context())
	if err != nil || (isAgent && p.AccessID != grant.ID) || (!isAgent && !h.visible(r, p)) {
		http.Error(w, "proposal not found", http.StatusNotFound)
		return
	}
	by := currentUser(r)
	if isAgent {
		by = grant.Username
	}
	h.finish(w, r, p, agentaccess.ProposalDiscarded, by, "")
}

func (h *agentProposals) decide(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := h.a.Store.Proposal(r.Context(), r.PathValue("id"))
		if err != nil || !h.visible(r, p) {
			http.Error(w, "proposal not found", http.StatusNotFound)
			return
		}
		var req struct {
			ResultRef string `json:"resultRef"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil || len(req.ResultRef) > 200 {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		h.finish(w, r, p, status, currentUser(r), req.ResultRef)
	}
}

func (h *agentProposals) finish(w http.ResponseWriter, r *http.Request, p agentaccess.Proposal, status, by, ref string) {
	if err := h.a.Store.DecideProposal(r.Context(), p.ID, status, by, ref); err != nil {
		http.Error(w, "proposal is no longer open", http.StatusConflict)
		return
	}
	if h.audit != nil {
		h.audit.Log(by, "agent_proposal", p.ID, status, map[string]any{"via": p.AccessID, "owner": p.Username, "resultRef": ref})
	}
	w.WriteHeader(http.StatusNoContent)
}
