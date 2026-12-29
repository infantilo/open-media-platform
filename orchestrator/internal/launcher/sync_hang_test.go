package launcher

import (
	"testing"
	"time"
)

// hangingList hängt in List, bis release geschlossen wird (Datenbank antwortet nicht).
type hangingList struct {
	*fakeInstanceStore
	hang    bool
	entered chan struct{}
	release chan struct{}
}

func (s *hangingList) List() ([]Instance, error) {
	if s.hang {
		close(s.entered)
		<-s.release
	}
	return s.fakeInstanceStore.List()
}

// Kap. 147: der Abgleich liest außerhalb der Sperre — die Instanzliste antwortet weiter.
func TestSyncRemoteFromStoreDoesNotBlockListWhileDatabaseHangs(t *testing.T) {
	store := &hangingList{fakeInstanceStore: newFakeInstanceStore(), entered: make(chan struct{}), release: make(chan struct{})}
	l := newWithStore(nil, "http://registry", "nats://nats", store, nil, &scriptedRequester{}, nil)
	store.hang = true
	done := make(chan struct{})
	go func() { l.SyncRemoteFromStore(); close(done) }()
	<-store.entered

	listed := make(chan struct{})
	go func() { l.List(); close(listed) }()
	select {
	case <-listed:
	case <-time.After(time.Second):
		t.Fatal("List() blocked while the database hangs")
	}
	close(store.release)
	<-done
}
