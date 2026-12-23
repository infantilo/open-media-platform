package workflows

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
)

// testDB liefert eine migrierte, verbundene Datenbank für Tests — eine
// von OMP_POSTGRES_URL ABGELEITETE, isolierte Testdatenbank
// ("<db>_test"), NIEMALS die per OMP_POSTGRES_URL angegebene Datenbank
// selbst (dbtest.Open, docs/decisions.md Nachtrag 128: ein früherer
// Vorfall, "Regieplatz 1"/"PC-MXL-Test" per echtem `go test`-Lauf gegen
// die reale Dev-Postgres verloren, weil dieses testDB() früher direkt
// dort per `DELETE FROM workflows` aufräumte — s. dortige Doku für die
// volle Herleitung).
func testDB(t *testing.T) *sql.DB {
	t.Helper()
	database := dbtest.Open(t)
	if _, err := database.Exec(`DELETE FROM workflows`); err != nil {
		t.Fatalf("cleanup workflows table: %v", err)
	}
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM workflows`) })
	return database
}

func TestStoreGetUnknownIDReturnsNotFound(t *testing.T) {
	s := NewStore(testDB(t))
	_, err := s.Get("does-not-exist")
	if err != ErrNotFound {
		t.Fatalf("Get() error = %v, want ErrNotFound", err)
	}
}

func TestStorePutThenGetRoundTrips(t *testing.T) {
	s := NewStore(testDB(t))
	wf := Workflow{
		ID:     "wf1",
		Name:   "Regieplatz",
		Status: StatusStopped,
		Definition: Definition{
			Roles:       []Role{{Name: "src", NodeType: "omp-source"}},
			Connections: []Connection{{FromRole: "src", ToRole: "src"}},
		},
	}
	if err := s.Put(wf); err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	got, err := s.Get("wf1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Name != "Regieplatz" || len(got.Definition.Roles) != 1 {
		t.Errorf("Get() = %+v, want roundtripped workflow", got)
	}
}

func TestStorePutOverwritesExisting(t *testing.T) {
	s := NewStore(testDB(t))
	_ = s.Put(Workflow{ID: "wf1", Name: "v1", Status: StatusStopped})
	_ = s.Put(Workflow{ID: "wf1", Name: "v2", Status: StatusStarted})

	got, err := s.Get("wf1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Name != "v2" || got.Status != StatusStarted {
		t.Errorf("Get() = %+v, want overwritten to v2/started", got)
	}
}

func TestStoreListReturnsEmptySliceInitially(t *testing.T) {
	s := NewStore(testDB(t))
	list, err := s.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if list == nil || len(list) != 0 {
		t.Errorf("List() = %v, want empty non-nil slice", list)
	}
}

func TestStoreDeleteIsIdempotent(t *testing.T) {
	s := NewStore(testDB(t))
	_ = s.Put(Workflow{ID: "wf1", Name: "v1", Status: StatusStopped})

	if err := s.Delete("wf1"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if err := s.Delete("wf1"); err != nil {
		t.Fatalf("Delete() second call error = %v, want nil (idempotent)", err)
	}
	if _, err := s.Get("wf1"); err != ErrNotFound {
		t.Fatalf("Get() after Delete() error = %v, want ErrNotFound", err)
	}
}

func TestStoreUpdateSchedulesRoundTrips(t *testing.T) {
	s := NewStore(testDB(t))
	at := mustParseTime(t, "2026-07-20T08:00:00Z")
	wf := Workflow{
		ID:     "wf1",
		Name:   "Regieplatz",
		Status: StatusStopped,
		Definition: Definition{
			Roles: []Role{{Name: "src", NodeType: "omp-source"}},
		},
	}
	if err := s.Put(wf); err != nil {
		t.Fatalf("Put() error = %v", err)
	}

	if err := s.UpdateSchedules("wf1", []Schedule{{ID: "s1", Kind: ScheduleOnce, Action: ScheduleActionStart, At: &at}}); err != nil {
		t.Fatalf("UpdateSchedules() error = %v", err)
	}

	got, err := s.Get("wf1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if len(got.Definition.Schedules) != 1 || got.Definition.Schedules[0].ID != "s1" {
		t.Fatalf("Get() Schedules = %+v, want one entry s1", got.Definition.Schedules)
	}
	// Übrige Felder (insbesondere Name/Status, per Put() geschrieben)
	// müssen von UpdateSchedules unangetastet bleiben — es ändert
	// ausschließlich den definition.schedules-Pfad.
	if got.Name != "Regieplatz" || got.Status != StatusStopped {
		t.Fatalf("Get() = %+v, want Name/Status untouched by UpdateSchedules", got)
	}
}

// TestStoreUpdateSchedulesSurvivesLaterConcurrentPut reproduziert den
// live gefundenen Race (2026-07-18, docs/decisions.md): runStart/
// runStop schreiben über Put() den *gesamten* Workflow-Blob mehrfach
// während einer Hintergrund-Operation zurück. Ein Get()+Put()-Ansatz im
// Scheduler wird von einem SPÄTEREN, blinden Put() rückgängig gemacht —
// genau das hat das dreifache Feuern eines "once"-Schedules verursacht.
// UpdateSchedules (jsonb_set auf nur den schedules-Unterpfad) übersteht
// das, solange sein eigener Aufruf NACH dem Blind-Put() liegt.
func TestStoreUpdateSchedulesSurvivesLaterConcurrentPut(t *testing.T) {
	s := NewStore(testDB(t))
	wf := Workflow{ID: "wf1", Name: "Regieplatz", Status: StatusStopped}
	if err := s.Put(wf); err != nil {
		t.Fatalf("Put() error = %v", err)
	}

	// Simuliert runStart's spätes, blindes Put() mit einem VOR dem
	// nachfolgenden UpdateSchedules()-Aufruf erfassten wf-Stand
	// (Schedules leer).
	stale := wf
	stale.Status = StatusStarted
	if err := s.Put(stale); err != nil {
		t.Fatalf("Put(stale) error = %v", err)
	}

	at := mustParseTime(t, "2026-07-20T08:00:00Z")
	if err := s.UpdateSchedules("wf1", []Schedule{{ID: "s1", Kind: ScheduleOnce, Action: ScheduleActionStart, At: &at}}); err != nil {
		t.Fatalf("UpdateSchedules() error = %v", err)
	}

	got, err := s.Get("wf1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if len(got.Definition.Schedules) != 1 || got.Status != StatusStarted {
		t.Fatalf("Get() = %+v, want schedule set AND Status (from the earlier Put()) preserved", got)
	}
}

// TestStoreUpdateRuntimePreservesSchedules ist die andere Hälfte des
// Live-Fund-Fixes (2026-07-18, docs/decisions.md): runStart hält
// während seiner asynchronen Ausführung nur einen zu ihrem eigenen Start
// erfassten wf-Stand und ruft UpdateRuntime() ggf. NACHDEM der Scheduler
// per UpdateSchedules() bereits LastFiredAt gesetzt hat — UpdateRuntime
// darf diese zwischenzeitliche Änderung nicht verwerfen, obwohl der
// aufrufende Code selbst gar keine Ahnung von schedules hat (übergibt
// z. B. Definition.Schedules == nil).
func TestStoreUpdateRuntimePreservesSchedules(t *testing.T) {
	s := NewStore(testDB(t))
	wf := Workflow{ID: "wf1", Name: "Regieplatz", Status: StatusStopped}
	if err := s.Put(wf); err != nil {
		t.Fatalf("Put() error = %v", err)
	}

	at := mustParseTime(t, "2026-07-20T08:00:00Z")
	if err := s.UpdateSchedules("wf1", []Schedule{{ID: "s1", Kind: ScheduleOnce, Action: ScheduleActionStart, At: &at}}); err != nil {
		t.Fatalf("UpdateSchedules() error = %v", err)
	}

	// runStart-artiger Aufruf: sein wf-Stand kennt schedules gar nicht
	// (nil), setzt nur Status.
	stale := Workflow{ID: "wf1", Name: "Regieplatz", Status: StatusStarted}
	if err := s.UpdateRuntime(stale); err != nil {
		t.Fatalf("UpdateRuntime() error = %v", err)
	}

	got, err := s.Get("wf1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Status != StatusStarted {
		t.Fatalf("Get().Status = %q, want %q (UpdateRuntime must still apply its own fields)", got.Status, StatusStarted)
	}
	if len(got.Definition.Schedules) != 1 || got.Definition.Schedules[0].ID != "s1" {
		t.Fatalf("Get().Definition.Schedules = %+v, want the schedule preserved despite UpdateRuntime(stale)", got.Definition.Schedules)
	}
}

func mustParseTime(t *testing.T, s string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("time.Parse(%q) error = %v", s, err)
	}
	return ts
}

func TestStoreRoleStateBackupKeepsShrunkenState(t *testing.T) {
	s := NewStore(testDB(t))
	if err := s.Put(Workflow{ID: "wfb", Name: "x", Status: StatusStopped}); err != nil {
		t.Fatal(err)
	}
	good := []byte(`{"__kind":"node-state","__blob":{"state":{"layers":[1,2,3,4,5]}}}`)
	empty := []byte(`{"__kind":"node-state","__blob":{"state":{}}}`)
	_ = s.SetRoleState("wfb", "Grafik", good)
	_ = s.SetRoleState("wfb", "Grafik", empty) // schrumpft: gut -> Backup
	_ = s.SetRoleState("wfb", "Grafik", empty) // gleich: Backup bleibt
	if err := s.ClearRoleState("wfb"); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.GetRoleState("wfb"); len(st) != 0 {
		t.Fatalf("nach Clear nicht leer: %v", st)
	}
	n, err := s.RestoreRoleStateBackup("wfb")
	if err != nil || n != 1 {
		t.Fatalf("Restore n=%d err=%v", n, err)
	}
	st, _ := s.GetRoleState("wfb")
	if len(st["Grafik"]) < 50 {
		t.Fatalf("guter Stand nicht zurueck: %s", st["Grafik"])
	}
}

// Nach Ablauf des Zwischenspeichers: unverändert → dasselbe Ergebnis ohne Neuladen; Schreiben eines anderen
// Orchestrators (eigener Store) → neu geladen, ebenso nach dem Löschen.
func TestStoreListSharedSeesForeignWrites(t *testing.T) {
	db := testDB(t)
	mine, other := NewStore(db), NewStore(db)
	if err := other.Put(Workflow{ID: "w1", Name: "eins"}); err != nil {
		t.Fatal(err)
	}
	read := func() []Workflow {
		mine.listAt = time.Time{} // Frist abgelaufen
		l, err := mine.ListShared()
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	first := read()
	if again := read(); &again[0] != &first[0] {
		t.Fatal("unverändert, aber neu dekodiert")
	}
	if err := other.Put(Workflow{ID: "w1", Name: "zwei"}); err != nil {
		t.Fatal(err)
	}
	if l := read(); l[0].Name != "zwei" {
		t.Fatalf("Änderung nicht gesehen: %q", l[0].Name)
	}
	if err := other.Delete("w1"); err != nil {
		t.Fatal(err)
	}
	if l := read(); len(l) != 0 {
		t.Fatalf("Löschen nicht gesehen: %d", len(l))
	}
}

func TestStoreMutateLocksAndKeepsOnError(t *testing.T) {
	s := NewStore(testDB(t))
	wf := Workflow{ID: "m1", Name: "M", Status: StatusStopped}
	if err := s.Put(wf); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mutate("m1", func(w *Workflow) error { w.Status = StatusStarting; return nil }); err != nil {
		t.Fatal(err)
	}
	_, err := s.Mutate("m1", func(w *Workflow) error { w.Status = StatusFailed; return errSuperseded })
	got, _ := s.Get("m1")
	if !errors.Is(err, errSuperseded) || got.Status != StatusStarting {
		t.Fatalf("err=%v status=%s", err, got.Status)
	}
	if _, err := s.Mutate("nope", func(*Workflow) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
