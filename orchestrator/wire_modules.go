package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	feedmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/feed"
	playoutmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/playout"
	reviewmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/playout"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/uiorigin"
)

// startModuleServices: Dienste, die Module vom Kern brauchen.
func (a *app) startModuleServices() {
	cfg := a.cfg
	hostMetricsTracker := a.hostMetricsTracker
	nc := a.nc
	database := a.database
	playoutSvc := a.playoutSvc
	audioRulesSvc := a.audioRulesSvc
	nodeHTTPClient := a.nodeHTTPClient
	store := a.store
	launcherSvc := a.launcherSvc
	nodeSettingsStore := a.nodeSettingsStore
	nodeOptionStore := a.nodeOptionStore
	authzStore := a.authzStore
	domainAuditStore := a.domainAuditStore
	hostStore := a.hostStore
	placementEngine := a.placementEngine
	workflowSvc := a.workflowSvc
	jobDisp := a.jobDisp
	preflightSvc := a.preflightSvc
	// channelCall ruft die Automations-Instanz eines Sendekanals auf (mit Dienst-Token).
	channelCall := func(ctx context.Context, ch playout.Channel, method, path string, body []byte) ([]byte, int, error) {
		instance := ch.Instance
		if ch.WorkflowID != "" {
			if wf, err := workflowSvc.Get(ch.WorkflowID); err == nil && wf.Runtime[ch.Role].InstanceID != "" {
				instance = wf.Runtime[ch.Role].InstanceID
			}
		}
		nodes := mcrNodes{nodes: store, http: nodeHTTPClient}
		base, ok := nodes.BaseURL(instance)
		if instance == "" || !ok {
			return nil, 0, playoutmod.ErrNoInstance
		}
		// Do kodiert selbst nach JSON: fertiges JSON als RawMessage übergeben (ein []byte würde base64).
		var payload any
		if body != nil {
			payload = json.RawMessage(body)
		}
		return nodes.Do(ctx, method, base+path, payload)
	}
	// Dienste, die das Playout-Modul vom Kern braucht (Mount geschieht erst in NewHandler unten).
	*playoutSvc = playoutmod.Services{
		Authz: authzStore, Roles: workflowSvc, Preflight: preflightSvc, Launcher: launcherSvc, NodeValues: nodeOptionStore,
		Nodes:   store,
		Release: reviewmod.NewStore(database),
		Assets:  a.assetStore,
		NodeParam: func(ctx context.Context, ch playout.Channel, name string) (json.RawMessage, error) {
			b, code, err := channelCall(ctx, ch, http.MethodGet, "/params/"+name, nil)
			if err != nil {
				return nil, err
			}
			if code != http.StatusOK {
				return nil, fmt.Errorf("HTTP %d", code)
			}
			var v struct {
				Value json.RawMessage `json:"value"`
			}
			err = json.Unmarshal(b, &v)
			return v.Value, err
		},
	}
	*a.feedSvc = feedmod.Services{NodeCall: channelCall, Alert: func(channel, message string) {
		if a.alertSink != nil {
			a.alertSink.Send(alertsink.Alert{Kind: "feed-delivery", Severity: "warning", Subject: channel, Name: channel, Message: message})
		}
	}}
	alertsink.RegisterKind(alertsink.KindInfo{Kind: "feed-delivery", Severity: alertsink.SevWarning, Group: "playout", Label: "Sendeliste nicht zugestellt", LabelEN: "Schedule not delivered"})
	audioRulesSvc.Roles = workflowSvc
	audioRulesSvc.LabelOf = func(id string) string {
		if in, ok := launcherSvc.Get(id); ok {
			return in.Label
		}
		return ""
	}
	if nc != nil {
		playoutSvc.Publisher = nc
	}
	moduleDeps := module.Deps{Hooks: module.NewHooks(), DB: database, Audit: domainAuditStore, Settings: moduleSettings{nodeSettingsStore}, Access: moduleAccess{authzStore}, Actor: httpapi.ActorFromRequest,
		Hosts: hostStore, HostMetrics: hostMetricsTracker, Instances: moduleInstances{launcherSvc}, Placement: placementEngine,
		HostJobs: func(hostID string) (n int) {
			for _, j := range jobDisp.List(jobrun.StateRunning) {
				if j.Host == hostID {
					n++
				}
			}
			return n
		},
		ScheduledRuns: func(from, to time.Time) ([]module.ScheduledRun, error) {
			runs, err := workflowSvc.ScheduledRuns(from, to)
			out := make([]module.ScheduledRun, len(runs))
			for i, r := range runs {
				out[i] = module.ScheduledRun(r)
			}
			return out, err
		}}
	// Audit H1: zweiter Ursprung für Node-Oberflächen (nur mit OMP_UI_ORIGIN_LISTEN).
	var uiIso *httpapi.UIIsolation
	uiMgr := uiorigin.NewManager()
	if cfg.UIOriginListen != "" {
		_, port, perr := net.SplitHostPort(cfg.UIOriginListen)
		if perr != nil || port == "" {
			slog.Error("OMP_UI_ORIGIN_LISTEN ungültig (erwartet host:port oder :port)", "value", cfg.UIOriginListen)
			os.Exit(1)
		}
		uiIso = &httpapi.UIIsolation{Manager: uiMgr, Port: port, URLBase: cfg.UIOriginURL, Types: cfg.UIIsolationTypes, ShellHost: func(t string) bool {
			for _, e := range launcherSvc.Catalog() {
				if e.Type == t {
					return e.ShellHost
				}
			}
			return false
		}}
	}

	a.moduleDeps = moduleDeps
	a.uiIso = uiIso
	a.uiMgr = uiMgr
}
