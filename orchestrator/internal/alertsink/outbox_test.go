package alertsink

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

// Kap. 148: Alarme überstehen Ereignisflut, fehlendes Ziel und Leaderwechsel.

type target struct {
	mu   sync.Mutex
	got  map[string]int
	down atomic.Bool
}

func newTarget(t *testing.T) (*target, string) {
	tg := &target{got: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tg.down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var a Alert
		_ = json.Unmarshal(b, &a)
		tg.mu.Lock()
		tg.got[a.Kind+"|"+a.Subject]++
		tg.mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	return tg, srv.URL
}

func (tg *target) count() int {
	tg.mu.Lock()
	defer tg.mu.Unlock()
	return len(tg.got)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("Zeit abgelaufen: " + what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func outboxSink(t *testing.T, url string) (*Sink, context.Context) {
	db := dbtest.Open(t)
	if _, err := db.Exec(`DELETE FROM alert_outbox; DELETE FROM alert_host_state`); err != nil {
		t.Fatal(err)
	}
	s := New(url, "")
	s.Outbox = SQLOutbox{DB: db}
	s.Poll = 20 * time.Millisecond
	s.Retry = []time.Duration{50 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return s, ctx
}

func TestEventFloodKeepsEveryCriticalAlarmUntilTargetReturns(t *testing.T) {
	tg, url := newTarget(t)
	tg.down.Store(true)
	s, ctx := outboxSink(t, url)
	// Wartezeit nach dem ersten Fehlversuch kurz halten, damit der Test nicht eine Minute wartet.
	s.Retry = []time.Duration{50 * time.Millisecond, 50 * time.Millisecond, 50 * time.Millisecond, 50 * time.Millisecond, 50 * time.Millisecond, 50 * time.Millisecond}
	go s.Run(ctx)
	hub := sse.NewHub()
	go NodeAlerts(ctx, hub, s)
	time.Sleep(50 * time.Millisecond)

	for i := range 10000 {
		if i%200 == 0 {
			hub.Broadcast(sse.Event{Type: fmt.Sprintf("omp.alert.n%d", i), Data: []byte(`{"message":"Ausfall","severity":"critical"}`)})
			continue
		}
		hub.Broadcast(sse.Event{Type: "omp.health.x", Data: []byte(`{}`)})
	}
	time.Sleep(200 * time.Millisecond)
	if tg.count() != 0 {
		t.Fatal("Ziel ist aus")
	}
	tg.down.Store(false)
	waitFor(t, "50 Alarme zugestellt", func() bool { return tg.count() == 50 })
}

func TestTwoMembersDeliverOnce(t *testing.T) {
	tg, url := newTarget(t)
	a, ctx := outboxSink(t, url)
	b := New(url, "")
	b.Outbox, b.Poll = a.Outbox, a.Poll
	go a.Run(ctx)
	go b.Run(ctx)
	// Entprell-Fenster nicht gerade an der Grenze treffen.
	now := time.Now().Truncate(a.Debounce).Add(time.Second)
	a.now, b.now = func() time.Time { return now }, func() time.Time { return now }
	for _, s := range []*Sink{a, b} {
		s.Send(Alert{Kind: "host-offline", Subject: "h1", Message: "weg"})
	}
	waitFor(t, "zugestellt", func() bool { return tg.count() == 1 })
	time.Sleep(200 * time.Millisecond)
	tg.mu.Lock()
	defer tg.mu.Unlock()
	if tg.got["host-offline|h1"] != 1 {
		t.Fatalf("zugestellt %d-mal", tg.got["host-offline|h1"])
	}
}

func TestNewLeaderReportsHostLostWithOldLeader(t *testing.T) {
	db := dbtest.Open(t)
	if _, err := db.Exec(`DELETE FROM alert_host_state`); err != nil {
		t.Fatal(err)
	}
	store := SQLHostState{DB: db}
	if err := store.Save(context.Background(), "h1", true); err != nil { // Stand des ausgefallenen Leaders
		t.Fatal(err)
	}
	var online, broken atomic.Bool
	broken.Store(true)
	snap := func() (map[string]HostState, error) {
		if broken.Load() {
			return nil, fmt.Errorf("db weg")
		}
		return map[string]HostState{"h1": {Name: "A", Online: online.Load()}}, nil
	}
	s := New("http://x.invalid", "")
	s.Debounce = 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go WatchHosts(ctx, 10*time.Millisecond, 20*time.Millisecond, snap, store, s)
	time.Sleep(60 * time.Millisecond)
	broken.Store(false)
	waitFor(t, "Ausfall", func() bool { return len(s.queue) == 1 })
	time.Sleep(60 * time.Millisecond)
	online.Store(true)
	waitFor(t, "Entwarnung", func() bool { return len(s.queue) == 2 })
	if got := drain(s); got[0].Kind != "host-offline" || got[1].Kind != "host-online" {
		t.Fatalf("%v", got)
	}
}
