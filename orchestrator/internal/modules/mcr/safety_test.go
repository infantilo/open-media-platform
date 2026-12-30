package mcr

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// Paket 1 der MCR-Durchsicht: nichts geht still verloren, und Test/Sendung bleiben unter Doppelbedienung und Teilausfällen heil.

func safetyEnv(t *testing.T, ic *Intercom) (*env, *fakeWf, *Runtime) {
	t.Helper()
	en := newEnv(t)
	wf := newFakeWf()
	rt := &Runtime{Wf: wf, Nodes: &fakeNodes{}, Intercom: ic, Poll: 1, Timeout: 1_000_000_000}
	en.m.svc.Run, en.m.rt = rt, rt
	return en, wf, rt
}

func srtLine(uri string) Line {
	return Line{Name: "A", Kind: KindSRT, Transport: json.RawMessage(`{"uri":"` + uri + `"}`)}
}

func TestChangedAddressRestartsOnlyThatInput(t *testing.T) {
	en, wf, _ := safetyEnv(t, nil)
	svc, ctx := en.m.svc, context.Background()
	ev, err := svc.CreateEvent(ctx, NewEventInput{Name: "E", Lines: []Line{srtLine("srt://:9000")}}, "a")
	if err != nil {
		t.Fatal(err)
	}
	if ev, err = svc.Transition(ctx, ev.ID, StateTesting, "a", false); err != nil {
		t.Fatal(err)
	}
	w, _ := wf.Get(ev.WorkflowID)
	for _, r := range w.Definition.Roles {
		if r.Name == "a-in" && r.ConfigHash == "" {
			t.Fatal("der Eingang darf keinen gesicherten Zustand zurückbekommen")
		}
	}
	lines := ev.Lines
	if _, err := svc.UpdateEvent(ctx, ev.ID, NewEventInput{Name: "E2", Lines: lines}, true, "a"); err != nil {
		t.Fatal(err)
	}
	if len(wf.restarts) != 0 {
		t.Fatalf("ohne Änderung am Transport kein Neustart: %v", wf.restarts)
	}
	lines[0].Transport = json.RawMessage(`{"uri":"srt://:9001"}`)
	if _, err := svc.UpdateEvent(ctx, ev.ID, NewEventInput{Name: "E2", Lines: lines}, true, "a"); err != nil {
		t.Fatal(err)
	}
	if len(wf.restarts) != 1 || wf.restarts[0] != "a-in" {
		t.Fatalf("genau der Eingang: %v", wf.restarts)
	}
}

func TestStaleRevisionIsRejected(t *testing.T) {
	en, _, _ := safetyEnv(t, nil)
	svc, ctx := en.m.svc, context.Background()
	ev, err := svc.CreateEvent(ctx, NewEventInput{Name: "E", Lines: []Line{srtLine("srt://:9000")}}, "a")
	if err != nil {
		t.Fatal(err)
	}
	opened := ev.Revision
	if opened < 1 {
		t.Fatalf("Revision: %d", opened)
	}
	if _, err := svc.SetLineAvsync(ctx, ev.ID, ev.Lines[0].ID, json.RawMessage(`{"mode":"manual","manualMs":5}`), "b"); err != nil {
		t.Fatal(err)
	}
	_, err = svc.UpdateEvent(ctx, ev.ID, NewEventInput{Name: "alt", Lines: ev.Lines, Revision: opened}, true, "a")
	if !errors.Is(err, ErrStale) {
		t.Fatalf("ErrStale erwartet: %v", err)
	}
	cur, _ := svc.GetEvent(ctx, ev.ID)
	if cur.Name != "E" || string(cur.Lines[0].Avsync) == "{}" {
		t.Fatalf("fremde Änderung überschrieben: %s %s", cur.Name, cur.Lines[0].Avsync)
	}
	if _, err := svc.UpdateEvent(ctx, ev.ID, NewEventInput{Name: "neu", Revision: cur.Revision}, false, "a"); err != nil {
		t.Fatal(err)
	}
}

func TestParallelStartCreatesOneWorkflow(t *testing.T) {
	en, wf, _ := safetyEnv(t, nil)
	svc, ctx := en.m.svc, context.Background()
	ev, err := svc.CreateEvent(ctx, NewEventInput{Name: "E", Lines: []Line{srtLine("srt://:9000")}}, "a")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.Transition(ctx, ev.ID, StateTesting, "a", false)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	ok := 0
	for err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, ErrState) {
			t.Fatal(err)
		}
	}
	if all, _ := wf.List(); ok != 1 || len(all) != 1 {
		t.Fatalf("ein Start, ein Workflow: %d erfolgreich, %d Workflows", ok, len(all))
	}
}

func TestRefusedStopKeepsRecording(t *testing.T) {
	en, wf, rt := safetyEnv(t, nil)
	rec := &fakeRec{}
	rt.Recorder = rec
	svc, ctx := en.m.svc, context.Background()
	_ = svc.SetGlobalHouse(json.RawMessage(house1080))
	l := Line{Name: "A", Kind: KindMXL, Transport: json.RawMessage(`{"sourceNodeType":"omp-source"}`), Record: json.RawMessage(`{"house":true,"profileId":"p"}`)}
	ev, err := svc.CreateEvent(ctx, NewEventInput{Name: "E", Lines: []Line{l}}, "a")
	if err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{StateTesting, StateLive} {
		if ev, err = svc.Transition(ctx, ev.ID, to, "a", true); err != nil {
			t.Fatal(err)
		}
	}
	full, _ := svc.St.GetEvent(ctx, ev.ID)
	_, _ = rt.Reconcile(ctx, svc, full)
	if len(rec.starts) != 1 {
		t.Fatalf("Aufzeichnung läuft nicht: %d", len(rec.starts))
	}
	wf.stopErr = errors.New("Datenbank weg")
	if _, err := svc.Transition(ctx, ev.ID, StateTeardown, "a", true); err == nil {
		t.Fatal("Fehler erwartet")
	}
	if len(rec.stops) != 0 {
		t.Fatalf("Aufzeichnung trotz gescheitertem Abbau beendet: %v", rec.stops)
	}
	wf.stopErr = nil
	if _, err := svc.Transition(ctx, ev.ID, StateTeardown, "a", true); err != nil || len(rec.stops) != 1 {
		t.Fatalf("Abbau: %v %v", err, rec.stops)
	}
}

