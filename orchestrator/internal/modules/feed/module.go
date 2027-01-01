// Package feed ist das Modul „Zulieferung von Sendelisten“: externe Systeme liefern Abschnitte im Format omp-feed/1 je
// Sendekanal (docs/contracts/CONTRACT-SCHEDULE-FEED.md). Standardmäßig aus (`OMP_MODULES_ENABLE=feed`).
// Die Zustellung an die Playout-Automation läuft nur auf dem Leader (deliver.go).
package feed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/feed"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/playout"
)

// Name des Moduls (auch für `OMP_MODULES_ENABLE`).
const Name = "feed"

// Module ist das Modul.
type Module struct {
	svc   *Services
	store *feed.Store
}

// New legt das Modul an; svc darf bis zum Start des Moduls befüllt werden.
func New(svc *Services) *Module { return &Module{svc: svc} }

func (*Module) Name() string { return Name }

// DefaultOff: ohne ausdrückliches Einschalten nimmt die Anlage nichts an.
func (*Module) DefaultOff() bool { return true }

type handlers struct {
	store    *feed.Store
	channels interface {
		GetChannel(id string) (playout.Channel, error)
	}
	actor func(*http.Request) string
	svc   *Services
	audit module.DomainAudit
}

func (m *Module) Mount(r module.Routes, d module.Deps) error {
	m.store = feed.NewStore(d.DB)
	h := &handlers{store: m.store, svc: m.svc, channels: playout.NewStore(d.DB), actor: d.Actor, audit: d.Audit}
	r.Handle("PUT /api/v1/playout/channels/{id}/feed/parts/{part}", module.Verb(authz.VerbOperate), h.put)
	r.Handle("DELETE /api/v1/playout/channels/{id}/feed/parts/{part}", module.Verb(authz.VerbOperate), h.delete)
	r.Handle("GET /api/v1/playout/channels/{id}/feed/parts", module.Verb(authz.VerbView), h.list)
	r.Handle("GET /api/v1/playout/channels/{id}/feed/parts/{part}", module.Verb(authz.VerbView), h.get)
	r.Handle("GET /api/v1/playout/channels/{id}/feed/blocks", module.Verb(authz.VerbView), h.blocks)
	r.Handle("PUT /api/v1/playout/channels/{id}/feed/blocks/{key}/replacement", module.Verb(authz.VerbOperate), h.replace(feed.TargetBlock, false))
	r.Handle("DELETE /api/v1/playout/channels/{id}/feed/blocks/{key}/replacement", module.Verb(authz.VerbOperate), h.replace(feed.TargetBlock, true))
	r.Handle("PUT /api/v1/playout/channels/{id}/feed/events/{key}/replacement", module.Verb(authz.VerbOperate), h.replace(feed.TargetEvent, false))
	r.Handle("DELETE /api/v1/playout/channels/{id}/feed/events/{key}/replacement", module.Verb(authz.VerbOperate), h.replace(feed.TargetEvent, true))
	r.Handle("PUT /api/v1/media/external/{mediaId}", module.Verb(authz.VerbOperate), h.putMedia)
	r.Handle("GET /api/v1/media/external/{mediaId}", module.Verb(authz.VerbView), h.getMedia)
	return nil
}

// Response einer Änderung.
type Response struct {
	Seq int64 `json:"seq"`
	// Delivery: "pending", solange die Playout-Automation den Stand noch nicht übernommen hat; "none" bei dryRun.
	Delivery  string `json:"delivery"`
	Unchanged bool   `json:"unchanged,omitempty"`
	DryRun    bool   `json:"dryRun,omitempty"`
}

// PartList: GET …/feed/parts.
type PartList struct {
	feed.State
	Delivery string          `json:"delivery"`
	Parts    []feed.PartInfo `json:"parts"`
}

func delivery(s feed.State) string {
	if s.Seq <= s.DeliveredSeq {
		return "applied"
	}
	return "pending"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code, message string, details []feed.Problem) {
	if details == nil {
		details = []feed.Problem{}
	}
	writeJSON(w, status, map[string]any{"error": message, "code": code, "details": details})
}

