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
// catalogStages: Stufen-Typen der Verarbeitungskette aus dem Katalog — Node-Typen, die den Platz Converter oder A/V-Delay erfüllen.
// Die Hand-Liste (`mcr.stageTypes`) bleibt maßgeblich, sobald sie gesetzt ist.
func catalogStages(l *launcher.Launcher) []mcrmod.StageType {
	var out []mcrmod.StageType
	for _, e := range l.Catalog() {
		for _, p := range e.Provides {
			if p.Slot != "converter" && p.Slot != "avdelay" {
				continue
			}
			st := mcrmod.StageType{NodeType: e.Type, Label: e.Label}
			for _, m := range p.Media {
				switch m {
				case "video":
					st.Video = true
				case "audio":
					st.Audio = true
				case "data":
					st.Data = true
				}
			}
			if st.Video || st.Audio {
				out = append(out, st)
			}
		}
	}
	return out
}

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
