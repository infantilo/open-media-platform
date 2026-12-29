package main

import "testing"

func TestBusHealthNeedsTwoFailures(t *testing.T) {
	h := &busHealth{}
	for i, step := range []struct{ ok, up bool }{{false, true}, {false, false}, {false, false}, {true, true}, {false, true}} {
		h.record(step.ok)
		if h.up() != step.up {
			t.Errorf("step %d: up = %v, want %v", i, h.up(), step.up)
		}
	}
}
