package federation

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

// Funktionsrechte (Kapitel 44). Globales `configure` deckt alle ab.
const (
	FeatView  = "federation.view"
	FeatAdmin = "federation.admin"
)

// Module ist die Föderation zwischen eigenständigen Anlagen. Ohne `OMP_MODULES_ENABLE=federation` ist sie nicht vorhanden.
type Module struct{}

func New() *Module { return &Module{} }

func (*Module) Name() string { return "federation" }

func (*Module) DefaultOff() bool { return true }

func (*Module) Migrations() []module.Migration {
	return []module.Migration{{Version: 1, Name: "federation_identity", SQL: schemaV1}}
}

func (*Module) Features() []module.FeatureDef {
	g := map[string]string{"de": "Föderation", "en": "Federation"}
	f := func(id, de, en, dde, den string) module.FeatureDef {
		return module.FeatureDef{ID: id, Label: map[string]string{"de": de, "en": en}, Description: map[string]string{"de": dde, "en": den}, Group: g}
	}
	return []module.FeatureDef{
		f(FeatView, "Partner sehen", "View partners", "Kennung der Anlage, Partner und deren Zustand sehen.", "See the site identity, partners and their state."),
		f(FeatAdmin, "Föderation verwalten", "Manage federation", "Anlage benennen und Partner koppeln oder trennen.", "Name the site and pair or unpair partners."),
	}
}

func (*Module) Mount(r module.Routes, d module.Deps) error {
	a := &api{st: NewStore(d.DB), audit: d.Audit}
	r.Handle("GET /api/v1/federation/identity", module.Feature(FeatView, FeatAdmin), a.identity)
	r.Handle("PUT /api/v1/federation/identity", module.Feature(FeatAdmin), a.setIdentity)
	r.Handle("POST /api/v1/federation/identity/reset", module.Feature(FeatAdmin), a.reset)
	return nil
}

type api struct {
	st    *Store
	audit module.DomainAudit
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrInput) {
		reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	slog.Error("federation: interner Fehler", "error", err)
	reply(w, http.StatusInternalServerError, map[string]string{"error": "interner Fehler"})
}

func (a *api) identity(w http.ResponseWriter, r *http.Request) {
	i, err := a.st.Identity(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, http.StatusOK, i)
}

func (a *api) setIdentity(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string `json:"name"`
		Clock string `json:"clock"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		fail(w, errors.Join(ErrInput, err))
		return
	}
	i, err := a.st.SetIdentity(r.Context(), in.Name, in.Clock)
	if err != nil {
		fail(w, err)
		return
	}
	a.log(r, i.ID, "identity.update", map[string]any{"name": i.Name, "clock": i.Clock})
	reply(w, http.StatusOK, i)
}

func (a *api) reset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || !in.Confirm {
		fail(w, errors.Join(ErrInput, errors.New("confirm fehlt")))
		return
	}
	i, err := a.st.Reset(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	a.log(r, i.ID, "identity.reset", nil)
	reply(w, http.StatusOK, i)
}

func (a *api) log(r *http.Request, id, action string, details map[string]any) {
	if a.audit != nil {
		a.audit.Log(module.Actor(r), "federation", id, action, details)
	}
}
