package federation

// Alarme der Föderation (AP9): Partner nicht erreichbar, Strecke gestört, Anfrage wartet. Jeder Zustand meldet sich genau einmal
// und entwarnt. Gemerkt wird im Speicher: nach einem Leaderwechsel kann eine noch bestehende Störung erneut gemeldet werden.

import (
	"context"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
)

const (
	KindUnreachable = "federation-partner-unreachable"
	KindLinkFault   = "federation-link-fault"
	KindRequest     = "federation-booking-request"
	KindRecovered   = "federation-recovered"

	unreachableAfter = 2 * time.Minute
)

// Alerter nimmt die Alarme entgegen (main: alertsink.Sink.Send).
type Alerter func(alertsink.Alert)

func registerAlarmKinds() {
	for _, k := range []alertsink.KindInfo{
		{Kind: KindUnreachable, Severity: alertsink.SevWarning, Group: "federation", Label: "Partner nicht erreichbar", LabelEN: "Partner unreachable"},
		{Kind: KindLinkFault, Severity: alertsink.SevCritical, Group: "federation", Label: "Partner-Strecke gestört", LabelEN: "Partner link fault"},
		{Kind: KindRequest, Severity: alertsink.SevInfo, Group: "federation", Label: "Buchungsanfrage wartet auf Zustimmung", LabelEN: "Booking request awaits approval"},
		{Kind: KindRecovered, Severity: alertsink.SevInfo, Group: "federation", Label: "Föderation: Entwarnung", LabelEN: "Federation: recovered"},
	} {
		alertsink.RegisterKind(k)
	}
}

// Watch prüft den Stand und meldet Änderungen.
func (p *Peering) Watch(ctx context.Context) {
	if p.alert == nil {
		return
	}
	now := p.now()
	partners, err := p.st.Partners(ctx)
	if err != nil {
		return // ohne Datenbank weder Alarm noch Entwarnung
	}
	views, err := p.st.BookingViews(ctx, now)
	if err != nil {
		return
	}
	type state struct{ kind, subject, name, message string }
	current := map[string]state{}
	for _, pa := range partners {
		if pa.Active() && pa.LastContact != nil && now.Sub(*pa.LastContact) > unreachableAfter {
			current[KindUnreachable+"|"+pa.ID] = state{KindUnreachable, pa.ID, pa.Name, "Partner „" + pa.Name + "“ ist nicht erreichbar."}
		}
	}
	for _, v := range views {
		key := v.PartnerID + "/" + v.ID
		if v.LinkError != "" || v.State == StateDisturbed {
			msg := "Strecke zu „" + v.Partner + "“ gestört."
			if v.LinkError != "" {
				msg += " " + v.LinkError
			}
			current[KindLinkFault+"|"+key] = state{KindLinkFault, key, v.Partner, msg}
		}
		if v.ReturnState == EndFault {
			current[KindLinkFault+"|"+key+returnSuffix] = state{KindLinkFault, key, v.Partner, "Rückton zu „" + v.Partner + "“ getrennt. " + v.ReturnError}
		}
		if v.Direction == "in" && v.State == StateRequested && now.Before(v.To) {
			current[KindRequest+"|"+key] = state{KindRequest, key, v.Partner, "„" + v.Partner + "“ fragt eine Buchung an."}
		}
	}
	for k, s := range current {
		if _, known := p.raised[k]; !known {
			p.alert(alertsink.Alert{Kind: s.kind, Subject: s.subject, Name: s.name, Message: s.message, Time: now})
		}
	}
	for k, name := range p.raised {
		if _, still := current[k]; still {
			continue
		}
		kind, subject := split(k)
		switch kind {
		case KindUnreachable:
			p.alert(alertsink.Alert{Kind: KindRecovered, Subject: subject, Name: name, Message: "Partner „" + name + "“ ist wieder erreichbar oder getrennt.", Time: now})
		case KindLinkFault:
			p.alert(alertsink.Alert{Kind: KindRecovered, Subject: subject, Name: name, Message: "Strecke zu „" + name + "“ ist nicht mehr gestört.", Time: now})
		}
	}
	p.raised = map[string]string{}
	for k, s := range current {
		p.raised[k] = s.name
	}
}

func split(k string) (string, string) {
	for i := range k {
		if k[i] == '|' {
			return k[:i], k[i+1:]
		}
	}
	return k, ""
}
