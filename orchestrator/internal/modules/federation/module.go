package federation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

// Funktionsrechte (Kapitel 44). Globales `configure` deckt alle ab.
const (
	FeatView    = "federation.view"
	FeatBook    = "federation.book"
	FeatApprove = "federation.approve"
	FeatAdmin   = "federation.admin"
)

// Module ist die Föderation zwischen eigenständigen Anlagen. Ohne `OMP_MODULES_ENABLE=federation` ist sie nicht vorhanden.
type Module struct {
	mu      sync.Mutex
	peer    *Peering
	outputs Outputs
	links   Links
	alerter Alerter
	onAir   func(context.Context, string) bool
	lamps   Lamps
}

// SetLamps reicht die Tally-Leuchten herein.
func (m *Module) SetLamps(l Lamps) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lamps = l
}

func (m *Module) switchLamps(ctx context.Context, on map[string][]SourceRef) {
	m.mu.Lock()
	l := m.lamps
	m.mu.Unlock()
	if l != nil {
		l(ctx, on)
	}
}

// SetOnAir reicht den Tally-Stand herein: ist ein Signal dieses Workflows auf Sendung?
func (m *Module) SetOnAir(f func(ctx context.Context, workflowID string) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onAir = f
}

func (m *Module) workflowOnAir(ctx context.Context, id string) bool {
	m.mu.Lock()
	f := m.onAir
	m.mu.Unlock()
	return f != nil && f(ctx, id)
}

// SetAlerter reicht den Alarmweg herein; vor dem Mounten aufzurufen.
func (m *Module) SetAlerter(a Alerter) { m.alerter = a }

// SetLinks reicht den Aufbau der Strecken-Workflows herein; vor dem Mounten aufzurufen.
func (m *Module) SetLinks(l Links) { m.links = l }

// LinkEnv liefert die Startumgebung eines Strecken-Nodes (`ref` = Beschreibung ohne LinkDescription).
func (m *Module) LinkEnv(ctx context.Context, ref string) map[string]string {
	m.mu.Lock()
	p := m.peer
	m.mu.Unlock()
	if p == nil {
		return nil
	}
	return p.LinkEnv(ctx, ref)
}

// SetOutputs reicht die benannten Workflow-Ausgänge herein (Kapitel 88); vor dem Mounten aufzurufen.
func (m *Module) SetOutputs(o Outputs) { m.outputs = o }

func (*Module) UI() []module.UITab {
	return []module.UITab{{
		ID: "federation", Placement: "main", After: "mcr",
		Label:   map[string]string{"de": "Föderation", "en": "Federation"},
		Element: "omp-federation-view", Bundle: "/dist/modules/federation.js",
	}}
}

func New() *Module { return &Module{} }

// peering: nil ohne Partner-Port.
func (m *Module) peering(ctx context.Context, d module.Deps) (*Peering, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := ConfigFromEnv()
	if m.peer != nil || cfg.Listen == "" || d.DB == nil {
		return m.peer, nil
	}
	p, err := NewPeering(ctx, cfg, NewStore(d.DB))
	if err != nil {
		return nil, err
	}
	p.outputs, p.audit, p.wf, p.links, p.alert = m.outputs, d.Audit, m.links, LinkConfigFromEnv(), m.alerter
	p.onAir, p.material, p.lamps = m.workflowOnAir, MaterialConfigFromEnv(), m.switchLamps
	m.peer = p
	return p, nil
}

// Start: Partner-Port und Kontakt, nur auf dem Leader.
func (m *Module) Start(ctx context.Context, d module.Deps) error {
	p, err := m.peering(ctx, d)
	if err != nil {
		slog.Error("federation: Partner-Zugang nicht gestartet", "error", err)
	}
	if p == nil {
		<-ctx.Done()
		return nil
	}
	if err := p.Run(ctx); err != nil {
		slog.Error("federation: Partner-Zugang", "error", err)
		<-ctx.Done()
	}
	return nil
}

