package process

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestScheduleRunnerStartsOncePerDateAndOnlyNewestVersion(t *testing.T) {
	engine, store := testEngine(t)
	engine.Register(StepTypeWait, StepExecutorFunc(func(context.Context, ExecutionCtx, Step) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}))
	def := Definition{StartStepID: "a", Steps: []Step{{ID: "a", Type: StepTypeWait}}, Schedules: []Schedule{{Kind: ScheduleInterval, EveryMinutes: 1}}}
	_, v1 := publishedVersion(t, store, def)
	v2, err := store.CreateVersion(v1.ProcessDefinitionID, def, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if v2, err = store.PublishVersion(v2.ID); err != nil {
		t.Fatal(err)
	}
	r := NewScheduleRunner(store, engine)
	// Eine Minute nach der Veröffentlichung, kurz nach einer vollen Minute.
	now := time.Now().Add(2 * time.Minute).Truncate(time.Minute).Add(5 * time.Second)
	r.now = func() time.Time { return now }
	r.Tick()
	r.Tick()
	execs, err := store.ListExecutions(ExecutionFilter{ProcessDefinitionID: v1.ProcessDefinitionID})
	if err != nil {
		t.Fatal(err)
	}
	if len(execs) != 1 || execs[0].ProcessVersionID != v2.ID || execs[0].CreatedBy != ScheduleStartedBy {
		t.Fatalf("executions = %+v, want exactly one of version 2", execs)
	}
	var in map[string]string
	if err := json.Unmarshal(execs[0].Input, &in); err != nil || in["date"] != now.Format("2006-01-02") {
		t.Errorf("input = %s", execs[0].Input)
	}
	awaitExecutionStatus(t, store, execs[0].ID, 2*time.Second, StatusCompleted)
}

func TestScheduleRunnerIgnoresTimesBeforePublish(t *testing.T) {
	engine, store := testEngine(t)
	past := time.Now().Add(-30 * time.Second)
	_, v := publishedVersion(t, store, Definition{StartStepID: "a", Steps: []Step{{ID: "a", Type: StepTypeWait}},
		Schedules: []Schedule{{Kind: ScheduleOnce, At: &past}}})
	NewScheduleRunner(store, engine).Tick()
	execs, _ := store.ListExecutions(ExecutionFilter{ProcessDefinitionID: v.ProcessDefinitionID})
	if len(execs) != 0 {
		t.Fatalf("started %d executions for a time before publishing", len(execs))
	}
}

type fakeTransfer struct {
	mu      sync.Mutex
	cfg     FileTransferConfig
	keys    []string
	done    bool
	aborted string
}

func (f *fakeTransfer) Step(_ context.Context, key, _ string, cfg FileTransferConfig) (FileTransferResult, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg, f.keys = cfg, append(f.keys, key)
	return FileTransferResult{Files: 2, Paths: []string{"x"}}, f.done, nil
}

func (f *fakeTransfer) Abort(prefix string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.aborted = prefix
}

func TestFileTransferStepResolvesConfigWaitsAndAbortsOnCancel(t *testing.T) {
	engine, store := testEngine(t)
	svc := &fakeTransfer{}
	engine.Register(StepTypeFileTransfer, NewFileTransferExecutor(svc))
	_, v := publishedVersion(t, store, Definition{StartStepID: "t", Steps: []Step{{ID: "t", Type: StepTypeFileTransfer,
		Config: json.RawMessage(`{"mode":"copy","srcRoot":"a","paths":["${input.folder}/"],"pattern":"*.mxf","dstRoot":"b","dstDir":"arc/${input.folder}/${workflow.date}"}`)}}})
	exec, err := engine.Start(CreateExecutionParams{ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester", Input: json.RawMessage(`{"folder":"in"}`)})
	if err != nil {
		t.Fatal(err)
	}
	awaitExecutionStatus(t, store, exec.ID, 2*time.Second, StatusRunning, StatusWaiting)
	deadline := time.Now().Add(2 * time.Second)
	for {
		svc.mu.Lock()
		n := len(svc.keys)
		svc.mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := engine.Cancel(exec.ID); err != nil {
		t.Fatal(err)
	}
	svc.mu.Lock()
	defer svc.mu.Unlock()
	want := "arc/in/" + exec.StartedAt.Local().Format("2006-01-02")
	if len(svc.cfg.Paths) != 1 || svc.cfg.Paths[0] != "in" || svc.cfg.DstDir != want || svc.cfg.MinAgeSeconds != defaultMinAge {
		t.Errorf("config = %+v, want paths [in], dstDir %s", svc.cfg, want)
	}
	if svc.keys[0] != exec.ID+":t:1" || svc.aborted != exec.ID+":t:" {
		t.Errorf("key = %q, abort = %q", svc.keys[0], svc.aborted)
	}
}

func TestFileTransferStepNeverTurnsEmptySourceIntoEverything(t *testing.T) {
	x := NewFileTransferExecutor(&fakeTransfer{done: true})
	for _, cfg := range []string{
		`{"mode":"move","srcRoot":"a","paths":["${input.missing ?? ''}"],"dstRoot":"b"}`,
		`{"mode":"move","srcRoot":"a","paths":["${input.missing ?? ''}"],"pattern":"*","dstRoot":"b"}`,
		`{"mode":"delete","srcRoot":"a","paths":["x"],"dstRoot":"b"}`,
	} {
		if _, err := x.Execute(context.Background(), ExecutionCtx{}, Step{ID: "t", Config: json.RawMessage(cfg)}); err == nil {
			t.Errorf("%s: expected error", cfg)
		}
	}
}

func TestScheduleRunnerSkipsWhileTheLastScheduledRunIsActive(t *testing.T) {
	for _, allow := range []bool{false, true} {
		engine, store := testEngine(t)
		engine.Register(StepTypeWait, StepExecutorFunc(func(context.Context, ExecutionCtx, Step) (json.RawMessage, error) {
			return nil, ErrStepWaiting // bleibt aktiv
		}))
		_, v := publishedVersion(t, store, Definition{StartStepID: "a", Steps: []Step{{ID: "a", Type: StepTypeWait}},
			Schedules: []Schedule{{Kind: ScheduleInterval, EveryMinutes: 1, AllowOverlap: allow}}})
		r := NewScheduleRunner(store, engine)
		now := time.Now().Add(2 * time.Minute).Truncate(time.Minute).Add(5 * time.Second)
		r.now = func() time.Time { return now }
		r.Tick()
		now = now.Add(time.Minute)
		r.Tick()
		execs, err := store.ListExecutions(ExecutionFilter{ProcessDefinitionID: v.ProcessDefinitionID})
		if err != nil {
			t.Fatal(err)
		}
		want := 1
		if allow {
			want = 2
		}
		if len(execs) != want {
			t.Errorf("allowOverlap=%v: %d executions, want %d", allow, len(execs), want)
		}
		for _, e := range execs {
			_, _ = engine.Cancel(e.ID)
		}
	}
}
