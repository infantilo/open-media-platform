package process

import (
	"testing"
	"time"
)

func TestScheduleLastOccurrence(t *testing.T) {
	loc := time.FixedZone("x", 3600)
	at := func(day, h, m, s int) time.Time { return time.Date(2026, 12, day, h, m, s, 0, loc) } // 22.12.2026 = Dienstag
	once := at(22, 10, 0, 0)
	cases := []struct {
		name string
		s    Schedule
		now  time.Time
		want time.Time
		ok   bool
	}{
		{"once future", Schedule{Kind: ScheduleOnce, At: &once}, at(22, 9, 0, 0), time.Time{}, false},
		{"once past", Schedule{Kind: ScheduleOnce, At: &once}, at(22, 10, 0, 30), once, true},
		{"daily today", Schedule{Kind: ScheduleDaily, TimeOfDay: "02:00"}, at(22, 2, 0, 5), at(22, 2, 0, 0), true},
		{"daily before", Schedule{Kind: ScheduleDaily, TimeOfDay: "02:00"}, at(22, 1, 0, 0), at(21, 2, 0, 0), true},
		{"daily over midnight", Schedule{Kind: ScheduleDaily, TimeOfDay: "23:59"}, at(23, 0, 0, 10), at(22, 23, 59, 0), true},
		{"weekly match", Schedule{Kind: ScheduleWeekly, TimeOfDay: "08:30", Weekdays: []int{2}}, at(22, 8, 30, 1), at(22, 8, 30, 0), true},
		{"weekly other day", Schedule{Kind: ScheduleWeekly, TimeOfDay: "08:30", Weekdays: []int{5}}, at(22, 9, 0, 0), time.Time{}, false},
		{"interval", Schedule{Kind: ScheduleInterval, EveryMinutes: 15}, at(22, 10, 44, 59), at(22, 10, 30, 0), true},
	}
	for _, c := range cases {
		got, ok := c.s.LastOccurrence(c.now)
		if ok != c.ok || (ok && !got.Equal(c.want)) {
			t.Errorf("%s: got %v %v, want %v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestScheduleValidate(t *testing.T) {
	bad := []Schedule{
		{}, {Kind: ScheduleOnce}, {Kind: ScheduleDaily, TimeOfDay: "24:00"}, {Kind: ScheduleDaily, TimeOfDay: "8"},
		{Kind: ScheduleWeekly, TimeOfDay: "08:00"}, {Kind: ScheduleWeekly, TimeOfDay: "08:00", Weekdays: []int{7}},
		{Kind: ScheduleInterval}, {Kind: ScheduleInterval, EveryMinutes: 1441},
	}
	for _, s := range bad {
		if s.Validate() == nil {
			t.Errorf("%+v: expected error", s)
		}
	}
	def := Definition{Steps: []Step{{ID: "a", Type: StepTypeWait}}, StartStepID: "a", Schedules: []Schedule{{Kind: "x"}}}
	if def.Validate() == nil {
		t.Error("definition with invalid schedule accepted")
	}
}
