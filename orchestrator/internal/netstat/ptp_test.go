package netstat

import "testing"

func TestAggregate(t *testing.T) {
	gm := func(s string) *string { return &s }
	hosts := []HostRef{{ID: "", Name: "lokal"}, {ID: "h2", Name: "B"}, {ID: "h3", Name: "C"}}
	same := []PTPNode{{NodeID: "a", HostID: "", Synced: true, GMID: gm("x")}, {NodeID: "b", HostID: "h2", Synced: true, GMID: gm("x")}}
	v := Aggregate(same, hosts)
	if v.Hosts[0].State != PTPLocked || v.Hosts[1].State != PTPLocked || v.Hosts[2].State != PTPNone || len(Disagreeing(same)) != 0 {
		t.Fatalf("gleich: %+v", v.Hosts)
	}
	diff := []PTPNode{{NodeID: "a", Synced: true, GMID: gm("x")}, {NodeID: "b", HostID: "h2", Synced: true, GMID: gm("y")}, {NodeID: "c", HostID: "h3", Synced: false}}
	v = Aggregate(diff, hosts)
	if v.Hosts[0].State != PTPDisagree || v.Hosts[1].State != PTPDisagree || v.Hosts[2].State != PTPUnlocked || len(Disagreeing(diff)[0]) != 2 {
		t.Fatalf("verschieden: %+v", v.Hosts)
	}
	// verschiedene Domains sind keine Uneinigkeit
	diff[1].Domain = 5
	if len(Disagreeing(diff)) != 0 {
		t.Fatal("Domains vermischt")
	}
}

func TestAggregateWithService(t *testing.T) {
	gm := "x"
	hosts := []HostRef{
		{ID: "a", Service: &PTPService{Synced: true, GMID: "x"}},
		{ID: "b", Service: &PTPService{Synced: true, GMID: "y"}},
		{ID: "c", Service: &PTPService{Error: "no-answer"}},
	}
	v := Aggregate([]PTPNode{{NodeID: "n", HostID: "a", Synced: true, GMID: &gm}}, hosts)
	if v.Hosts[0].State != PTPDisagree || v.Hosts[0].Nodes != 1 || v.Hosts[1].State != PTPDisagree || v.Hosts[1].Nodes != 0 {
		t.Fatalf("uneinig: %+v", v.Hosts)
	}
	if v.Hosts[2].State != PTPNone || v.Hosts[2].Service == nil || len(v.Nodes) != 1 {
		t.Fatalf("ohne Antwort: %+v", v)
	}
}
