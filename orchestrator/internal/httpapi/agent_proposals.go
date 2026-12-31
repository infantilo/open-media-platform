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
	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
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
	mux.HandleFunc("POST /api/v1/agent-proposals/validate", h.personOrAgent(h.validate))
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

// agentProposalView ist, was ein KI-Zugang über seine Vorschläge erfährt: Stand und Befunde mit festen Texten (agent_issues.go).
func agentProposalView(p agentaccess.Proposal) map[string]any {
	return map[string]any{"id": p.ID, "kind": p.Kind, "status": p.Status, "valid": p.Valid, "issues": agentIssueViews(p.Issues), "createdAt": p.CreatedAt, "expiresAt": p.ExpiresAt}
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
	// Rationale: Begründung für den Menschen. Replaces: eigener offener Vorschlag, den dieser ablöst.
	Rationale string `json:"rationale"`
	Replaces  string `json:"replaces"`
}

// validate prüft einen Entwurf wie create, legt aber nichts ab.
func (h *agentProposals) validate(w http.ResponseWriter, r *http.Request) {
	if p, _, ok := h.check(w, r); ok {
		writeJSON(w, http.StatusOK, map[string]any{"valid": p.Valid, "issues": agentIssueViews(p.Issues)})
	}
}

func (h *agentProposals) create(w http.ResponseWriter, r *http.Request) {
	p, replaces, ok := h.check(w, r)
	if !ok {
		return
	}
	grant, _ := agentGrantFrom(r.Context())
	if replaces != "" {
		old, err := h.a.Store.Proposal(r.Context(), replaces)
		if err != nil || old.AccessID != grant.ID || old.Status != agentaccess.ProposalOpen {
			http.Error(w, "replaced proposal not found", http.StatusNotFound)
			return
		}
		// Vor dem Ablegen, damit die Obergrenze offener Vorschläge das Ablösen nicht verhindert.
		if err := h.a.Store.DecideProposal(r.Context(), old.ID, agentaccess.ProposalReplaced, grant.Username, ""); err != nil {
			writeAgentError(w, err)
			return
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

// check liest und prüft die Anfrage; bei false ist die Antwort schon geschrieben.
func (h *agentProposals) check(w http.ResponseWriter, r *http.Request) (agentaccess.Proposal, string, bool) {
	var none agentaccess.Proposal
	grant, ok := agentGrantFrom(r.Context())
	if !ok {
		http.Error(w, "proposals are filed by an AI access", http.StatusForbidden)
		return none, "", false
	}
	var req proposalRequest
	var content any
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Content) == 0 || json.Unmarshal(req.Content, &content) != nil ||
		utf8.RuneCountInString(req.Name) > 120 || len(req.Target) > 120 || utf8.RuneCountInString(req.Rationale) > 1000 || len(req.Replaces) > 80 {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return none, "", false
	}
	content, unknown, withheld := agentaccess.ResolvePlaceholders(h.a.Pseudonyms, grant.ID, content)
	p := agentaccess.Proposal{Username: grant.Username, OrgID: grant.OrgID, AccessID: grant.ID, Kind: req.Kind, Name: strings.TrimSpace(req.Name), Target: req.Target, Rationale: strings.TrimSpace(req.Rationale)}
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
			return none, "", false
		}
		p.Content, err = h.checkWorkflow(p.Name, content, func(i agentaccess.ProposalIssue) { p.Issues = append(p.Issues, i) })
	case agentaccess.ProposalProcess:
		p.Content, err = h.checkProcess(p.Name, content, func(i agentaccess.ProposalIssue) { p.Issues = append(p.Issues, i) })
	case agentaccess.ProposalPlaylist:
		if req.Target == "" || (grant.Scope.Limited() && !h.g.agentNodeAllowed(grant, req.Target)) {
			http.Error(w, "target node missing or outside the object limit", http.StatusNotFound)
			return none, "", false
		}
		p.Content, err = h.checkPlaylist(content, issue)
	default:
		http.Error(w, "kind must be workflow, playlist or process", http.StatusBadRequest)
		return none, "", false
	}
	if err != nil {
		http.Error(w, "content cannot be read", http.StatusBadRequest)
		return none, "", false
	}
	p.Valid = true
	for _, i := range p.Issues {
		if i.Level == "error" {
			p.Valid = false
		}
	}
	return p, req.Replaces, true
}

// checkWorkflow übernimmt nur Name und Definition (keine Rechtebindungen, keine Alarmregeln) und prüft wie der Import.
func (h *agentProposals) checkWorkflow(name string, content any, add func(agentaccess.ProposalIssue)) (json.RawMessage, error) {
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
		add(agentaccess.ProposalIssue{Level: "error", Code: "no-workflows", Message: "Workflows stehen hier nicht zur Verfügung."})
		return clean, nil
	}
	// raw (mit allen Feldern der KI) für die Erkennung unbekannter Felder.
	rep, err := h.workflows.Preview(doc, raw)
	if err != nil {
		return nil, err
	}
	for _, i := range rep.Issues {
		add(agentaccess.ProposalIssue{Level: i.Level, Code: i.Code, Message: i.Message, Path: i.Path, Reason: i.Reason, Allowed: i.Allowed})
	}
	if len(in.Definition.Schedules) > 0 {
		add(agentaccess.ProposalIssue{Level: "warn", Code: "has-schedules", Path: "definition.schedules", Message: "Der Entwurf enthält Zeitpläne; sie starten und stoppen nach dem Speichern von selbst."})
	}
	return clean, nil
}

// checkProcess prüft Graph, Schritt-Konfigurationen und Ausdrücke (process.Lint).
func (h *agentProposals) checkProcess(name string, content any, add func(agentaccess.ProposalIssue)) (json.RawMessage, error) {
	raw, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	var in struct {
		Name        string             `json:"name"`
		Description string             `json:"description"`
		Definition  process.Definition `json:"definition"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = name
	}
	for _, f := range process.Lint(in.Definition) {
		add(agentaccess.ProposalIssue{Level: f.Level, Code: f.Reason, Path: "definition." + f.Path, Allowed: f.Allowed, Message: processIssueText[f.Reason]})
	}
	if len(in.Definition.Schedules) > 0 || len(in.Definition.Triggers) > 0 {
		add(agentaccess.ProposalIssue{Level: "warn", Code: "has-schedules", Path: "definition", Message: "Der Entwurf enthält Zeitpläne oder Auslöser; sie starten den Prozess nach der Veröffentlichung von selbst."})
	}
	return json.Marshal(in)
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
