package workflows

import (
	"testing"
	"time"
)

type fakeBeats map[string]time.Duration

func (f fakeBeats) Age(h string) (time.Duration, bool) { a, ok := f[h]; return a, ok }

func TestFastFailoverNeedsSilentHostAndUnreachableInstance(t *testing.T) {
	svc, _, _, _, wf, active, standby := setupRedundantWorkflow(t)
	a, sb := wf.Runtime["active"], wf.Runtime["standby"]
	a.HostID, sb.HostID = "host-a", "host-b"
	wf.Runtime["active"], wf.Runtime["standby"] = a, sb
	if err := svc.store.UpdateRuntime(wf); err != nil {
		t.Fatal(err)
	}
	metrics := newFakeHostMetrics()
	metrics.set("host-a", time.Now().Add(-7*time.Second))
	metrics.set("host-b", time.Now())
	svc.SetHostMetrics(metrics)
	beats := fakeBeats{"host-a": 7 * time.Second, "host-b": 0}
	svc.SetHostBeats(beats)
	old := reachable
	t.Cleanup(func() { reachable = old })

	reachable = func(string) bool { return true }
	svc.fastFailoverTick()
	time.Sleep(50 * time.Millisecond)
	if got, _ := svc.Get(wf.ID); got.Runtime["active"].InstanceID != active {
		t.Fatal("reachable instance must not be taken over")
	}

	reachable = func(string) bool { return false }
	svc.fastFailoverTick()
	for i := 0; i < 100; i++ {
		if got, _ := svc.Get(wf.ID); got.Runtime["active"].InstanceID == standby {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no fast takeover")
}
