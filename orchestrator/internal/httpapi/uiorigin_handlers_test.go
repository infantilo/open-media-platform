package httpapi

import "testing"

func TestUIIsolationTypes(t *testing.T) {
	all := &UIIsolation{Types: []string{"*"}}
	for nodeType, want := range map[string]bool{"omp-scope": true, "": true, "fremd-node": true, "omp-intercom": false, "omp-channel-desk": false, "omp-xy-panel": false, "omp-audio-monitor": false} {
		if got := all.isolates(nodeType); got != want {
			t.Errorf("* isoliert %q: %v, erwartet %v", nodeType, got, want)
		}
	}
	some := &UIIsolation{Types: []string{"omp-intercom"}}
	if !some.isolates("omp-intercom") || some.isolates("omp-scope") || some.isolates("") {
		t.Error("ausdrückliche Liste falsch ausgewertet")
	}
}
