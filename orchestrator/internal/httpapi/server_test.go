package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/audit"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/backup"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/cluster"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/config"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/consoles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ioports"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/layouts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/profiles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/snapshots"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
	"github.com/infantilo/openmediaplatform/tools/contract-check/checker"
)

// fakeConsoleResolver ist ein einfacher Test-Double für ConsoleResolver
// (UMSETZUNG.md C13) — die meisten bestehenden Handler-Tests interessieren
// sich nicht für Konsolen-Auflösung, deshalb ein leeres Standardergebnis.
type fakeConsoleResolver struct {
	result consoles.Result
	err    error
}

func (f fakeConsoleResolver) Resolve(userID string, nodes []consoles.NodeInfo) (consoles.Result, error) {
	return f.result, f.err
}

// fakeNodeLister ist ein einfacher Test-Double für NodeLister, damit
// Handler-Tests ohne echten Poller/Registry-Client auskommen.
type fakeNodeLister struct {
	nodes        []registry.NodeView
	pollDuration time.Duration
}

func (f fakeNodeLister) List() []registry.NodeView { return f.nodes }

func (f fakeNodeLister) Get(id string) (registry.NodeView, bool) {
	for _, n := range f.nodes {
		if n.ID == id {
			return n, true
		}
	}
	return registry.NodeView{}, false
}

func (f fakeNodeLister) PollDuration() time.Duration { return f.pollDuration }

// fakeEventSubscriber ist ein Test-Double für EventSubscriber, das einen
// vorgegebenen Kanal statt eines echten sse.Hub liefert.
type fakeEventSubscriber struct {
	ch          chan sse.Event
	clientCount int
	totalDrops  uint64
}

func (f fakeEventSubscriber) Subscribe() (<-chan sse.Event, func()) {
	return f.ch, func() {}
}

// Broadcast ist ein No-Op im Test-Double — s. fakeEventPublisher (in
// host_handlers_test.go) für Tests, die tatsächlich prüfen, was
// gebroadcastet wurde.
func (f fakeEventSubscriber) Broadcast(sse.Event) {}

func (f fakeEventSubscriber) ClientCount() int   { return f.clientCount }
func (f fakeEventSubscriber) TotalDrops() uint64 { return f.totalDrops }

// fakeLayoutStore ist ein einfacher In-Memory-Test-Double für LayoutStore.
type fakeLayoutStore struct{ data map[string]json.RawMessage }

func (f fakeLayoutStore) Get(name string) (json.RawMessage, error) {
	if f.data == nil {
		return nil, layouts.ErrNotFound
	}
	data, ok := f.data[name]
	if !ok {
		return nil, layouts.ErrNotFound
	}
	return data, nil
}

func (f fakeLayoutStore) Put(name string, data json.RawMessage) error {
	if !json.Valid(data) {
		return layouts.ErrInvalidJSON
	}
	if f.data != nil {
		f.data[name] = data
	}
	return nil
}

// fakeNodeSettingsStore ist ein einfacher In-Memory-Test-Double für
// NodeSettingsStore (gleiches Muster wie fakeLayoutStore).
type fakeNodeSettingsStore struct{ data map[string]json.RawMessage }

func (f fakeNodeSettingsStore) Get(nodeType string) (json.RawMessage, error) {
	if f.data == nil {
		return nil, launcher.ErrNodeSettingsNotFound
	}
	data, ok := f.data[nodeType]
	if !ok {
		return nil, launcher.ErrNodeSettingsNotFound
	}
	return data, nil
}

func (f fakeNodeSettingsStore) Put(nodeType string, data json.RawMessage) error {
	if !json.Valid(data) {
		return launcher.ErrNodeSettingsInvalidJSON
	}
	if f.data != nil {
		f.data[nodeType] = data
	}
	return nil
}

// fakeBackupSvc — Test-Double für BackupService (Nutzerwunsch
// 2026-08-13: Backup/Restore über das Browser-UI), kein echter
// podman-Aufruf nötig für Handler-Tests.
type fakeBackupSvc struct{}

func (fakeBackupSvc) Create(context.Context) (backup.Result, error) {
	return backup.Result{Name: "omp-fake.sql.gz", Path: "/tmp/omp-fake.sql.gz"}, nil
}

func (fakeBackupSvc) List() ([]string, error) { return []string{"omp-fake.sql.gz"}, nil }

func (fakeBackupSvc) Path(name string) (string, error) { return "/tmp/" + name, nil }

func (fakeBackupSvc) Import(data []byte) (backup.Result, error) {
	return backup.Result{Name: "omp-imported.sql.gz", Path: "/tmp/omp-imported.sql.gz"}, nil
}

// fakeSupervisorClient — Test-Double für SupervisorClient, kein echter
// Supervisor-Prozess nötig für Handler-Tests.
type fakeSupervisorClient struct{ err error }

func (f fakeSupervisorClient) TriggerRestore(context.Context, string) error { return f.err }

// fakeClusterService — Test-Double für ClusterService (D12 Teil 1), fest
// vorgegebener Status statt eines echten *cluster.Node (kein TCP-
// Listener/BoltDB-Log in reinen Handler-Tests nötig).
type fakeClusterService struct {
	status         cluster.Status
	isLeader       bool
	leaderHTTPAddr string
	leaderKnown    bool
	joinErr        error
	leaveErr       error
}

func (f fakeClusterService) Status() cluster.Status            { return f.status }
func (f fakeClusterService) IsLeader() bool                    { return f.isLeader }
func (f fakeClusterService) Join(string, string, string) error { return f.joinErr }
func (f fakeClusterService) Leave(string) error                { return f.leaveErr }
func (f fakeClusterService) LeaderHTTPAddr() (string, bool) {
	return f.leaderHTTPAddr, f.leaderKnown
}

// fakeGraphService ist ein Test-Double für GraphService, das feste
// Rückgaben liefert und aufgezeichnete Connect/Disconnect-Aufrufe
// nachprüfbar macht.
type fakeGraphService struct {
	g             graph.Graph
	connectErr    error
	disconnectErr error

	connectedFrom, connectedTo string
	disconnectedID             string
}

func (f *fakeGraphService) Graph(ctx context.Context) graph.Graph { return f.g }

func (f *fakeGraphService) Connect(ctx context.Context, fromSender, toReceiver string) error {
	f.connectedFrom, f.connectedTo = fromSender, toReceiver
	return f.connectErr
}

func (f *fakeGraphService) Disconnect(ctx context.Context, receiverID string) error {
	f.disconnectedID = receiverID
	return f.disconnectErr
}

// fakeSnapshotService ist ein Test-Double für SnapshotService.
type fakeSnapshotService struct {
	list        []snapshots.Snapshot
	created     snapshots.Snapshot
	createErr   error
	applyResult snapshots.ApplyResult
	applyErr    error
	deleteErr   error
}

func (f fakeSnapshotService) Create(ctx context.Context, label string, nodeIDs []string) (snapshots.Snapshot, error) {
	return f.created, f.createErr
}

