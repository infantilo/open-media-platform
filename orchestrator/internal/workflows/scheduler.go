// D7 Teil 2 (ARCHITECTURE.md §6.2 Punkt 1): führt die Start/Stop-
// Zeitpläne eines Workflows aus (Schedule, s. types.go). Läuft als
// eigene Hintergrund-Schleife (gleiches Muster wie registry.Poller.Run/
// placement.Engine.Run), unabhängig vom HTTP-Handler.
package workflows

import (
	"context"
	"errors"
	"fmt"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
)

// tickInterval ist der Abstand zwischen zwei Scheduler-Läufen. fireWindow
// ist das Zeitfenster, innerhalb dessen ein berechneter Ist-Zeitpunkt
// noch als "gerade fällig" gilt — größer als tickInterval, damit ein
// einzelner langsamer Tick (GC-Pause, kurzzeitige Systemlast) einen
// fälligen Zeitpunkt nicht verpasst, aber klein genug, um die in
// types.go dokumentierte "verfallen lassen"-Nachhol-Regel tatsächlich
// durchzusetzen (ein nach einem Neustart Stunden alter Zeitpunkt liegt
// weit außerhalb dieses Fensters und feuert nie nachträglich).
var tickInterval = 20 * time.Second

const fireWindow = 90 * time.Second

// SchedulerLauncher ist die von Scheduler genutzte Teilmenge von
// *Service — als Interface gehalten, damit scheduler_test.go ohne einen
// vollständigen Service (Store/Launcher/Graph/…) auskommt.
type SchedulerLauncher interface {
	List() ([]Workflow, error)
	Start(ctx context.Context, id string) error
	Stop(ctx context.Context, id string, confirm bool) error
	persistSchedule(wf Workflow) error
}

// Scheduler wertet bei jedem Tick die Schedules aller Workflows aus und
// löst fällige Start()/Stop()-Aufrufe aus.
type Scheduler struct {
	svc SchedulerLauncher
	now func() time.Time // Test-Seam, Default time.Now
	// Alert meldet einen gescheiterten oder verpassten Termin; nil = nur Log.
	Alert func(workflowID, name, message string)
	// retryEvery: Abstand der Wiederholungen nach einem Fehler.
	retryEvery time.Duration
	missed     map[string]bool // schon gemeldete verpasste Termine
}

// NewScheduler erstellt einen Scheduler für svc (typischerweise
// *Service selbst — s. Service.persistSchedule).
func NewScheduler(svc SchedulerLauncher) *Scheduler {
	return &Scheduler{svc: svc, now: time.Now, retryEvery: 15 * time.Second, missed: map[string]bool{}}
}

// Run läuft bis ctx beendet wird, im tickInterval-Takt.
func (s *Scheduler) Run(ctx context.Context) {
	s.tick()

	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick()
		}
	}
}

func (s *Scheduler) tick() {
	list := s.svc.List
	if shared, ok := s.svc.(interface{ ListShared() ([]Workflow, error) }); ok {
		list = shared.ListShared // nur lesen; tickWorkflow kopiert, bevor es ändert
	}
	wfs, err := list()
	if err != nil {
		slog.Warn("workflows: scheduler: list failed", "error", err)
		return
	}

	now := s.now()
	for _, wf := range wfs {
		s.tickWorkflow(wf, now)
	}
}

// tickWorkflow markiert alle diesen Tick fälligen Schedules und
// persistiert die Markierung, BEVOR auch nur einer von ihnen tatsächlich
// feuert (Start()/Stop()) — umgekehrte Reihenfolge gegenüber der
// ursprünglichen D7-Teil-2-Fassung (dort: erst feuern, danach
// persistieren). D12 Teil 3 (ARCHITECTURE.md §19.3 Punkt 5/6): Run()
// läuft jetzt nur noch auf der aktuellen Leader-Instanz (main.go
// runWhileLeader) — das allein macht "genau einmal cluster-weit" bereits
// wasserdicht, eine zusätzliche, über raft.Apply replizierte
// Feuerzustand-Kopie wäre eine zweite Quelle für dieselbe Tatsache und
// damit unnötige Komplexität. Die verbleibende Lücke ist rein
// Crash-Timing: schlägt persistSchedule fehl oder stirbt der Prozess
// mittendrin, wird in der alten Reihenfolge trotzdem gefeuert, aber
// nichts gemerkt — der nächste Tick (auf dieser oder einer neuen
// Leader-Instanz) feuert dann ein zweites Mal (das ist exakt der
// 2026-07-18 live gefundene "einmal-Schedule feuert dreimal"-Bug,
// docs/decisions.md, hier strukturell für den verbleibenden Fall
// erneut geschlossen). Umgekehrt (Claim zuerst) fällt ein
// Crash/Persistenzfehler immer auf die sichere Seite: das Feuern wird
// verpasst statt verdoppelt — passt zur bestehenden "verfallen
// lassen"-Linie für zeitweise nicht erreichbare Zeitpunkte.
func (s *Scheduler) tickWorkflow(wf Workflow, now time.Time) {
	var due []ScheduleAction
	costCenter := ""                                                // des Start-Eintrags, der jetzt fällig ist
	wf.Definition.Schedules = slices.Clone(wf.Definition.Schedules) // die Liste stammt aus dem gemeinsamen Cache
	for i := range wf.Definition.Schedules {
		sched := &wf.Definition.Schedules[i]
		occ, ok := occurrenceAt(*sched, now)
		if !ok {
			continue
		}
		elapsed := now.Sub(occ)
		if elapsed >= fireWindow && elapsed < missedAlertWindow && (sched.LastFiredAt == nil || !sched.LastFiredAt.Equal(occ)) {
			// Verfallen, ohne je gefeuert zu haben: nicht nachholen, aber melden (Review 2026-12-23 F12).
			if key := wf.ID + "|" + string(sched.Action) + "|" + occ.String(); !s.missed[key] {
				s.missed[key] = true
				s.alert(wf.ID, wf.Name, fmt.Sprintf("Termin %s um %s verpasst", sched.Action, occ.Format("15:04")))
			}
		}
		if elapsed < 0 || elapsed >= fireWindow {
			continue // noch nicht fällig, oder verfallen (s. types.go Schedule-Doku)
		}
		if sched.LastFiredAt != nil && sched.LastFiredAt.Equal(occ) {
			continue // dieser Ist-Zeitpunkt hat bereits gefeuert
		}

		firedAt := occ
		sched.LastFiredAt = &firedAt
		due = append(due, sched.Action)
		if sched.Action == ScheduleActionStart {
			costCenter = sched.CostCenterID
		}
	}
	if len(due) == 0 {
		return
	}

	if err := s.svc.persistSchedule(wf); err != nil {
		slog.Warn("workflows: scheduler: failed to persist LastFiredAt before firing, skipping this tick (will retry next tick)", "workflow", wf.ID, "error", err)
		return
	}
	for _, action := range due {
		s.fire(wf.ID, wf.Name, action, costCenter)
	}
}

