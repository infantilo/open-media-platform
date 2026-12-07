package newscut

import "testing"

func TestProgressPct(t *testing.T) {
	for _, c := range []struct {
		line string
		pct  int
		ok   bool
	}{
		{"out_time_us=5000000", 50, true},
		{"out_time_ms=2500000", 25, true},
		{"out_time_us=20000000", 99, true}, // nie 100 vor dem Ende von ffmpeg
		{"out_time_us=N/A", 0, false},
		{"frame=12", 0, false},
		{"progress=continue", 0, false},
	} {
		pct, ok := progressPct(c.line, 10)
		if pct != c.pct || ok != c.ok {
			t.Errorf("%q → %d,%v; want %d,%v", c.line, pct, ok, c.pct, c.ok)
		}
	}
}
