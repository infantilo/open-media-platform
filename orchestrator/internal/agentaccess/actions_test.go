package agentaccess

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// T19: nur eigene Nodes (bzw. die Administration) dürfen eine Aktion harmloser als „onair“ einstufen.
func TestActionClass(t *testing.T) {
	d := Descriptor{Parameters: []ParamDesc{{Name: "a", Type: "boolean", Effect: "none"}, {Name: "b", Type: "boolean"}}}
	s := DefaultSettings()
	s.ConfigActions = []string{"omp-x/b"}
	for _, tc := range []struct {
		native bool
		name   string
		want   string
	}{{true, "a", ClassConfig}, {false, "a", ClassOnAir}, {true, "b", ClassConfig}, {false, "b", ClassOnAir}} {
		spec, err := CheckAction(d, tc.native, "omp-x", s, ActionParam, tc.name, true, nil)
		if err != nil || spec.Class != tc.want {
			t.Errorf("native=%v %s: %q %v, want %q", tc.native, tc.name, spec.Class, err, tc.want)
		}
	}
	if _, err := CheckAction(d, true, "omp-x", s, ActionMethod, "take", nil, nil); err == nil {
		t.Error("take darf nie beantragbar sein")
	}
}

// Die Auswahl in der Administration blendet dieselben Methoden aus, die der Orchestrator ablehnt.
func TestDeniedMethodsMatchUI(t *testing.T) {
	src, err := os.ReadFile("../../../ui/shell/agent-logic.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, block, ok := strings.Cut(string(src), "DENIED_METHODS = new Set([")
	block, _, ok2 := strings.Cut(block, "]);")
	if !ok || !ok2 {
		t.Fatal("DENIED_METHODS nicht gefunden")
	}
	found := map[string]bool{}
	for _, m := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(block, -1) {
		found[m[1]] = true
		if !deniedMethods[m[1]] {
			t.Errorf("%q steht nur in der Oberfläche", m[1])
		}
	}
	if len(found) != len(deniedMethods) {
		t.Errorf("Oberfläche %d, Orchestrator %d gesperrte Methoden", len(found), len(deniedMethods))
	}
}
