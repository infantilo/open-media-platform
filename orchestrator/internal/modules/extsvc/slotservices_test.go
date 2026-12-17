package extsvc

import "testing"

func TestSlotServicesNurTypisierteLaufendeDienste(t *testing.T) {
	m := &Module{live: map[string]live{
		"b-ic":   {manifest: Manifest{Name: "b-ic", Kind: "intercom", Routes: []RouteDef{{Method: "GET", Path: "/p", Role: "panels"}, {Method: "GET", Path: "/x"}}}},
		"a-ohne": {manifest: Manifest{Name: "a-ohne"}},
	}}
	got := m.SlotServices()
	if len(got) != 1 || got[0].Name != "b-ic" || got[0].Kind != "intercom" || len(got[0].Roles) != 1 || got[0].Roles[0] != "panels" {
		t.Fatalf("SlotServices: %+v", got)
	}
}
