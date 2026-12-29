package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

// placement_alarms.go: Fehlschläge der Überwachung und Platzierung, die bisher nur im Log und als kurzer Hinweis in
// der Oberfläche standen, gehen als Alarm hinaus.

// jobWaitHook meldet zu lange wartende ffmpeg-Jobs; ohne Alarmsenke leer.
var jobWaitHook func(jobID, caller, reason string)

// placementAlert übersetzt ein Ereignis in einen Alarm (ok=false: kein Fehlschlag).
func placementAlert(ev sse.Event) (alertsink.Alert, bool) {
	var p struct {
		ID, Type, Label      string
		HostID               string `json:"hostId"`
		WorkflowID           string `json:"workflowId"`
		Role, Status, Reason string
	}
	if json.Unmarshal(ev.Data, &p) != nil {
		return alertsink.Alert{}, false
	}
	switch {
	case ev.Type == "instance.crashed":
		return alertsink.Alert{Kind: "instance-gave-up", Subject: p.ID, Name: p.Label, Message: fmt.Sprintf("%s ist abgestürzt und wird nicht mehr neu gestartet", p.Type)}, true
	case ev.Type == "workflow.migration" && p.Status == "failed":
		return alertsink.Alert{Kind: "relocation-failed", Subject: p.WorkflowID + "/" + p.Role, Name: p.Role, Message: "Rolle nicht umgezogen: " + p.Reason}, true
	case ev.Type == "workflow.standby" && p.Status == "failed":
		return alertsink.Alert{Kind: "standby-failed", Subject: p.WorkflowID + "/" + p.Role, Name: p.Role, Message: "Standby fehlt: " + p.Reason}, true
	}
	return alertsink.Alert{}, false
}

func watchPlacementAlarms(ctx context.Context, hub *sse.Hub, sink *alertsink.Sink) {
	ch, cancel := hub.Tap(func(t string) bool { return !strings.HasPrefix(t, "omp.") })
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if a, bad := placementAlert(ev); bad {
				sink.Send(a)
			}
		}
	}
}
