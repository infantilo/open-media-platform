package timeline

import (
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/logbus"
)

type aroundLogs struct{ filter logbus.Filter }

func (f *aroundLogs) Query(q logbus.Filter) ([]logbus.Entry, error) {
	f.filter = q
	return []logbus.Entry{{ID: 1, OccurredAt: q.Since.Add(2 * time.Second), Level: "warn", Message: "spät", NodeID: "n1"}}, nil
}

func TestAroundMergesAscendingWithWarnings(t *testing.T) {
	from := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	logs := &aroundLogs{}
	src := Sources{Logs: logs, AsRun: func(a, _ time.Time) ([]Item, error) {
		return []Item{{ID: "r1", At: a.Add(time.Second), Source: "asrun"}}, nil
	}, LogSince: func() (time.Time, bool) { return from, true }}
	res, err := src.Around(from, from.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 || res.Items[0].ID != "r1" || res.Items[1].Severity != SevWarn {
		t.Fatalf("items: %+v", res.Items)
	}
	if len(logs.filter.Levels) != 2 || res.LogSince == nil || res.History == nil {
		t.Fatalf("filter %+v, res %+v", logs.filter, res)
	}
}
