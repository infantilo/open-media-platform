package httpapi

import (
	"fmt"
	"io"
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/netflows"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netstat"
)

// NetReader liefert die Netz-Messwerte je Node (implementiert von *netstat.Store, Kapitel 115).
type NetReader interface{ Snapshot() []netstat.Essence }

// WithNetStats aktiviert GET /api/v1/net/redundancy und die Metriken omp_net_*.
func WithNetStats(r NetReader) HandlerOption { return func(o *handlerOptions) { o.netStats = r } }

func handleNetRedundancy(r NetReader) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, r.Snapshot()) }
}

// WithPTPView aktiviert GET /api/v1/net/ptp und die Metriken omp_ptp_* / omp_host_clock_*.
func WithPTPView(view func() netstat.PTPView) HandlerOption {
	return func(o *handlerOptions) { o.ptpView = view }
}

func handleNetPTP(view func() netstat.PTPView) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, view()) }
}

// WithNetFlows aktiviert GET /api/v1/net/flows (nur Administratoren: die Liste ist nicht nach Zugriffsregeln gefiltert).
func WithNetFlows(view func() netflows.View) HandlerOption {
	return func(o *handlerOptions) { o.netFlows = view }
}

func handleNetFlows(view func() netflows.View) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, view()) }
}

func ptpMetrics(view func() netstat.PTPView) func(io.Writer) {
	if view == nil {
		return nil
	}
	return func(w io.Writer) {
		v := view()
		head := func(name, help string) { fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name) }
		labels := func(n netstat.PTPNode) string {
			return fmt.Sprintf("host=%q,node=%q,domain=\"%d\"", n.Host, n.NodeID, n.Domain)
		}
		bit := func(b bool) int {
			if b {
				return 1
			}
			return 0
		}
		if len(v.Nodes) > 0 {
			head("omp_ptp_synced", "PTP clock of this node is synced.")
			for _, n := range v.Nodes {
				fmt.Fprintf(w, "omp_ptp_synced{%s} %d\n", labels(n), bit(n.Synced))
			}
			head("omp_ptp_discontinuity_seconds", "Software clock correction reported by the PTP client.")
			for _, n := range v.Nodes {
				if n.DiscontinuityNs != nil {
					fmt.Fprintf(w, "omp_ptp_discontinuity_seconds{%s} %s\n", labels(n), formatValue(float64(*n.DiscontinuityNs)/1e9))
				}
			}
			head("omp_ptp_mean_path_delay_seconds", "Mean path delay to the PTP master.")
			for _, n := range v.Nodes {
				if n.MeanPathDelayNs != nil {
					fmt.Fprintf(w, "omp_ptp_mean_path_delay_seconds{%s} %s\n", labels(n), formatValue(float64(*n.MeanPathDelayNs)/1e9))
				}
			}
			head("omp_ptp_grandmaster_info", "Grandmaster seen by this node (value 1).")
			for _, n := range v.Nodes {
				if n.GMID != nil {
					fmt.Fprintf(w, "omp_ptp_grandmaster_info{%s,gmid=%q} 1\n", labels(n), *n.GMID)
				}
			}
		}
		// PTP-Dienst je Host (Kap. 115.15), nur bei eingeschalteter Abfrage; ohne Antwort 0.
		first := true
		reported := map[string]bool{}
		for _, h := range v.Hosts {
			if h.Service == nil || reported[h.HostID] {
				continue
			}
			reported[h.HostID] = true
			if first {
				head("omp_host_ptp_service_synced", "PTP service of the host is locked (0 also when it does not answer).")
				first = false
			}
			fmt.Fprintf(w, "omp_host_ptp_service_synced{host=%q,domain=\"%d\"} %d\n", h.Host, h.Service.Domain, bit(h.Service.Synced))
		}
		// Kernel-Uhr je Host (vom Host-Agent), einmal je Host.
		seen := map[string]bool{}
		var hosts []netstat.PTPHost
		for _, h := range v.Hosts {
			if !seen[h.HostID] && h.ClockSync != nil {
				seen[h.HostID] = true
				hosts = append(hosts, h)
			}
		}
		if len(hosts) == 0 {
			return
		}
		head("omp_host_clock_synced", "Kernel clock of the host is synchronised.")
		for _, h := range hosts {
			fmt.Fprintf(w, "omp_host_clock_synced{host=%q} %d\n", h.Host, bit(*h.ClockSync))
		}
		head("omp_host_clock_est_error_seconds", "Estimated error of the host kernel clock.")
		for _, h := range hosts {
			if h.EstErrorUs != nil {
				fmt.Fprintf(w, "omp_host_clock_est_error_seconds{host=%q} %s\n", h.Host, formatValue(float64(*h.EstErrorUs)/1e6))
			}
		}
	}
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
