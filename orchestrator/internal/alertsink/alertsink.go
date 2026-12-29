// Package alertsink leitet Alarme an ein externes System weiter (Audit 2026-10-23 M7: „kein externes Alarming“ — wer nicht auf die Oberfläche schaut, erfuhr von
// einem ausgefallenen Host oder einer gerissenen Pipeline nichts). Ziel ist ein Webhook (OMP_ALERT_WEBHOOK_URL, optional OMP_ALERT_WEBHOOK_TOKEN als Bearer):
// jeder Alarm geht als JSON hinaus, das neben den strukturierten Feldern ein `text` trägt, damit Slack-/Teams-/Mattermost-kompatible Eingänge ihn
// unmittelbar anzeigen. Quellen: Node-Alarme (omp.alert.<id>) und Host online/offline. Gleiche Meldungen werden zusammengefasst (Entprellen), ein nicht erreichbares Ziel
// bremst den Orchestrator nie (eigene Warteschlange, begrenzt, mit Wiederholung).
package alertsink

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/opsmetrics"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

// Alert ist ein Alarm.
type Alert struct {
	Kind     string `json:"kind"`             // node-alert | host-offline | host-online | …, siehe ListKinds
	Severity string `json:"severity"`         // critical | warning | info
	Action   string `json:"action,omitempty"` // nur „user-action“: objektart.aktion
	Subject  string `json:"subject"`          // Node- oder Host-ID
	Name     string `json:"name,omitempty"`
	Message  string `json:"message"`
	// Workflows, zu denen der Alarm gehört (Node: sein Workflow; Host: alle laufenden Workflows mit einer Rolle dort). Leer = keiner.
	Workflows []WorkflowRef `json:"workflows,omitempty"`
	// Processes: der Prozess (Definition), aus dem der Alarm stammt (nur Prozess-Alarme).
	Processes []ProcessRef `json:"processes,omitempty"`
	// MCR: Event und Leitung des Hauptkontrollraums, aus denen ein Signalalarm stammt (nur MCR-Alarme).
	MCR  *MCRRef   `json:"mcr,omitempty"`
	Time time.Time `json:"time"`
	Text string    `json:"text"` // Kurztext für Chat-Webhooks
	// Status/StatusMode: Statusbeilage der Mail (nur E-Mail, nie im Webhook); wird erst bei der Zustellung gefüllt.
	Status     *StatusReport `json:"-"`
	StatusMode string        `json:"-"`
}

// WorkflowRef nennt einen Workflow (ID für Regeln, Name zur Anzeige).
type WorkflowRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MCRRef nennt Event und Leitung eines MCR-Alarms (für Regeln, Webhook-Empfänger und Texte).
type MCRRef struct {
	EventID string `json:"eventId"`
	Event   string `json:"event"`
	LineID  string `json:"lineId"`
	Line    string `json:"line"`
}

// ProcessRef nennt einen Prozess (Definition).
type ProcessRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Sink liefert Alarme an das Webhook-Ziel.
type Sink struct {
	URL, Token string
	Client     *http.Client
	// Mail: optionaler zweiter Kanal (SMTP); unabhängig vom Webhook, jeder mit eigenen Wiederholungen.
	Mail *Mailer
	// Enrich (optional) ergänzt einen Alarm vor Entprellen und Zustellung um Bezug (z. B. MCR: Event, Leitung, Event-Workflow, Anzeigename).
	// Es entsteht dabei **kein zweiter** Alarm: der Alarm bleibt derselbe, nur mit mehr Angaben.
	Enrich func(Alert) Alert
	// Resolve (optional) ordnet einen Alarm Workflows zu; wird beim Senden einmal aufgerufen.
	Resolve func(Alert) []WorkflowRef
	// StatusProvider (optional) liefert die Statusbeilage zu einem Alarm; wird nur aufgerufen, wenn eine passende Regel sie wünscht.
	StatusProvider func(Alert) *StatusReport
	// MailProvider (optional) liefert den aktuellen Mailer je Zustellung und ersetzt Mail.
	MailProvider func() *Mailer
	// OnAlert (optional): wird für jeden nicht entprellten Alarm aufgerufen (Alarme als Bus-Ereignisse, Auslöser für Prozesse).
	OnAlert func(Alert)
	// Debounce: gleiche (Art, Gegenstand, Meldung) höchstens einmal in dieser Zeit.
	Debounce time.Duration
	// Retry: Wartezeiten zwischen den Versuchen (Länge = Zahl der Wiederholungen).
	Retry []time.Duration
	// Outbox (optional): Alarme überstehen Neustart, Leaderwechsel und ein länger fehlendes Ziel (outbox.go).
	Outbox Outbox
	// Poll: Abstand, in dem die Outbox nach fälligen Alarmen gefragt wird.
	Poll time.Duration

	queue chan Alert
	mu    sync.Mutex
	last  map[string]time.Time
	now   func() time.Time
}

