package module

import (
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
)

type slotFake struct{ fake }

func (f *slotFake) Provides() []slots.Provision {
	return []slots.Provision{{Slot: "demo", Profiles: map[string]int{"basis": 1}}}
}

func TestSlotModulesNurModuleMitSlotProvider(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(&fake{name: "plain"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(&slotFake{fake{name: "demo"}}); err != nil {
		t.Fatal(err)
	}
	got := r.SlotModules()
	if len(got) != 1 || got[0].Name != "demo" || got[0].Mounted || len(got[0].Provides) != 1 || got[0].Provides[0].Slot != "demo" {
		t.Fatalf("SlotModules: %+v", got)
	}
}
