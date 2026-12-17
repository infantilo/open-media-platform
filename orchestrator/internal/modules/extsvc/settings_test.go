package extsvc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func putSettings(m *Module, kind, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("PUT", "/api/v1/slots/"+kind+"/settings", strings.NewReader(body))
	r.SetPathValue("type", kind)
	w := httptest.NewRecorder()
	m.putSlotSettings(w, r)
	return w
}

func TestSlotSettingsPruefenSpeichernUndLesen(t *testing.T) {
	set := memSettings{}
	m := twoIntercoms(set)
	// Unbekanntes Feld und Bereichsfehler: 400, je Feld, nichts gespeichert.
	w := putSettings(m, "intercom", `{"values":{"guest_max_minutes":1,"zzz":true}}`)
	var out struct {
		Fields map[string]string `json:"fields"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != http.StatusBadRequest || out.Fields["guest_max_minutes"] == "" || out.Fields["zzz"] == "" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(set) != 0 {
		t.Fatal("Abgelehntes darf nicht gespeichert werden")
	}
	// Gültig (ohne Anbieter-Rolle: gespeichert, nicht angewendet), Anbieter-Schicht `x-…` bleibt unberührt.
	w = putSettings(m, "intercom", `{"values":{"guest_max_minutes":60,"x-hersteller":{"a":1}}}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"applied":false`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	r := httptest.NewRequest("GET", "/api/v1/slots/intercom/settings", nil)
	r.SetPathValue("type", "intercom")
	g := httptest.NewRecorder()
	m.getSlotSettings(g, r)
	var got struct {
		Values map[string]any `json:"values"`
		Fields []any          `json:"fields"`
	}
	_ = json.Unmarshal(g.Body.Bytes(), &got)
	if got.Values["guest_max_minutes"] != 60.0 || len(got.Fields) != 1 {
		t.Fatalf("%s", g.Body)
	}
	if w := putSettings(m, "gibtsnicht", `{"values":{}}`); w.Code != 404 {
		t.Fatal("unbekannter Platz:", w.Code)
	}
	if w := putSettings(m, "intercom", `{}`); w.Code != 400 {
		t.Fatal("ohne values:", w.Code)
	}
}