// queueSize: Puffer vor der Zustellung bzw. Outbox (Störungsspitze).
const queueSize = 10000

// New legt einen Sink an; url leer = nil (kein Weiterleiten).
func New(url, token string) *Sink {
	if strings.TrimSpace(url) == "" {
		return nil
	}
	return &Sink{URL: url, Token: token, Client: &http.Client{Timeout: 10 * time.Second}, Debounce: time.Minute,
		Retry: []time.Duration{2 * time.Second, 10 * time.Second, 30 * time.Second}, Poll: time.Second, queue: make(chan Alert, queueSize), last: map[string]time.Time{}, now: time.Now}
}

// NewWithMail wie New, zusätzlich mit E-Mail-Kanal. Liefert immer einen Sink (der Mailkanal kann zur Laufzeit über MailProvider dazukommen).
func NewWithMail(url, token string, m *Mailer) *Sink {
	s := New("http://invalid.invalid", token)
	s.URL = strings.TrimSpace(url)
	s.Mail = m
	return s
}

// Send stellt einen Alarm in die Warteschlange (nie blockierend; bei voller Warteschlange verfällt er mit einer Log-Warnung).
func (s *Sink) Send(a Alert) {
	if s == nil {
		return
	}
	a.Time = s.now()
	if !validSeverity(a.Severity) {
		a.Severity = DefaultSeverity(a.Kind)
	}
	if s.Enrich != nil {
		a = s.Enrich(a)
	}
	if a.Text == "" {
		a.Text = fmt.Sprintf("[OpenMediaPlatform] %s %s: %s", a.Kind, firstNonEmpty(a.Name, a.Subject), a.Message)
	}
	key := a.Kind + "\x00" + a.Subject + "\x00" + a.Message
	s.mu.Lock()
	if t, ok := s.last[key]; ok && a.Time.Sub(t) < s.Debounce {
		s.mu.Unlock()
		return
	}
	s.last[key] = a.Time
	if len(s.last) > 4096 {
		for k, t := range s.last {
			if a.Time.Sub(t) > s.Debounce {
				delete(s.last, k)
			}
		}
	}
	s.mu.Unlock()
	if s.Resolve != nil && len(a.Workflows) == 0 {
		a.Workflows = s.Resolve(a)
	}
	if s.OnAlert != nil {
		s.OnAlert(a)
	}
	select {
	case s.queue <- a:
	default:
		opsmetrics.Add("omp_alerts_total", `result="dropped"`, 1)
		slog.Warn("alertsink: Warteschlange voll, Alarm verworfen", "kind", a.Kind, "subject", a.Subject)
	}
}

func firstNonEmpty(v ...string) string {
	for _, x := range v {
		if x != "" {
			return x
		}
	}
	return ""
}

// Run arbeitet die Warteschlange ab, bis ctx endet.
func (s *Sink) Run(ctx context.Context) {
	if s == nil {
		return
	}
	if s.Outbox != nil {
		wake := make(chan struct{}, 1)
		go s.dispatch(ctx, wake)
		s.persist(ctx, wake)
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case a := <-s.queue:
			s.deliver(ctx, a)
		}
	}
}

