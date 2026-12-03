package main

import (
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxlflows"
)

func TestReaderWatchReportsOnceAfterSustainedLateness(t *testing.T) {
	w := readerWatch{}
	round := func(reserve int64) int {
		seen := map[string]bool{}
		n := len(w.observe("default", []mxlflows.Flow{{ID: "f", Readers: []mxlflows.Reader{{PID: 1, ReserveMs: reserve}}}}, seen))
		w.prune(seen)
		return n
	}
	got := []int{round(-5), round(-5), round(3), round(-5), round(-5), round(-5), round(-5), round(0), round(-1), round(-1), round(-1)}
	want := []int{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Runde %d: %v, erwartet %v", i, got, want)
		}
	}
}
