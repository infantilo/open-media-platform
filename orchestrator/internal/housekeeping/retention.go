package housekeeping

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Target ist ein Löschziel: Zeilen der Tabelle, die Where erfüllen. In Where steht $1 für die Frist (Stunden oder Tage).
type Target struct{ Table, Where string }

// Policy ist eine Aufbewahrungsregel: ein Betriebswert (runtimesettings) und die Tabellen, für die er gilt.
type Policy struct {
	ID         string
	SettingKey string
	Hours      bool // Frist in Stunden statt Tagen
	Targets    []Target
}

func olderDays(col string) string  { return col + " < now() - ($1 * interval '1 day')" }
func olderHours(col string) string { return col + " < now() - ($1 * interval '1 hour')" }

// Policies: alle zeitgesteuerten Löschungen der Kern- und Modultabellen. Nutzerdaten (Workflows, Assets, Layouts,
// Definitionen, Hosts, Katalog) stehen bewusst nicht hier. Die Reihenfolge ist wichtig: abhängige Zeilen zuerst.
var Policies = []Policy{
	{ID: "audit", SettingKey: "OMP_AUDIT_RETENTION_DAYS", Targets: []Target{
		{"audit_log", olderDays("occurred_at")}, {"domain_audit_log", olderDays("occurred_at")}, {"timeline_events", olderDays("occurred_at")}}},
	{ID: "logs", SettingKey: "OMP_LOG_RETENTION_HOURS", Hours: true, Targets: []Target{{"logs", olderHours("occurred_at")}}},
	{ID: "incidents", SettingKey: "OMP_INCIDENT_RETENTION_DAYS", Targets: []Target{{"incidents", "state = 'closed' AND " + olderDays("last_seen_at")}}},
	{ID: "workflowRuns", SettingKey: "OMP_WORKFLOW_RUN_RETENTION_DAYS", Targets: []Target{{"workflow_runs", "ended_at IS NOT NULL AND " + olderDays("ended_at")}}},
	{ID: "processRuns", SettingKey: "OMP_PROCESS_EXECUTION_RETENTION_DAYS", Targets: []Target{{"process_executions",
		"completed_at IS NOT NULL AND " + olderDays("completed_at") + " AND NOT EXISTS (SELECT 1 FROM process_executions c WHERE c.parent_execution_id = process_executions.id)"}}},
	{ID: "outbox", SettingKey: "OMP_OUTBOX_RETENTION_DAYS", Targets: []Target{{"outbox_events", "dispatched_at IS NOT NULL AND " + olderDays("dispatched_at")}}},
	{ID: "tokens", SettingKey: "OMP_HOST_TOKEN_RETENTION_DAYS", Targets: []Target{
		{"host_bootstrap_tokens", olderDays("COALESCE(used_at, expires_at)") + " AND expires_at < now()"},
		{"support_access", olderDays("COALESCE(revoked_at, expires_at)")}}},
	{ID: "asrun", SettingKey: "OMP_ASRUN_RETENTION_DAYS", Targets: []Target{{"playout_asrun", olderDays("recorded_at")}}},
	{ID: "playoutJournal", SettingKey: "OMP_PLAYOUT_JOURNAL_RETENTION_DAYS", Targets: []Target{{"playout_executions", olderDays("executed_at")}}},
	{ID: "jobs", SettingKey: "OMP_JOB_RETENTION_DAYS", Targets: []Target{
		{"ingest_job_events", "job_id IN (SELECT id FROM ingest_jobs WHERE state IN ('completed','failed','cancelled') AND " + olderDays("state_since") + ")"},
		{"ingest_reservations", olderDays("t_end")},
		{"ingest_jobs", "state IN ('completed','failed','cancelled') AND " + olderDays("state_since")},
		{"file_transfers", "finished_at IS NOT NULL AND " + olderDays("finished_at")},
		{"jobrun_jobs", "state IN ('done','failed','cancelled') AND " + olderDays("updated_at")},
		{"channel_triggers", "status NOT IN ('published','scheduled') AND " + olderDays("status_at")},
		{"mcr_recordings", "stopped_at IS NOT NULL AND " + olderDays("stopped_at")}}},
}

// TableState: Bestand einer Tabelle unter einer Regel.
type TableState struct {
	Table   string `json:"table"`
	Rows    int64  `json:"rows"`
	Expired int64  `json:"expired"` // würde ein Lauf jetzt löschen
	Bytes   int64  `json:"bytes"`
}

