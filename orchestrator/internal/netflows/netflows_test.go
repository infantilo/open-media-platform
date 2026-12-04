package netflows

import (
	"context"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netstat"
)

func TestBuildAndChanges(t *testing.T) {
	port := func(id, tr string) graph.Port { return graph.Port{ID: id, Label: id, Transport: tr} }
	g := graph.Graph{
		Nodes: []graph.Node{
			{ID: "src", Label: "Quelle", Outputs: []graph.Port{port("s1", "urn:x-nmos:transport:mxl"), port("s2", "urn:x-nmos:transport:srt"), port("s3", "urn:x-nmos:transport:rtp.mcast")}},
			{ID: "a", Label: "A", Inputs: []graph.Port{port("r1", "")}},
			{ID: "b", Label: "B", Inputs: []graph.Port{port("r2", "")}},
			{ID: "c", Label: "C", Inputs: []graph.Port{port("r3", "")}},
		},
		Edges: []graph.Edge{{FromSender: "s1", ToReceiver: "r1"}, {FromSender: "s2", ToReceiver: "r2"}, {FromSender: "s3", ToReceiver: "r3"}, {FromSender: "weg", ToReceiver: "r3"}},
	}
	mon := map[string]Monitor{"a": {Status: "Healthy"}, "b": {Status: "Unhealthy", Message: "x"}}
	red := []netstat.Essence{{NodeID: "a", Essence: "video", State: "SingleA"}, {NodeID: "weg", Essence: "video", State: "Protected"}}
	status := "Healthy"
	var changes []Change
	c := &Collector{
		Graph:      func(context.Context) graph.Graph { return g },
		Monitors:   func(context.Context, []string) map[string]Monitor { mon["a"] = Monitor{Status: status}; return mon },
		Redundancy: func() []netstat.Essence { return red },
		Hosts:      func([]string) map[string]string { return map[string]string{"a": "h1"} },
		OnChange:   func(ch Change) { changes = append(changes, ch) },
	}
	t0 := time.Unix(100, 0)
	c.Refresh(context.Background(), t0)
	v := c.Snapshot()
	if len(v.Flows) != 4 || v.Counts[OK] != 1 || v.Counts[Bad] != 1 || v.Counts[Degraded] != 1 || v.Counts[Unmeasured] != 1 || v.Unprotected != 1 || len(changes) != 0 {
		t.Fatalf("%+v", v)
	}
	if v.Flows[0].State != Bad || v.Flows[0].Path != "srt" || v.Flows[3].State != Unmeasured || v.Flows[3].Path != "rtp" {
		t.Fatalf("Reihenfolge/Weg: %+v", v.Flows)
	}
	status = "PartiallyHealthy"
	c.Refresh(context.Background(), t0.Add(time.Minute))
	if len(changes) != 1 || changes[0].Previous != OK || changes[0].Flow.ToHost != "h1" || !changes[0].Flow.Since.Equal(t0.Add(time.Minute)) {
		t.Fatalf("%+v", changes)
	}
	for _, f := range c.Snapshot().Flows {
		if f.ID == "r2" && !f.Since.Equal(t0) {
			t.Fatal("unveränderter Zustand behält seinen Beginn")
		}
	}
}

func TestReaders(t *testing.T) {
	g := graph.Graph{
		Nodes: []graph.Node{
			{ID: "src", Outputs: []graph.Port{{ID: "s1", Transport: "urn:x-nmos:transport:mxl"}}},
			{ID: "a", Inputs: []graph.Port{{ID: "r1"}}},
		},
		Edges: []graph.Edge{{FromSender: "s1", ToReceiver: "r1"}},
	}
	sample := ReaderSample{ReserveMs: 20, Late: 5, Dropped: 2}
	monitor := ""
	c := &Collector{
		Graph:      func(context.Context) graph.Graph { return g },
		Monitors:   func(context.Context, []string) map[string]Monitor { return map[string]Monitor{"a": {Status: monitor}} },
		Redundancy: func() []netstat.Essence { return nil },
		Hosts:      func([]string) map[string]string { return nil },
		Readers: func(_ context.Context, refs []ReaderRef) map[string]ReaderSample {
			if len(refs) != 1 || refs[0] != (ReaderRef{"r1", "src", "s1", "a"}) {
				t.Fatalf("refs %+v", refs)
			}
			return map[string]ReaderSample{"r1": sample}
		},
	}
	state := func() string {
		c.Refresh(context.Background(), time.Unix(1, 0))
		return c.Snapshot().Flows[0].State
	}
	if s := state(); s != OK { // erste Erhebung: alte Zählerstände zählen nicht
		t.Fatal("erste:", s)
	}
	sample.Late = 6
	if s := state(); s != Degraded {
		t.Fatal("spät:", s)
	}
	sample.Dropped = 3
	if s := state(); s != Bad {
		t.Fatal("verloren:", s)
	}
	if s := state(); s != OK {
		t.Fatal("erholt:", s)
	}
	sample.ReserveMs = -1
	if s := state(); s != Degraded {
		t.Fatal("Reserve:", s)
	}
	sample.ReserveMs, monitor = 5, "Unhealthy"
	if s := state(); s != Bad {
		t.Fatal("Monitor gilt weiter:", s)
	}
}
