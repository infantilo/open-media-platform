package mcr

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/ref"
)

type fakeSvc struct {
	roles map[string]bool // gemeldete Rollen (nil = Dienst kennt HasRole nicht)
	calls []string
	body  string
	last  any
}

func (f *fakeSvc) CallRole(_ context.Context, _, role string, _ []string, body any, _ string) (int, []byte, error) {
	f.calls = append(f.calls, role)
	f.last = body
	return 200, []byte(f.body), nil
}

type fakeSvcRoles struct{ *fakeSvc }

func (f fakeSvcRoles) HasRole(_, role string) bool { return f.roles[role] }

func demandWire() wireLinks {
	return wireLinks{Name: "E", Channels: []wireChannel{{Key: "a", Name: "E Produktion", Program: true, Output: true,
		Members: []wireMember{{Users: []string{"anna"}, Groups: []string{"regie"}, Parties: []ref.Ref{"7"}, Talk: true, Listen: true}}}}}
}

func TestSetLinksFaelltAufVersion1ZurueckOhneProfil(t *testing.T) {
	f := &fakeSvc{body: `{"channels":[]}`}
	if _, _, err := setLinks(context.Background(), f, Event{ID: "e1"}, demandWire()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.calls, ",") != "event.links.set" {
		t.Fatal(f.calls)
	}
	g := fakeSvcRoles{&fakeSvc{roles: map[string]bool{"event.demand.put": false}, body: `{}`}}
	_, _, _ = setLinks(context.Background(), g, Event{ID: "e1"}, demandWire())
	if strings.Join(g.calls, ",") != "event.links.set" {
		t.Fatal("ohne Profilrolle muss Version 1 laufen:", g.calls)
	}
}

func TestSetLinksNutztBedarfUndBildetAntwortAufVersion1Ab(t *testing.T) {
	f := fakeSvcRoles{&fakeSvc{roles: map[string]bool{"event.demand.put": true, "event.demand.delete": true},
		body: `{"state":"partial","groups":[{"key":"a","state":"partial","program_in":{"port":2},"members":[{"ref":"station:x","state":"rejected","reason":"unknown_station"}]}],"warnings":["w"]}`}}
	code, body, err := setLinks(context.Background(), f, Event{ID: "e1", Name: "E"}, demandWire())
	if err != nil || code != 200 || strings.Join(f.calls, ",") != "event.demand.put" {
		t.Fatal(err, code, f.calls)
	}
	d := f.last.(demandDoc)
	if d.Profile != "intercom/event-links@2" || d.LeaseS != demandLeaseS || len(d.Groups) != 1 || !d.Groups[0].ProgramIn.Want || !d.Groups[0].MixOut.Want {
		t.Fatalf("%+v", d)
	}
	refs := []string{}
	for _, m := range d.Groups[0].Members {
		refs = append(refs, m.Ref)
	}
	if strings.Join(refs, ",") != "user:anna,group:regie,station:7" {
		t.Fatal(refs)
	}
	var r wireReply
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Channels) != 1 || r.Channels[0].Key != "a" || r.Channels[0].RetIn != 2 || r.Channels[0].MixOut != 0 {
		t.Fatalf("%+v", r.Channels)
	}
	if len(r.Warnings) != 2 || !strings.Contains(r.Warnings[1], "station:x") {
		t.Fatal(r.Warnings)
	}
	if _, _, err := deleteLinks(context.Background(), f, "e1"); err != nil || f.calls[len(f.calls)-1] != "event.demand.delete" {
		t.Fatal(f.calls)
	}
}
