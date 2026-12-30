package federation

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

func (a *api) bookings(w http.ResponseWriter, r *http.Request) {
	list, err := a.st.BookingViews(r.Context(), time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, http.StatusOK, list)
}

// book legt einen Wunsch bei einem Partner an.
func (a *api) book(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PartnerID string    `json:"partnerId"`
		OfferIDs  []string  `json:"offerIds"`
		From      time.Time `json:"from"`
		To        time.Time `json:"to"`
		Purpose   string    `json:"purpose"`
	}
	if !body(w, r, &in) {
		return
	}
	pa, err := a.st.Partner(r.Context(), in.PartnerID)
	if err != nil {
		fail(w, err)
		return
	}
	st, err := a.st.PeerState(r.Context(), pa.ID)
	if err != nil {
		fail(w, err)
		return
	}
	switch {
	case !pa.Active() || st.Doc == nil || st.Verdict != VerdictOK:
		fail(w, fmt.Errorf("%w: der Partner ist nicht bereit", ErrConflict))
		return
	case !slices.Contains(st.Doc.Site.Capabilities, "book"):
		fail(w, fmt.Errorf("%w: der Partner erlaubt uns das Buchen nicht", ErrConflict))
		return
	case !in.To.After(in.From) || !in.To.After(time.Now()) || in.To.Sub(in.From) > maxBookingSpan || len(in.OfferIDs) == 0 || len(in.OfferIDs) > 16:
		fail(w, fmt.Errorf("%w: Zeitraum oder Auswahl", ErrInput))
		return
	}
	for _, id := range in.OfferIDs {
		if !slices.ContainsFunc(st.Doc.Offers, func(o Offer) bool { return o.ID == id }) {
			fail(w, fmt.Errorf("%w: unbekanntes Angebot", ErrInput))
			return
		}
	}
	b := Booking{ID: newID(), OfferIDs: in.OfferIDs, From: in.From, To: in.To, Purpose: cleanText(in.Purpose, 200), Transport: "srt"}
	if err := a.st.CreateBooking(r.Context(), pa.ID, b); err != nil {
		fail(w, err)
		return
	}
	a.log(r, b.ID, "booking.request", map[string]any{"partner": pa.Name, "from": b.From, "to": b.To})
	a.kick(r)
	reply(w, http.StatusCreated, map[string]string{"id": b.ID})
}

func (a *api) cancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := a.st.CancelBooking(r.Context(), r.PathValue("partner"), id); err != nil {
		fail(w, err)
		return
	}
	a.log(r, id, "booking.cancel", nil)
	a.kick(r)
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) decide(w http.ResponseWriter, r *http.Request) {
	var in Decision
	if !body(w, r, &in) {
		return
	}
	pa, err := a.st.Partner(r.Context(), r.PathValue("partner"))
	if err != nil {
		fail(w, err)
		return
	}
	st, err := a.st.PeerState(r.Context(), pa.ID)
	if err != nil {
		fail(w, err)
		return
	}
	id := r.PathValue("id")
	var request *Booking
	if st.Doc != nil {
		for i := range st.Doc.Bookings {
			if st.Doc.Bookings[i].ID == id {
				request = &st.Doc.Bookings[i]
			}
		}
	}
	if request == nil {
		fail(w, ErrNotFound)
		return
	}
	if err := a.st.Decide(r.Context(), pa, *request, in, module.Actor(r), time.Now()); err != nil {
		fail(w, err)
		return
	}
	a.log(r, id, "booking.decide", map[string]any{"partner": pa.Name, "accepted": in.Accepted})
	a.kick(r)
	w.WriteHeader(http.StatusNoContent)
}

// received hält fest, was der Partner neu wünscht oder entschieden hat, und sagt bei Angeboten ohne Rückfrage sofort zu.
func (p *Peering) received(ctx context.Context, pa Partner, before, after *Document) {
	old := map[string]bool{}
	decided := map[string]bool{}
	if before != nil {
		for _, b := range before.Bookings {
			old[fmt.Sprint(b.ID, b.Cancelled)] = true
		}
		for _, d := range before.Decisions {
			decided[fmt.Sprint(d.BookingID, d.Accepted)] = true
		}
	}
	log := func(id, action string) {
		if p.audit != nil {
			p.audit.Log("partner:"+pa.Name, "federation", id, action, map[string]any{"partner": pa.Name, "reportedByPartner": true})
		}
	}
	for _, b := range after.Bookings {
		if old[fmt.Sprint(b.ID, b.Cancelled)] {
			continue
		}
		if b.Cancelled {
			log(b.ID, "booking.partner-cancel")
			continue
		}
		log(b.ID, "booking.partner-request")
		if p.autoApproved(ctx, pa, b) {
			if err := p.st.Decide(ctx, pa, b, Decision{Accepted: true}, "auto", p.now()); err != nil {
				slog.Warn("federation: Zusage ohne Rückfrage nicht möglich", "booking", b.ID, "error", err)
				continue
			}
			log(b.ID, "booking.auto-accept")
			p.Kick()
		}
	}
	for _, d := range after.Decisions {
		if !decided[fmt.Sprint(d.BookingID, d.Accepted)] {
			log(d.BookingID, "booking.partner-decision")
		}
	}
}

// autoApproved: nur wenn **alle** gewünschten Angebote „ohne Rückfrage“ erlauben (Vorgabe: nein).
func (p *Peering) autoApproved(ctx context.Context, pa Partner, b Booking) bool {
	offers, err := p.st.Offers(ctx)
	if err != nil || len(b.OfferIDs) == 0 {
		return false
	}
	for _, id := range b.OfferIDs {
		if !slices.ContainsFunc(offers, func(o LocalOffer) bool { return o.ID == id && o.AutoApprove }) {
			return false
		}
	}
	return true
}
