package main

import (
	"context"
	"testing"
)

func TestLeaderProcList(t *testing.T) {
	l := &leaderProcList{}
	ctx, cancel := context.WithCancel(context.Background())
	started, done := make(chan struct{}), make(chan struct{})
	fn := l.track("x", func(ctx context.Context) { close(started); <-ctx.Done() })
	if got := l.runningByName()["x"]; got != 0 {
		t.Fatal(got)
	}
	go func() { fn(ctx); close(done) }()
	<-started
	if got := l.runningByName()["x"]; got != 1 {
		t.Fatal(got)
	}
	cancel()
	<-done
	if got := l.runningByName()["x"]; got != 0 {
		t.Fatal(got)
	}
}