func (f fakeSnapshotService) List() ([]snapshots.Snapshot, error) {
	return f.list, nil
}

func (f fakeSnapshotService) Apply(ctx context.Context, id string) (snapshots.ApplyResult, error) {
	return f.applyResult, f.applyErr
}

func (f fakeSnapshotService) Delete(id string) error {
	return f.deleteErr
}

// fakeLauncherService ist ein Test-Double für LauncherService, damit
// Handler-Tests ohne echte Subprozesse auskommen.
type fakeLauncherService struct {
	catalog       []launcher.CatalogEntry
	instances     []launcher.Instance
	started       launcher.Instance
	startErr      error
	stopErr       error
	totalRestarts uint64
	importErr     error
	removeErr     error
}

func (f fakeLauncherService) Catalog() []launcher.CatalogEntry { return f.catalog }

func (f fakeLauncherService) List() []launcher.Instance            { return f.instances }
func (f fakeLauncherService) LocalGPU() *launcher.LocalGPUSample   { return nil }
func (f fakeLauncherService) LocalHost() *launcher.LocalHostSample { return nil }

func (f fakeLauncherService) Get(id string) (launcher.Instance, bool) {
	for _, inst := range f.instances {
		if inst.ID == id {
			return inst, true
		}
	}
	return launcher.Instance{}, false
}

func (f fakeLauncherService) Start(nodeType, version, hostID string, extraEnv map[string]string) (launcher.Instance, error) {
	return f.started, f.startErr
}

func (f fakeLauncherService) StartLabeled(nodeType, version, hostID, customLabel string, extraEnv map[string]string) (launcher.Instance, error) {
	return f.started, f.startErr
}

func (f fakeLauncherService) StartPinned(nodeType, version, hostID, customLabel string, extraEnv map[string]string, optionsFrom, pin string) (launcher.Instance, error) {
	return f.started, f.startErr
}

func (f fakeLauncherService) Stop(id string) error {
	return f.stopErr
}

func (f fakeLauncherService) Rename(id, label string) error { return f.stopErr }

func (f fakeLauncherService) TotalRestarts() uint64 { return f.totalRestarts }

func (f fakeLauncherService) ImportCatalogEntry(entry launcher.CatalogEntry) error {
	return f.importErr
}

func (f fakeLauncherService) RemoveCatalogEntry(nodeType, version string) error { return f.removeErr }

// fakeIOPortStore ist ein Test-Double für IOPortInventoryStore
// (Nutzerfund 2026-08-20, "deklink node crasht immer noch beim start")
// — hält Ports/Claims rein im Speicher, gleiches Muster wie
// workflows.fakeIOPortClaimer (die echte Postgres-Atomarität ist bereits
// in internal/ioports/ioports_test.go verifiziert). Pointer-Receiver
// überall, damit Tests Claim-Aufrufe/Rollback tatsächlich beobachten
// können.
type fakeIOPortStore struct {
	mu      sync.Mutex
	ports   map[string]bool // "hostId/portId" -> frei
	claims  map[string]ioportClaimRecord
	claimed []ioportClaimRecord // Aufrufreihenfolge, für Assertions
}

type ioportClaimRecord struct {
	cardType, direction, hostID, portID, workflowID, role, instanceID string
}

func newFakeIOPortStore(freePorts ...string) *fakeIOPortStore {
	ports := map[string]bool{}
	for _, p := range freePorts {
		ports[p] = true
	}
	return &fakeIOPortStore{ports: ports, claims: map[string]ioportClaimRecord{}}
}

func (f *fakeIOPortStore) SetInventory(hostID string, ports []ioports.Port) error { return nil }
func (f *fakeIOPortStore) ListAllPorts() ([]ioports.Port, error)                  { return nil, nil }
func (f *fakeIOPortStore) ListClaims() ([]ioports.Claim, error)                   { return nil, nil }

func (f *fakeIOPortStore) Claim(cardType, direction, preferredHostID, workflowID, role, instanceID string) (string, string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for key, free := range f.ports {
		if !free {
			continue
		}
		hostID, portID, _ := strings.Cut(key, "/")
		if preferredHostID != "" && hostID != preferredHostID {
			continue
		}
		f.ports[key] = false
		rec := ioportClaimRecord{cardType, direction, hostID, portID, workflowID, role, instanceID}
		f.claims[key] = rec
		f.claimed = append(f.claimed, rec)
		return hostID, portID, true, nil
	}
	return "", "", false, nil
}

func (f *fakeIOPortStore) ClaimPorts(hostID string, portIDs []string, workflowID, role, instanceID string) (bool, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range portIDs {
		if !f.ports[hostID+"/"+id] {
			return false, id, nil
		}
	}
	for _, id := range portIDs {
		key := hostID + "/" + id
		f.ports[key] = false
		rec := ioportClaimRecord{"", "", hostID, id, workflowID, role, instanceID}
		f.claims[key] = rec
		f.claimed = append(f.claimed, rec)
	}
	return true, "", nil
}

func (f *fakeIOPortStore) UpdateInstanceID(workflowID, role, instanceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for key, c := range f.claims {
		if c.workflowID == workflowID && c.role == role {
			c.instanceID = instanceID
			f.claims[key] = c
		}
	}
	return nil
}

func (f *fakeIOPortStore) ReleasePort(hostID, portID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := hostID + "/" + portID
	delete(f.claims, key)
	f.ports[key] = true
	return nil
}

func (f *fakeIOPortStore) ReleaseClaimedByInstance(instanceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for key, c := range f.claims {
		if c.instanceID == instanceID {
			delete(f.claims, key)
			f.ports[key] = true
		}
	}
	return nil
}

func (f *fakeIOPortStore) claimCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.claims)
}

// fakeAuthSvc ist ein Test-Double für AuthService — UserCount 0 im
// Zero-Value (Bootstrap-Bypass, s. authGate.authenticate), damit alle
// bestehenden Handler-Tests oben unverändert das Vor-D3-Verhalten
// (offener Zugriff ohne angelegten Nutzer) prüfen. Tests, die
// tatsächliche Authentifizierung/Autorisierung prüfen, setzen die
// Felder gezielt (s. TestRequireVerb*-Tests unten).
type fakeAuthSvc struct {
	userCount       int
	principal       auth.Principal
	authenticateErr error
	loginToken      string
	loginExpires    time.Time
	loginErr        error
	createdUser     auth.User
	createErr       error
	listedUsers     []auth.User
	listErr         error
	deleteErr       error
	setPasswordErr  error
	updateOrgErr    error
	revokeErr       error
	serviceToken    string
	serviceExpires  time.Time
	serviceTokenErr error
}

func (f fakeAuthSvc) UserCount(ctx context.Context) (int, error) { return f.userCount, nil }

func (f fakeAuthSvc) Authenticate(ctx context.Context, token string) (auth.Principal, error) {
	return f.principal, f.authenticateErr
}

func (f fakeAuthSvc) Login(ctx context.Context, username, password string) (string, time.Time, error) {
	return f.loginToken, f.loginExpires, f.loginErr
}

