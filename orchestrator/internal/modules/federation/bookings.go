package federation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Gespeichert wird nur, was dieser Anlage gehört: eigene Buchungswünsche und eigene Entscheidungen. Die Wünsche des Partners und
// seine Entscheidungen stehen in seinem Dokument.

var ErrConflict = errors.New("federation: nicht möglich")

const (
	maxBookingSpan = 31 * 24 * time.Hour
	bookingKeep    = 7 * 24 * time.Hour // so lange bleibt Beendetes im Dokument
)

// OutBooking: eigene Buchung bei einem Partner.
type OutBooking struct {
	Booking
	PartnerID string
}

func (s *Store) CreateBooking(ctx context.Context, partnerID string, b Booking) error {
	ids, _ := json.Marshal(b.OfferIDs)
	_, err := s.db.ExecContext(ctx, `INSERT INTO federation_bookings (id, partner_id, offer_ids, starts, ends, purpose, transport) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		b.ID, partnerID, ids, b.From.UTC(), b.To.UTC(), b.Purpose, b.Transport)
	return err
}

// Bookings: eigene Buchungen, `partnerID` leer = alle.
func (s *Store) Bookings(ctx context.Context, partnerID string) ([]OutBooking, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, partner_id, offer_ids, starts, ends, purpose, transport, cancelled FROM federation_bookings WHERE ($1='' OR partner_id=$1) ORDER BY starts, id`, partnerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OutBooking{}
	for rows.Next() {
		var b OutBooking
		var ids []byte
		if err := rows.Scan(&b.ID, &b.PartnerID, &ids, &b.From, &b.To, &b.Purpose, &b.Transport, &b.Cancelled); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(ids, &b.OfferIDs)
		b.From, b.To = b.From.UTC(), b.To.UTC()
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) CancelBooking(ctx context.Context, partnerID, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE federation_bookings SET cancelled=TRUE WHERE id=$1 AND partner_id=$2`, id, partnerID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

// Decisions: eigene Entscheidungen über Wünsche dieses Partners, nach Buchungskennung.
func (s *Store) Decisions(ctx context.Context, partnerID string) (map[string]Decision, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT booking_id, accepted, reason, conditions FROM federation_decisions WHERE partner_id=$1`, partnerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Decision{}
	for rows.Next() {
		var d Decision
		if err := rows.Scan(&d.BookingID, &d.Accepted, &d.Reason, &d.Conditions); err != nil {
			return nil, err
		}
		out[d.BookingID] = d
	}
	return out, rows.Err()
}

// Decide sagt zu oder ab. Die Zusage prüft Stufe, Freigabe, Zeitraum und Höchstzahl in einer Transaktion unter Sperre, damit
// zwei gleichzeitige Zusagen die Grenze nicht überschreiten. `request` ist der Wunsch aus dem Dokument des Partners.
func (s *Store) Decide(ctx context.Context, pa Partner, request Booking, d Decision, by string, now time.Time) error {
	d.Reason, d.Conditions = cleanText(d.Reason, 300), cleanText(d.Conditions, 300)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('federation_decide'))`); err != nil {
		return err
	}
	if d.Accepted {
		if err := checkAccept(ctx, tx, pa, request, now); err != nil {
			return err
		}
	}
	ids, _ := json.Marshal(request.OfferIDs)
	if _, err := tx.ExecContext(ctx, `INSERT INTO federation_decisions (partner_id, booking_id, accepted, reason, conditions, offer_ids, starts, ends, decided_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (partner_id, booking_id) DO UPDATE SET accepted=$3, reason=$4, conditions=$5, offer_ids=$6, starts=$7, ends=$8, decided_by=$9, decided_at=now()`,
		pa.ID, request.ID, d.Accepted, d.Reason, d.Conditions, ids, request.From.UTC(), request.To.UTC(), by); err != nil {
		return err
	}
	return tx.Commit()
}

func checkAccept(ctx context.Context, tx *sql.Tx, pa Partner, b Booking, now time.Time) error {
	no := func(why string) error { return fmt.Errorf("%w: %s", ErrConflict, why) }
	switch {
	case !pa.Active():
		return no("die Kopplung ist nicht aktiv")
	case pa.Level != LevelBook:
		return no("der Partner darf nur sehen, nicht buchen")
	case b.Cancelled:
		return no("die Anfrage ist zurückgezogen")
	case !b.To.After(b.From) || !b.To.After(now) || b.To.Sub(b.From) > maxBookingSpan:
		return no("Zeitraum")
	case b.Transport != "srt":
		return no("nur SRT wird unterstützt")
	case len(b.OfferIDs) != 1:
		return no("je Buchung genau ein Angebot")
	}
	for _, id := range b.OfferIDs {
		var partners []byte
		var from, to sql.NullTime
		var max int
		err := tx.QueryRowContext(ctx, `SELECT partners, valid_from, valid_to, max_bookings FROM federation_offers WHERE id=$1`, id).Scan(&partners, &from, &to, &max)
		if errors.Is(err, sql.ErrNoRows) {
			return no("das Angebot gibt es nicht mehr")
		}
		if err != nil {
			return err
		}
		var visible []string
		_ = json.Unmarshal(partners, &visible)
		if !slices.Contains(visible, pa.ID) {
			return no("das Angebot ist für diesen Partner nicht freigegeben")
		}
		if (from.Valid && b.From.Before(from.Time)) || (to.Valid && b.To.After(to.Time)) {
			return no("außerhalb des Angebotszeitraums")
		}
		var used int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM federation_decisions WHERE accepted AND offer_ids ? $1 AND starts < $3 AND ends > $2 AND NOT (partner_id=$4 AND booking_id=$5)`,
			id, b.From.UTC(), b.To.UTC(), pa.ID, b.ID).Scan(&used); err != nil {
			return err
		}
		if used >= max {
			return no("Höchstzahl gleichzeitiger Buchungen erreicht")
		}
	}
	return nil
}

