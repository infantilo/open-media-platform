package material

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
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
	// Assets: Speicher für Ergebnisse; nil = aus der Datenbank von Mount.
	Assets AssetWriter
	// Tickets: stellt Ergebniskarten aus (der Dienst-Zugang, `extsvc.Module`); nil = Route antwortet 501.
	Tickets interface {
		IssueResultTicket(service, user string) (string, error)
	}
	// ResultDir: Verzeichnis, in dem Dienste Ergebnisdateien ablegen (`OMP_MATERIAL_OUT_DIR`, sonst data/material-out).
	ResultDir string
}

func New(r *review.Module, i *ingest.Module) *Module { return &Module{Review: r, Ingest: i} }

func (*Module) Name() string { return "material" }

// Funktionsrechte: Material für Schnittdienste lesen / Ergebnisse von Schnittdiensten anlegen.
const (
	FeatureRead  = "material.read"
	FeatureWrite = "material.write"
)

func (*Module) Features() []module.FeatureDef {
	label := func(de, en string) map[string]string { return map[string]string{"de": de, "en": en} }
	return []module.FeatureDef{
		{ID: FeatureRead, Label: label("Material für Schnittdienste lesen", "Read material for editing services")},
		{ID: FeatureWrite, Label: label("Ergebnisse von Schnittdiensten anlegen", "Create results of editing services")},
	}
}

func (m *Module) resultDir() string {
	if m.ResultDir != "" {
		return m.ResultDir
	}
	if d := os.Getenv("OMP_MATERIAL_OUT_DIR"); d != "" {
		return d
	}
	return filepath.Join("data", "material-out")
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
	// Rev: Stand der Quelldatei; ändert sich, wenn die Datei ersetzt wurde (ein Dienst erkennt damit veraltete Zwischenstücke).
	Rev string `json:"rev,omitempty"`
	// MonoPair: die ersten beiden Tonspuren sind Mono und gelten als linker/rechter Kanal.
	MonoPair bool `json:"monoPair,omitempty"`
	// AssetID: das Asset hinter der Quelle (leer bei laufender Aufnahme); darüber lädt das Playout die Datei.
	AssetID string `json:"assetId,omitempty"`
}

// Detail ist die Antwort auf `GET /api/v1/material/sources/{ref}`.
type Detail struct {
	Source Source `json:"source"`
	Access Access `json:"access"`
}

func (m *Module) Mount(rt module.Routes, d module.Deps) error {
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
		writeJSON(w, http.StatusOK, Detail{Source: src, Access: Access{Path: src.Path, Host: host, Growing: src.Growing, Rev: src.Rev, MonoPair: src.MonoPair, AssetID: src.AssetID}})
	})
	rt.Handle("POST "+base+"/results", module.Feature(FeatureWrite), m.createResult(d))
	rt.Handle("POST "+base+"/result-tickets", module.Feature(FeatureWrite), m.resultTicket)
	return nil
}

// resultTicket: `POST /api/v1/material/result-tickets` — nur im Auftrag einer Person (Vollmacht): der aufrufende Dienst bekommt eine
// Ergebniskarte (12 Stunden, nur für `POST /api/v1/material/results`), damit er ein Ergebnis auch nach langer Arbeit anmelden kann.
func (m *Module) resultTicket(w http.ResponseWriter, r *http.Request) {
	svc, user := module.Via(r), module.Actor(r)
	if m.Tickets == nil || svc == "" || user == "" {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "nur für einen Dienst im Auftrag einer Person"})
		return
	}
	tok, err := m.Tickets.IssueResultTicket(svc, user)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "der Dienst hat diese Vollmacht nicht beantragt"})
		return
	}
	dir, _ := filepath.Abs(m.resultDir())
	writeJSON(w, http.StatusOK, map[string]any{"ticket": tok, "expiresInSeconds": int(extsvc.TicketTTL / time.Second), "resultDir": dir})
}

type resultBody struct {
	Title   string         `json:"title"`
	Path    string         `json:"path"`
	Rate    review.Rate    `json:"rate"`
	Sources []ResultSource `json:"sources"`
	// ExternalRef: Kennung des Ergebnisses im Schnittdienst (Projekt/Revision), frei.
	ExternalRef string `json:"externalRef"`
}

// createResult: `POST /api/v1/material/results` — legt ein Ergebnis als Asset mit Herkunftsliste an; die Datei liegt im
// Ausgabeverzeichnis für Ergebnisse. Der Erzeuger ist der Dienst, in dessen Auftrag gehandelt wird (Vollmacht), sonst „api“.
func (m *Module) createResult(d module.Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b resultBody
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&b); err != nil || strings.TrimSpace(b.Title) == "" || len(b.Title) > 300 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "title und path erforderlich"})
			return
		}
		if len(b.Sources) > 5000 || len(b.ExternalRef) > 200 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "zu viele Quellen oder externalRef zu lang"})
			return
		}
		path, err := CheckResultPath(m.resultDir(), b.Path)
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": err.Error()})
			return
		}
		w2 := m.Assets
		if w2 == nil && d.DB != nil {
			w2 = asset.NewStore(d.DB)
		}
		if w2 == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Asset-Speicher nicht verfügbar"})
			return
		}
		producer := module.Via(r)
		if producer == "" {
			producer = "api"
		}
		actor := module.Actor(r)
		extra := map[string]any{}
		if b.ExternalRef != "" {
			extra["producerRef"] = b.ExternalRef
		}
		id, err := RegisterResult(w2, ResultInput{Title: b.Title, Producer: producer, Actor: actor, Path: path, Rate: b.Rate, Sources: b.Sources, Extra: extra})
		if err != nil {
			slog.Warn("material: Ergebnis nicht registriert", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Ergebnis nicht registriert"})
			return
		}
		if d.Audit != nil {
			d.Audit.Log(actor, "asset", id, "result_registered", map[string]any{"producer": producer, "title": b.Title, "sources": len(b.Sources)})
		}
		writeJSON(w, http.StatusCreated, map[string]any{"assetId": id})
	}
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
