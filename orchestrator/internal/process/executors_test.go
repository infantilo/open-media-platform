package process

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// ---- ServiceCall -----------------------------------------------------------------------------

func TestEngineServiceCallInvokesRealHTTPServerAndCapturesResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("got method %s, want POST", r.Method)
		}
		if r.Header.Get("X-Test") != "yes" {
			t.Errorf("got X-Test header = %q, want 'yes'", r.Header.Get("X-Test"))
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)

	engine, store := testEngine(t)
	engine.Register(StepTypeServiceCall, NewServiceCallExecutor(nil))

	cfg := mustMarshal(t, serviceCallConfig{
		Method:  http.MethodPost,
		URL:     srv.URL,
		Headers: map[string]string{"X-Test": "yes"},
		Body:    json.RawMessage(`{"hello":"world"}`),
	})
	_, v := publishedVersion(t, store, Definition{
		StartStepID: "call",
		Steps:       []Step{{ID: "call", Type: StepTypeServiceCall, Config: cfg}},
	})

	exec, err := engine.Start(CreateExecutionParams{ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	final := awaitExecutionStatus(t, store, exec.ID, 2*time.Second, StatusCompleted, StatusFailed)
	if final.Status != StatusCompleted {
		t.Fatalf("execution status = %s, want completed (error=%q)", final.Status, final.Error)
	}
	steps, err := store.ListStepExecutions(exec.ID)
	if err != nil {
		t.Fatalf("ListStepExecutions() error = %v", err)
	}
	var out serviceCallOutput
	if err := json.Unmarshal(steps[0].Output, &out); err != nil {
		t.Fatalf("unmarshal step output: %v (raw=%s)", err, steps[0].Output)
	}
	if out.Status != http.StatusOK {
		t.Errorf("output.status = %d, want 200", out.Status)
	}
	var body map[string]any
	if err := json.Unmarshal(out.Body, &body); err != nil || body["ok"] != true {
		t.Errorf("output.body = %s, want {\"ok\":true}", out.Body)
	}
}

func TestEngineServiceCallNonSuccessStatusFailsTheStep(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"error":"down"}`))
	}))
	t.Cleanup(srv.Close)

	engine, store := testEngine(t)
	engine.Register(StepTypeServiceCall, NewServiceCallExecutor(nil))

	cfg := mustMarshal(t, serviceCallConfig{URL: srv.URL})
	_, v := publishedVersion(t, store, Definition{
		StartStepID: "call",
		Steps:       []Step{{ID: "call", Type: StepTypeServiceCall, Config: cfg}},
	})

	exec, err := engine.Start(CreateExecutionParams{ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	final := awaitExecutionStatus(t, store, exec.ID, 2*time.Second, StatusCompleted, StatusFailed)
	if final.Status != StatusFailed {
		t.Fatalf("execution status = %s, want failed (upstream returned 503)", final.Status)
	}
}

func TestNewServiceCallExecutorRejectsMissingURL(t *testing.T) {
	ex := NewServiceCallExecutor(nil)
	ec := ExecutionCtx{Execution: ProcessExecution{}, StepExec: ProcessStepExecution{Attempt: 1}}
	_, err := ex.Execute(context.Background(), ec, Step{ID: "call", Type: StepTypeServiceCall, Config: json.RawMessage(`{}`)})
	if err == nil {
		t.Fatal("Execute() error = nil, want error (missing url)")
	}
}

// ---- MediaFunction ---------------------------------------------------------------------------

// fakeNodeResolver ist ein Test-Double für NodeResolver — kein echter,
// laufender OMP-Node steht in dieser Testumgebung zur Verfügung (s.
// Aufgabenkontext), daher hier bewusst ein Fake statt eines echten
// registry.Store (der würde ohnehin nur dieselbe Map-Suche kapseln,
// bereits separat in internal/registry/store_test.go verifiziert).
type fakeNodeResolver struct {
	baseURLs map[string]string
}

func (f *fakeNodeResolver) ResolveAPIBaseURL(instanceID string) (string, bool) {
	u, ok := f.baseURLs[instanceID]
	return u, ok
}

func TestEngineMediaFunctionInvokesResolvedNodeOverRealHTTP(t *testing.T) {
	var gotPath string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)

	resolver := &fakeNodeResolver{baseURLs: map[string]string{"inst-recorder-1": srv.URL}}
	engine, store := testEngine(t)
	engine.Register(StepTypeMediaFunction, newMediaFunctionExecutor(resolver, newHTTPMethodInvoker(nil)))

	cfg := mustMarshal(t, mediaFunctionConfig{InstanceID: "inst-recorder-1", Method: "record.start", Args: json.RawMessage(`{"target":"clip-1"}`)})
	_, v := publishedVersion(t, store, Definition{
		StartStepID: "start",
		Steps:       []Step{{ID: "start", Type: StepTypeMediaFunction, Config: cfg}},
	})

	exec, err := engine.Start(CreateExecutionParams{ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	final := awaitExecutionStatus(t, store, exec.ID, 2*time.Second, StatusCompleted, StatusFailed)
	if final.Status != StatusCompleted {
		t.Fatalf("execution status = %s, want completed (error=%q)", final.Status, final.Error)
	}
	if gotPath != "/methods/record.start" {
		t.Errorf("got path = %q, want /methods/record.start", gotPath)
	}
	var args map[string]any
	if err := json.Unmarshal(gotBody, &args); err != nil || args["target"] != "clip-1" {
		t.Errorf("got body = %s, want {\"target\":\"clip-1\"}", gotBody)
	}
}

func TestEngineMediaFunctionUnknownInstanceFailsHonestly(t *testing.T) {
	resolver := &fakeNodeResolver{baseURLs: map[string]string{}}
	engine, store := testEngine(t)
	engine.Register(StepTypeMediaFunction, newMediaFunctionExecutor(resolver, newHTTPMethodInvoker(nil)))

	cfg := mustMarshal(t, mediaFunctionConfig{InstanceID: "inst-offline", Method: "record.start"})
	_, v := publishedVersion(t, store, Definition{
		StartStepID: "start",
		Steps:       []Step{{ID: "start", Type: StepTypeMediaFunction, Config: cfg}},
	})

	exec, err := engine.Start(CreateExecutionParams{ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	final := awaitExecutionStatus(t, store, exec.ID, 2*time.Second, StatusCompleted, StatusFailed)
	if final.Status != StatusFailed {
		t.Fatalf("execution status = %s, want failed (instance not resolvable)", final.Status)
	}
}

// ---- Script -----------------------------------------------------------------------------------

func TestEngineScriptRunsAllowedCommandWithTemplatedArgs(t *testing.T) {
	eval, err := NewEvaluator()
	if err != nil {
		t.Fatalf("NewEvaluator() error = %v", err)
	}
	engine, store := testEngine(t)
	engine.Register(StepTypeScript, NewScriptExecutor(map[string]string{"echo": "/bin/echo"}, eval))

	cfg := mustMarshal(t, scriptConfig{Command: "echo", Args: []string{"${input.asset.name}", "fixed-arg"}})
	_, v := publishedVersion(t, store, Definition{
		StartStepID: "run",
		Steps:       []Step{{ID: "run", Type: StepTypeScript, Config: cfg}},
	})

	exec, err := engine.Start(CreateExecutionParams{
		ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester",
		Input: json.RawMessage(`{"asset":{"name":"clip-42"}}`),
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	final := awaitExecutionStatus(t, store, exec.ID, 2*time.Second, StatusCompleted, StatusFailed)
	if final.Status != StatusCompleted {
		t.Fatalf("execution status = %s, want completed (error=%q)", final.Status, final.Error)
	}
	steps, err := store.ListStepExecutions(exec.ID)
	if err != nil {
		t.Fatalf("ListStepExecutions() error = %v", err)
	}
	var out scriptOutput
	if err := json.Unmarshal(steps[0].Output, &out); err != nil {
		t.Fatalf("unmarshal step output: %v (raw=%s)", err, steps[0].Output)
	}
	if out.ExitCode != 0 {
		t.Errorf("exitCode = %d, want 0", out.ExitCode)
	}
	if got := out.Stdout; got != "clip-42 fixed-arg\n" {
		t.Errorf("stdout = %q, want %q (templated arg must resolve from input)", got, "clip-42 fixed-arg\n")
	}
}

func TestEngineScriptRejectsCommandOutsideAllowList(t *testing.T) {
	eval, err := NewEvaluator()
	if err != nil {
		t.Fatalf("NewEvaluator() error = %v", err)
	}
	engine, store := testEngine(t)
	engine.Register(StepTypeScript, NewScriptExecutor(map[string]string{"echo": "/bin/echo"}, eval))

	cfg := mustMarshal(t, scriptConfig{Command: "rm", Args: []string{"-rf", "/"}})
	_, v := publishedVersion(t, store, Definition{
		StartStepID: "run",
		Steps:       []Step{{ID: "run", Type: StepTypeScript, Config: cfg}},
	})

	exec, err := engine.Start(CreateExecutionParams{ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	final := awaitExecutionStatus(t, store, exec.ID, 2*time.Second, StatusCompleted, StatusFailed)
	if final.Status != StatusFailed {
		t.Fatalf("execution status = %s, want failed ('rm' is not in the allow-list)", final.Status)
	}
}

func TestEngineScriptNonZeroExitFailsTheStep(t *testing.T) {
	eval, err := NewEvaluator()
	if err != nil {
		t.Fatalf("NewEvaluator() error = %v", err)
	}
	engine, store := testEngine(t)
	engine.Register(StepTypeScript, NewScriptExecutor(map[string]string{"false": "/bin/false"}, eval))

	cfg := mustMarshal(t, scriptConfig{Command: "false"})
	_, v := publishedVersion(t, store, Definition{
		StartStepID: "run",
		Steps:       []Step{{ID: "run", Type: StepTypeScript, Config: cfg}},
	})

	exec, err := engine.Start(CreateExecutionParams{ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	final := awaitExecutionStatus(t, store, exec.ID, 2*time.Second, StatusCompleted, StatusFailed)
	if final.Status != StatusFailed {
		t.Fatalf("execution status = %s, want failed (/bin/false exits 1)", final.Status)
	}
}

func TestEngineScriptTimeoutFailsTheStep(t *testing.T) {
	eval, err := NewEvaluator()
	if err != nil {
		t.Fatalf("NewEvaluator() error = %v", err)
	}
	engine, store := testEngine(t)
	engine.Register(StepTypeScript, NewScriptExecutor(map[string]string{"sleep": "/bin/sleep"}, eval))

	cfg := mustMarshal(t, scriptConfig{Command: "sleep", Args: []string{"5"}, TimeoutSeconds: 1})
	_, v := publishedVersion(t, store, Definition{
		StartStepID: "run",
		Steps:       []Step{{ID: "run", Type: StepTypeScript, Config: cfg}},
	})

	exec, err := engine.Start(CreateExecutionParams{ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	final := awaitExecutionStatus(t, store, exec.ID, 4*time.Second, StatusCompleted, StatusFailed)
	if final.Status != StatusFailed {
		t.Fatalf("execution status = %s, want failed (1s timeout on a 5s sleep)", final.Status)
	}
}

// ---- interpolate (Nachtrag 270) ---------------------------------------------------------------

func TestInterpolateEmbeddedWholeAndEdgeCases(t *testing.T) {
	eval, _ := NewEvaluator()
	vars := map[string]any{
		"input":   map[string]any{"id": "a1", "n": 3},
		"outputs": map[string]any{"probe": map[string]any{"path": "/m/x.mxf"}},
	}
	cases := []struct{ in, want string }{
		{"plain", "plain"},
		{"${outputs.probe.path}", "/m/x.mxf"},
		{"/out/${input.id}.mp4", "/out/a1.mp4"},
		{"${input.id}-${input.n + 1}", "a1-4"},
		{`${ {"k": "v}"}.k }`, "v}"}, // "}" in String und Map-Literal
		{"no vars $HOME {x}", "no vars $HOME {x}"},
	}
	for _, c := range cases {
		got, err := interpolate(eval, vars, c.in)
		if err != nil || got != c.want {
			t.Errorf("interpolate(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	if _, err := interpolate(eval, vars, "/out/${input.id.mp4"); err == nil {
		t.Error("interpolate(unterminated) error = nil, want error")
	}
}

func TestServiceCallInterpolatesURLAndHeaders(t *testing.T) {
	var gotPath, gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotHeader = r.URL.Path, r.Header.Get("X-Asset")
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	ex := NewServiceCallExecutor(nil)
	ec := ExecutionCtx{Execution: ProcessExecution{Input: json.RawMessage(`{"assetId":"a42"}`)}, StepExec: ProcessStepExecution{Attempt: 1}}
	cfg, _ := json.Marshal(serviceCallConfig{URL: srv.URL + "/assets/${input.assetId}", Headers: map[string]string{"X-Asset": "id=${input.assetId}"}})
	if _, err := ex.Execute(context.Background(), ec, Step{ID: "call", Type: StepTypeServiceCall, Config: cfg}); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if gotPath != "/assets/a42" || gotHeader != "id=a42" {
		t.Fatalf("path/header = %q/%q, want /assets/a42 / id=a42", gotPath, gotHeader)
	}
}

func TestParseStdoutJSON(t *testing.T) {
	if parseStdoutJSON("") != nil || parseStdoutJSON("hello") != nil || parseStdoutJSON("42") != nil || parseStdoutJSON(`{"a":`) != nil {
		t.Fatal("non-JSON / scalar / truncated stdout must yield nil")
	}
	if parseStdoutJSON("  {\"a\":1}\n") == nil || parseStdoutJSON("[1,2]") == nil {
		t.Fatal("object/array stdout must be parsed")
	}
}

// Die vom Prozess-Editor angebotenen ffprobe-Variablen müssen sich gegen
// ein echtes ffprobe-JSON auswerten lassen — auch ohne Videostream
// (optionale Verkettung `?.`) ohne Fehler.
func TestInterpolateFFprobeJSONVariables(t *testing.T) {
	eval, err := NewEvaluator()
	if err != nil {
		t.Fatal(err)
	}
	probe := `{"streams":[{"codec_type":"video","codec_name":"mpeg2video","width":1920,"height":1080,"r_frame_rate":"25/1"},` +
		`{"codec_type":"audio","channels":1},{"codec_type":"audio","channels":1}],"format":{"duration":"19.960000"}}`
	vars := map[string]any{"outputs": map[string]any{"probe": map[string]any{"json": parseStdoutJSON(probe)}}}
	cases := map[string]string{
		`${outputs.probe.json.format.duration}`:                                                       "19.960000",
		`${first(filter(outputs.probe.json.streams, #.codec_type == "video"))?.width}`:                "1920",
		`${first(filter(outputs.probe.json.streams, #.codec_type == "video"))?.r_frame_rate}`:         "25/1",
		`${len(filter(outputs.probe.json.streams, #.codec_type == "audio"))}`:                         "2",
		`${first(filter(outputs.probe.json.streams, #.codec_type == "subtitle"))?.codec_name ?? ""}`: "",
	}
	for in, want := range cases {
		got, err := interpolate(eval, vars, in)
		if err != nil || got != want {
			t.Errorf("interpolate(%s) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestInterpolateJSONArgsKeepsTypes(t *testing.T) {
	vars := map[string]any{"input": map[string]any{"w": float64(1920), "name": "x"}}
	raw := json.RawMessage(`{"width":"${input.w}","label":"clip-${input.name}","n":{"a":["${input.name}"]},"plain":5}`)
	out, err := interpolateJSONArgs(&Evaluator{}, vars, raw)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["width"] != float64(1920) || got["label"] != "clip-x" || got["plain"] != float64(5) {
		t.Fatalf("unexpected args: %s", out)
	}
	if a := got["n"].(map[string]any)["a"].([]any); a[0] != "x" {
		t.Fatalf("nested not resolved: %s", out)
	}
	same, _ := interpolateJSONArgs(&Evaluator{}, vars, json.RawMessage(`{"a":1}`))
	if string(same) != `{"a":1}` {
		t.Fatalf("args without placeholders must pass through unchanged, got %s", same)
	}
}

func TestEngineMediaFunctionSetsParameterOverRealHTTP(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		w.Write([]byte(`{"value":"snow"}`))
	}))
	t.Cleanup(srv.Close)

	resolver := &fakeNodeResolver{baseURLs: map[string]string{"inst-src": srv.URL}}
	engine, store := testEngine(t)
	engine.Register(StepTypeMediaFunction, newMediaFunctionExecutor(resolver, newHTTPMethodInvoker(nil)))

	cfg := mustMarshal(t, mediaFunctionConfig{InstanceID: "inst-src", Param: "pattern", Value: json.RawMessage(`"snow"`)})
	_, v := publishedVersion(t, store, Definition{StartStepID: "start", Steps: []Step{{ID: "start", Type: StepTypeMediaFunction, Config: cfg}}})
	exec, err := engine.Start(CreateExecutionParams{ProcessDefinitionID: v.ProcessDefinitionID, ProcessVersionID: v.ID, CreatedBy: "tester"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	final := awaitExecutionStatus(t, store, exec.ID, 2*time.Second, StatusCompleted, StatusFailed)
	if final.Status != StatusCompleted {
		t.Fatalf("execution status = %s, want completed (error=%q)", final.Status, final.Error)
	}
	if gotMethod != http.MethodPatch || gotPath != "/params/pattern" || string(gotBody) != `{"value":"snow"}` {
		t.Errorf("got %s %s %s", gotMethod, gotPath, gotBody)
	}
}

func TestMediaFunctionTakesChoiceFromHumanTaskStep(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	ex := newMediaFunctionExecutor(&fakeNodeResolver{baseURLs: map[string]string{"inst-1": srv.URL}}, newHTTPMethodInvoker(nil))
	ec := ExecutionCtx{
		Execution: ProcessExecution{},
		StepExec:  ProcessStepExecution{Attempt: 1},
		Outputs:   map[string]json.RawMessage{"ask": json.RawMessage(`{"status":"claimed","choice":{"instanceId":"inst-1","method":"record.start","args":{"target":"x"}}}`)},
	}
	if _, err := ex.Execute(context.Background(), ec, Step{ID: "do", Type: StepTypeMediaFunction, Config: json.RawMessage(`{"fromStep":"ask"}`)}); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/methods/record.start" || string(gotBody) != `{"target":"x"}` {
		t.Errorf("got %s %s %s", gotMethod, gotPath, gotBody)
	}
	// ohne Wahl: ehrlicher Fehler
	ec.Outputs = map[string]json.RawMessage{"ask": json.RawMessage(`{"status":"claimed"}`)}
	if _, err := ex.Execute(context.Background(), ec, Step{ID: "do", Type: StepTypeMediaFunction, Config: json.RawMessage(`{"fromStep":"ask"}`)}); err == nil {
		t.Fatal("want error without choice")
	}
}

func TestMediaFunctionRunsSeveralChosenActions(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b))
		w.Write([]byte(`{"value":1}`))
	}))
	t.Cleanup(srv.Close)
	ex := newMediaFunctionExecutor(&fakeNodeResolver{baseURLs: map[string]string{"a": srv.URL}}, newHTTPMethodInvoker(nil))
	ec := ExecutionCtx{StepExec: ProcessStepExecution{Attempt: 1}, Outputs: map[string]json.RawMessage{"ask": json.RawMessage(`{"choice":{"actions":[{"instanceId":"a","param":"pattern","value":"snow"},{"instanceId":"a","param":"fps","value":25}]}}`)}}
	if _, err := ex.Execute(context.Background(), ec, Step{ID: "do", Type: StepTypeMediaFunction, Config: json.RawMessage(`{"fromStep":"ask"}`)}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != `PATCH /params/pattern {"value":"snow"}` || got[1] != `PATCH /params/fps {"value":25}` {
		t.Errorf("got %v", got)
	}
}

