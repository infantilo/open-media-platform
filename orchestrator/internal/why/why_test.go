package why

import (
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/problems"
)

// chain baut A → B → C …; states[i] ist die Leitung in den Node i+1.
func chain(states ...string) Facts {
	f := Facts{Now: time.Unix(1000, 0)}
	for i := range len(states) + 1 {
		id := string(rune('A' + i))
		n := graph.Node{ID: id, Label: id, Health: "ok", Outputs: []graph.Port{{ID: id + "o"}}}
		if i > 0 {
			n.Inputs = []graph.Port{{ID: id + "i"}}
			f.Edges = append(f.Edges, graph.Edge{ID: id + "i", FromSender: string(rune('A'+i-1)) + "o", ToReceiver: id + "i",
				Media: &flowstate.Media{State: states[i-1], Since: time.Unix(900, 0)}})
		}
		f.Nodes = append(f.Nodes, n)
	}
	return f
}

func TestFindsFirstPlaceWhereInputFlowsButOutputDoesNot(t *testing.T) {
	f := chain(flowstate.Flowing, flowstate.Stalled, flowstate.Stalled, flowstate.Stalled, flowstate.Stalled)
	f.Changes = []Change{{At: time.Unix(880, 0), Kind: "edge.added", Subject: "Bi"}, {At: time.Unix(880, 0), Kind: "edge.added", Subject: "anderswo"}}
	r := Explain(f, "F", "de")
	if r.Rule != "source-stalled" || r.Root != "B" || len(r.Chain) != 5 || r.Chain[0].NodeID != "B" || len(r.Changes) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestRules(t *testing.T) {
	cases := map[string]Facts{
		"healthy":        chain(flowstate.Flowing),
		"idle-no-reader": chain(flowstate.Idle),
		"unmeasured":     chain(flowstate.Unmeasured),
		"no-writer":      chain(flowstate.NoWriter),
		"never-started":  chain(flowstate.Waiting),
		"source-slow":    chain(flowstate.Degraded),
	}
	for want, f := range cases {
		if r := Explain(f, "B", "en"); r.Rule != want {
			t.Errorf("%s: %+v", want, r)
		}
	}
	lost := chain(flowstate.Flowing)
	lost.Edges[0].Media.Lost, lost.Edges[0].Media.Losing = 9, true
	past := chain(flowstate.Flowing)
	past.Edges[0].Media.Lost = 9
	if r := Explain(past, "B", "de"); r.Rule != "healthy" {
		t.Errorf("vergangener Verlust: %+v", r)
	}
	rejected := chain(flowstate.Rejected)
	rejected.Nodes[1].Problems = []problems.Problem{{Port: "Bi", Message: "Größe passt nicht"}}
	dead := chain(flowstate.Stalled)
	dead.Nodes[0].Health = "error"
	lonely := chain(flowstate.Flowing)
	lonely.Edges = nil
	for want, f := range map[string]Facts{"loss-in-node": lost, "format-rejected": rejected, "node-unhealthy": dead, "not-connected": lonely} {
		if r := Explain(f, "B", "de"); r.Rule != want {
			t.Errorf("%s: %+v", want, r)
		}
	}
	if r := Explain(chain(), "weg", "de"); r.Rule != "node-gone" {
		t.Errorf("%+v", r)
	}
}

func TestLoopEndsAndTextsAreComplete(t *testing.T) {
	f := chain(flowstate.Stalled)
	f.Nodes[0].Inputs = []graph.Port{{ID: "Ai"}}
	f.Edges = append(f.Edges, graph.Edge{ID: "Ai", FromSender: "Bo", ToReceiver: "Ai", Media: &flowstate.Media{State: flowstate.Stalled}})
	if r := Explain(f, "B", "de"); r.Rule != "loop" {
		t.Fatalf("%+v", r)
	}
	for rule, byLang := range texts {
		for _, l := range []string{"de", "en"} {
			if byLang[l].headline == "" || byLang[l].cause == "" || len(byLang[l].steps) != len(byLang["de"].steps) {
				t.Errorf("%s/%s unvollständig", rule, l)
			}
		}
	}
}

func TestFullSharedMemoryExplainsBrokenFlows(t *testing.T) {
	f := chain(flowstate.Stalled)
	f.ShmPercent = 95
	if r := Explain(f, "B", "de"); r.Rule != "shm-full" {
		t.Fatalf("%+v", r)
	}
	ok := chain(flowstate.Flowing)
	ok.ShmPercent = 95
	if r := Explain(ok, "B", "de"); r.Rule != "healthy" {
		t.Fatalf("%+v", r)
	}
}

func TestHintsNameTheStationWhereItStarts(t *testing.T) {
	f := chain(flowstate.Flowing, flowstate.Flowing)
	v := func(node, dir string, still, silent bool) PortHint {
		return PortHint{Node: node, Dir: dir, Video: true, Audio: true, Still: still, Silent: silent}
	}
	// A → B → C: das Bild steht schon an der Quelle, der Ton geht bei B verloren.
	h := Hints(f, []PortHint{v("A", "out", true, false), v("B", "in", true, false), v("B", "out", true, true), v("C", "in", true, true)}, "C", "de")
	if len(h) != 2 || !strings.HasPrefix(h[0], "A zeigt") || !strings.HasPrefix(h[1], "Ab B ist kein Ton") {
		t.Fatalf("%q", h)
	}
	// Ohne Messung am Eingang keine Aussage, wo es entsteht.
	if h := Hints(f, []PortHint{v("B", "out", true, false)}, "C", "en"); len(h) != 0 {
		t.Fatalf("%q", h)
	}
}