func (s *Sink) deliver(ctx context.Context, a Alert) {
	if s.URL != "" && !isOptIn(a.Kind) { // Opt-in-Arten (Benutzeraktionen) gehen nie an den Webhook
		body, _ := json.Marshal(a)
		s.try(ctx, a, "Webhook", func() error { return s.post(ctx, body) })
	}
	if m := s.mailer(); m != nil {
		a = s.withStatus(m, a)
		s.try(ctx, a, "E-Mail", func() error { return m.Deliver(ctx, a) })
	}
}

func (s *Sink) mailer() *Mailer {
	if s.MailProvider != nil {
		return s.MailProvider()
	}
	return s.Mail
}

// withStatus ergänzt die Statusbeilage, falls eine Regel sie wünscht.
func (s *Sink) withStatus(m *Mailer, a Alert) Alert {
	if mode := m.StatusMode(a); mode != StatusNone && s.StatusProvider != nil {
		a.StatusMode = mode
		a.Status = s.StatusProvider(a)
	}
	return a
}

func (s *Sink) try(ctx context.Context, a Alert, channel string, f func() error) {
	var err error
	for attempt := 0; ; attempt++ {
		if err = f(); err == nil {
			opsmetrics.Add("omp_alerts_total", `result="sent"`, 1)
			return
		}
		if attempt >= len(s.Retry) {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.Retry[attempt]):
		}
	}
	opsmetrics.Add("omp_alerts_total", `result="given_up"`, 1)
	slog.Warn("alertsink: Alarm nicht zugestellt", "kanal", channel, "kind", a.Kind, "subject", a.Subject, "error", err)
}

func (s *Sink) post(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.Token != "" {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("Ziel antwortete %d", resp.StatusCode)
	}
	return nil
}

// NodeAlerts leitet die Node-Alarme (Ereignisse "omp.alert.<id>") weiter, bis ctx endet.
func NodeAlerts(ctx context.Context, hub *sse.Hub, s *Sink) {
	if s == nil {
		return
	}
	ch, cancel := hub.Tap(func(t string) bool { return strings.HasPrefix(t, "omp.alert.") })
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if ev.Type == "lost-events" {
				// Node-Alarme lassen sich nicht nachfragen — der Verlust wird selbst gemeldet.
				s.Send(Alert{Kind: "alerts-lost", Severity: SevCritical, Subject: "orchestrator", Message: "Node-Alarme gingen wegen Überlast verloren; Zustand in der Oberfläche prüfen"})
				continue
			}
			if a, ok := FromEvent(ev); ok {
				s.Send(a)
			}
		}
	}
}

// FromEvent macht aus einem Bus-Ereignis einen Alarm (nur "omp.alert.<id>").
func FromEvent(ev sse.Event) (Alert, bool) {
	const prefix = "omp.alert."
	if !strings.HasPrefix(ev.Type, prefix) {
		return Alert{}, false
	}
	id := strings.TrimPrefix(ev.Type, prefix)
	var p struct {
		NodeID   string `json:"node_id"`
		Message  string `json:"message"`
		Severity string `json:"severity"`
		// Strukturierte Signalalarme (omp-scope, Kapitel 106.13c): Art, Zustand raised/cleared, Leitung.
		Kind  string `json:"kind"`
		State string `json:"state"`
		Line  string `json:"line"`
	}
	_ = json.Unmarshal(ev.Data, &p)
	if p.Message == "" {
		p.Message = string(ev.Data)
	}
	if strings.HasPrefix(p.Kind, "signal-") || strings.HasPrefix(p.Kind, "net-") || strings.HasPrefix(p.Kind, "ptp-") {
		if _, known := lookupKind(p.Kind); known {
			sev := SevWarning
			switch p.Severity {
			case "error", "critical":
				sev = SevCritical
			case "info":
				sev = SevInfo
			}
			if p.State == "cleared" {
				sev = SevInfo // Entwarnung
			}
			return Alert{Kind: p.Kind, Subject: id, Name: p.Line, Message: p.Message, Severity: sev}, true
		}
	}
	return Alert{Kind: "node-alert", Subject: id, Message: p.Message, Severity: p.Severity}, true
}
