// Package httpapi stellt den HTTP-Handler des Orchestrators bereit:
// generische REST-Endpunkte plus statisches Ausliefern der UI-Shell.
package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/clusterupdate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/accessrules"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/assetlinks"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/config"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/consoles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostbridge"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/instancemigrate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/organizations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/snapshots"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/storagebackends"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// AppName identifiziert den Orchestrator in /api/v1/info und Logs.
const AppName = "openmediaplatform-orchestrator"

// Version wird in späteren Schritten per ldflags beim Build gesetzt.
var Version = "dev"

// APIStabilityMonths: Vorlauf, mit dem eine stabile Route oder ein Feld darin angekündigt entfällt (docs/api/README.md).
// Einstellbar mit OMP_API_STABILITY_MONTHS; 0 = keine Zusage.
var APIStabilityMonths = 12

// InfoResponse ist der Body von GET /api/v1/info.
type InfoResponse struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// APIStabilityMonths: zugesagter Vorlauf in Monaten (Kap. 154).
	APIStabilityMonths int `json:"apiStabilityMonths"`
}

// NodeLister liefert den zuletzt bekannten Node-Snapshot (implementiert von
// *registry.Store); als Interface gehalten, damit Handler-Tests ohne
// echten Poller auskommen. Get wird vom generischen Parameter-/Methoden-
// Proxy (A8) genutzt, um die API-Basis-URL eines Nodes aufzulösen.
type NodeLister interface {
	List() []registry.NodeView
	Get(id string) (registry.NodeView, bool)
	// PollDuration (S8, docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) — s.
	// handleMetrics in metrics.go.
	PollDuration() time.Duration
}

// EventSubscriber liefert einen Event-Kanal für einen neuen SSE-Client
// und erlaubt zusätzlich das Verteilen synthetischer Events, die nicht
// über NATS laufen (implementiert von *sse.Hub). Broadcast wird bisher
// nur von handleRegisterHost genutzt ("host.registered", S2 —
// docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md): eine neue Host-
// Registrierung soll ohne Poll <1s im hosts-view sichtbar werden.
type EventSubscriber interface {
	Subscribe() (<-chan sse.Event, func())
	Broadcast(sse.Event)
	// ClientCount/TotalDrops (S8, docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md)
	// — s. handleMetrics in metrics.go.
	ClientCount() int
	TotalDrops() uint64
}

// GraphService baut den Flow-Editor-Graphen und führt IS-05-
// Verbindungsänderungen aus (implementiert von *graph.Service).
type GraphService interface {
	Graph(ctx context.Context) graph.Graph
	Connect(ctx context.Context, fromSender, toReceiver string) error
	Disconnect(ctx context.Context, receiverID string) error
}

// LayoutStore persistiert benannte Layout-Blobs (implementiert von
// *layouts.Store) — der Orchestrator kennt deren Struktur nicht, reines
// Opak-Speichern (UMSETZUNG.md B5).
type LayoutStore interface {
	Get(name string) (json.RawMessage, error)
	Put(name string, data json.RawMessage) error
}

// NodeSettingsStore persistiert Node-Typ-weite Einstellungs-Blobs
// (implementiert von *launcher.NodeSettingsStore, Nutzerwunsch
// "Shuffle Presets und Output Groups dynamisch definieren" für
// omp-mxf-player) — anders als LayoutStore kennt der Handler
// (node_settings_handlers.go) den Inhalt sehr wohl (Validierung vor
// dem Schreiben), der Store selbst bleibt aber opak.
type NodeSettingsStore interface {
	Get(nodeType string) (json.RawMessage, error)
	Put(nodeType string, data json.RawMessage) error
}

// SnapshotService erfasst und stellt Szenen wieder her (implementiert
// von *snapshots.Service, UMSETZUNG.md B7).
type SnapshotService interface {
	// nodeIDs leer = klassische, workflow-weite Szene (B7); nicht leer =
	// Node-Preset (§4.6 Punkt 4), s. snapshots.Service.Create-Doku.
	Create(ctx context.Context, label string, nodeIDs []string) (snapshots.Snapshot, error)
	List() ([]snapshots.Snapshot, error)
	Apply(ctx context.Context, id string) (snapshots.ApplyResult, error)
	Delete(id string) error
}

// LauncherService startet/stoppt Node-Instanzen aus dem Katalog —
// lokal (UMSETZUNG.md C8) oder, mit gesetztem hostID, auf einem
// entfernten Host (ARCHITECTURE.md §18.5, UMSETZUNG.md D6 Teil 2)
// (implementiert von *launcher.Launcher).
type LauncherService interface {
	Catalog() []launcher.CatalogEntry
	List() []launcher.Instance
	// LocalGPU: zuletzt gemessene GPU des lokalen Hosts (nil = nicht gemessen).
	LocalGPU() *launcher.LocalGPUSample
	// LocalHost: zuletzt gemessene CPU/RAM/Netz-Last des lokalen Hosts.
	LocalHost() *launcher.LocalHostSample
	// Get (ARCHITECTURE.md §24.1, UMSETZUNG.md C16) — s.
	// handleIssueServiceToken, das über das nur intern (json:"-")
	// gehaltene launcher.Instance.LaunchSecret prüft, ob der Aufrufer
	// tatsächlich die vom Orchestrator gestartete Instanz ist.
	Get(id string) (launcher.Instance, bool)
	Start(nodeType, version, hostID string, extraEnv map[string]string) (launcher.Instance, error)
	// StartLabeled ist Start mit optionalem customLabel (Nutzerwunsch
	// 2026-07-28) — leer heißt automatisch generiertes Label wie bisher.
	StartLabeled(nodeType, version, hostID, customLabel string, extraEnv map[string]string) (launcher.Instance, error)
	// StartPinned (Kapitel 28 Schritt 3): Start aus einer bestimmten Binary-Version, mit den
	// Instanz-Optionen von optionsFrom — s. launcher.Launcher.StartPinned.
	StartPinned(nodeType, version, hostID, customLabel string, extraEnv map[string]string, optionsFrom, pin string) (launcher.Instance, error)
	Stop(id string) error
	// Rename ändert das Label einer Instanz (ID bleibt) — s. handlePatchInstance.
	Rename(id, label string) error
	// TotalRestarts (S8, docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) — s.
	// handleMetrics in metrics.go.
	TotalRestarts() uint64
	// ImportCatalogEntry/RemoveCatalogEntry (§17 Teil 4, docs/END-GOAL-
	// FEATURES.md §17.3d/§17.4) — s. handlePostCatalogEntry/
	// handleDeleteCatalogEntry in launcher_handlers.go.
	ImportCatalogEntry(entry launcher.CatalogEntry) error
	RemoveCatalogEntry(nodeType, version string) error
}

// InstanceMigrator (Kapitel 13 Teil 3, docs/END-GOAL-FEATURES.md §13.4)
// ist die von handleMigrateInstance genutzte Schnittstelle —
// implementiert von *instancemigrate.Service.
// BridgeCleaner entfernt die Host-Brücken einer Instanz beim Löschen (Kapitel 108, *instancemigrate.Service).
type BridgeCleaner interface {
	RemoveBridgesOf(ctx context.Context, instanceID string) int
}

type InstanceMigrator interface {
	MigrateInstance(ctx context.Context, id, targetHostID string) error
	PreviewMigration(ctx context.Context, id, targetHostID string) (instancemigrate.Preview, error)
}

// WorkflowService verwaltet Workflow-Definitionen und führt Bundle-
// Start/-Stop aus (implementiert von *workflows.Service,
// ARCHITECTURE.md §6.2, UMSETZUNG.md D7 Teil 1).
type WorkflowService interface {
	Create(name string, def workflows.Definition, adopt map[string]workflows.RoleRuntime, ownerOrgID string) (workflows.Workflow, error)
	List() ([]workflows.Workflow, error)
	Get(id string) (workflows.Workflow, error)
	// PlanStart: Plan-Vorschau (Hosts, erwarteter Bedarf, Engpass-Warnungen), rein lesend.
	PlanStart(id string) (workflows.StartPlan, error)
	// ResolveInterface: benannte Ausgänge/Eingänge des Workflows mit aktuellen Sender-/Empfänger-IDs (Kap. 88).
	ResolveInterface(id string) (workflows.ResolvedInterface, error)
	// DisconnectInput löst einen Workflow-Eingang (Zuordnung löschen, Quellen abheften).
	DisconnectInput(ctx context.Context, id, input string) (int, error)
	// ConnectInput schaltet Quellen auf einen Workflow-Eingang (Kap. 88).
	ConnectInput(ctx context.Context, id, input string, senderIDs []string, feed *workflows.InterfaceFeed) ([]workflows.ConnectedMember, error)
	Update(id, name string, def workflows.Definition) (workflows.Workflow, error)
	SetFolders(assignments map[string]string) error
	Categories() ([]string, error)
	ChangeCategories(ch workflows.CategoryChange, scope []string) error
	Delete(id string) error
	Start(ctx context.Context, id string) error
	Stop(ctx context.Context, id string, confirm bool) error
	// PinnedDrift: Rollen, deren gespeicherter Startzustand vom Live-Stand abweicht (Warnung vor dem Stop).
	PinnedDrift(id string) ([]string, error)
	// RestartRole (Nutzerwunsch 2026-07-29, mixerLevels-Parameter
	// 2026-08-24) — s. workflows.Service.RestartRole-Doku: startet nur EINE
	// Rolle eines laufenden Workflows neu, optional mit neuem role.Format
	// und/oder role.MixerLevels, statt den ganzen Workflow zu stoppen.
	// mixerLevels==nil lässt den bisherigen Wert unangetastet (Format und
	// MixerLevels werden vom Property-Panel über unabhängige Buttons
	// gesetzt, s. handleRestartWorkflowRole-Doku).
	RestartRole(ctx context.Context, id, role, format string, mixerLevels *int) error
	// MigrateRole (Kapitel 13 Teil 3) — s. workflows.Service.MigrateRole-
	// Doku: bedienerausgelöster Make-before-break-Umzug einer laufenden
	// Rolle auf einen anderen Host (Drag-Umzug im Flow-Editor).
	MigrateRole(ctx context.Context, id, role, targetHostID string) error
	// RearmStandby (Kapitel 100): nach einer Standby-Übernahme einen neuen Standby aufbauen.
	RearmStandby(ctx context.Context, id, role string) error
	// Gehaltener Zustand nach Absturz-Neustart (Kapitel 100, workflows/statehold.go).
	HeldStates(id string) ([]string, error)
	RestoreHeldState(ctx context.Context, id, role string) error
	DiscardHeldState(id, role string) error
	// AdoptInstance: im laufenden Workflow neu gestartete Instanz als Laufzeit-Rolle aufnehmen (Flow-Editor).
	AdoptInstance(id, role, instanceID, nodeID, hostID string) (workflows.Workflow, error)
	Pause(ctx context.Context, id string, confirm bool) error
	Export(id string, includeBindings bool) (workflows.ExportedWorkflow, error)
	Import(exported workflows.ExportedWorkflow, ownerOrgID string) (workflows.Workflow, error)
	// Preview prüft eine Importdatei ohne Wirkung; ImportReplace ersetzt die Definition eines vorhandenen Workflows.
	Preview(exported workflows.ExportedWorkflow, raw []byte) (workflows.ImportReport, error)
	ImportReplace(id string, exported workflows.ExportedWorkflow) (workflows.Workflow, error)
	// FindRoleForNode (Kapitel 12 Teil 4) — s. WorkflowRoleFinder in
	// auth_middleware.go, dieselbe Methode, hier Teil der ohnehin
	// injizierten WorkflowService-Implementierung.
	FindRoleForNode(nodeID string) (workflowID, workflowName, role string, ok bool)
	// PendingMigrations/ConfirmMigration/CancelMigration (D6 Teil 4,
	// ARCHITECTURE.md §6.1 Erweiterung 2026-07-13 Punkt 2, migration.go)
	// — Bedienung der auto-confirm-window-Eskalationsstufe.
	PendingMigrations() []workflows.PendingMigrationView
	ConfirmMigration(workflowID, role string) error
	CancelMigration(workflowID, role string) error
}

// ProcessStoreService liefert Lese-/Verwaltungs-Operationen auf Process-
// Definitionen/-Versionen/-Executions/-HumanTasks (implementiert von
// *process.Store, Kapitel 21 Phase 5 Teil 2) — bewusst getrennt von
// ProcessEngineService (unten): Store und Engine sind zwei
// unterschiedliche konkrete Typen in internal/process, ein einzelnes
// Interface könnte nicht beide gleichzeitig fassen.
type ProcessStoreService interface {
	CreateDefinition(name, description, category, createdBy, ownerOrgID string) (process.ProcessDefinition, error)
	GetDefinition(id string) (process.ProcessDefinition, error)
	ListDefinitions() ([]process.ProcessDefinition, error)
	UpdateDefinitionMeta(id, name, description, category string) (process.ProcessDefinition, error)
	DeleteDefinition(id string) error

	CreateVersion(processDefinitionID string, definition process.Definition, createdBy string) (process.ProcessVersion, error)
	GetVersion(id string) (process.ProcessVersion, error)
	ListVersions(processDefinitionID string) ([]process.ProcessVersion, error)
	PublishVersion(id string) (process.ProcessVersion, error)
	DeprecateVersion(id string) (process.ProcessVersion, error)
	ArchiveVersion(id string) (process.ProcessVersion, error)
	DeleteVersion(id string) error
	SetOperatorAccess(id string, a process.OperatorAccess) (process.ProcessDefinition, error)
	ListOpenHumanTasks() ([]process.HumanTask, error)

	GetExecution(id string) (process.ProcessExecution, error)
	ListExecutions(f process.ExecutionFilter) ([]process.ProcessExecution, error)
	ListStepExecutions(processExecutionID string) ([]process.ProcessStepExecution, error)

	ListHumanTasksByExecution(processExecutionID string) ([]process.HumanTask, error)
	ListHumanTasksByAssignee(assignee string) ([]process.HumanTask, error)
	GetHumanTask(id string) (process.HumanTask, error)
	SetHumanTaskChoice(id string, choice json.RawMessage) error
	AssignHumanTask(id, assignee string) (process.HumanTask, error)
}

// ProcessEngineService startet/steuert ProcessExecutions (implementiert
// von *process.Engine, Kapitel 21 Phase 5 Teil 2). Start kann echte
// externe Wirkung entfalten, sobald die gestartete Version ServiceCall/
// MediaFunction/Script-Schritte enthält (B14, s. docs/decisions.md
// Nachtrag 262/263) — daher VerbAdmin unten, nicht VerbConfigure.
type ProcessEngineService interface {
	Start(params process.CreateExecutionParams) (process.ProcessExecution, error)
	Cancel(executionID string) (process.ProcessExecution, error)
	Pause(executionID string) (process.ProcessExecution, error)
	Resume(executionID string) (process.ProcessExecution, error)
	CompleteHumanTask(humanTaskID string, expectedRowVersion int, status, decision, comment string) (process.HumanTask, error)
	StepTypes() []process.StepType
}

