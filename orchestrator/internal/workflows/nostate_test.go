package workflows

import (
	"slices"
	"testing"
)

func TestRoleDiffTreatsTypeChangeAsReplacement(t *testing.T) {
	old := Definition{Roles: []Role{{Name: "a", NodeType: "x"}, {Name: "b", NodeType: "x"}, {Name: "c", NodeType: "x"}}}
	nw := Definition{Roles: []Role{{Name: "a", NodeType: "x"}, {Name: "b", NodeType: "y"}, {Name: "d", NodeType: "x"}}}
	added, removed := roleDiff(old, nw)
	if !slices.Equal(added, []string{"b", "d"}) || !slices.Equal(removed, []string{"b", "c"}) {
		t.Fatalf("added=%v removed=%v", added, removed)
	}
}

func TestNoStateRole(t *testing.T) {
	wf := Workflow{Definition: Definition{Roles: []Role{{Name: "in", ConfigHash: "x"}, {Name: "mix"}}}}
	if !noState(wf, "in") || noState(wf, "mix") || noState(wf, "fehlt") {
		t.Fatal("noState")
	}
}