func (f fakeAuthSvc) CreateUser(ctx context.Context, username, password, orgID string) (auth.User, error) {
	return f.createdUser, f.createErr
}

func (f fakeAuthSvc) ListUsers(ctx context.Context) ([]auth.User, error) {
	return f.listedUsers, f.listErr
}

func (f fakeAuthSvc) DeleteUser(ctx context.Context, username string) error {
	return f.deleteErr
}

func (f fakeAuthSvc) SetPassword(ctx context.Context, username, password string) error {
	return f.setPasswordErr
}

func (f fakeAuthSvc) UpdateUserOrg(ctx context.Context, username, orgID string) error {
	return f.updateOrgErr
}

func (f fakeAuthSvc) RevokeSessions(ctx context.Context, username string) error {
	return f.revokeErr
}

func (f fakeAuthSvc) IssueServiceToken(instanceID string) (string, time.Time, error) {
	return f.serviceToken, f.serviceExpires, f.serviceTokenErr
}

// fakeAuthzSvc ist ein Test-Double für AuthzChecker.
type fakeAuthzSvc struct {
	allowed            bool
	checkErr           error
	workflowAllowed    bool
	checkWorkflowErr   error
	bindings           []authz.Binding
	loadErr            error
	created            authz.Binding
	createErr          error
	deleteErr          error
	deleteBySubjectErr error
}

func (f fakeAuthzSvc) Check(subject, nodeID string, minVerb authz.Verb) (bool, error) {
	return f.allowed, f.checkErr
}

func (f fakeAuthzSvc) CheckWorkflow(subject, workflowID, role string, minVerb authz.Verb) (bool, error) {
	return f.workflowAllowed, f.checkWorkflowErr
}

func (f fakeAuthzSvc) Load() ([]authz.Binding, error) { return f.bindings, f.loadErr }

func (f fakeAuthzSvc) Create(subject, workflowID, nodeID string, verb authz.Verb) (authz.Binding, error) {
	return f.created, f.createErr
}

func (f fakeAuthzSvc) CreateGroupBinding(groupID, workflowID, nodeID string, verb authz.Verb) (authz.Binding, error) {
	return f.created, f.createErr
}

func (f fakeAuthzSvc) Delete(id string) error { return f.deleteErr }

func (f fakeAuthzSvc) DeleteBySubject(username string) error { return f.deleteBySubjectErr }

// fakeAuditSvc implementiert sowohl AuditLogger als auch AuditReader —
// zeichnet Log()-Aufrufe auf, damit Tests sie nachprüfen können.
// lastBefore/lastLimit zeichnen den zuletzt an List() übergebenen
// Cursor auf (S5-Tests in auth_handlers_test.go: prüfen, dass
// handleListAuditLog Query-Parameter korrekt parst/begrenzt und
// durchreicht).
type fakeAuditSvc struct {
	entries []audit.Entry
	listErr error
	logged  []auditLogCall

	lastBefore int64
	lastLimit  int
}

type auditLogCall struct {
	Username, Method, Path, NodeID string
	Status                         int
}

func (f *fakeAuditSvc) Log(username, method, path, nodeID string, status int) {
	f.logged = append(f.logged, auditLogCall{username, method, path, nodeID, status})
}

func (f *fakeAuditSvc) List(before int64, limit int) ([]audit.Entry, error) {
	f.lastBefore, f.lastLimit = before, limit
	return f.entries, f.listErr
}

// fakeHostRegistry ist ein Test-Double für HostRegistry.
type fakeHostRegistry struct {
	token       string
	expiresAt   time.Time
	tokenErr    error
	consumeErr  error
	createdHost hosts.Host
	createErr   error
	list        []hosts.Host
	listErr     error
	deleteErr   error
}

func (f fakeHostRegistry) CreateBootstrapToken(createdBy string, ttl time.Duration) (string, time.Time, error) {
	return f.token, f.expiresAt, f.tokenErr
}

func (f fakeHostRegistry) ConsumeBootstrapToken(token string) error { return f.consumeErr }

func (f fakeHostRegistry) CreateHost(label, hostname string, capabilities []byte) (hosts.Host, error) {
	return f.createdHost, f.createErr
}

func (f fakeHostRegistry) ListHosts() ([]hosts.Host, error) { return f.list, f.listErr }

func (f fakeHostRegistry) DeleteHost(id string) error { return f.deleteErr }

// fakeHostMetrics ist ein Test-Double für HostMetricsReader.
type fakeHostMetrics struct {
	byHost map[string]hosts.Metrics
}

func (f fakeHostMetrics) Get(hostID string) (hosts.Metrics, bool) {
	m, ok := f.byHost[hostID]
	return m, ok
}

type fakeHostHistory struct {
	byHost map[string]hosts.HistoryWindow
}

func (f fakeHostHistory) Window(hostID string, window time.Duration) (hosts.HistoryWindow, bool) {
	w, ok := f.byHost[hostID]
	return w, ok
}

type fakeWorkflowService struct {
	created        workflows.Workflow
	createErr      error
	list           []workflows.Workflow
	listErr        error
	get            workflows.Workflow
	getErr         error
	deleteErr      error
	startErr       error
	stopErr        error
	restartRoleErr error
	migrateRoleErr error
	updated        workflows.Workflow
	updateErr      error
	pauseErr       error
	exported       workflows.ExportedWorkflow
	exportErr      error
	imported       workflows.Workflow
	importErr      error
}

func (f fakeWorkflowService) Create(name string, def workflows.Definition, adopt map[string]workflows.RoleRuntime, ownerOrgID string) (workflows.Workflow, error) {
	return f.created, f.createErr
}

func (f fakeWorkflowService) List() ([]workflows.Workflow, error) { return f.list, f.listErr }

func (f fakeWorkflowService) Get(id string) (workflows.Workflow, error) { return f.get, f.getErr }
func (f fakeWorkflowService) ResolveInterface(id string) (workflows.ResolvedInterface, error) {
	return workflows.ResolvedInterface{WorkflowID: id}, nil
}

func (f fakeWorkflowService) ConnectInput(_ context.Context, _, _ string, _ []string, _ *workflows.InterfaceFeed) ([]workflows.ConnectedMember, error) {
	return nil, nil
}

func (f fakeWorkflowService) DisconnectInput(_ context.Context, _, _ string) (int, error) {
	return 0, nil
}

func (f fakeWorkflowService) PinnedDrift(id string) ([]string, error) { return []string{}, nil }

func (f fakeWorkflowService) PlanStart(id string) (workflows.StartPlan, error) {
	return workflows.StartPlan{WorkflowID: id}, nil
}

func (f fakeWorkflowService) Categories() ([]string, error) { return nil, nil }

func (f fakeWorkflowService) ChangeCategories(workflows.CategoryChange, []string) error { return nil }

func (f fakeWorkflowService) SetFolders(map[string]string) error { return nil }

func (f fakeWorkflowService) Update(id, name string, def workflows.Definition) (workflows.Workflow, error) {
	return f.updated, f.updateErr
}

