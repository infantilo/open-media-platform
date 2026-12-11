package main

import (
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

func TestDegradedTracker(t *testing.T) {
	d := newDegradedTracker(func(id string) (string, bool) { return "h1", id == "n1" })
	now := time.Now()
	d.now = func() time.Time { return now }
	health := func(ready bool) {
		body := `{"media_ready":false}`
		if ready {
			body = `{"media_ready":true}`
		}
		d.observe(sse.Event{Type: "omp.health.n1", Data: []byte(body)})
	}
	health(false) // nie bereit gewesen
	now = now.Add(10 * time.Second)
	if d.Degraded("h1") {
		t.Fatal("nie bereit = kein Aussetzer")
	}
	health(true)
	health(false)
	if d.Degraded("h1") {
		t.Fatal("kurze Lücke zählt nicht")
	}
	now = now.Add(degradedAfter)
	if !d.Degraded("h1") || d.Degraded("h2") {
		t.Fatal("Aussetzer nur auf h1")
	}
	now = now.Add(degradedFor)
	if d.Degraded("h1") {
		t.Fatal("dauerhaft ohne Medien darf nicht ewig sperren")
	}
	d.lateReader("local")
	if !d.Degraded("local") {
		t.Fatal("später Leser")
	}
}