// AssetService verwaltet die Asset/Content-Domäne (implementiert von
// *asset.Store, Kapitel 21 Phase 5 Teil 3) — anders als Process ein
// einzelnes Interface, weil es nur einen konkreten Typ (*asset.Store)
// gibt, keine getrennte Engine.
type AssetService interface {
	CreateAsset(assetType, title, description, createdBy, ownerOrgID string) (asset.Asset, error)
	GetAsset(id string) (asset.Asset, error)
	ListAssets(f asset.AssetFilter) ([]asset.Asset, error)
	// SearchAssets (B11, Kapitel 21 Teil B, Nachtrag 284) — s.
	// asset.Store.SearchAssets-Doku.
	SearchAssets(query string) ([]asset.Asset, error)
	UpdateAssetStatus(id string, expectedRowVersion int, newStatus, updatedBy string) (asset.Asset, error)
	// PurgeDeleted entfernt als gelöscht markierte Assets endgültig (älter als die Frist; 0 = alle).
	PurgeDeleted(olderThan time.Duration) ([]string, error)
	UpdateAssetMetadata(id string, expectedRowVersion int, metadata asset.Metadata, updatedBy string) (asset.Asset, error)

	// Feld-Registry der Asset-Metadaten (Kapitel 78.1).
	ListFields(assetType string) ([]asset.Field, error)
	CreateField(f asset.Field, createdBy string) (asset.Field, error)
	UpdateField(id string, f asset.Field) (asset.Field, error)
	DeleteField(id string) error

	CreateVersion(assetID, parentVersionID, changeReason, createdBy string) (asset.AssetVersion, error)
	GetVersion(id string) (asset.AssetVersion, error)
	ListVersions(assetID string) ([]asset.AssetVersion, error)
	PublishVersion(id string) (asset.AssetVersion, error)
	ArchiveVersion(id string) (asset.AssetVersion, error)

	CreateRepresentation(r asset.Representation) (asset.Representation, error)
	GetRepresentation(id string) (asset.Representation, error)
	ListRepresentations(assetVersionID string) ([]asset.Representation, error)
	DeleteRepresentation(id string) error

	// B12 (Kapitel 21 Teil B, Nachtrag 276): Collections/Beziehungen.
	CreateCollection(title, description, createdBy, ownerOrgID string) (asset.Collection, error)
	GetCollection(id string) (asset.Collection, error)
	ListCollections() ([]asset.Collection, error)
	UpdateCollectionMeta(id, title, description string) (asset.Collection, error)
	DeleteCollection(id string) error
	AddCollectionMember(collectionID, assetID string) error
	RemoveCollectionMember(collectionID, assetID string) error
	ListCollectionMembers(collectionID string) ([]string, error)

	CreateRelationship(fromAssetID, toAssetID, relType, createdBy string) (asset.AssetRelationship, error)
	ListRelationships(assetID string) ([]asset.AssetRelationship, error)
	DeleteRelationship(id string) error
}

// AssetLinkService verknüpft ProcessExecutions mit AssetVersions
// (implementiert von *assetlinks.Store, Kapitel 21 B10, Nachtrag 277)
// — eigenes Interface statt Erweiterung von ProcessStoreService/
// AssetService, da es bewusst KEINER der beiden Domänen gehört (21.2:
// process/asset bleiben getrennt, dieses Paket referenziert beide nur
// per Fremdschlüssel).
type AssetLinkService interface {
	CreateLink(processExecutionID, assetVersionID, role string) (assetlinks.Link, error)
	ListByExecution(processExecutionID string) ([]assetlinks.Link, error)
	ListByAssetVersion(assetVersionID string) ([]assetlinks.Link, error)
	DeleteLink(id string) error
}

// OrganizationService verwaltet Organisationen (implementiert von
// *organizations.Store, Kapitel 21 B14, Nachtrag 283).
type OrganizationService interface {
	Create(name string) (organizations.Organization, error)
	Get(id string) (organizations.Organization, error)
	List() ([]organizations.Organization, error)
	Delete(id string) error
}

// ConsoleResolver löst Rollenbindungen zu Konsolen-Einträgen auf
// (implementiert von *consoles.Resolver, UMSETZUNG.md C13) — eine
// vereinfachte Rollen-Stub-Prüfung, echte Durchsetzung folgt mit D3.
type ConsoleResolver interface {
	Resolve(userID string, nodes []consoles.NodeInfo) (consoles.Result, error)
}

// nodeInfosFrom projiziert den Node-Bestand auf die schmale Teilmenge,
// die consoles.Resolver braucht — hält consoles von registry entkoppelt.
func nodeInfosFrom(nodes NodeLister) []consoles.NodeInfo {
	views := nodes.List()
	infos := make([]consoles.NodeInfo, len(views))
	for i, v := range views {
		infos[i] = consoles.NodeInfo{ID: v.ID, Label: v.Label, InstanceID: v.InstanceID}
	}
	return infos
}

