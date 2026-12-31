package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alarmacks"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/audit"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/clusterupdate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/config"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostrestart"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/housekeeping"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/locations"
	agentaccessmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/serviceaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sourcetags"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/supportaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/trends"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/uiorigin"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/why"
)

// serve: HTTP-Schnittstelle und Betrieb bis zum Beenden.
func (a *app) serve() {
	cfg := a.cfg
	profileFindings := a.profileFindings
	profileName := a.profileName
	ctx := a.ctx
	hub := a.hub
	kpiTracker := a.kpiTracker
	netStats := a.netStats
	portTracker := a.portTracker
	hostMetricsTracker := a.hostMetricsTracker
	hostHistory := a.hostHistory
	busUp := a.busUp
	database := a.database
	modules := a.modules
	extsvcMod := a.extsvcMod
	mcrMod := a.mcrMod
	systemSettingsStore := a.systemSettingsStore
	startupSkipped := a.startupSkipped
	logPublisher := a.logPublisher
	logStore := a.logStore
	nodeHTTPClient := a.nodeHTTPClient
	clusterNode := a.clusterNode
	store := a.store
	graphSvc := a.graphSvc
	layoutStore := a.layoutStore
	snapshotSvc := a.snapshotSvc
	launcherNATS := a.launcherNATS
	launcherSvc := a.launcherSvc
	nodeSettingsStore := a.nodeSettingsStore
	secretBox := a.secretBox
	nodeOptionStore := a.nodeOptionStore
	authSvc := a.authSvc
	rotateSigningKey := a.rotateSigningKey
	authzStore := a.authzStore
	dirMap := a.dirMap
	dirMgr := a.dirMgr
	orgStore := a.orgStore
	groupStore := a.groupStore
	accessRuleStore := a.accessRuleStore
	accessEngine := a.accessEngine
	auditStore := a.auditStore
	domainAuditStore := a.domainAuditStore
	assetLinkStore := a.assetLinkStore
	storageBackendSvc := a.storageBackendSvc
	hostStore := a.hostStore
	ioPortStore := a.ioPortStore
	profileStore := a.profileStore
	placementThresholds := a.placementThresholds
	placementEngine := a.placementEngine
	workflowSvc := a.workflowSvc
	mxlDomainStore := a.mxlDomainStore
	flowSampler := a.flowSampler
	workflowRunStore := a.workflowRunStore
	consoleResolver := a.consoleResolver
	alertStatusFn := a.alertStatusFn
	alertSink := a.alertSink
	alertMailStore := a.alertMailStore
	maintenanceMgr := a.maintenanceMgr
	assetStore := a.assetStore
	processStore := a.processStore
	processEngine := a.processEngine
	scriptCommandNames := a.scriptCommandNames
	ffmpegToolsStore := a.ffmpegToolsStore
	backupSvc := a.backupSvc
	supervisorClient := a.supervisorClient
	updateDist := a.updateDist
	catalogDist := a.catalogDist
	hostSoftwareSvc := a.hostSoftwareSvc
	functionDir := a.functionDir
	nodeVersionStore := a.nodeVersionStore
	updateSvc := a.updateSvc
	clusterRolloutToken := a.clusterRolloutToken
	clusterRollout := a.clusterRollout
	moduleDeps := a.moduleDeps
	uiIso := a.uiIso
	uiMgr := a.uiMgr
	timelineSrc := a.timelineSrc
	trendCol := a.trendCol
	trendAnalyzer := a.trendAnalyzer
	freezeStore := a.freezeStore
	freezer := a.freezer
	incidentStore := a.incidentStore
	probeManager := a.probeManager
	lineTester := a.lineTester
	seriesStore := a.seriesStore
	shmNow := a.shmNow
	handoverExtra := a.handoverExtra
	flows := a.flows
	// KI-Zugang (Kap. 119): nur mit OMP_MODULES_ENABLE=agentaccess.
	agentOpts := []httpapi.HandlerOption{httpapi.WithServiceAccess(serviceaccess.NewStore(database)), httpapi.WithCostCenters(a.billingMod)}
	if modules.Active(agentaccessmod.Name) {
		agentStore, agent := newAgentAccess(database, authzStore, moduleSettings{nodeSettingsStore}, hostStore)
		agent.Asset = func(id string) (string, bool) {
			a, err := assetStore.GetAsset(id)
			return a.Title, err == nil
		}
		agentOpts = append(agentOpts, httpapi.WithAgentAccess(agent))
		go watchAgentExpiry(ctx, clusterNode, agentStore, alertSink, domainAuditStore)
	}

	if opt, err := startIS10(ctx, database, is10Users{auth: authSvc, authz: authzStore}, secretBox); err != nil {
		slog.Error("IS-10 setup failed", "error", err)
		os.Exit(1)
	} else if opt != nil {
		agentOpts = append(agentOpts, opt)
	}

	// Neustart von Orchestrator und Hosts aus der Oberfläche (Kap. 135).
	restartDeps := httpapi.RestartDeps{
		Roles:     workflowSvc.RolesOn,
		Instances: maintenanceInstances{launcherSvc}.ListOnHost,
		AgentInfo: func(hostID string) (hostrestart.AgentInfo, error) { return hostAgentInfo(launcherNATS, hostID) },
		ApplyMember: func(ctx context.Context, addr string, term uint64) error {
			return clusterRollout.Members.Apply(ctx, addr, clusterupdate.KindRestart, "", "", term)
		},
	}
	if cfg.SupervisorURL != "" {
		restartDeps.LocalRestart = supervisorClient.TriggerRestart
	}
	restartDeps.Hosts = &hostrestart.Manager{
		Maint: maintenanceMgr,
		Send:  func(hostID string, mode hostrestart.Mode) error { return sendHostRestart(launcherNATS, hostID, mode) },
		Started: func(hostID string) (time.Time, error) {
			i, err := hostAgentInfo(launcherNATS, hostID)
			return i.StartedAt, err
		},
	}

	registerOpsMetrics(ctx, clusterNode, database, busUp, func() (online, offline, maint int) {
		all, err := hostStore.ListHosts()
		if err != nil {
			return
		}
		for _, h := range all {
			if m, ok := hostMetricsTracker.Get(h.ID); ok && !m.Goodbye && time.Since(m.ReceivedAt) < 30*time.Second {
				online++
			} else {
				offline++
			}
			if _, on := maintenanceMgr.Status(h.ID); on {
				maint++
			}
		}
		return
	})
	handler := httpapi.NewHandler(cfg, store, hub, graphSvc, layoutStore, snapshotSvc, launcherSvc, consoleResolver, nodeHTTPClient, authSvc, authzStore, audit.NewAsyncLogger(auditStore, 16384), auditStore, hostStore, hostMetricsTracker, hostHistory, workflowSvc, placementEngine, profileStore, placementThresholds, nodeSettingsStore, backupSvc, supervisorClient, clusterNode, ioPortStore, logStore, logPublisher, processStore, processEngine, assetStore, httpapi.WithBusStatus(func() (bool, bool) { return busUp(), clusterNode.IsLeader() }), httpapi.WithAlarmAckStore(alarmacks.NewStore(database)), httpapi.WithScriptCommands(scriptCommandNames), httpapi.WithFFmpegTools(ffmpegToolsStore), httpapi.WithDomainAudit(domainAuditStore, domainAuditStore), httpapi.WithAssetLinks(assetLinkStore), httpapi.WithStorageBackends(storageBackendSvc), httpapi.WithOrganizations(orgStore), httpapi.WithGroups(groupStore), httpapi.WithAccessRules(accessRuleStore, accessEngine), httpapi.WithDirectory(dirMgr, dirMap), httpapi.WithSigningKeyRotator(rotateSigningKey), httpapi.WithSourceTags(sourcetags.NewStore(database)), httpapi.WithSourceNamer(mcrMod.SourceName), httpapi.WithMXLDomains(mxlDomainStore), httpapi.WithFlowState(flowSampler), httpapi.WithWorkflowRuns(workflowRunStore), httpapi.WithUpdates(updateSvc, supervisorClient, backupSvc), httpapi.WithUpdateDistributor(updateDist), httpapi.WithCatalogDistributor(catalogDist), httpapi.WithFunctionDirectory(functionDir), httpapi.WithHostSoftware(hostSoftwareSvc), httpapi.WithClusterRollout(clusterRollout, clusterRolloutToken), httpapi.WithLeaderForwarding(httpapi.LeaderForwarding{Key: clusterRolloutToken, SelfURL: cfg.OrchestratorURL, Prepare: maintenanceMgr.Restore}), httpapi.WithNodeVersions(nodeVersionStore), httpapi.WithSettings(nodeOptionStore, systemSettingsStore, startupSkipped), httpapi.WithAlertMail(alertMailStore), httpapi.WithAlertStatus(alertStatusFn), httpapi.WithLocations(locations.NewStore(database)), httpapi.WithMaintenance(maintenanceMgr), httpapi.WithRestart(restartDeps), httpapi.WithProfile(profileName, profileFindings), httpapi.WithDBHealth(func(ctx context.Context) (housekeeping.Health, error) {
		h, err := housekeeping.CheckHealth(ctx, database)
		housekeeping.AddVolume(&h, os.Getenv("OMP_DB_VOLUME_PATH"))
		return h, err
	}), httpapi.WithMediaKPI(kpiTracker), httpapi.WithPortStats(portTracker), httpapi.WithSeries(seriesStore), httpapi.WithBaseline(func(ctx context.Context, label, metric string, from, to time.Time) []trends.Band {
		pts, err := trendCol.History(ctx, "diag:"+label, "diag."+metric)
		if err != nil {
			return []trends.Band{}
		}
		return trends.Bands(pts, from, to, time.Now())
	}), httpapi.WithShm(shmNow), httpapi.WithPortHints(func() []why.PortHint { return portHints(portTracker.All()) }), httpapi.WithProbes(probeManager), httpapi.WithLineTest(lineTester), httpapi.WithFit(func(ctx context.Context, nodeType, host string) trends.Fit {
		cpu, known := 0.0, false
		if host == "" {
			host = "local"
			if lh := launcherSvc.LocalHost(); lh != nil {
				cpu, known = lh.CPUPercent, true
			}
		} else if m, ok := hostMetricsTracker.Get(host); ok && time.Since(m.ReceivedAt) < 30*time.Second {
			cpu, known = m.CPUPercent, true
		}
		pts, err := trendCol.History(ctx, fitSubject(nodeType, host), "diag.fit_cpu")
		if err != nil {
			pts = nil
		}
		return trends.EvaluateFit(pts, cpu, known)
	}), httpapi.WithIncidents(incidentStore, handoverExtra), httpapi.WithNetStats(netStats), httpapi.WithNetFlows(flows.Snapshot), httpapi.WithPTPView(ptpView(netStats, store, launcherSvc, hostStore, hostMetricsTracker)), httpapi.WithHostSysinfo(launcherSvc.SysinfoOnHost), httpapi.WithTimeline(timelineSrc), httpapi.WithFreeze(freezer, freezeStore), httpapi.WithTrends(trendAnalyzer), httpapi.WithSupportAccess(supportaccess.NewStore(database)), httpapi.WithDelegation(extsvcMod), httpapi.OptionalUIIsolation(uiIso), httpapi.WithHostKeyRotation(func(id string) error {
		sg := hostSigner.Load()
		if sg == nil {
			return errors.New("no command channel")
		}
		return sg.Rotate(id, 5*time.Second)
	}), httpapi.WithModules(modules, moduleDeps), httpapi.WithSlots(slotSources(modules, extsvcMod, mcrMod, launcherSvc)), httpapi.Options(agentOpts...))

	startModules(ctx, modules, moduleDeps, clusterNode)

	startPprof()
	slog.Info("starting orchestrator",
		"listen", cfg.Listen,
		"registry_url", cfg.RegistryURL,
		"nats_url", config.RedactURLs(cfg.NatsURL),
		"ui_dir", cfg.UIDir,
	)

	if uiIso != nil {
		tokens, _ := os.ReadFile(filepath.Join(cfg.UIDir, "design-tokens.css"))
		kit, _ := os.ReadFile(filepath.Join(cfg.UIDir, "dist", "node-ui-kit.js"))
		uiSrv := &http.Server{Addr: cfg.UIOriginListen, Handler: httpapi.LimitRequests(uiMgr.Handler(uiorigin.Config{
			Main: handler, ExtraPaths: cfg.UIIsolationExtra, HostJS: []byte(uiorigin.HostJS), DesignTokens: tokens, KitJS: kit,
			NodeHosts: func() []string { return httpapi.NodeHosts(store.List()) },
		}))}
		httpapi.ConfigureServer(uiSrv)
		go func() {
			if err := uiSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				slog.Error("zweiter Ursprung für Node-Oberflächen gestoppt", "error", err)
			}
		}()
		slog.Info("Node-Oberflächen isoliert (zweiter Ursprung)", "listen", cfg.UIOriginListen, "types", cfg.UIIsolationTypes, "extraPaths", cfg.UIIsolationExtra)
	}
	srv := &http.Server{Addr: cfg.Listen, Handler: httpapi.LimitRequests(handler)}
	httpapi.ConfigureServer(srv)
	endRequests := cancellableRequests(srv)
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if err != nil && err != http.ErrServerClosed {
			slog.Error("orchestrator stopped", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		// SIGTERM/SIGINT (z. B. deploy/dev/stop-omp.sh): sauber
		// herunterfahren statt nur auf das nächste SIGKILL zu warten —
		// ctx wurde bisher nur an den Poller weitergereicht, ohne dass
		// der HTTP-Server je darauf reagierte.
		slog.Info("shutdown signal received, draining")
		drain(srv, endRequests, time.Second, 3*time.Second)
	}
}
