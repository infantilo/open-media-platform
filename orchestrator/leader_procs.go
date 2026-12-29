package main

import (
	"context"
	"log/slog"
	"maps"
	"sync"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/opsmetrics"
)

// Benannte Liste der Leader-Abläufe (AP12, Kap. 158): jeder runWhileLeader trägt sich hier ein; /metrics zeigt, ob er
// gerade läuft. Mehrere Abläufe gleichen Namens (Module) werden zusammengezählt.

type leaderProc struct {
	registered, running int
}

type leaderProcList struct {
	mu    sync.Mutex
	procs map[string]leaderProc
}

var leaderProcs = &leaderProcList{}

func (l *leaderProcList) change(name string, registered, running int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.procs == nil {
		l.procs = map[string]leaderProc{}
	}
	p := l.procs[name]
	p.registered += registered
	p.running += running
	l.procs[name] = p
}

// track meldet den Ablauf an und zählt, solange er läuft. Endet er, obwohl diese Instanz noch führt, wird das gemeldet
// (manche sind abgeschaltet und enden sofort, deshalb nur als Hinweis).
func (l *leaderProcList) track(name string, fn func(context.Context)) func(context.Context) {
	l.change(name, 1, 0)
	return func(ctx context.Context) {
		l.change(name, 0, 1)
		defer l.change(name, 0, -1)
		fn(ctx)
		if ctx.Err() == nil {
			slog.Info("leader process ended while still leader", "process", name)
		}
	}
}

// runningByName liefert je Name die Zahl der laufenden Abläufe.
func (l *leaderProcList) runningByName() map[string]float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]float64{}
	for name := range maps.Keys(l.procs) {
		out[name] = float64(l.procs[name].running)
	}
	return out
}

func (l *leaderProcList) collect(w opsmetrics.Writer) {
	w.Labeled("omp_leader_process_running", "Leader processes currently running on this member.", "gauge", "process", l.runningByName())
}
