package hostrestart

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/maintenance"
)

type fake struct {
	mu      sync.Mutex
	in      bool
	rest    []maintenance.Item
	sent    []Mode
	sendErr error
	down    int
}

func (f *fake) Enter(string) error { f.mu.Lock(); defer f.mu.Unlock(); f.in = true; return nil }
func (f *fake) Leave(string) error { f.mu.Lock(); defer f.mu.Unlock(); f.in = false; return nil }
func (f *fake) Status(string) (maintenance.Status, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maintenance.Status{State: "drained", Remaining: f.rest}, f.in
}
func (f *fake) send(_ string, m Mode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return f.sendErr
	}
	f.sent = append(f.sent, m)
	f.down = 2
	return nil
}
func (f *fake) started(string) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down > 0 {
		f.down--
		return time.Time{}, errors.New("offline")
	}
	return time.Unix(int64(len(f.sent)), 0), nil
}

func start(t *testing.T, f *fake, accept bool) (*Manager, Run) {
	t.Helper()
	m := &Manager{Maint: f, Send: f.send, Started: f.started, Poll: time.Millisecond, UpTimeout: time.Second, DrainTimeout: time.Second}
	if err := m.Start("h1", ModeReboot, accept, false); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 500; i++ {
		r := m.Runs()[0]
		if r.State == StateDone || r.State == StateFailed || r.State == StateBlocked {
			return m, r
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("kein Ende")
	return nil, Run{}
}

func TestLeererHostStartetNeuUndVerlaesstWartung(t *testing.T) {
	f := &fake{}
	_, r := start(t, f, false)
	if r.State != StateDone || len(f.sent) != 1 || f.in {
		t.Fatalf("%+v sent=%v in=%v", r, f.sent, f.in)
	}
}

func TestResteBlockierenOhneBestaetigung(t *testing.T) {
	f := &fake{rest: []maintenance.Item{{InstanceID: "i1", Reason: maintenance.ReasonStandalone}}}
	_, r := start(t, f, false)
	if r.State != StateBlocked || len(f.sent) != 0 || !f.in || len(r.Remaining) != 1 {
		t.Fatalf("%+v sent=%v", r, f.sent)
	}
	f2 := &fake{rest: f.rest}
	if _, r := start(t, f2, true); r.State != StateDone || len(f2.sent) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestAblehnungDesHostsNimmtWartungZurueck(t *testing.T) {
	f := &fake{sendErr: errors.New("keine Berechtigung")}
	_, r := start(t, f, false)
	if r.State != StateFailed || r.Detail != "keine Berechtigung" || f.in {
		t.Fatalf("%+v in=%v", r, f.in)
	}
}
