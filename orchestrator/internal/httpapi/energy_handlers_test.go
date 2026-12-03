package httpapi

import (
	"math"
	"testing"
)

func TestEstimateWorkflowEnergy(t *testing.T) {
	p, c1, c2 := 40.0, 1.0, 0.5
	hosts := map[string]energyHost{"": {PowerW: &p, Source: "rapl", BusyCores: 2}, "x": {Source: "rapl", BusyCores: 4}}
	got := estimateWorkflowEnergy("w", []energyInstance{{HostID: "", Cores: &c1}, {HostID: "", Cores: &c2}, {HostID: "x", Cores: &c1}, {HostID: ""}}, hosts, map[string]float64{"": 1.5})
	if got.Watts == nil || math.Abs(*got.Watts-30) > 1e-9 || got.Counted != 2 || got.Total != 4 {
		t.Errorf("%+v", got)
	}
	// Instanzsumme über der Host-Messung: nie mehr als die Host-Leistung verteilen.
	got = estimateWorkflowEnergy("w", []energyInstance{{Cores: &c1}}, map[string]energyHost{"": {PowerW: &p, BusyCores: 0.1}}, map[string]float64{"": 1})
	if got.Watts == nil || *got.Watts != 40 {
		t.Errorf("Deckel: %+v", got)
	}
	if got := estimateWorkflowEnergy("w", []energyInstance{{HostID: "x", Cores: &c1}}, hosts, nil); got.Watts != nil {
		t.Errorf("ohne Messwert kein Watt: %+v", got)
	}
}
