package agentaccess

import "testing"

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
