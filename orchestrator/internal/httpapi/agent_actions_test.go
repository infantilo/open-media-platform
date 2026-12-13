package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
)

// restartingLauncher meldet die Zahl der Neustarts aus dem Test.
type restartingLauncher struct {
	LauncherService
	e *agentEnv
}

func (l restartingLauncher) List() []launcher.Instance {
	out := append([]launcher.Instance(nil), l.LauncherService.List()...)
	for i := range out {
		out[i].RestartCount = int(l.e.restarts.Load())
	}
	return out
}

func (e *agentEnv) cookieOf(t *testing.T, name string) map[string]string {
	t.Helper()
	tok, _, err := e.authSvc.Login(context.Background(), name, "Test-Passwort-123!")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{"Cookie": sessionCookieName + "=" + tok, "Sec-Fetch-Site": "same-origin"}
}

func (e *agentEnv) request(t *testing.T, token, body string) (string, string) {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/v1/agent-actions", body, bearer(token))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST agent-actions = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	a, err := e.store.Action(context.Background(), out.ID)
	if err != nil {
		t.Fatal(err)
	}
	return a.ID, a.Hash
}

func (e *agentEnv) approve(id, hash string, h map[string]string) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/api/v1/agent-actions/"+id+"/approve", `{"hash":"`+hash+`"}`, h)
}

const gainChange = `{"nodeId":"node-a","kind":"param","name":"gain","value":-6,"reason":"leiser"}`

