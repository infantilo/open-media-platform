package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/costref"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// WithCostCenters aktiviert die optionale Kostenstelle beim Start (Modul Abrechnung).
func WithCostCenters(b costref.Book) HandlerOption {
	return func(o *handlerOptions) { o.costCenters = b }
}

type captured struct {
	http.ResponseWriter
	code int
	body bytes.Buffer
}

func (c *captured) WriteHeader(code int) {
	c.code = code
	c.ResponseWriter.WriteHeader(code)
}

func (c *captured) Write(b []byte) (int, error) {
	c.body.Write(b)
	return c.ResponseWriter.Write(b)
}

// withCostCenter liest das optionale Feld `costCenterId` eines Start-Aufrufs: unbekannt → 400, bevor etwas startet;
// sonst geht es über den Kontext an den Start. Ist `assign` gesetzt, wird die Nummer danach an der neuen ID gemerkt.
func withCostCenter(book costref.Book, assign string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		var body struct {
			CostCenterID string `json:"costCenterId"`
		}
		_ = json.Unmarshal(raw, &body) // ungültiges JSON meldet der eigentliche Handler
		if body.CostCenterID == "" {
			next(w, r)
			return
		}
		if err := costref.Check(r.Context(), book, body.CostCenterID); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ctx := costref.With(r.Context(), costref.Ref{CostCenterID: body.CostCenterID})
		r = r.WithContext(workflows.WithCostCenter(ctx, body.CostCenterID))
		if assign == "" {
			next(w, r)
			return
		}
		c := &captured{ResponseWriter: w, code: http.StatusOK}
		next(c, r)
		var out struct {
			ID string `json:"id"`
		}
		if c.code < 300 && json.Unmarshal(c.body.Bytes(), &out) == nil && out.ID != "" {
			costref.Assign(r.Context(), book, assign, out.ID, body.CostCenterID)
		}
	}
}
