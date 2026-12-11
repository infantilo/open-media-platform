package cloud

import (
	"testing"
	"time"
)

type noReservations struct{ ReservationStore }

func (noReservations) List(time.Time, time.Time) ([]Reservation, error) { return []Reservation{}, nil }

func TestScheduledReservations(t *testing.T) {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s := ScheduledReservations{ReservationStore: noReservations{}, Rules: map[string]map[string]int{"burst": {"Abend": 2}},
		Runs: func(time.Time, time.Time) ([]Run, error) {
			return []Run{
				{WorkflowID: "a", Name: "Abend", Start: now.Add(time.Minute)},
				{WorkflowID: "b", Name: "Ohne Regel", Start: now.Add(time.Minute)},
				{WorkflowID: "a", Name: "Abend", Start: now.Add(-48 * time.Hour), Stop: now.Add(-47 * time.Hour)},
			}, nil
		}}
	got, err := s.List(now, now.Add(time.Hour))
	if err != nil || len(got) != 1 {
		t.Fatalf("List = %+v, %v; want exactly one", got, err)
	}
	if got[0].HostCount != 2 || got[0].Pool != "burst" || !got[0].To.Equal(got[0].From.Add(time.Hour)) {
		t.Errorf("reservation = %+v", got[0])
	}
}