// T3/T9/T10/T11/T12/T17/T18: ohne Freigabe eines Menschen passiert nichts; die Freigabe führt genau einmal genau das Gezeigte aus.
func TestAgentActions(t *testing.T) {
	e := newAgentEnv(t)
	e.limits()
	_, tok := e.access(agentaccess.CreateParams{Stage: 3})
	_, stage2 := e.access(agentaccess.CreateParams{Stage: 2})
	anna, bert := e.cookie(), e.cookieOf(t, e.other)

	if rec := e.do(http.MethodPost, "/api/v1/agent-actions", gainChange, bearer(stage2)); rec.Code != http.StatusForbidden {
		t.Fatalf("Stufe 2 → %d", rec.Code)
	}
	for name, body := range map[string]string{
		"außerhalb des Bereichs": `{"nodeId":"node-a","kind":"param","name":"gain","value":99}`,
		"falscher Typ":           `{"nodeId":"node-a","kind":"param","name":"gain","value":"laut"}`,
		"nur lesen":              `{"nodeId":"node-a","kind":"param","name":"uri","value":"x"}`,
		"unbekannt":              `{"nodeId":"node-a","kind":"method","name":"format"}`,
		"gesperrte Methode":      `{"nodeId":"node-a","kind":"method","name":"take"}`,
		"Pfadtrick":              `{"nodeId":"node-a","kind":"method","name":"../reset"}`,
		"unbekanntes Argument":   `{"nodeId":"node-a","kind":"method","name":"reset","args":{"x":1}}`,
	} {
		if rec := e.do(http.MethodPost, "/api/v1/agent-actions", body, bearer(tok)); rec.Code != http.StatusBadRequest {
			t.Errorf("%s → %d %s", name, rec.Code, rec.Body)
		}
	}

	id, hash := e.request(t, tok, gainChange)
	if e.writes.Load() != 0 {
		t.Fatal("Antrag allein hat den Node verändert")
	}
	// Freigabe ist keinem Token möglich, weder dem KI-Token noch dem Sitzungs-Token als Bearer, und nicht aus fremder Herkunft.
	foreign := map[string]string{"Cookie": bert["Cookie"], "Origin": "http://boese.example", "Sec-Fetch-Site": "cross-site"}
	sameHostOtherPort := map[string]string{"Cookie": bert["Cookie"], "Origin": "http://example.com:9443", "Sec-Fetch-Site": "same-site"}
	for name, h := range map[string]map[string]string{"KI-Token": bearer(tok), "Sitzungs-JWT": bearer(e.session), "fremde Herkunft": foreign, "zweiter Ursprung": sameHostOtherPort} {
		if rec := e.approve(id, hash, h); rec.Code != http.StatusForbidden && rec.Code != http.StatusUnauthorized {
			t.Errorf("%s → %d %s", name, rec.Code, rec.Body)
		}
	}
	// Vier Augen bei „onair“ (Standard): die antragstellende Person nicht.
	if rec := e.approve(id, hash, anna); rec.Code != http.StatusForbidden {
		t.Errorf("eigene Freigabe → %d", rec.Code)
	}
	if rec := e.approve(id, "0"+hash[1:]+"x", bert); rec.Code != http.StatusConflict {
		t.Errorf("falscher Hash → %d", rec.Code)
	}
	if e.writes.Load() != 0 {
		t.Fatal("abgelehnte Freigaben haben den Node verändert")
	}
	// Vorbedingungen: Wert geändert, Instanz neu gestartet.
	e.value.Store(float64(7))
	if rec := e.approve(id, hash, bert); rec.Code != http.StatusConflict {
		t.Errorf("geänderter Wert → %d", rec.Code)
	}
	e.value.Store(float64(3))
	e.restarts.Store(1)
	if rec := e.approve(id, hash, bert); rec.Code != http.StatusConflict {
		t.Errorf("neu gestartete Instanz → %d", rec.Code)
	}
	e.restarts.Store(0)

	// zehn gleichzeitige Freigaben: genau eine Ausführung
	var wg sync.WaitGroup
	codes := make(chan int, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- e.approve(id, hash, bert).Code
		}()
	}
	wg.Wait()
	close(codes)
	ok := 0
	for c := range codes {
		if c == http.StatusOK {
			ok++
		} else if c != http.StatusConflict {
			t.Errorf("parallele Freigabe → %d", c)
		}
	}
	if ok != 1 || e.writes.Load() != 1 || e.value.Load() != float64(-6) {
		t.Fatalf("ok=%d writes=%d value=%v", ok, e.writes.Load(), e.value.Load())
	}
	if rec := e.approve(id, hash, bert); rec.Code != http.StatusConflict {
		t.Errorf("zweite Freigabe → %d", rec.Code)
	}

	// abgelaufen
	id, hash = e.request(t, tok, gainChange)
	if _, err := e.db.Exec(`UPDATE agent_actions SET expires_at = now() - interval '1 second' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if rec := e.approve(id, hash, bert); rec.Code != http.StatusGone {
		t.Errorf("abgelaufen → %d", rec.Code)
	}
	// abgelehnt
	id, hash = e.request(t, tok, gainChange)
	if rec := e.do(http.MethodPost, "/api/v1/agent-actions/"+id+"/reject", "", bert); rec.Code != http.StatusNoContent {
		t.Fatalf("reject = %d", rec.Code)
	}
	if rec := e.approve(id, hash, bert); rec.Code != http.StatusConflict {
		t.Errorf("Freigabe nach Ablehnung → %d", rec.Code)
	}
	if e.writes.Load() != 1 {
		t.Fatalf("writes = %d", e.writes.Load())
	}

	// T9: in der Datenbank veränderte Anfrage — weder mit dem alten noch mit dem neuen Hash wird etwas ausgeführt.
	id, hash = e.request(t, tok, gainChange)
	if _, err := e.db.Exec(`UPDATE agent_actions SET canonical = replace(canonical, '-6', '10') WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if rec := e.approve(id, hash, bert); rec.Code != http.StatusConflict || e.writes.Load() != 1 {
		t.Errorf("veränderte Anfrage → %d, writes %d", rec.Code, e.writes.Load())
	}

	// ein anderer Zugang sieht die Anträge nicht
	_, other := e.access(agentaccess.CreateParams{Stage: 3})
	if rec := e.do(http.MethodGet, "/api/v1/agent-actions", "", bearer(other)); strings.Contains(rec.Body.String(), id) {
		t.Error("fremder Zugang sieht den Antrag")
	}
	// Person ohne operate kann nicht freigeben; antragstellende Person ohne operate kann nicht beantragen
	id, hash = e.request(t, tok, gainChange)
	if err := e.authz.DeleteBySubject(e.other); err != nil {
		t.Fatal(err)
	}
	if rec := e.approve(id, hash, bert); rec.Code != http.StatusForbidden {
		t.Errorf("Freigebende ohne operate → %d %s", rec.Code, rec.Body)
	}
	if err := e.authz.DeleteBySubject(e.person); err != nil {
		t.Fatal(err)
	}
	if rec := e.do(http.MethodPost, "/api/v1/agent-actions", gainChange, bearer(tok)); rec.Code != http.StatusForbidden {
		t.Errorf("Antrag ohne operate → %d", rec.Code)
	}
	if e.writes.Load() != 1 {
		t.Fatalf("writes = %d", e.writes.Load())
	}
}

// Stufe 3 ohne getrennten Ursprung für Node-Oberflächen wird abgelehnt (mit Fehlercode).
func TestAgentActionsNeedIsolation(t *testing.T) {
	h := &agentActions{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent-actions", nil)
	req = req.WithContext(context.WithValue(req.Context(), agentGrantKey{}, agentaccess.Grant{Stage: 3}))
	h.create(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "OMP-6004") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
