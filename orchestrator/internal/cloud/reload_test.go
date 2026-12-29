package cloud

import (
	"context"
	"testing"
)

// Kap. 147: ein Mitglied kennt beim Antritt auch die Hosts, die ein anderes seit seinem Prozessstart angelegt hat.
func TestReloadLearnsHostsOfOtherMember(t *testing.T) {
	store := &memHosts{m: map[string]Host{}}
	a := newAS(t, Policy{}).m
	b := newAS(t, Policy{}).m
	for _, m := range []*Manager{a, b} {
		if err := m.SetStore(store); err != nil {
			t.Fatal(err)
		}
	}
	h, err := a.Provision(context.Background(), "burst")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := b.Hosts(); len(got) != 1 || got[0].ID != h.ID {
		t.Fatalf("Hosts() = %+v, want %s", got, h.ID)
	}
}
