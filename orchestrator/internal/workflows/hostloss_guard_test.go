package workflows

import (
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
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

// fenced-only: nur Hosts, die sich rechtzeitig selbst abgrenzen, werden geräumt.
func TestFencedOnlyRelocation(t *testing.T) {
	svc, _, metrics := standaloneSetup(t, "host-b")
	set := func(fence int) {
		metrics.mu.Lock()
		metrics.byID["host-a"] = hosts.Metrics{ReceivedAt: time.Now().Add(-time.Hour), FenceAfterSeconds: fence}
		metrics.known["host-a"] = true
		metrics.mu.Unlock()
	}
	t.Setenv("OMP_HOST_FAILURE_RELOCATE", "fenced-only")
	for fence, want := range map[int]bool{0: false, 30: true, 90: false} {
		set(fence)
		if got := svc.fencingAllowsRelocation("host-a"); got != want {
			t.Errorf("fenceAfter %d s: %v", fence, got)
		}
	}
	t.Setenv("OMP_HOST_FAILURE_RELOCATE", "")
	set(0)
	if !svc.fencingAllowsRelocation("host-a") {
		t.Fatal("Standard: umziehen (mit Warnung)")
	}
}

// Je Quellhost läuft nur ein Umzug; danach Beruhigungszeit. Die größte Instanz kommt zuerst.
func TestOverloadMovesOneAtATimeLargestFirst(t *testing.T) {
	svc, _, metrics := standaloneSetup(t, "host-b")
	metrics.mu.Lock()
	metrics.byID["host-a"] = hosts.Metrics{ReceivedAt: time.Now(), Instances: []hosts.InstanceMetrics{
		{InstanceID: "small", CPUPercent: 10}, {InstanceID: "big", CPUPercent: 90}}}
	metrics.known["host-a"] = true
	metrics.mu.Unlock()
	if got := svc.byCPU("host-a", []string{"small", "big"}); got[0] != "big" {
		t.Fatalf("Reihenfolge %v", got)
	}
	if !svc.claimSourceHost("host-a") || svc.claimSourceHost("host-a") {
		t.Fatal("zweiter Umzug vom selben Host zugelassen")
	}
	svc.releaseSourceHost("host-a", true)
	if svc.claimSourceHost("host-a") {
		t.Fatal("ohne Beruhigungszeit")
	}
	if !svc.claimSourceHost("host-c") {
		t.Fatal("anderer Host blockiert")
	}
}
