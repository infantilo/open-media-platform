package workflows

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Wettläufe beim Starten und Speichern (Kap. 146).

// hookClaimer ruft vor dem ersten Claim einmal hook auf — dort läuft der zweite, schnellere Start.
type hookClaimer struct {
	*fakeIOPortClaimer
	hook func()
}

func (h *hookClaimer) Claim(cardType, direction, host, workflowID, role, instanceID string) (string, string, bool, error) {
	if f := h.hook; f != nil {
		h.hook = nil
		f()
	}
	return h.fakeIOPortClaimer.Claim(cardType, direction, host, workflowID, role, instanceID)
}

func TestLosingStartKeepsWinnersIOPortClaim(t *testing.T) {
	for _, ports := range []int{1, 2} {
		original := registrationTimeout.Load()
		registrationTimeout.Store(200 * time.Millisecond)
		defer registrationTimeout.Store(original)

		svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
		avail := []fakeIOPort{
			{hostID: "host-1", portID: "0-in", cardType: "decklink", direction: "in"},
			{hostID: "host-1", portID: "1-in", cardType: "decklink", direction: "in"},
		}
		claimer := &hookClaimer{fakeIOPortClaimer: newFakeIOPortClaimer(avail[:ports]...)}
		svc.SetIOPortClaimer(claimer)
		def := Definition{Roles: []Role{{Name: "ingest", NodeType: "omp-capture-card", RequiredIOPort: &IOPortRequirement{CardType: "decklink", Direction: "in"}}}}
		wf, err := svc.Create("wf", def, nil, "")
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		claimer.hook = func() {
			if err := svc.Start(context.Background(), wf.ID); err != nil {
				t.Fatalf("second Start() error = %v", err)
			}
		}
		if err := svc.Start(context.Background(), wf.ID); !errors.Is(err, ErrNotStopped) {
			t.Errorf("ports=%d: losing Start() error = %v, want ErrNotStopped", ports, err)
		}
		if got := claimer.claimCount(); got != 1 {
			t.Errorf("ports=%d: claimCount() = %d, want 1 (the winner's claim)", ports, got)
		}
		waitForStatus(t, svc, wf.ID, StatusFailed) // Lauf zu Ende abwarten (kein Node registriert sich)
	}
}

// swapStore tauscht einmal, während gespeichert wird, die Instanz einer Rolle (wie eine Übernahme).
type swapStore struct {
	*fakeStore
	swap func()
}

func (s *swapStore) fire() {
	if f := s.swap; f != nil {
		s.swap = nil
		f()
	}
}

func (s *swapStore) Get(id string) (Workflow, error) {
	wf, err := s.fakeStore.Get(id)
	s.fire()
	return wf, err
}

func (s *swapStore) Mutate(id string, fn func(*Workflow) error) (Workflow, error) {
	s.fire()
	return s.fakeStore.Mutate(id, fn)
}

func TestUpdateKeepsConcurrentRuntimeChange(t *testing.T) {
	store := &swapStore{fakeStore: newFakeStore()}
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	def := Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}
	_ = store.Put(Workflow{ID: "w1", Name: "wf", Definition: def, Status: StatusStarted, Runtime: map[string]RoleRuntime{"src": {InstanceID: "old"}}})
	store.swap = func() {
		if _, err := store.fakeStore.Mutate("w1", func(w *Workflow) error {
			w.Runtime = map[string]RoleRuntime{"src": {InstanceID: "new"}}
			return nil
		}); err != nil {
			t.Fatalf("swap: %v", err)
		}
	}
	if _, err := svc.Update("w1", "renamed", def); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	got, _ := store.fakeStore.Get("w1")
	if got.Runtime["src"].InstanceID != "new" || got.Name != "renamed" {
		t.Errorf("after Update: instance %q name %q, want new/renamed", got.Runtime["src"].InstanceID, got.Name)
	}
}

func TestUpdateRejectsStaleRevision(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	def := Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}
	wf, err := svc.Create("wf", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	seen := wf.Definition // beide Bearbeiter öffnen diesen Stand
	if seen.Revision != 1 {
		t.Fatalf("Revision after Create = %d, want 1", seen.Revision)
	}
	first, err := svc.Update(wf.ID, "first", seen)
	if err != nil || first.Definition.Revision != 2 {
		t.Fatalf("first Update() = revision %d, %v; want 2, nil", first.Definition.Revision, err)
	}
	if _, err := svc.Update(wf.ID, "second", seen); !errors.Is(err, ErrStaleDefinition) {
		t.Errorf("second Update() error = %v, want ErrStaleDefinition", err)
	}
	if got, _ := svc.Get(wf.ID); got.Name != "first" {
		t.Errorf("Name = %q, want first", got.Name)
	}
	seen.Revision = 0 // Aufrufer ohne Angabe
	if _, err := svc.Update(wf.ID, "script", seen); err != nil {
		t.Errorf("Update() without revision error = %v", err)
	}
}
