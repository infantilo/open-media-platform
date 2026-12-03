package httpapi

import (
	"fmt"
	"io"
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/netstat"
)

// NetReader liefert die Netz-Messwerte je Node (implementiert von *netstat.Store, Kapitel 115).
type NetReader interface{ Snapshot() []netstat.Essence }

// WithNetStats aktiviert GET /api/v1/net/redundancy und die Metriken omp_net_*.
func WithNetStats(r NetReader) HandlerOption { return func(o *handlerOptions) { o.netStats = r } }

func handleNetRedundancy(r NetReader) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, r.Snapshot()) }
}

func netMetrics(r NetReader) func(io.Writer) {
	if r == nil {
		return nil
	}
	return func(w io.Writer) {
		list := r.Snapshot()
		if len(list) == 0 {
			return
		}
		head := func(name, help, typ string) { fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ) }
		labels := func(e netstat.Essence) string { return fmt.Sprintf("node=%q,essence=%q", e.NodeID, e.Essence) }
		legs := func(name, help, typ string, value func(netstat.Leg) float64) {
			head(name, help, typ)
			for _, e := range list {
				for i, l := range []netstat.Leg{e.LegA, e.LegB} {
					fmt.Fprintf(w, "%s{%s,leg=%q} %s\n", name, labels(e), []string{"a", "b"}[i], formatValue(value(l)))
				}
			}
		}
		legs("omp_net_leg_up", "ST 2022-7 leg is delivering (1) or not (0).", "gauge", func(l netstat.Leg) float64 {
			if l.Up {
				return 1
			}
			return 0
		})
		legs("omp_net_leg_packets_total", "RTP packets received on this leg since node start.", "counter", func(l netstat.Leg) float64 { return float64(l.Packets) })
		legs("omp_net_leg_lost_total", "RTP packets missing on this leg since node start.", "counter", func(l netstat.Leg) float64 { return float64(l.Lost) })
		legs("omp_net_leg_reordered_total", "RTP packets received out of order on this leg since node start.", "counter", func(l netstat.Leg) float64 { return float64(l.Reordered) })
		head("omp_net_redundancy_state", "Current redundancy state (value 1 for the reported state).", "gauge")
		for _, e := range list {
			fmt.Fprintf(w, "omp_net_redundancy_state{%s,state=%q} 1\n", labels(e), e.State)
		}
		head("omp_net_leg_diff_delay_seconds", "Arrival delay of leg B relative to leg A (software timestamps).", "gauge")
		for _, e := range list {
			for i, v := range []*int64{e.DiffDelayUs, e.DiffDelayMinUs, e.DiffDelayMaxUs} {
				if v != nil {
					fmt.Fprintf(w, "omp_net_leg_diff_delay_seconds{%s,stat=%q} %s\n", labels(e), []string{"mean", "min", "max"}[i], formatValue(float64(*v)/1e6))
				}
			}
		}
	}
}
