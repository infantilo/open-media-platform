package graph

import (
	"fmt"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
)

func TestOneAlarmPerSourceAndFlapLimit(t *testing.T) {
	var w mediaWatch
	now := time.Unix(1000, 0)
	old := map[string]*flowstate.Media{}
	step := func(state string, after time.Duration) ([]MediaChange, []SourceAlarm) {
		now = now.Add(after)
		var edges []Edge
		for i := range 5 {
			edges = append(edges, Edge{ID: fmt.Sprint(i), FromSender: "s", Media: &flowstate.Media{State: state}})
		}
		c, a := w.observe(now, edges, old, func(string) string { return "Kamera / V" })
		for _, e := range edges {
			old[e.ID] = e.Media
		}
		return c, a
	}
	if c, a := step(flowstate.Flowing, 0); len(c) != 0 || len(a) != 0 {
		t.Fatal("Anfang ist kein Ereignis")
	}
	if c, a := step(flowstate.Stalled, time.Second); len(c) != 5 || len(a) != 0 {
		t.Fatalf("%d %d", len(c), len(a))
	}
	if _, a := step(flowstate.Stalled, alarmAfter); len(a) != 1 || !a[0].Raised {
		t.Fatalf("ein Alarm für fünf Leitungen: %+v", a)
	}
	if _, a := step(flowstate.Flowing, time.Second); len(a) != 1 || a[0].Raised {
		t.Fatalf("Entwarnung: %+v", a)
	}
	n := 0
	var last []MediaChange
	for i := range 20 {
		c, _ := step([]string{flowstate.Stalled, flowstate.Flowing}[i%2], time.Second)
		n += len(c)
		if len(c) > 0 {
			last = c
		}
	}
	if n > 5*(flapMax+1) || !last[0].Flapping {
		t.Fatalf("Flattern nicht begrenzt: %d %+v", n, last[0])
	}
}
