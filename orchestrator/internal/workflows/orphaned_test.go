package workflows

import (
	"testing"
	"time"
)

func TestOrphanedTransition(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	led := func(d time.Duration) *time.Time { v := ago(d); return &v }
	for name, c := range map[string]struct {
		updated, started time.Time
		led              *time.Time
		want             bool
	}{
		"from before this process":       {ago(time.Hour / 60), ago(30 * time.Second), nil, true},
		"own, recent":                    {ago(time.Second), ago(time.Hour), led(time.Minute), false},
		"previous leader, grace running": {ago(8 * time.Second), ago(time.Hour), led(5 * time.Second), false},
		"previous leader, grace over":    {ago(30 * time.Second), ago(time.Hour), led(15 * time.Second), true},
		"long without progress":          {ago(11 * time.Minute), ago(time.Hour), led(12 * time.Minute), true},
	} {
		if got := orphaned(c.updated, c.started, c.led, now); got != c.want {
			t.Errorf("%s: orphaned = %v, want %v", name, got, c.want)
		}
	}
}
