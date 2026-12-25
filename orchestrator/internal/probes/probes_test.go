package probes

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
)

type fake struct {
	mu      sync.Mutex
	n       int
	stopped []string
	busy    bool
}

func (f *fake) Start(_, _ string) (string, error) {
	f.n++
	return string(rune('a' + f.n)), nil
}
func (f *fake) Stop(id string) error                          { f.stopped = append(f.stopped, id); return nil }
func (f *fake) Busy(string) bool                              { return f.busy }
func (f *fake) Connect(context.Context, string, string) error { return nil }
func (f *fake) Graph(context.Context) graph.Graph {
	return graph.Graph{Nodes: []graph.Node{{ID: "n", Label: "Quelle", Outputs: []graph.Port{{ID: "s", Format: "urn:x-nmos:format:video"}}}}}
}

func TestLimitExpiryAndOnlyOwnInstances(t *testing.T) {
	db := dbtest.Open(t)
	if _, err := db.Exec(`TRUNCATE diag_probes`); err != nil {
		t.Fatal(err)
	}
	f := &fake{}
	m := &Manager{DB: db, Platform: f}
	ctx := context.Background()
	if _, err := m.Create(ctx, "weg", "u", 0); !errors.Is(err, ErrSource) {
		t.Fatal(err)
	}
	a, err := m.Create(ctx, "s", "u", 0)
	if err != nil || a.ExpiresAt.Sub(a.CreatedAt) != DefaultMinutes*time.Minute {
		t.Fatal(a, err)
	}
	if _, err := m.Create(ctx, "s", "u", 60); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "s", "u", 1); !errors.Is(err, ErrTooMany) {
		t.Fatal(err)
	}
	if err := m.Remove(ctx, "fremd"); err == nil || len(f.stopped) != 0 {
		t.Fatal("fremde Instanz beendet", f.stopped)
	}
	m.Expire(ctx, a.ExpiresAt.Add(time.Second))
	if len(f.stopped) != 1 || f.stopped[0] != a.InstanceID {
		t.Fatal(f.stopped)
	}
	f.busy = true
	if _, err := m.Create(ctx, "s", "u", 1); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
}
