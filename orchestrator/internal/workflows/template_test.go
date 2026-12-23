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
	raw, err = os.ReadFile("../../../deploy/templates/redundanter-sendeweg.workflow.json")
	if err != nil {
		t.Fatal(err)
	}
	var tpl ExportedWorkflow
	if err := json.Unmarshal(raw, &tpl); err != nil {
		t.Fatal(err)
	}
	for _, r := range tpl.Definition.Roles {
		if !known[r.NodeType] {
			t.Errorf("unbekannter Node-Typ %q", r.NodeType)
		}
	}
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	if _, err := svc.Create(tpl.Name, tpl.Definition, nil, ""); err != nil {
		t.Fatal(err)
	}
	if w := redundancyWarnings(tpl.Definition, map[string]string{}); len(w) == 0 {
		t.Error("auf einem einzigen Host muss die Startvorschau warnen")
	}
}
