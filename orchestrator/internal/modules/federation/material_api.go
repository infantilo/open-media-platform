package federation

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

func (a *api) running(ctx context.Context) (*Peering, error) {
	p, err := a.peering(ctx)
	if err == nil && p == nil {
		err = ErrDisabled
	}
	return p, err
}

func (a *api) material(w http.ResponseWriter, r *http.Request) {
	p, err := a.running(r.Context())
	if errors.Is(err, ErrDisabled) {
		reply(w, http.StatusOK, map[string]any{"items": []any{}, "outbox": []any{}, "inbox": false})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	items, err := p.MaterialViews(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"items": items, "outbox": p.material.OutboxFiles(), "inbox": p.material.Inbox != ""})
}

func (a *api) handOver(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PartnerID string `json:"partnerId"`
		Name      string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		fail(w, errors.Join(ErrInput, err))
		return
	}
	p, err := a.running(r.Context())
	var m Material
	if err == nil {
		m, err = p.HandOver(r.Context(), in.PartnerID, in.Name)
	}
	if err != nil {
		fail(w, err)
		return
	}
	a.log(r, in.PartnerID, "material.handover", map[string]any{"name": m.Name, "size": m.Size})
	reply(w, http.StatusCreated, m)
}

func (a *api) withdraw(w http.ResponseWriter, r *http.Request) {
	p, err := a.running(r.Context())
	if err == nil {
		err = p.Withdraw(r.Context(), r.PathValue("partner"), r.PathValue("id"))
	}
	if err != nil {
		fail(w, err)
		return
	}
	a.log(r, r.PathValue("partner"), "material.withdraw", map[string]any{"id": r.PathValue("id")})
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) fetchMaterial(w http.ResponseWriter, r *http.Request) {
	p, err := a.running(r.Context())
	if err == nil {
		err = p.Fetch(r.Context(), r.PathValue("partner"), r.PathValue("id"))
	}
	if err != nil {
		fail(w, err)
		return
	}
	a.log(r, r.PathValue("partner"), "material.fetch", map[string]any{"id": r.PathValue("id")})
	w.WriteHeader(http.StatusAccepted)
}
