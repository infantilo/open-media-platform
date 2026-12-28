package mcr

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

func TestSyncAlarmsRaisesMissingAndClearsOnlyAfterGrace(t *testing.T) {
	svc, rt, ev, line := alarmEnv(t)
	ctx := context.Background()
	rt.Monitor, rt.Nodes = &fakeMon{}, &fakeNodes{}
	resolve := rt.Resolve
	rt.Resolve = func(node string) (string, string, bool) {
		if node == "node-sc" {
			return resolve("n-scope")
		}
		return resolve(node)
	}
	open := func() []Alarm {
		l, err := svc.St.EventAlarms(ctx, ev.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	on := []scopeCheck{{Check: "black", Active: true, Enabled: true}}
	rt.syncAlarms(ctx, svc, ev, line, "sc", on)
	rt.syncAlarms(ctx, svc, ev, line, "sc", on)
	if l := open(); len(l) != 1 || l[0].Kind != "signal-black" || l[0].Severity != "warning" {
		t.Fatalf("verlorene Meldung wird genau einmal nachgetragen: %+v", l)
	}
	off := []scopeCheck{{Check: "black", Enabled: true}}
	rt.syncAlarms(ctx, svc, ev, line, "sc", off)
	if len(open()) != 1 {
		t.Fatal("innerhalb der Schonfrist bleibt der Alarm offen")
	}
	rt.AlarmGrace = time.Nanosecond
	rt.syncAlarms(ctx, svc, ev, line, "sc", off)
	if len(open()) != 0 {
		t.Fatal("ruht die Prüfung, wird der Alarm ohne Entwarnung beendet")
	}
}

func TestWatchAlarmsProcessesEventsAndReconcilesOnLoss(t *testing.T) {
	svc, rt, ev, _ := alarmEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hub := sse.NewHub()
	go rt.WatchAlarms(ctx, svc, hub)
	for i := 0; hub.ClientCount() == 0 && i < 100; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	hub.Broadcast(sse.Event{Type: "omp.alert.n-scope", Data: json.RawMessage(`{"kind":"signal-black","state":"raised"}`)})
	var n int
	for i := 0; n != 1 && i < 200; i++ {
		time.Sleep(10 * time.Millisecond)
		l, err := svc.St.EventAlarms(ctx, ev.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		n = len(l)
	}
	if n != 1 {
		t.Fatalf("Meldung vom Bus: %d", n)
	}
	hub.Broadcast(sse.Event{Type: "lost-events", Data: json.RawMessage("null")})
	select {
	case <-rt.kicked():
	case <-time.After(2 * time.Second):
		t.Fatal("verlorene Ereignisse stoßen keinen Abgleich an")
	}
}

func TestSortWallNewBeforeAcknowledged(t *testing.T) {
	item := []WallLine{{AlarmItems: []WallAlarm{{ID: "a"}}}}
	evs := []WallEvent{
		{Name: "ruhig", Level: AlarmOK},
		{Name: "quittiert", Level: AlarmBad, Lines: item},
		{Name: "neu-gelb", Level: AlarmWarn, Lines: item, Unacked: 1},
		{Name: "neu-rot", Level: AlarmBad, Lines: item, Unacked: 1},
	}
	SortWall(evs)
	got := evs[0].Name + "," + evs[1].Name + "," + evs[2].Name + "," + evs[3].Name
	if got != "neu-rot,neu-gelb,quittiert,ruhig" {
		t.Fatal(got)
	}
}
