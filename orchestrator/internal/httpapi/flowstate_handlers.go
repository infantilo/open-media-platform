package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/portstats"
)

// FlowStates liefert die Messstände der Flows.
type FlowStates interface {
	Flows() (time.Time, []flowstate.Flow)
}

// WithFlowState schaltet GET /api/v1/diag/flows ein.
func WithFlowState(s FlowStates) HandlerOption {
	return func(o *handlerOptions) { o.flowStates = s }
}

// PortStats liefert die Zähler je Ein-/Ausgang der Nodes.
type PortStats interface {
	All() []portstats.NodePort
	AllWork() []portstats.NodeWork
}

// WithPortStats ergänzt /api/v1/diag/flows und /metrics um die Zähler.
func WithPortStats(p PortStats) HandlerOption { return func(o *handlerOptions) { o.portStats = p } }

func portMetrics(p PortStats) func(io.Writer) {
	return func(w io.Writer) {
		if p == nil {
			return
		}
		fmt.Fprint(w, "# HELP omp_work_ms Time per frame of a processing step since the last report\n# TYPE omp_work_ms gauge\n")
		for _, n := range p.AllWork() {
			for _, q := range []struct {
				q string
				v float64
			}{{"0.5", n.WallP50}, {"0.99", n.WallP99}, {"1", n.WallMax}, {"budget", n.BudgetMs}} {
				fmt.Fprintf(w, "omp_work_ms{node=%q,name=%q,quantile=%q} %g\n", n.Node, n.Name, q.q, q.v)
			}
		}
		ports := p.All()
		for _, m := range []struct {
			name, help string
			value      func(portstats.NodePort) uint64
		}{
			{"omp_port_units_total", "Frames/audio blocks passed per port", func(n portstats.NodePort) uint64 { return n.Units }},
			{"omp_port_missed_total", "Units missing (gap in the index)", func(n portstats.NodePort) uint64 { return n.Missed }},
			{"omp_port_rejected_total", "Units rejected while writing or forwarding", func(n portstats.NodePort) uint64 { return n.Rejected }},
			{"omp_port_overrun_total", "Units skipped because processing was too slow", func(n portstats.NodePort) uint64 { return n.Overrun }},
			{"omp_port_skipped_ok_total", "Units deliberately not produced (no reader)", func(n portstats.NodePort) uint64 { return n.SkippedOk }},
		} {
			fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s counter\n", m.name, m.help, m.name)
			for _, n := range ports {
				fmt.Fprintf(w, "%s{node=%q,dir=%q,flow=%q} %d\n", m.name, n.Node, n.Dir, n.Flow, m.value(n))
			}
		}
	}
}

func handleDiagFlows(s FlowStates, p PortStats) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		at, flows := s.Flows()
		out := map[string]any{"sampledAt": at, "flows": flows}
		if p != nil {
			out["ports"], out["work"] = p.All(), p.AllWork()
		}
		writeJSON(w, http.StatusOK, out)
	}
}
