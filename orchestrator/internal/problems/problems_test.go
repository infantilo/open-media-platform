package problems

import (
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

func TestTrackerRaiseKeepClearExpire(t *testing.T) {
	tr := NewTracker()
	now := time.Now()
	tr.now = func() time.Time { return now }
	ev := func(data string) sse.Event { return sse.Event{Type: "omp.health.n1", Data: []byte(data)} }
	bad := `{"problems":[{"port":"r1","message":"Format passt nicht"}]}`
	if !tr.Observe(ev(bad)) || tr.Observe(ev(bad)) {
		t.Fatal("Änderung nur beim ersten Mal erwartet")
	}
	if got := tr.Get("n1"); len(got) != 1 || got[0].Port != "r1" {
		t.Fatalf("Problem erwartet, war %v", got)
	}
	now = now.Add(time.Minute)
	if tr.Get("n1") != nil {
		t.Fatal("veraltete Meldung muss verfallen")
	}
	if !tr.Observe(ev(`{}`)) || tr.Get("n1") != nil {
		t.Fatal("Zustand ohne Probleme muss die Meldung löschen")
	}
}
