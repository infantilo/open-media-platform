package commands

import (
	"strings"
	"testing"
)

func TestNeustartNurWennErlaubt(t *testing.T) {
	oldS, oldC, oldL := underSystemd, canRebootAnswer, later
	defer func() { underSystemd, canRebootAnswer, later = oldS, oldC, oldL }()
	ran := 0
	later = func(func()) { ran++ } // nie wirklich ausführen
	underSystemd = func() bool { return false }
	canRebootAnswer = func() string { return "challenge" }
	e := &Executor{}
	if r := e.Handle(Request{Action: "restart-agent"}); r.OK {
		t.Fatal("ohne systemd darf der Agent sich nicht beenden")
	}
	if r := e.Handle(Request{Action: "reboot"}); r.OK || !strings.Contains(r.Error, "polkit") {
		t.Fatalf("%+v", r)
	}
	if r := e.Handle(Request{Action: "agent-info"}); !r.OK || !strings.Contains(r.Detail, `"canReboot":false`) {
		t.Fatalf("%+v", r)
	}
	underSystemd = func() bool { return true }
	canRebootAnswer = func() string { return "yes" }
	if !e.Handle(Request{Action: "restart-agent"}).OK || !e.Handle(Request{Action: "reboot"}).OK || ran != 2 {
		t.Fatalf("ran=%d", ran)
	}
}
