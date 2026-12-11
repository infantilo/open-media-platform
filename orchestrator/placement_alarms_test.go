package main

import (
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

func TestPlacementAlert(t *testing.T) {
	a, ok := placementAlert(sse.Event{Type: "workflow.migration", Data: []byte(`{"workflowId":"w","role":"mix","status":"failed","reason":"host-lost-no-target"}`)})
	if !ok || a.Kind != "relocation-failed" || a.Subject != "w/mix" {
		t.Fatalf("%v %+v", ok, a)
	}
	if _, ok := placementAlert(sse.Event{Type: "workflow.migration", Data: []byte(`{"status":"done"}`)}); ok {
		t.Fatal("Erfolg ist kein Alarm")
	}
	a, ok = placementAlert(sse.Event{Type: "instance.crashed", Data: []byte(`{"id":"i1","type":"omp-source","label":"Quelle"}`)})
	if !ok || a.Kind != "instance-gave-up" || a.Subject != "i1" {
		t.Fatalf("%+v", a)
	}
}
