package launcher

import (
	"errors"
	"testing"
)

// Kap. 157: nur lokale Starts gehen an den Agenten dieses Rechners; ist er nicht auffindbar, wird nicht selbst gestartet.
func TestRouteLocalAgent(t *testing.T) {
	l := &Launcher{}
	if h, err := l.route(""); h != "" || err != nil {
		t.Fatalf("without agent: %q %v", h, err)
	}
	l.SetLocalAgent(func() (string, error) { return "agent", nil })
	if h, _ := l.route(""); h != "agent" {
		t.Errorf("local start: %q", h)
	}
	if h, _ := l.route("other"); h != "other" {
		t.Errorf("remote start: %q", h)
	}
	l.SetLocalAgent(func() (string, error) { return "", errors.New("gone") })
	if _, err := l.route(""); err == nil {
		t.Error("missing agent must fail the start")
	}
	if (Instance{Delegate: "a"}).ExecHost() != "a" || (Instance{HostID: "h"}).ExecHost() != "h" {
		t.Error("exec host")
	}
}
