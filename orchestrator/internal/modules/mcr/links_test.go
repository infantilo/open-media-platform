package mcr

import (
	"context"
	"encoding/json"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ref"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

func linkEvent(state string) Event {
	return Event{ID: "e1", Name: "Finale", State: state, Owner: "olga", Lines: []Line{{ID: "l1", Name: "Stadion"}},
		Members: []Member{{SubjectType: "user", Subject: "tina", Role: RoleEngineer}, {SubjectType: "group", Subject: "ton", Role: RoleEngineer}},
		IntercomLinks: json.RawMessage(`{"links":[
			{"id":"a","channel":{"type":"event","name":"Produktion"},"members":[{"type":"role","role":"lead"},{"type":"role","role":"engineer","mode":"listen"},{"type":"sender"}]},
			{"id":"b","channel":{"type":"existing","channelId":3},"members":[{"type":"party","partyId":7,"mode":"talk"}]},
			{"id":"c","channel":{"type":"line","lineId":"l1","lineAudio":true},"members":[]}]}`)}
}

func TestResolveLinks(t *testing.T) {
	e := linkEvent(StateTesting)
	if err := ValidateLinks(e.IntercomLinks, e.Lines); err != nil {
		t.Fatal(err)
	}
	set, _ := ParseLinks(e.IntercomLinks)
	out, warns := ResolveLinks(e, set, func(string) []ref.Ref { return []ref.Ref{"9"} })
	want := []wireChannel{
		{Key: "a", Name: "Finale Produktion", Members: []wireMember{
			{Users: []string{"olga"}, Talk: true, Listen: true},
			{Users: []string{"tina"}, Groups: []string{"ton"}, Listen: true},
			{Parties: []ref.Ref{"9"}, Talk: true, Listen: true}}},
		{Key: "b", Existing: "3", Members: []wireMember{{Parties: []ref.Ref{"7"}, Talk: true}}},
		{Key: "c", Name: "Finale Stadion", Program: true, Members: []wireMember{}},
	}
	if len(warns) != 0 || !reflect.DeepEqual(out.Channels, want) {
		t.Fatalf("%v %+v", warns, out.Channels)
	}
}

func TestValidateAndRemapLinks(t *testing.T) {
	lines := []Line{{ID: "l1"}}
	for _, bad := range []string{
		`{"links":[{"id":"a","channel":{"type":"line","lineId":"x"}}]}`,
		`{"links":[{"id":"a","channel":{"type":"event"}}]}`,
		`{"links":[{"id":"a","channel":{"type":"existing","channelId":1},"members":[{"type":"role","role":"chef"}]}]}`,
		`{"links":[{"id":"a","channel":{"type":"existing","channelId":1}},{"id":"a","channel":{"type":"existing","channelId":1}}]}`,
	} {
		if ValidateLinks(json.RawMessage(bad), lines) == nil {
			t.Error("angenommen:", bad)
		}
	}
	got := remapLinks(json.RawMessage(`{"links":[{"id":"a","channel":{"type":"line","lineId":"alt"},"members":[]}]}`), map[string]string{"alt": "neu"})
	if !strings.Contains(string(got), `"lineId":"neu"`) {
		t.Fatal(string(got))
	}
}

func TestLinksActive(t *testing.T) {
	start := time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)
	e := Event{State: StatePlanned, PlannedStart: &start}
	set := LinkSet{LeadMinutes: 15}
	if linksActive(e, set, start.Add(-16*time.Minute)) || !linksActive(e, set, start.Add(-10*time.Minute)) || linksActive(e, LinkSet{}, start) {
		t.Fatal("Vorlauf")
	}
	e.State = StateDone
	if linksActive(e, set, start) {
		t.Fatal("beendet")
	}
}

func TestSyncLinksSetsRepeatsAndDrops(t *testing.T) {
	ic := &fakeIC{}
	rt := &Runtime{Intercom: &Intercom{Svc: ic}}
	now := time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)
	e := linkEvent(StateTesting)
	sync := func(ev Event, at time.Time) { rt.SyncLinks(context.Background(), &Service{}, []Event{ev}, at) }
	sets := func() int {
		return len(slices.DeleteFunc(slices.Clone(ic.calls), func(c string) bool { return !strings.Contains(c, "links.set") }))
	}
	sync(e, now)
	sync(e, now.Add(time.Second))
	if sets() != 1 {
		t.Fatal("unverändert nicht wiederholen:", ic.calls)
	}
	e.Members = nil // Mitgliederwechsel
	sync(e, now.Add(2*time.Second))
	sync(e, now.Add(2*time.Second+linkRefresh))
	if sets() != 3 {
		t.Fatal("Änderung und Auffrischung:", ic.calls)
	}
	ic.fail = true
	e.State = StateDone
	sync(e, now.Add(time.Minute))
	ic.fail = false
	sync(e, now.Add(time.Minute+time.Second))
	sync(e, now.Add(time.Minute+2*time.Second))
	n := len(slices.DeleteFunc(slices.Clone(ic.calls), func(c string) bool { return !strings.Contains(c, "links.delete") }))
	if n != 2 || len(rt.links) != 0 {
		t.Fatal("Abbau wird wiederholt, bis er gelingt:", n, ic.calls)
	}
}

func TestLinkWarningWithoutIntercom(t *testing.T) {
	rt := &Runtime{Intercom: &Intercom{Svc: &fakeIC{fail: true}}}
	e := linkEvent(StateTesting)
	rt.SyncLinks(context.Background(), &Service{}, []Event{e}, time.Now())
	if w := rt.linkWarnings("e1"); len(w) != 1 || !strings.HasPrefix(w[0], linkWarnPrefix) {
		t.Fatal(w)
	}
}

func TestStationsOfSendingWorkflows(t *testing.T) {
	wf := func(id string, st ...ref.Ref) workflows.Workflow {
		return workflows.Workflow{ID: id, Definition: workflows.Definition{Interface: &workflows.Interface{Outputs: []workflows.InterfacePort{{Return: &workflows.ReturnSpec{Stations: st}}}}}}
	}
	got := stationsOf([]workflows.Workflow{wf("a", "4", "2"), wf("b", "9")}, map[string]bool{"a": true})
	if !reflect.DeepEqual(got, []ref.Ref{"2", "4"}) {
		t.Fatal(got)
	}
}

// Alte Daten (Zahlen) und neue (Text) lesen sich gleich; Text-Kennungen laufen unverändert durch bis in den Auftrag.
func TestLinksTextKennungen(t *testing.T) {
	raw := json.RawMessage(`{"links":[{"id":"x","channel":{"type":"existing","channelId":"kanal-a"},"members":[{"type":"party","partyId":"p-1"}]}]}`)
	if err := ValidateLinks(raw, nil); err != nil {
		t.Fatal(err)
	}
	set, _ := ParseLinks(raw)
	out, _ := ResolveLinks(Event{ID: "e", Name: "E"}, set, func(string) []ref.Ref { return nil })
	b, _ := json.Marshal(out)
	if !strings.Contains(string(b), `"existing":"kanal-a"`) || !strings.Contains(string(b), `"parties":["p-1"]`) {
		t.Fatal(string(b))
	}
}
