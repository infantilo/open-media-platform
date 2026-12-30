package federation

// Rückweg mit Mix-minus (AP10): Der Abnehmer schickt dem Anbieter Ton zurück — ausschließlich den N-1-Bus seines Tonmischers,
// und erst, wenn gemessen ist, dass das Partnersignal direkt auf dem herausgenommenen Kanal liegt. Wird das verletzt, wird die
// Rückleitung abgebaut. Verbindungsrichtung wie beim Programm: der Abnehmer wartet, der Anbieter ruft an.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
)

const (
	RoleReturnSend = "return-send" // beim Abnehmer
	RoleReturnRecv = "return-recv" // beim Anbieter
	returnSuffix   = "#return"

	// returnEvery: so oft (in Tally-Takten, etwa 2 s) wird das Mix-minus laufender Rückwege nachgemessen.
	returnEvery = 7
)

const schemaV7 = `
CREATE TABLE IF NOT EXISTS federation_returns (
	partner_id  TEXT NOT NULL REFERENCES federation_partners(id) ON DELETE CASCADE,
	booking_id  TEXT NOT NULL,
	workflow_id TEXT NOT NULL,
	output      TEXT NOT NULL,
	PRIMARY KEY (partner_id, booking_id)
);
`

// ReturnSource ist ein eigener Ausgang, der als N-1-Bus angegeben ist.
type ReturnSource struct {
	WorkflowID string `json:"workflowId"`
	Output     string `json:"output"`
	Label      string `json:"label"`
}

