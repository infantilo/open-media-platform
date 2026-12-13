// Package agentaccess ist das Modul „KI-Zugang“ (UMSETZUNG.md Kap. 119, ARCHITECTURE.md §41). Es ist standardmäßig aus und wird mit
// `OMP_MODULES_ENABLE=agentaccess` eingeschaltet. Das Modul meldet nur die Funktionsrechte an: die Routen liegen im Kern
// (internal/httpapi/agent_*.go), weil die KI-Schranke vor dem Router sitzt und Freigaben über den eigenen Router ausgeführt werden.
package agentaccess

import "github.com/infantilo/openmediaplatform/orchestrator/internal/module"

// Module ist das KI-Zugangs-Modul.
type Module struct{}

// New legt das Modul an.
func New() *Module { return &Module{} }

func (*Module) Name() string { return Name }

// Name des Moduls (auch für `OMP_MODULES_ENABLE`).
const Name = "agentaccess"

// DefaultOff: ohne ausdrückliches Einschalten gibt es keine KI-Zugänge.
func (*Module) DefaultOff() bool { return true }

func (*Module) Mount(module.Routes, module.Deps) error { return nil }

// Features: die Funktionsrechte des KI-Zugangs.
func (*Module) Features() []module.FeatureDef {
	group := map[string]string{"de": "KI-Zugang", "en": "AI access"}
	def := func(id, de, en, dde, den string) module.FeatureDef {
		return module.FeatureDef{ID: id, Label: map[string]string{"de": de, "en": en}, Description: map[string]string{"de": dde, "en": den}, Group: group}
	}
	return []module.FeatureDef{
		def("agent.use", "KI-Zugang lesend", "AI access (read)", "Eigene KI-Zugänge anlegen, die lesen dürfen.", "Create own AI accesses that may read."),
		def("agent.stage2", "KI-Vorschläge", "AI proposals", "KI-Zugänge dürfen Vorschläge ablegen.", "AI accesses may file proposals."),
		def("agent.stage3", "KI-Anträge", "AI action requests", "KI-Zugänge dürfen Aktionen beantragen.", "AI accesses may request actions."),
		def("agent.approve", "KI-Anträge freigeben", "Approve AI requests", "Anträge einer KI freigeben oder ablehnen.", "Approve or reject requests made by an AI."),
		def("agent.logs", "KI: Protokolle lesen", "AI: read logs", "KI-Zugänge dürfen Protokolle und As-Run lesen.", "AI accesses may read logs and as-run."),
	}
}
