package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

type flakyState struct{ fails int }

func (f *flakyState) Restore() error {
	if f.fails > 0 {
		f.fails--
		return errors.New("db unavailable")
	}
	return nil
}

func TestAfterLeaderLoadWaitsForState(t *testing.T) {
	old := leaderLoadRetry
	leaderLoadRetry = time.Millisecond
	t.Cleanup(func() { leaderLoadRetry = old })

	state := &flakyState{fails: 3}
	alarms, ran := 0, false
	afterLeaderLoad(state, func(error) { alarms++ }, func(context.Context) { ran = state.fails == 0 })(context.Background())
	if !ran || alarms != 3 {
		t.Fatalf("ran=%v alarms=%d, want true/3", ran, alarms)
	}
}
