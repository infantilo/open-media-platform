// Package cleanup ist die Verwaltungsseite „Aufräumen“: Übersicht, Aufbewahrungsfristen der Datenbank und Logdateien.
// Die Medienregeln liegen beim Dateien-Modul (nur dieses darf Dateien löschen); der Reiter gehört trotzdem hierher.
package cleanup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/config"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/housekeeping"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logrotate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/runtimesettings"
)

// Module ist das Aufräum-Modul. Die Felder setzt der Kern vor dem Mounten bzw. vor dem ersten Aufruf.
type Module struct {
	Runner   *housekeeping.Runner
	Rotator  *logrotate.Rotator
	Settings *runtimesettings.Store
	Base     config.Config

	db *sql.DB
}

// New legt das Modul an.
func New() *Module { return &Module{} }

// Name implementiert module.Module.
func (*Module) Name() string { return "cleanup" }

// UI implementiert module.UIProvider.
func (*Module) UI() []module.UITab {
	group := map[string]string{"de": "Aufräumen", "en": "Housekeeping"}
	tab := func(id, de, en, element string) module.UITab {
		return module.UITab{ID: id, Placement: "admin:cleanup", Group: group, Label: map[string]string{"de": de, "en": en}, Element: element, Bundle: "/dist/modules/cleanup.js"}
	}
	return []module.UITab{
		tab("overview", "Übersicht", "Overview", "omp-cleanup-overview"),
		tab("retention", "Datenbank & Logs", "Database & logs", "omp-cleanup-retention"),
		tab("media", "Medien-Regeln", "Media rules", "omp-cleanup-media"),
	}
}

// Mount implementiert module.Module.
func (m *Module) Mount(r module.Routes, d module.Deps) error {
	m.db = d.DB
	r.Handle("GET /api/v1/cleanup/overview", module.Verb(authz.VerbAdmin), m.hOverview)
	r.Handle("GET /api/v1/cleanup/retention", module.Verb(authz.VerbAdmin), m.hRetention)
	r.Handle("POST /api/v1/cleanup/retention/run", module.Verb(authz.VerbAdmin), m.hRun)
	r.Handle("PUT /api/v1/cleanup/settings/{key}", module.Verb(authz.VerbAdmin), m.hSetting)
	r.Handle("GET /api/v1/cleanup/logs", module.Verb(authz.VerbAdmin), m.hLogs)
	r.Handle("POST /api/v1/cleanup/logs/rotate", module.Verb(authz.VerbAdmin), m.hRotate)
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

var errNotReady = errors.New("Aufräumdienst nicht bereit")

// settingKeys: Werte, die diese Seite ändern darf.
func settingKeys() []string {
	keys := []string{"OMP_LOG_FILE_MAX_MB", "OMP_LOG_FILE_KEEP", "OMP_BACKUP_KEEP"}
	for _, p := range housekeeping.Policies {
		keys = append(keys, p.SettingKey)
	}
	return keys
}

type setting struct {
	Key         string  `json:"key"`
	Label       string  `json:"label"`
	Description string  `json:"description"`
	Unit        string  `json:"unit"`
	Min         float64 `json:"min"`
	Max         float64 `json:"max"`
	Value       string  `json:"value"`
	Default     string  `json:"default"`
	Changed     bool    `json:"changed"`
}

func (m *Module) settings() (map[string]setting, error) {
	ov, err := m.Settings.Overrides()
	if err != nil {
		return nil, err
	}
	out := map[string]setting{}
	for _, k := range settingKeys() {
		d, ok := runtimesettings.Find(k)
		if !ok {
			continue
		}
		s := setting{Key: k, Label: d.Label, Description: d.Description, Unit: d.Unit, Min: d.Min, Max: d.Max, Default: d.Value(&m.Base)}
		s.Value = s.Default
		if v, set := ov[k]; set {
			s.Value, s.Changed = v, true
		}
		out[k] = s
	}
	return out, nil
}

func (m *Module) hRetention(w http.ResponseWriter, r *http.Request) {
	if m.Runner == nil {
		writeErr(w, 503, errNotReady)
		return
	}
	set, err := m.settings()
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"policies": m.Runner.State(r.Context()), "settings": set})
}

func (m *Module) hRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		writeErr(w, 400, errors.New("ungültige Anfrage"))
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Minute)
	defer cancel()
	res, err := m.Runner.RunOnce(ctx, body.ID)
	switch {
	case errors.Is(err, housekeeping.ErrUnknownPolicy):
		writeErr(w, 404, err)
	case err != nil:
		writeErr(w, 500, err)
	default:
		writeJSON(w, 200, map[string]any{"deleted": res})
	}
}

// hSetting speichert eine Frist bzw. Grenze; leerer Wert = zurück zum Standard. Wirkt ohne Neustart.
func (m *Module) hSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	d, ok := runtimesettings.Find(key)
	if !ok || !slices.Contains(settingKeys(), key) {
		writeErr(w, 404, errors.New("unbekannter Wert"))
		return
	}
	var body struct {
		Value string `json:"value"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		writeErr(w, 400, errors.New("ungültige Anfrage"))
		return
	}
	if body.Value != "" {
		if _, err := d.Parse(body.Value); err != nil {
			writeErr(w, 400, err)
			return
		}
	}
	by := module.Actor(r)
	if err := m.Settings.Set(key, body.Value, by); err != nil {
		writeErr(w, 500, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) hLogs(w http.ResponseWriter, _ *http.Request) {
	files, err := m.Rotator.List()
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	set, err := m.settings()
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	dir, _ := filepath.Abs(m.Rotator.Dir)
	writeJSON(w, 200, map[string]any{"dir": dir, "files": files, "settings": set})
}

func (m *Module) hRotate(w http.ResponseWriter, _ *http.Request) {
	done, err := m.Rotator.Rotate(true)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"rotated": done})
}

// area: belegter Platz eines Verzeichnisses der Plattform und des Datenträgers darunter.
type area struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	Free  int64  `json:"freeBytes"`
	Total int64  `json:"totalBytes"`
}

func measure(id, dir string) (area, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return area{}, false
	}
	var st syscall.Statfs_t
	if _, err := os.Stat(abs); err != nil || syscall.Statfs(abs, &st) != nil {
		return area{}, false
	}
	a := area{ID: id, Path: abs, Free: int64(st.Bavail) * int64(st.Bsize), Total: int64(st.Blocks) * int64(st.Bsize)}
	n := 0
	_ = filepath.WalkDir(abs, func(_ string, e fs.DirEntry, err error) error {
		if n++; n > 100000 {
			return filepath.SkipAll
		}
		if err == nil && e.Type().IsRegular() {
			if i, err := e.Info(); err == nil {
				a.Bytes += i.Size()
			}
		}
		return nil
	})
	return a, true
}

func (m *Module) hOverview(w http.ResponseWriter, r *http.Request) {
	areas := []area{}
	for _, d := range [][2]string{{"run", m.Rotator.Dir}, {"backups", m.Base.BackupDir}} {
		if a, ok := measure(d[0], d[1]); ok {
			areas = append(areas, a)
		}
	}
	out := map[string]any{"areas": areas}
	if m.db != nil {
		if h, err := housekeeping.CheckHealth(r.Context(), m.db); err == nil {
			housekeeping.AddVolume(&h, os.Getenv("OMP_DB_VOLUME_PATH"))
			out["database"] = h
		}
	}
	if m.Runner != nil {
		out["policies"] = m.Runner.State(r.Context())
	}
	writeJSON(w, 200, out)
}