func TestUnreachableIntercomDoesNotBlockTeardownAndIsRetried(t *testing.T) {
	ictl := &fakeIC{}
	en, _, rt := safetyEnv(t, &Intercom{Svc: ictl, Fabric: &fakeFabric{}})
	svc, ctx := en.m.svc, context.Background()
	l := srtLine("srt://:9000")
	l.Intercom = json.RawMessage(`{"return":{"mode":"guest","source":{"type":"mixer","role":"m","auxId":"1","commentChannel":"3","sender":"Aux"}}}`)
	ev, err := svc.CreateEvent(ctx, NewEventInput{Name: "E", Lines: []Line{l}}, "a")
	if err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{StateTesting, StateLive} {
		if ev, err = svc.Transition(ctx, ev.ID, to, "a", true); err != nil {
			t.Fatal(err)
		}
	}
	ictl.fail = true
	if ev, err = svc.Transition(ctx, ev.ID, StateTeardown, "a", true); err != nil || ev.State != StateTeardown {
		t.Fatalf("Abbau blockiert: %v %s", err, ev.State)
	}
	if len(ev.Warnings) != 1 || len(rt.pendingIC) != 1 {
		t.Fatalf("Warnung und Nachholauftrag: %v %d", ev.Warnings, len(rt.pendingIC))
	}
	ictl.fail = false
	rt.retryIntercom(ctx, svc)
	cur, _ := svc.GetEvent(ctx, ev.ID)
	if len(rt.pendingIC) != 0 || len(cur.Warnings) != 0 {
		t.Fatalf("nicht nachgeholt: %d %v", len(rt.pendingIC), cur.Warnings)
	}
}

func TestSharedStationNeedsTakeover(t *testing.T) {
	rt := &Runtime{}
	a := Occupancy{Action: StationActListen, EventID: "e1", LineID: "l1", By: "anna", Since: time.Now()}
	if err := rt.occupy(a, false); err != nil {
		t.Fatal(err)
	}
	b := Occupancy{Action: StationActListen, EventID: "e1", LineID: "l2", By: "ben", Since: time.Now()}
	var oe *OpError
	if err := rt.occupy(b, false); !errors.As(err, &oe) || oe.Code != "station_busy" || oe.Data["by"] != "anna" {
		t.Fatalf("fremde Belegung muss gemeldet werden: %v", err)
	}
	if err := rt.occupy(Occupancy{Action: StationActMeter, EventID: "e1", LineID: "l2", By: "ben"}, false); err != nil {
		t.Fatalf("das Messgerät ist ein eigenes Gerät: %v", err)
	}
	if err := rt.occupy(b, true); err != nil {
		t.Fatal(err)
	}
	if got := rt.StationState(); len(got) != 2 || got[0].By != "ben" {
		t.Fatalf("Belegung: %+v", got)
	}
}

func TestCopyLinesRemapsReferences(t *testing.T) {
	lines, ids := copyLines([]Line{{ID: "a", Name: "A"}, {ID: "b", Name: "B", Intercom: json.RawMessage(`{"return":{"source":{"type":"line","lineId":"a"}}}`)}})
	if lines[0].ID == "a" || !strings.Contains(string(lines[1].Intercom), `"`+lines[0].ID+`"`) {
		t.Fatalf("Verweis nicht nachgezogen: %s", lines[1].Intercom)
	}
	if got := replaceIDs(json.RawMessage(`{"lines":["a","ab"]}`), ids); string(got) != `{"lines":["`+lines[0].ID+`","ab"]}` {
		t.Fatalf("nur ganze Werte ersetzen: %s", got)
	}
}

func TestRenameKeepsRoleNames(t *testing.T) {
	before := []Line{{ID: "a", Name: "Kamera Nrod"}, {ID: "b", Name: "Ton", RoleBase: "ton"}}
	after := []Line{{ID: "a", Name: "Kamera Nord"}, {ID: "b", Name: "Kamera Nrod", RoleBase: "vom-client"}, {ID: "c", Name: "Kamera Nrod"}}
	assignRoleBases(before, after)
	if after[0].RoleBase != "kamera-nrod" || after[1].RoleBase != "ton" {
		t.Fatalf("bekannte Leitungen behalten ihre Rollen: %+v", after)
	}
	if after[2].RoleBase == "" || after[2].RoleBase == "kamera-nrod" {
		t.Fatalf("neue Leitung braucht einen freien Namen: %q", after[2].RoleBase)
	}
}

func TestParamCacheSharesReads(t *testing.T) {
	var c paramCache
	n := 0
	load := func() (map[string]any, error) { n++; return map[string]any{"a": 1}, nil }
	c.get("k", load)
	c.get("k", load)
	if n != 1 {
		t.Fatalf("zweite Abfrage muss aus dem Speicher kommen: %d", n)
	}
}
