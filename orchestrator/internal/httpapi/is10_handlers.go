package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/is10"
)

// IS10Admin ist die Verwaltungsseite des Autorisierungsservers (implementiert von *is10.Server).
type IS10Admin interface {
	Metadata() map[string]any
	Clients(ctx context.Context) ([]is10.Client, error)
	DeleteClient(ctx context.Context, id, by string) error
	NewInitialToken(ctx context.Context, scope []string, write bool, by string) (string, time.Time, error)
	Rotate(ctx context.Context) error
}

// WithIS10 aktiviert /api/v1/admin/is10.
func WithIS10(s IS10Admin) HandlerOption { return func(o *handlerOptions) { o.is10 = s } }

func is10User(r *http.Request) string {
	p, _ := principalFromContext(r)
	return p.Username
}

func is10Off(w http.ResponseWriter, s IS10Admin) bool {
	if s != nil {
		return false
	}
	http.Error(w, "IS-10 authorization server is not enabled", http.StatusNotFound)
	return true
}

func handleIS10Status(s IS10Admin) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s == nil {
			writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
			return
		}
		clients, err := s.Clients(r.Context())
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "issuer": s.Metadata()["issuer"], "scopes": is10.Scopes, "clients": clients})
	}
}

func handleIS10InitialToken(s IS10Admin) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if is10Off(w, s) {
			return
		}
		var req struct {
			Scope []string `json:"scope"`
			Write bool     `json:"write"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		token, expires, err := s.NewInitialToken(r.Context(), req.Scope, req.Write, is10User(r))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusCreated, map[string]any{"token": token, "expiresAt": expires})
	}
}

func handleIS10DeleteClient(s IS10Admin) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if is10Off(w, s) {
			return
		}
		if err := s.DeleteClient(r.Context(), r.PathValue("id"), is10User(r)); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleIS10RotateKey(s IS10Admin) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if is10Off(w, s) {
			return
		}
		if err := s.Rotate(r.Context()); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