func failFor(w http.ResponseWriter, err error) {
	var invalid feed.Invalid
	switch {
	case errors.As(err, &invalid):
		fail(w, http.StatusUnprocessableEntity, "feed.invalid", err.Error(), invalid)
	case errors.Is(err, feed.ErrNotReplaceable):
		fail(w, http.StatusConflict, "feed.not-replaceable", "this block or event is not marked replaceable", nil)
	case errors.Is(err, feed.ErrLocked):
		fail(w, http.StatusConflict, "feed.locked", "too late: the replacement deadline has passed", nil)
	case errors.Is(err, feed.ErrUnverified):
		w.Header().Set("Retry-After", "5")
		fail(w, http.StatusServiceUnavailable, "feed.unverified", err.Error(), nil)
	case errors.Is(err, feed.ErrRevision):
		fail(w, http.StatusConflict, "feed.revision-conflict", err.Error(), nil)
	case errors.Is(err, feed.ErrNotFound), errors.Is(err, playout.ErrNotFound):
		fail(w, http.StatusNotFound, "feed.not-found", err.Error(), nil)
	default:
		w.Header().Set("Retry-After", "5")
		fail(w, http.StatusServiceUnavailable, "feed.unavailable", "request failed, retry shortly", nil)
	}
}

func (h *handlers) channel(w http.ResponseWriter, r *http.Request) (string, bool) {
	ch, err := h.channels.GetChannel(r.PathValue("id"))
	if err != nil {
		failFor(w, err)
		return "", false
	}
	return ch.ID, true
}

func (h *handlers) by(r *http.Request) string {
	if h.actor == nil {
		return ""
	}
	return h.actor(r)
}

func (h *handlers) log(r *http.Request, channel, action string, details map[string]any) {
	if h.audit != nil {
		h.audit.Log(h.by(r), "schedule_feed", channel, action, details)
	}
}

