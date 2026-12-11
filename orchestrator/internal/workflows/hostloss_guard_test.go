package workflows

import (
	"testing"
	"time"
)

func TestHostLossGuards(t *testing.T) {
	for _, c := range []struct {
		lost, busy int
		want       bool
	}{{1, 1, false}, {1, 2, false}, {2, 2, true}, {2, 3, true}, {2, 4, false}, {0, 0, false}} {
		if got := massLoss(c.lost, c.busy); got != c.want {
			t.Errorf("massLoss(%d,%d) = %v", c.lost, c.busy, got)
		}
	}

	// Bus weg: kein Umzug; nach der Wiederkehr erst nach der Beruhigungszeit.
	up := true
	s := &Service{}
	s.SetBusCheck(func() bool { return up })
	if !s.busReady() {
		t.Fatal("verbunden = bereit")
	}
	up = false
	if s.busReady() {
		t.Fatal("ohne Bus nicht bereit")
	}
	up = true
	if s.busReady() {
		t.Fatal("direkt nach der Wiederkehr nicht bereit")
	}
	s.busUpSince = time.Now().Add(-2 * busSettleAfter)
	if !s.busReady() {
		t.Fatal("nach der Beruhigungszeit bereit")
	}

	// Ausweichen auf den Orchestrator-Rechner nur mit Reserve.
	cpu := 40.0
	s.SetLocalLoad(func() (float64, float64, bool) { return cpu, 30, true })
	if !s.autoLocalAllowed() {
		t.Fatal("mit Reserve erlaubt")
	}
	cpu = 95
	if s.autoLocalAllowed() {
		t.Fatal("ausgelastet nicht erlaubt")
	}
	t.Setenv("OMP_PLACEMENT_LOCAL_FALLBACK", "on")
	if !s.autoLocalAllowed() {
		t.Fatal("on erzwingt")
	}
	cpu = 1
	t.Setenv("OMP_PLACEMENT_LOCAL_FALLBACK", "off")
	if s.autoLocalAllowed() {
		t.Fatal("off verbietet")
	}
}

// Beide Hosts mit Aufgaben schweigen gleichzeitig: nichts wird umgezogen.
func TestMassLossRelocatesNothing(t *testing.T) {
	svc, rel, metrics := standaloneSetup(t, "host-b")
	old := time.Now().Add(-time.Hour)
	metrics.set("host-a", old)
	metrics.set("host-c", old)
	svc.failoverTick()
	time.Sleep(50 * time.Millisecond)
	if n := len(rel.snapshot()); n != 0 {
		t.Fatalf("moved %d although all hosts are silent", n)
	}
}
