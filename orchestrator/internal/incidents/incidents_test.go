package incidents

import (
	"context"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/why"
)

// Eine stehende Quelle mit acht Abnehmern.
func facts() why.Facts {
	f := why.Facts{Now: time.Unix(1000, 0), Nodes: []graph.Node{{ID: "src", Label: "Kamera", Health: "ok", Outputs: []graph.Port{{ID: "o"}}}}}
	for _, id := range []string{"a", "b", "c", "d", "e", "g", "h", "i"} {
		f.Nodes = append(f.Nodes, graph.Node{ID: id, Label: id, Health: "ok", Inputs: []graph.Port{{ID: id + "i"}}})
		f.Edges = append(f.Edges, graph.Edge{ID: id + "i", FromSender: "o", ToReceiver: id + "i", Media: &flowstate.Media{State: flowstate.Stalled}})
	}
	return f
}

func TestOneCasePerCauseWithOpenCloseAndReopen(t *testing.T) {
	findings := Collect(facts())
	if len(findings) != 1 || findings[0].Root != "src" || len(findings[0].Affected) != 8 {
		t.Fatalf("%+v", findings)
	}
	var tr Tracker
	var cases []Incident
	now := time.Unix(1000, 0)
	step := func(after time.Duration, f []Finding) []Incident {
		now = now.Add(after)
		save := tr.Step(now, cases, f)
		for _, s := range save {
			if s.ID == 0 {
				s.ID = int64(len(cases) + 1)
				cases = append(cases, s)
			} else {
				cases[s.ID-1] = s
			}
		}
		return save
	}
	if len(step(0, findings)) != 0 {
		t.Fatal("zu früh")
	}
	step(openAfter, findings)
	if len(cases) != 1 || cases[0].State != Open {
		t.Fatalf("%+v", cases)
	}
	step(5*time.Second, nil)
	if cases[0].State != Recovering {
		t.Fatalf("%+v", cases[0])
	}
	step(closeAfter, nil)
	if cases[0].State != Closed {
		t.Fatalf("%+v", cases[0])
	}
	step(time.Minute, findings)
	step(openAfter, findings)
	if len(cases) != 1 || cases[0].State != Open || cases[0].Occurrences != 2 {
		t.Fatalf("%+v", cases)
	}
	// Von Hand geschlossen bleibt zu, solange die Störung ununterbrochen besteht.
	cases[0].State, cases[0].ClosedBy = Closed, "admin"
	for range 30 {
		step(TickEvery, findings)
	}
	if len(cases) != 1 || cases[0].State != Closed {
		t.Fatalf("%+v", cases)
	}
}

func TestStoreKeepsCasesEntriesAndFeedback(t *testing.T) {
	ctx := context.Background()
	db := dbtest.Open(t)
	if _, err := db.Exec(`TRUNCATE incidents CASCADE`); err != nil {
		t.Fatal(err)
	}
	s := NewStore(db)
	i := Incident{Rule: "source-stalled", Root: "n", State: Open, Severity: "error", OpenedAt: time.Now(), LastSeenAt: time.Now(), Occurrences: 1,
		Affected: []string{"x"}, Result: map[string]why.Result{"de": {Headline: "h"}}}
	id, err := s.Save(ctx, i)
	if err != nil {
		t.Fatal(err)
	}
	for _, helped := range []bool{false, true} {
		if err := s.AddEntry(ctx, id, Entry{Actor: "u", Kind: "step", Data: map[string]any{"helped": helped}}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Get(ctx, id)
	entries, _ := s.Entries(ctx, id)
	fb, ferr := s.FeedbackByRule(ctx)
	if err != nil || ferr != nil || got.Result["de"].Headline != "h" || len(entries) != 2 || fb["source-stalled"] != (Feedback{1, 1}) {
		t.Fatal(got, entries, fb, err, ferr)
	}
}
