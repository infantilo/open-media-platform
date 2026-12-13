package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
)

const playlistProposal = `{"kind":"playlist","name":"Nachtschleife","target":"node-a","content":{"items":[{"kind":"hold","label":"Halt"}]}}`

func (e *agentEnv) propose(t *testing.T, token, body string) (string, bool, string) {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/v1/agent-proposals", body, bearer(token))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST proposals = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		ID    string `json:"id"`
		Valid bool   `json:"valid"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.ID, out.Valid, rec.Body.String()
}

// T1/T6/T14/T18: Ablegen ändert nichts; Stufe, Grenze, Eigentum und Obergrenze werden durchgesetzt.
func TestAgentProposals(t *testing.T) {
	e := newAgentEnv(t)
	e.limits()
	_, stage1 := e.access(agentaccess.CreateParams{Stage: 1})
	a, stage2 := e.access(agentaccess.CreateParams{Stage: 2})
	_, stage2b := e.access(agentaccess.CreateParams{Stage: 2})

	if rec := e.do(http.MethodPost, "/api/v1/agent-proposals", playlistProposal, bearer(stage1)); rec.Code != http.StatusForbidden {
		t.Fatalf("Stufe 1 → %d", rec.Code)
	}
	id, valid, _ := e.propose(t, stage2, playlistProposal)
	if !valid {
		t.Fatal("gültiger Vorschlag als ungültig gemeldet")
	}
	// ungültig: gespeichert, aber markiert; die Antwort trägt nur Kennungen, keine Meldungstexte
	_, valid, body := e.propose(t, stage2, `{"kind":"playlist","name":"x","target":"node-a","content":{"items":[{"assetId":"nirgends","label":"C"}]}}`)
	if valid || !strings.Contains(body, "unknown-asset") || strings.Contains(body, "Eintrag") {
		t.Errorf("ungültiger Vorschlag: valid=%v %s", valid, body)
	}
	_, valid, body = e.propose(t, stage2, `{"kind":"workflow","name":"w","content":{"name":"w","definition":{"roles":[{"name":"[withheld]","nodeType":"omp-source"}]}}}`)
	if valid || !strings.Contains(body, "withheld-values") {
		t.Errorf("zurückgehaltene Werte: %s", body)
	}
	// fremder Zugang: weder Liste noch Verwerfen
	if rec := e.do(http.MethodGet, "/api/v1/agent-proposals", "", bearer(stage2b)); strings.Contains(rec.Body.String(), id) {
		t.Error("fremder Zugang sieht den Vorschlag")
	}
	if rec := e.do(http.MethodPost, "/api/v1/agent-proposals/"+id+"/discard", "", bearer(stage2b)); rec.Code != http.StatusNotFound {
		t.Errorf("fremdes Verwerfen → %d", rec.Code)
	}
	// ein KI-Token kann nie übernehmen oder den vollen Inhalt lesen
	for _, req := range [][2]string{{http.MethodPost, "/api/v1/agent-proposals/" + id + "/accept"}, {http.MethodGet, "/api/v1/agent-proposals/" + id}} {
		if rec := e.do(req[0], req[1], `{}`, bearer(stage2)); rec.Code != http.StatusForbidden {
			t.Errorf("%v mit KI-Token → %d", req, rec.Code)
		}
	}
	// die Person sieht Inhalt und Prüftexte und übernimmt genau einmal
	rec := e.do(http.MethodGet, "/api/v1/agent-proposals/"+id, "", e.cookie())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "omp-playlist") || !strings.Contains(rec.Body.String(), a.ID) {
		t.Fatalf("GET als Person = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodPost, "/api/v1/agent-proposals/"+id+"/accept", `{"resultRef":"node-a"}`, e.cookie()); rec.Code != http.StatusNoContent {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodPost, "/api/v1/agent-proposals/"+id+"/accept", `{}`, e.cookie()); rec.Code != http.StatusConflict {
		t.Errorf("zweites accept = %d", rec.Code)
	}
	for i := 2; i < agentaccess.MaxProposals; i++ {
		e.propose(t, stage2, playlistProposal)
	}
	if rec := e.do(http.MethodPost, "/api/v1/agent-proposals", playlistProposal, bearer(stage2)); rec.Code != http.StatusTooManyRequests {
		t.Errorf("21. offener Vorschlag → %d", rec.Code)
	}
	// Objektgrenze
	_, scoped := e.access(agentaccess.CreateParams{Stage: 2, Scope: agentaccess.Scope{Nodes: []string{"node-b"}}})
	if rec := e.do(http.MethodPost, "/api/v1/agent-proposals", playlistProposal, bearer(scoped)); rec.Code != http.StatusNotFound {
		t.Errorf("Ziel außerhalb der Grenze → %d", rec.Code)
	}
	if n := e.writes.Load(); n != 0 {
		t.Fatalf("Vorschläge haben den Node %d-mal verändert", n)
	}
}

// Stufe 3 als höchste Stufe: der Verweigerungstest über alle Routen deckt Stufe 2 mit ab; Stufe 1 und 2 sehen zusätzlich nichts.
func TestAgentStageTwoRoutesAreListed(t *testing.T) {
	for _, pattern := range []string{"GET /api/v1/agent-proposals/{id}", "POST /api/v1/agent-proposals/{id}/accept"} {
		if _, ok := agentRoutes[pattern]; ok {
			t.Errorf("%s darf nicht in der Freigabeliste stehen", pattern)
		}
	}
}
