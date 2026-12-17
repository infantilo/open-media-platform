package extsvc

import (
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

func featManifest(name, kind, feat string) Manifest {
	return Manifest{Name: name, Kind: kind, Base: "/x", Features: []module.FeatureDef{{ID: feat}},
		Routes: []RouteDef{{Method: "GET", Path: "/p", Features: []string{feat}}}}
}

func TestTypRechteErlaubt(t *testing.T) {
	if err := featManifest("fremd", "mixer", "mixer.use").Validate(); err != nil {
		t.Errorf("Typ-Recht muss gelten: %v", err)
	}
	if err := featManifest("fremd", "mixer", "fremd.use").Validate(); err != nil {
		t.Errorf("Namens-Recht gilt weiter: %v", err)
	}
	if err := featManifest("fremd", "mixer", "andere.use").Validate(); err == nil {
		t.Error("fremdes Präfix muss abgelehnt werden")
	}
	if err := featManifest("fremd", "", "mixer.use").Validate(); err == nil {
		t.Error("ohne Typ kein Typ-Recht")
	}
}

func TestFeaturesOhneDoppelteTypRechte(t *testing.T) {
	m := &Module{cached: map[string]Manifest{
		"a": featManifest("a", "intercom", "intercom.use"),
		"b": featManifest("b", "intercom", "intercom.use"),
	}, loadedCache: true}
	if got := m.Features(); len(got) != 1 {
		t.Fatalf("Rechte-Katalog: %+v", got)
	}
}
