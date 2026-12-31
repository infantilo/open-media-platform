// Zeitpläne als Auslöser eines Prozesses (Kap. 124): einmalig, täglich, wöchentlich oder im festen Abstand. Verhalten wie bei den
// Zeitplänen der Workflows (internal/workflows/scheduler.go): Uhrzeit des Orchestrators, ein verpasster Zeitpunkt (Ausfall, Neustart)
// verfällt und wird nicht nachgeholt. Je Definition feuert nur die neueste veröffentlichte Version — sonst liefe ein Dateiauftrag nach
// einer Änderung doppelt. Läuft nur auf dem Leader; die Korrelations-ID je Zeitpunkt verhindert einen zweiten Start desselben Termins.
package process

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// Arten eines Zeitplans.
const (
	ScheduleOnce     = "once"
	ScheduleDaily    = "daily"
	ScheduleWeekly   = "weekly"
	ScheduleInterval = "interval"
)

// ScheduleStartedBy steht als CreatedBy an Ausführungen, die ein Zeitplan gestartet hat.
const ScheduleStartedBy = "system:schedule"

// Schedule ist ein Zeitplan innerhalb einer ProcessVersion (wie EventTrigger mit ihr versioniert).
type Schedule struct {
	Kind string `json:"kind"`
	// At: Zeitpunkt für "once" (RFC 3339).
	At *time.Time `json:"at,omitempty"`
	// TimeOfDay "HH:MM" für "daily" und "weekly".
	TimeOfDay string `json:"timeOfDay,omitempty"`
	// Weekdays für "weekly": 0 = Sonntag … 6 = Samstag.
	Weekdays []int `json:"weekdays,omitempty"`
	// EveryMinutes für "interval": 1–1440, gezählt ab Mitternacht.
	EveryMinutes int `json:"everyMinutes,omitempty"`
	// AllowOverlap: auch starten, wenn ein früherer Zeitplan-Lauf dieses Prozesses noch läuft (Standard: Termin auslassen).
	AllowOverlap bool `json:"allowOverlap,omitempty"`
	// CostCenterID: Kostenstelle der Läufe aus diesem Zeitplan (Abrechnung).
	CostCenterID string `json:"costCenterId,omitempty"`
}

func clockOf(s string) (int, int, bool) {
	h, m, ok := strings.Cut(s, ":")
	if !ok {
		return 0, 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, 0, false
	}
	return hh, mm, true
}

// Validate prüft die Angaben eines Zeitplans.
func (s Schedule) Validate() error {
	switch s.Kind {
	case ScheduleOnce:
		if s.At == nil || s.At.IsZero() {
			return fmt.Errorf("%w: schedule once needs at", ErrValidation)
		}
	case ScheduleDaily, ScheduleWeekly:
		if _, _, ok := clockOf(s.TimeOfDay); !ok {
			return fmt.Errorf("%w: schedule timeOfDay must be HH:MM, got %q", ErrValidation, s.TimeOfDay)
		}
		if s.Kind == ScheduleWeekly {
			if len(s.Weekdays) == 0 {
				return fmt.Errorf("%w: weekly schedule needs weekdays", ErrValidation)
			}
			for _, d := range s.Weekdays {
				if d < 0 || d > 6 {
					return fmt.Errorf("%w: weekday %d out of range 0-6", ErrValidation, d)
				}
			}
		}
	case ScheduleInterval:
		if s.EveryMinutes < 1 || s.EveryMinutes > 1440 {
			return fmt.Errorf("%w: interval schedule needs everyMinutes 1-1440", ErrValidation)
		}
	default:
		return fmt.Errorf("%w: unknown schedule kind %q", ErrValidation, s.Kind)
	}
	return nil
}

