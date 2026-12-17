package extsvc

import (
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

// NewWithService baut ein Gateway mit einem fest eingetragenen laufenden Dienst — für Tests außerhalb des Pakets (z. B. Attrappen),
// die den echten Aufrufweg (Rolle → Route → Dienst-Token) prüfen, ohne Registry und Launcher.
func NewWithService(man Manifest, node registry.NodeView, sec Secrets, set module.NodeSettings) *Module {
	m := &Module{S: Services{Secrets: sec}, live: map[string]live{man.Name: {manifest: man, node: node}}}
	m.d.Settings = set
	return m
}
