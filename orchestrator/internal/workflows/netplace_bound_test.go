package workflows

import (
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
)

// Eine gebundene Rolle wird nie über die Platzwahl verschoben.
func TestStartPlacerKeepsBoundRoleOnItsHost(t *testing.T) {
	l := &fakeLauncher{catalog: []launcher.CatalogEntry{{Type: "card", HostBound: true}, {Type: "free"}}}
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, l)
	svc.resources = fixedPlacer{host: "other"}
	p := svc.newStartPlacer(Definition{}, nil, placement.Occupancy{})
	if got := p.place(Role{Name: "a", NodeType: "card", HostID: "host-a"}, placement.Occupancy{}).HostID; got != "host-a" {
		t.Fatalf("gebundene Rolle auf %q", got)
	}
	if got := p.place(Role{Name: "b", NodeType: "free", HostID: "host-a"}, placement.Occupancy{}).HostID; got != "other" {
		t.Fatalf("freie Rolle: Platzwahl entscheidet, bekam %q", got)
	}
}
