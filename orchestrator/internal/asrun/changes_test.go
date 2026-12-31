package asrun

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
)

// Fortsetzungsmarke: nichts geht verloren, auch bei gleichzeitigen Schreibern; Wiederholungen erscheinen nicht erneut.
func TestListAfterMissesNothing(t *testing.T) {
	database := dbtest.Open(t)
	if _, err := database.Exec(`DELETE FROM playout_asrun`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := NewStore(database, nil)

	var wg sync.WaitGroup
	for w := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 25 {
				if err := s.Upsert(ctx, "ch1", []Record{{Key: fmt.Sprintf("w%d-%d", w, i), Kind: "primary"}}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	seen := map[string]bool{}
	after := int64(0)
	read := func() int {
		recs, err := s.List(ctx, Filter{ChannelID: "ch1", After: &after, Limit: 7})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			seen[r.Key] = true
			after = r.ChangeSeq
		}
		return len(recs)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		read()
	}
	for read() > 0 {
	}
	if len(seen) != 100 {
		t.Fatalf("%d von 100 Einträgen gesehen", len(seen))
	}
	if err := s.Upsert(ctx, "ch1", []Record{{Key: "w0-0", Kind: "primary"}}); err != nil {
		t.Fatal(err)
	}
	if n := read(); n != 0 {
		t.Errorf("unveränderte Wiederholung erschien erneut: %d", n)
	}
	if err := s.Upsert(ctx, "ch1", []Record{{Key: "w0-0", Kind: "primary", Status: "AIRED"}}); err != nil {
		t.Fatal(err)
	}
	if n := read(); n != 1 {
		t.Errorf("Änderung nicht erschienen: %d", n)
	}
}
