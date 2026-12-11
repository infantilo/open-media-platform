package workflows

import (
	"testing"
	"time"
)

func TestScheduledRunsDailyWithStop(t *testing.T) {
	wf := Workflow{ID: "w", Name: "Abend"}
	wf.Definition.Schedules = []Schedule{
		{Kind: ScheduleDaily, Action: ScheduleActionStart, TimeOfDay: "22:00"},
		{Kind: ScheduleDaily, Action: ScheduleActionStop, TimeOfDay: "01:00"},
	}
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.Local)
	runs := scheduledRuns(wf, from, from.AddDate(0, 0, 2))
	if len(runs) != 2 {
		t.Fatalf("runs = %+v, want 2", runs)
	}
	// Stop nach Mitternacht gehört zum Lauf des Vorabends.
	want := time.Date(2026, 3, 2, 1, 0, 0, 0, time.Local)
	if !runs[0].Stop.Equal(want) {
		t.Errorf("stop = %v, want %v", runs[0].Stop, want)
	}
}
