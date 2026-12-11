package launcher

import (
	"testing"
	"time"
)

// Ein Node, der alle 13 s abstürzt, wird aufgegeben; nach stabilem Lauf zählt er wieder von vorn. Die Wartezeit wächst.
func TestCrashLoopCountsConsecutiveCrashes(t *testing.T) {
	l := &Launcher{restarts: map[string]*restartState{}}
	var delays []time.Duration
	for i := 1; i <= int(maxCrashRestarts.Load()); i++ {
		if st := l.restarts["a"]; st != nil {
			st.lastCrash = st.lastCrash.Add(-13 * time.Second)
		}
		if ok, _ := l.recordRestartLocked("a"); !ok {
			t.Fatalf("Absturz %d schon aufgegeben", i)
		}
		delays = append(delays, l.restartDelay("a"))
	}
	want := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 15 * time.Second}
	for i := range want {
		if delays[i] != want[i] {
			t.Fatalf("Wartezeiten %v", delays)
		}
	}
	l.restarts["a"].lastCrash = l.restarts["a"].lastCrash.Add(-13 * time.Second)
	if ok, _ := l.recordRestartLocked("a"); ok {
		t.Fatal("Crash-Loop nicht erkannt")
	}
	l.restarts["a"].lastCrash = time.Now().Add(-2 * crashRestartWindow)
	if ok, _ := l.recordRestartLocked("a"); !ok || l.restartDelay("a") != crashRestartBackoff {
		t.Fatal("nach stabilem Lauf nicht zurückgesetzt")
	}
}
