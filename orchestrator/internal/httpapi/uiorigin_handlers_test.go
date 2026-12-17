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

// Das Katalog-Merkmal `shellHost` gilt für jeden Node-Typ, nicht nur für mitgelieferte: ein fremdes Panel mit dem Merkmal läuft bei
// „alle isolieren“ ebenfalls in der Shell.
func TestUIIsolationShellHostAusKatalog(t *testing.T) {
	u := &UIIsolation{Types: []string{"*"}, ShellHost: func(t string) bool { return t == "fremde-sprechanlage" }}
	if u.isolates("fremde-sprechanlage") {
		t.Error("Typ mit shellHost darf bei * nicht isoliert werden")
	}
	if !u.isolates("omp-scope") {
		t.Error("andere Typen bleiben isoliert")
	}
	if u.isolates("omp-intercom") {
		t.Error("Rückfall-Tabelle für mitgelieferte Typen gilt weiter")
	}
}
