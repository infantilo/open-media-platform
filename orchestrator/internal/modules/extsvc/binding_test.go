package extsvc

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

type memSettings map[string][]byte

func (s memSettings) Get(k string) ([]byte, error) {
	if v, ok := s[k]; ok {
		return v, nil
	}
	return nil, module.ErrNotFound
}
func (s memSettings) Put(k string, v []byte) error { s[k] = v; return nil }

func twoIntercoms(set memSettings) *Module {
	m := &Module{live: map[string]live{
		"zeta":  {manifest: Manifest{Name: "zeta", Kind: "intercom"}},
		"alpha": {manifest: Manifest{Name: "alpha", Kind: "intercom"}},
		"other": {manifest: Manifest{Name: "other", Kind: "mixer"}},
	}}
	m.d.Settings = set
	return m
}

func TestActiveOfOhneWahlErsterAlphabetisch(t *testing.T) {
	m := twoIntercoms(memSettings{})
	l, chosen, ok := activeOf(m.liveServices(), "intercom", nil)
	if !ok || chosen != "" || l.manifest.Name != "alpha" {
		t.Fatalf("%v %q %v", l.manifest.Name, chosen, ok)
	}
}

func TestSetBindingWaehltDienstUndCallRoleFolgt(t *testing.T) {
	set := memSettings{}
	m := twoIntercoms(set)
	if err := m.SetBinding("intercom", "zeta"); err != nil {
		t.Fatal(err)
	}
	if got := m.Bindings()["intercom"]; got != "zeta" {
		t.Fatalf("Wahl %q", got)
	}
	l, _, ok := activeOf(m.liveServices(), "intercom", m.Bindings())
	if !ok || l.manifest.Name != "zeta" {
		t.Fatalf("aktiv %q", l.manifest.Name)
	}
	// Fehler: unbekannter Dienst, falscher Typ.
	if err := m.SetBinding("intercom", "nope"); err == nil {
		t.Error("unbekannter Dienst muss abgelehnt werden")
	}
	if err := m.SetBinding("intercom", "other"); err == nil {
		t.Error("Dienst anderen Typs muss abgelehnt werden")
	}
	// Aufheben.
	if err := m.SetBinding("intercom", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Bindings()["intercom"]; ok {
		t.Error("Wahl nicht aufgehoben")
	}
}

func TestGewaehlterDienstLaeuftNichtKeinAusweichen(t *testing.T) {
	m := twoIntercoms(memSettings{})
	if err := m.SetBinding("intercom", "zeta"); err != nil {
		t.Fatal(err)
	}
	delete(m.live, "zeta")
	if _, chosen, ok := activeOf(m.liveServices(), "intercom", m.Bindings()); ok || chosen != "zeta" {
		t.Fatalf("es darf kein anderer Dienst einspringen: ok=%v chosen=%q", ok, chosen)
	}
	_, _, err := m.CallRole(t.Context(), "intercom", "panels", nil, nil, "t")
	if err == nil || !strings.Contains(err.Error(), "zeta") {
		t.Fatalf("CallRole-Fehler: %v", err)
	}
}

func TestServeSlotOhneDienst503(t *testing.T) {
	m := twoIntercoms(memSettings{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/slot/ptz/status", nil)
	req.SetPathValue("type", "ptz")
	req.SetPathValue("rest", "status")
	m.serveSlot(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("Status %d", rec.Code)
	}
}

func TestSetBindingErlaubtEingebautenAnbieter(t *testing.T) {
	set := memSettings{}
	m := twoIntercoms(set)
	if err := m.SetBinding("qc", "review"); err == nil {
		t.Fatal("ohne Eingebaute und ohne Dienst: Fehler")
	}
	m.Builtin = func(kind string) []string {
		if kind == "qc" {
			return []string{"review"}
		}
		return nil
	}
	if err := m.SetBinding("qc", "review"); err != nil {
		t.Fatal(err)
	}
	if m.Bindings()["qc"] != "review" {
		t.Fatalf("%v", m.Bindings())
	}
	if err := m.SetBinding("qc", "unbekannt"); err == nil {
		t.Fatal("unbekannter Name: Fehler")
	}
}
