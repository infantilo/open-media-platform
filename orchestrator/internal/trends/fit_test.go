package trends

import (
	"testing"
	"time"
)

func TestFit(t *testing.T) {
	if f := EvaluateFit(nil, 10, true); f.Verdict != "unknown" || f.Confidence != "none" {
		t.Fatal(f)
	}
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var pts []Point
	for d := range 15 {
		pts = append(pts, Point{T: day.AddDate(0, 0, d), Max: 20})
	}
	for host, want := range map[float64]string{10: "ok", 60: "tight", 75: "over"} {
		if f := EvaluateFit(pts, host, true); f.Verdict != want || f.Confidence != "good" || f.NeedCPU != 20 || f.Days != 15 {
			t.Fatal(host, f)
		}
	}
}
