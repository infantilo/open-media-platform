package review

import "testing"

func TestDecideMarks(t *testing.T) {
	tl := &Timeline{Rate: Rate{Num: 25, Den: 1}, DurationFrames: 25 * 600, StartFrames: 25 * 36000} // ab 10:00:00:00
	conform := &Conform{Segments: []Segment{{Order: 2, In: 500, Out: 750}, {Order: 1, In: 0, Out: 250}}}

	if m := DecideMarks(nil, nil, 0, 0); m.SomMs != nil || m.Problem != "" {
		t.Fatalf("ganze Datei: %+v", m)
	}
	if m := DecideMarks(tl, nil, 0, 36_000_000); m.SomMs == nil || *m.SomMs != 0 || m.EomMs != nil {
		t.Fatalf("SOM = Dateianfang: %+v", m)
	}
	if m := DecideMarks(tl, nil, 0, 36_010_000); m.SomMs == nil || *m.SomMs != 10_000 {
		t.Fatalf("SOM in der Datei: %+v", m)
	}
	if m := DecideMarks(tl, nil, 0, 1_000); m.Problem == "" {
		t.Fatalf("SOM vor der Datei: %+v", m)
	}
	m := DecideMarks(tl, conform, 2, 0)
	if m.SomMs == nil || *m.SomMs != 20_000 || *m.EomMs != 30_000 {
		t.Fatalf("Segment 2: %+v", m)
	}
	for _, bad := range []Marks{DecideMarks(tl, conform, 3, 0), DecideMarks(tl, nil, 1, 0), DecideMarks(nil, conform, 1, 0)} {
		if bad.Problem == "" || bad.SomMs != nil {
			t.Fatalf("fehlendes Segment: %+v", bad)
		}
	}
}
