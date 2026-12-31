package main

import (
	"context"
	"database/sql"
	billingmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/billing"
	"net/http"
	"sync/atomic"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/accessrules"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/assetlinks"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/audit"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/backup"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/blackbox"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/catalogdist"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/cluster"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/clusterupdate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/config"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/consoles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/directory"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/domainaudit"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ffmpegtools"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/freeze"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/funcdir"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/groups"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/health"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostsoftware"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/housekeeping"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/incidents"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ioports"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/kpi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/layouts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/linetest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logbus"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logrotate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/maintenance"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/materialize"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	audiorulesmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/audiorules"
	cleanupmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/cleanup"
	extsvcmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
	federationmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/federation"
	feedmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/feed"
	filesmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/files"
	ingestmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/ingest"
	jobsmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/jobs"
	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	playoutmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/playout"
	reviewmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxldomains"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netflows"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netstat"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeoptions"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeversions"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/organizations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/portstats"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/probes"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/problems"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/profile"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/profiles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/runtimesettings"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/series"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/snapshots"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/storagebackends"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/supervisorclient"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/support"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/timeline"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/trends"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/uiorigin"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/updates"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// app hält, was ein Startabschnitt an spätere weitergibt (AP12, Kap. 158). Jedes Feld setzt der Abschnitt, unter dem es
// steht (Ausnahme: cfg, ergänzt um gespeicherte Einstellungen in startPlatform). Werte, keine Zeiger, werden kopiert:
// wer sie in einem späteren Abschnitt ändert, muss sie zurückschreiben.
type app struct {
	closers []func() // Aufräumen beim Beenden, in umgekehrter Reihenfolge

	// startBase
	cfg                config.Config
	profileFindings    []profile.Finding
	profileName        string
	ctx                context.Context
	hub                *sse.Hub
	kpiTracker         *kpi.Tracker
	flightBox          *blackbox.Recorder
	netStats           *netstat.Store
	problemTracker     *problems.Tracker
	portTracker        *portstats.Tracker
	healthTracker      *health.Tracker
	hostMetricsTracker *hosts.Tracker
	remoteReconcile    *atomic.Pointer[func(hostID string, running []string)]
	hostHistory        *hosts.History
	nc                 *nats.Conn
	busUp              func() bool
	database           *sql.DB
	modules            *module.Registry
	playoutSvc         *playoutmod.Services
	feedSvc            *feedmod.Services
	audioRulesSvc      *audiorulesmod.Services
	reviewMod          *reviewmod.Module
	ingestMod          *ingestmod.Module
	extsvcMod          *extsvcmod.Module
	jobsMod            *jobsmod.Module
	filesMod           *filesmod.Module
	cleanupMod         *cleanupmod.Module
	billingMod         *billingmod.Module
	mcrMod             *mcrmod.Module
	federationMod      *federationmod.Module

	// startPlatform
	systemSettingsStore *runtimesettings.Store
	startupSkipped      []string
	retentionRunner     *housekeeping.Runner
	logRotator          *logrotate.Rotator
	logPublisher        *logbus.Publisher
	logStore            *logbus.Store
	timelineStore       *timeline.Store
	processJS           jetstream.JetStream
	ensureProcessStream func() error
	nodeTransport       *http.Transport
	nodeHTTPClient      *http.Client
	clusterNode         *cluster.Node
	store               *registry.Store
	graphSvc            *graph.Service
	registryClient      *registry.Client
	poller              *registry.Poller
	layoutStore         *layouts.Store
	snapshotSvc         *snapshots.Service

	// startLauncher
	launcherNATS      launcher.NATSRequester
	launcherSvc       *launcher.Launcher
	nodeSettingsStore *launcher.NodeSettingsStore
	serviceToken      string
	secretBox         *auth.SecretBox
	jwtSecret         []byte
	nodeOptionStore   *nodeoptions.Store

	// startIdentity
	authSvc             *auth.Service
	rotateSigningKey    func(context.Context, bool) error
	authzStore          *authz.Store
	dirMap              *directory.MapStore
	dirMgr              *directory.Manager
	orgStore            *organizations.Store
	groupStore          *groups.Store
	accessRuleStore     *accessrules.Store
	accessEngine        *accessrules.Engine
	auditStore          *audit.Store
	domainAuditStore    *domainaudit.Store
	assetLinkStore      *assetlinks.Store
	storageBackendSvc   httpapi.StorageBackendService
	storageBackendStore *storagebackends.Store

	// startHosts
	hostStore           *hosts.Store
	ioPortStore         *ioports.Store
	profileStore        *profiles.Store
	placementThresholds placement.Thresholds
	placementEngine     *placement.Engine

	// startWorkflows
	workflowSvc      *workflows.Service
	mxlDomainStore   *mxldomains.Store
	flowSampler      *flowstate.Sampler
	remoteFlows      *remoteProbes
	workflowRunStore *workflows.RunStore
	consoleResolver  *consoles.Resolver

	// startAlerting
	alertStatusFn  func(alertsink.Alert) *alertsink.StatusReport
	alertSink      *alertsink.Sink
	alertMailStore *alertsink.MailStore
	maintenanceMgr *maintenance.Manager

	// startContent
	assetStore         *asset.Store
	jobDisp            *jobrun.Dispatcher
	processStore       *process.Store
	processEngine      *process.Engine
	preflightSvc       materialize.Preflight
	scriptCommandNames []string
	ffmpegToolsStore   *ffmpegtools.Store

	// startMaintenance
	backupSvc           *backup.Service
	supervisorClient    *supervisorclient.Client
	updateDist          *updates.Distributor
	catalogDist         *catalogdist.Service
	hostSoftwareSvc     *hostsoftware.Service
	functionDir         *funcdir.Service
	nodeVersionStore    *nodeversions.Store
	updateSvc           *updates.Service
	clusterRolloutToken string
	clusterRollout      *clusterupdate.Driver

	// startModuleServices
	moduleDeps module.Deps
	uiIso      *httpapi.UIIsolation
	uiMgr      *uiorigin.Manager

	// startObservability
	timelineSrc   timeline.Sources
	trendCol      *trends.Collector
	trendAnalyzer *trends.Analyzer
	freezeStore   *freeze.Store
	freezer       *freeze.Freezer
	incidentStore *incidents.Store
	probeManager  *probes.Manager
	lineTester    *linetest.Tester
	seriesStore   *series.Store
	shmNow        func() float64
	handoverExtra func() []support.File
	flows         *netflows.Collector
}

func (a *app) onClose(f func()) { a.closers = append(a.closers, f) }

func (a *app) close() {
	for i := len(a.closers) - 1; i >= 0; i-- {
		a.closers[i]()
	}
}
