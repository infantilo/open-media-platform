package workflows

import (
	"slices"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
)

type strayLauncher struct {
	Launcher
	instances []launcher.Instance
	stopped   []string
}

func (l *strayLauncher) List() []launcher.Instance { return l.instances }
func (l *strayLauncher) Stop(id string) error      { l.stopped = append(l.stopped, id); return nil }

// Kap. 150: nach einem unterbrochenen Start wird nur beendet, was ein Start dieses Workflows angelegt und nicht
// vermerkt hat.
func TestStopStraysOnlyStopsUnrecordedStartInstances(t *testing.T) {
	wf := Workflow{ID: "w1", Runtime: map[string]RoleRuntime{"a": {InstanceID: "owned"}}}
	wf.Definition.Roles = []Role{{Name: "a"}}
	seeded := withRoleSeed(map[string]string{workflowIDEnvKey: "w1"}, "w1", "a")
	l := &strayLauncher{instances: []launcher.Instance{
		{ID: "owned", ExtraEnv: seeded},
		{ID: "stray", ExtraEnv: seeded},
		{ID: "manual", ExtraEnv: map[string]string{workflowIDEnvKey: "w1"}},
		{ID: "other", ExtraEnv: withRoleSeed(map[string]string{workflowIDEnvKey: "w2"}, "w2", "a")},
	}}
	s := &Service{launcher: l}
	if err := s.stopStrays(wf); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(l.stopped, []string{"stray"}) {
		t.Errorf("stopped %v, want [stray]", l.stopped)
	}
}

// Ein Stopp während eines unterbrochenen Umzugs beendet auch dessen zweite Instanz.
func TestStopJournaledStopsBothSidesOfAMigration(t *testing.T) {
	l := &strayLauncher{}
	s := &Service{launcher: l}
	wf := Workflow{Runtime: map[string]RoleRuntime{
		"switched": {InstanceID: "new", MigratedFrom: &RuntimeRef{InstanceID: "old"}},
		"pending":  {InstanceID: "current", MigratingTo: "target"},
		"plain":    {InstanceID: "p"},
	}}
	if err := s.stopJournaled(wf); err != nil {
		t.Fatal(err)
	}
	slices.Sort(l.stopped)
	if !slices.Equal(l.stopped, []string{"old", "target"}) {
		t.Errorf("stopped %v, want [old target]", l.stopped)
	}
}
