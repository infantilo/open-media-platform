package series

import (
	"testing"
	"time"
)

func TestFineMinuteGapsAndPrune(t *testing.T) {
	s := NewStore()
	start := time.Unix(1_000_000-1_000_000%60, 0)
	at := func(sec int) time.Time { return start.Add(time.Duration(sec) * time.Second) }
	for _, p := range []struct{ sec, v int }{{0, 10}, {10, 20}, {20, 30}, {90, 40}} {
		s.Add("node:a", "rate", "A", "1/s", float64(p.v), at(p.sec))
	}
	id := ID{"node:a", "rate"}
	d, ok := s.Query(id, at(0), at(100), at(100))
	if !ok || d.Step != 10 || len(d.Points) != 4 || len(d.Gaps) != 1 || d.Gaps[0] != [2]int64{at(20).Unix(), at(90).Unix()} {
		t.Fatalf("%+v", d)
	}
	m, _ := s.Query(id, at(-3*3600), at(100), at(100))
	if m.Step != 60 || len(m.Points) != 2 || m.Points[0][1] != 20 || m.Points[0][2] != 10 || m.Points[0][3] != 30 {
		t.Fatalf("%+v", m)
	}
	if len(s.List("node:")) != 1 || len(s.List("host:")) != 0 {
		t.Fatal(s.List())
	}
	s.Prune(at(0).Add(Keep + time.Hour))
	if len(s.List()) != 0 {
		t.Fatal("nicht entfernt")
	}
}
