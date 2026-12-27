package workflows

import (
	"encoding/json"
	"os"
	"testing"
)

// Die mitgelieferten Workflow-Vorlagen müssen importierbar bleiben: bekannte Node-Typen, gültige Definition.
func TestShippedTemplates(t *testing.T) {
	var catalog []struct{ Type string }
	raw, err := os.ReadFile("../../../deploy/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, c := range catalog {
		known[c.Type] = true
	}
	ids := map[string]bool{}
	for _, shippedTemplate := range Templates() {
		ids[shippedTemplate.ID] = true
		t.Run(shippedTemplate.ID, func(t *testing.T) {
			var tpl ExportedWorkflow
			if err := json.Unmarshal(shippedTemplate.Document, &tpl); err != nil {
				t.Fatal(err)
			}
			roles := map[string]bool{}
			for _, r := range tpl.Definition.Roles {
				roles[r.Name] = true
				if !known[r.NodeType] {
					t.Errorf("unbekannter Node-Typ %q", r.NodeType)
				}
			}
			for _, c := range tpl.Definition.Connections {
				if !roles[c.FromRole] || !roles[c.ToRole] {
					t.Errorf("Verbindung ohne Rolle: %s → %s", c.FromRole, c.ToRole)
				}
			}
			svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
			if _, err := svc.Create(tpl.Name, tpl.Definition, nil, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	// Jede Datei im Ordner steht auch in der Liste.
	entries, err := shippedFS.ReadDir("templates")
	if err != nil || len(entries) != len(ids) {
		t.Fatalf("Dateien %d, Liste %d (%v)", len(entries), len(ids), err)
	}
}
