package cluster

import (
	"context"
	"time"

	"github.com/hashicorp/raft"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/opsmetrics"
)

// WatchMembers meldet auf dem Leader Mitglieder, die länger als grace nicht antworten, und ihre Rückkehr (Kap. 150).
// Ein ausgefallenes Mitglied mindert die Ausfallreserve, ohne dass sonst etwas davon zu merken wäre. Auch ein
// ausgefallener Leader wird so gemeldet: der neue erreicht ihn nicht. Blockiert bis ctx endet.
func (n *Node) WatchMembers(ctx context.Context, grace time.Duration, report func(id string, lost bool)) {
	ch := make(chan raft.Observation, 64)
	obs := raft.NewObserver(ch, false, func(o *raft.Observation) bool {
		switch o.Data.(type) {
		case raft.FailedHeartbeatObservation, raft.ResumedHeartbeatObservation, raft.LeaderObservation:
			return true
		}
		return false
	})
	n.raft.RegisterObserver(obs)
	defer n.raft.DeregisterObserver(obs)
	lost := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case o := <-ch:
			trackMember(lost, o.Data, grace, time.Now(), report)
		}
	}
}

// trackMember führt den Zustand „gemeldet ausgefallen“ und meldet nur Wechsel.
func trackMember(lost map[string]bool, data any, grace time.Duration, now time.Time, report func(string, bool)) {
	switch o := data.(type) {
	case raft.FailedHeartbeatObservation:
		if id := string(o.PeerID); !lost[id] && now.Sub(o.LastContact) >= grace {
			lost[id] = true
			opsmetrics.Add("omp_cluster_member_lost_total", "", 1)
			report(id, true)
		}
	case raft.ResumedHeartbeatObservation:
		if id := string(o.PeerID); lost[id] {
			delete(lost, id)
			report(id, false)
		}
	case raft.LeaderObservation:
		// Neue Führung: Herzschläge sieht nur der Leader, ein alter Merker wäre nach Rückgabe der Führung falsch.
		clear(lost)
	}
}
