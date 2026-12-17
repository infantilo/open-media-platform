package httpapi

import (
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
)

// WithSlots stellt die Quellen für `GET /api/v1/slots` bereit (Plätze austauschbarer Fachfunktionen und ihre Anbieter).
// Ohne diese Option liefert die Route die Plätze ohne Anbieter.
func WithSlots(src slots.Sources) HandlerOption {
	return func(o *handlerOptions) { o.slotSources = src }
}

// handleSlots: GET /api/v1/slots — nur lesend. Für jede angemeldete Person (wie /api/v1/modules): Beschriftung, Profile,
// Anbieter und der abgeleitete wirksame Anbieter je Platz. Enthält keine Zugangsdaten.
func handleSlots(src slots.Sources) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, slots.Collect(slots.Defs(), src))
	}
}
