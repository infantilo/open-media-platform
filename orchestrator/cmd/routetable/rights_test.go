package main

import "testing"

// Kap. 154: jede Schreibroute mit reiner Anmeldepflicht nennt ihr tatsächliches Recht; jede stabile Route gibt es.
func TestRightsAndStability(t *testing.T) {
	routes, err := collect("../../internal/httpapi,../../internal/modules")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range routes {
		seen[r.Method+" "+r.Path] = true
		if needsRights(r) && r.Rights == "" {
			t.Errorf("%s %s: Recht fehlt in rights.go", r.Method, r.Path)
		}
	}
	for k := range handlerRights {
		if !seen[k] {
			t.Errorf("rights.go nennt unbekannte Route %s", k)
		}
	}
	for k := range stable {
		if !seen[k] {
			t.Errorf("stabile Route nicht registriert: %s", k)
		}
	}
}