type fixedTaskStore struct{ task HumanTask }

func (f fixedTaskStore) GetHumanTaskByStepExecution(string) (HumanTask, error) { return f.task, nil }
func (f fixedTaskStore) CreateHumanTask(CreateHumanTaskParams) (HumanTask, error) {
	return f.task, nil
}

func TestHumanTaskExecutorAppliesChosenValuesItself(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b))
		w.Write([]byte(`{"value":1}`))
	}))
	t.Cleanup(srv.Close)
	task := HumanTask{ID: "t", Status: HumanTaskStatusApproved, ChooseFunction: true,
		Controls: json.RawMessage(`[{"instanceId":"a","params":["pattern"]}]`),
		Choice:   json.RawMessage(`{"actions":[{"instanceId":"a","param":"pattern","value":"ball"}]}`)}
	ex := NewHumanTaskExecutor(fixedTaskStore{task}, &fakeNodeResolver{baseURLs: map[string]string{"a": srv.URL}}, nil)
	ec := ExecutionCtx{StepExec: ProcessStepExecution{ID: "se", Attempt: 1}}
	out, err := ex.Execute(context.Background(), ec, Step{ID: "ask", Type: StepTypeHumanTask})
	if err != nil || len(out) == 0 {
		t.Fatalf("err=%v out=%s", err, out)
	}
	if len(got) != 1 || got[0] != `PATCH /params/pattern {"value":"ball"}` {
		t.Errorf("got %v", got)
	}
	// ohne Wahl (abgelehnt): nichts wird gesetzt
	got = nil
	task.Status, task.Choice = HumanTaskStatusRejected, nil
	ex = NewHumanTaskExecutor(fixedTaskStore{task}, &fakeNodeResolver{baseURLs: map[string]string{"a": srv.URL}}, nil)
	if _, err := ex.Execute(context.Background(), ec, Step{ID: "ask", Type: StepTypeHumanTask}); err != nil || len(got) != 0 {
		t.Errorf("err=%v got=%v", err, got)
	}
}

func TestOperatorAccessAllows(t *testing.T) {
	var none *OperatorAccess
	if none.Allows("a", nil) || (&OperatorAccess{}).Allows("a", nil) {
		t.Error("ohne Freigabe darf niemand starten")
	}
	all := &OperatorAccess{Enabled: true}
	if !all.Allows("a", nil) {
		t.Error("freigegeben ohne Liste: alle")
	}
	lim := &OperatorAccess{Enabled: true, Users: []string{"u1"}, Groups: []string{"g1"}}
	if !lim.Allows("u1", nil) || !lim.Allows("x", []string{"g1"}) || lim.Allows("x", []string{"g2"}) {
		t.Error("Listen werden falsch ausgewertet")
	}
}
