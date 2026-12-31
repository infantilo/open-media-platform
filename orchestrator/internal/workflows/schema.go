package workflows

import (
	"encoding/json"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/apidoc"
)

// DefinitionSchema beschreibt die Workflow-Definition für externe Werkzeuge (KI-Zugang, Integrationen). Die Struktur kommt
// aus den Go-Typen und kann deshalb nicht von ihnen abweichen; Hinweise und ein gültiges Beispiel sind ergänzt.
func DefinitionSchema() map[string]any {
	schema, components := apidoc.Schema(Definition{})
	out := map[string]any{
		"schema":     schema,
		"components": map[string]any{"schemas": components},
		"rules": []string{
			"roles: at least one; name unique; nodeType from the node type catalog",
			"connections: fromRole and toRole are role names; fromSender/toReceiver are port names, omit them if the node type has only one port",
			"a mixer or playout target (crosspoint) accepts at most one incoming connection",
			"leave bindings, host ids and environment variables out unless the person asked for them",
		},
		"formats": StandardFormatNames(),
	}
	for _, t := range Templates() {
		var doc struct {
			Definition json.RawMessage `json:"definition"`
		}
		if t.ID == "kommentarplatz" && json.Unmarshal(t.Document, &doc) == nil {
			out["example"] = doc.Definition
		}
	}
	return out
}
