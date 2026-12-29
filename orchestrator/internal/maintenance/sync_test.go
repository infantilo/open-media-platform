package maintenance

import "testing"

// Kap. 147: die Datenbank ist die gemeinsame Quelle aller Cluster-Mitglieder.
type sharedFlags struct{ on map[string]bool }

func (f sharedFlags) SetMaintenance(id string, on bool) error {
	if on {
		f.on[id] = true
	} else {
		delete(f.on, id)
	}
	return nil
}

func (f sharedFlags) MaintenanceHosts() ([]string, error) {
	var ids []string
	for id := range f.on {
		ids = append(ids, id)
	}
	return ids, nil
}

func TestRestoreFollowsOtherMember(t *testing.T) {
	flags := sharedFlags{on: map[string]bool{}}
	gateB := &fakeGate{on: map[string]bool{}}
	release := make(chan struct{})
	close(release)
	ev := &fakeEvac{release: release}
	a := NewManager(flags, &fakeGate{on: map[string]bool{}}, ev, fakeInsts{}, nil)
	b := NewManager(flags, gateB, ev, fakeInsts{}, nil)

	if err := a.Enter("h"); err != nil {
		t.Fatal(err)
	}
	if err := b.Restore(); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Status("h"); !ok || !gateB.on["h"] {
		t.Fatal("B muss die auf A gesetzte Sperre übernehmen")
	}
	if err := a.Leave("h"); err != nil {
		t.Fatal(err)
	}
	if err := b.Restore(); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Status("h"); ok || gateB.on["h"] {
		t.Fatal("B muss die auf A aufgehobene Sperre zurücknehmen")
	}
}