func (*Module) Name() string { return "federation" }

func (*Module) DefaultOff() bool { return true }

func (*Module) Migrations() []module.Migration {
	return []module.Migration{{Version: 1, Name: "federation_identity", SQL: schemaV1}, {Version: 2, Name: "federation_pairing", SQL: schemaV2}, {Version: 3, Name: "federation_sync", SQL: schemaV3}, {Version: 4, Name: "federation_bookings", SQL: schemaV4}, {Version: 5, Name: "federation_links", SQL: schemaV5}, {Version: 6, Name: "federation_material", SQL: schemaV6}, {Version: 7, Name: "federation_returns", SQL: schemaV7}}
}

func (*Module) Features() []module.FeatureDef {
	g := map[string]string{"de": "Föderation", "en": "Federation"}
	f := func(id, de, en, dde, den string) module.FeatureDef {
		return module.FeatureDef{ID: id, Label: map[string]string{"de": de, "en": en}, Description: map[string]string{"de": dde, "en": den}, Group: g}
	}
	return []module.FeatureDef{
		f(FeatView, "Partner sehen", "View partners", "Kennung der Anlage, Partner und deren Zustand sehen.", "See the site identity, partners and their state."),
		f(FeatBook, "Bei Partnern buchen", "Book at partners", "Angebote von Partnern anfragen und eigene Anfragen stornieren.", "Request partner offers and cancel own requests."),
		f(FeatApprove, "Buchungen zustimmen", "Approve bookings", "Anfragen von Partnern zusagen oder ablehnen.", "Accept or reject partner requests."),
		f(FeatAdmin, "Föderation verwalten", "Manage federation", "Anlage benennen und Partner koppeln oder trennen.", "Name the site and pair or unpair partners."),
	}
}

func (m *Module) Mount(r module.Routes, d module.Deps) error {
	registerAlarmKinds()
	a := &api{st: NewStore(d.DB), audit: d.Audit, outputs: m.outputs, peering: func(ctx context.Context) (*Peering, error) { return m.peering(ctx, d) }}
	r.Handle("GET /api/v1/federation/identity", module.Feature(FeatView, FeatBook, FeatApprove, FeatAdmin), a.identity)
	r.Handle("PUT /api/v1/federation/identity", module.Feature(FeatAdmin), a.setIdentity)
	r.Handle("POST /api/v1/federation/identity/reset", module.Feature(FeatAdmin), a.reset)
	r.Handle("GET /api/v1/federation/partners", module.Feature(FeatView, FeatBook, FeatApprove, FeatAdmin), a.partners)
	r.Handle("POST /api/v1/federation/invites", module.Feature(FeatAdmin), a.invite)
	r.Handle("POST /api/v1/federation/partners", module.Feature(FeatAdmin), a.accept)
	r.Handle("POST /api/v1/federation/partners/{id}/confirm", module.Feature(FeatAdmin), a.confirm)
	r.Handle("PUT /api/v1/federation/partners/{id}/level", module.Feature(FeatAdmin), a.level)
	r.Handle("DELETE /api/v1/federation/partners/{id}", module.Feature(FeatAdmin), a.revoke)
	r.Handle("POST /api/v1/federation/partners/{id}/accept-state", module.Feature(FeatAdmin), a.acceptState)
	r.Handle("GET /api/v1/federation/outputs", module.Feature(FeatAdmin), a.listOutputs)
	r.Handle("GET /api/v1/federation/offers", module.Feature(FeatView, FeatBook, FeatApprove, FeatAdmin), a.offers)
	r.Handle("POST /api/v1/federation/offers", module.Feature(FeatAdmin), a.saveOffer)
	r.Handle("PUT /api/v1/federation/offers/{id}", module.Feature(FeatAdmin), a.saveOffer)
	r.Handle("DELETE /api/v1/federation/offers/{id}", module.Feature(FeatAdmin), a.deleteOffer)
	r.Handle("GET /api/v1/federation/returns/sources", module.Feature(FeatBook), a.returnSources)
	r.Handle("PUT /api/v1/federation/bookings/{partner}/{id}/return", module.Feature(FeatBook), a.setReturn)
	r.Handle("GET /api/v1/federation/material", module.Feature(FeatView, FeatBook, FeatApprove, FeatAdmin), a.material)
	r.Handle("POST /api/v1/federation/material", module.Feature(FeatApprove), a.handOver)
	r.Handle("DELETE /api/v1/federation/material/{partner}/{id}", module.Feature(FeatApprove), a.withdraw)
	r.Handle("POST /api/v1/federation/material/{partner}/{id}/fetch", module.Feature(FeatBook), a.fetchMaterial)
	r.Handle("GET /api/v1/federation/bookings", module.Feature(FeatView, FeatBook, FeatApprove, FeatAdmin), a.bookings)
	r.Handle("POST /api/v1/federation/bookings", module.Feature(FeatBook), a.book)
	r.Handle("DELETE /api/v1/federation/bookings/{partner}/{id}", module.Feature(FeatBook), a.cancel)
	r.Handle("POST /api/v1/federation/bookings/{partner}/{id}/decide", module.Feature(FeatApprove), a.decide)
	return nil
}

