package mcr

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

func TestTallyBoardEventsAndSnapshot(t *testing.T) {
	b := NewTallyBoard()
	send := func(typ, data string) { b.Ingest(sse.Event{Type: typ, Data: json.RawMessage(data)}) }
	send("omp.tally.cam", `{"on":true,"src":"mix1"}`)
	send("omp.tally.cam", `{"on":true,"src":"mix2"}`)
	send("omp.tally.cam", `{"on":false,"src":"mix1"}`)
	if g := b.Givers("cam"); len(g) != 1 || g[0] != "mix2" {
		t.Fatalf("ein Geber hält die Quelle: %v", g)
	}
	// Zustandsmeldung ersetzt den Stand dieses Gebers (verlorenes „off“ heilt, verlorenes „on“ auch).
	send("omp.tallystate.mix2", `{"on":["other"]}`)
	if len(b.Givers("cam")) != 0 || len(b.Givers("other")) != 1 {
		t.Fatalf("Snapshot: cam=%v other=%v", b.Givers("cam"), b.Givers("other"))
	}
	send("omp.tallystate.mix2", `{"on":[]}`)
	if len(b.Givers("other")) != 0 {
		t.Fatal("leerer Snapshot schaltet alles ab")
	}
}

func TestArmedParams(t *testing.T) {
	c := MonCfg{Activation: ActivationOnAir}
	if p := ArmedParams(c, false); len(p) != 1 || p[0].Value != "off" {
		t.Fatalf("ruht: %v", p)
	}
	if p := ArmedParams(c, true); len(p) != 1 || p[0].Value != "standard" {
		t.Fatalf("wieder an ohne gewähltes Profil: %v", p)
	}
	if p := ArmedParams(MonCfg{}, true); len(p) != 0 {
		t.Fatalf("Aktivierung immer bleibt unverändert: %v", p)
	}
}

func TestArmingFollowsForeignTally(t *testing.T) {
	wf := newFakeWf()
	now := time.Now()
	b := NewTallyBoard()
	b.now = func() time.Time { return now }
	b.since = now
	dead := map[string]bool{}
	rt := &Runtime{Wf: wf, Monitor: &fakeMon{}, Tally: b, NodeAlive: func(n string) bool { return !dead[n] },
		Resolve: func(n string) (string, string, bool) { return "ev-wf", "x", n == "own" }}
	e := Event{ID: "e1", WorkflowID: "ev-wf", Monitoring: json.RawMessage(`{"activation":"onAir"}`), Lines: []Line{{ID: "a"}}}
	run := workflows.Workflow{Status: workflows.StatusStarted, Runtime: map[string]workflows.RoleRuntime{"norm": {InstanceID: "i1"}}}
	roles := map[string]LineRoles{"a": {Normalizer: "norm"}}
	step := func(want bool, why string) {
		t.Helper()
		if got := rt.updateArming(e, run, roles); got != want || rt.armed("e1") != want {
			t.Fatalf("%s: aktiv=%v, erwartet %v", why, got, want)
		}
	}
	step(true, "Anlaufzeit: Stand unbekannt")
	now = now.Add(tallyGrace)
	step(false, "niemand auf Sendung")
	b.Apply("node-i1", "own", true)
	step(false, "eigener Geber zählt nicht")
	b.Apply("node-i1", "mix", true)
	step(true, "fremder Geber")
	b.Apply("node-i1", "mix", false)
	now = now.Add(tallyOffHold / 2)
	step(true, "Haltezeit")
	now = now.Add(tallyOffHold)
	step(false, "nach der Haltezeit")
	b.Apply("node-i1", "mix", true)
	dead["mix"] = true
	step(false, "verschwundener Geber")
}

// Durchlauf mit Datenbank: Scope-Profil folgt dem Tally, Scope-Alarme ruhen und werden beim Abschalten geschlossen.
func TestOnAirActivationDrivesScopeAndAlarms(t *testing.T) {
	e := newEnv(t)
	wf, nodes := newFakeWf(), &fakeNodes{}
	now := time.Now()
	b := NewTallyBoard()
	b.now = func() time.Time { return now }
	b.since = now.Add(-tallyGrace)
	rt := &Runtime{Wf: wf, Nodes: nodes, Monitor: &fakeMon{}, Tally: b, Poll: 1, Timeout: 1_000_000_000}
	scopes := map[string]string{} // Scope-Node → Workflow
	rt.Resolve = func(n string) (string, string, bool) { w, ok := scopes[n]; return w, monRoleScope, ok }
	e.m.svc.Run, e.m.rt = rt, rt
	svc, ctx := e.m.svc, context.Background()
	_ = svc.SetGlobalHouse(json.RawMessage(house1080))
	ev, err := svc.CreateEvent(ctx, NewEventInput{Name: "Tally", Monitoring: json.RawMessage(`{"activation":"onAir"}`),
		Lines: []Line{{Name: "A", Kind: KindMXL, Transport: json.RawMessage(`{"sourceNodeType":"omp-source"}`)}}}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if ev, err = svc.Transition(ctx, ev.ID, StateTesting, "alice", false); err != nil {
		t.Fatal(err)
	}
	var full Event
	reconcile := func() {
		full, _ = svc.St.GetEvent(ctx, ev.ID)
		if _, err := rt.Reconcile(ctx, svc, full); err != nil {
			t.Fatal(err)
		}
	}
	reconcile()
	reconcile()
	lineID := full.Lines[0].ID
	have, _ := rt.monWorkflows(ev.ID)
	scope := instanceOf(have[lineID], monRoleScope)
	scopes["scope-node"] = have[lineID].ID
	last := func() string {
		p := nodes.applied(scope)
		for i := len(p) - 1; i >= 0; i-- {
			if strings.HasPrefix(p[i], "qc.profile=") {
				return p[i]
			}
		}
		return ""
	}
	if last() != "qc.profile=off" {
		t.Fatalf("ohne Tally ruht die Prüfung: %v", nodes.applied(scope))
	}
	alarm := AlarmIn{NodeID: "scope-node", Kind: "signal-black", State: "raised"}
	open := func() int { l, _ := svc.St.EventAlarms(ctx, ev.ID, true); return len(l) }
	if err := rt.IngestAlarm(ctx, svc, alarm); err != nil || open() != 0 {
		t.Fatalf("ruhende Prüfung eröffnet keinen Alarm: %d %v", open(), err)
	}
	wfe, _ := wf.Get(full.WorkflowID)
	_, roles, _ := rt.definitionFor(svc, full)
	b.Apply("node-"+instanceOf(wfe, roles[lineID].VideoOut()), "mixer", true)
	reconcile()
	if last() != "qc.profile=standard" {
		t.Fatalf("auf Sendung: %v", nodes.applied(scope))
	}
	if err := rt.IngestAlarm(ctx, svc, alarm); err != nil || open() != 1 {
		t.Fatalf("aktive Prüfung meldet: %d %v", open(), err)
	}
	b.Snapshot("mixer", nil)
	now = now.Add(tallyOffHold)
	reconcile()
	if last() != "qc.profile=off" || open() != 0 {
		t.Fatalf("off air: %s, offen %d", last(), open())
	}
}
