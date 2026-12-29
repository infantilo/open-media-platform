package main

import (
	"context"
	"sync/atomic"
	"time"
)

// Kap. 152: Ein hängender NATS-Server (angehalten, Netz ohne Verbindungsabbau) gilt dem Client bis zum Ping-Ablauf als
// verbunden — minutenlang. In der Zeit hielte der Orchestrator fehlende Telemetrie für Host-Ausfälle und /healthz
// meldete „bus: up“, worauf die Host-Agents ihre Nodes beenden. Deshalb zählt ein Hin- und Rückweg.

// busFailures: so viele Proben in Folge müssen scheitern, damit ein einzelner Stau nichts auslöst.
const busFailures = 2

type busHealth struct {
	failed atomic.Int32
}

func (h *busHealth) record(ok bool) {
	if ok {
		h.failed.Store(0)
		return
	}
	h.failed.Add(1)
}

func (h *busHealth) up() bool { return h.failed.Load() < busFailures }

// watchBus prüft im Sekundentakt; roundTrip blockiert höchstens kurz. Die gelieferte Funktion blockiert nie.
func watchBus(ctx context.Context, connected func() bool, roundTrip func(time.Duration) error) func() bool {
	h := &busHealth{}
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				h.record(connected() && roundTrip(2*time.Second) == nil)
			}
		}
	}()
	return func() bool { return connected() && h.up() }
}
