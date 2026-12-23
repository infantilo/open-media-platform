package workflows

import "testing"

func TestRedundancyWarnings(t *testing.T) {
	def := Definition{
		Roles:       []Role{{Name: "a", NodeType: "omp-video-mixer"}, {Name: "b", NodeType: "omp-video-mixer", StandbyFor: "a"}, {Name: "sw", NodeType: "omp-failover"}},
		Connections: []Connection{{FromRole: "a", ToRole: "sw"}, {FromRole: "b", ToRole: "sw"}},
	}
	if got := redundancyWarnings(def, map[string]string{"a": "h1", "b": "h1", "sw": "h1"}); len(got) != 2 {
		t.Fatalf("all on one host: %v", got)
	}
	if got := redundancyWarnings(def, map[string]string{"a": "h1", "b": "h2", "sw": "h3"}); len(got) != 0 {
		t.Fatalf("separated: %v", got)
	}
}