func (f fakeWorkflowService) Delete(id string) error { return f.deleteErr }

func (f fakeWorkflowService) Start(ctx context.Context, id string) error { return f.startErr }

func (f fakeWorkflowService) Stop(ctx context.Context, id string, confirm bool) error {
	return f.stopErr
}

func (f fakeWorkflowService) RestartRole(ctx context.Context, id, role, format string, mixerLevels *int) error {
	return f.restartRoleErr
}

func (f fakeWorkflowService) RearmStandby(ctx context.Context, id, role string) error { return nil }
func (f fakeWorkflowService) HeldStates(id string) ([]string, error)                  { return []string{"mix"}, nil }
func (f fakeWorkflowService) RestoreHeldState(ctx context.Context, id, role string) error {
	if role != "mix" {
		return workflows.ErrNoHeldState
	}
	return nil
}
func (f fakeWorkflowService) DiscardHeldState(id, role string) error { return nil }
func (f fakeWorkflowService) AdoptInstance(id, role, instanceID, nodeID, hostID string) (workflows.Workflow, error) {
	return workflows.Workflow{ID: id}, nil
}

func (f fakeWorkflowService) MigrateRole(ctx context.Context, id, role, targetHostID string) error {
	return f.migrateRoleErr
}

func (f fakeWorkflowService) Pause(ctx context.Context, id string, confirm bool) error {
	return f.pauseErr
}

func (f fakeWorkflowService) Export(id string, includeBindings bool) (workflows.ExportedWorkflow, error) {
	return f.exported, f.exportErr
}

func (f fakeWorkflowService) Preview(exported workflows.ExportedWorkflow, raw []byte) (workflows.ImportReport, error) {
	return workflows.ImportReport{Name: exported.Name, NewName: exported.Name, CanImport: true, Issues: []workflows.ImportIssue{}}, nil
}

func (f fakeWorkflowService) ImportReplace(id string, exported workflows.ExportedWorkflow) (workflows.Workflow, error) {
	return workflows.Workflow{ID: id, Name: exported.Name}, nil
}

func (f fakeWorkflowService) Import(exported workflows.ExportedWorkflow, ownerOrgID string) (workflows.Workflow, error) {
	return f.imported, f.importErr
}

func (f fakeWorkflowService) FindRoleForNode(nodeID string) (workflowID, workflowName, role string, ok bool) {
	return "", "", "", false
}

func (f fakeWorkflowService) PendingMigrations() []workflows.PendingMigrationView { return nil }

func (f fakeWorkflowService) ConfirmMigration(workflowID, role string) error {
	return workflows.ErrNoPendingMigration
}

func (f fakeWorkflowService) CancelMigration(workflowID, role string) error {
	return workflows.ErrNoPendingMigration
}

type fakePlacementAdvisor struct {
	advice []placement.Advice
}

func (f fakePlacementAdvisor) List() []placement.Advice { return f.advice }

type fakeProfileReader struct {
	snapshots map[[2]string]profiles.Snapshot
}

func (f fakeProfileReader) Get(_ context.Context, nodeType, hostID string) (profiles.Snapshot, bool, error) {
	snap, ok := f.snapshots[[2]string{nodeType, hostID}]
	return snap, ok, nil
}

func TestHandleHealthz(t *testing.T) {
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON body: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("status field = %q, want %q", body["status"], "ok")
	}
}

func TestHandleInfo(t *testing.T) {
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/info", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body InfoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON body: %v", err)
	}
	if body.Name != AppName {
		t.Errorf("name = %q, want %q", body.Name, AppName)
	}
	if body.Version == "" {
		t.Error("version should not be empty")
	}
}

func TestHandleNodes(t *testing.T) {
	lister := fakeNodeLister{nodes: []registry.NodeView{
		{ID: "node-1", Label: "Fake Node", Online: true, Devices: []registry.DeviceView{}, Senders: []registry.SenderView{}, Receivers: []registry.ReceiverView{}},
	}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body []registry.NodeView
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON body: %v", err)
	}
	if len(body) != 1 || body[0].Label != "Fake Node" {
		t.Fatalf("nodes = %+v, want one Fake Node", body)
	}
}

func TestHandleNodesEmptyListSerializesAsEmptyArray(t *testing.T) {
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes", nil))

	if strings.TrimSpace(rec.Body.String()) != "[]" && strings.TrimSpace(rec.Body.String()) != "null" {
		t.Fatalf("body = %q, want JSON array", rec.Body.String())
	}
}

func TestHandleEventsStreamsBroadcastEvents(t *testing.T) {
	ch := make(chan sse.Event, 1)
	ch <- sse.Event{Type: "omp.health.test", Data: []byte(`{"ok":true}`)}

	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: ch}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		h.ServeHTTP(rec, req)
		close(done)
	}()

	time.Sleep(100 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("handler did not return after context cancel")
	}

	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type = %q, want text/event-stream", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "omp.health.test") {
		t.Fatalf("body = %q, want to contain broadcast event type", body)
	}
	if !strings.Contains(body, `"ok":true`) {
		t.Fatalf("body = %q, want to contain event data", body)
	}
}

func TestHandleNodeProxyUIManifestAndBundle(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ui/manifest.json":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"name":"omp-mock-panel","version":"0.1.0","tag":"omp-mock-panel"}`))
		case "/ui/bundle.js":
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte(`customElements.define("omp-mock-panel", class extends HTMLElement {});`))
		default:
			t.Errorf("unexpected proxied path %q", r.URL.Path)
		}
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/ui/manifest.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("manifest status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "omp-mock-panel") {
		t.Fatalf("manifest body = %q, want to contain tag name", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/ui/bundle.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("bundle status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "customElements.define") {
		t.Fatalf("bundle body = %q, want to contain customElements.define", rec.Body.String())
	}
}

func TestHandleNodeProxyDescriptor(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/descriptor.json" {
			t.Errorf("proxied path = %q, want /descriptor.json", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"parameters":[{"name":"gain","type":"number","readonly":false}],"methods":[]}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/descriptor", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "gain") {
		t.Fatalf("body = %q, want to contain proxied descriptor", rec.Body.String())
	}
}

func TestHandleNodeProxyPatchParam(t *testing.T) {
	var gotBody string
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/params/gain" {
			t.Errorf("proxied request = %s %q, want PATCH /params/gain", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"value":-6}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/node-1/params/gain", strings.NewReader(`{"value":-6}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotBody != `{"value":-6}` {
		t.Fatalf("proxied body = %q, want forwarded request body", gotBody)
	}
}

