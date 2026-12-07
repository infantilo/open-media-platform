package review

import "testing"

func TestDecideClipInfo(t *testing.T) {
	tl := &Timeline{Rate: Rate{Num: 25, Den: 1}, DurationFrames: 25 * 600, StartFrames: 25 * 36000}
	conform := &Conform{Segments: []Segment{{Order: 2, Label: "Teil 2", In: 500, Out: 750}, {Order: 1, Label: "Teil 1", In: 0, Out: 250}}}

	if ci := DecideClipInfo(Item{AssetID: "a"}, conform); ci.Problem == "" || ci.DurationMs != 0 || len(ci.Segments) != 0 {
		t.Fatalf("ohne Timeline: %+v", ci)
	}
	if ci := DecideClipInfo(Item{AssetID: "a", Timeline: tl}, nil); ci.DurationMs != 600_000 || ci.StartTcMs != 36_000_000 || ci.Problem == "" {
		t.Fatalf("ohne Freigabe: %+v", ci)
	}
	ci := DecideClipInfo(Item{AssetID: "a", Timeline: tl}, conform)
	if ci.Problem != "" || len(ci.Segments) != 2 {
		t.Fatalf("mit Segmenten: %+v", ci)
	}
	// Nummerierung nach Reihenfolge, wie DecideMarks
	if s := ci.Segments[1]; s.Number != 2 || s.Label != "Teil 2" || s.SomMs != 20_000 || s.EomMs != 30_000 {
		t.Fatalf("Segment 2: %+v", s)
	}
	m := DecideMarks(tl, conform, 2, 0)
	if *m.SomMs != ci.Segments[1].SomMs || *m.EomMs != ci.Segments[1].EomMs {
		t.Fatalf("Abweichung zu DecideMarks: %+v / %+v", m, ci.Segments[1])
	}
}