// LastOccurrence liefert den jüngsten Termin, der nicht nach now liegt. Gestern wird mitgeprüft, damit ein Termin kurz vor
// Mitternacht nicht verloren geht, wenn der nächste Takt erst am neuen Tag läuft.
func (s Schedule) LastOccurrence(now time.Time) (time.Time, bool) {
	switch s.Kind {
	case ScheduleOnce:
		if s.At == nil || s.At.After(now) {
			return time.Time{}, false
		}
		return *s.At, true
	case ScheduleInterval:
		if s.EveryMinutes < 1 {
			return time.Time{}, false
		}
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		step := time.Duration(s.EveryMinutes) * time.Minute
		return midnight.Add(now.Sub(midnight) / step * step), true
	case ScheduleDaily, ScheduleWeekly:
		hh, mm, ok := clockOf(s.TimeOfDay)
		if !ok {
			return time.Time{}, false
		}
		for back := 0; back <= 1; back++ {
			t := time.Date(now.Year(), now.Month(), now.Day()-back, hh, mm, 0, 0, now.Location())
			if t.After(now) || (s.Kind == ScheduleWeekly && !containsInt(s.Weekdays, int(t.Weekday()))) {
				continue
			}
			return t, true
		}
	}
	return time.Time{}, false
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

const (
	scheduleTick = 10 * time.Second
	// scheduleWindow: so lange nach dem Termin wird er noch ausgeführt; danach verfällt er.
	scheduleWindow = 90 * time.Second
)

// ScheduleRunner startet Prozesse zu ihren Zeitplänen.
type ScheduleRunner struct {
	store  *Store
	engine *Engine
	now    func() time.Time // Test-Seam
}

// NewScheduleRunner erstellt den Läufer.
func NewScheduleRunner(store *Store, engine *Engine) *ScheduleRunner {
	return &ScheduleRunner{store: store, engine: engine, now: time.Now}
}

// Run läuft bis ctx beendet wird.
func (r *ScheduleRunner) Run(ctx context.Context) {
	t := time.NewTicker(scheduleTick)
	defer t.Stop()
	for {
		r.Tick()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick wertet alle Zeitpläne einmal aus.
func (r *ScheduleRunner) Tick() {
	defs, err := r.store.ListDefinitions()
	if err != nil {
		slog.Warn("process: schedule: list definitions failed", "error", err)
		return
	}
	now := r.now()
	for _, def := range defs {
		versions, err := r.store.ListVersions(def.ID) // neueste zuerst
		if err != nil {
			slog.Warn("process: schedule: list versions failed", "definition", def.ID, "error", err)
			continue
		}
		for _, v := range versions {
			if v.Status != VersionStatusPublished {
				continue
			}
			for i, s := range v.Definition.Schedules {
				r.fire(def, v, i, s, now)
			}
			break
		}
	}
}

func (r *ScheduleRunner) fire(def ProcessDefinition, v ProcessVersion, index int, s Schedule, now time.Time) {
	at, ok := s.LastOccurrence(now)
	if !ok || now.Sub(at) >= scheduleWindow {
		return
	}
	// Ein Termin vor der Veröffentlichung gilt nicht — sonst startet „Veröffentlichen“ um 10:00:30 sofort den 10-Uhr-Lauf.
	if v.PublishedAt != nil && at.Before(*v.PublishedAt) {
		return
	}
	correlation := fmt.Sprintf("schedule:%s:%d:%d", v.ID, index, at.Unix())
	existing, err := r.store.ListExecutions(ExecutionFilter{CorrelationID: correlation})
	if err != nil || len(existing) > 0 {
		return
	}
	if !s.AllowOverlap {
		for _, status := range []string{StatusPending, StatusRunning, StatusWaiting, StatusPaused, StatusCompensating} {
			active, err := r.store.ListExecutions(ExecutionFilter{ProcessDefinitionID: def.ID, Status: status})
			if err != nil {
				return
			}
			for _, e := range active {
				if e.CreatedBy == ScheduleStartedBy {
					slog.Debug("process: schedule: previous run still active, skipping", "definition", def.ID, "execution", e.ID)
					return
				}
			}
		}
	}
	local := at.In(now.Location())
	input, _ := json.Marshal(map[string]string{
		"scheduledAt": local.Format(time.RFC3339),
		"date":        local.Format("2006-01-02"),
		"time":        local.Format("15-04"),
	})
	if _, err := r.engine.Start(CreateExecutionParams{
		ProcessDefinitionID: def.ID, ProcessVersionID: v.ID, CorrelationID: correlation, CreatedBy: ScheduleStartedBy, Input: input, CostCenterID: s.CostCenterID,
	}); err != nil {
		slog.Warn("process: schedule: start failed", "definition", def.ID, "name", def.Name, "error", err)
		return
	}
	slog.Info("process: schedule: execution started", "definition", def.ID, "name", def.Name, "at", local)
}
