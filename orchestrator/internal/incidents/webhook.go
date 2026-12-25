package incidents

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// Webhook meldet neue und geschlossene Fälle als signierten Web-Aufruf an ein frei wählbares Ziel. Ohne Adresse oder ohne
// Geheimnis bleibt er aus — unsigniert wird nichts verschickt.
type Webhook struct {
	URL, Secret string
	Client      *http.Client
	// sent: zuletzt gemeldetes Ereignis je Fall.
	sent map[int64]string
	now  func() time.Time
}

// Message ist das feste Format (Version 1).
type Message struct {
	Version     int       `json:"version"`
	Event       string    `json:"event"` // opened | closed
	ID          int64     `json:"id"`
	Rule        string    `json:"rule"`
	Severity    string    `json:"severity"`
	OpenedAt    time.Time `json:"openedAt"`
	Node        string    `json:"node"`
	Headline    string    `json:"headline"`
	Cause       string    `json:"cause"`
	Affected    []string  `json:"affected"`
	Occurrences int       `json:"occurrences"`
}

func NewWebhook(url, secret string) *Webhook {
	if url == "" || secret == "" {
		return nil
	}
	return &Webhook{URL: url, Secret: secret, sent: map[int64]string{}, now: time.Now,
		// Keine Weiterleitungen: die Signatur gilt für genau dieses Ziel.
		Client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Sign: sha256-HMAC über „<Zeitstempel>.<Rumpf>“.
func Sign(secret, timestamp string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(timestamp + "."))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// Due liefert die Meldungen, die aus den geänderten Fällen folgen (jede genau einmal je Wechsel).
func (w *Webhook) Due(changed []Incident) []Message {
	var out []Message
	for _, i := range changed {
		event := "opened"
		switch i.State {
		case Closed:
			event = "closed"
		case Open:
		default:
			continue
		}
		if i.ID == 0 || w.sent[i.ID] == event {
			continue
		}
		w.sent[i.ID] = event
		out = append(out, Message{Version: 1, Event: event, ID: i.ID, Rule: i.Rule, Severity: i.Severity, OpenedAt: i.OpenedAt, Node: i.RootLabel,
			Headline: i.Result["de"].Headline, Cause: i.Result["de"].Cause, Affected: i.Affected, Occurrences: i.Occurrences})
	}
	return out
}

// Send stellt eine Meldung zu, mit bis zu drei Versuchen.
func (w *Webhook) Send(ctx context.Context, m Message) {
	body, err := json.Marshal(m)
	if err != nil {
		return
	}
	for attempt := 1; attempt <= 3; attempt++ {
		ts := strconv.FormatInt(w.now().Unix(), 10)
		if err = w.post(ctx, ts, body); err == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(attempt) * 2 * time.Second):
		}
	}
	slog.Warn("incident webhook failed", "incident", m.ID, "error", err)
}

func (w *Webhook) post(ctx context.Context, ts string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OMP-Timestamp", ts)
	req.Header.Set("X-OMP-Signature", Sign(w.Secret, ts, body))
	res, err := w.Client.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return nil
}
