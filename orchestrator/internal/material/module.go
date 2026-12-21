package material

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/ingest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

// Module stellt die Materialschnittstelle als Plattform-API bereit (`/api/v1/material/…`, nur lesend). Jeder Schnittdienst — unser
// News Cut oder ein fremder hinter dem Dienst-Gateway — liest damit dasselbe Material, mit den Rechten der Person.
type Module struct {
	Review *review.Module
	Ingest *ingest.Module
	// Probe liest die Streams einer Datei; nil = ffprobe (`OMP_FFPROBE`, sonst „ffprobe“).
	Probe Prober
	// Media: Quellen; nil = Eingang + Aufnahmen. Nur für Tests gesetzt.
	Media Media
}

func New(r *review.Module, i *ingest.Module) *Module { return &Module{Review: r, Ingest: i} }

func (*Module) Name() string { return "material" }

// FeatureRead: Material für Schnittdienste lesen.
const FeatureRead = "material.read"

func (*Module) Features() []module.FeatureDef {
	label := func(de, en string) map[string]string { return map[string]string{"de": de, "en": en} }
	return []module.FeatureDef{{ID: FeatureRead, Label: label("Material für Schnittdienste lesen", "Read material for editing services")}}
}

func (m *Module) media() Media {
	if m.Media != nil {
		return m.Media
	}
	probe := m.Probe
	if probe == nil {
		ffprobe := os.Getenv("OMP_FFPROBE")
		if ffprobe == "" {
			ffprobe = "ffprobe"
		}
		probe = func(ctx context.Context, path string) (Source, error) { return ProbeFile(ctx, ffprobe, path) }
	}
	return NewPlatform(m.Review, m.Ingest, probe)
}

// Access beschreibt, wie ein Dienst an die Datei einer Quelle kommt.
type Access struct {
	// Path: Pfad der Datei auf dem Rechner des Orchestrators — nur für Dienste, die denselben Dateizugriff haben.
	Path string `json:"path,omitempty"`
	// Host: Rechnername dieses Pfades.
	Host string `json:"host,omitempty"`
	// Growing: die Datei wächst noch (laufende Aufnahme); die Länge in `Frames` ist dann 0.
	Growing bool `json:"growing"`
}

// Detail ist die Antwort auf `GET /api/v1/material/sources/{ref}`.
type Detail struct {
	Source Source `json:"source"`
	Access Access `json:"access"`
}

func (m *Module) Mount(rt module.Routes, _ module.Deps) error {
	media := m.media()
	read := module.Feature(FeatureRead)
	const base = "/api/v1/material"
	rt.Handle("GET "+base+"/sources", read, func(w http.ResponseWriter, r *http.Request) {
		list, err := media.List(r.Context(), r.URL.Query().Get("q"))
		if err != nil {
			fail(w, err)
			return
		}
		if list == nil {
			list = []Source{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"sources": list})
	})
	rt.Handle("GET "+base+"/sources/{ref}", read, func(w http.ResponseWriter, r *http.Request) {
		src, err := media.Resolve(r.Context(), r.PathValue("ref"))
		if err != nil {
			fail(w, err)
			return
		}
		host, _ := os.Hostname()
		writeJSON(w, http.StatusOK, Detail{Source: src, Access: Access{Path: src.Path, Host: host, Growing: src.Growing}})
	})
	return nil
}

func fail(w http.ResponseWriter, err error) {
	code, msg := http.StatusInternalServerError, "interner Fehler"
	switch {
	case errors.Is(err, review.ErrNotFound):
		code, msg = http.StatusNotFound, "nicht gefunden"
	case errors.Is(err, ErrInvalid):
		code, msg = http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, ErrNotReady):
		code, msg = http.StatusConflict, err.Error()
	default:
		slog.Warn("material", "error", err)
	}
	writeJSON(w, code, map[string]any{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
