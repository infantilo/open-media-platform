package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// watchDomainLimits meldet abgeschottete Workflows, deren MXL-Domain über der weichen Größengrenze liegt — einmal je
// Überschreitung (erst nach dem Zurückfallen wieder).
func watchDomainLimits(ctx context.Context, wf *workflows.Service, sink *alertsink.Sink) {
	reported := map[string]bool{}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		over, err := wf.DomainsOverLimit()
		if err != nil {
			slog.Warn("mxl domain limits: check failed", "error", err)
			continue
		}
		now := map[string]bool{}
		for _, o := range over {
			now[o.WorkflowID] = true
			if reported[o.WorkflowID] {
				continue
			}
			slog.Warn("mxl domain over size limit", "workflow", o.Workflow, "domain", o.Domain, "usedMB", o.UsedMB, "limitMB", o.LimitMB)
			sink.Send(alertsink.Alert{Kind: "mxl-domain-limit", Subject: o.WorkflowID, Name: o.Workflow,
				Message:   fmt.Sprintf("MXL-Domain %s belegt %d MB (Grenze %d MB)", o.Domain, o.UsedMB, o.LimitMB),
				Workflows: []alertsink.WorkflowRef{{ID: o.WorkflowID, Name: o.Workflow}}})
		}
		reported = now
	}
}
