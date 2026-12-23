package workflows

import (
	"errors"
	"testing"
	"time"
)

// Review 2026-12-23 F5: ein liegengebliebenes „stopping“ wird zu Ende geführt, „starting“ wird „failed“.
func TestRecoverInterruptedTransitions(t *testing.T) {
	store, l := newFakeStore(), &fakeLauncher{}
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, l)
	old := time.Now().Add(-time.Hour)
	_ = store.Put(Workflow{ID: "stop", Status: StatusStopping, UpdatedAt: old, Runtime: map[string]RoleRuntime{"r": {InstanceID: "i1"}}})
	_ = store.Put(Workflow{ID: "start", Status: StatusStarting, UpdatedAt: old})
	_ = store.Put(Workflow{ID: "fresh", Status: StatusStarting, UpdatedAt: time.Now()})
	wfs, _ := store.List()
	svc.recoverInterrupted(wfs)
	waitForStatus(t, svc, "stop", StatusStopped)
	waitForStatus(t, svc, "start", StatusFailed)
	if w, _ := store.Get("fresh"); w.Status != StatusStarting {
		t.Fatalf("junger Übergang darf nicht angefasst werden: %s", w.Status)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.stopped) != 1 || l.stopped[0] != "i1" {
		t.Fatalf("stopped = %v", l.stopped)
	}
}

// F6: vor einem Start aus „failed“ werden die übrig gebliebenen Instanzen beendet.
func TestStopLeftovers(t *testing.T) {
	l := &fakeLauncher{stopErrs: map[string]error{"bad": errors.New("host weg")}}
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, l)
	wf := Workflow{ID: "w", Runtime: map[string]RoleRuntime{"a": {InstanceID: "ok"}}}
	if err := svc.stopLeftovers(&wf); err != nil || len(wf.Runtime) != 0 {
		t.Fatalf("err=%v runtime=%v", err, wf.Runtime)
	}
	wf.Runtime = map[string]RoleRuntime{"a": {InstanceID: "bad"}}
	if err := svc.stopLeftovers(&wf); err == nil || len(wf.Runtime) != 1 {
		t.Fatalf("eine nicht beendete Instanz muss bleiben: err=%v runtime=%v", err, wf.Runtime)
	}
}

// F9: Rollenänderungen überschreiben sich nicht und ein überholter Stand wird verworfen.
func TestSetRoleKeepsOtherRolesAndRejectsStale(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	_ = store.Put(Workflow{ID: "w", Status: StatusStarted, Runtime: map[string]RoleRuntime{"a": {InstanceID: "a1"}, "b": {InstanceID: "b1"}}})
	if _, err := svc.setRole("w", "a", "a1", RoleRuntime{InstanceID: "a2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.setRole("w", "b", "b1", RoleRuntime{InstanceID: "b2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.setRole("w", "a", "a1", RoleRuntime{InstanceID: "x"}); !errors.Is(err, errSuperseded) {
		t.Fatalf("stale write: %v", err)
	}
	w, _ := store.Get("w")
	if w.Runtime["a"].InstanceID != "a2" || w.Runtime["b"].InstanceID != "b2" {
		t.Fatalf("runtime = %+v", w.Runtime)
	}
}

// F4: ohne Bus oder bei Mehrheitsverlust keine Übernahme.
func TestMassHostLossBlocksFailover(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	metrics := newFakeHostMetrics()
	svc.SetHostMetrics(metrics)
	wfs := []Workflow{{Status: StatusStarted, Runtime: map[string]RoleRuntime{"a": {InstanceID: "i", HostID: "h1"}, "b": {InstanceID: "j", HostID: "h2"}}}}
	metrics.set("h1", time.Now().Add(-2*hostOfflineTimeout))
	metrics.set("h2", time.Now())
	if svc.massHostLoss(wfs) {
		t.Fatal("ein Host von zweien ist kein Mehrheitsverlust")
	}
	metrics.set("h2", time.Now().Add(-2*hostOfflineTimeout))
	if !svc.massHostLoss(wfs) {
		t.Fatal("beide Hosts stumm")
	}
}
