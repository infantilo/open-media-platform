package workflows

import "time"

// ScheduledRun ist ein laut Zeitplan anstehender Lauf: Start und der nächste geplante Stop (Stop leer = keiner geplant).
type ScheduledRun struct {
	WorkflowID string
	Name       string
	Start      time.Time
	Stop       time.Time
}

// ScheduledRuns liefert alle Zeitplan-Starts in [from, to). Rein lesend; ausgelöst wird weiter nur vom Scheduler.
func (s *Service) ScheduledRuns(from, to time.Time) ([]ScheduledRun, error) {
	wfs, err := s.ListShared()
	if err != nil {
		return nil, err
	}
	var out []ScheduledRun
	for _, wf := range wfs {
		out = append(out, scheduledRuns(wf, from, to)...)
	}
	return out, nil
}

func scheduledRuns(wf Workflow, from, to time.Time) []ScheduledRun {
	var out []ScheduledRun
	for _, start := range occurrences(wf.Definition.Schedules, ScheduleActionStart, from, to) {
		run := ScheduledRun{WorkflowID: wf.ID, Name: wf.Name, Start: start}
		for _, stop := range occurrences(wf.Definition.Schedules, ScheduleActionStop, start.Add(time.Second), start.AddDate(0, 0, 8)) {
			if run.Stop.IsZero() || stop.Before(run.Stop) {
				run.Stop = stop
			}
		}
		out = append(out, run)
	}
	return out
}

// occurrences rechnet die Zeitpunkte aller Zeitpläne einer Aktion in [from, to) aus, tageweise in Ortszeit.
func occurrences(schedules []Schedule, action ScheduleAction, from, to time.Time) []time.Time {
	var out []time.Time
	for _, sched := range schedules {
		if sched.Action != action {
			continue
		}
		if sched.Kind == ScheduleOnce {
			if sched.At != nil && !sched.At.Before(from) && sched.At.Before(to) {
				out = append(out, *sched.At)
			}
			continue
		}
		local := from.Local()
		for day := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, local.Location()); day.Before(to.Add(24 * time.Hour)); day = day.AddDate(0, 0, 1) {
			if t, ok := occurrenceAt(sched, day); ok && !t.Before(from) && t.Before(to) {
				out = append(out, t)
			}
		}
	}
	return out
}
