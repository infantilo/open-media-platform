package db_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/db"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
)

// Kap. 153: eine neuere, verträgliche Migration wird gemeldet; eine als unverträglich vermerkte verhindert den Start.
func TestNewerSchema(t *testing.T) {
	database := dbtest.Open(t)
	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}
	const name = "9999_from_the_future.sql"
	clean := func() { _, _ = database.Exec(`DELETE FROM schema_migrations WHERE version = $1`, name) }
	clean()
	t.Cleanup(clean)
	if _, err := database.Exec(`INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(database); err != nil {
		t.Errorf("compatible newer schema refused: %v", err)
	}
	ahead, err := db.Ahead(context.Background(), database)
	if err != nil || !slices.Equal(ahead, []string{name}) {
		t.Errorf("Ahead = %v, %v", ahead, err)
	}
	if _, err := database.Exec(`UPDATE schema_migrations SET breaking = true WHERE version = $1`, name); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(database); !errors.Is(err, db.ErrSchemaTooNew) {
		t.Errorf("breaking newer schema: err = %v", err)
	}
}
