package cloud

import (
	"fmt"
	"log/slog"
	"sort"
	"time"
)

// Run ist ein laut Workflow-Zeitplan anstehender Lauf (Stop leer = kein Stop geplant).
type Run struct {
	WorkflowID string
	Name       string
	Start      time.Time
	Stop       time.Time
}

const (
	scheduledPrefix = "schedule:"
	// Ohne geplanten Stop gilt das Fenster so lange; danach hält die laufende Last den Host (abgebaut wird nur im Leerlauf).
	scheduledDefault  = time.Hour
	scheduledLookBack = 7 * 24 * time.Hour
)

// ScheduledReservations ergänzt die gespeicherten Reservierungen um die aus Workflow-Zeitplänen abgeleiteten.
// Rules: Pool → Workflow (ID oder Name) → benötigte Hosts. Nur dort Genanntes kostet Geld.
type ScheduledReservations struct {
	ReservationStore
	Rules map[string]map[string]int
	Runs  func(from, to time.Time) ([]Run, error)
}

// List liefert gespeicherte und abgeleitete Reservierungen, die [from, to) berühren.
func (s ScheduledReservations) List(from, to time.Time) ([]Reservation, error) {
	out, err := s.ReservationStore.List(from, to)
	if err != nil {
		return nil, err
	}
	runs, err := s.Runs(from.Add(-scheduledLookBack), to)
	if err != nil {
		// Die von Hand angelegten Reservierungen gelten auch dann.
		slog.Warn("cloud: reading workflow schedules failed", "error", err)
		return out, nil
	}
	for pool, byWorkflow := range s.Rules {
		for _, r := range runs {
			n := byWorkflow[r.WorkflowID]
			if n == 0 {
				n = byWorkflow[r.Name]
			}
			end := r.Stop
			if end.IsZero() {
				end = r.Start.Add(scheduledDefault)
			}
			if n <= 0 || !end.After(from) || !r.Start.Before(to) {
				continue
			}
			out = append(out, Reservation{ID: fmt.Sprintf("%s%s:%s:%d", scheduledPrefix, pool, r.WorkflowID, r.Start.Unix()), Pool: pool, HostCount: n,
				From: r.Start, To: end, Note: "⏱ " + r.Name, CreatedBy: "schedule", CreatedAt: r.Start})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].From.Before(out[j].From) })
	return out, nil
}