func TestHandleNodeProxyMethod(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/methods/reset" {
			t.Errorf("proxied request = %s %q, want POST /methods/reset", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/nodes/node-1/methods/reset", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

// C19 (ARCHITECTURE.md §24.4, UMSETZUNG.md C19): die Plugin-Host-Routen
// sind reine Registrierungen desselben generischen handleNodeProxy wie
// params/methods — diese beiden Tests belegen, dass die Registrierung
// (Pfad-Templates, {name}-Substitution) korrekt verdrahtet ist, gleiches
// Muster wie TestHandleNodeProxyPatchParam/TestHandleNodeProxyMethod oben.
func TestHandleNodeProxyGetPlugins(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/plugins" {
			t.Errorf("proxied request = %s %q, want GET /plugins", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[{"id":"scte35","label":"SCTE-35","enabled":false,"config":{}}]`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/plugins", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "scte35") {
		t.Fatalf("body = %q, want to contain proxied plugin list", rec.Body.String())
	}
}

func TestHandleNodeProxyPatchPlugin(t *testing.T) {
	var gotBody string
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/plugins/scte35" {
			t.Errorf("proxied request = %s %q, want PATCH /plugins/scte35", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"id":"scte35","label":"SCTE-35","enabled":true,"config":{}}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/node-1/plugins/scte35", strings.NewReader(`{"enabled":true}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotBody != `{"enabled":true}` {
		t.Fatalf("proxied body = %q, want forwarded request body", gotBody)
	}
}

// Nutzerauftrag 2026-08-20 (omp-multiviewer-custom-Layout-Editor):
// `GET/POST /state` waren bislang nur vom Snapshot-Service serverseitig
// direkt gegen node.APIBaseURL erreichbar — reine Lücke für jedes
// Node-eigene UI-Bundle, das seinen eigenen `/state`-Endpunkt über den
// Browser lesen/schreiben will (gleiche generische handleNodeProxy-
// Maschinerie wie params/plugins oben, s. dortige Tests).
func TestHandleNodeProxyGetState(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/state" {
			t.Errorf("proxied request = %s %q, want GET /state", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"state":{"canvasWidth":1920,"canvasHeight":1080,"pips":[]}}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/state", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "canvasWidth") {
		t.Fatalf("body = %q, want to contain proxied state", rec.Body.String())
	}
}

func TestHandleNodeProxyPostState(t *testing.T) {
	var gotBody string
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/state" {
			t.Errorf("proxied request = %s %q, want POST /state", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/node-1/state", strings.NewReader(`{"state":{"pips":[]}}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotBody != `{"state":{"pips":[]}}` {
		t.Fatalf("proxied body = %q, want forwarded request body", gotBody)
	}
}

// Nutzerauftrag 2026-08-20 ("mehrere layouts pro multiviewer anlegbar/
// aufrufbar machen, layouts export/import") — dieselbe generische
// handleNodeProxy-Maschinerie wie /state/plugins oben, hier für die vier
// neuen /layouts-Routen von omp-multiviewer-custom.
func TestHandleNodeProxyGetLayouts(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/layouts" {
			t.Errorf("proxied request = %s %q, want GET /layouts", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"layouts":[{"name":"Regie 1","layout":{"canvasWidth":1920,"canvasHeight":1080,"pips":[]}}]}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/layouts", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Regie 1") {
		t.Fatalf("body = %q, want to contain proxied layout list", rec.Body.String())
	}
}

func TestHandleNodeProxyPostLayouts(t *testing.T) {
	var gotBody string
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/layouts" {
			t.Errorf("proxied request = %s %q, want POST /layouts", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/node-1/layouts", strings.NewReader(`{"name":"Regie 1","layout":{"pips":[]}}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotBody != `{"name":"Regie 1","layout":{"pips":[]}}` {
		t.Fatalf("proxied body = %q, want forwarded request body", gotBody)
	}
}

func TestHandleNodeProxyApplyLayout(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/layouts/Regie 1/apply" {
			t.Errorf("proxied request = %s %q, want POST /layouts/Regie 1/apply", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/node-1/layouts/Regie%201/apply", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestHandleNodeProxyDeleteLayout(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/layouts/Regie 1" {
			t.Errorf("proxied request = %s %q, want DELETE /layouts/Regie 1", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/nodes/node-1/layouts/Regie%201", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

// C20 (ARCHITECTURE.md §24.5, UMSETZUNG.md C20): die Timeline-Window-
// Route ist der erste Konsument, der einen Query-String an den Node
// weiterreicht braucht — dieser Test belegt, dass handleNodeProxy ihn
// tatsächlich durchreicht (proxy.go-Änderung), nicht nur die Route
// selbst erreichbar ist.
func TestHandleNodeProxyGetTimelineWindowForwardsQueryString(t *testing.T) {
	var gotQuery string
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/timeline/window" {
			t.Errorf("proxied request = %s %q, want GET /timeline/window", r.Method, r.URL.Path)
		}
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[{"index":3,"itemId":"item4","startMs":3000,"durationMs":1000,"endMs":4000}]`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/timeline/window?fromIndex=3&count=10", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotQuery != "fromIndex=3&count=10" {
		t.Fatalf("proxied query = %q, want %q", gotQuery, "fromIndex=3&count=10")
	}
	if !strings.Contains(rec.Body.String(), "item4") {
		t.Fatalf("body = %q, want to contain proxied timeline entry", rec.Body.String())
	}
}

func TestHandleNodeProxyWithoutQueryStringUnaffected(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("proxied query = %q, want empty (no query on the incoming request)", r.URL.RawQuery)
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"value":1}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/params/gain", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestHandleNodeProxyUnknownNodeReturns404(t *testing.T) {
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/does-not-exist/descriptor", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// TestHandleNodeStreamProxy (K4, docs/END-GOAL-FEATURES.md Kapitel 10
// Entscheidungssitzung Punkt 5): der generische Stream-Proxy löst
// zuerst "name" als Node-Parameter auf (zweiter Test-Server, simuliert
// den regulären Node-API-Port), behandelt den Wert als URL und
// streamt DANACH von einem zweiten, unabhängigen Server (simuliert
// z. B. `preview.rs`s eigenen zweiten Port) durch — der Aufrufer sieht
// nur die Orchestrator-URL, nie die tatsächliche Stream-Server-Adresse.
func TestHandleNodeStreamProxy(t *testing.T) {
	streamServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/preview" {
			t.Errorf("stream path = %q, want /preview", r.URL.Path)
		}
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		w.Write([]byte("--frame\r\nfake jpeg bytes\r\n"))
	}))
	defer streamServer.Close()

	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/params/previewUrl" {
			t.Errorf("param path = %q, want /params/previewUrl", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"value":%q}`, streamServer.URL+"/preview")
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/stream/previewUrl", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "multipart/x-mixed-replace; boundary=frame" {
		t.Fatalf("Content-Type = %q, want the stream server's own type", ct)
	}
	if !strings.Contains(rec.Body.String(), "fake jpeg bytes") {
		t.Fatalf("body = %q, want it to contain the streamed bytes", rec.Body.String())
	}
}

func TestHandleNodeStreamProxyUnknownParamReturns404(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unknown parameter", http.StatusNotFound)
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/stream/levelsUrl", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHandleNodeStreamProxyEmptyValueReturns404(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"value":""}`))
	}))
	defer nodeServer.Close()

	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, lister, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/stream/previewUrl", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (node has no preview configured)", rec.Code)
	}
}

