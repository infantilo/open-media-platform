package process

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// Ein Schritt, der erst wartet und dann scheitert (Dateiübertragung, die unterbrochen wird), muss wiederholt werden — sonst hängt die
// Ausführung für immer in "waiting" (Befund 2026-12-22 beim Neustart während einer Übertragung).
func TestRetryAfterWaitingStep(t *testing.T) {
	engine, store := testEngine(t)
	var calls atomic.Int32
	engine.Register(StepTypeWait, StepExecutorFunc(func(_ context.Context, ec ExecutionCtx, _ Step) (json.RawMessage, error) {
		switch n := calls.Add(1); {
		case n == 1:
			return nil, ErrStepWaiting
		case ec.StepExec.Attempt == 1:
			return nil, errors.New("unterbrochen")
		default:
			return json.RawMessage(`{}`), nil
		}
	}))
	_, v := publishedVersion(t, store, Definition{StartStepID: "a", Steps: []Step{{ID: "a", Type: StepTypeWait, Retry: &RetryPolicy{MaxAttempts: 3, InitialDelay: "10ms"}}}})
	exec, err := engine.Start(CreateExecutionParams{ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester"})
	if err != nil {
		t.Fatal(err)
	}
	awaitExecutionStatus(t, store, exec.ID, 8*time.Second, StatusCompleted)
	steps, err := store.ListStepExecutions(exec.ID)
	if err != nil || steps[0].Attempt != 2 {
		t.Fatalf("steps = %+v (%v), want attempt 2", steps, err)
	}
}
