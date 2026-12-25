package linetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
)

func ports(prefix string) []graph.Port {
	return []graph.Port{{ID: prefix + "v", Format: "urn:x-nmos:format:video"}, {ID: prefix + "a", Format: "urn:x-nmos:format:audio"}}
}

type fake struct {
	g       graph.Graph
	stopped int
}

func (f *fake) StartType(nodeType, _, _ string) (string, error) {
	n := graph.Node{ID: nodeType, InstanceID: nodeType}
	if nodeType == sourceType {
		n.Outputs = ports("src")
	} else {
		n.Inputs = ports("scope")
	}
	f.g.Nodes = append(f.g.Nodes, n)
	return nodeType, nil
}
func (f *fake) Graph(context.Context) graph.Graph { return f.g }
func (f *fake) Connect(_ context.Context, a, b string) error {
	f.g.Edges = append(f.g.Edges, graph.Edge{ID: b, FromSender: a, ToReceiver: b})
	return nil
}
func (f *fake) Set(context.Context, string, string, any) error               { return nil }
func (f *fake) Invoke(context.Context, string, string, map[string]any) error { return nil }
func (f *fake) Get(_ context.Context, _, p string) (any, error) {
	return map[string]any{"avMarkerState": "gemessen", "avMarkerOffsetMs": 3.0, "testSignalLatencyMs": 80.0, "avMarkerSamples": 9.0}[p], nil
}

func setup(onAir bool) (*fake, *Tester) {
	f := &fake{g: graph.Graph{Nodes: []graph.Node{{ID: "n", Label: "Delay", Inputs: ports("i"), Outputs: ports("o")}}}}
	return f, &Tester{Platform: f, OnAir: func([]string) bool { return onAir }, Adopt: func(context.Context, string) error { return nil },
		Release: func(context.Context, string) error { f.stopped++; return nil },
		Pause:   func(context.Context, time.Duration) error { return nil }}
}

func TestMeasuresAndCleansUp(t *testing.T) {
	f, tester := setup(false)
	r, err := tester.Run(context.Background(), Request{Entry: "n", Exit: "n"}, f)
	if err != nil || !r.Arrived || *r.OffsetMs != 3 || *r.LatencyMs != 80 || r.Samples != 9 || f.stopped != 2 {
		t.Fatalf("%+v %v stopped=%d", r, err, f.stopped)
	}
}

func TestRefusesOnAirAndOccupiedInput(t *testing.T) {
	f, tester := setup(true)
	if _, err := tester.Run(context.Background(), Request{Entry: "n", Exit: "n"}, f); !errors.Is(err, ErrOnAir) || f.stopped != 0 {
		t.Fatal(err)
	}
	f, tester = setup(false)
	f.g.Edges = []graph.Edge{{FromSender: "x", ToReceiver: "iv"}}
	if _, err := tester.Run(context.Background(), Request{Entry: "n", Exit: "n"}, f); !errors.Is(err, ErrOccupied) {
		t.Fatal(err)
	}
}