func TestHandleNodeStreamProxyUnknownNodeReturns404(t *testing.T) {
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/does-not-exist/stream/previewUrl", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHandleGraph(t *testing.T) {
	svc := &fakeGraphService{g: graph.Graph{
		Nodes: []graph.Node{{ID: "node-1", Label: "Node 1"}},
		Edges: []graph.Edge{{ID: "recv-1", FromSender: "send-1", ToReceiver: "recv-1", State: "active"}},
	}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, svc, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/graph", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body graph.Graph
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(body.Edges) != 1 || body.Edges[0].FromSender != "send-1" {
		t.Fatalf("edges = %+v, want one edge from send-1", body.Edges)
	}
}

func TestHandlePostGraphEdge(t *testing.T) {
	svc := &fakeGraphService{g: graph.Graph{Nodes: []graph.Node{{ID: "n1", Outputs: []graph.Port{{ID: "send-1"}}}}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, svc, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/graph/edges", strings.NewReader(`{"from":"send-1","to":"recv-1"}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if svc.connectedFrom != "send-1" || svc.connectedTo != "recv-1" {
		t.Fatalf("Connect called with (%q, %q), want (send-1, recv-1)", svc.connectedFrom, svc.connectedTo)
	}
}

func TestHandlePostGraphEdgeUnknownReceiverReturns404(t *testing.T) {
	svc := &fakeGraphService{g: graph.Graph{Nodes: []graph.Node{{ID: "n1", Outputs: []graph.Port{{ID: "send-1"}}}}}, connectErr: graph.ErrUnknownReceiver}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, svc, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/graph/edges", strings.NewReader(`{"from":"send-1","to":"nope"}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHandleDeleteGraphEdge(t *testing.T) {
	svc := &fakeGraphService{}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, svc, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/graph/edges/recv-1", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if svc.disconnectedID != "recv-1" {
		t.Fatalf("Disconnect called with %q, want recv-1", svc.disconnectedID)
	}
}

func TestHandleGetLayoutNotFound(t *testing.T) {
	store := fakeLayoutStore{data: map[string]json.RawMessage{}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, store, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/layouts/default", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHandlePutThenGetLayoutRoundTrips(t *testing.T) {
	store := fakeLayoutStore{data: map[string]json.RawMessage{}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, store, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	body := `{"positions":{"node-1":{"x":1,"y":2}},"groups":{}}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/layouts/default", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/layouts/default", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != body {
		t.Errorf("GET body = %s, want %s", rec.Body.String(), body)
	}
}

func TestHandlePutLayoutInvalidJSONReturns400(t *testing.T) {
	store := fakeLayoutStore{data: map[string]json.RawMessage{}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, store, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/layouts/default", strings.NewReader("not json")))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHandleListSnapshots(t *testing.T) {
	svc := fakeSnapshotService{list: []snapshots.Snapshot{{ID: "s1", Label: "Szene 1"}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, svc, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/snapshots", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body []snapshots.Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(body) != 1 || body[0].Label != "Szene 1" {
		t.Fatalf("snapshots = %+v, want one Szene 1", body)
	}
}

func TestHandleCreateSnapshot(t *testing.T) {
	svc := fakeSnapshotService{created: snapshots.Snapshot{ID: "s1", Label: "Szene 1"}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, svc, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/snapshots", strings.NewReader(`{"label":"Szene 1"}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body snapshots.Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.ID != "s1" {
		t.Fatalf("snapshot = %+v, want ID s1", body)
	}
}

func TestHandleApplySnapshot(t *testing.T) {
	svc := fakeSnapshotService{applyResult: snapshots.ApplyResult{Errors: []string{}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, svc, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/snapshots/s1/apply", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body snapshots.ApplyResult
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(body.Errors) != 0 {
		t.Fatalf("errors = %v, want none", body.Errors)
	}
}

func TestHandleApplySnapshotUnknownReturns404(t *testing.T) {
	svc := fakeSnapshotService{applyErr: snapshots.ErrNotFound}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, svc, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/snapshots/does-not-exist/apply", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestAPIResponsesAreNotCached(t *testing.T) {
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes", nil))

	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}

func TestStaticUIServingIsNotForcedNoStore(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatalf("failed to write placeholder index.html: %v", err)
	}
	h := NewHandler(config.Config{UIDir: dir}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := rec.Header().Get("Cache-Control"); got == "no-store" {
		t.Error("static UI serving should not be forced to no-store")
	}
}

func TestStaticUIServing(t *testing.T) {
	dir := t.TempDir()
	const html = "<html><body>OpenMediaPlatform UI-Platzhalter</body></html>"
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(html), 0o644); err != nil {
		t.Fatalf("failed to write placeholder index.html: %v", err)
	}

	h := NewHandler(config.Config{UIDir: dir}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(strings.ToLower(rec.Body.String()), "<html") {
		t.Fatalf("body does not contain <html>: %q", rec.Body.String())
	}
}

func TestHandleCatalog(t *testing.T) {
	svc := fakeLauncherService{catalog: []launcher.CatalogEntry{
		{Type: "omp-source", Label: "Source", Runner: "process", Command: []string{"bin"}},
	}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/catalog", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body []launcher.CatalogEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(body) != 1 || body[0].Type != "omp-source" {
		t.Fatalf("catalog = %+v, want one omp-source entry", body)
	}
}

func TestHandlePostCatalogEntry(t *testing.T) {
	svc := fakeLauncherService{}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/catalog", strings.NewReader(`{"type":"acme-widget","runner":"podman","image":"example.com/acme/widget:1.0","vendor":"Acme","softwareVersion":"1.0","license":"MIT"}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var body launcher.CatalogEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.Type != "acme-widget" {
		t.Fatalf("entry = %+v, want type acme-widget", body)
	}
}

// TestHandlePostCatalogEntryAdmissionFailureReturns422 prüft, dass ein
// abgelehnter Admission-Check (§17 Teil 4) den vollständigen
// checker.Result-Report im Response-Body mitliefert, nicht nur "422" —
// der Import-Nutzer muss sehen können, woran es lag (s.
// writeCatalogImportError-Doku).
func TestHandlePostCatalogEntryAdmissionFailureReturns422(t *testing.T) {
	svc := fakeLauncherService{importErr: &launcher.ErrAdmissionCheckFailed{Results: []checker.Result{
		{Name: "IS-04-Registrierung", Status: checker.StatusFail, Detail: "nicht gefunden"},
	}}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/catalog", strings.NewReader(`{"type":"acme-widget","runner":"podman","image":"example.com/acme/widget:1.0","vendor":"Acme","softwareVersion":"1.0","license":"MIT"}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422, body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "IS-04-Registrierung") {
		t.Fatalf("body = %s, want it to contain the failed check name", rec.Body.String())
	}
}

func TestHandlePostCatalogEntryDuplicateTypeReturns409(t *testing.T) {
	svc := fakeLauncherService{importErr: launcher.ErrCatalogTypeExists}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/catalog", strings.NewReader(`{"type":"omp-source","runner":"podman","image":"x"}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
}

func TestHandleDeleteCatalogEntry(t *testing.T) {
	svc := fakeLauncherService{}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/catalog/acme-widget", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleDeleteCatalogEntryNotImportedReturns404(t *testing.T) {
	svc := fakeLauncherService{removeErr: launcher.ErrCatalogTypeNotImported}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/catalog/omp-source", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHandleListInstances(t *testing.T) {
	svc := fakeLauncherService{instances: []launcher.Instance{
		{ID: "inst-1", Type: "omp-source", Label: "Source (inst-1)", PID: 4242},
	}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/instances", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body []launcher.Instance
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(body) != 1 || body[0].ID != "inst-1" {
		t.Fatalf("instances = %+v, want one inst-1", body)
	}
}

// TestHandleListInstancesMergesRemoteInstanceMetrics (Kapitel 14 Teil
// 2): eine entfernte Instanz (HostID gesetzt) bekommt CPU%/RSS aus der
// zuletzt vom Host-Agent gemeldeten Telemetrie ihres Hosts nachgetragen
// — eine lokale Instanz (ohne HostID) oder eine bereits von svc.List()
// selbst befüllte (launcher.Launcher.sampleLocalResources()) bleibt
// unverändert.
func TestHandleListInstancesMergesRemoteInstanceMetrics(t *testing.T) {
	svc := fakeLauncherService{instances: []launcher.Instance{
		{ID: "inst-remote", Type: "omp-source", PID: 111, HostID: "host-1"},
		{ID: "inst-local", Type: "omp-source", PID: 222},
	}}
	metrics := fakeHostMetrics{byHost: map[string]hosts.Metrics{
		"host-1": {
			CPUPercent: 40,
			Instances: []hosts.InstanceMetrics{
				{InstanceID: "inst-remote", CPUPercent: 12.5, RSSBytes: 340 * 1024 * 1024},
				{InstanceID: "some-other-instance-on-the-same-host", CPUPercent: 99},
			},
		},
	}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, metrics, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/instances", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body []launcher.Instance
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	byID := map[string]launcher.Instance{}
	for _, inst := range body {
		byID[inst.ID] = inst
	}

	remote := byID["inst-remote"]
	if remote.CPUPercent == nil || *remote.CPUPercent != 12.5 {
		t.Errorf("inst-remote.CPUPercent = %v, want 12.5", remote.CPUPercent)
	}
	if remote.RSSBytes == nil || *remote.RSSBytes != 340*1024*1024 {
		t.Errorf("inst-remote.RSSBytes = %v, want 340 MiB", remote.RSSBytes)
	}

	local := byID["inst-local"]
	if local.CPUPercent != nil || local.RSSBytes != nil {
		t.Errorf("inst-local (kein HostID) = %+v, want nil CPUPercent/RSSBytes (nur lokales Sampling befüllt das)", local)
	}
}

func TestHandlePostInstance(t *testing.T) {
	svc := fakeLauncherService{started: launcher.Instance{ID: "inst-1", Type: "omp-source", Label: "Source (inst-1)", PID: 4242}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/instances", strings.NewReader(`{"type":"omp-source"}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body launcher.Instance
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.ID != "inst-1" || body.PID != 4242 {
		t.Fatalf("instance = %+v, want inst-1/4242", body)
	}
}

func TestHandlePostInstanceUnknownTypeReturns404(t *testing.T) {
	svc := fakeLauncherService{startErr: launcher.ErrUnknownType}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/instances", strings.NewReader(`{"type":"does-not-exist"}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// Nutzerfund 2026-08-20 ("deklink node crasht immer noch beim start"):
// ein direkter Katalog-Start mit `requiredIoPort` muss denselben
// Claim-Mechanismus wie ein Workflow-Start durchlaufen — dieser Test
// belegt, dass ein Claim tatsächlich entsteht und der Start trotzdem
// normal durchläuft (das eigentliche extraEnv/hostId landet am
// launcher.Launcher selbst, s. dortige Tests — fakeLauncherService hier
// hat bewusst Value-Receiver wie alle bestehenden Tests, kann Aufrufe
// also nicht aufzeichnen, ohne jeden bestehenden Test-Call-Site
// anzufassen).
func TestHandlePostInstanceWithRequiredIOPortClaimsAPort(t *testing.T) {
	svc := fakeLauncherService{started: launcher.Instance{ID: "inst-decklink-1", Type: "omp-capture-card"}}
	ioPorts := newFakeIOPortStore("host-1/0")
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, ioPorts, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/instances", strings.NewReader(`{"type":"omp-capture-card","requiredIoPort":{"cardType":"decklink","direction":"in"}}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, want 200", rec.Code, rec.Body.String())
	}
	if ioPorts.claimCount() != 1 {
		t.Errorf("claimCount() = %d, want 1", ioPorts.claimCount())
	}
	ioPorts.mu.Lock()
	claim, ok := ioPorts.claims["host-1/0"]
	ioPorts.mu.Unlock()
	if !ok || claim.instanceID != "inst-decklink-1" {
		t.Errorf("claim = %+v (ok=%v), want instanceId updated to inst-decklink-1 after start", claim, ok)
	}
}

func TestHandlePostInstanceRequiredIOPortRejectsWhenNoStoreConfigured(t *testing.T) {
	svc := fakeLauncherService{started: launcher.Instance{ID: "inst-1"}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/instances", strings.NewReader(`{"type":"omp-capture-card","requiredIoPort":{"cardType":"decklink","direction":"in"}}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (no io port inventory configured, no silent fallback)", rec.Code)
	}
}

func TestHandlePostInstanceRequiredIOPortRejectsWhenNoFreePort(t *testing.T) {
	svc := fakeLauncherService{started: launcher.Instance{ID: "inst-1"}}
	ioPorts := newFakeIOPortStore() // keine freien Ports
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, ioPorts, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/instances", strings.NewReader(`{"type":"omp-capture-card","requiredIoPort":{"cardType":"decklink","direction":"in"}}`))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (honest rejection, no free port)", rec.Code)
	}
	if ioPorts.claimCount() != 0 {
		t.Errorf("claimCount() = %d, want 0", ioPorts.claimCount())
	}
}

// Ein fehlgeschlagener Start NACH erfolgreichem Claim darf den Port
// nicht dauerhaft belegt lassen (Rollback, s. handlePostInstance-Doku).
func TestHandlePostInstanceReleasesClaimWhenStartFails(t *testing.T) {
	svc := fakeLauncherService{startErr: errors.New("boom")}
	ioPorts := newFakeIOPortStore("host-1/0")
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, ioPorts, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/instances", strings.NewReader(`{"type":"omp-capture-card","requiredIoPort":{"cardType":"decklink","direction":"in"}}`))
	h.ServeHTTP(rec, req)

	if rec.Code == http.StatusOK {
		t.Fatalf("status = 200, want an error status (launcher start failed)")
	}
	if ioPorts.claimCount() != 0 {
		t.Errorf("claimCount() = %d, want 0 (claim must be rolled back after a failed start)", ioPorts.claimCount())
	}
}

func TestHandleDeleteInstanceReleasesClaimedIOPort(t *testing.T) {
	svc := fakeLauncherService{}
	ioPorts := newFakeIOPortStore("host-1/0")
	hostID, portID, ok, err := ioPorts.Claim("decklink", "in", "", "", "role", "")
	if err != nil || !ok {
		t.Fatalf("test setup: Claim() = %v, %v, %v, %v", hostID, portID, ok, err)
	}
	if err := ioPorts.UpdateInstanceID("", "role", "inst-1"); err != nil {
		t.Fatalf("test setup: UpdateInstanceID() error = %v", err)
	}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, ioPorts, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/instances/inst-1", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ioPorts.claimCount() != 0 {
		t.Errorf("claimCount() = %d, want 0 (stopping the instance must release its io port claim)", ioPorts.claimCount())
	}
}

func TestHandleDeleteInstance(t *testing.T) {
	svc := fakeLauncherService{}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/instances/inst-1", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestHandleDeleteInstanceUnknownReturns404(t *testing.T) {
	svc := fakeLauncherService{stopErr: launcher.ErrUnknownInstance}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/instances/does-not-exist", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHandleMeConsoles(t *testing.T) {
	resolver := fakeConsoleResolver{result: consoles.Result{
		HasEngineeringAccess: false,
		Consoles: []consoles.ConsoleEntry{
			{WorkflowID: "default", WorkflowLabel: "Regieplatz", NodeRoleID: "inst-1", NodeLabel: "Video Mixer M/E", UIBundleURL: "/api/v1/nodes/node-1"},
		},
	}}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, resolver, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me/consoles", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body consoles.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON body: %v", err)
	}
	if len(body.Consoles) != 1 || body.Consoles[0].NodeRoleID != "inst-1" {
		t.Fatalf("body = %+v, unexpected", body)
	}
}

