package federation

// Tally beim Anbieter (AP10): Meldet ein Partner, dass er unser Signal auf Sendung hat, leuchten die Quellen des gebuchten
// Ausgangs. Geschaltet wird nur für eine laufende eigene Sende-Strecke und nur, solange der Partner sich meldet.

import (
	"context"
	"slices"
)

// SourceRef ist ein angebotener Ausgang.
type SourceRef struct {
	WorkflowID string `json:"workflowId"`
	Output     string `json:"output"`
}

// Lamps schaltet die Tally-Leuchten; `on` ist der vollständige Stand je Geber (fehlende Geber sind aus).
type Lamps func(ctx context.Context, on map[string][]SourceRef)

// LampState: welche Ausgänge ein Partner gerade auf Sendung hat.
func (p *Peering) LampState(ctx context.Context) (map[string][]SourceRef, error) {
	all, err := p.st.links(ctx)
	if err != nil {
		return nil, err
	}
	var offers []LocalOffer
	out := map[string][]SourceRef{}
	for _, key := range sortedKeys(all) {
		l := all[key]
		if l.Role != RoleSender || l.WorkflowID == "" {
			continue
		}
		pa, err := p.st.Partner(ctx, l.PartnerID)
		if err != nil || !pa.Active() || pa.LastContact == nil || p.now().Sub(*pa.LastContact) > tallyStale {
			continue
		}
		st, err := p.st.PeerState(ctx, l.PartnerID)
		if err != nil || st.Doc == nil {
			continue
		}
		if !slices.ContainsFunc(st.Doc.Links, func(e LinkEnd) bool { return e.BookingID == l.BookingID && e.Role == RoleReceiver && e.OnAir }) {
			continue
		}
		if offers == nil {
			if offers, err = p.st.Offers(ctx); err != nil {
				return nil, err
			}
		}
		for _, b := range st.Doc.Bookings {
			for _, o := range offers {
				if b.ID == l.BookingID && len(b.OfferIDs) > 0 && o.ID == b.OfferIDs[0] {
					giver := "federation-" + l.PartnerID
					out[giver] = append(out[giver], SourceRef{o.WorkflowID, o.Output})
				}
			}
		}
	}
	return out, nil
}

func (p *Peering) switchLamps(ctx context.Context) {
	if p.lamps == nil {
		return
	}
	if on, err := p.LampState(ctx); err == nil {
		p.lamps(ctx, on)
	}
}
