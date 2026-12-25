package httpapi

import (
	"net/http"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
)

// FlowStates liefert die Messstände der Flows.
type FlowStates interface {
	Flows() (time.Time, []flowstate.Flow)
}

// WithFlowState schaltet GET /api/v1/diag/flows ein.
func WithFlowState(s FlowStates) HandlerOption {
	return func(o *handlerOptions) { o.flowStates = s }
}

func handleDiagFlows(s FlowStates) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		at, flows := s.Flows()
		writeJSON(w, http.StatusOK, map[string]any{"sampledAt": at, "flows": flows})
	}
}