func TestHandleMeConsolesPropagatesStoreError(t *testing.T) {
	resolver := fakeConsoleResolver{err: errors.New("boom")}
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, resolver, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me/consoles", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestConsoleKioskRouteFallsBackToIndexHTML(t *testing.T) {
	dir := t.TempDir()
	const html = "<html><body>OpenMediaPlatform UI-Platzhalter</body></html>"
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(html), 0o644); err != nil {
		t.Fatalf("failed to write placeholder index.html: %v", err)
	}
	h := NewHandler(config.Config{UIDir: dir}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, nil, nil, nil, nil, nil, nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/console/default/inst-1", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<html") {
		t.Fatalf("body does not contain <html>: %q", rec.Body.String())
	}
}

// Audit 2026-10-23 H1: die vom Node gelieferte Stream-URL darf nicht auf fremde Hosts zeigen (SSRF).
func TestStreamURLAllowed(t *testing.T) {
	ok := [][2]string{
		{"http://127.0.0.1:8123", "http://127.0.0.1:9000/preview"},
		{"http://127.0.0.1:8123", "http://localhost:9000/preview"},
		{"http://10.0.0.5:8123", "http://10.0.0.5:9001/levels"},
		{"http://Node-A:8123", "https://node-a:9001/x"},
	}
	bad := [][2]string{
		{"http://127.0.0.1:8123", "http://169.254.169.254/latest/meta-data"},
		{"http://10.0.0.5:8123", "http://10.0.0.6:9001/x"},
		{"http://10.0.0.5:8123", "file:///etc/passwd"},
		{"http://10.0.0.5:8123", "http://user:pw@10.0.0.5:9001/x"},
		{"http://10.0.0.5:8123", "http://10.0.0.5.evil.example:9001/x"},
		{"http://10.0.0.5:8123", "//10.0.0.6/x"},
		{"http://10.0.0.5:8123", ""},
		{"", "http://10.0.0.5:9001/x"},
	}
	for _, c := range ok {
		if !streamURLAllowed(c[0], c[1]) {
			t.Errorf("erlaubt erwartet: %v", c)
		}
	}
	for _, c := range bad {
		if streamURLAllowed(c[0], c[1]) {
			t.Errorf("abgelehnt erwartet: %v", c)
		}
	}
}