func (h *handlers) put(w http.ResponseWriter, r *http.Request) {
	channel, ok := h.channel(w, r)
	if !ok {
		return
	}
	var doc feed.Document
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, feed.MaxBytes)).Decode(&doc); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, http.StatusRequestEntityTooLarge, "feed.too-large", "at most 4 MiB", nil)
			return
		}
		fail(w, http.StatusBadRequest, "feed.bad-json", "invalid JSON body: "+err.Error(), nil)
		return
	}
	part, dry := r.PathValue("part"), r.URL.Query().Get("dryRun") == "true"
	res, err := h.store.Put(r.Context(), channel, part, doc, h.by(r), dry)
	if err != nil {
		failFor(w, err)
		return
	}
	out := Response{Seq: res.Seq, Delivery: delivery(res.State), Unchanged: res.Unchanged, DryRun: dry}
	if dry {
		out.Delivery = "none"
	}
	if dry || res.Unchanged {
		writeJSON(w, http.StatusOK, out)
		return
	}
	h.log(r, channel, "part-replaced", map[string]any{"part": part, "revision": doc.Revision, "events": len(doc.Events), "seq": res.Seq})
	writeJSON(w, http.StatusAccepted, out)
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	channel, ok := h.channel(w, r)
	if !ok {
		return
	}
	st, err := h.store.Delete(r.Context(), channel, r.PathValue("part"))
	if err != nil {
		failFor(w, err)
		return
	}
	h.log(r, channel, "part-withdrawn", map[string]any{"part": r.PathValue("part"), "seq": st.Seq})
	writeJSON(w, http.StatusAccepted, Response{Seq: st.Seq, Delivery: delivery(st)})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	channel, ok := h.channel(w, r)
	if !ok {
		return
	}
	parts, err := h.store.Parts(r.Context(), channel)
	if err != nil {
		failFor(w, err)
		return
	}
	st, err := h.store.State(r.Context(), channel)
	if err != nil {
		failFor(w, err)
		return
	}
	writeJSON(w, http.StatusOK, PartList{State: st, Delivery: delivery(st), Parts: parts})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	channel, ok := h.channel(w, r)
	if !ok {
		return
	}
	doc, err := h.store.Part(r.Context(), channel, r.PathValue("part"))
	if err != nil {
		failFor(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

// MediaResponse: Antwort auf PUT /api/v1/media/external/{mediaId}.
type MediaResponse struct {
	Unchanged bool `json:"unchanged,omitempty"`
	// Channels: Sendekanäle, deren Listen deshalb neu zugestellt werden.
	Channels []string `json:"channels"`
}

func (h *handlers) putMedia(w http.ResponseWriter, r *http.Request) {
	var m feed.Media
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&m); err != nil {
		fail(w, http.StatusBadRequest, "feed.bad-json", "invalid JSON body", nil)
		return
	}
	id := r.PathValue("mediaId")
	channels, unchanged, err := h.store.PutMedia(r.Context(), id, m, h.by(r))
	if err != nil {
		failFor(w, err)
		return
	}
	if !unchanged && h.audit != nil {
		h.audit.Log(h.by(r), "external_media", id, "updated", map[string]any{"channels": len(channels)})
	}
	writeJSON(w, http.StatusOK, MediaResponse{Unchanged: unchanged, Channels: channels})
}

func (h *handlers) getMedia(w http.ResponseWriter, r *http.Request) {
	m, err := h.store.OneMedia(r.Context(), r.PathValue("mediaId"))
	if err != nil {
		failFor(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// BlockList: Antwort auf GET …/feed/blocks.
type BlockList struct {
	Blocks []feed.BlockInfo `json:"blocks"`
}

func (h *handlers) blocks(w http.ResponseWriter, r *http.Request) {
	channel, ok := h.channel(w, r)
	if !ok {
		return
	}
	var from, to time.Time
	for name, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		if v := r.URL.Query().Get(name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				fail(w, http.StatusBadRequest, "feed.bad-time", name+": RFC 3339", nil)
				return
			}
			*dst = t
		}
	}
	blocks, err := h.store.Blocks(r.Context(), channel, from, to)
	if err != nil {
		failFor(w, err)
		return
	}
	writeJSON(w, http.StatusOK, BlockList{Blocks: blocks})
}

// replace tauscht (bzw. nimmt zurück) und liefert sofort zu, damit die Antwort sagt, ob die Automation noch konnte.
func (h *handlers) replace(kind string, revert bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		channel, ok := h.channel(w, r)
		if !ok {
			return
		}
		var repl *feed.Replacement
		if !revert {
			repl = &feed.Replacement{}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(repl); err != nil {
				fail(w, http.StatusBadRequest, "feed.bad-json", "invalid JSON body", nil)
				return
			}
		}
		target := feed.Target{Kind: kind, Key: r.PathValue("key")}
		before, err := h.store.DeliveredReplacement(r.Context(), channel, target)
		if err != nil {
			failFor(w, err)
			return
		}
		res, err := h.store.Replace(r.Context(), channel, target, repl, h.by(r), r.URL.Query().Get("dryRun") == "true", h.mediaCheck(channel))
		if err != nil {
			failFor(w, err)
			return
		}
		if res.DryRun || res.Unchanged {
			writeJSON(w, http.StatusOK, res)
			return
		}
		h.log(r, channel, "replacement", map[string]any{"target": kind, "key": target.Key, "replacementId": res.ReplacementID, "reverted": revert, "seq": res.Seq})
		locked, delivered := h.deliverNow(r.Context(), channel)
		block := res.BlockKey
		if block == "" {
			block = "ev:" + target.Key
		}
		switch {
		case slices.Contains(locked, block) || (!revert && h.store.Expired(r.Context(), channel, target)):
			if before != nil {
				if err := h.store.Restore(r.Context(), channel, target, before); err != nil {
					failFor(w, err)
					return
				}
			}
			fail(w, http.StatusConflict, "feed.locked", "the playout automation has already locked this block; nothing changed on air", nil)
		case revert:
			res.State = "default"
			writeJSON(w, http.StatusOK, res)
		default:
			if delivered {
				res.State = "armed"
			}
			writeJSON(w, http.StatusOK, res)
		}
	}
}

// deliverNow stellt sofort zu; scheitert es, holt der Leader es nach.
func (h *handlers) deliverNow(ctx context.Context, channel string) (locked []string, ok bool) {
	if h.svc == nil || h.svc.NodeCall == nil {
		return nil, false
	}
	ch, err := h.channels.GetChannel(channel)
	if err != nil {
		return nil, false
	}
	st, err := h.store.State(ctx, channel)
	if err != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dl := &deliverer{store: h.store, svc: h.svc}
	locked, err = dl.deliver(ctx, ch, st)
	return locked, err == nil
}

// mediaCheck fragt die Automation des Kanals, ob die Medien spielbar sind.
func (h *handlers) mediaCheck(channel string) feed.MediaCheck {
	if h.svc == nil || h.svc.NodeCall == nil {
		return nil
	}
	return func(ctx context.Context, list feed.ForeignList) ([]feed.Problem, error) {
		ch, err := h.channels.GetChannel(channel)
		if err != nil {
			return nil, err
		}
		body, err := json.Marshal(list)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		raw, code, err := h.svc.NodeCall(ctx, ch, http.MethodPost, "/feed/check", body)
		if err != nil {
			return nil, err
		}
		var answer struct {
			Items []struct {
				ExternalKey string `json:"externalKey"`
				OK          bool   `json:"ok"`
				Reason      string `json:"reason"`
			} `json:"items"`
		}
		if code != http.StatusOK || json.Unmarshal(raw, &answer) != nil {
			return nil, fmt.Errorf("playout automation answered HTTP %d", code)
		}
		var out []feed.Problem
		for _, it := range answer.Items {
			if !it.OK {
				out = append(out, feed.Problem{Path: it.ExternalKey, Code: "media-missing", Message: it.Reason})
			}
		}
		return out, nil
	}
}
