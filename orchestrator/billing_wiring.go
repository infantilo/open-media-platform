package main

import (
	"cmp"
	"context"
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	billingmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/billing"
	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// billingSource legt Launcher, Workflows, Hosts und Prozesse hinter die Sicht der Abrechnung.
type billingSource struct {
	launcher  *launcher.Launcher
	workflows *workflows.Service
	events    *mcrmod.Module
	processes *process.Store
	hosts     interface{ ListHosts() ([]hosts.Host, error) }
	metrics   interface {
		Get(string) (hosts.Metrics, bool)
	}
}

// owner: der Verursacher eines Workflows — ein MCR-Event (Haupt- und Überwachungs-Workflow) oder der Workflow selbst.
func (s billingSource) owner(wf workflows.Workflow, events map[string]string) billingmod.Subject {
	d := wf.Definition.Description
	id := ""
	if rest, ok := strings.CutPrefix(d, mcrmod.MonPrefix); ok {
		id, _, _ = strings.Cut(rest, ":")
		id, _, _ = strings.Cut(id, "/")
	} else if rest, ok := strings.CutPrefix(d, mcrmod.DescriptionPrefix); ok {
		id = rest
	}
	if name, ok := events[id]; ok && id != "" {
		return billingmod.Subject{Type: billingmod.SubjectEvent, ID: id, Name: name}
	}
	return billingmod.Subject{Type: billingmod.SubjectWorkflow, ID: wf.ID, Name: wf.Name}
}

func (s billingSource) Snapshot(ctx context.Context) ([]billingmod.Running, map[string]billingmod.Host, error) {
	wfs, err := s.workflows.List()
	if err != nil {
		return nil, nil, err
	}
	events, err := s.events.EventNames(ctx)
	if err != nil {
		return nil, nil, err
	}
	owners := map[string]billingmod.Subject{}
	runCC := map[string]string{}
	for _, wf := range wfs {
		sub := s.owner(wf, events)
		for _, rt := range wf.Runtime {
			if rt.InstanceID != "" {
				owners[rt.InstanceID] = sub
				runCC[rt.InstanceID] = wf.RunCostCenterID
			}
		}
	}
	hostsOut := map[string]billingmod.Host{}
	if lh := s.launcher.LocalHost(); lh != nil && lh.Sensors != nil {
		hostsOut[""] = billingmod.Host{Name: "Orchestrator", PowerW: lh.Sensors.PowerW, BusyCores: lh.CPUPercent / 100 * float64(runtime.NumCPU())}
	}
	remote := map[string]float64{} // Instanz → belegte Kerne (vom Host-Agent gemeldet)
	all, err := s.hosts.ListHosts()
	if err != nil {
		return nil, nil, err
	}
	for _, h := range all {
		m, ok := s.metrics.Get(h.ID)
		if !ok || m.Goodbye || time.Since(m.ReceivedAt) >= placement.HostOnlineThreshold {
			continue
		}
		for _, in := range m.Instances {
			remote[in.InstanceID] = in.CPUPercent / 100
		}
		if m.Sensors != nil {
			var caps struct {
				NumCPU int `json:"numCPU"`
			}
			_ = json.Unmarshal(h.Capabilities, &caps)
			hostsOut[h.ID] = billingmod.Host{Name: h.Label, PowerW: m.Sensors.PowerW, BusyCores: m.CPUPercent / 100 * float64(caps.NumCPU)}
		}
	}
	var out []billingmod.Running
	for _, in := range s.launcher.List() {
		sub, ok := owners[in.ID]
		if !ok {
			sub = billingmod.Subject{Type: billingmod.SubjectInstance, ID: in.ID, Name: in.Label}
		}
		r := billingmod.Running{Subject: sub, HostID: in.HostID, CostCenter: runCC[in.ID]}
		if c, ok := remote[in.ID]; ok {
			r.Cores = &c
		} else if in.CPUPercent != nil {
			c := *in.CPUPercent / 100
			r.Cores = &c
		}
		out = append(out, r)
	}
	return out, hostsOut, nil
}

func (s billingSource) Finished(_ context.Context, since time.Time) ([]billingmod.Finished, error) {
	defs, err := s.processes.ListDefinitions()
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, d := range defs {
		names[d.ID] = d.Name
	}
	list, err := s.processes.ListExecutions(process.ExecutionFilter{CompletedSince: since})
	if err != nil {
		return nil, err
	}
	var out []billingmod.Finished
	for _, e := range list {
		if e.CompletedAt == nil {
			continue
		}
		out = append(out, billingmod.Finished{ExecutionID: e.ID, CompletedAt: *e.CompletedAt, Duration: e.CompletedAt.Sub(e.StartedAt),
			Process: billingmod.Subject{Type: billingmod.SubjectProcess, ID: e.ProcessDefinitionID, Name: names[e.ProcessDefinitionID]}})
	}
	return out, nil
}

func (s billingSource) Subjects(ctx context.Context) ([]billingmod.Subject, error) {
	events, err := s.events.EventNames(ctx)
	if err != nil {
		return nil, err
	}
	var out []billingmod.Subject
	for id, name := range events {
		out = append(out, billingmod.Subject{Type: billingmod.SubjectEvent, ID: id, Name: name})
	}
	wfs, err := s.workflows.List()
	if err != nil {
		return nil, err
	}
	inWorkflow := map[string]bool{}
	for _, wf := range wfs {
		for _, rt := range wf.Runtime {
			inWorkflow[rt.InstanceID] = true
		}
		if s.owner(wf, events).Type == billingmod.SubjectWorkflow {
			out = append(out, billingmod.Subject{Type: billingmod.SubjectWorkflow, ID: wf.ID, Name: wf.Name})
		}
	}
	defs, err := s.processes.ListDefinitions()
	if err != nil {
		return nil, err
	}
	for _, d := range defs {
		out = append(out, billingmod.Subject{Type: billingmod.SubjectProcess, ID: d.ID, Name: d.Name})
	}
	for _, in := range s.launcher.List() {
		if !inWorkflow[in.ID] {
			out = append(out, billingmod.Subject{Type: billingmod.SubjectInstance, ID: in.ID, Name: in.Label})
		}
	}
	// Leerlauf je Rechner lässt sich ebenfalls einer Kostenstelle (z. B. Allgemeinkosten) zuordnen.
	out = append(out, billingmod.Subject{Type: billingmod.SubjectIdle, ID: "", Name: "Orchestrator"})
	hs, err := s.hosts.ListHosts()
	if err != nil {
		return nil, err
	}
	for _, h := range hs {
		out = append(out, billingmod.Subject{Type: billingmod.SubjectIdle, ID: h.ID, Name: h.Label})
	}
	slices.SortFunc(out, func(a, b billingmod.Subject) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}
