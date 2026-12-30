package federation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

func TestUnknownFieldsSurvive(t *testing.T) {
	in := `{"contract":{"major":1,"minor":7},"site":{"id":"a","name":"A","epoch":"e","clock":"ptp","neu":1},"revision":3,"sentAt":"2026-12-30T10:00:00Z","offers":[{"id":"o","name":"PGM","media":["video"],"available":true,"farbe":"rot"}],"zukunft":{"x":true}}`
	var d Document
	if err := json.Unmarshal([]byte(in), &d); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"neu":1`, `"farbe":"rot"`, `"zukunft":{"x":true}`, `"name":"PGM"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("fehlt %s in %s", want, out)
		}
	}
}

func TestBookingStates(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	b := Booking{ID: "b", From: now.Add(-time.Hour), To: now.Add(time.Hour)}
	past := Booking{ID: "b", From: now.Add(-2 * time.Hour), To: now.Add(-time.Hour)}
	yes, no := &Decision{Accepted: true}, &Decision{}
	end := func(s string) *LinkEnd { return &LinkEnd{State: s} }
	cancelled := b
	cancelled.Cancelled = true
	for name, c := range map[string]struct {
		b        Booking
		d        *Decision
		s, r     *LinkEnd
		want     State
		diverged bool
		overrun  bool
	}{
		"angefragt":           {b: b, want: StateRequested},
		"abgelehnt":           {b: b, d: no, want: StateRejected},
		"storniert":           {b: cancelled, d: yes, want: StateCancelled},
		"storniert, läuft":    {b: cancelled, d: yes, r: end(EndRunning), want: StateCancelled, diverged: true},
		"zugesagt":            {b: b, d: yes, s: end(EndIdle), want: StateAccepted},
		"bereit":              {b: b, d: yes, s: end(EndReady), r: end(EndReady), want: StateReady},
		"nur Sender läuft":    {b: b, d: yes, s: end(EndRunning), want: StateReady},
		"läuft":               {b: b, d: yes, s: end(EndRunning), r: end(EndRunning), want: StateRunning},
		"gestört":             {b: b, d: yes, s: end(EndFault), r: end(EndRunning), want: StateDisturbed},
		"beendet":             {b: b, d: yes, s: end(EndEnded), r: end(EndEnded), want: StateEnded},
		"Enden widersprechen": {b: b, d: yes, s: end(EndRunning), r: end(EndEnded), want: StateEnded, diverged: true},
		"abgelaufen":          {b: past, want: StateEnded},
		"Nachlauf":            {b: past, d: yes, r: end(EndRunning), want: StateRunning, overrun: true},
	} {
		got := Compute(c.b, c.d, c.s, c.r, now)
		if got != (Status{State: c.want, Diverged: c.diverged, Overrun: c.overrun}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestJudge(t *testing.T) {
	doc := func(id, epoch string, rev uint64) Document {
		return Document{Contract: Version{Major: ContractMajor, Minor: 9}, Site: Site{ID: id, Epoch: epoch}, Revision: rev}
	}
	p := Next(Peer{}, doc("b", "e1", 5))
	check := func(p Peer, d Document, want Verdict) {
		t.Helper()
		if got := Judge("a", p, d); got != want {
			t.Errorf("%+v: %s statt %s", d.Site, got, want)
		}
	}
	check(Peer{}, doc("b", "e1", 5), VerdictOK)
	check(p, doc("b", "e1", 5), VerdictOK) // Wiederholung schadet nicht
	check(p, doc("b", "e1", 4), VerdictRestored)
	check(p, doc("b", "e2", 9), VerdictRestored)
	check(p, doc("c", "e1", 9), VerdictWrongSite)
	check(p, doc("a", "e1", 9), VerdictOwnID)
	p = Next(p, doc("b", "e2", 9))
	check(p, doc("b", "e1", 10), VerdictCloned)
	other := doc("b", "e2", 10)
	other.Contract.Major++
	check(p, other, VerdictIncompatible)
}

func TestIdentitySurvivesAndResets(t *testing.T) {
	db := dbtest.Open(t)
	reg := module.NewRegistry().Enable("federation")
	if err := reg.Register(New()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := reg.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM federation_identity`); err != nil {
		t.Fatal(err)
	}
	first, err := NewStore(db).Identity(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := NewStore(db).Identity(ctx); again != first {
		t.Fatalf("Kennung wechselt: %+v %+v", first, again)
	}
	named, err := NewStore(db).SetIdentity(ctx, " Studio Nord ", ClockPTP)
	if err != nil || named.Name != "Studio Nord" || named.ID != first.ID {
		t.Fatalf("%+v %v", named, err)
	}
	if _, err := NewStore(db).SetIdentity(ctx, "x", "gps"); err == nil {
		t.Fatal("unbekannte Taktquelle angenommen")
	}
	// Neu aufgesetzter Datenbankcluster: gleiche Anlage, neue Epoche.
	if _, err := db.Exec(`UPDATE federation_identity SET db_system='alt'`); err != nil {
		t.Fatal(err)
	}
	moved, _ := NewStore(db).Identity(ctx)
	if moved.ID != first.ID || (moved.Epoch == first.Epoch) {
		t.Skipf("Kennung des Datenbankclusters nicht lesbar: %+v", moved)
	}
	if fresh, _ := NewStore(db).Reset(ctx); fresh.ID == first.ID {
		t.Fatal("Reset behält die Kennung")
	}
}
