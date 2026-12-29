package alertsink

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/opsmetrics"
	"log/slog"
	"sort"
	"time"
)

// Zustellung über die Datenbank (Kap. 148). Ohne Outbox (Tests, Werkzeuge) bleibt es bei der Warteschlange im Speicher.

// Pending ist ein noch nicht vollständig zugestellter Alarm.
type Pending struct {
	ID                    int64
	Alert                 Alert
	Rank, Attempts        int
	WebhookDone, MailDone bool
	Age                   time.Duration
}

// Outbox hält Alarme, bis sie zugestellt sind.
type Outbox interface {
	// Add speichert einen Alarm; derselbe Schlüssel wird nur einmal angenommen (auch von zwei Mitgliedern).
	Add(ctx context.Context, key string, rank int, a Alert) error
	// Claim liefert fällige Alarme, dringende zuerst, und sperrt sie für lease gegen andere Mitglieder.
	Claim(ctx context.Context, limit int, lease time.Duration) ([]Pending, error)
	// Save hält den Stand nach einem Zustellversuch fest; done beendet die Zustellung.
	Save(ctx context.Context, p Pending, done bool, retryIn time.Duration) error
	// Purge entfernt erledigte Alarme, die älter sind als age.
	Purge(ctx context.Context, age time.Duration) error
}

// SQLOutbox ist die Outbox in PostgreSQL (Migration 0078).
type SQLOutbox struct{ DB *sql.DB }

func (o SQLOutbox) Add(ctx context.Context, key string, rank int, a Alert) error {
	body, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = o.DB.ExecContext(ctx, `INSERT INTO alert_outbox (dedupe_key, rank, alert) VALUES ($1, $2, $3) ON CONFLICT (dedupe_key) DO NOTHING`, key, rank, body)
	return err
}

func (o SQLOutbox) Claim(ctx context.Context, limit int, lease time.Duration) ([]Pending, error) {
	rows, err := o.DB.QueryContext(ctx, `
		UPDATE alert_outbox SET next_attempt_at = now() + make_interval(secs => $2)
		WHERE id IN (SELECT id FROM alert_outbox WHERE done_at IS NULL AND next_attempt_at <= now()
		             ORDER BY rank, id LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING id, alert, rank, attempts, webhook_done, mail_done, extract(epoch FROM now() - created_at)::float8`,
		limit, lease.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pending
	for rows.Next() {
		var p Pending
		var body []byte
		var age float64
		if err := rows.Scan(&p.ID, &body, &p.Rank, &p.Attempts, &p.WebhookDone, &p.MailDone, &age); err != nil {
			return nil, err
		}
		p.Age = time.Duration(age * float64(time.Second))
		if err := json.Unmarshal(body, &p.Alert); err != nil {
			return nil, fmt.Errorf("alert_outbox %d: %w", p.ID, err)
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Rank < out[j].Rank || out[i].Rank == out[j].Rank && out[i].ID < out[j].ID
	})
	return out, rows.Err()
}

func (o SQLOutbox) Save(ctx context.Context, p Pending, done bool, retryIn time.Duration) error {
	_, err := o.DB.ExecContext(ctx, `UPDATE alert_outbox SET webhook_done = $2, mail_done = $3, attempts = $4,
		next_attempt_at = now() + make_interval(secs => $5), done_at = CASE WHEN $6 THEN now() END WHERE id = $1`,
		p.ID, p.WebhookDone, p.MailDone, p.Attempts, retryIn.Seconds(), done)
	return err
}

func (o SQLOutbox) Purge(ctx context.Context, age time.Duration) error {
	_, err := o.DB.ExecContext(ctx, `DELETE FROM alert_outbox WHERE done_at < now() - make_interval(secs => $1)`, age.Seconds())
	return err
}

const (
	outboxBatch  = 20
	outboxLease  = 2 * time.Minute
	outboxGiveUp = 24 * time.Hour
	outboxKeep   = 7 * 24 * time.Hour
)

// dedupeKey: gleiche Meldung im selben Entprell-Fenster, auch von zwei Mitgliedern oder über einen Leaderwechsel.
func (s *Sink) dedupeKey(a Alert) string {
	window := a.Time.UnixNano()
	if s.Debounce > 0 {
		window /= int64(s.Debounce)
	}
	sum := sha256.Sum256([]byte(a.Kind + "\x00" + a.Subject + "\x00" + a.Message))
	return fmt.Sprintf("%s:%d", hex.EncodeToString(sum[:16]), window)
}

func severityRank(sev string) int {
	switch sev {
	case SevCritical:
		return 0
	case SevWarning:
		return 1
	}
	return 2
}

// persist schreibt die Warteschlange in die Outbox. Ist die Datenbank weg (gerade dann wird alarmiert), geht der Alarm
// direkt hinaus.
func (s *Sink) persist(ctx context.Context, wake chan<- struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case a := <-s.queue:
			addCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := s.Outbox.Add(addCtx, s.dedupeKey(a), severityRank(a.Severity), a)
			cancel()
			if err != nil {
				slog.Warn("alertsink: Alarm nicht gespeichert, direkte Zustellung", "kind", a.Kind, "error", err)
				s.deliver(ctx, a)
				continue
			}
			select {
			case wake <- struct{}{}:
			default:
			}
		}
	}
}

