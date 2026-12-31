package workflows

import (
	"encoding/json"
	"strings"
	"testing"
)

// Jedes Feld jeder mitgelieferten Vorlage muss im Schema stehen, und die Vorlage muss die Prüfung bestehen.
func TestDefinitionSchemaCoversShippedTemplates(t *testing.T) {
	raw, err := json.Marshal(DefinitionSchema())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Schema     map[string]any `json:"schema"`
		Components struct {
			Schemas map[string]map[string]any `json:"schemas"`
		} `json:"components"`
		Example any `json:"example"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Example == nil {
		t.Fatalf("Schema unvollständig: %v", err)
	}
	var check func(path string, schema map[string]any, v any)
	check = func(path string, schema map[string]any, v any) {
		if ref, ok := schema["$ref"].(string); ok {
			schema = doc.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")]
		}
		switch x := v.(type) {
		case map[string]any:
			props, _ := schema["properties"].(map[string]any)
			extra, _ := schema["additionalProperties"].(map[string]any)
			for k, c := range x {
				if p, ok := props[k].(map[string]any); ok {
					check(path+"."+k, p, c)
				} else if extra != nil {
					check(path+"."+k, extra, c)
				} else if len(schema) > 0 {
					t.Errorf("%s.%s fehlt im Schema", path, k)
				}
			}
		case []any:
			items, _ := schema["items"].(map[string]any)
			for _, c := range x {
				check(path+"[]", items, c)
			}
		}
	}
	for _, tpl := range Templates() {
		var d struct {
			Definition map[string]any `json:"definition"`
		}
		var typed struct {
			Definition Definition `json:"definition"`
		}
		if json.Unmarshal(tpl.Document, &d) != nil || json.Unmarshal(tpl.Document, &typed) != nil {
			t.Fatal(tpl.ID)
		}
		check(tpl.ID, doc.Schema, d.Definition)
		for _, p := range Problems(typed.Definition) {
			t.Errorf("%s: %v", tpl.ID, p.Err)
		}
	}
}