func (s *Store) returnChoice(ctx context.Context, partnerID, bookingID string) (SourceRef, bool, error) {
	var r SourceRef
	err := s.db.QueryRowContext(ctx, `SELECT workflow_id, output FROM federation_returns WHERE partner_id=$1 AND booking_id=$2`, partnerID, bookingID).Scan(&r.WorkflowID, &r.Output)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

// returnChoices: alle Wahlen, Schlüssel Partner/Buchung.
func (s *Store) returnChoices(ctx context.Context) (map[string]SourceRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT partner_id, booking_id, workflow_id, output FROM federation_returns`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]SourceRef{}
	for rows.Next() {
		var partner, booking string
		var r SourceRef
		if err := rows.Scan(&partner, &booking, &r.WorkflowID, &r.Output); err != nil {
			return nil, err
		}
		out[partner+"/"+booking] = r
	}
	return out, rows.Err()
}

// SetReturn wählt den Rückton einer eigenen Buchung; leere Angaben entfernen ihn.
func (p *Peering) SetReturn(ctx context.Context, partnerID, bookingID string, src SourceRef) error {
	own, err := p.st.Bookings(ctx, partnerID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(own, func(b OutBooking) bool { return b.ID == bookingID }) {
		return ErrNotFound
	}
	if src.WorkflowID == "" {
		_, err = p.st.db.ExecContext(ctx, `DELETE FROM federation_returns WHERE partner_id=$1 AND booking_id=$2`, partnerID, bookingID)
	} else {
		if p.wf == nil {
			return ErrDisabled
		}
		list, lerr := p.wf.ReturnSources(ctx)
		if lerr != nil {
			return lerr
		}
		if !slices.ContainsFunc(list, func(s ReturnSource) bool { return s.WorkflowID == src.WorkflowID && s.Output == src.Output }) {
			return errors.Join(ErrInput, errors.New("der Ausgang ist nicht als N-1-Bus eines Tonmischers angegeben"))
		}
		_, err = p.st.db.ExecContext(ctx, `INSERT INTO federation_returns (partner_id, booking_id, workflow_id, output) VALUES ($1,$2,$3,$4)
			ON CONFLICT (partner_id, booking_id) DO UPDATE SET workflow_id=$3, output=$4`, partnerID, bookingID, src.WorkflowID, src.Output)
	}
	if err == nil {
		p.Kick()
	}
	return err
}

func (p *Peering) dropLink(ctx context.Context, l link) error {
	if l.WorkflowID != "" {
		if err := p.wf.Remove(ctx, l.WorkflowID); err != nil {
			return err
		}
	}
	_ = removeFile(p.secretFile(l.PartnerID, l.BookingID))
	_, err := p.st.db.ExecContext(ctx, `DELETE FROM federation_links WHERE partner_id=$1 AND booking_id=$2`, l.PartnerID, l.BookingID)
	return err
}

// reconcileReturnSend führt die Rückleitung einer eigenen Buchung (Abnehmerseite).
func (p *Peering) reconcileReturnSend(ctx context.Context, v BookingView) error {
	key := v.ID + returnSuffix
	have, err := p.st.link(ctx, v.PartnerID, key)
	exists := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	src, chosen, err := p.st.returnChoice(ctx, v.PartnerID, v.ID)
	if err != nil {
		return err
	}
	if !chosen {
		if exists {
			p.Kick()
			return p.dropLink(ctx, have)
		}
		return nil
	}
	l, err := p.listenerLink(ctx, v.PartnerID, key, RoleReturnSend, v.To)
	if err != nil {
		return err
	}
	before := l
	all, err := p.st.links(ctx)
	if err != nil {
		return err
	}
	var programs []string
	for _, k := range sortedKeys(all) {
		if x := all[k]; x.PartnerID == v.PartnerID && x.Role == RoleReceiver && x.WorkflowID != "" {
			programs = append(programs, x.WorkflowID)
		}
	}
	if perr := p.wf.ProveReturn(ctx, src, programs); perr != nil {
		if l.WorkflowID != "" { // das Mix-minus galt und gilt nicht mehr: sofort trennen
			if err := p.wf.Remove(ctx, l.WorkflowID); err != nil {
				return err
			}
			l.WorkflowID, l.State = "", EndFault
		}
		l.Error = perr.Error()
	} else if l.WorkflowID == "" {
		id, err := p.wf.Create(ctx, LinkSpec{Name: "partner-" + tokenHash(v.PartnerID + "/" + key)[:8], Description: LinkDescription + v.PartnerID + "/" + key,
			Role: RoleReturnSend, SourceWorkflow: src.WorkflowID, SourceOutput: src.Output})
		if err != nil {
			l.State, l.Error = EndFault, "Workflow: "+err.Error()
		} else {
			l.WorkflowID, l.State, l.Error = id, EndReady, ""
		}
	} else {
		l.State, l.Error = p.wf.State(ctx, l.WorkflowID), ""
	}
	if l != before {
		if err := p.st.putLink(ctx, l); err != nil {
			return err
		}
		p.Kick()
	}
	return nil
}

// reconcileReturnRecv führt den ankommenden Rückton (Anbieterseite); die Zeile entsteht durch die Angaben des Abnehmers.
func (p *Peering) reconcileReturnRecv(ctx context.Context, v BookingView) error {
	key := v.ID + returnSuffix
	l, err := p.st.link(ctx, v.PartnerID, key)
	if errors.Is(err, ErrNotFound) || (err == nil && l.URI == "") {
		return nil
	} else if err != nil {
		return err
	}
	before := l
	if l.WorkflowID == "" && l.State != EndFault {
		id, err := p.wf.Create(ctx, LinkSpec{Name: "partner-" + tokenHash(v.PartnerID + "/" + key)[:8], Description: LinkDescription + v.PartnerID + "/" + key, Role: RoleReturnRecv})
		if err != nil {
			l.State, l.Error = EndFault, "Workflow: "+err.Error()
		} else {
			l.WorkflowID, l.State, l.Error = id, EndReady, ""
		}
	} else if l.WorkflowID != "" {
		l.State = p.wf.State(ctx, l.WorkflowID)
	}
	if l != before {
		if err := p.st.putLink(ctx, l); err != nil {
			return err
		}
		p.Kick()
	}
	return nil
}

// checkReturns misst laufende Rückwege nach; true = einer gilt nicht mehr und wird jetzt abgeglichen.
func (p *Peering) checkReturns(ctx context.Context) bool {
	if p.wf == nil {
		return false
	}
	all, err := p.st.links(ctx)
	if err != nil {
		return false
	}
	for _, l := range all {
		if l.Role != RoleReturnSend || l.WorkflowID == "" {
			continue
		}
		src, ok, err := p.st.returnChoice(ctx, l.PartnerID, strings.TrimSuffix(l.BookingID, returnSuffix))
		if err != nil {
			continue
		}
		var programs []string
		for _, x := range all {
			if x.PartnerID == l.PartnerID && x.Role == RoleReceiver && x.WorkflowID != "" {
				programs = append(programs, x.WorkflowID)
			}
		}
		if !ok || p.wf.ProveReturn(ctx, src, programs) != nil {
			slog.Warn("federation: Rückton gilt nicht mehr", "booking", l.BookingID)
			return true
		}
	}
	return false
}

func (a *api) returnSources(w http.ResponseWriter, r *http.Request) {
	p, err := a.running(r.Context())
	if errors.Is(err, ErrDisabled) {
		reply(w, http.StatusOK, []ReturnSource{})
		return
	}
	var list []ReturnSource
	if err == nil && p.wf != nil {
		list, err = p.wf.ReturnSources(r.Context())
	}
	if err != nil {
		fail(w, err)
		return
	}
	if list == nil {
		list = []ReturnSource{}
	}
	reply(w, http.StatusOK, list)
}

func (a *api) setReturn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkflowID string `json:"workflowId"`
		Output     string `json:"output"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		fail(w, errors.Join(ErrInput, err))
		return
	}
	p, err := a.running(r.Context())
	if err == nil {
		err = p.SetReturn(r.Context(), r.PathValue("partner"), r.PathValue("id"), SourceRef{in.WorkflowID, in.Output})
	}
	if err != nil {
		fail(w, err)
		return
	}
	a.log(r, r.PathValue("partner"), "booking.return", map[string]any{"booking": r.PathValue("id"), "workflow": in.WorkflowID, "output": in.Output})
	w.WriteHeader(http.StatusNoContent)
}