// PolicyState: Regel samt Frist, Bestand und letztem Lauf.
type PolicyState struct {
	ID          string       `json:"id"`
	SettingKey  string       `json:"settingKey"`
	Unit        string       `json:"unit"`  // days | hours
	Value       int          `json:"value"` // 0 = nie löschen
	Tables      []TableState `json:"tables"`
	LastRun     *time.Time   `json:"lastRun,omitempty"`
	LastDeleted int64        `json:"lastDeleted"`
	LastError   string       `json:"lastError,omitempty"`
}

type lastRun struct {
	at      time.Time
	deleted int64
	err     string
}

// Runner führt die Regeln aus. Value liest die Frist bei jedem Lauf neu (Änderungen wirken ohne Neustart).
type Runner struct {
	DB    *sql.DB
	Value func(settingKey string) int
	// Before läuft vor jedem Löschlauf (z. B. letzte Ausspielung aus dem As-Run sichern).
	Before func(ctx context.Context)
	// After läuft danach (z. B. Alarm-Quittierungen).
	After func()

	mu   sync.Mutex
	run  sync.Mutex
	last map[string]lastRun
}

// missingTable: Tabellen abgeschalteter Module fehlen — kein Fehler.
func missingTable(err error) bool { return err != nil && strings.Contains(err.Error(), "42P01") }

// State liefert Bestand und fällige Zeilen je Regel.
func (r *Runner) State(ctx context.Context) []PolicyState {
	out := make([]PolicyState, 0, len(Policies))
	for _, p := range Policies {
		s := PolicyState{ID: p.ID, SettingKey: p.SettingKey, Unit: "days", Value: r.Value(p.SettingKey), Tables: []TableState{}}
		if p.Hours {
			s.Unit = "hours"
		}
		for _, t := range p.Targets {
			ts := TableState{Table: t.Table}
			err := r.DB.QueryRowContext(ctx, `SELECT count(*), pg_total_relation_size($1::regclass) FROM `+t.Table, t.Table).Scan(&ts.Rows, &ts.Bytes)
			if err != nil {
				if !missingTable(err) {
					s.LastError = err.Error()
				}
				continue
			}
			if s.Value > 0 {
				if err := r.DB.QueryRowContext(ctx, `SELECT count(*) FROM `+t.Table+` WHERE `+t.Where, s.Value).Scan(&ts.Expired); err != nil {
					s.LastError = err.Error()
				}
			}
			s.Tables = append(s.Tables, ts)
		}
		r.mu.Lock()
		if l, ok := r.last[p.ID]; ok {
			at := l.at
			s.LastRun, s.LastDeleted = &at, l.deleted
			if l.err != "" {
				s.LastError = l.err
			}
		}
		r.mu.Unlock()
		out = append(out, s)
	}
	return out
}

// ErrUnknownPolicy: unbekannte Regel.
var ErrUnknownPolicy = errors.New("unbekannte Aufbewahrungsregel")

// RunOnce führt eine Regel (only) oder alle (only == "") aus und liefert die gelöschten Zeilen je Regel.
func (r *Runner) RunOnce(ctx context.Context, only string) (map[string]int64, error) {
	r.run.Lock()
	defer r.run.Unlock()
	res := map[string]int64{}
	var firstErr error
	if r.Before != nil {
		r.Before(ctx)
	}
	found := false
	for _, p := range Policies {
		if only != "" && p.ID != only {
			continue
		}
		found = true
		v := r.Value(p.SettingKey)
		if v <= 0 {
			continue
		}
		l := lastRun{at: time.Now()}
		for _, t := range p.Targets {
			x, err := r.DB.ExecContext(ctx, `DELETE FROM `+t.Table+` WHERE `+t.Where, v)
			if err != nil {
				if missingTable(err) {
					continue
				}
				l.err = t.Table + ": " + err.Error()
				slog.Warn("housekeeping: purge failed", "table", t.Table, "error", err)
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			n, _ := x.RowsAffected()
			l.deleted += n
		}
		r.mu.Lock()
		if r.last == nil {
			r.last = map[string]lastRun{}
		}
		r.last[p.ID] = l
		r.mu.Unlock()
		res[p.ID] = l.deleted
		if l.deleted > 0 {
			slog.Info("housekeeping: purge completed", "policy", p.ID, "deleted", l.deleted)
		}
	}
	if only != "" && !found {
		return res, ErrUnknownPolicy
	}
	if r.After != nil && only == "" {
		r.After()
	}
	return res, firstErr
}

// Run führt alle Regeln nach einer kurzen Anlaufzeit und danach stündlich aus, bis ctx endet.
func (r *Runner) Run(ctx context.Context) {
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		_, _ = r.RunOnce(ctx, "")
		t.Reset(time.Hour)
	}
}
