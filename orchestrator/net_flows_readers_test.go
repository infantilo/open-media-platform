package main

import (
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxlflows"
)

func TestReaderSampleMatchesInstanceThenPID(t *testing.T) {
	readers := []mxlflows.Reader{{PID: 1, Instance: "a", ReserveMs: 5, Late: 1}, {PID: 1, Instance: "b", ReserveMs: -3}, {PID: 40, ReserveMs: 9}}
	if s, ok := readerSample(readers, "a", 0); !ok || s.ReserveMs != 5 || s.Late != 1 {
		t.Fatalf("Container-Instanz: %+v %v", s, ok)
	}
	if s, ok := readerSample(readers, "alt", 40); !ok || s.ReserveMs != 9 {
		t.Fatalf("älterer Node per PID: %+v %v", s, ok)
	}
	if _, ok := readerSample(readers, "c", 1); ok {
		t.Fatal("fremde Instanz darf nicht über die PID passen")
	}
}
