package trends

import (
	"testing"
	"time"
)

func TestBandsNeedSevenDays(t *testing.T) {
	now := time.Date(2026, 3, 20, 12, 30, 0, 0, time.UTC)
	var pts []Point
	for d := 2; d < 7; d++ {
		pts = append(pts, Point{T: now.Truncate(time.Hour).AddDate(0, 0, -d), Avg: 50})
	}
	if b := Bands(pts, now.Add(-time.Minute), now, now); len(b) != 0 {
		t.Fatalf("zu wenig Tage: %+v", b)
	}
	for d := 7; d < 12; d++ {
		pts = append(pts, Point{T: now.Truncate(time.Hour).AddDate(0, 0, -d), Avg: 50})
	}
	b := Bands(pts, now.Add(-time.Minute), now, now)
	if len(b) != 1 || b[0].Median != 50 || b[0].Low != 50 || b[0].High != 50 {
		t.Fatalf("%+v", b)
	}
}
