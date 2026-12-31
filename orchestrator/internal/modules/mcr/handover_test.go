package mcr

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestSenderFindings(t *testing.T) {
	h := Handover{Sender: "Out 1"}
	ok := SenderState{Found: true, Online: true, Params: map[string]any{"contrib.state": "playing", "contrib.lossPermille": float64(3)}}
	if f := senderFindings(h, ok); len(f) != 0 {
		t.Fatalf("gesunder Sender: %v", f)
	}
	for name, st := range map[string]SenderState{
		"unbekannt": {}, "offline": {Found: true},
		"wartet": {Found: true, Online: true, Params: map[string]any{"contrib.state": "waiting"}},
	} {
		if f := senderFindings(h, st); f[KindSenderDown] == "" || len(f) != 1 {
			t.Fatalf("%s: %v", name, f)
		}
	}
	// Ein Node ohne Zustandswerte (anderer Typ) gilt als gesund, solange er läuft.
	if f := senderFindings(h, SenderState{Found: true, Online: true}); len(f) != 0 {
		t.Fatalf("ohne Werte: %v", f)
	}
	ok.Params["contrib.lossPermille"] = float64(50)
	if f := senderFindings(h, ok); f[KindSenderLoss] == "" {
		t.Fatalf("Verlust: %v", f)
	}
	h.MaxLossPermille = 100
	if f := senderFindings(h, ok); len(f) != 0 {
		t.Fatalf("eigene Grenze: %v", f)
	}
}

func TestParseHandover(t *testing.T) {
	for _, bad := range []string{`{"url":"x"}`, `{"maxLossPermille":2000}`, `[1]`} {
		if _, err := ParseHandover(json.RawMessage(bad)); err == nil {
			t.Fatalf("%s angenommen", bad)
		}
	}
}

func TestDistributionSenderAlarm(t *testing.T) {
	en := newEnv(t)
	svc := en.m.svc
	online := false
	rt := &Runtime{Wf: newFakeWf(), Nodes: &fakeNodes{}, Monitor: &fakeMon{}, Poll: 1, Timeout: time.Second,
		Sender: func(string) (string, bool, bool) { return "i1", online, true }}
	svc.Run, en.m.rt = rt, rt
	ctx := context.Background()
	_ = svc.SetGlobalHouse(json.RawMessage(house1080))
	ev, err := svc.CreateEvent(ctx, NewEventInput{Name: "Satellit", Direction: DirDistribution,
		Lines: []Line{{Name: "A", Kind: KindMXL, Handover: json.RawMessage(`{"point":"Uplink","sender":"Out 1"}`)}}}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.St.SetState(ctx, ev.ID, ev.State, StateTesting); err != nil {
		t.Fatal(err)
	}
	ev, err = svc.St.GetEvent(ctx, ev.ID)
	if err != nil || ev.Direction != DirDistribution || len(ev.Lines[0].Handover) == 0 {
		t.Fatalf("gespeichert: %+v %v", ev, err)
	}
	open := func() []Alarm { a, _ := svc.St.EventAlarms(ctx, ev.ID, true); return a }
	rt.watchSenders(ctx, svc, ev)
	if len(open()) != 0 {
		t.Fatal("ein einzelner Befund ist noch kein Alarm")
	}
	rt.watchSenders(ctx, svc, ev)
	if a := open(); len(a) != 1 || a[0].Kind != KindSenderDown || a[0].Severity != "error" {
		t.Fatalf("Alarm: %+v", a)
	}
	online = true
	rt.watchSenders(ctx, svc, ev)
	if len(open()) != 0 {
		t.Fatal("Alarm muss enden")
	}
	if _, err := svc.CreateEvent(ctx, NewEventInput{Name: "x", Direction: "raus"}, "a"); err == nil {
		t.Fatal("unbekannte Richtung angenommen")
	}
}
