package workflows

import (
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

func TestRewireRespawnedReconnectsAfterReboot(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(time.Second)
	registrationPollInterval.Store(5 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	store, nodes, g := newFakeStore(), &fakeNodeLister{}, &fakeGraph{}
	svc := newTestService(store, nodes, g, &fakeLauncher{})
	def := Definition{
		Roles:       []Role{{Name: "src", NodeType: "omp-source"}, {Name: "view", NodeType: "omp-viewer"}},
		Connections: []Connection{{FromRole: "src", ToRole: "view"}},
	}
	wf, err := svc.Create("wf", def, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	wf.Status = StatusStarted
	wf.Runtime = map[string]RoleRuntime{"src": {InstanceID: "i-src", NodeID: "old-src"}, "view": {InstanceID: "i-view", NodeID: "old-view"}}
	store.mu.Lock()
	store.wfs[wf.ID] = cloneWorkflow(wf)
	store.mu.Unlock()
	// Wie beim Start des Orchestrators: die Nodes melden sich erst danach.
	svc.RewireRespawned([]string{"i-src", "i-view"})
	nodes.add(registry.NodeView{ID: "new-src", InstanceID: "i-src", Senders: []registry.SenderView{{ID: "send-1"}}})
	nodes.add(registry.NodeView{ID: "new-view", InstanceID: "i-view", Receivers: []registry.ReceiverView{{ID: "recv-1"}}})

	waitForConnectCalls(g, 1)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.calls[0] != (connectCall{"send-1", "recv-1"}) {
		t.Fatalf("%+v", g.calls)
	}
}

func TestRewireRespawnedIgnoresStoppedWorkflows(t *testing.T) {
	store, g := newFakeStore(), &fakeGraph{}
	svc := newTestService(store, &fakeNodeLister{}, g, &fakeLauncher{})
	wf, err := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	svc.RewireRespawned([]string{"i-src"})
	svc.RewireRespawned(nil)
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.calls) != 0 {
		t.Fatalf("%s: %+v", wf.ID, g.calls)
	}
}
