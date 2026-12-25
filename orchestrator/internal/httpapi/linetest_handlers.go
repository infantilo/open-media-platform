package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/linetest"
)

// WithLineTest aktiviert POST /api/v1/diag/linetest.
func WithLineTest(t *linetest.Tester) HandlerOption {
	return func(o *handlerOptions) { o.lineTest = t }
}

// loopbackControl bedient die Nodes über die eigene API mit den Anmeldedaten des Auslösers — dieselben Rechte, dasselbe Protokoll.
type loopbackControl struct {
	h   http.Handler
	src *http.Request
}

func (c loopbackControl) do(ctx context.Context, method, path string, body any) ([]byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	for _, k := range []string{"Authorization", "Cookie"} {
		if v := c.src.Header.Get(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = c.src.RemoteAddr
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if rec.Code >= 300 {
		return nil, fmt.Errorf("%s %s: HTTP %d", method, path, rec.Code)
	}
	return rec.Body.Bytes(), nil
}

func (c loopbackControl) Set(ctx context.Context, node, param string, value any) error {
	_, err := c.do(ctx, http.MethodPatch, "/api/v1/nodes/"+node+"/params/"+param, map[string]any{"value": value})
	return err
}

func (c loopbackControl) Get(ctx context.Context, node, param string) (any, error) {
	b, err := c.do(ctx, http.MethodGet, "/api/v1/nodes/"+node+"/params/"+param, nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Value any `json:"value"`
	}
	err = json.Unmarshal(b, &out)
	return out.Value, err
}

func (c loopbackControl) Invoke(ctx context.Context, node, method string, args map[string]any) error {
	_, err := c.do(ctx, http.MethodPost, "/api/v1/nodes/"+node+"/methods/"+method, args)
	return err
}

// handleLineTest: {"entry": "<nodeId>", "exit": "<nodeId>"}; antwortet nach der Messung (rund 30 s). Eine zur Zeit.
func handleLineTest(t *linetest.Tester, h http.Handler) http.HandlerFunc {
	var busy sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		var req linetest.Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.Entry == "" || req.Exit == "" {
			http.Error(w, "entry and exit required", http.StatusBadRequest)
			return
		}
		if !busy.TryLock() {
			http.Error(w, "a line test is already running", http.StatusConflict)
			return
		}
		defer busy.Unlock()
		ctl := loopbackControl{h, r}
		rep, err := t.Run(r.Context(), req, ctl)
		switch {
		case errors.Is(err, linetest.ErrOnAir), errors.Is(err, linetest.ErrOccupied), errors.Is(err, linetest.ErrPath):
			http.Error(w, err.Error(), http.StatusConflict)
			return
		case err != nil:
			slog.Warn("line test failed", "error", err)
			http.Error(w, "line test failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		note := fmt.Sprintf("Leitungsprobe %s → %s: %s", rep.Entry, rep.Exit, rep.State)
		if rep.LatencyMs != nil {
			note += fmt.Sprintf(", Laufzeit %.0f ms", *rep.LatencyMs)
		}
		if rep.OffsetMs != nil {
			note += fmt.Sprintf(", Bild-Ton-Versatz %.0f ms", *rep.OffsetMs)
		}
		if _, err := ctl.do(r.Context(), http.MethodPost, "/api/v1/timeline/marker", map[string]any{"note": note}); err != nil {
			slog.Warn("line test marker failed", "error", err)
		}
		writeJSON(w, http.StatusOK, rep)
	}
}
