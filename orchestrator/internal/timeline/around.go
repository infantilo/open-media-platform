package timeline

import (
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/logbus"
)

// Rückblick (Kap. 134): alles, was in einem Zeitfenster passiert ist — Zeitleiste samt Bedienungen und Warnungen,
// dazu Sendeprotokoll und Störungsfälle —, ohne dass jemand in drei Ansichten denselben Zeitraum suchen muss.

const (
	// MaxAround: größtes Fenster; längere Zeiträume gehören in die Zeitleiste.
	MaxAround = 6 * time.Hour
	// aroundHistory: so weit zurück werden Zustandswechsel gelesen, um zu wissen, was beim Fensterbeginn gestört war.
	aroundHistory = 24 * time.Hour
	aroundLimit   = 4000
)

// Around ist die Antwort für ein Zeitfenster.
type Around struct {
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
	Items []Item    `json:"items"`
	// History: Zustandswechsel vor dem Fenster (nur Quelle „event“).
	History []Item `json:"history"`
	// LogSince: ältester noch vorhandener Log-Eintrag; davor fehlen Logs wegen der Aufbewahrungsfrist.
	LogSince  *time.Time `json:"logSince,omitempty"`
	Truncated bool       `json:"truncated"`
}

// Around liefert alles im Fenster [from, to), älteste zuerst.
func (s Sources) Around(from, to time.Time) (Around, error) {
	out := Around{From: from.UTC(), To: to.UTC(), History: []Item{}}
	base := s
	base.Logs = nil // eigene Abfrage unten: auch Warnungen
	items, err := base.Query(from, to, aroundLimit, true)
	if err != nil {
		return out, err
	}
	out.Truncated = len(items) >= aroundLimit
	if s.Logs != nil {
		logs, err := s.Logs.Query(logbus.Filter{Levels: []string{"error", "warn"}, Since: from, Until: to, Limit: aroundLimit / 2})
		if err != nil {
			return out, err
		}
		out.Truncated = out.Truncated || len(logs) >= aroundLimit/2
		for _, e := range logs {
			items = append(items, logItem(e))
		}
	}
	for _, extra := range []func(time.Time, time.Time) ([]Item, error){s.AsRun, s.Incidents} {
		if extra == nil {
			continue
		}
		more, err := extra(from, to)
		if err != nil {
			return out, err
		}
		items = append(items, more...)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].At.Before(items[j].At) })
	if items == nil {
		items = []Item{}
	}
	out.Items = items
	if s.Store != nil {
		rows, err := s.Store.Query(from.Add(-aroundHistory), from, aroundLimit)
		if err != nil {
			return out, err
		}
		for _, r := range rows {
			out.History = append(out.History, eventItem(r))
		}
	}
	if s.LogSince != nil {
		if t, ok := s.LogSince(); ok {
			out.LogSince = &t
		}
	}
	return out, nil
}

func eventItem(r Row) Item {
	return Item{ID: "e" + strconv.FormatInt(r.ID, 10), At: r.At, Source: "event", Kind: r.Kind, Severity: r.Severity, Subject: r.Subject, Actor: r.Actor, Data: r.Data}
}

func logItem(e logbus.Entry) Item {
	subject := e.NodeID
	if subject == "" {
		subject = e.HostID
	}
	sev := SevError
	if e.Level != "error" {
		sev = SevWarn
	}
	data, _ := json.Marshal(map[string]any{"message": e.Message, "source": e.Source, "nodeId": e.NodeID, "hostId": e.HostID, "traceId": e.TraceID})
	return Item{ID: "l" + strconv.FormatInt(e.ID, 10), At: e.OccurredAt, Source: "log", Kind: "log", Severity: sev, Subject: subject, Data: data}
}
