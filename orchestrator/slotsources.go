package main

import (
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	extsvcmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
)

// slotSources verdrahtet den Sammler der Plätze (`GET /api/v1/slots`) mit Modulen, Dienst-Gateway, Katalog und den
// MCR-Einstellungen. Nur lesend.
func slotSources(reg *module.Registry, ext *extsvcmod.Module, mcr *mcrmod.Module, l *launcher.Launcher) slots.Sources {
	return slots.Sources{
		Modules:   reg.SlotModules,
		Services:  ext.SlotServices,
		McrSlots:  mcr.SlotSettings,
		McrStrict: mcr.SlotStrict,
		Bindings:  ext.Bindings,
		Catalog: func() []slots.CatalogProvision {
			var out []slots.CatalogProvision
			for _, e := range l.Catalog() {
				if len(e.Provides) > 0 {
					out = append(out, slots.CatalogProvision{NodeType: e.Type, Provides: e.Provides})
				}
			}
			return out
		},
	}
}
