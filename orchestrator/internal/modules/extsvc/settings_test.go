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

func TestSlotGeheimnisNurSchreibenVerschluesselt(t *testing.T) {
	set := memSettings{}
	m := &Module{}
	m.d.Settings = set
	get := func() map[string]any {
		r := httptest.NewRequest("GET", "/api/v1/slots/graphics/settings", nil)
		r.SetPathValue("type", "graphics")
		g := httptest.NewRecorder()
		m.getSlotSettings(g, r)
		var out map[string]any
		_ = json.Unmarshal(g.Body.Bytes(), &out)
		if strings.Contains(g.Body.String(), "s3cret-token") {
			t.Fatal("Geheimnis ausgeliefert:", g.Body)
		}
		return out
	}
	// Ohne Schlüssel: Geheimnis wird abgelehnt, nichts gespeichert.
	if w := putSettings(m, "graphics", `{"values":{"renderer_url":"http://r:8090","renderer_token":"s3cret-token"}}`); w.Code != 400 || len(set) != 0 {
		t.Fatalf("ohne Schlüssel: %d %s", w.Code, w.Body)
	}
	if err := m.SetSecretKey("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="); err != nil {
		t.Fatal(err)
	}
	// Ungültige Adresse und falscher Typ: je Feld abgelehnt.
	w := putSettings(m, "graphics", `{"values":{"renderer_url":"http://u:p@r","renderer_token":5}}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "renderer_url") || !strings.Contains(w.Body.String(), "renderer_token") || len(set) != 0 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	w = putSettings(m, "graphics", `{"values":{"renderer_url":"http://r:8090","renderer_token":"s3cret-token"}}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), "s3cret-token") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for k, v := range set {
		if strings.Contains(string(v), "s3cret-token") {
			t.Fatalf("Klartext unter %s gespeichert", k)
		}
	}
	if s := get(); s["secretsSet"].(map[string]any)["renderer_token"] != true || s["values"].(map[string]any)["renderer_token"] != nil {
		t.Fatalf("%v", s)
	}
	values, sec, err := m.SlotConfig("graphics")
	if err != nil || sec["renderer_token"] != "s3cret-token" || values["renderer_url"] != "http://r:8090" || values["default_provider"] != "builtin" {
		t.Fatalf("%v %v %v", values, sec, err)
	}
	// Leer = behalten, null = löschen.
	if w := putSettings(m, "graphics", `{"values":{"renderer_url":"http://r:8091","renderer_token":""}}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if _, sec, _ := m.SlotConfig("graphics"); sec["renderer_token"] != "s3cret-token" {
		t.Fatal("leer muss behalten")
	}
	if w := putSettings(m, "graphics", `{"values":{"renderer_url":"","renderer_token":null}}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if _, sec, _ := m.SlotConfig("graphics"); len(sec) != 0 {
		t.Fatal("null muss löschen", sec)
	}
	if get()["secretsSet"].(map[string]any)["renderer_token"] != false {
		t.Fatal("secretsSet nach Löschen")
	}
	// Anderer Schlüssel: nicht lesbar, Fehler statt Unsinn.
	_ = putSettings(m, "graphics", `{"values":{"renderer_token":"x"}}`)
	_ = m.SetSecretKey("HxweHRwbGhkYFxYVFBMSERAPDg0MCwoJCAcGBQQDAgE=")
	if _, _, err := m.SlotConfig("graphics"); err == nil {
		t.Fatal("falscher Schlüssel muss Fehler geben")
	}
}