// BookingView ist eine Buchung mit berechnetem Zustand.
type BookingView struct {
	ID        string    `json:"id"`
	PartnerID string    `json:"partnerId"`
	Partner   string    `json:"partner"`
	Direction string    `json:"direction"` // out = wir buchen | in = der Partner bucht bei uns
	Offers    []string  `json:"offers"`    // Anzeigenamen
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
	Purpose   string    `json:"purpose,omitempty"`
	State     State     `json:"state"`
	Diverged  bool      `json:"diverged,omitempty"`
	Overrun   bool      `json:"overrun,omitempty"`
	Accepted  bool      `json:"accepted,omitempty"`
	// Tally: "on" | "off" | "unknown" (der Partner schweigt), leer ohne Empfangsende.
	Tally string `json:"tally,omitempty"`
	// Rückton: eigenes Ende. Return ist gewählt (nur Abnehmer), ReturnState/ReturnError der Stand der Leitung.
	Return      *SourceRef `json:"return,omitempty"`
	ReturnState string     `json:"returnState,omitempty"`
	ReturnError string     `json:"returnError,omitempty"`
	LinkError   string     `json:"linkError,omitempty"` // eigenes Ende der Strecke
	Reason      string     `json:"reason,omitempty"`
	Conditions  string     `json:"conditions,omitempty"`
}

// BookingViews führt beide Seiten zusammen.
func (s *Store) BookingViews(ctx context.Context, now time.Time) ([]BookingView, error) {
	partners, err := s.Partners(ctx)
	if err != nil {
		return nil, err
	}
	local, err := s.Offers(ctx)
	if err != nil {
		return nil, err
	}
	own, err := s.links(ctx)
	if err != nil {
		return nil, err
	}
	returns, err := s.returnChoices(ctx)
	if err != nil {
		return nil, err
	}
	out := []BookingView{}
	for _, pa := range partners {
		st, err := s.PeerState(ctx, pa.ID)
		if err != nil {
			return nil, err
		}
		var doc Document
		if st.Doc != nil {
			doc = *st.Doc
		}
		view := func(dir string, b Booking, d *Decision, names map[string]string) BookingView {
			v := BookingView{ID: b.ID, PartnerID: pa.ID, Partner: pa.Name, Direction: dir, Offers: []string{}, From: b.From, To: b.To, Purpose: b.Purpose}
			for _, id := range b.OfferIDs {
				if n := names[id]; n != "" {
					v.Offers = append(v.Offers, n)
				}
			}
			// Die Enden: das eigene aus der Datenbank, das andere aus dem Dokument des Partners.
			ends := map[string]*LinkEnd{}
			for i := range doc.Links {
				if l := &doc.Links[i]; l.BookingID == b.ID {
					ends[l.Role] = l
				}
			}
			if l, ok := own[pa.ID+"/"+b.ID]; ok {
				ends[l.Role] = &LinkEnd{BookingID: b.ID, Role: l.Role, State: l.State, OnAir: l.OnAir}
				v.LinkError = l.Error
			}
			v.Accepted = d != nil && d.Accepted
			if l, ok := own[pa.ID+"/"+b.ID+returnSuffix]; ok {
				v.ReturnState, v.ReturnError = l.State, l.Error
			}
			if src, ok := returns[pa.ID+"/"+b.ID]; ok {
				v.Return = &src
			}
			if rx := ends[RoleReceiver]; rx != nil {
				v.Tally = "off"
				if rx.OnAir {
					v.Tally = "on"
				}
				// Das eigene Ende ist immer aktuell; das fremde nur, solange der Partner sich meldet.
				if l, mine := own[pa.ID+"/"+b.ID]; (!mine || l.Role != RoleReceiver) && (pa.LastContact == nil || now.Sub(*pa.LastContact) > tallyStale) {
					v.Tally = "unknown"
				}
			}
			r := Compute(b, d, ends[RoleSender], ends[RoleReceiver], now)
			v.State, v.Diverged, v.Overrun = r.State, r.Diverged, r.Overrun
			if d != nil {
				v.Reason, v.Conditions = d.Reason, d.Conditions
			}
			return v
		}
		mine, err := s.Bookings(ctx, pa.ID)
		if err != nil {
			return nil, err
		}
		theirNames := map[string]string{}
		for _, o := range doc.Offers {
			theirNames[o.ID] = o.Name
		}
		for _, b := range mine {
			var d *Decision
			for i := range doc.Decisions {
				if doc.Decisions[i].BookingID == b.ID {
					d = &doc.Decisions[i]
				}
			}
			out = append(out, view("out", b.Booking, d, theirNames))
		}
		decided, err := s.Decisions(ctx, pa.ID)
		if err != nil {
			return nil, err
		}
		ourNames := map[string]string{}
		for _, o := range local {
			ourNames[o.ID] = o.Name
		}
		for _, b := range doc.Bookings {
			var d *Decision
			if x, ok := decided[b.ID]; ok {
				d = &x
			}
			out = append(out, view("in", b, d, ourNames))
		}
	}
	slices.SortStableFunc(out, func(a, b BookingView) int { return a.From.Compare(b.From) })
	return out, nil
}
