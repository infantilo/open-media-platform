package workflows

import (
	"context"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

func TestRestartPlaceKeepsTheCurrentHost(t *testing.T) {
	running := func(host string) RoleRuntime { return RoleRuntime{InstanceID: "i", HostID: host} }
	cases := []struct {
		name, roleHost string
		old            RoleRuntime
		hadOld         bool
		peer           string
		hasPeer        bool
		preferred      string
		local          bool
	}{
		{name: "lokal bleibt lokal", old: running(""), hadOld: true, local: true},
		{name: "lokale Gegenstelle", old: running(""), hadOld: true, hasPeer: true, local: true},
		{name: "Host bleibt", old: running("a"), hadOld: true, preferred: "a"},
		{name: "Gegenstelle geht vor", old: running("a"), hadOld: true, peer: "b", hasPeer: true, preferred: "b"},
		{name: "nie gelaufen: Scheduler wählt"},
		{name: "nie gelaufen, fester Host", roleHost: "c", preferred: "c"},
		{name: "fester Host, bisher lokal: Wunsch bleibt", roleHost: "c", old: running(""), hadOld: true, preferred: "c"},
	}
	for _, c := range cases {
		preferred, local := restartPlace(c.roleHost, c.old, c.hadOld, c.peer, c.hasPeer)
		if preferred != c.preferred || local != c.local {
			t.Errorf("%s: preferred=%q local=%v", c.name, preferred, local)
		}
	}
}

// movingScheduler wählt ohne Wunsch immer einen Host-Agenten, wie die echte Engine, sobald Hosts angemeldet sind.
type movingScheduler struct{ fakeResourcePrecheck }

func (m *movingScheduler) SelectHost(req placement.PlacementRequest, _ placement.Occupancy) placement.PlacementResult {
	if req.PreferredHostID == "" {
		return placement.PlacementResult{HostID: "host-agent"}
	}
	return placement.PlacementResult{HostID: req.PreferredHostID}
}

func TestRestartRoleStaysOnTheLocalMachine(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, &fakeGraph{}, l)
	wf, err := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatal(err)
	}
	starts := func(n int) {
		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			l.mu.Lock()
			got := len(l.started)
			l.mu.Unlock()
			if got == n {
				return
			}
		}
		t.Fatalf("kein %d. Start", n)
	}
	starts(1)
	nodes.add(registry.NodeView{ID: "node-src", InstanceID: l.instanceIDFor("omp-source")})
	waitForStatus(t, svc, wf.ID, StatusStarted)

	svc.resources = &movingScheduler{} // erst jetzt: die Rolle läuft lokal
	if err := svc.RestartRole(context.Background(), wf.ID, "src", "", nil); err != nil {
		t.Fatal(err)
	}
	starts(2)
	nodes.add(registry.NodeView{ID: "node-src2", InstanceID: l.instanceIDFor("omp-source")})
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hosts[1] != "" {
		t.Fatalf("Neustart verschob die Rolle auf %q", l.hosts[1])
	}
}
