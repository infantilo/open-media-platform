package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/probes"
)

// WithProbes aktiviert /api/v1/diag/probes (befristete Messpunkte).
func WithProbes(m *probes.Manager) HandlerOption { return func(o *handlerOptions) { o.probes = m } }

func handleListProbes(m *probes.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := m.List(r.Context())
		if err != nil {
			http.Error(w, "failed to list probes", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, list)
	}
}

// handleCreateProbe: {"senderId": "…", "minutes": 15}
func handleCreateProbe(m *probes.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SenderID string `json:"senderId"`
			Minutes  int    `json:"minutes"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil || body.SenderID == "" {
			http.Error(w, "senderId required", http.StatusBadRequest)
			return
		}
		p, err := m.Create(r.Context(), body.SenderID, actorFromRequest(r), body.Minutes)
		switch {
		case errors.Is(err, probes.ErrTooMany), errors.Is(err, probes.ErrBusy):
			http.Error(w, err.Error(), http.StatusConflict)
		case errors.Is(err, probes.ErrSource):
			http.Error(w, err.Error(), http.StatusNotFound)
		case err != nil:
			http.Error(w, "failed to start probe", http.StatusInternalServerError)
		default:
			writeJSON(w, http.StatusCreated, p)
		}
	}
}

func handleDeleteProbe(m *probes.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := m.Remove(r.Context(), r.PathValue("id"))
		switch {
		case errors.Is(err, probes.ErrSource):
			http.Error(w, "no such probe", http.StatusNotFound)
		case err != nil:
			http.Error(w, "failed to stop probe", http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}
}
