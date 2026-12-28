package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/incidents"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/timeline"
)

// Zusätzliche Quellen des Rückblicks (Kap. 134, internal/timeline/around.go).

func aroundAsRun(db *sql.DB) func(from, to time.Time) ([]timeline.Item, error) {
	store := asrun.NewStore(db, nil)
	return func(from, to time.Time) ([]timeline.Item, error) {
		records, err := store.List(context.Background(), asrun.Filter{From: from, To: to, Limit: 2000})
		if err != nil || len(records) == 0 {
			return nil, err
		}
		names := map[string]string{}
		rows, err := db.Query(`SELECT id, name FROM playout_channels`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				return nil, err
			}
			names[id] = name
		}
		out := make([]timeline.Item, 0, len(records))
		for _, r := range records {
			sev := timeline.SevInfo
			switch {
			case r.Status == "failed" || r.Status == "error":
				sev = timeline.SevError
			case r.Kind == "warning" || r.Status == "skipped" || r.Status == "aborted":
				sev = timeline.SevWarn
			}
			data, _ := json.Marshal(struct {
				asrun.Record
				Channel string `json:"channel"`
			}{r, channelName(names, r.ChannelID)})
			out = append(out, timeline.Item{ID: "r" + strconv.FormatInt(r.ID, 10), At: r.RecordedAt, Source: "asrun", Kind: r.Kind,
				Severity: sev, Subject: r.ChannelID, Actor: r.Operator, Data: data})
		}
		return out, rows.Err()
	}
}

// channelName: Name des Sendekanals; Radio-Zeilen tragen ihren Namen in der Kanal-ID ("radio:<Name>").
func channelName(names map[string]string, id string) string {
	if n, ok := names[id]; ok {
		return n
	}
	return strings.TrimPrefix(id, "radio:")
}

func aroundIncidents(store *incidents.Store) func(from, to time.Time) ([]timeline.Item, error) {
	return func(from, to time.Time) ([]timeline.Item, error) {
		list, err := store.Active(context.Background(), from)
		if err != nil {
			return nil, err
		}
		var out []timeline.Item
		for _, i := range list {
			// Ein offener Fall, der seit vor dem Fenster nicht mehr gesehen wurde, gehört trotzdem dazu: er war offen.
			if !i.OpenedAt.Before(to) {
				continue
			}
			sev := timeline.SevWarn
			if i.Severity == "error" {
				sev = timeline.SevError
			}
			data, _ := json.Marshal(i)
			out = append(out, timeline.Item{ID: "i" + strconv.FormatInt(i.ID, 10), At: i.OpenedAt, Source: "incident", Kind: "incident",
				Severity: sev, Subject: i.Root, Data: data})
		}
		return out, nil
	}
}

func oldestLog(db *sql.DB) func() (time.Time, bool) {
	return func() (time.Time, bool) {
		var t sql.NullTime
		if err := db.QueryRow(`SELECT min(occurred_at) FROM logs`).Scan(&t); err != nil || !t.Valid {
			return time.Time{}, false
		}
		return t.Time.UTC(), true
	}
}
