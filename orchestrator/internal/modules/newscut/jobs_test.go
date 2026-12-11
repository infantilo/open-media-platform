package newscut

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
)

// fakeJobs: führt über den Dispatcher eingereichte Jobs lokal aus und merkt sich, was wie lief.
type fakeJobs struct {
	mu      sync.Mutex
	active  bool
	run     []jobrun.Spec
	tracked []jobrun.Spec
	t       *tools
}

func (f *fakeJobs) Active() bool { return f.active }
func (f *fakeJobs) Run(ctx context.Context, s jobrun.Spec) jobrun.Result {
	f.mu.Lock()
	f.run = append(f.run, s)
	f.mu.Unlock()
	err := f.t.local(ctx, job{args: s.Args, onLine: s.OnStderr}, nil)
	if err != nil {
		return jobrun.Result{ExitCode: 1, Tail: []string{err.Error()}}
	}
	return jobrun.Result{}
}
func (f *fakeJobs) Track(s jobrun.Spec, _ func()) (func(error), error) {
	f.mu.Lock()
	f.tracked = append(f.tracked, s)
	f.mu.Unlock()
	return func(error) {}, nil
}

func TestFFmpegRunsThroughDispatcher(t *testing.T) {
	tl := needFFmpeg(t)
	dir := t.TempDir()
	fj := &fakeJobs{active: true, t: newTools("", "")}
	tl.jobs = fj
	out := filepath.Join(dir, "o.wav")
	var pcts []int
	err := tl.runProgress(context.Background(), job{caller: callerRender, class: jobrun.ClassBatch, label: "L",
		args: []string{"-nostdin", "-v", "error", "-y", "-f", "lavfi", "-i", "sine=d=3", "file:" + out}}, 3, func(p int) { pcts = append(pcts, p) })
	if err != nil {
		t.Fatal(err)
	}
	if len(fj.run) != 1 || fj.run[0].Caller != "newscut" || len(fj.run[0].Outputs) != 1 || fj.run[0].Outputs[0] != out {
		t.Fatalf("Dispatcher-Aufruf: %+v", fj.run)
	}
	if len(pcts) == 0 {
		t.Error("kein Fortschritt über pipe:2")
	}
	// Dispatcher plant nicht (kein Leader) → lokal, aber angemeldet
	fj.active = false
	if err := tl.run(context.Background(), callerProxy, "P", []string{"-nostdin", "-v", "error", "-y", "-f", "lavfi", "-i", "sine=d=0.2", "file:" + out}); err != nil {
		t.Fatal(err)
	}
	if len(fj.tracked) != 1 || fj.tracked[0].Caller != "newscut-proxy" || len(fj.run) != 1 {
		t.Errorf("lokal angemeldet: run=%d tracked=%+v", len(fj.run), fj.tracked)
	}
	// Fehlertext ohne Fortschrittszeilen
	fj.active = true
	err = tl.runProgress(context.Background(), job{caller: callerRender, args: []string{"-nostdin", "-v", "error", "-i", "file:/gibt/es/nicht.mxf", "-f", "null", "-"}}, 1, func(int) {})
	if err == nil || strings.Contains(err.Error(), "progress=") {
		t.Errorf("Fehler: %v", err)
	}
}
