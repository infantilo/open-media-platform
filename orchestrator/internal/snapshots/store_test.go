package snapshots

import (
	"database/sql"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
)

// testDB liefert eine migrierte, verbundene Datenbank für Tests und
// leert die snapshots-Tabelle davor/danach — anders als layouts' per-Test
// eindeutigem Namen liest List() hier alle Zeilen, Tests würden sich sonst
// gegenseitig verfälschen. Sicher, weil Go-Tests innerhalb eines Pakets
// standardmäßig sequenziell laufen (kein t.Parallel() hier) UND weil
// dbtest.Open() auf eine von OMP_POSTGRES_URL ABGELEITETE, isolierte
// Testdatenbank verbindet, NIEMALS auf die per OMP_POSTGRES_URL
// angegebene Datenbank selbst (docs/decisions.md Nachtrag 128: ein
// früherer Vorfall verlor echte Workflows genau über dieses Muster, s.
// dortige Doku für die volle Herleitung).
func testDB(t *testing.T) *sql.DB {
	t.Helper()
	database := dbtest.Open(t)
	if _, err := database.Exec(`DELETE FROM snapshots`); err != nil {
		t.Fatalf("cleanup snapshots table: %v", err)
	}
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM snapshots`) })
	return database
}

func TestGetUnknownIDReturnsNotFound(t *testing.T) {
	s := NewStore(testDB(t))
	_, err := s.Get("does-not-exist")
	if err != ErrNotFound {
		t.Fatalf("Get() error = %v, want ErrNotFound", err)
	}
}

func TestPutThenGetRoundTrips(t *testing.T) {
	s := NewStore(testDB(t))
	snap := Snapshot{ID: "s1", Label: "Szene 1", Edges: []Edge{{FromSender: "a", ToReceiver: "b"}}}

	if err := s.Put(snap); err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	got, err := s.Get("s1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Label != "Szene 1" || len(got.Edges) != 1 {
		t.Errorf("Get() = %+v, want roundtripped snapshot", got)
	}
}

func TestListReturnsEmptySliceInitially(t *testing.T) {
	s := NewStore(testDB(t))
	list, err := s.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if list == nil || len(list) != 0 {
		t.Errorf("List() = %v, want empty non-nil slice", list)
	}
}

func TestListOrdersByCreatedAt(t *testing.T) {
	s := NewStore(testDB(t))
	now := time.Now()
	_ = s.Put(Snapshot{ID: "later", CreatedAt: now.Add(time.Minute)})
	_ = s.Put(Snapshot{ID: "earlier", CreatedAt: now})

	list, err := s.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list) != 2 || list[0].ID != "earlier" || list[1].ID != "later" {
		t.Fatalf("List() = %+v, want [earlier, later]", list)
	}
}

func TestDeleteRemovesSnapshotAndReportsUnknown(t *testing.T) {
	s := NewStore(testDB(t))
	if err := s.Put(Snapshot{ID: "d1", Label: "weg"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("d1"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := s.Get("d1"); err != ErrNotFound {
		t.Fatalf("Get() nach Delete = %v, want ErrNotFound", err)
	}
	if err := s.Delete("d1"); err != ErrNotFound {
		t.Fatalf("zweites Delete() = %v, want ErrNotFound", err)
	}
}
