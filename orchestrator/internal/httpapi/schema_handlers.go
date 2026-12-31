package httpapi

import (
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// handleSchema liefert GET /api/v1/schemas/{kind}: maschinenlesbare Beschreibung der Dokumente, die man anlegen oder
// vorschlagen kann.
func handleSchema() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("kind") {
		case "workflow":
			writeJSON(w, http.StatusOK, workflows.DefinitionSchema())
		default:
			http.Error(w, "unknown schema kind", http.StatusNotFound)
		}
	}
}