func (s *Scheduler) fire(workflowID, workflowName string, action ScheduleAction, costCenter string) {
	ctx, cancel := context.WithTimeout(WithCostCenter(WithTrigger(context.Background(), RunSourceSchedule), costCenter), registrationTimeout.Load())
	defer cancel()

	var err error
	switch action {
	case ScheduleActionStart:
		err = s.svc.Start(ctx, workflowID)
	case ScheduleActionStop:
		// confirm=true: ein zeitgesteuerter Stop überspringt confirm_stop
		// bewusst (s. Service.Stop-Doku) — die Bestätigung ist beim
		// Anlegen des Zeitplans bereits erfolgt.
		err = s.svc.Stop(ctx, workflowID, true)
	default:
		return
	}
	if err != nil {
		slog.Warn("workflows: scheduled action failed", "workflow", workflowID, "name", workflowName, "action", action, "error", err)
		// Schon im gewünschten Zustand ist kein Fehler; alles andere im Fenster wiederholen, dann alarmieren.
		if errors.Is(err, ErrNotStopped) || errors.Is(err, ErrNotRunning) {
			return
		}
		safego.Go("workflows.scheduler.retry", func() { s.retry(workflowID, workflowName, action, costCenter, err) })
		return
	}
	slog.Info("workflows: scheduled action fired", "workflow", workflowID, "name", workflowName, "action", action)
}

// missedAlertWindow: so lange nach dem Fenster wird ein nicht gefeuerter Termin noch gemeldet (danach wäre es nach
// einem langen Stillstand nur Lärm).
const missedAlertWindow = 15 * time.Minute

func (s *Scheduler) retry(workflowID, workflowName string, action ScheduleAction, costCenter string, lastErr error) {
	for deadline := time.Now().Add(fireWindow); time.Now().Before(deadline); {
		time.Sleep(s.retryEvery)
		ctx, cancel := context.WithTimeout(WithCostCenter(WithTrigger(context.Background(), RunSourceSchedule), costCenter), registrationTimeout.Load())
		if action == ScheduleActionStart {
			lastErr = s.svc.Start(ctx, workflowID)
		} else {
			lastErr = s.svc.Stop(ctx, workflowID, true)
		}
		cancel()
		if lastErr == nil || errors.Is(lastErr, ErrNotStopped) || errors.Is(lastErr, ErrNotRunning) {
			return
		}
	}
	s.alert(workflowID, workflowName, fmt.Sprintf("Termin %s gescheitert: %v", action, lastErr))
}

func (s *Scheduler) alert(workflowID, workflowName, message string) {
	slog.Error("workflows: scheduler alert", "workflow", workflowID, "name", workflowName, "message", message)
	if s.Alert != nil {
		s.Alert(workflowID, workflowName, message)
	}
}

// occurrenceAt berechnet den für "jetzt" (bzw. den heutigen Tag)
// relevanten Ist-Zeitpunkt eines Schedules — ok=false, wenn der Schedule
// für den aktuellen Tag/Wochentag gar nicht zutrifft (z. B. "weekly" an
// einem anderen Wochentag).
func occurrenceAt(sched Schedule, now time.Time) (time.Time, bool) {
	switch sched.Kind {
	case ScheduleOnce:
		if sched.At == nil {
			return time.Time{}, false
		}
		return *sched.At, true
	case ScheduleDaily:
		hh, mm, ok := parseTimeOfDay(sched.TimeOfDay)
		if !ok {
			return time.Time{}, false
		}
		return time.Date(now.Year(), now.Month(), now.Day(), hh, mm, 0, 0, now.Location()), true
	case ScheduleWeekly:
		if sched.Weekday == nil || int(now.Weekday()) != *sched.Weekday {
			return time.Time{}, false
		}
		hh, mm, ok := parseTimeOfDay(sched.TimeOfDay)
		if !ok {
			return time.Time{}, false
		}
		return time.Date(now.Year(), now.Month(), now.Day(), hh, mm, 0, 0, now.Location()), true
	default:
		return time.Time{}, false
	}
}

// parseTimeOfDay parst "HH:MM" (24h). Bewusst keine time.Parse-Nutzung
// mit vollem Zeitzonen-/Datums-Overhead — die einzigen erlaubten Werte
// sind Stunde/Minute.
func parseTimeOfDay(s string) (hour, minute int, ok bool) {
	parts := strings.SplitN(s, ":", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	hh, err1 := strconv.Atoi(parts[0])
	mm, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, 0, false
	}
	return hh, mm, true
}
