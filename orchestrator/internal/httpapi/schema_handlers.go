package httpapi

import (
	"net/http"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// handleSchema liefert GET /api/v1/schemas/{kind}: maschinenlesbare Beschreibung der Dokumente, die man anlegen oder
// vorschlagen kann.
func handleSchema() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		kind := r.PathValue("kind")
		switch {
		case kind == "workflow":
			writeJSON(w, http.StatusOK, workflows.DefinitionSchema())
		case kind == "process":
			writeJSON(w, http.StatusOK, process.DefinitionSchema())
		case strings.HasPrefix(kind, "step:"):
			if s, ok := process.StepSchemaFor(process.StepType(strings.TrimPrefix(kind, "step:"))); ok {
				writeJSON(w, http.StatusOK, s)
				return
			}
			http.Error(w, "unknown step type", http.StatusNotFound)
		default:
			http.Error(w, "unknown schema kind", http.StatusNotFound)
		}
	}
}