// NewHandler baut den kompletten HTTP-Handler des Orchestrators:
// /healthz, /api/v1/info, /api/v1/auth, /api/v1/nodes, /api/v1/events,
// /api/v1/graph, /api/v1/layouts, /api/v1/snapshots, /api/v1/catalog,
// /api/v1/instances, /api/v1/me/consoles, /api/v1/admin, /api/v1/hosts
// (Remote-Host-Erkennung, ARCHITECTURE.md §18, UMSETZUNG.md D6 Teil 1),
// /api/v1/workflows (Workflow-Bereitstellung & -Verteilung,
// ARCHITECTURE.md §6.2, UMSETZUNG.md D7 Teil 1), /api/v1/placement/advice
// (Resource-Aware Placement, advisory-only, ARCHITECTURE.md §6.1,
// UMSETZUNG.md D6 Teil 3)
// und statisches
// Serving von cfg.UIDir unter / (inkl. SPA-Fallback für die Kiosk-Routen
// /console/<workflowId>/<nodeRoleId>, ARCHITECTURE.md §14). nodeClient
// ist der (ggf. mTLS-fähige, UMSETZUNG.md D3 Teil 1) HTTP-Client für den
// generischen Node-Proxy — nil bedeutet http.DefaultClient.
//
// authSvc/authzStore/auditLogger setzen ARCHITECTURE.md §12 durch
// (UMSETZUNG.md D3 Teil 2): lesende Endpunkte verlangen nur eine gültige
// Anmeldung (authGate.requireAuth), schreibende verlangen zusätzlich das
// passende Verb — node-gescoped (params/methods, requireVerbOnNode) oder
// global auf einer "*"-Bindung (Graph/Layouts/Snapshots/Launcher/Admin,
// requireVerbGlobal, s. §12 Punkt 2: "Katalog-Verwaltung ist eine
// administrative Rolle"). Solange kein Nutzer existiert, bypassed
// authGate jede Prüfung (Bootstrap-Modus) — unverändertes Verhalten
// gegenüber vor D3 Teil 2.
func NewHandler(cfg config.Config, nodes NodeLister, events EventSubscriber, graphSvc GraphService, layoutStore LayoutStore, snapshotSvc SnapshotService, launcherSvc LauncherService, consoleResolver ConsoleResolver, nodeClient *http.Client, authSvc AuthService, authzStore AuthzChecker, auditLogger AuditLogger, auditReader AuditReader, hostRegistry HostRegistry, hostMetrics HostMetricsReader, hostHistory HostHistoryReader, workflowSvc WorkflowService, placementAdvisor PlacementAdvisor, profileStore ProfileReader, placementThresholds placement.Thresholds, nodeSettingsStore NodeSettingsStore, backupSvc BackupService, supervisorClient SupervisorClient, clusterSvc ClusterService, ioPortStore IOPortInventoryStore, logReader LogReader, nodeLogs NodeCallLogger, processStore ProcessStoreService, processEngine ProcessEngineService, assetSvc AssetService, opts ...HandlerOption) http.Handler {
	var options handlerOptions
	for _, opt := range opts {
		opt(&options)
	}
	g := &authGate{auth: authSvc, authz: authzStore, audit: auditLogger, nodes: nodes, workflows: workflowSvc, layouts: layoutStore, bootstrapOpen: cfg.BootstrapOpen, bootstrapToken: cfg.BootstrapToken, support: supportVerifier(options.supportAccess), delegation: options.delegation}

	// Kapitel 13 Teil 3 (docs/END-GOAL-FEATURES.md §13.4) — braucht
	// keinen eigenen NewHandler-Parameter: nodes/launcherSvc/graphSvc
	// sind schon da und erfüllen strukturell die (bewusst kleineren)
	// Interfaces von instancemigrate.
	instanceMigrateSvc := instancemigrate.NewService(nodes, launcherSvc, graphSvc)
	// Kap. 108: Umzug über Hostgrenzen mit Gateway-Brücken statt Sperre (Transport je Host, hostbridge).
	instanceMigrateSvc.SetBridges(&hostbridge.Runner{Launcher: launcherSvc, Nodes: nodes, Ready: hostbridge.FabricsReady(nodeClient)}, hostBridgeCaps(hostRegistry, hostMetrics))
	instanceMigrateSvc.StartBridgeReaper(90*time.Second, 2*time.Minute)
	if mover, ok := options.nodeValues.(instancemigrate.OptionMover); ok {
		instanceMigrateSvc.SetOptionMover(mover)
	}
	// Kap. 100.9: Workflow-Rollen nicht einzeln umziehen; Übergabe-Aufrufe an Nodes mit Token/mTLS.
	if rf, ok := workflowSvc.(instancemigrate.RoleFinder); ok {
		instanceMigrateSvc.SetRoleFinder(rf)
	}
	// Kap. 100: eigenständige Instanzen eines ausgefallenen Hosts ziehen automatisch um (workflows.hostloss_standalone).
	if sw, ok := workflowSvc.(interface {
		SetStandaloneRelocator(workflows.StandaloneRelocator)
	}); ok {
		sw.SetStandaloneRelocator(instanceMigrateSvc)
	}
	if nodeClient != nil {
		instanceMigrateSvc.SetHTTPClient(nodeClient)
	}
	// Sicherheits-Härtung 2026-08-10 (ARCHITECTURE.md §20.4): prozesslokal
	// statt injiziert — reines In-Memory-Rate-Limiting braucht keinen
	// austauschbaren Test-Doppelgänger, der über die ohnehin schon sehr
	// lange NewHandler-Parameterliste gereicht werden müsste (s.
	// auth.LoginLockout-Doku für die Bedrohungsmodell-Begründung).
	loginLockout := auth.NewLoginLockout()

	// S8 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md): ein Zähler pro
	// Prozess, geteilt zwischen der zählenden Middleware (unten,
	// umschließt den ganzen Mux) und /metrics selbst.
	reqCounters := &requestCounters{}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthzHandler(options.busStatus))
	// Versionsstempel — unauthentifiziert wie /healthz (der Supervisor
	// prüft damit nach einem Update, ob der neue Stand läuft).
	mux.HandleFunc("GET /api/v1/version", handleVersion)
	// Fehlercode-Katalog (Kap. 72.8): Code, Titel, Ursache, Lösungsschritte, Erkennungsmuster.
	// Momentaufnahmen „letzte Minuten einfrieren“ (Kap. 72.10): anlegen darf, wer bedient; ansehen, laden und löschen nur ein Administrator
	// (der Inhalt zeigt Meldungen und Zustand des ganzen Systems; ein Support-Zugang darf lesen und laden).
	if options.freezer != nil && options.freezeStore != nil {
		mux.HandleFunc("POST /api/v1/freezes", g.requireVerbGlobal(authz.VerbOperate, handleCreateFreeze(options.freezer)))
		mux.HandleFunc("GET /api/v1/freezes", g.requireVerbGlobal(authz.VerbAdmin, handleListFreezes(options.freezeStore)))
		mux.HandleFunc("GET /api/v1/freezes/{id}/download", g.requireVerbGlobal(authz.VerbAdmin, handleDownloadFreeze(options.freezeStore)))
		mux.HandleFunc("DELETE /api/v1/freezes/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteFreeze(options.freezeStore)))
		mux.HandleFunc("GET /api/v1/freezes/{id}/analysis", g.requireVerbGlobal(authz.VerbAdmin, handleAnalyzeFreeze(options.freezeStore)))
	}
	// Baseline und Trends (Kap. 72.11).
	if options.trends != nil {
		mux.HandleFunc("GET /api/v1/admin/trends", g.requireVerbGlobal(authz.VerbAdmin, handleTrends(options.trends)))
	}
	// Befristeter Support-Zugang (Kap. 72.9).
	if options.supportAccess != nil {
		supportLockout := auth.NewLoginLockout()
		mux.HandleFunc("POST /api/v1/auth/support-login", handleSupportLogin(options.supportAccess, options.domainAudit, supportLockout))
		mux.HandleFunc("GET /api/v1/admin/support-access", g.requireVerbGlobal(authz.VerbAdmin, handleListSupportAccess(options.supportAccess)))
		mux.HandleFunc("POST /api/v1/admin/support-access", g.requireVerbGlobal(authz.VerbAdmin, handleCreateSupportAccess(options.supportAccess, options.domainAudit)))
		mux.HandleFunc("DELETE /api/v1/admin/support-access/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleRevokeSupportAccess(options.supportAccess, options.domainAudit)))
	}
	mux.HandleFunc("GET /api/v1/errorcodes", g.requireAuth(handleErrorCodes))
	mux.HandleFunc("GET /api/v1/admin/is10", g.requireVerbGlobal(authz.VerbAdmin, handleIS10Status(options.is10)))
	mux.HandleFunc("POST /api/v1/admin/is10/initial-tokens", g.requireVerbGlobal(authz.VerbAdmin, handleIS10InitialToken(options.is10)))
	mux.HandleFunc("DELETE /api/v1/admin/is10/clients/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleIS10DeleteClient(options.is10)))
	mux.HandleFunc("POST /api/v1/admin/is10/rotate-key", g.requireVerbGlobal(authz.VerbAdmin, handleIS10RotateKey(options.is10)))
	mux.HandleFunc("GET /api/v1/info", handleInfo)
	mux.HandleFunc("GET /api/v1/openapi.json", g.requireAuth(handleOpenAPI))
	// Bewusst unauthentifiziert wie /healthz (Prometheus-Scraper senden
	// üblicherweise keinen Bearer-Token; Netzwerk-Isolation ist hier die
	// erwartete Absicherung, nicht Anwendungs-Auth) — s. metrics.go.
	mux.HandleFunc("GET /metrics", requireMetricsToken(cfg.MetricsToken, handleMetrics(nodes, events, launcherSvc, reqCounters, combineMetrics(moduleMetrics(options.modules), hostSensorMetrics(hostRegistry, hostMetrics), dbHealthMetrics(options.dbHealth), netMetrics(options.netStats), ptpMetrics(options.ptpView), portMetrics(options.portStats)))))

	// Nachtrag 243: geteilter Quittier-/Maskierstand der Alarme. Lesen für
	// jeden authentifizierten Nutzer, Ändern braucht "operate" (globaler
	// Verb wie Start/Stop-nahe Bedienung; der Audit-Eintrag entsteht in
	// requireVerbGlobal).
	if options.alarmAcks != nil {
		mux.HandleFunc("GET /api/v1/alarms/acks", g.requireAuth(handleListAlarmAcks(options.alarmAcks)))
		mux.HandleFunc("PUT /api/v1/alarms/acks", g.requireVerbGlobal(authz.VerbOperate, handlePutAlarmAck(options.alarmAcks, events)))
		mux.HandleFunc("DELETE /api/v1/alarms/acks", g.requireVerbGlobal(authz.VerbOperate, handleDeleteAlarmAck(options.alarmAcks, events)))
	}

	mux.HandleFunc("POST /api/v1/auth/login", handleLogin(authSvc, auditLogger, loginLockout, loginLimits{ip: auth.NewLoginLockoutN(30), name: auth.NewLoginLockoutN(50)}))
	mux.HandleFunc("POST /api/v1/auth/session", handleSession(authSvc))
	mux.HandleFunc("POST /api/v1/auth/logout", handleLogout())
	// Zugriffsregeln für Quellen/Senken (Sichtbarkeit und Schalten); nil = alles offen
	var access *accessChecker
	if options.accessEngine != nil {
		access = &accessChecker{engine: options.accessEngine, nodes: nodes, tags: options.sourceTags, roles: workflowSvc.FindRoleForNode, authz: authzStore}
	}
	guard := func(wrap func(http.HandlerFunc) http.HandlerFunc, h http.HandlerFunc) http.HandlerFunc {
		if access == nil {
			return h
		}
		return wrap(h)
	}
	mux.HandleFunc("GET /api/v1/auth/whoami", handleWhoami(authSvc, authzStore, g.bootstrapAllowed, supportVerifier(options.supportAccess)))
	mux.HandleFunc("POST /api/v1/auth/users", g.requireVerbGlobal(authz.VerbAdmin, handleCreateUser(authSvc, authzStore)))
	mux.HandleFunc("GET /api/v1/auth/users", g.requireVerbGlobal(authz.VerbAdmin, handleListUsers(authSvc, authzStore, options.groups)))
	mux.HandleFunc("DELETE /api/v1/auth/users/{name}", g.requireVerbGlobal(authz.VerbAdmin, afterDelete(handleDeleteUser(authSvc, authzStore, options.groups), func(r *http.Request) {
		cleanAccessRules(options.accessStore, accessrules.SubjectUser, r.PathValue("name"))
		if options.agent != nil {
			_ = options.agent.Store.RevokeAllOf(r.Context(), r.PathValue("name"))
		}
	})))
	mux.HandleFunc("PUT /api/v1/auth/users/{name}/password", g.requireVerbGlobal(authz.VerbAdmin, handleResetPassword(authSvc)))
	mux.HandleFunc("PUT /api/v1/auth/users/{name}/org", g.requireVerbGlobal(authz.VerbAdmin, handleUpdateUserOrg(authSvc)))
	mux.HandleFunc("POST /api/v1/auth/users/{name}/revoke-sessions", g.requireVerbGlobal(authz.VerbAdmin, afterDelete(handleRevokeSessions(authSvc), func(r *http.Request) {
		if options.agent != nil {
			_ = options.agent.Store.RevokeAllOf(r.Context(), r.PathValue("name"))
		}
	})))

	mux.HandleFunc("GET /api/v1/nodes", g.requireAuth(handleNodes(nodes)))
	mux.HandleFunc("GET /api/v1/workflows/{id}/interface", g.requireAuth(handleWorkflowInterface(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/{id}/interface/inputs/{name}/connect", g.requireVerbGlobal(authz.VerbOperate, guard(func(h http.HandlerFunc) http.HandlerFunc { return access.guardInterfaceConnect(h) }, handleWorkflowInterfaceConnect(workflowSvc))))
	mux.HandleFunc("POST /api/v1/workflows/{id}/interface/inputs/{name}/disconnect", g.requireVerbGlobal(authz.VerbOperate, handleWorkflowInterfaceDisconnect(workflowSvc)))
	mux.HandleFunc("GET /api/v1/workflows/{id}/plan", g.requireAuth(handleWorkflowPlan(workflowSvc)))
	mux.HandleFunc("GET /api/v1/workflows/{id}/drift", g.requireAuth(handleWorkflowDrift(workflowSvc)))
	mux.HandleFunc("GET /api/v1/admin/clients", g.requireVerbGlobal(authz.VerbAdmin, handleAdminClients(events)))
	mux.HandleFunc("POST /api/v1/admin/clients/{id}/disconnect", g.requireVerbGlobal(authz.VerbAdmin, handleAdminClientDisconnect(events, authSvc)))
	mux.HandleFunc("PUT /api/v1/clients/devices", g.requireAuth(handlePutClientDevices(events)))
	mux.HandleFunc("GET /api/v1/events", g.requireAuth(handleEvents(events)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/descriptor", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/descriptor.json", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/params/{name}", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/params/{name}", nodeLogs)))
	cmdMirror, _ := workflowSvc.(CommandMirror) // Kapitel 109 Stufe C: Befehle auch an den Live-Standby
	mux.HandleFunc("PATCH /api/v1/nodes/{id}/params/{name}", g.requireVerbOnNode(authz.VerbOperate, commandMirrorTap(handleNodeProxy(nodes, nodeClient, "/params/{name}", nodeLogs), cmdMirror, nodeClient)))
	mux.HandleFunc("POST /api/v1/nodes/{id}/methods/{name}", g.requireVerbOnNode(authz.VerbOperate, commandMirrorTap(methodObserverTap(handleNodeProxy(nodes, nodeClient, "/methods/{name}", nodeLogs), options.moduleHooks, nodes), cmdMirror, nodeClient)))
	// Plugin-Host (ARCHITECTURE.md §24.4, UMSETZUNG.md C19) — reine
	// Routenregistrierung, keine neue Proxy-Logik: derselbe generische
	// handleNodeProxy wie bei params/methods, gleiche Auth-Abstufung
	// (lesen = requireAuth, schreiben = requireVerbOnNode VerbOperate).
	// Freigabe fremder Plugin-Dateien auf dem Rechner eines Plugin-Hosts (Kapitel 139.7): führt Code aus, deshalb nur
	// Administratoren. Der allgemeine Node-Proxy kennt den Pfad nicht.
	mux.HandleFunc("GET /api/v1/nodes/{id}/plugin-approvals", g.requireVerbGlobal(authz.VerbAdmin, handleNodeProxy(nodes, nodeClient, "/approvals", nodeLogs)))
	mux.HandleFunc("POST /api/v1/nodes/{id}/plugin-approvals", g.requireVerbGlobal(authz.VerbAdmin, handleNodeProxy(nodes, nodeClient, "/approvals", nodeLogs)))
	// Freigaben der Anbindung eines externen Tonpults (Kapitel 143): Fernbedienung, Szenen, Logik — Konfigurationsrecht am Node.
	mux.HandleFunc("POST /api/v1/nodes/{id}/console-access", g.requireVerbOnNode(authz.VerbConfigure, handleNodeProxy(nodes, nodeClient, "/access", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/plugins", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/plugins", nodeLogs)))
	mux.HandleFunc("PATCH /api/v1/nodes/{id}/plugins/{name}", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/plugins/{name}", nodeLogs)))
	// Gefensterte Timeline-Anfrage (C20, ARCHITECTURE.md §24.5) — view-
	// artig wie params/plugins GET, reine Registrierung, keine neue
	// Proxy-Logik (Query-String-Weiterleitung in proxy.go ergänzt).
	mux.HandleFunc("GET /api/v1/nodes/{id}/timeline/window", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/timeline/window", nodeLogs)))
	// Variablen der Child Events (omp-playout-automation): Katalog und Vorschau — lesend, reine
	// Routenregistrierung auf denselben generischen handleNodeProxy (Query-String wird weitergereicht).
	mux.HandleFunc("GET /api/v1/nodes/{id}/variables/catalog", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/variables/catalog", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/variables/preview", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/variables/preview", nodeLogs)))
	// Sammel-Messwerte eines Messgeraet-Nodes (omp-scope, Nachtrag 226) —
	// wie timeline/window daruber nur eine Routenregistrierung auf
	// denselben generischen handleNodeProxy, keine neue Proxy-Logik und
	// keine Sonderbehandlung fuer einen Node-Typ: Nodes ohne diesen
	// Endpunkt antworten schlicht mit 404 aus dem Node selbst. Lesend,
	// daher requireAuth wie params-GET.
	mux.HandleFunc("GET /api/v1/nodes/{id}/measurements", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/measurements", nodeLogs)))
	// Lautheitsverlauf und CSV des Messgeraets (omp-scope): lesend, wie /measurements; Nodes ohne Endpunkt antworten 404.
	mux.HandleFunc("GET /api/v1/nodes/{id}/loudness/history", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/loudness/history", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/loudness.csv", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/loudness.csv", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/ui/manifest.json", g.requireAuth(foreignUIOr(handleNodeProxy(nodes, nodeClient, "/ui/manifest.json", nodeLogs), "manifest", nodes, launcherSvc)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/foreign-ui", g.requireAuth(handleForeignUI(nodes, launcherSvc)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/ui/segue-editor.js", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/ui/segue-editor.js", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/ui/asrun-timeline.js", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/ui/asrun-timeline.js", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/ui/bundle.js", g.requireAuth(foreignUIOr(handleNodeProxy(nodes, nodeClient, "/ui/bundle.js", nodeLogs), "bundle", nodes, launcherSvc)))
	// Node-eigener Vollzustand (`GET`/`POST /state`, bisher NUR vom
	// Snapshot-Service serverseitig direkt gegen node.APIBaseURL genutzt,
	// s. internal/snapshots/nodeclient.go) — Nutzerauftrag 2026-08-20
	// (omp-multiviewer-custom-Layout-Editor): dessen eigenes UI-Bundle
	// muss denselben `/state`-Endpunkt über den Browser erreichen können,
	// was bislang für JEDES Node-UI-Bundle fehlte (reine Lücke, kein
	// Rückbau — Snapshot funktionierte serverseitig immer schon). Gleiche
	// generische `handleNodeProxy`-Maschinerie/Auth-Abstufung wie
	// params/plugins oben (lesen = requireAuth, schreiben =
	// requireVerbOnNode VerbOperate).
	// Segue-Editor (RB7.2): reine Rechnung (Plan) und Lesen von Spitzenwerten einer Mediendatei im Node — verändern nichts,
	// daher requireAuth wie params-GET. Nodes ohne diese Endpunkte antworten 404 aus dem Node selbst.
	mux.HandleFunc("POST /api/v1/nodes/{id}/segue/plan", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/segue/plan", nodeLogs)))
	mux.HandleFunc("POST /api/v1/nodes/{id}/segue/render", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/segue/render", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/segue/audio", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/segue/audio", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/segue/peaks", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/segue/peaks", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/state", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/state", nodeLogs)))
	mux.HandleFunc("POST /api/v1/nodes/{id}/state", g.requireVerbOnNode(authz.VerbOperate, commandMirrorTap(handleNodeProxy(nodes, nodeClient, "/state", nodeLogs), cmdMirror, nodeClient)))
	// Benannte Node-eigene Layouts (Nutzerauftrag 2026-08-20:
	// "mehrere layouts pro multiviewer anlegbar/aufrufbar machen") —
	// bislang nur von omp-multiviewer-custom implementiert, aber wie
	// /state/plugins generisch über handleNodeProxy geroutet (kein
	// Node-Typ-Wissen im Orchestrator, ARCHITECTURE.md §2/§11.1). NICHT
	// zu verwechseln mit dem bestehenden, global gescopten
	// `/api/v1/layouts/{name}` (Flow-Editor-Kachelpositionen,
	// layouts.Store) — unterschiedlicher Pfad-Präfix (`/nodes/{id}/`),
	// unterschiedlicher Anwendungsfall.
	mux.HandleFunc("GET /api/v1/nodes/{id}/layouts", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/layouts", nodeLogs)))
	mux.HandleFunc("POST /api/v1/nodes/{id}/layouts", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/layouts", nodeLogs)))
	mux.HandleFunc("POST /api/v1/nodes/{id}/layouts/{name}/apply", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/layouts/{name}/apply", nodeLogs)))
	mux.HandleFunc("DELETE /api/v1/nodes/{id}/layouts/{name}", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/layouts/{name}", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/stream/{name}", g.requireAuth(handleNodeStreamProxy(nodes, nodeClient)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/stream/{name}/ws", g.requireAuth(handleNodeFramePush(nodes, nodeClient)))
	// Einladungs-Tokens für `omp-webrtc-gateway`s `/whip`/`/whep`
	// (Nutzerwunsch 2026-09-23, "security!") — wie /state/layouts oben
	// generisch über handleNodeProxy geroutet (kein Node-Typ-Wissen im
	// Orchestrator), Tokens selbst kennt/prüft nur der Node. Anlegen/
	// Widerrufen ist "operate" (erteilt/entzieht tatsächlichen
	// Verbindungszugriff), Auflisten/QR-Rendern ändert nichts, verlangt aber ebenfalls operate (s. u.).
	// Die Antworten enthalten die Einladungs-Token (damit lässt sich Bild einspeisen bzw. mithören): nur
	// wer den Node bedienen darf (Kap. 119.1).
	mux.HandleFunc("GET /api/v1/nodes/{id}/invites", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/invites", nodeLogs)))
	mux.HandleFunc("POST /api/v1/nodes/{id}/invites", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/invites", nodeLogs)))
	mux.HandleFunc("DELETE /api/v1/nodes/{id}/invites", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/invites", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/invites/qr", g.requireVerbOnNode(authz.VerbOperate, handleNodeProxy(nodes, nodeClient, "/invites/qr", nodeLogs)))
	// HTTPS-Adresse des Nodes (OMP_HTTPS=1, omp-node-sdk https.rs) — Handy-Kamera-Seite braucht HTTPS.
	mux.HandleFunc("GET /api/v1/nodes/{id}/https-info", g.requireAuth(handleNodeProxy(nodes, nodeClient, "/https-info", nodeLogs)))
	if access != nil {
		mux.HandleFunc("GET /api/v1/access-rules", g.requireVerbGlobal(authz.VerbConfigure, handleListAccessRules(options.accessStore)))
		mux.HandleFunc("POST /api/v1/access-rules", g.requireVerbGlobal(authz.VerbConfigure, handleCreateAccessRule(options.accessStore, options.domainAudit)))
		mux.HandleFunc("PUT /api/v1/access-rules/{id}", g.requireVerbGlobal(authz.VerbConfigure, handleUpdateAccessRule(options.accessStore, options.domainAudit)))
		mux.HandleFunc("DELETE /api/v1/access-rules/{id}", g.requireVerbGlobal(authz.VerbConfigure, handleDeleteAccessRule(options.accessStore, options.domainAudit)))
		mux.HandleFunc("GET /api/v1/access-rules/effective", g.requireVerbGlobal(authz.VerbConfigure, handleEffectiveAccess(access)))
	}
	mux.HandleFunc("GET /api/v1/graph", g.requireAuth(guard(func(h http.HandlerFunc) http.HandlerFunc { return access.filterGraph(h) }, handleGraph(graphSvc))))
	mux.HandleFunc("GET /api/v1/graph/network", g.requireAuth(handleGraphNetwork(hostRegistry, hostMetrics, launcherSvc, placementThresholds)))
	mux.HandleFunc("POST /api/v1/graph/edges", g.requireVerbOnReceiver(authz.VerbOperate, guard(func(h http.HandlerFunc) http.HandlerFunc { return access.guardEdgePost(h) }, handlePostGraphEdge(graphSvc, launcherSvc))))
	// Verbinden über eine MXL-Domain-Grenze: startet bei Bedarf eine Brücke, daher Admin wie jeder Instanzstart.
	if options.mxlDomains != nil {
		bridges := &domainBridges{gs: graphSvc, ls: launcherSvc, ds: options.mxlDomains, nodes: nodes, maint: options.maintenance, audit: options.domainAudit}
		mux.HandleFunc("POST /api/v1/graph/domain-bridges", g.requireVerbGlobal(authz.VerbAdmin, guard(func(h http.HandlerFunc) http.HandlerFunc { return access.guardEdgePost(h) }, handlePostDomainBridge(bridges))))
	}
	mux.HandleFunc("DELETE /api/v1/graph/edges/{id}", g.requireVerbOnReceiver(authz.VerbOperate, guard(func(h http.HandlerFunc) http.HandlerFunc { return access.guardEdgeDelete(h) }, handleDeleteGraphEdge(graphSvc))))
	mux.HandleFunc("GET /api/v1/layouts/{name}", g.requireAuth(handleGetLayout(layoutStore)))
	mux.HandleFunc("PUT /api/v1/layouts/{name}", g.requireVerbGlobal(authz.VerbConfigure, handlePutLayout(layoutStore)))
	mux.HandleFunc("GET /api/v1/snapshots", g.requireAuth(handleListSnapshots(snapshotSvc)))
	mux.HandleFunc("POST /api/v1/snapshots", g.requireVerbGlobal(authz.VerbConfigure, handleCreateSnapshot(snapshotSvc)))
	mux.HandleFunc("POST /api/v1/snapshots/{id}/apply", g.requireVerbGlobal(authz.VerbConfigure, handleApplySnapshot(snapshotSvc)))
	mux.HandleFunc("DELETE /api/v1/snapshots/{id}", g.requireVerbGlobal(authz.VerbConfigure, handleDeleteSnapshot(snapshotSvc)))
	mux.HandleFunc("GET /api/v1/catalog", g.requireAuth(handleCatalog(launcherSvc)))
	mux.HandleFunc("GET /api/v1/schemas/{kind}", g.requireAuth(handleSchema()))
	mux.HandleFunc("POST /api/v1/catalog", g.requireVerbGlobal(authz.VerbAdmin, handlePostCatalogEntry(launcherSvc)))
	mux.HandleFunc("DELETE /api/v1/catalog/{type}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteCatalogEntry(launcherSvc, options.catalogDist)))
	// Kap. 85: Verteilung importierter Microservices auf Hosts
	mux.HandleFunc("GET /api/v1/catalog/distribution", g.requireAuth(handleListCatalogDistribution(options.catalogDist)))
	mux.HandleFunc("POST /api/v1/catalog/{type}/hosts", g.requireVerbGlobal(authz.VerbAdmin, handleDistributeCatalog(options.catalogDist, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/catalog/{type}/hosts", g.requireVerbGlobal(authz.VerbAdmin, handleWithdrawCatalog(options.catalogDist, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/catalog/{type}/hosts/retry", g.requireVerbGlobal(authz.VerbAdmin, handleRetryCatalogDistribution(options.catalogDist)))
	// Kap. 111: Verzeichnis fremder Medienfunktionen
	if options.functionDir != nil {
		mux.HandleFunc("GET /api/v1/function-directory", g.requireVerbGlobal(authz.VerbAdmin, onLeader(clusterSvc, handleFunctionDirectory(options.functionDir))))
		mux.HandleFunc("POST /api/v1/function-directory/sources", g.requireVerbGlobal(authz.VerbAdmin, onLeader(clusterSvc, handleAddFunctionSource(options.functionDir))))
		mux.HandleFunc("DELETE /api/v1/function-directory/sources/{id}", g.requireVerbGlobal(authz.VerbAdmin, onLeader(clusterSvc, handleRemoveFunctionSource(options.functionDir))))
		mux.HandleFunc("POST /api/v1/function-directory/sources/{id}/refresh", g.requireVerbGlobal(authz.VerbAdmin, onLeader(clusterSvc, handleRefreshFunctionSource(options.functionDir))))
		mux.HandleFunc("POST /api/v1/function-directory/imports", g.requireVerbGlobal(authz.VerbAdmin, onLeader(clusterSvc, handleImportFunction(options.functionDir))))
	}
	mux.HandleFunc("GET /api/v1/host-catalog/{id}", handleHostCatalogDownload(options.catalogDist))
	mux.HandleFunc("GET /api/v1/instances", g.requireAuth(handleListInstances(launcherSvc, hostMetrics)))
	mux.HandleFunc("POST /api/v1/instances", g.requireVerbGlobal(authz.VerbAdmin, blockMaintenanceHost(options.maintenance, "hostId", withCostCenter(options.costCenters, "instance", handlePostInstance(launcherSvc, authzStore, ioPortStore, controlPlaneCheck(workflowSvc), options.mxlDomains)))))
	mux.HandleFunc("PATCH /api/v1/instances/{id}", g.requireVerbGlobal(authz.VerbAdmin, handlePatchInstance(launcherSvc, nodes, nodeClient)))
	if options.mxlDomains != nil {
		mux.HandleFunc("POST /api/v1/instances/{id}/domain", g.requireVerbGlobal(authz.VerbAdmin, handleChangeInstanceDomain(launcherSvc, graphSvc, options.mxlDomains, options.nodeValues, options.domainAudit)))
	}
	mux.HandleFunc("POST /api/v1/instances/{id}/restart", g.requireVerbGlobal(authz.VerbAdmin, handleRestartInstance(launcherSvc, workflowSvc, options.nodeValues, instanceMigrateSvc)))
	mux.HandleFunc("DELETE /api/v1/instances/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteInstance(launcherSvc, ioPortStore, instanceMigrateSvc)))
	// Kapitel 13 Teil 3 (docs/END-GOAL-FEATURES.md §13.4) — Drag-Umzug
	// im Flow-Editor für eigenständige (nicht Workflow-gebundene)
	// Instanzen, s. instancemigrate.Service.MigrateInstance-Doku.
	mux.HandleFunc("GET /api/v1/instances/{id}/migrate-preview", g.requireVerbGlobal(authz.VerbAdmin, handleMigratePreview(instanceMigrateSvc)))
	mux.HandleFunc("POST /api/v1/instances/{id}/migrate", g.requireVerbGlobal(authz.VerbAdmin, blockMaintenanceHost(options.maintenance, "targetHostId", handleMigrateInstance(instanceMigrateSvc))))
	mux.HandleFunc("GET /api/v1/me/upcoming", g.requireAuth(handleMeUpcoming(workflowSvc, authzStore, time.Now)))
	mux.HandleFunc("GET /api/v1/features", g.requireAuth(handleListFeatures(options.modules)))
	mux.HandleFunc("GET /api/v1/me/features", g.requireAuth(handleMeFeatures(authzStore)))
	mux.HandleFunc("GET /api/v1/directory", g.requireAuth(handleDirectory(authSvc, options.groups, authzStore)))
	mux.HandleFunc("GET /api/v1/me/tasks", g.requireAuth(handleMeTasks(options.modules, authzStore, processStore, options.groups)))
	mux.HandleFunc("GET /api/v1/me/processes", g.requireAuth(handleMeProcesses(processStore, authzStore)))
	mux.HandleFunc("POST /api/v1/me/processes/{id}/start", g.requireAuth(withCostCenter(options.costCenters, "", handleMeStartProcess(processEngine, processStore, authzStore, options.domainAudit))))
	mux.HandleFunc("PUT /api/v1/process-definitions/{id}/operator-access", g.requireVerbOnProcess(authz.VerbConfigure, processDefFromPath, handleSetOperatorAccess(processStore, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/admin/feature-grants", g.requireVerbGlobal(authz.VerbAdmin, handleListFeatureGrants(authzStore)))
	mux.HandleFunc("POST /api/v1/admin/feature-grants", g.requireVerbGlobal(authz.VerbAdmin, handleCreateFeatureGrant(authzStore, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/admin/feature-grants/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteFeatureGrant(authzStore, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/me/consoles", g.requireAuth(handleMeConsoles(nodes, consoleResolver)))

	// Service-Token-Ausgabe für Control-Plane-Instanzen (ARCHITECTURE.md
	// §24.1, UMSETZUNG.md C16) — bewusst außerhalb von authGate, s.
	// handleIssueServiceToken-Doku (gleiches Prinzip wie
	// POST /api/v1/hosts/register).
	mux.HandleFunc("POST /api/v1/instances/{id}/service-token", handleIssueServiceToken(launcherSvc, authSvc))

	mux.HandleFunc("GET /api/v1/admin/role-bindings", g.requireVerbGlobal(authz.VerbAdmin, handleListRoleBindings(authzStore)))
	mux.HandleFunc("POST /api/v1/admin/role-bindings", g.requireVerbGlobal(authz.VerbAdmin, handleCreateRoleBinding(authzStore)))
	mux.HandleFunc("DELETE /api/v1/admin/role-bindings/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteRoleBinding(authzStore, options.groups)))
	mux.HandleFunc("GET /api/v1/admin/audit-log", g.requireVerbGlobal(authz.VerbAdmin, handleListAuditLog(auditReader)))
	// Kapitel 21 B13 — fachliches Gegenstück zum HTTP-Audit oben, s.
	// domain_audit_handlers.go. Optional wie /api/v1/alarms/acks: fehlt
	// WithDomainAudit (z. B. in bestehenden Tests), bleibt der Endpunkt
	// inaktiv statt mit nil-Reader zu crashen.
	if options.domainAuditR != nil {
		mux.HandleFunc("GET /api/v1/domain-audit-log", g.requireVerbGlobal(authz.VerbAdmin, handleListDomainAuditLog(options.domainAuditR)))
	}
	// ARCHITECTURE.md §25.2/§25.3 (UMSETZUNG.md D19) — zentraler
	// Log-Kanal, gleiches Admin-Gate wie das Audit-Log (Log-Zeilen legen
	// node-/host-übergreifende Betriebsdetails offen).
	mux.HandleFunc("GET /api/v1/logs", g.requireVerbGlobal(authz.VerbAdmin, handleListLogs(logReader)))
	mux.HandleFunc("GET /api/v1/logs/summary", g.requireVerbGlobal(authz.VerbAdmin, handleLogSummary(logReader)))
	// Nutzerwunsch 2026-08-13: Backup/Restore über das Browser-UI.
	// VerbAdmin (nicht Configure) — gleiche Einstufung wie Rollenbindungen/
	// Bootstrap-Tokens, ein vollständiger DB-Dump ist mindestens so
	// sensibel.
	mux.HandleFunc("POST /api/v1/admin/backup", g.requireVerbGlobal(authz.VerbAdmin, handleCreateBackup(backupSvc)))
	mux.HandleFunc("GET /api/v1/admin/backups", g.requireVerbGlobal(authz.VerbAdmin, handleListBackups(backupSvc)))
	mux.HandleFunc("GET /api/v1/admin/backups/{name}", g.requireVerbGlobal(authz.VerbAdmin, handleDownloadBackup(backupSvc)))
	mux.HandleFunc("POST /api/v1/admin/backups/upload", g.requireVerbGlobal(authz.VerbAdmin, handleUploadBackup(backupSvc)))
	mux.HandleFunc("POST /api/v1/admin/restore", g.requireVerbGlobal(authz.VerbAdmin, handleRestore(backupSvc, supervisorClient)))

	// System-Update per Browser-Upload (docs/entwuerfe/ENTWURF-SYSTEM-UPDATE.md).
	// VerbAdmin: ein Update-Paket ist ausführbarer Code.
	mux.HandleFunc("GET /api/v1/admin/updates", g.requireVerbGlobal(authz.VerbAdmin, handleListUpdates(options.updates, options.updateSup, launcherSvc, options.updateDist)))
	mux.HandleFunc("POST /api/v1/admin/updates/upload", g.requireVerbGlobal(authz.VerbAdmin, handleUploadUpdate(options.updates, options.nodeRegistrar(), options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/admin/updates/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteUpdate(options.updates, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/admin/updates/restart-outdated", g.requireVerbGlobal(authz.VerbAdmin, handleRestartOutdated(launcherSvc, workflowSvc, hostMetrics, options.nodeValues, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/admin/updates/{id}/distribute", g.requireVerbGlobal(authz.VerbAdmin, handleDistributeUpdate(options.updates, options.updateDist, options.domainAudit)))
	// Host-Agent-Download: bewusst außerhalb von authGate, Zugriff nur mit Einmal-Token.
	mux.HandleFunc("GET /api/v1/admin/node-versions", g.requireVerbGlobal(authz.VerbAdmin, handleListNodeVersions(options.nodeVersions, launcherSvc)))
	mux.HandleFunc("POST /api/v1/admin/node-versions/rescan", g.requireVerbGlobal(authz.VerbAdmin, handleRescanNodeVersions(options.nodeVersions, launcherSvc, options.domainAudit)))
	mux.HandleFunc("PUT /api/v1/admin/node-versions/{name}/productive", g.requireVerbGlobal(authz.VerbAdmin, handleSetProductiveNodeVersion(options.nodeVersions, launcherSvc, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/admin/node-versions/{name}/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteNodeVersion(options.nodeVersions, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/admin/settings/nodes", g.requireVerbGlobal(authz.VerbAdmin, handleListNodeSettings(options.nodeValues, launcherSvc)))
	mux.HandleFunc("PUT /api/v1/admin/settings/nodes/{type}/{key}", g.requireVerbGlobal(authz.VerbAdmin, handleSetNodeSetting(options.nodeValues, launcherSvc, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/admin/settings/check-path", g.requireVerbGlobal(authz.VerbAdmin, handleCheckPath(launcherSvc)))
	mux.HandleFunc("GET /api/v1/admin/settings/system", g.requireVerbGlobal(authz.VerbAdmin, handleListSystemSettings(options.systemSettings, cfg, options.startupSkipped)))
	mux.HandleFunc("PUT /api/v1/admin/settings/system/{key}", g.requireVerbGlobal(authz.VerbAdmin, handleSetSystemSetting(options.systemSettings, cfg, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/admin/settings/alert-mail", g.requireVerbGlobal(authz.VerbAdmin, handleGetAlertMail(options.alertMail)))
	mux.HandleFunc("PUT /api/v1/admin/settings/alert-mail", g.requireVerbGlobal(authz.VerbAdmin, handlePutAlertMail(options.alertMail, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/admin/settings/alert-mail", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteAlertMail(options.alertMail, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/admin/settings/alert-mail/test", g.requireVerbGlobal(authz.VerbAdmin, handleTestAlertMail(options.alertMail, options.alertStatus)))
	mux.HandleFunc("POST /api/v1/admin/settings/alert-mail/status-preview", g.requireVerbGlobal(authz.VerbAdmin, handleAlertStatusPreview(options.alertStatus)))
	mux.HandleFunc("GET /api/v1/admin/storage-locations", g.requireVerbGlobal(authz.VerbAdmin, handleListLocations(options.locations, options.nodeValues, launcherSvc)))
	mux.HandleFunc("POST /api/v1/admin/storage-locations", g.requireVerbGlobal(authz.VerbAdmin, handleCreateLocation(options.locations, launcherSvc, options.domainAudit)))
	mux.HandleFunc("PUT /api/v1/admin/storage-locations/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleUpdateLocation(options.locations, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/admin/storage-locations/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteLocation(options.locations, options.nodeValues, launcherSvc, options.domainAudit)))
	rolloutMgr := NewRolloutManager()
	mux.HandleFunc("POST /api/v1/admin/node-versions/{name}/rollout", g.requireVerbGlobal(authz.VerbAdmin, handleStartNodeRollout(rolloutMgr, launcherSvc, workflowSvc, instanceMigrateSvc, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/admin/node-versions/{name}/rollout", g.requireVerbGlobal(authz.VerbAdmin, handleGetNodeRollout(rolloutMgr)))
	mux.HandleFunc("GET /api/v1/host-updates/{id}", handleHostUpdateDownload(options.updates, options.updateDist))
	// Cluster-Rolling-Update (Kap. 84): interne Mitglieds-Routen (HMAC) + Admin-API.
	mux.HandleFunc("GET "+clusterupdate.PathInfo, handleMemberInfo(options.clusterRolloutToken, clusterSvc))
	mux.HandleFunc("POST "+clusterupdate.PathFetch, handleMemberFetch(options.clusterRolloutToken, options.updates, options.nodeRegistrar(), clusterSvc))
	mux.HandleFunc("POST "+clusterupdate.PathApply, handleMemberApply(options.clusterRolloutToken, options.updates, options.updateSup, options.nodeRegistrar(), launcherSvc, clusterSvc, options.domainAudit))
	mux.HandleFunc("POST "+clusterupdate.PathAnnounce, handleMemberAnnounce(options.clusterRolloutToken, clusterSvc))
	mux.HandleFunc("GET /api/v1/admin/cluster-rollout", g.requireVerbGlobal(authz.VerbAdmin, handleGetClusterRollout(options.clusterRollout)))
	mux.HandleFunc("POST /api/v1/admin/cluster-rollout", g.requireVerbGlobal(authz.VerbAdmin, handleStartClusterRollout(options.clusterRollout, clusterSvc, options.updates, options.updateBackup, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/admin/cluster-rollout/resume", g.requireVerbGlobal(authz.VerbAdmin, handleClusterRolloutAction(options.clusterRollout, clusterSvc, "resume", options.domainAudit)))
	mux.HandleFunc("POST /api/v1/admin/cluster-rollout/cancel", g.requireVerbGlobal(authz.VerbAdmin, handleClusterRolloutAction(options.clusterRollout, clusterSvc, "cancel", options.domainAudit)))
	mux.HandleFunc("POST /api/v1/admin/updates/{id}/apply", g.requireVerbGlobal(authz.VerbAdmin, handleApplyUpdate(options.updates, options.updateSup, options.updateBackup, options.nodeRegistrar(), launcherSvc, options.domainAudit)))

	// Remote-Host-Erkennung (ARCHITECTURE.md §18, UMSETZUNG.md D6 Teil 1).
	// /register bewusst außerhalb von authGate — s. handleRegisterHost.
	mux.HandleFunc("POST /api/v1/admin/hosts/bootstrap-tokens", g.requireVerbGlobal(authz.VerbAdmin, handleCreateBootstrapToken(hostRegistry)))
	mux.HandleFunc("DELETE /api/v1/admin/hosts/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteHost(hostRegistry, hostMetrics, events)))
	if options.uiIsolation != nil {
		mux.HandleFunc("POST /api/v1/nodes/{id}/ui-grant", g.requireAuth(handleUIGrant(options.uiIsolation, nodes, launcherSvc)))
		mux.HandleFunc("GET /api/v1/ui-origin", g.requireAuth(handleUIOriginInfo(options.uiIsolation)))
	}
	if options.netStats != nil {
		mux.HandleFunc("GET /api/v1/net/redundancy", g.requireAuth(handleNetRedundancy(options.netStats)))
	}
	if options.ptpView != nil {
		mux.HandleFunc("GET /api/v1/net/ptp", g.requireAuth(handleNetPTP(options.ptpView)))
	}
	if options.netFlows != nil {
		mux.HandleFunc("GET /api/v1/net/flows", g.requireVerbGlobal(authz.VerbAdmin, handleNetFlows(options.netFlows)))
	}
	if options.mediaKPI != nil {
		mux.HandleFunc("GET /api/v1/kpi/media", g.requireAuth(handleMediaKPI(options.mediaKPI)))
	}
	if options.dbHealth != nil {
		mux.HandleFunc("GET /api/v1/admin/db-health", g.requireVerbGlobal(authz.VerbAdmin, handleDBHealth(options.dbHealth)))
	}
	mux.HandleFunc("GET /api/v1/admin/profile", g.requireVerbGlobal(authz.VerbAdmin, handleProfile(options.profileName, options.profileFindings)))
	mux.HandleFunc("POST /api/v1/admin/auth/rotate-signing-key", g.requireVerbGlobal(authz.VerbAdmin, handleRotateSigningKey(options.signingKeyRotator, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/admin/hosts/{id}/rotate-key", g.requireVerbGlobal(authz.VerbAdmin, handleRotateHostKey(options.hostKeyRotator, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/admin/hosts/{id}/maintenance", g.requireVerbGlobal(authz.VerbAdmin, handleSetMaintenance(hostRegistry, options.maintenance, true)))
	mux.HandleFunc("DELETE /api/v1/admin/hosts/{id}/maintenance", g.requireVerbGlobal(authz.VerbAdmin, handleSetMaintenance(hostRegistry, options.maintenance, false)))
	mux.HandleFunc("POST /api/v1/hosts/register", handleRegisterHost(hostRegistry, ioPortStore, events))
	mux.HandleFunc("GET /api/v1/admin/restart", g.requireVerbGlobal(authz.VerbAdmin, handleRestartRuns(options.restart, clusterSvc)))
	mux.HandleFunc("GET /api/v1/admin/restart/plan", g.requireVerbGlobal(authz.VerbAdmin, handleRestartPlan(options.restart, clusterSvc, options.clusterRollout, hostRegistry, hostMetrics)))
	mux.HandleFunc("POST /api/v1/admin/restart", g.requireVerbGlobal(authz.VerbAdmin, handleStartRestart(options.restart, clusterSvc, options.clusterRollout, hostRegistry, hostMetrics, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/hosts", g.requireAuth(handleListHosts(hostRegistry, hostMetrics, ioPortStore, options.maintenance)))
	mux.HandleFunc("GET /api/v1/hosts/local", g.requireAuth(handleLocalHost(launcherSvc)))
	mux.HandleFunc("GET /api/v1/hosts/software", g.requireAuth(handleHostSoftware(options.hostSoftware)))
	if options.timeline != nil {
		mux.HandleFunc("GET /api/v1/timeline", g.requireVerbGlobal(authz.VerbAdmin, handleTimeline(options.timeline)))
		mux.HandleFunc("GET /api/v1/timeline/around", g.requireVerbGlobal(authz.VerbAdmin, handleTimelineAround(options.timeline)))
		mux.HandleFunc("POST /api/v1/timeline/marker", g.requireVerbGlobal(authz.VerbOperate, handlePostTimelineMarker(options.timeline, events)))
	}
	// Node-Diagnose (Kap. 72.7): alles zu einem Node an einem Ort; die Pipeline-Anfrage geht an den Node selbst.
	mux.HandleFunc("GET /api/v1/nodes/{id}/why", g.requireVerbOnNode(authz.VerbView, handleNodeWhy(mux, options.timeline, options.shmPercent, options.portHints)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/diagnosis", g.requireVerbOnNode(authz.VerbView, handleNodeDiagnosis(mux, options.timeline)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/diag/pipelines", g.requireVerbOnNode(authz.VerbView, handleNodeProxy(nodes, nodeClient, "/diag/pipelines", nodeLogs)))
	mux.HandleFunc("GET /api/v1/nodes/{id}/diag/frames", g.requireVerbOnNode(authz.VerbView, handleNodeProxy(nodes, nodeClient, "/diag/frames", nodeLogs)))
	hostSysCache := newSysCache(options.hostSysinfo, 20*time.Second)
	// Selbsttest und Support-Paket (Kap. 72): sammeln über den eigenen Router mit den Rechten der aufrufenden Person.
	mux.HandleFunc("GET /api/v1/admin/selftest", g.requireVerbGlobal(authz.VerbAdmin, handleSelftest(mux, cfg.ClusterDataDir, clusterSvc, hostSysCache, options.trends)))
	mux.HandleFunc("GET /api/v1/admin/media-versions", g.requireVerbGlobal(authz.VerbAdmin, handleMediaVersions(mux, hostSysCache)))
	// MXL-Flows der lokalen Domain mit Schreiber-Zuordnung und Rest-Erkennung.
	if options.mxlDomains != nil {
		mux.HandleFunc("GET /api/v1/admin/mxl/domains", g.requireVerbGlobal(authz.VerbAdmin, handleListMXLDomains(options.mxlDomains, launcherSvc)))
		mux.HandleFunc("POST /api/v1/admin/mxl/domains", g.requireVerbGlobal(authz.VerbAdmin, handleCreateMXLDomain(options.mxlDomains, options.domainAudit)))
		mux.HandleFunc("DELETE /api/v1/admin/mxl/domains/{name}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteMXLDomain(options.mxlDomains, launcherSvc, options.domainAudit)))
	}
	if options.incidents != nil {
		changed := func() { events.Broadcast(sse.Event{Type: "incident.changed", Data: json.RawMessage("null")}) }
		mux.HandleFunc("GET /api/v1/incidents", g.requireVerbGlobal(authz.VerbView, handleListIncidents(options.incidents)))
		mux.HandleFunc("POST /api/v1/incidents/{id}/{action}", g.requireVerbGlobal(authz.VerbOperate, handleIncidentAction(options.incidents, options.freezer, options.handoverExtra, changed)))
	}
	if options.series != nil {
		mux.HandleFunc("GET /api/v1/diag/series", g.requireVerbGlobal(authz.VerbAdmin, handleSeries(options.series, options.baseline)))
	}
	if options.lineTest != nil {
		mux.HandleFunc("POST /api/v1/diag/linetest", g.requireVerbGlobal(authz.VerbOperate, handleLineTest(options.lineTest, mux)))
	}
	if options.fit != nil {
		mux.HandleFunc("GET /api/v1/diag/fit", g.requireVerbGlobal(authz.VerbView, handleFit(options.fit)))
	}
	if options.probes != nil {
		mux.HandleFunc("GET /api/v1/diag/probes", g.requireVerbGlobal(authz.VerbView, handleListProbes(options.probes)))
		mux.HandleFunc("POST /api/v1/diag/probes", g.requireVerbGlobal(authz.VerbOperate, handleCreateProbe(options.probes)))
		mux.HandleFunc("DELETE /api/v1/diag/probes/{id}", g.requireVerbGlobal(authz.VerbOperate, handleDeleteProbe(options.probes)))
	}
	if options.flowStates != nil {
		mux.HandleFunc("GET /api/v1/diag/flows", g.requireVerbGlobal(authz.VerbAdmin, handleDiagFlows(options.flowStates, options.portStats)))
	}
	mux.HandleFunc("GET /api/v1/admin/mxl/flows", g.requireVerbGlobal(authz.VerbAdmin, handleMXLFlows(launcherSvc, options.mxlDomains)))
	mux.HandleFunc("POST /api/v1/admin/support/analyze", g.requireVerbGlobal(authz.VerbAdmin, handleAnalyzeUpload()))
	mux.HandleFunc("GET /api/v1/admin/support-bundle", g.requireVerbGlobal(authz.VerbAdmin, handleSupportBundle(mux, cfg.ClusterDataDir, clusterSvc, hostSysCache, nodeBinaryPaths(launcherSvc), options.trends)))
	// Orchestrator-Cluster (ARCHITECTURE.md §19.3, UMSETZUNG.md D12 Teil 1).
	mux.HandleFunc("GET /api/v1/cluster/status", g.requireAuth(handleClusterStatus(clusterSvc)))
	// D12 Teil 2: Laufzeit-Mitgliedschaft — Admin-Verb wie andere
	// sicherheitsrelevante Aktionen (Host-Bootstrap-Tokens, Katalog-Import).
	mux.HandleFunc("POST /api/v1/cluster/join", g.requireVerbGlobal(authz.VerbAdmin, handleClusterJoin(clusterSvc)))
	mux.HandleFunc("POST /api/v1/cluster/emergency-solo", g.requireVerbGlobal(authz.VerbAdmin, handleClusterEmergencySolo(clusterSvc, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/cluster/emergency-solo", g.requireVerbGlobal(authz.VerbAdmin, handleClusterCancelSolo(clusterSvc, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/cluster/members/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleClusterLeave(clusterSvc)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/cards", g.requireAuth(handleHostCards(launcherSvc, ioPortStore)))
	mux.HandleFunc("POST /api/v1/hosts/{id}/cards/manual", g.requireVerbGlobal(authz.VerbAdmin, handleAddManualCard(ioPortStore)))
	mux.HandleFunc("DELETE /api/v1/hosts/{id}/cards/manual/{device}", g.requireVerbGlobal(authz.VerbAdmin, handleRemoveManualCard(ioPortStore)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/metrics/history", g.requireAuth(handleHostMetricsHistory(hostHistory)))

	// Resource-Aware Placement, advisory-only (ARCHITECTURE.md §6.1,
	// UMSETZUNG.md D6 Teil 3) — view-artig wie /api/v1/hosts, kein
	// eigener Verb-Scope, die Engine führt selbst nichts aus.
	mux.HandleFunc("GET /api/v1/placement/advice", g.requireAuth(handleListPlacementAdvice(placementAdvisor)))

	// D6 Teil 4 (ARCHITECTURE.md §6.1 Erweiterung 2026-07-13 Punkt 2):
	// Bedienung laufender auto-confirm-window-Countdowns — gleicher
	// Verb-Scope wie Workflow-Start/-Stop (VerbAdmin: "ein Workflow-Start
	// ist nichts anderes als mehrere gebündelte Instanz-Starts", hier
	// analog für den Rollen-Umzug).
	mux.HandleFunc("GET /api/v1/placement/migrations", g.requireAuth(handleListPendingMigrations(workflowSvc)))
	mux.HandleFunc("POST /api/v1/placement/migrations/{workflowId}/{role}/confirm", g.requireVerbGlobal(authz.VerbAdmin, handleConfirmMigration(workflowSvc)))
	mux.HandleFunc("POST /api/v1/placement/migrations/{workflowId}/{role}/cancel", g.requireVerbGlobal(authz.VerbAdmin, handleCancelMigration(workflowSvc)))

	// Verbrauchsprofile pro Node-Typ, advisory (Kapitel 14 Teil 3,
	// docs/END-GOAL-FEATURES.md §14.3d) — view-artig wie /api/v1/hosts.
	mux.HandleFunc("GET /api/v1/scheduler/resources", g.requireAuth(handleSchedulerResources(hostRegistry, hostMetrics, ioPortStore, profileStore, workflowSvc, launcherSvc, placementThresholds)))
	mux.HandleFunc("GET /api/v1/profiles", g.requireAuth(handleGetProfile(profileStore, hostMetrics, placementThresholds)))

	// Workflow-Bereitstellung & -Verteilung (ARCHITECTURE.md §6.2,
	// UMSETZUNG.md D7 Teil 1). Definieren ist "configure" (wie
	// Graph-Kanten/Layouts/Snapshots), Start/Stop ist "admin" (wie der
	// Instanz-Launcher — ein Workflow-Start ist nichts anderes als
	// mehrere gebündelte Instanz-Starts).
	mux.HandleFunc("GET /api/v1/workflows", g.requireAuth(handleListWorkflows(workflowSvc, launcherSvc)))
	mux.HandleFunc("GET /api/v1/workflows/runs", g.requireAuth(handleWorkflowRuns(options.workflowRuns, workflowSvc)))
	mux.HandleFunc("GET /api/v1/workflows/energy", g.requireAuth(handleWorkflowEnergy(workflowSvc, launcherSvc, hostRegistry, hostMetrics)))
	mux.HandleFunc("GET /api/v1/workflows/{id}", g.requireAuth(handleGetWorkflow(workflowSvc, launcherSvc)))
	mux.HandleFunc("POST /api/v1/workflows", g.requireVerbGlobal(authz.VerbConfigure, handleCreateWorkflow(workflowSvc)))
	mux.HandleFunc("PUT /api/v1/workflows/{id}", g.requireVerbGlobal(authz.VerbConfigure, handleUpdateWorkflow(workflowSvc)))
	mux.HandleFunc("PUT /api/v1/workflow-folders", g.requireVerbGlobal(authz.VerbConfigure, handleSetWorkflowFolders(workflowSvc)))
	mux.HandleFunc("GET /api/v1/workflow-categories", g.requireAuth(handleListWorkflowCategories(workflowSvc)))
	mux.HandleFunc("PUT /api/v1/workflow-categories", g.requireVerbGlobal(authz.VerbConfigure, handleChangeWorkflowCategories(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/{id}/rename-roles", g.requireVerbGlobal(authz.VerbConfigure, handleRenameWorkflowRoles(workflowSvc)))
	mux.HandleFunc("DELETE /api/v1/workflows/{id}", g.requireVerbGlobal(authz.VerbConfigure, handleDeleteWorkflow(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/{id}/start", g.requireVerbGlobal(authz.VerbAdmin, withCostCenter(options.costCenters, "", handleStartWorkflow(workflowSvc))))
	mux.HandleFunc("POST /api/v1/workflows/{id}/stop", g.requireVerbGlobal(authz.VerbAdmin, handleStopWorkflow(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/{id}/pause", g.requireVerbGlobal(authz.VerbAdmin, handlePauseWorkflow(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/{id}/roles/{role}/restart", g.requireVerbGlobal(authz.VerbAdmin, handleRestartWorkflowRole(workflowSvc)))
	mux.HandleFunc("GET /api/v1/workflows/{id}/operations", g.requireAuth(handleWorkflowOperations(workflowSvc)))
	mux.HandleFunc("GET /api/v1/workflows/{id}/state-holds", g.requireAuth(handleWorkflowStateHolds(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/{id}/roles/{role}/state-hold", g.requireVerbGlobal(authz.VerbAdmin, handleWorkflowStateHoldAction(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/{id}/runtime-roles", g.requireVerbGlobal(authz.VerbAdmin, handleWorkflowAdoptInstance(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/{id}/roles/{role}/rearm-standby", g.requireVerbGlobal(authz.VerbAdmin, handleRearmStandby(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/{id}/roles/{role}/migrate", g.requireVerbGlobal(authz.VerbAdmin, blockMaintenanceHost(options.maintenance, "targetHostId", handleMigrateWorkflowRole(workflowSvc))))
	// requireVerbGlobal(VerbConfigure) statt requireAuth (Nutzerwunsch
	// 2026-07-28): der optionale ?includeBindings=true-Parameter (s.
	// handleExportWorkflow) hängt Nutzernamen+Rechte anderer Nutzer an —
	// dieselbe Schwelle wie Import, das ebenfalls VerbConfigure verlangt.
	mux.HandleFunc("GET /api/v1/workflows/templates", g.requireVerbGlobal(authz.VerbConfigure, handleWorkflowTemplates()))
	mux.HandleFunc("GET /api/v1/workflows/{id}/export", g.requireVerbGlobal(authz.VerbConfigure, handleExportWorkflow(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/import", g.requireVerbGlobal(authz.VerbConfigure, handleImportWorkflow(workflowSvc)))
	mux.HandleFunc("POST /api/v1/workflows/import/preview", g.requireVerbGlobal(authz.VerbConfigure, handleImportPreview(workflowSvc)))

	// Process Engine (Kapitel 21 Phase 5 Teil 2, ARCHITECTURE.md
	// Domain-Trennung Process/Workflow, UMSETZUNG.md §6b/21.2) — eigener
	// Namensraum disjunkt von /api/v1/workflows (s. dortige
	// Namenskollisions-Entscheidung). Definieren (Definition/Version
	// anlegen/Metadaten ändern) ist "configure" wie Graph-Kanten/
	// Layouts/Snapshots. Veröffentlichen einer Version UND jede
	// Execution-Aktion sind "admin": ab Veröffentlichung ist eine
	// Version tatsächlich startbar, und ein Start kann über ServiceCall/
	// MediaFunction/Script echte externe Wirkung entfalten (B14, s.
	// docs/decisions.md Nachtrag 262/263 — dieselbe erhöhte Schwelle wie
	// Workflow-Start/-Stop). HumanTask-Aktionen (zuweisen/entscheiden)
	// sind "operate" — eine Bedienhandlung an einem laufenden Prozess,
	// keine Konfigurations- oder Admin-Handlung.
	mux.HandleFunc("GET /api/v1/event-catalog", g.requireAuth(handleEventCatalog()))
	mux.HandleFunc("POST /api/v1/event-catalog/test-filter", g.requireAuth(handleTestTriggerFilter()))
	mux.HandleFunc("GET /api/v1/process-capabilities", g.requireAuth(handleProcessCapabilities(processEngine, options.scriptCommands)))
	// UMSETZUNG.md Kapitel 22 (W1): Introspektion statt roher CLI-
	// Argumente für den `script`-Schritt — reines Leseangebot, daher
	// requireAuth wie process-capabilities (keine "operate"-Handlung).
	mux.HandleFunc("GET /api/v1/tools/ffmpeg/capabilities", g.requireAuth(handleFFmpegCapabilities(options.ffmpegTools)))
	mux.HandleFunc("GET /api/v1/tools/ffmpeg/encoders", g.requireAuth(handleFFmpegList(options.ffmpegTools, "encoders")))
	mux.HandleFunc("GET /api/v1/tools/ffmpeg/decoders", g.requireAuth(handleFFmpegList(options.ffmpegTools, "decoders")))
	mux.HandleFunc("GET /api/v1/tools/ffmpeg/formats", g.requireAuth(handleFFmpegList(options.ffmpegTools, "formats")))
	mux.HandleFunc("GET /api/v1/tools/ffmpeg/pix-fmts", g.requireAuth(handleFFmpegList(options.ffmpegTools, "pix-fmts")))
	mux.HandleFunc("GET /api/v1/tools/ffmpeg/filters", g.requireAuth(handleFFmpegList(options.ffmpegTools, "filters")))
	// Kapitel 23, Schritt 5: globale/dateiübergreifende CLI-Flags aus
	// `-h full` (der in W1 bewusst ausgelassene Scope-Schnitt) — eigene
	// Route statt eines weiteren "kind", da GlobalOption kein `Detail()`-
	// Gegenstück hat (kein `-h global=X` in ffmpeg).
	mux.HandleFunc("GET /api/v1/tools/ffmpeg/global-options", g.requireAuth(handleFFmpegList(options.ffmpegTools, "global-options")))
	mux.HandleFunc("GET /api/v1/tools/ffmpeg/{kind}/{name}", g.requireAuth(handleFFmpegDetail(options.ffmpegTools)))
	mux.HandleFunc("GET /api/v1/process-definitions", g.requireAuth(handleListProcessDefinitions(processStore)))
	mux.HandleFunc("POST /api/v1/process-definitions", g.requireVerbGlobal(authz.VerbConfigure, handleCreateProcessDefinition(processStore, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/process-definitions/{id}", g.requireAuth(handleGetProcessDefinition(processStore)))
	mux.HandleFunc("PUT /api/v1/process-definitions/{id}", g.requireVerbOnProcess(authz.VerbConfigure, processDefFromPath, handleUpdateProcessDefinition(processStore)))
	mux.HandleFunc("DELETE /api/v1/process-definitions/{id}", g.requireVerbOnProcess(authz.VerbConfigure, processDefFromPath, handleDeleteProcessDefinition(processStore, options.domainAudit, func(id string) {
		if options.alertMail != nil {
			if err := options.alertMail.RemoveProcess(id); err != nil {
				slog.Warn("alertmail: Regeln nach Prozess-Löschen nicht aufgeräumt", "process", id, "error", err)
			}
		}
	})))
	mux.HandleFunc("GET /api/v1/process-definitions/{id}/versions", g.requireAuth(handleListProcessVersions(processStore)))
	mux.HandleFunc("POST /api/v1/process-definitions/{id}/versions", g.requireVerbOnProcess(authz.VerbConfigure, processDefFromPath, handleCreateProcessVersion(processStore)))
	mux.HandleFunc("GET /api/v1/process-versions/{id}", g.requireAuth(handleGetProcessVersion(processStore)))
	mux.HandleFunc("POST /api/v1/process-versions/{id}/publish", g.requireVerbOnProcess(authz.VerbAdmin, processDefFromVersionPath(processStore), handlePublishProcessVersion(processStore, options.moduleDeps.Access, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/process-versions/{id}/deprecate", g.requireVerbOnProcess(authz.VerbAdmin, processDefFromVersionPath(processStore), handleDeprecateProcessVersion(processStore, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/process-versions/{id}", g.requireVerbOnProcess(authz.VerbAdmin, processDefFromVersionPath(processStore), handleDeleteProcessVersion(processStore, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/process-versions/{id}/archive", g.requireVerbOnProcess(authz.VerbAdmin, processDefFromVersionPath(processStore), handleArchiveProcessVersion(processStore, options.domainAudit)))

	mux.HandleFunc("GET /api/v1/process-executions", g.requireAuth(handleListProcessExecutions(processStore)))
	mux.HandleFunc("POST /api/v1/process-executions", g.requireVerbOnProcess(authz.VerbAdmin, processDefFromBody, withCostCenter(options.costCenters, "", handleStartProcessExecution(processEngine, processStore, options.moduleDeps.Access, options.domainAudit))))
	mux.HandleFunc("GET /api/v1/process-executions/{id}", g.requireAuth(handleGetProcessExecution(processStore)))
	mux.HandleFunc("GET /api/v1/process-executions/{id}/steps", g.requireAuth(handleListProcessStepExecutions(processStore)))
	mux.HandleFunc("GET /api/v1/process-executions/{id}/human-tasks", g.requireAuth(handleListHumanTasksByExecution(processStore)))
	mux.HandleFunc("POST /api/v1/process-executions/{id}/cancel", g.requireVerbOnProcess(authz.VerbAdmin, processDefFromExecutionPath(processStore), handleCancelProcessExecution(processEngine, processStore, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/process-executions/{id}/pause", g.requireVerbOnProcess(authz.VerbAdmin, processDefFromExecutionPath(processStore), handlePauseProcessExecution(processEngine, processStore)))
	mux.HandleFunc("POST /api/v1/process-executions/{id}/resume", g.requireVerbOnProcess(authz.VerbAdmin, processDefFromExecutionPath(processStore), handleResumeProcessExecution(processEngine, processStore)))

	mux.HandleFunc("GET /api/v1/human-tasks", g.requireAuth(handleListHumanTasksByAssignee(processStore)))
	mux.HandleFunc("GET /api/v1/human-tasks/{id}", g.requireAuth(handleGetHumanTask(processStore)))
	mux.HandleFunc("POST /api/v1/human-tasks/{id}/assign", g.requireTaskActor(processStore, authzStore, options.groups, handleAssignHumanTask(processStore, authzStore, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/human-tasks/{id}/complete", g.requireTaskActor(processStore, authzStore, options.groups, handleCompleteHumanTask(processEngine, processStore, authzStore, options.domainAudit)))

	// Asset/Content-Domäne (Kapitel 21 Phase 5 Teil 3, ARCHITECTURE.md
	// Domain-Trennung Asset/Process). Anlegen (Asset/Version/
	// Representation) ist "configure" (wie Process-Definitionen/
	// -Versionen — Katalog-Pflege, kein Sofortwirkungs-Risiko wie bei
	// Process-Execution-Start). Status-/Metadaten-Änderungen an einem
	// BESTEHENDEN Asset (Lifecycle-Fortschritt: ingesting -> … ->
	// published, B8) sind "operate" — eine redaktionelle Bedienhandlung
	// an existierendem Content, dieselbe Einstufung wie HumanTask-
	// Zuweisen/Entscheiden, nicht Konfiguration des Systems selbst.
	mux.HandleFunc("GET /api/v1/asset-lifecycle", g.requireAuth(handleAssetLifecycle()))
	// Feld-Registry (Kapitel 78.1): lesen darf jeder Angemeldete (die UI braucht sie
	// zum Rendern), pflegen nur Administratoren.
	mux.HandleFunc("GET /api/v1/asset-fields", g.requireAuth(handleListAssetFields(assetSvc)))
	mux.HandleFunc("POST /api/v1/asset-fields", g.requireVerbGlobal(authz.VerbAdmin, handleCreateAssetField(assetSvc, options.domainAudit)))
	mux.HandleFunc("PUT /api/v1/asset-fields/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleUpdateAssetField(assetSvc, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/asset-fields/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteAssetField(assetSvc, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/assets", g.requireAuth(handleListAssets(assetSvc)))
	// B11 (Kapitel 21 Teil B, Nachtrag 284) — "search" ist ein Literal-
	// Segment und gewinnt automatisch gegen das wildcard {id} unten
	// (Go 1.22+-ServeMux-Regel "literal schlägt Wildcard"), Reihenfolge
	// der Registrierung ist daher irrelevant.
	mux.HandleFunc("GET /api/v1/assets/search", g.requireAuth(handleSearchAssets(assetSvc)))
	mux.HandleFunc("POST /api/v1/assets", g.requireVerbGlobal(authz.VerbConfigure, handleCreateAsset(assetSvc, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/assets/{id}", g.requireAuth(handleGetAsset(assetSvc)))
	mux.HandleFunc("POST /api/v1/assets/purge-deleted", g.requireVerbGlobal(authz.VerbAdmin, handlePurgeDeletedAssets(assetSvc, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/assets/{id}/status", g.requireVerbGlobal(authz.VerbOperate, handleUpdateAssetStatus(assetSvc, options.domainAudit)))
	mux.HandleFunc("PUT /api/v1/assets/{id}/metadata", g.requireVerbGlobal(authz.VerbOperate, handleUpdateAssetMetadata(assetSvc)))
	mux.HandleFunc("GET /api/v1/assets/{id}/ebucore", g.requireAuth(handleExportAssetEBUCore(assetSvc)))
	mux.HandleFunc("POST /api/v1/assets/{id}/ebucore", g.requireVerbGlobal(authz.VerbOperate, handleImportAssetEBUCore(assetSvc)))
	mux.HandleFunc("GET /api/v1/assets/{id}/versions", g.requireAuth(handleListAssetVersions(assetSvc)))
	mux.HandleFunc("POST /api/v1/assets/{id}/versions", g.requireVerbGlobal(authz.VerbConfigure, handleCreateAssetVersion(assetSvc, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/asset-versions/{id}", g.requireAuth(handleGetAssetVersion(assetSvc)))
	mux.HandleFunc("POST /api/v1/asset-versions/{id}/publish", g.requireVerbGlobal(authz.VerbConfigure, handlePublishAssetVersion(assetSvc, options.domainAudit)))
	mux.HandleFunc("POST /api/v1/asset-versions/{id}/archive", g.requireVerbGlobal(authz.VerbConfigure, handleArchiveAssetVersion(assetSvc, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/asset-versions/{id}/representations", g.requireAuth(handleListRepresentations(assetSvc)))
	mux.HandleFunc("POST /api/v1/asset-versions/{id}/representations", g.requireVerbGlobal(authz.VerbConfigure, handleCreateRepresentation(assetSvc)))
	mux.HandleFunc("GET /api/v1/representations/{id}", g.requireAuth(handleGetRepresentation(assetSvc)))
	mux.HandleFunc("DELETE /api/v1/representations/{id}", g.requireVerbGlobal(authz.VerbConfigure, handleDeleteRepresentation(assetSvc)))
	// Presigned-Upload-/Download-URLs (Kapitel 21 B5, Nachtrag 280,
	// seit Nachtrag 2026-09-24 über die Storage-Backend-Registry statt
	// eines einzigen fest konfigurierten MinIO). Beide Handler antworten
	// 503, solange `options.storageBackends` nil ist (kein
	// OMP_STORAGE_SECRET_KEY) — kein separater "ist aktiv"-
	// Registrierungs-Zweig nötig wie bei den anderen optionalen Routen,
	// weil dieser Zustand hier eine ehrliche, für den Aufrufer sichtbare
	// Antwort verdient, kein stilles 404. Hochladen ist "configure"
	// (legt neuen Speicherplatz an, wie Representation anlegen),
	// Herunterladen lesend.
	mux.HandleFunc("POST /api/v1/asset-versions/{id}/upload-url", g.requireVerbGlobal(authz.VerbConfigure, handleCreateUploadURL(assetSvc, options.storageBackends)))
	mux.HandleFunc("GET /api/v1/representations/{id}/download-url", g.requireAuth(handleCreateDownloadURL(assetSvc, options.storageBackends)))

	// Storage-Backend-Verwaltung (Nutzerauftrag 2026-09-24: "asset
	// folder should be able to be dynamically added/removed without the
	// need of restart... only super admins may config this... i dont
	// like hidden configs"). Global VerbAdmin ("super admin" in diesem
	// System, dieselbe höchste Stufe wie Organisationen/Nutzer-
	// Verwaltung) — wo Asset-Dateien tatsächlich liegen ist eine
	// Infrastruktur-Entscheidung mit Sicherheits-/Kosten-Tragweite, kein
	// gewöhnliches "configure"-Recht. Optional wie /api/v1/organizations:
	// fehlt `options.storageBackends`, bleiben die Endpunkte inaktiv.
	if options.storageBackends != nil {
		mux.HandleFunc("GET /api/v1/storage-backends", g.requireVerbGlobal(authz.VerbAdmin, handleListStorageBackends(options.storageBackends)))
		mux.HandleFunc("POST /api/v1/storage-backends", g.requireVerbGlobal(authz.VerbAdmin, handleCreateStorageBackend(options.storageBackends, options.domainAudit)))
		mux.HandleFunc("POST /api/v1/storage-backends/test", g.requireVerbGlobal(authz.VerbAdmin, handleTestStorageBackendConnection(options.storageBackends)))
		mux.HandleFunc("GET /api/v1/storage-backends/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleGetStorageBackend(options.storageBackends)))
		mux.HandleFunc("PUT /api/v1/storage-backends/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleUpdateStorageBackend(options.storageBackends, options.domainAudit)))
		mux.HandleFunc("POST /api/v1/storage-backends/{id}/deprecate", g.requireVerbGlobal(authz.VerbAdmin, handleStorageBackendLifecycle(options.storageBackends, options.domainAudit, storagebackends.StatusDeprecated)))
		mux.HandleFunc("POST /api/v1/storage-backends/{id}/reactivate", g.requireVerbGlobal(authz.VerbAdmin, handleStorageBackendLifecycle(options.storageBackends, options.domainAudit, storagebackends.StatusActive)))
		mux.HandleFunc("DELETE /api/v1/storage-backends/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteStorageBackend(options.storageBackends, options.domainAudit)))
	}

	// Collections/Beziehungen (Kapitel 21 B12, Nachtrag 276). Anlegen/
	// Umbenennen/Löschen einer Collection ist "configure" (Katalog-
	// Pflege, wie Asset-/Prozess-Definitionen anlegen) — Mitgliedschaft
	// pflegen und Beziehungen zwischen bestehenden Assets setzen sind
	// "operate" (redaktionelle Bedienhandlung an existierendem Content,
	// gleiche Einstufung wie Asset-Status-Änderungen).
	mux.HandleFunc("GET /api/v1/collections", g.requireAuth(handleListCollections(assetSvc)))
	mux.HandleFunc("POST /api/v1/collections", g.requireVerbGlobal(authz.VerbConfigure, handleCreateCollection(assetSvc, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/collections/{id}", g.requireAuth(handleGetCollection(assetSvc)))
	mux.HandleFunc("PUT /api/v1/collections/{id}", g.requireVerbGlobal(authz.VerbConfigure, handleUpdateCollection(assetSvc, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/collections/{id}", g.requireVerbGlobal(authz.VerbConfigure, handleDeleteCollection(assetSvc, options.domainAudit)))
	mux.HandleFunc("GET /api/v1/collections/{id}/members", g.requireAuth(handleListCollectionMembers(assetSvc)))
	mux.HandleFunc("POST /api/v1/collections/{id}/members", g.requireVerbGlobal(authz.VerbOperate, handleAddCollectionMember(assetSvc, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/collections/{id}/members/{assetId}", g.requireVerbGlobal(authz.VerbOperate, handleRemoveCollectionMember(assetSvc, options.domainAudit)))

	mux.HandleFunc("GET /api/v1/assets/{id}/relationships", g.requireAuth(handleListAssetRelationships(assetSvc)))
	mux.HandleFunc("POST /api/v1/asset-relationships", g.requireVerbGlobal(authz.VerbOperate, handleCreateRelationship(assetSvc, options.domainAudit)))
	mux.HandleFunc("DELETE /api/v1/asset-relationships/{id}", g.requireVerbGlobal(authz.VerbOperate, handleDeleteRelationship(assetSvc, options.domainAudit)))

	// Kapitel 21 B10 (Nachtrag 277) — generische Link-API statt
	// automatischer Erkennung oder neuem Schritt-Typ (Nutzerentscheidung
	// 2026-09-23, UMSETZUNG.md 21.5). Optional wie /api/v1/alarms/acks:
	// fehlt WithAssetLinks, bleiben die Endpunkte inaktiv. Verlinken ist
	// "operate" (gleiche Einstufung wie Execution-Aktionen/Asset-
	// Beziehungen), nicht "configure".
	if options.assetLinks != nil {
		mux.HandleFunc("GET /api/v1/process-executions/{id}/asset-links", g.requireAuth(handleListAssetLinksByExecution(options.assetLinks)))
		mux.HandleFunc("POST /api/v1/process-executions/{id}/asset-links", g.requireVerbGlobal(authz.VerbOperate, handleCreateAssetLink(options.assetLinks, options.domainAudit)))
		mux.HandleFunc("GET /api/v1/asset-versions/{id}/links", g.requireAuth(handleListAssetLinksByVersion(options.assetLinks)))
		mux.HandleFunc("DELETE /api/v1/asset-links/{id}", g.requireVerbGlobal(authz.VerbOperate, handleDeleteAssetLink(options.assetLinks, options.domainAudit)))
	}

	// Organisations-Verwaltung (Kapitel 21 B14, Nachtrag 283) — global
	// gescopt (VerbAdmin, s. organization_handlers.go-Doku), optional wie
	// /api/v1/alarms/acks: fehlt WithOrganizations, bleiben die Endpunkte
	// inaktiv, das Org-Scoping der übrigen Domänen (orgMatches) bleibt
	// unabhängig davon aktiv.
	if options.organizations != nil {
		mux.HandleFunc("GET /api/v1/organizations", g.requireVerbGlobal(authz.VerbAdmin, handleListOrganizations(options.organizations)))
		mux.HandleFunc("POST /api/v1/organizations", g.requireVerbGlobal(authz.VerbAdmin, handleCreateOrganization(options.organizations, options.domainAudit)))
		mux.HandleFunc("GET /api/v1/organizations/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleGetOrganization(options.organizations)))
		mux.HandleFunc("DELETE /api/v1/organizations/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleDeleteOrganization(options.organizations, options.domainAudit)))
	}

	// Gruppenverwaltung (Nutzerauftrag 2026-09-24: gruppenbasierte
	// Rechteverwaltung, auch als Vorbereitung für eine spätere Windows-
	// Active-Directory-Anbindung) — global VerbAdmin, dieselbe Stufe wie
	// Rollenbindungen/Organisationen/Nutzerverwaltung selbst.
	if options.sourceTags != nil {
		mux.HandleFunc("GET /api/v1/sources", g.requireAuth(guard(func(h http.HandlerFunc) http.HandlerFunc { return access.filterSources(h) }, withPortDomain(launcherSvc, true, handleListSources(nodes, options.sourceTags, workflowSvc.FindRoleForNode, options.sourceNamer)))))
		mux.HandleFunc("PUT /api/v1/sources/{senderId}/tags", g.requireVerbGlobal(authz.VerbConfigure, handlePutSourceTags(nodes, options.sourceTags, options.domainAudit)))
		mux.HandleFunc("GET /api/v1/sinks", g.requireAuth(guard(func(h http.HandlerFunc) http.HandlerFunc { return access.filterSinks(h) }, withPortDomain(launcherSvc, false, handleListSinks(nodes, options.sourceTags, workflowSvc.FindRoleForNode)))))
		mux.HandleFunc("PUT /api/v1/sinks/{receiverId}/tags", g.requireVerbGlobal(authz.VerbConfigure, handlePutSinkTags(nodes, options.sourceTags, options.domainAudit)))
	}
	if options.groups != nil {
		mux.HandleFunc("GET /api/v1/groups", g.requireVerbGlobal(authz.VerbAdmin, handleListGroups(options.groups)))
		mux.HandleFunc("POST /api/v1/groups", g.requireVerbGlobal(authz.VerbAdmin, handleCreateGroup(options.groups, options.domainAudit)))
		mux.HandleFunc("GET /api/v1/groups/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleGetGroup(options.groups)))
		mux.HandleFunc("PUT /api/v1/groups/{id}", g.requireVerbGlobal(authz.VerbAdmin, handleUpdateGroup(options.groups, options.domainAudit)))
		mux.HandleFunc("DELETE /api/v1/groups/{id}", g.requireVerbGlobal(authz.VerbAdmin, afterDelete(handleDeleteGroup(options.groups, authzStore, options.domainAudit), func(r *http.Request) {
			cleanAccessRules(options.accessStore, accessrules.SubjectGroup, r.PathValue("id"))
		})))
		mux.HandleFunc("GET /api/v1/groups/{id}/members", g.requireVerbGlobal(authz.VerbAdmin, handleListGroupMembers(options.groups)))
		mux.HandleFunc("POST /api/v1/groups/{id}/members", g.requireVerbGlobal(authz.VerbAdmin, handleAddGroupMember(options.groups, options.domainAudit)))
		mux.HandleFunc("DELETE /api/v1/groups/{id}/members/{username}", g.requireVerbGlobal(authz.VerbAdmin, handleRemoveGroupMember(options.groups, options.domainAudit)))
	}

	// Active-Directory-/LDAP-Anbindung (Nutzerauftrag 2026-11-11): Status, Verbindungstest, Gruppenabbildung (nur Administratoren).
	if options.dirAdmin != nil {
		mux.HandleFunc("GET /api/v1/auth/directory", g.requireVerbGlobal(authz.VerbAdmin, handleDirectoryStatus(options.dirAdmin)))
		mux.HandleFunc("PUT /api/v1/auth/directory", g.requireVerbGlobal(authz.VerbAdmin, handleDirectorySave(options.dirAdmin, options.domainAudit)))
		mux.HandleFunc("POST /api/v1/auth/directory/test", g.requireVerbGlobal(authz.VerbAdmin, handleDirectoryTest(options.dirAdmin)))
	}
	if options.dirMaps != nil {
		mux.HandleFunc("GET /api/v1/auth/directory/mappings", g.requireVerbGlobal(authz.VerbAdmin, handleDirectoryMappings(options.dirMaps)))
		mux.HandleFunc("POST /api/v1/auth/directory/mappings", g.requireVerbGlobal(authz.VerbAdmin, handleDirectoryAddMapping(options.dirMaps, options.domainAudit)))
		mux.HandleFunc("DELETE /api/v1/auth/directory/mappings", g.requireVerbGlobal(authz.VerbAdmin, handleDirectoryRemoveMapping(options.dirMaps, options.domainAudit)))
	}

	mux.HandleFunc("GET /api/v1/modules", g.requireAuth(handleModules(options.modules)))
	mux.HandleFunc("GET /api/v1/slots", g.requireAuth(handleSlots(options.slotSources)))
	// Module (Kapitel 36): melden ihre Routen über die Registry an; abgeschaltete/fehlgeschlagene Module registrieren nichts
	// (404). Ohne Registry (Tests) ändert sich nichts.
	if options.modules != nil {
		options.modules.Mount(moduleRoutes{mux: mux, g: g}, options.moduleDeps)
	}

	// KI-Zugang (Kap. 119): nur mit eingeschaltetem Modul `agentaccess`. Verwaltung und Freigaben nur mit Cookie-Sitzung.
	var aiGuard *agentGuard
	if options.agent != nil {
		a := options.agent
		a.Pseudonyms = agentaccess.NewPseudonyms()
		a.Isolated = options.uiIsolation != nil
		if a.Isolated {
			options.uiIsolation.Strict = true
		}
		aiGuard = &agentGuard{verifier: a.Store, settings: a.Settings, pseudonyms: a.Pseudonyms, limiter: agentaccess.NewLimiter(), names: a.Names, denied: recentSet{window: time.Minute}}
		mux.HandleFunc("GET /api/v1/agent-access", g.humanSession(handleListOwnAgentAccess(a)))
		mux.HandleFunc("POST /api/v1/agent-access", g.humanSession(handleCreateAgentAccess(a, options.domainAudit)))
		mux.HandleFunc("DELETE /api/v1/agent-access/{id}", g.humanSession(handleRevokeAgentAccess(a, options.domainAudit, false)))
		mux.HandleFunc("GET /api/v1/admin/agent-access", g.humanAdmin(handleListAllAgentAccess(a)))
		mux.HandleFunc("DELETE /api/v1/admin/agent-access/{id}", g.humanAdmin(handleRevokeAgentAccess(a, options.domainAudit, true)))
		mux.HandleFunc("GET /api/v1/admin/agent-access/settings", g.humanAdmin(handleGetAgentSettings(a)))
		mux.HandleFunc("PUT /api/v1/admin/agent-access/settings", g.humanAdmin(handlePutAgentSettings(a, options.domainAudit)))
		(&agentProposals{g: g, a: a, workflows: workflowSvc, audit: options.domainAudit}).register(mux)
		(&agentActions{g: g, a: a, launcher: launcherSvc, isolated: options.uiIsolation != nil, audit: options.domainAudit}).register(mux)
	}

	// Dienstzugänge externer Systeme (service_access.go).
	if options.services != nil {
		s := options.services
		mux.HandleFunc("GET /api/v1/admin/service-access", g.humanAdmin(handleListServiceAccess(s)))
		mux.HandleFunc("POST /api/v1/admin/service-access", g.humanAdmin(handleCreateServiceAccess(s, options.domainAudit)))
		mux.HandleFunc("POST /api/v1/admin/service-access/{id}/rotate", g.humanAdmin(handleRotateServiceAccess(s, options.domainAudit)))
		mux.HandleFunc("DELETE /api/v1/admin/service-access/{id}", g.humanAdmin(handleRevokeServiceAccess(s, options.domainAudit)))
	}

	mux.Handle("/", withShellSecurityHeaders(uiFramePort(&options), func() []string { return foreignWebOrigins(launcherSvc) }, func() []string { return NodeHosts(nodes.List()) }, spaFallback(cfg.UIDir, revalidateStatic(http.FileServer(http.Dir(cfg.UIDir))))))
	gated := leaderGate(options.forwarding, clusterSvc, nodes, launcherSvc, localizeEnglish(errorCodeHeader(serviceGate(g, options.services, mux, agentGate(g, aiGuard, mux, supportReadOnly(g, mux))))))
	return countRequests(reqCounters, noStoreForAPI(gated))
}

// spaFallback liefert für die Kiosk-Routen /console/... (ARCHITECTURE.md
// §14: "direkt verlinkbar/bookmarkbar") index.html aus, statt eines
// 404 vom generischen Datei-Server — die Shell selbst wertet
// window.location.pathname client-seitig aus (ui/shell/shell.ts), der
// Orchestrator kennt diese Routen sonst nicht.
func spaFallback(uiDir string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/console/") || r.URL.Path == "/streamdeck-sim" {
			http.ServeFile(w, r, uiDir+"/index.html")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// revalidateStatic zwingt den Browser, das statische UI (index.html,
// design-tokens.css, dist/shell.js) bei jedem Laden per If-Modified-Since
// zu prüfen (304, wenn unverändert). Ohne Cache-Control cacht der Browser
// anhand von Last-Modified heuristisch — nach einem UI-Build sah der
// Nutzer dann die alte Oberfläche bis zum harten Neuladen.
func revalidateStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// noStoreForAPI markiert alle /api/v1/*-Antworten als nicht cachebar.
// Ohne das kann der Browser GET-Antworten (Graph, Nodes, Snapshot-Liste,
// Node-Proxy-Parameter …) je nach Heuristik zwischenspeichern und nach
// einer Änderung veraltete Daten zeigen, bis ein vollständiger Reload
// einen echten Request erzwingt — im Browser bei B7 beobachtet
// (Snapshot-Leiste aktualisierte sich nicht sofort, Parameter-Panel
// zeigte nach einem Apply erst nach erneuter Node-Auswahl den neuen
// Wert). Statisches UI-Serving (/, /dist/…) ist von der Regel
// ausgenommen, da Caching dort unproblematisch/gewünscht ist.
func noStoreForAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// WithBusStatus lässt /healthz melden, ob der Leader am Nachrichtenbus hängt ("bus": "up"/"down"). Ein Host, der den
// Bus verloren hat, fragt das, bevor er sich abgrenzt: ist der Bus selbst ausgefallen, zieht niemand um.
func WithBusStatus(fn func() (busUp, leader bool)) HandlerOption {
	return func(o *handlerOptions) { o.busStatus = fn }
}

func healthzHandler(busStatus func() (bool, bool)) http.HandlerFunc {
	if busStatus == nil {
		return handleHealthz
	}
	return func(w http.ResponseWriter, r *http.Request) {
		body := map[string]string{"status": "ok"}
		// Nur der Leader verlegt Rollen, also zählt nur sein Stand.
		if up, leader := busStatus(); leader {
			body["bus"] = "down"
			if up {
				body["bus"] = "up"
			}
		}
		writeJSON(w, http.StatusOK, body)
	}
}

func handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, InfoResponse{Name: AppName, Version: Version, APIStabilityMonths: APIStabilityMonths})
}

func handleNodes(nodes NodeLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, nodes.List())
	}
}

// handleEvents liefert Bus-Ereignisse und Node-Inventar-Änderungen als
// Server-Sent-Events-Stream (UMSETZUNG.md A6).
func handleEvents(events EventSubscriber) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		var ch <-chan sse.Event
		var cancel func()
		if is, ok := events.(interface {
			SubscribeInfo(sse.ClientInfo) (<-chan sse.Event, func())
		}); ok {
			ci := sse.ClientInfo{RemoteIP: clientIP(r), UserAgent: r.UserAgent(), CID: cleanText(r.URL.Query().Get("cid"), 40)}
			if p, ok := principalFromContext(r); ok {
				ci.User = p.Username
			}
			ch, cancel = is.SubscribeInfo(ci)
		} else {
			ch, cancel = events.Subscribe()
		}
		defer cancel()

		for {
			select {
			case <-r.Context().Done():
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				data, err := ev.Wire()
				if err != nil {
					continue
				}
				fmt.Fprintf(w, "data: %s\n\n", data)
				flusher.Flush()
			}
		}
	}
}

// handleAdminClients listet die verbundenen Browser-Clients (Event-Streams) mit Benutzer.
func handleAdminClients(events EventSubscriber) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list := []sse.ClientInfo{}
		if l, ok := events.(interface{ Clients() []sse.ClientInfo }); ok {
			list = l.Clients()
		}
		writeJSON(w, http.StatusOK, map[string]any{"total": events.ClientCount(), "clients": list})
	}
}

// cleanText kürzt auf max. n Zeichen und entfernt Steuerzeichen (Eingaben des Browsers landen in Listen und Metriken).
func cleanText(v string, n int) string {
	out := make([]rune, 0, len(v))
	for _, c := range v {
		if c < 0x20 || c == 0x7f {
			continue
		}
		out = append(out, c)
		if len(out) >= n {
			break
		}
	}
	return strings.TrimSpace(string(out))
}

func cleanDevices(in []sse.ClientDevice) []sse.ClientDevice {
	out := []sse.ClientDevice{}
	for _, d := range in {
		if len(out) >= 8 {
			break
		}
		if n := cleanText(d.Name, 80); n != "" {
			out = append(out, sse.ClientDevice{Name: n, Simulated: d.Simulated})
		}
	}
	return out
}

// handlePutClientDevices: der Browser meldet seine Bedien-Geräte (MIDI, Stream Deck) für die Admin-Ansicht
// „Verbundene Clients“. Gilt nur für Verbindungen desselben Benutzers.
func handlePutClientDevices(events EventSubscriber) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hub, ok := events.(interface {
			SetDevices(user, cid string, d sse.ClientDevices) bool
		})
		p, authed := principalFromContext(r)
		if !ok || !authed {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var req struct {
			CID        string             `json:"cid"`
			Midi       []sse.ClientDevice `json:"midi"`
			StreamDeck []sse.ClientDevice `json:"streamDeck"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		hub.SetDevices(p.Username, cleanText(req.CID, 40), sse.ClientDevices{Midi: cleanDevices(req.Midi), StreamDeck: cleanDevices(req.StreamDeck)})
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleAdminClientDisconnect trennt einen Client. Mit {"endSessions":true} werden zusätzlich alle Anmeldungen
// seines Benutzers ungültig (revoke-sessions) und dessen Streams getrennt — erst dann kommt der Browser nicht
// von selbst wieder; ohne das baut er den Stream nach wenigen Sekunden neu auf.
func handleAdminClientDisconnect(events EventSubscriber, authSvc AuthService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hub, ok := events.(interface {
			Clients() []sse.ClientInfo
			Kick(string) bool
			KickUser(string) int
		})
		if !ok {
			http.Error(w, "not supported", http.StatusNotImplemented)
			return
		}
		var req struct {
			EndSessions bool `json:"endSessions"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&req)
		}
		id := r.PathValue("id")
		found, user := false, ""
		for _, c := range hub.Clients() {
			if c.ID == id {
				found, user = true, c.User
			}
		}
		if !found {
			http.Error(w, "client not found", http.StatusNotFound)
			return
		}
		if req.EndSessions && user != "" {
			if err := authSvc.RevokeSessions(r.Context(), user); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			hub.KickUser(user)
		} else {
			hub.Kick(id)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// controlPlaneCheck liefert das Prädikat „Node-Typ ist Control-Plane“ des Workflow-Dienstes; ohne Unterstützung (Tests,
// einfache Fakes) gilt kein Typ als Control-Plane.
func controlPlaneCheck(svc any) func(string) bool {
	if c, ok := svc.(interface{ IsControlPlaneNodeType(string) bool }); ok {
		return c.IsControlPlaneNodeType
	}
	return func(string) bool { return false }
}

// moduleMetrics liefert die Metrikzeilen der gemounteten Module (nil ohne Registry).
// combineMetrics hängt mehrere Zusatz-Schreiber hintereinander (nil-Einträge werden übersprungen).
func combineMetrics(fns ...func(io.Writer)) func(io.Writer) {
	return func(w io.Writer) {
		for _, f := range fns {
			if f != nil {
				f(w)
			}
		}
	}
}

func moduleMetrics(reg *module.Registry) func(io.Writer) {
	if reg == nil {
		return nil
	}
	return reg.Metrics
}

// uiFramePort: Port des zweiten Ursprungs für die CSP der Shell (frame-src); leer, wenn die Isolation aus ist.
func uiFramePort(o *handlerOptions) string {
	if o.uiIsolation == nil {
		return ""
	}
	if o.uiIsolation.URLBase != "" {
		if u, err := url.Parse(o.uiIsolation.URLBase); err == nil {
			return "origin:" + u.Scheme + "://" + u.Host
		}
	}
	return o.uiIsolation.Port
}

// supportVerifier macht aus einem nil-Speicher ein nil-Interface (sonst wäre der Wert „nicht nil“ und der Gate fragte einen leeren Speicher).
func supportVerifier(s SupportAccessStore) SupportVerifier {
	if s == nil {
		return nil
	}
	return s
}

// nodeBinaryPaths: Pfade der Programme aller Katalogeinträge mit Prozess-Runner (dedupliziert, Reihenfolge des Katalogs) und PIDs
// der laufenden lokalen Instanzen.
func nodeBinaryPaths(l interface {
	Catalog() []launcher.CatalogEntry
	List() []launcher.Instance
}) func() ([]string, []int) {
	if l == nil {
		return nil
	}
	return func() ([]string, []int) {
		seen := map[string]bool{}
		var out []string
		for _, e := range l.Catalog() {
			if (e.Runner != "" && e.Runner != "process") || len(e.Command) == 0 || seen[e.Command[0]] {
				continue
			}
			seen[e.Command[0]] = true
			out = append(out, e.Command[0])
		}
		var pids []int
		for _, i := range l.List() {
			if i.PID > 0 && !i.Crashed {
				pids = append(pids, i.PID)
			}
		}
		return out, pids
	}
}

// NodeHosts: Rechnernamen der registrierten Nodes (für die frame-src-Regel der Oberflächen).
func NodeHosts(views []registry.NodeView) []string {
	var out []string
	for _, v := range views {
		if u, err := url.Parse(v.APIBaseURL); err == nil && u.Hostname() != "" {
			out = append(out, u.Hostname())
		}
	}
	return out
}
