package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
)

// Verwaltung der KI-Zugänge (UMSETZUNG.md Kap. 119.3). Alle diese Routen sind nur mit der Cookie-Sitzung eines Menschen
// nutzbar: ein Token — auch das eines KI-Zugangs — kann keine Zugänge anlegen, ändern oder freigeben.

// AgentAccessStore ist die Verwaltung der Zugänge (implementiert von *agentaccess.Store).
type AgentAccessStore interface {
	AgentVerifier
	Create(ctx context.Context, username string, p agentaccess.CreateParams) (agentaccess.Grant, string, error)
	List(ctx context.Context, username string) ([]agentaccess.Grant, error)
	Revoke(ctx context.Context, id, owner string) error
	RevokeAllOf(ctx context.Context, username string) error
	AddProposal(ctx context.Context, p agentaccess.Proposal) (agentaccess.Proposal, error)
	Proposal(ctx context.Context, id string) (agentaccess.Proposal, error)
	Proposals(ctx context.Context, username, accessID string) ([]agentaccess.Proposal, error)
	DecideProposal(ctx context.Context, id, status, by, resultRef string) error
	AddAction(ctx context.Context, a agentaccess.Action) (agentaccess.Action, error)
	Action(ctx context.Context, id string) (agentaccess.Action, error)
	Actions(ctx context.Context, username, accessID string) ([]agentaccess.Action, error)
	ClaimAction(ctx context.Context, id, status, by string) error
	FinishAction(ctx context.Context, id, status, result string) error
	Active(ctx context.Context, accessID string) bool
	HasFeature(username, feature string) (bool, error)
}

// AgentAccess sind die Abhängigkeiten des KI-Zugangs (nur gesetzt, wenn das Modul eingeschaltet ist).
type AgentAccess struct {
	Store    AgentAccessStore
	Settings *agentaccess.SettingsStore
	// Names liefert bekannte Benutzer- und Rechnernamen für den Ausgabefilter.
	Names func(ctx context.Context) (users, hosts []string)
	// Asset liefert den Titel eines vorhandenen Assets (für Playlisten-Vorschläge; die Automation löst die Datei selbst auf).
	Asset func(id string) (title string, ok bool)
	// Pseudonyms wird beim Aufbau des Handlers gesetzt.
	Pseudonyms *agentaccess.Pseudonyms
	// Isolated: Node-Oberflächen laufen in einem eigenen Ursprung (Voraussetzung für Stufe 3); beim Aufbau gesetzt.
	Isolated bool
}

// WithAgentAccess schaltet den KI-Zugang ein.
func WithAgentAccess(a AgentAccess) HandlerOption {
	return func(o *handlerOptions) { o.agent = &a }
}

// Options fasst mehrere (auch keine) Optionen zu einer zusammen.
func Options(opts ...HandlerOption) HandlerOption {
	return func(o *handlerOptions) {
		for _, opt := range opts {
			opt(o)
		}
	}
}

// humanSession lässt nur eine Cookie-Sitzung aus der eigenen Seite durch (kein Bearer-Token irgendeiner Art).
func (g *authGate) humanSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.URL.Query().Has("access_token") {
			http.Error(w, "only a browser session of a person may do this", http.StatusForbidden)
			return
		}
		g.requireAuth(func(w http.ResponseWriter, r *http.Request) {
			p, ok := principalFromContext(r)
			if !ok || p.Support || p.Username == "" {
				http.Error(w, "only a browser session of a person may do this", http.StatusForbidden)
				return
			}
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next(rec, r)
			if r.Method != http.MethodGet {
				g.audit.Log(p.Username, r.Method, r.URL.Path, "", rec.status)
			}
		})(w, r)
	}
}

