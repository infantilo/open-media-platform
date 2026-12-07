package jobrun

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Ein Host mit Sperre für einen Aufrufer wird für dessen Jobs abgelehnt (mit Grund), für andere nicht.
func TestDenyCaller(t *testing.T) {
	cfg := DefaultConfig()
	l := localHost(10)
	a := host("a", 10)
	a.Deny = []string{"newscut"}
	all := []HostState{l, a}
	s := spec()
	s.Caller = "newscut"
	d := Place(s, Target{Kind: "host", Name: "a"}, all, cfg, PlaceCtx{})
	if d.Host != "" || !strings.Contains(d.Candidates[0].Rejected, "gesperrt") {
		t.Errorf("gesperrt erwartet: %+v", d)
	}
	if d := Place(spec(), Target{Kind: "host", Name: "a"}, all, cfg, PlaceCtx{}); d.Host != "a" {
		t.Errorf("qc darf auf a: %+v", d)
	}
	// Sperre aus der Konfiguration wird in den Hostzustand übernommen
	cfg.Hosts["a"] = HostOpts{Deny: []string{"qc"}}
	disp := New(func() Config { return cfg }, &fakeHosts{hs: []HostState{l, host("a", 10)}})
	for _, h := range disp.statesLocked(cfg) {
		if h.ID == "a" && (len(h.Deny) != 1 || h.Deny[0] != "qc") {
			t.Errorf("Deny nicht übernommen: %v", h.Deny)
		}
	}
}

// Track: selbst gestartete Prozesse erscheinen als laufend auf „local“, sind abbrechbar und beachten die lokale Sperre.
func TestTrack(t *testing.T) {
	cfg := DefaultConfig()
	disp := New(func() Config { return cfg }, &fakeHosts{hs: []HostState{localHost(10)}})
	if disp.Active() {
		t.Fatal("ohne Loop nicht aktiv")
	}
	ctx, cancel := context.WithCancel(context.Background())
	finish, err := disp.Track(Spec{Caller: "newscut-proxy", Tool: "ffmpeg", Label: "x"}, cancel)
	if err != nil {
		t.Fatal(err)
	}
	run := disp.List(StateRunning)
	if len(run) != 1 || run[0].Host != LocalHostID || run[0].Spec.Caller != "newscut-proxy" {
		t.Fatalf("laufend: %+v", run)
	}
	if err := disp.Cancel(run[0].ID); err != nil || ctx.Err() == nil {
		t.Fatalf("Abbruch: %v / %v", err, ctx.Err())
	}
	finish(context.Canceled)
	if j, _ := disp.Get(run[0].ID); j.State != StateCancelled {
		t.Errorf("Zustand %s, erwartet cancelled", j.State)
	}
	f2, _ := disp.Track(Spec{Caller: "newscut", Tool: "ffmpeg"}, func() {})
	f2(nil)
	if n := len(disp.List(StateDone)); n != 1 {
		t.Errorf("erledigt: %d", n)
	}
	cfg.Local.Deny = []string{"newscut"}
	if _, err := disp.Track(Spec{Caller: "newscut", Tool: "ffmpeg"}, func() {}); !errors.Is(err, ErrDenied) {
		t.Errorf("Sperre: %v", err)
	}
}

func TestInferPathsFilePrefix(t *testing.T) {
	in, out := InferPaths("ffmpeg", []string{"-i", "file:/data/a.mxf", "-c", "copy", "file:/data/out.mp4"})
	if len(in) != 1 || in[0] != "/data/a.mxf" || len(out) != 1 || out[0] != "/data/out.mp4" {
		t.Errorf("%v %v", in, out)
	}
	cfg := DefaultConfig()
	cfg.PathMap = map[string]map[string]string{"/data": {"h": "/mnt/data"}}
	if got := mapArgs(cfg, "h", []string{"-i", "file:/data/a.mxf", "/data/b"}); got[1] != "file:/mnt/data/a.mxf" || got[2] != "/mnt/data/b" {
		t.Errorf("%v", got)
	}
}
