package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/timeline"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/why"
)

// WithPortHints liefert, was die Nodes über den Inhalt ihrer Anschlüsse gemessen haben.
func WithPortHints(f func() []why.PortHint) HandlerOption {
	return func(o *handlerOptions) { o.portHints = f }
}

// WithShm liefert die Belegung des gemeinsamen Speichers in Prozent (Regel „shm-full“).
func WithShm(f func() float64) HandlerOption { return func(o *handlerOptions) { o.shmPercent = f } }

// handleNodeWhy liefert GET /api/v1/nodes/{id}/why: warum an diesem Node nichts ankommt. Der Graph kommt über die eigene
// Route und damit mit denselben Sichtrechten wie im Flow-Editor.
func handleNodeWhy(h http.Handler, src *timeline.Sources, shm func() float64, hints func() []why.PortHint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		var g graph.Graph
		if !loopbackJSON(ctx, h, r, "/api/v1/graph", &g) {
			http.Error(w, "graph not available", http.StatusServiceUnavailable)
			return
		}
		now := time.Now()
		facts := why.Facts{Nodes: g.Nodes, Edges: g.Edges, Now: now}
		if shm != nil {
			facts.ShmPercent = shm()
		}
		if src != nil {
			if items, err := src.Query(now.Add(-30*time.Minute), now, 500, false); err == nil {
				for _, i := range items {
					facts.Changes = append(facts.Changes, why.Change{At: i.At, Kind: i.Kind, Subject: i.Subject, Actor: i.Actor})
				}
			}
		}
		// Die Oberfläche nennt ihre Sprache; andere Aufrufer über Accept-Language.
		lang := r.URL.Query().Get("lang")
		if lang == "" {
			lang = requestLang(r)
		}
		res := why.Explain(facts, r.PathValue("id"), lang)
		if hints != nil {
			res.Hints = why.Hints(facts, hints(), r.PathValue("id"), lang)
		}
		writeJSON(w, http.StatusOK, res)
	}
}