// humanAdmin: Cookie-Sitzung mit Admin-Recht.
func (g *authGate) humanAdmin(next http.HandlerFunc) http.HandlerFunc {
	return g.humanSession(func(w http.ResponseWriter, r *http.Request) {
		ok, err := g.authz.Check(currentUser(r), authz.AnyNode, authz.VerbAdmin)
		if err != nil {
			http.Error(w, "permission check failed", http.StatusInternalServerError)
			return
		}
		if !ok {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

type agentAccessView struct {
	agentaccess.Grant
	Status string `json:"status"`
}

func agentAccessViews(list []agentaccess.Grant) []agentAccessView {
	now := time.Now()
	out := make([]agentAccessView, 0, len(list))
	for _, g := range list {
		out = append(out, agentAccessView{Grant: g, Status: g.Status(now)})
	}
	return out
}

func writeAgentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, agentaccess.ErrBadInput):
		http.Error(w, "invalid input", http.StatusBadRequest)
	case errors.Is(err, agentaccess.ErrForbidden):
		http.Error(w, "missing permission for this kind of AI access", http.StatusForbidden)
	case errors.Is(err, agentaccess.ErrDisabled):
		http.Error(w, "AI access is switched off", http.StatusConflict)
	case errors.Is(err, agentaccess.ErrTooMany):
		http.Error(w, "too many active AI accesses — revoke one first", http.StatusConflict)
	case errors.Is(err, agentaccess.ErrUnknown):
		http.Error(w, "AI access not found", http.StatusNotFound)
	default:
		http.Error(w, "AI access operation failed", http.StatusInternalServerError)
	}
}

func handleListOwnAgentAccess(a *AgentAccess) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := a.Store.List(r.Context(), currentUser(r))
		if err != nil {
			writeAgentError(w, err)
			return
		}
		s := a.Settings.Get()
		writeJSON(w, http.StatusOK, map[string]any{
			"accesses": agentAccessViews(list), "killSwitch": s.KillSwitch, "notifyLeadHours": s.NotifyLeadHours, "releasedText": s.ReleasedText,
			"stage3Available": a.Isolated, "maxStage": 3,
		})
	}
}

func handleCreateAgentAccess(a *AgentAccess, audit DomainAuditLogger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stage     int               `json:"stage"`
			Scope     agentaccess.Scope `json:"scope"`
			CIDR      string            `json:"cidr"`
			Note      string            `json:"note"`
			Hours     float64           `json:"hours"`
			Unlimited bool              `json:"unlimited"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || req.Hours < 0 || req.Hours > 24*365*100 {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		by := currentUser(r)
		g, token, err := a.Store.Create(r.Context(), by, agentaccess.CreateParams{
			Stage: req.Stage, Scope: req.Scope, CIDR: req.CIDR, Note: req.Note, TTL: time.Duration(req.Hours * float64(time.Hour)), Unlimited: req.Unlimited,
		})
		if err != nil {
			writeAgentError(w, err)
			return
		}
		if audit != nil {
			audit.Log(by, "agent_access", g.ID, "created", map[string]any{"stage": g.Stage, "expiresAt": g.ExpiresAt, "unlimited": g.ExpiresAt == nil})
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"access": agentAccessViews([]agentaccess.Grant{g})[0], "token": token})
	}
}

// handleRevokeAgentAccess widerruft einen Zugang; all=true: auch fremde (Administration).
func handleRevokeAgentAccess(a *AgentAccess, audit DomainAuditLogger, all bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner := currentUser(r)
		if all {
			owner = ""
		}
		id := r.PathValue("id")
		if err := a.Store.Revoke(r.Context(), id, owner); err != nil {
			writeAgentError(w, err)
			return
		}
		if audit != nil {
			audit.Log(currentUser(r), "agent_access", id, "revoked", nil)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleListAllAgentAccess(a *AgentAccess) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := a.Store.List(r.Context(), "")
		if err != nil {
			writeAgentError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, agentAccessViews(list))
	}
}

func handleGetAgentSettings(a *AgentAccess) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, a.Settings.Get()) }
}

func handlePutAgentSettings(a *AgentAccess, audit DomainAuditLogger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s := a.Settings.Get()
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&s); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		saved, err := a.Settings.Put(s)
		if err != nil {
			http.Error(w, "failed to save settings", http.StatusInternalServerError)
			return
		}
		if audit != nil {
			audit.Log(currentUser(r), "agent_access", "settings", "changed", map[string]any{
				"killSwitch": saved.KillSwitch, "releasedText": saved.ReleasedText, "hideLabels": saved.HideLabels,
				"selfApproveConfig": saved.SelfApproveConfig, "selfApproveOnAir": saved.SelfApproveOnAir,
			})
		}
		writeJSON(w, http.StatusOK, saved)
	}
}
