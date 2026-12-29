package alertsink

import (
	"context"
	"database/sql"
	"log/slog"
	"time"
)

// HostState ist der beobachtete Zustand eines Hosts.
type HostState struct {
	Name   string
	Online bool
}

// HostStateStore hält den zuletzt gemeldeten Zustand je Host.
type HostStateStore interface {
	Load(ctx context.Context) (map[string]bool, error)
	Save(ctx context.Context, hostID string, online bool) error
}

// SQLHostState ist der Speicher in PostgreSQL (Migration 0078).
type SQLHostState struct{ DB *sql.DB }

func (s SQLHostState) Load(ctx context.Context) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT host_id, online FROM alert_host_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		var online bool
		if err := rows.Scan(&id, &online); err != nil {
			return nil, err
		}
		out[id] = online
	}
	return out, rows.Err()
}

func (s SQLHostState) Save(ctx context.Context, hostID string, online bool) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO alert_host_state (host_id, online) VALUES ($1, $2)
		ON CONFLICT (host_id) DO UPDATE SET online = EXCLUDED.online`, hostID, online)
	return err
}

// WatchHosts meldet Übergänge online → offline und zurück (Kap. 148). Verglichen wird mit dem gespeicherten Stand
// (store nil: nur im Speicher), damit ein neuer Leader auch den Host meldet, der mit seinem Vorgänger ausfiel. grace:
// so lange wird nach dem Start nicht bewertet (die Telemetrie muss erst eintreffen). Unbekannte Hosts legen nur den
// Ausgangszustand fest; ein Fehler von snapshot ändert nichts.
func WatchHosts(ctx context.Context, every, grace time.Duration, snapshot func() (map[string]HostState, error), store HostStateStore, s *Sink) {
	if s == nil {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(grace):
	}
	var prev map[string]bool
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if prev == nil {
			if store == nil {
				prev = map[string]bool{}
			} else if loaded, err := store.Load(ctx); err != nil {
				slog.Warn("alertsink: Host-Zustand nicht lesbar", "error", err)
			} else {
				prev = loaded
			}
		}
		if prev != nil {
			if cur, err := snapshot(); err != nil {
				slog.Warn("alertsink: Hosts nicht lesbar", "error", err)
			} else {
				for id, c := range cur {
					online, known := prev[id]
					if known && online == c.Online {
						continue
					}
					switch {
					case known && online:
						s.Send(Alert{Kind: "host-offline", Subject: id, Name: c.Name, Message: "Host nicht mehr erreichbar (keine Telemetrie)"})
					case known:
						s.Send(Alert{Kind: "host-online", Subject: id, Name: c.Name, Message: "Host wieder erreichbar"})
					}
					prev[id] = c.Online
					if store != nil {
						if err := store.Save(ctx, id, c.Online); err != nil {
							slog.Warn("alertsink: Host-Zustand nicht gespeichert", "host", id, "error", err)
						}
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
