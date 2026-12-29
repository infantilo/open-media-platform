package workflows

import (
	"errors"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/operations"
)

// Kap. 156: höchstens ein laufender Vorgang je Workflow; ein verwaister endet eindeutig.
func TestOperations(t *testing.T) {
	database := dbtest.Open(t)
	store := operations.NewStore(database)
	wfID := "op-" + time.Now().Format("150405.000000")
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM operations WHERE workflow_id LIKE 'op-%'`) })

	svc := &Service{identity: "a"}
	svc.SetOperations(store)
	// Ein Stopp löst einen Umzug ab; dessen spätes Ende trifft den Stopp nicht.
	migrate, err := svc.opBegin(opMigrate, wfID, "maintenance")
	if err != nil {
		t.Fatal(err)
	}
	stop, err := svc.opBegin(opStop, wfID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	svc.opEndID(wfID, migrate, operations.Failed, "spät")
	if h, ok := svc.opHolds(wfID); !ok || h.id != stop {
		t.Fatal("late end of the preempted operation closed the stop")
	}
	if _, err := svc.opBegin(opStart, wfID, "manual"); !errors.Is(err, ErrOperationRunning) {
		t.Fatalf("second operation: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO operations (kind, workflow_id) VALUES ('start', $1)`, wfID); err == nil {
		t.Fatal("database accepted a second running operation")
	}
	svc.opStep(wfID, "eins")

	// Anderer Prozess übernimmt denselben Vorgang statt einen zweiten anzulegen.
	other := &Service{identity: "b"}
	other.SetOperations(store)
	other.opResume(opStop, wfID)
	other.opEnd(wfID, operations.Done, "")
	list, err := store.List(wfID, 10)
	if err != nil || len(list) != 2 || list[0].State != operations.Done || len(list[0].Steps) != 2 || list[0].Steps[0].Name != "eins" {
		t.Fatalf("adopted operation: %+v %v", list, err)
	}

	// Niemand führt den Vorgang, der Workflow ist in keinem Übergang: abschließen nach dessen Stand.
	if _, err := store.Begin(opStart, wfID, "manual", "dead"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE operations SET updated_at = now() - interval '1 hour' WHERE workflow_id = $1 AND state = 'running'`, wfID); err != nil {
		t.Fatal(err)
	}
	other.closeOrphanOperations([]Workflow{{ID: wfID, Status: StatusFailed, Error: "Ursache"}})
	list, _ = store.List(wfID, 1)
	if list[0].State != operations.Failed || list[0].Error != "Ursache" {
		t.Fatalf("orphan: %+v", list[0])
	}
}
