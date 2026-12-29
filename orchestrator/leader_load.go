package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/maintenance"
)

// leaderLoadRetry: Abstand der Wiederholungen, wenn das Laden beim Antritt scheitert.
var leaderLoadRetry = 2 * time.Second

// leaderState ist der Zustand, den ein Mitglied vor dem Handeln als Leader aus der Datenbank laden muss (Kap. 147).
type leaderState interface{ Restore() error }

var _ leaderState = (*maintenance.Manager)(nil)

// afterLeaderLoad führt fn erst aus, wenn state geladen ist; Fehler werden wiederholt und gemeldet.
func afterLeaderLoad(state leaderState, alarm func(error), fn func(context.Context)) func(context.Context) {
	return func(ctx context.Context) {
		for {
			err := state.Restore()
			if err == nil {
				break
			}
			slog.Error("leader: loading state failed", "error", err)
			alarm(err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(leaderLoadRetry):
			}
		}
		if ctx.Err() == nil {
			fn(ctx)
		}
	}
}

// syncMaintenance hält die Sperren jedes Mitglieds auf dem Stand der Datenbank.
func syncMaintenance(ctx context.Context, m *maintenance.Manager, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := m.Restore(); err != nil {
				slog.Warn("maintenance: sync failed", "error", err)
			}
		}
	}
}
