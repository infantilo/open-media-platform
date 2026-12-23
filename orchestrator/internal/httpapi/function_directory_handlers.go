package httpapi

// Verzeichnis fremder Medienfunktionen (Kap. 111). Alle Routen sind admin-only, auch die lesenden: sie zeigen Quellen des Betreibers.
// Images liegen beim Leader, deshalb bearbeitet er die Anfragen.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	fd "github.com/infantilo/open-media-platform/functiondirectory"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/funcdir"
)

// FunctionDirectory ist die benötigte Teilmenge von *funcdir.Service.
type FunctionDirectory interface {
	Snapshot() (funcdir.View, error)
	AddURL(ctx context.Context, actor, name, location string, internal bool) (funcdir.Source, error)
	AddFile(actor, name string, data []byte, internal bool) (funcdir.Source, error)
	Remove(actor, id string) error
	Refresh(ctx context.Context, id string) error
	Import(actor string, req funcdir.ImportRequest) (funcdir.Job, error)
}

// WithFunctionDirectory aktiviert /api/v1/function-directory.
func WithFunctionDirectory(d FunctionDirectory) HandlerOption {
	return func(o *handlerOptions) { o.functionDir = d }
}

func onLeader(clusterSvc ClusterService, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if clusterSvc != nil && !clusterSvc.IsLeader() {
			forwardToLeader(clusterSvc, w, r)
			return
		}
		h(w, r)
	}
}

func handleFunctionDirectory(d FunctionDirectory) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := d.Snapshot()
		if err != nil {
			writeFunctionDirectoryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
}

// POST /api/v1/function-directory/sources {"name","location","internal"} oder {"name","document","internal"}.
func handleAddFunctionSource(d FunctionDirectory) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name     string          `json:"name"`
			Location string          `json:"location"`
			Document json.RawMessage `json:"document"`
			Internal bool            `json:"internal"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, fd.MaxDocumentBytes+64<<10)).Decode(&req); err != nil || (req.Location == "") == (len(req.Document) == 0) {
			http.Error(w, "location or document expected", http.StatusBadRequest)
			return
		}
		var src funcdir.Source
		var err error
		if req.Location != "" {
			src, err = d.AddURL(r.Context(), actorFromRequest(r), req.Name, req.Location, req.Internal)
		} else {
			src, err = d.AddFile(actorFromRequest(r), req.Name, req.Document, req.Internal)
		}
		if err != nil {
			writeFunctionDirectoryError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, src)
	}
}

func handleRemoveFunctionSource(d FunctionDirectory) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := d.Remove(actorFromRequest(r), r.PathValue("id")); err != nil {
			writeFunctionDirectoryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func handleRefreshFunctionSource(d FunctionDirectory) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := d.Refresh(r.Context(), r.PathValue("id")); err != nil {
			writeFunctionDirectoryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func handleImportFunction(d FunctionDirectory) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req funcdir.ImportRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		job, err := d.Import(actorFromRequest(r), req)
		if err != nil {
			writeFunctionDirectoryError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, job)
	}
}

func writeFunctionDirectoryError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, funcdir.ErrUnknownSource), errors.Is(err, funcdir.ErrUnknownEntry):
		status = http.StatusNotFound
	case errors.Is(err, funcdir.ErrFixedSource), errors.Is(err, funcdir.ErrChanged), errors.Is(err, funcdir.ErrApproval), errors.Is(err, funcdir.ErrBusy):
		status = http.StatusConflict
	case errors.Is(err, funcdir.ErrRefused):
		status = http.StatusUnprocessableEntity
	}
	http.Error(w, err.Error(), status)
}
