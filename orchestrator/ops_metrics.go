package main

import (
	"context"
	"database/sql"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/cluster"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/opsmetrics"
)

// Kap. 151: Momentwerte der Steuerung für /metrics. Jedes Mitglied meldet seine eigene Sicht.

func registerOpsMetrics(ctx context.Context, node *cluster.Node, database *sql.DB, busUp func() bool, hosts func() (online, offline, maintenance int)) {
	flag := func(b bool) float64 {
		if b {
			return 1
		}
		return 0
	}
	opsmetrics.Collect(func(w opsmetrics.Writer) {
		st := node.Status()
		w.Value("omp_cluster_is_leader", "1 if this member is the Raft leader.", "gauge", flag(st.IsLeader))
		w.Value("omp_cluster_leader_known", "1 if this member knows a leader.", "gauge", flag(st.IsLeader || st.LeaderID != ""))
		w.Value("omp_cluster_term", "Current Raft term; rises with every election.", "gauge", float64(st.Term))
		w.Value("omp_cluster_members", "Configured cluster members.", "gauge", float64(len(st.Peers)))
		lag := 0.0
		if st.LastIndex > st.AppliedIndex {
			lag = float64(st.LastIndex - st.AppliedIndex)
		}
		w.Value("omp_cluster_apply_lag", "Raft log entries not yet applied on this member.", "gauge", lag)
		w.Value("omp_bus_connected", "1 if round trips over the message bus succeed.", "gauge", flag(busUp()))
		s := database.Stats()
		w.Value("omp_db_pool_open", "Open connections of the database pool.", "gauge", float64(s.OpenConnections))
		w.Value("omp_db_pool_in_use", "Connections in use.", "gauge", float64(s.InUse))
		w.Value("omp_db_pool_wait_total", "Times a caller had to wait for a connection.", "counter", float64(s.WaitCount))
		w.Value("omp_db_pool_wait_seconds_total", "Summed wait time for a connection.", "counter", s.WaitDuration.Seconds())
		leaderProcs.collect(w)
		online, offline, maint := hosts()
		w.Labeled("omp_hosts", "Registered hosts by telemetry state.", "gauge", "state", map[string]float64{"online": float64(online), "offline": float64(offline)})
		w.Value("omp_hosts_maintenance", "Hosts in maintenance.", "gauge", float64(maint))
	})
	// Kurze Unterbrechungen sähe ein Abruf alle paar Sekunden nicht: sie werden hier gezählt.
	opsmetrics.Add("omp_bus_disconnects_total", "", 0)
	opsmetrics.Add("omp_db_probe_failures_total", "", 0)
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		up := true
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				now := busUp()
				if up && !now {
					opsmetrics.Add("omp_bus_disconnects_total", "", 1)
				}
				up = now
				probe, cancel := context.WithTimeout(ctx, time.Second)
				var readOnly bool
				// Auch eine nur noch lesbare Datenbank (Umschaltung) zählt als Fehler.
				err := database.QueryRowContext(probe, "SELECT pg_is_in_recovery()").Scan(&readOnly)
				cancel()
				if ctx.Err() == nil && (err != nil || readOnly) {
					opsmetrics.Add("omp_db_probe_failures_total", "", 1)
				}
			}
		}
	}()
}
