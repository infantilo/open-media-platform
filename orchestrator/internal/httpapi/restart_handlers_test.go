package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/cluster"
)

type planCluster struct {
	ClusterService
	st cluster.Status
}

func (p planCluster) Status() cluster.Status { return p.st }

type noRollout struct{ ClusterRolloutDriver }

func TestOrchestratorPlanNachMitgliederzahl(t *testing.T) {
	d := &RestartDeps{LocalRestart: func(context.Context) error { return nil }}
	peers := func(n int) cluster.Status {
		st := cluster.Status{NodeID: "a", LeaderID: "a"}
		for _, id := range []string{"a", "b", "c"}[:n] {
			st.Peers = append(st.Peers, cluster.Peer{ID: id, Suffrage: "Voter"})
		}
		return st
	}
	for _, tc := range []struct {
		n           int
		mode, notes string
		accept      bool
	}{
		{1, "outage", "single,outageUi,outageControl,mediaContinues", true},
		{2, "outage", "twoMembers,outageUi,outageControl,mediaContinues", true},
		{3, "failover", "transferLeader,failover", false},
	} {
		p, err := orchestratorPlan(d, planCluster{st: peers(tc.n)}, noRollout{}, "")
		if err != nil || p.Mode != tc.mode || strings.Join(p.Notes, ",") != tc.notes || p.NeedsAccept != tc.accept {
			t.Fatalf("%d: %+v %v", tc.n, p, err)
		}
	}
	if _, err := orchestratorPlan(d, planCluster{st: peers(1)}, noRollout{}, "zzz"); err == nil {
		t.Fatal("unbekanntes Mitglied")
	}
	if p, _ := orchestratorPlan(&RestartDeps{}, planCluster{st: peers(1)}, noRollout{}, ""); p.Blocked != "noSupervisor" {
		t.Fatalf("%+v", p)
	}
}
