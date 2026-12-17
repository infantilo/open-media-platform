package review

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeCaller struct {
	polls     atomic.Int32
	cancelled atomic.Bool
	result    string
	bind      map[string]string
}

func (f *fakeCaller) Bindings() map[string]string { return f.bind }
func (f *fakeCaller) CallRole(_ context.Context, kind, role string, params []string, body any, _ string) (int, []byte, error) {
	if kind != "qc" {
		return 0, nil, errors.New("falscher Typ")
	}
	switch role {
	case "qc.start":
		b, _ := json.Marshal(body)
		if !strings.Contains(string(b), `"file":"/m/a.mxf"`) {
			return 400, nil, nil
		}
		return 202, []byte(`{"id":"j1"}`), nil
	case "qc.status":
		if f.polls.Add(1) < 2 {
			return 200, []byte(`{"state":"running","phase":"analyse","percent":50}`), nil
		}
		return 200, []byte(f.result), nil
	case "qc.cancel":
		f.cancelled.Store(true)
		return 200, []byte(`{}`), nil
	}
	return 0, nil, errors.New("Rolle")
}

func TestRemoteQCLiefertBerichtMitEigenerZaehlung(t *testing.T) {
	f := &fakeCaller{result: `{"state":"done","result":{"overall":"warning","counts":{"fail":99},"findings":[{"checkId":"x.y","category":"video","status":"warning","severity":"minor","message":"m"},{"checkId":"x.z","category":"video","status":"pass","severity":"info","message":"m"}]}}`}
	var phases []string
	out, err := (&remoteQC{c: f, poll: time.Millisecond}).RunQC(context.Background(), "/m/a.mxf", QCProfile{ID: "standard", Version: 3}, func(p string, n int) { phases = append(phases, p) })
	if err != nil {
		t.Fatal(err)
	}
	if out.Overall != OverallWarning || out.Counts[CheckWarning] != 1 || out.Counts[CheckPass] != 1 || out.Counts[CheckFail] != 0 {
		t.Fatalf("Zählung gehört der Plattform: %+v", out.Counts)
	}
	if out.Findings[0].Ruleset != "standard@3" || len(phases) != 1 {
		t.Fatalf("Ruleset/Fortschritt: %q %v", out.Findings[0].Ruleset, phases)
	}
}

func TestRemoteQCLehntUngueltigesAb(t *testing.T) {
	for _, res := range []string{
		`{"state":"done","result":{"overall":"bestens","findings":[]}}`,
		`{"state":"done","result":{"overall":"pass","findings":[{"checkId":"a","status":"gut"}]}}`,
		`{"state":"done"}`,
		`{"state":"failed","error":"kaputt"}`,
		`{"state":"komisch"}`,
	} {
		f := &fakeCaller{result: res}
		if _, err := (&remoteQC{c: f, poll: time.Millisecond}).RunQC(context.Background(), "/m/a.mxf", QCProfile{ID: "p"}, nil); err == nil {
			t.Errorf("sollte scheitern: %s", res)
		}
	}
}

func TestRemoteQCAbbruchRuftDienstAuf(t *testing.T) {
	f := &fakeCaller{result: `{"state":"running"}`}
	ctx, cancel := context.WithCancelCause(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel(errQCCancelled) }()
	_, err := (&remoteQC{c: f, poll: 5 * time.Millisecond}).RunQC(ctx, "/m/a.mxf", QCProfile{ID: "p"}, nil)
	if !errors.Is(err, errQCCancelled) || !f.cancelled.Load() {
		t.Fatalf("err=%v cancelled=%v", err, f.cancelled.Load())
	}
}

func TestEngineWahl(t *testing.T) {
	s := &Service{Tools: &Tools{}}
	if _, ok := s.qcEngine().(*Tools); !ok {
		t.Fatal("ohne Gateway: eingebaut")
	}
	s.Remote = &fakeCaller{bind: map[string]string{}}
	if _, ok := s.qcEngine().(*Tools); !ok {
		t.Fatal("ohne Wahl: eingebaut")
	}
	s.Remote = &fakeCaller{bind: map[string]string{"qc": "review"}}
	if _, ok := s.qcEngine().(*Tools); !ok {
		t.Fatal("Wahl review: eingebaut")
	}
	s.Remote = &fakeCaller{bind: map[string]string{"qc": "fremd"}}
	if _, ok := s.qcEngine().(*remoteQC); !ok {
		t.Fatal("Wahl Dienst: fremd")
	}
}
