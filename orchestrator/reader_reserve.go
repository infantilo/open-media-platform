package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxldomains"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxlflows"
)

// lateRounds: so viele Prüfungen in Folge muss ein Leser zu spät sein, damit ein einzelner Aussetzer nicht meldet.
const lateRounds = 3

// readerWatch merkt sich je Leser (Domain/Flow/Instanz/PID), wie oft er in Folge zu spät war.
type readerWatch map[string]int

type lateReader struct {
	Domain, Flow string
	Reader       mxlflows.Reader
}

// observe liefert die Leser, die mit dieser Runde die Schwelle erreichen — einmal, bis sie wieder rechtzeitig sind.
func (w readerWatch) observe(domain string, flows []mxlflows.Flow, seen map[string]bool) []lateReader {
	var out []lateReader
	for _, f := range flows {
		for _, r := range f.Readers {
			key := fmt.Sprintf("%s/%s/%s/%d", domain, f.ID, r.Instance, r.PID)
			if r.ReserveMs >= 0 {
				continue
			}
			seen[key] = true
			w[key]++
			if w[key] == lateRounds {
				name := f.Label
				if name == "" {
					name = f.ID
				}
				out = append(out, lateReader{Domain: domain, Flow: name, Reader: r})
			}
		}
	}
	return out
}

// prune vergisst Leser, die in dieser Runde nicht zu spät waren.
func (w readerWatch) prune(seen map[string]bool) {
	for key := range w {
		if !seen[key] {
			delete(w, key)
		}
	}
}

// lateReaderHook erfährt jeden anhaltend zu späten Leser (Sendeschutz der Job-Ausführung, degraded.go).
var lateReaderHook atomic.Pointer[func()]

// watchReaderReserve meldet Leser, deren Reserve anhaltend negativ ist (Inhalte kommen zu spät). Nur die Domains des
// Orchestrator-Rechners; Leser auf entfernten Hosts sind nicht sichtbar.
func watchReaderReserve(ctx context.Context, domains *mxldomains.Store, sink *alertsink.Sink) {
	watch := readerWatch{}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		list, err := domains.List()
		if err != nil {
			slog.Warn("mxl reader reserve: list domains failed", "error", err)
			continue
		}
		seen := map[string]bool{}
		for _, d := range list {
			flows, err := mxlflows.Scan(d.Path, mxlflows.Options{})
			if err != nil {
				continue
			}
			for _, l := range watch.observe(d.Name, flows, seen) {
				if hook := lateReaderHook.Load(); hook != nil {
					(*hook)()
				}
				slog.Warn("mxl reader too late", "domain", l.Domain, "flow", l.Flow, "pid", l.Reader.PID, "reserveMs", l.Reader.ReserveMs, "late", l.Reader.Late, "dropped", l.Reader.Dropped, "cmd", l.Reader.Cmd)
				sink.Send(alertsink.Alert{Kind: "mxl-reader-late", Subject: fmt.Sprintf("%s/%s/%d", l.Domain, l.Flow, l.Reader.PID), Name: l.Flow,
					Message: fmt.Sprintf("Leser %s liest Flow %s zu spät (Reserve %d ms, %d verpasst, Domain %s)", l.Reader.Cmd, l.Flow, l.Reader.ReserveMs, l.Reader.Dropped, l.Domain)})
			}
		}
		watch.prune(seen)
	}
}