// dispatch stellt fällige Alarme der Outbox zu, bis ctx endet.
func (s *Sink) dispatch(ctx context.Context, wake <-chan struct{}) {
	tick := time.NewTicker(s.Poll)
	defer tick.Stop()
	purge := time.NewTicker(time.Hour)
	defer purge.Stop()
	for {
		for ctx.Err() == nil && s.dispatchBatch(ctx) {
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-tick.C:
		case <-purge.C:
			if err := s.Outbox.Purge(ctx, outboxKeep); err != nil {
				slog.Warn("alertsink: alte Alarme nicht entfernt", "error", err)
			}
		}
	}
}

// dispatchBatch liefert true, wenn sofort weitergemacht werden soll (voller Stapel ohne Fehler). Fällt ein Kanal aus,
// wird er für den Rest des Stapels nicht mehr versucht (sonst wartete jeder Alarm einzeln auf die Zeitüberschreitung).
func (s *Sink) dispatchBatch(ctx context.Context) bool {
	batch, err := s.Outbox.Claim(ctx, outboxBatch, outboxLease)
	if err != nil {
		slog.Warn("alertsink: fällige Alarme nicht lesbar", "error", err)
		return false
	}
	var webhookDown, mailDown bool
	for _, p := range batch {
		a := p.Alert
		tried, failed := false, false
		if !p.WebhookDone && (s.URL == "" || isOptIn(a.Kind)) {
			p.WebhookDone = true
		}
		if !p.WebhookDone && !webhookDown {
			tried = true
			body, _ := json.Marshal(a)
			if err := s.post(ctx, body); err != nil {
				webhookDown, failed = true, true
				slog.Warn("alertsink: Alarm noch nicht zugestellt", "kanal", "Webhook", "kind", a.Kind, "subject", a.Subject, "error", err)
			} else {
				p.WebhookDone = true
			}
		}
		if m := s.mailer(); m == nil {
			p.MailDone = true
		} else if !p.MailDone && !mailDown {
			tried = true
			if err := m.Deliver(ctx, s.withStatus(m, a)); err != nil {
				mailDown, failed = true, true
				slog.Warn("alertsink: Alarm noch nicht zugestellt", "kanal", "E-Mail", "kind", a.Kind, "subject", a.Subject, "error", err)
			} else {
				p.MailDone = true
			}
		}
		done := p.WebhookDone && p.MailDone
		if !done && p.Age > outboxGiveUp {
			slog.Error("alertsink: Zustellung nach 24 h aufgegeben", "kind", a.Kind, "subject", a.Subject)
			done = true
			opsmetrics.Add("omp_alerts_total", `result="given_up"`, 1)
		} else if done {
			opsmetrics.Add("omp_alerts_total", `result="sent"`, 1)
		}
		if failed {
			opsmetrics.Add("omp_alerts_total", `result="retry"`, 1)
		}
		retry := s.backoff(p.Attempts)
		if failed {
			p.Attempts++
		} else if !tried {
			retry = s.backoff(0)
		}
		if err := s.Outbox.Save(ctx, p, done, retry); err != nil {
			slog.Warn("alertsink: Zustellstand nicht gespeichert", "id", p.ID, "error", err)
		}
	}
	return len(batch) == outboxBatch && !webhookDown && !mailDown
}

// backoff: wachsende Wartezeit aus Retry, danach gleichbleibend eine Minute.
func (s *Sink) backoff(attempts int) time.Duration {
	if attempts < len(s.Retry) {
		return s.Retry[attempts]
	}
	return time.Minute
}