func TestHandleNodeStreamProxyRefusesForeignHost(t *testing.T) {
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"value":"http://169.254.169.254/latest/meta-data"}`)
	}))
	defer nodeServer.Close()
	lister := fakeNodeLister{nodes: []registry.NodeView{{ID: "node-1", APIBaseURL: nodeServer.URL}}}
	h := handleNodeStreamProxy(lister, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/nodes/{id}/stream/{name}", h)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-1/stream/previewUrl", nil))
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "own host") {
		t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
	}
}

// Start-Assistent (Kap. 76): ausdrücklich gewählte Ports einer Karte werden zusammen belegt.
func TestHandlePostInstanceClaimsExplicitCardPorts(t *testing.T) {
	svc := fakeLauncherService{started: launcher.Instance{ID: "inst-card-1", Type: "omp-capture-card"}}
	ioPorts := newFakeIOPortStore("host-1/aja-0-in", "host-1/aja-0-out", "host-1/aja-1-in")
	h := NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: true}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, svc, fakeConsoleResolver{}, nil, fakeAuthSvc{}, fakeAuthzSvc{}, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{}, ioPorts, nil, nil, nil, nil, nil)
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/instances", strings.NewReader(body)))
		return rec
	}
	body := `{"type":"omp-capture-card","hostId":"host-1","requiredIoPort":{"cardType":"aja","ports":["aja-0-in","aja-0-out"]}}`
	if rec := post(body); rec.Code != http.StatusOK || ioPorts.claimCount() != 2 {
		t.Fatalf("status = %d, claims = %d, body = %s", rec.Code, ioPorts.claimCount(), rec.Body.String())
	}
	// Dieselben Anschlüsse nochmals: Konflikt, nichts Zusätzliches belegt.
	if rec := post(body); rec.Code != http.StatusConflict || ioPorts.claimCount() != 2 {
		t.Fatalf("zweiter Start: status = %d, claims = %d", rec.Code, ioPorts.claimCount())
	}
	// Ohne hostId ist die Portwahl nicht eindeutig.
	if rec := post(`{"type":"omp-capture-card","requiredIoPort":{"cardType":"aja","ports":["aja-1-in"]}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("ohne hostId: status = %d", rec.Code)
	}
}

func TestDeleteSnapshotStatusCodes(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want int
	}{"ok": {nil, http.StatusNoContent}, "unbekannt": {snapshots.ErrNotFound, http.StatusNotFound}, "fehler": {errors.New("db"), http.StatusInternalServerError}} {
		rec := httptest.NewRecorder()
		mux := http.NewServeMux()
		mux.HandleFunc("DELETE /api/v1/snapshots/{id}", handleDeleteSnapshot(fakeSnapshotService{deleteErr: tc.err}))
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/snapshots/s1", nil))
		if rec.Code != tc.want {
			t.Errorf("%s: Status %d, erwartet %d", name, rec.Code, tc.want)
		}
	}
}
