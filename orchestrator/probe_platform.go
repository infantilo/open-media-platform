package main

import (
	"context"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/probes"
)

// probeBusyPercent: ab dieser CPU-Last des Rechners wird kein Messpunkt mehr gestartet.
const probeBusyPercent = 80

type probePlatform struct {
	launcher *launcher.Launcher
	graph    *graph.Service
	metrics  *hosts.Tracker
}

func (p probePlatform) hostOf(instanceID string) string {
	for _, i := range p.launcher.List() {
		if i.ID == instanceID {
			return i.HostID
		}
	}
	return ""
}

func (p probePlatform) Start(sourceInstance, label string) (string, error) {
	return p.StartType(probes.NodeType, sourceInstance, label)
}

func (p probePlatform) StartType(nodeType, sourceInstance, label string) (string, error) {
	i, err := p.launcher.StartLabeled(nodeType, "", p.hostOf(sourceInstance), label, nil)
	return i.ID, err
}

// Stop: eine schon beendete oder gelöschte Instanz ist kein Fehler.
func (p probePlatform) Stop(instanceID string) error {
	for _, i := range p.launcher.List() {
		if i.ID == instanceID {
			return p.launcher.Stop(instanceID)
		}
	}
	return nil
}

func (p probePlatform) Busy(sourceInstance string) bool {
	if host := p.hostOf(sourceInstance); host != "" {
		m, ok := p.metrics.Get(host)
		return ok && m.CPUPercent > probeBusyPercent
	}
	lh := p.launcher.LocalHost()
	return lh != nil && lh.CPUPercent > probeBusyPercent
}

func (p probePlatform) Graph(ctx context.Context) graph.Graph { return p.graph.Graph(ctx) }

func (p probePlatform) Connect(ctx context.Context, senderID, receiverID string) error {
	return p.graph.Connect(ctx, senderID, receiverID)
}
