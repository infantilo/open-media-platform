package commands

import (
	"testing"
	"time"
)

func TestKeyedQueueOrdersPerKeyOnly(t *testing.T) {
	var q KeyedQueue
	release := make(chan struct{})
	got := make(chan string, 3)
	q.Go("a", func() { <-release; got <- "a1" })
	q.Go("a", func() { got <- "a2" })
	q.Go("b", func() { got <- "b" })
	recv := func() string {
		select {
		case v := <-got:
			return v
		case <-time.After(time.Second):
			t.Fatal("timeout")
			return ""
		}
	}
	if v := recv(); v != "b" {
		t.Fatalf("b wartet auf a: %s", v)
	}
	close(release)
	if x, y := recv(), recv(); x != "a1" || y != "a2" {
		t.Fatalf("Reihenfolge %s %s", x, y)
	}
}
