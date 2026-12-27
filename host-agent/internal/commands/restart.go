package commands

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Neustart von Host-Agent bzw. Rechner auf Anforderung des Orchestrators (Kap. 135).
var (
	agentStarted = time.Now().UTC()
	// underSystemd: nur dann startet jemand den Agent wieder (Restart=always).
	underSystemd = func() bool { return os.Getenv("INVOCATION_ID") != "" }
	// canRebootAnswer fragt logind, ob dieser Benutzer ohne Passwort neu starten darf ("yes"); braucht die polkit-Regel
	// deploy/systemd/50-omp-reboot.rules.
	canRebootAnswer = func() string {
		out, err := exec.Command("busctl", "call", "org.freedesktop.login1", "/org/freedesktop/login1",
			"org.freedesktop.login1.Manager", "CanReboot").Output()
		if err != nil {
			return "unbekannt"
		}
		return strings.Trim(strings.TrimPrefix(strings.TrimSpace(string(out)), "s "), `"`)
	}
	// later verzögert die Ausführung, damit die Antwort den Orchestrator noch erreicht.
	later = func(f func()) { time.AfterFunc(700*time.Millisecond, f) }
)

// AgentInfo ist die Antwort auf "agent-info" (Response.Detail, JSON).
type AgentInfo struct {
	StartedAt       time.Time `json:"startedAt"`
	CanRestartAgent bool      `json:"canRestartAgent"`
	CanReboot       bool      `json:"canReboot"`
}

func (e *Executor) agentInfo() Response {
	b, err := json.Marshal(AgentInfo{StartedAt: agentStarted, CanRestartAgent: underSystemd(), CanReboot: canRebootAnswer() == "yes"})
	if err != nil {
		return Response{OK: false, Error: err.Error()}
	}
	return Response{OK: true, Detail: string(b)}
}

func (e *Executor) restartAgent() Response {
	if !underSystemd() {
		return Response{OK: false, Error: "Der Host-Agent läuft nicht als systemd-Dienst; nach dem Beenden würde ihn niemand neu starten"}
	}
	// Derselbe Weg wie "systemctl stop": Jobs beenden, Goodbye senden, enden — systemd startet neu.
	later(func() { _ = syscall.Kill(os.Getpid(), syscall.SIGTERM) })
	return Response{OK: true}
}

func (e *Executor) reboot() Response {
	if a := canRebootAnswer(); a != "yes" {
		return Response{OK: false, Error: "Der Host-Agent darf den Rechner nicht neu starten (logind: " + a + "); polkit-Regel deploy/systemd/50-omp-reboot.rules installieren"}
	}
	later(func() {
		if out, err := exec.Command("systemctl", "reboot").CombinedOutput(); err != nil {
			os.Stderr.WriteString("reboot fehlgeschlagen: " + string(out) + " " + err.Error() + "\n")
		}
	})
	return Response{OK: true}
}
