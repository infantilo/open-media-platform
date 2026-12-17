package main

import (
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
)

// Die Attrappe muss die Prüfsuite des Vertrags bestehen — sie erfüllt den Typ `intercom` mit anderen Namen, Pfaden und Rechten als
// unser Intercom.
func TestAttrappeBestehtServiceconformance(t *testing.T) {
	if testing.Short() {
		t.Skip("startet `go run`")
	}
	srv := httptest.NewServer(newHandler("t0k3n"))
	defer srv.Close()
	out, err := exec.Command("go", "run", "../serviceconformance", "-node", srv.URL, "-token", "t0k3n", "-mutate").CombinedOutput()
	if err != nil {
		t.Fatalf("Prüfsuite: %v\n%s", err, out)
	}
	for _, want := range []string{"alle Prüfungen bestanden", "PASS  Pflichtprofile des Platzes erfüllt", "basis@1", "PASS  Rolle panels", "PASS  Rolle event.return.create (idempotent)"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("Ausgabe ohne %q:\n%s", want, out)
		}
	}
}

func TestManifestOhneProduktnamenVonUns(t *testing.T) {
	m, _ := manifest()["name"].(string)
	if strings.Contains(m, "omp") || strings.Contains(m, "intercom") {
		t.Errorf("Attrappe darf unsere Namen nicht tragen: %s", m)
	}
}

// Die Plattform findet die Attrappe über Typ und Rolle als Anbieter des Platzes „intercom“, nicht über einen Namen.
func TestAttrappeIstAnbieterDesPlatzes(t *testing.T) {
	raw, _ := json.Marshal(manifest())
	var mf extsvc.Manifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		t.Fatal(err)
	}
	if err := mf.Validate(); err != nil {
		t.Fatal(err)
	}
	var roles []string
	for _, r := range mf.Routes {
		roles = append(roles, r.Role)
	}
	res := slots.Collect(slots.Defs(), slots.Sources{Services: func() []slots.ServiceInfo {
		return []slots.ServiceInfo{{Name: mf.Name, Kind: mf.Kind, Roles: roles}}
	}})
	for _, s := range res.Slots {
		if s.Type != "intercom" {
			continue
		}
		if s.Binding.Provider != serviceName || s.Providers[0].Profiles["basis"] != 1 || s.Providers[0].Profiles["event-return"] != 1 || s.Providers[0].Profiles["notice"] != 1 {
			t.Fatalf("%+v %+v", s.Binding, s.Providers)
		}
		if _, ok := s.Providers[0].Profiles["event-links"]; ok {
			t.Error("Attrappe bietet keine event-links an")
		}
		return
	}
	t.Fatal("Platz intercom fehlt")
}