type api struct {
	st      *Store
	audit   module.DomainAudit
	outputs Outputs
	peering func(context.Context) (*Peering, error)
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	code := 0
	switch {
	case errors.Is(err, ErrInput):
		code = http.StatusBadRequest
	case errors.Is(err, ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, ErrExists), errors.Is(err, ErrDisabled), errors.Is(err, ErrConflict):
		code = http.StatusConflict
	}
	if code != 0 {
		reply(w, code, map[string]string{"error": err.Error()})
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

// ErrDisabled: ohne Partner-Port gibt es keine Kopplung.
var ErrDisabled = errors.New("federation: Partner-Port ist aus (OMP_FEDERATION_LISTEN)")

func (a *api) peer(w http.ResponseWriter, r *http.Request) *Peering {
	p, err := a.peering(r.Context())
	if err != nil {
		slog.Error("federation: Partner-Zugang", "error", err)
		err = fmt.Errorf("%w: %s", ErrDisabled, err)
	} else if p == nil {
		err = ErrDisabled
	}
	if err != nil {
		fail(w, err)
		return nil
	}
	return p
}

func body(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(v); err != nil {
		fail(w, errors.Join(ErrInput, err))
		return false
	}
	return true
}

// partners liefert Liste und eigenen Fingerabdruck (zum Vergleich am Telefon).
func (a *api) partners(w http.ResponseWriter, r *http.Request) {
	list, err := a.st.Partners(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	views := []partnerView{}
	for _, p := range list {
		v := partnerView{Partner: p, Offers: []Offer{}}
		st, err := a.st.PeerState(r.Context(), p.ID)
		if err != nil {
			fail(w, err)
			return
		}
		v.Verdict, v.SyncedAt = st.Verdict, st.SyncedAt
		if st.Doc != nil && p.RevokedAt == nil {
			v.Offers = append(v.Offers, st.Doc.Offers...)
			v.Clock = st.Doc.Site.Clock
			v.CanBook = slices.Contains(st.Doc.Site.Capabilities, "book")
		}
		views = append(views, v)
	}
	out := map[string]any{"partners": views, "listening": false}
	if p, err := a.peering(r.Context()); err != nil {
		out["error"] = err.Error()
	} else if p != nil {
		out["listening"], out["fingerprint"] = true, p.fp
	}
	reply(w, http.StatusOK, out)
}

func (a *api) invite(w http.ResponseWriter, r *http.Request) {
	p := a.peer(w, r)
	if p == nil {
		return
	}
	code, expires, err := p.Invite(r.Context(), module.Actor(r))
	if err != nil {
		fail(w, err)
		return
	}
	a.log(r, "invite", "invite.create", nil)
	reply(w, http.StatusOK, map[string]any{"code": code, "expiresAt": expires.UTC(), "fingerprint": p.fp})
}

func (a *api) accept(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	p := a.peer(w, r)
	if p == nil || !body(w, r, &in) {
		return
	}
	pa, err := p.Accept(r.Context(), in.Code)
	if err != nil {
		fail(w, err)
		return
	}
	a.log(r, pa.ID, "partner.pair", map[string]any{"name": pa.Name, "fingerprint": pa.Fingerprint})
	reply(w, http.StatusCreated, pa)
}

func (a *api) confirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Fingerprint string `json:"fingerprint"`
	}
	if !body(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	if err := a.st.Confirm(r.Context(), id, in.Fingerprint); err != nil {
		fail(w, err)
		return
	}
	a.log(r, id, "partner.confirm", map[string]any{"fingerprint": in.Fingerprint})
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) level(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Level string `json:"level"`
	}
	if !body(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	if err := a.st.SetLevel(r.Context(), id, in.Level); err != nil {
		fail(w, err)
		return
	}
	a.log(r, id, "partner.level", map[string]any{"level": in.Level})
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) revoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := a.st.Revoke(r.Context(), id); err != nil {
		fail(w, err)
		return
	}
	a.log(r, id, "partner.revoke", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) log(r *http.Request, id, action string, details map[string]any) {
	if a.audit != nil {
		a.audit.Log(module.Actor(r), "federation", id, action, details)
	}
}

type partnerView struct {
	Partner
	Verdict  Verdict    `json:"verdict,omitempty"`
	SyncedAt *time.Time `json:"syncedAt,omitempty"`
	Clock    string     `json:"clock,omitempty"`
	CanBook  bool       `json:"canBook,omitempty"` // der Partner erlaubt uns das Buchen
	Offers   []Offer    `json:"offers"`
}

func (a *api) kick(r *http.Request) {
	if p, err := a.peering(r.Context()); err == nil && p != nil {
		p.Kick()
	}
}

func (a *api) acceptState(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := a.st.AcceptState(r.Context(), id); err != nil {
		fail(w, err)
		return
	}
	a.log(r, id, "partner.accept-state", nil)
	a.kick(r)
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) listOutputs(w http.ResponseWriter, r *http.Request) {
	out := []OutputRef{}
	if a.outputs != nil {
		l, err := a.outputs.List()
		if err != nil {
			fail(w, err)
			return
		}
		out = append(out, l...)
	}
	reply(w, http.StatusOK, out)
}

func (a *api) offers(w http.ResponseWriter, r *http.Request) {
	list, err := a.st.Offers(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	for i := range list {
		if a.outputs != nil {
			if ref, ok := a.outputs.Resolve(list[i].WorkflowID, list[i].Output); ok {
				list[i].Available, list[i].WorkflowName = ref.Available, ref.WorkflowName
			}
		}
	}
	reply(w, http.StatusOK, list)
}

func (a *api) saveOffer(w http.ResponseWriter, r *http.Request) {
	var o LocalOffer
	if !body(w, r, &o) {
		return
	}
	o.ID = r.PathValue("id")
	if a.outputs != nil {
		if _, ok := a.outputs.Resolve(o.WorkflowID, o.Output); !ok {
			fail(w, fmt.Errorf("%w: diesen Ausgang gibt es nicht", ErrInput))
			return
		}
	}
	saved, err := a.st.SaveOffer(r.Context(), o)
	if err != nil {
		fail(w, err)
		return
	}
	a.log(r, saved.ID, "offer.save", map[string]any{"name": saved.Name, "partners": saved.Partners})
	a.kick(r)
	reply(w, http.StatusOK, saved)
}

func (a *api) deleteOffer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := a.st.DeleteOffer(r.Context(), id); err != nil {
		fail(w, err)
		return
	}
	a.log(r, id, "offer.delete", nil)
	a.kick(r)
	w.WriteHeader(http.StatusNoContent)
}
