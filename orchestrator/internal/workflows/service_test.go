package workflows

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/profiles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

// fakeEventPublisher ist ein Test-Double für EventPublisher, das nur die
// Typen der empfangenen Events sammelt (gleiches Muster wie
// graph_test.go/audit_test.go).
type fakeEventPublisher struct {
	mu    sync.Mutex
	types []string
}

func (f *fakeEventPublisher) Broadcast(e sse.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.types = append(f.types, e.Type)
}

// snapshot liefert eine Kopie der bisher empfangenen Ereignistypen (Tests lesen, während Hintergrund-Goroutinen senden).
func (f *fakeEventPublisher) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.types...)
}

// cloneWorkflow kopiert Runtime und die Slices der Definition: der echte Store (Postgres) liefert bei jedem Get einen frischen
// Stand, die Fake-Map gab dagegen dieselbe Runtime-Map an Test und Hintergrund-Goroutinen heraus (Data Race unter -race).
func cloneWorkflow(wf Workflow) Workflow {
	if wf.Runtime != nil {
		rt := make(map[string]RoleRuntime, len(wf.Runtime))
		for k, v := range wf.Runtime {
			rt[k] = v
		}
		wf.Runtime = rt
	}
	wf.Definition.Roles = append([]Role(nil), wf.Definition.Roles...)
	wf.Definition.Connections = append([]Connection(nil), wf.Definition.Connections...)
	wf.Definition.Schedules = append([]Schedule(nil), wf.Definition.Schedules...)
	return wf
}

type fakeStore struct {
	mu         sync.Mutex
	wfs        map[string]Workflow
	roleStates fakeRoleStateStore
}

func newFakeStore() *fakeStore { return &fakeStore{wfs: map[string]Workflow{}} }

func (f *fakeStore) Put(wf Workflow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.wfs[wf.ID] = cloneWorkflow(wf)
	return nil
}

func (f *fakeStore) Get(id string) (Workflow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	wf, ok := f.wfs[id]
	if !ok {
		return Workflow{}, ErrNotFound
	}
	return cloneWorkflow(wf), nil
}

func (f *fakeStore) List() ([]Workflow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Workflow, 0, len(f.wfs))
	for _, wf := range f.wfs {
		out = append(out, cloneWorkflow(wf))
	}
	return out, nil
}

func (f *fakeStore) Delete(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.wfs, id)
	return nil
}

func (f *fakeStore) Categories() ([]string, error) { return nil, nil }

func (f *fakeStore) SaveCategories([]string, map[string]string) error { return nil }

func (f *fakeStore) SetFolders(a map[string]string) error {
	for id, folder := range a {
		wf, err := f.Get(id)
		if err != nil {
			return err
		}
		wf.Folder = folder
		if err := f.Put(wf); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeStore) UpdateSchedules(id string, schedules []Schedule) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	wf, ok := f.wfs[id]
	if !ok {
		return ErrNotFound
	}
	wf.Definition.Schedules = schedules
	f.wfs[id] = wf
	return nil
}

// UpdateRuntime spiegelt Store.UpdateRuntime: übernimmt alles außer
// Definition.Schedules, die bleiben auf dem zuletzt in der Map
// gespeicherten Stand (gleiche "DB gewinnt bei schedules"-Semantik wie
// die echte jsonb_set-Variante).
func (f *fakeStore) UpdateRuntime(wf Workflow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if existing, ok := f.wfs[wf.ID]; ok {
		wf.Definition.Schedules = existing.Definition.Schedules
	}
	f.wfs[wf.ID] = cloneWorkflow(wf)
	return nil
}

func (f *fakeStore) Mutate(id string, fn func(*Workflow) error) (Workflow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	existing, ok := f.wfs[id]
	if !ok {
		return Workflow{}, ErrNotFound
	}
	wf := cloneWorkflow(existing)
	if err := fn(&wf); err != nil {
		return wf, err
	}
	wf.UpdatedAt = time.Now()
	f.wfs[id] = cloneWorkflow(wf)
	return wf, nil
}

// roleStates spiegelt die separate role_state-JSONB-Spalte (Migration
// 0011) — eigene Map statt eines Felds auf Workflow, da
// Store.SetRoleState bewusst nicht über das Workflow-Objekt selbst
// geht (s. store.go).
type fakeRoleStateStore = map[string]map[string]json.RawMessage

func (f *fakeStore) SetRoleState(id, role string, state json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.roleStates == nil {
		f.roleStates = fakeRoleStateStore{}
	}
	if f.roleStates[id] == nil {
		f.roleStates[id] = map[string]json.RawMessage{}
	}
	f.roleStates[id][role] = state
	return nil
}

func (f *fakeStore) GetRoleState(id string) (map[string]json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]json.RawMessage{}
	for role, state := range f.roleStates[id] {
		out[role] = state
	}
	return out, nil
}

func (f *fakeStore) ClearRoleState(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.roleStates, id)
	return nil
}

func (f *fakeStore) RenameRoleState(id string, m map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cur, ok := f.roleStates[id]; ok {
		f.roleStates[id] = RenameRoleStateMap(cur, m)
	}
	return nil
}

type fakeNodeLister struct {
	mu    sync.Mutex
	nodes []registry.NodeView
}

func (f *fakeNodeLister) List() []registry.NodeView {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]registry.NodeView, len(f.nodes))
	copy(out, f.nodes)
	return out
}

func (f *fakeNodeLister) add(n registry.NodeView) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nodes = append(f.nodes, n)
}

type connectCall struct{ fromSender, toReceiver string }

type fakeGraph struct {
	mu    sync.Mutex
	calls []connectCall
	err   error
}

func (f *fakeGraph) Connect(ctx context.Context, fromSender, toReceiver string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, connectCall{fromSender, toReceiver})
	return f.err
}

type methodCall struct {
	baseURL, method string
	args            map[string]any
}

// fakeMethodInvoker ist ein Test-Double für methodInvoker (nodeclient.go)
// — sammelt Crosspoint-Methodenaufrufe statt echter HTTP-Requests
// (docs/decisions.md 2026-07-18: Crosspoint-Zielrollen ohne
// IS-04-Receiver).
// waitForConnectCalls wartet, bis der Fake mindestens n Connect-Aufrufe
// gesehen hat (max. 2s). Nötig nach jedem Poll auf Runtime-NodeID: die
// Registrierung persistiert NodeID als Zwischen-Commit VOR dem Reconnect
// (awaitRegistration/promoteStandby), NodeID garantiert den Reconnect
// also nicht (Nachtrag 270).
func waitForConnectCalls(g *fakeGraph, n int) {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		g.mu.Lock()
		got := len(g.calls)
		g.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type fakeMethodInvoker struct {
	mu     sync.Mutex
	calls  []methodCall
	err    error
	inputs []string // von GetParam als [{"senderId": ...}, ...] gemeldete Sender-IDs
}

func (f *fakeMethodInvoker) Invoke(ctx context.Context, baseURL, method string, args map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, methodCall{baseURL, method, args})
	return f.err
}

func (f *fakeMethodInvoker) GetParam(ctx context.Context, baseURL, name string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	type input struct {
		SenderID string `json:"senderId"`
	}
	inputs := make([]input, 0, len(f.inputs))
	for _, id := range f.inputs {
		inputs = append(inputs, input{SenderID: id})
	}
	return json.Marshal(inputs)
}

type fakeLauncher struct {
	mu        sync.Mutex
	started   []string          // nodeType per call
	instances map[string]string // nodeType -> instanceID of the last Start() call for that type
	startErr  error
	stopped   []string // instanceID per call
	stopErrs  map[string]error
	// lastExtraEnv (Kapitel 15, §15.3c) — das extraEnv der zuletzt
	// beobachteten Start()-Aufrufe, ein Eintrag pro nodeType.
	lastExtraEnv map[string]map[string]string
	// catalog (Kapitel 12 Teil 3, §12.3d) — von Import() gegen
	// Rollen-nodeType-Werte geprüft.
	catalog []launcher.CatalogEntry
	// lastLabel (Nutzerwunsch 2026-07-28) — das customLabel des zuletzt
	// beobachteten StartLabeled()-Aufrufs, ein Eintrag pro nodeType.
	lastLabel map[string]string
	hosts     []string // Ziel-Host je Start
}

func (f *fakeLauncher) Catalog() []launcher.CatalogEntry {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.catalog
}

func (f *fakeLauncher) Start(nodeType, version, hostID string, extraEnv map[string]string) (launcher.Instance, error) {
	return f.StartLabeled(nodeType, version, hostID, "", extraEnv)
}

func (f *fakeLauncher) StartLabeled(nodeType, version, hostID, customLabel string, extraEnv map[string]string) (launcher.Instance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return launcher.Instance{}, f.startErr
	}
	f.started = append(f.started, nodeType)
	f.hosts = append(f.hosts, hostID)
	id := nodeType + "-instance-" + strconv.Itoa(len(f.started))
	if f.instances == nil {
		f.instances = map[string]string{}
	}
	f.instances[nodeType] = id
	if f.lastExtraEnv == nil {
		f.lastExtraEnv = map[string]map[string]string{}
	}
	f.lastExtraEnv[nodeType] = extraEnv
	if f.lastLabel == nil {
		f.lastLabel = map[string]string{}
	}
	f.lastLabel[nodeType] = customLabel
	label := customLabel
	if label == "" {
		label = nodeType
	}
	return launcher.Instance{ID: id, Type: nodeType, Label: label, HostID: hostID}, nil
}

func (f *fakeLauncher) Stop(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
	if f.stopErrs != nil {
		return f.stopErrs[id]
	}
	return nil
}

func (f *fakeLauncher) instanceIDFor(nodeType string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.instances[nodeType]
}

// fakeAuthzBinder ist ein Test-Double für AuthzBinder (ARCHITECTURE.md
// §24.1, UMSETZUNG.md C16).
type fakeAuthzBinder struct {
	mu      sync.Mutex
	created []authz.Binding
	err     error
}

func (f *fakeAuthzBinder) Create(subject, workflowID, nodeID string, verb authz.Verb) (authz.Binding, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return authz.Binding{}, f.err
	}
	b := authz.Binding{Subject: subject, WorkflowID: workflowID, NodeID: nodeID, Verb: verb}
	f.created = append(f.created, b)
	return b, nil
}

// CreateGroupBinding: gleiches Muster wie Create, mit SubjectType "group".
func (f *fakeAuthzBinder) CreateGroupBinding(groupID, workflowID, nodeID string, verb authz.Verb) (authz.Binding, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return authz.Binding{}, f.err
	}
	b := authz.Binding{Subject: groupID, SubjectType: authz.SubjectTypeGroup, WorkflowID: workflowID, NodeID: nodeID, Verb: verb}
	f.created = append(f.created, b)
	return b, nil
}

func (f *fakeAuthzBinder) snapshot() []authz.Binding {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]authz.Binding, len(f.created))
	copy(out, f.created)
	return out
}

// LoadByWorkflow/DeleteByWorkflow (Nutzerwunsch 2026-07-28) — minimale,
// aber echte In-Memory-Semantik statt No-Ops, damit Export/Delete-Tests
// tatsächlich etwas prüfen können.
func (f *fakeAuthzBinder) LoadByWorkflow(workflowID string) ([]authz.Binding, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []authz.Binding
	for _, b := range f.created {
		if b.WorkflowID == workflowID {
			out = append(out, b)
		}
	}
	return out, nil
}

func (f *fakeAuthzBinder) DeleteByWorkflow(workflowID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := f.created[:0]
	for _, b := range f.created {
		if b.WorkflowID != workflowID {
			kept = append(kept, b)
		}
	}
	f.created = kept
	return nil
}

// DeleteInstanceBinding (Nutzerfund 2026-09-24, Gegenstück zu Create in
// runStart/runRestartRole) — gleiches In-Memory-Muster wie DeleteByWorkflow
// oben, nur zusätzlich auf subject+nodeID+verb gefiltert.
func (f *fakeAuthzBinder) DeleteInstanceBinding(instanceID, workflowID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := f.created[:0]
	for _, b := range f.created {
		if b.Subject == instanceID && b.WorkflowID == workflowID && b.NodeID == authz.AnyNode && b.Verb == authz.VerbOperate {
			continue
		}
		kept = append(kept, b)
	}
	f.created = kept
	return nil
}

// newTestService baut einen Service direkt per Struct-Literal statt über
// NewService (das eine konkrete *Store, keine Fakes, erwartet) — gleiches
// Muster wie internal/snapshots.newTestService.
func newTestService(store workflowStore, nodes NodeLister, g GraphService, l Launcher) *Service {
	return &Service{store: store, nodes: nodes, graph: g, launcher: l, migrations: newMigrationState()}
}

func waitForStatus(t *testing.T, svc *Service, id, status string) Workflow {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		wf, err := svc.Get(id)
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if wf.Status == status {
			return wf
		}
		time.Sleep(10 * time.Millisecond)
	}
	wf, _ := svc.Get(id)
	t.Fatalf("timed out waiting for status %q, last status = %q (error=%q)", status, wf.Status, wf.Error)
	return Workflow{}
}

func TestCreateRejectsEmptyRoles(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	_, err := svc.Create("empty", Definition{}, nil, "")
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want ErrValidation", err)
	}
}

func TestCreateRejectsUnknownConnectionRole(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	def := Definition{
		Roles:       []Role{{Name: "src", NodeType: "omp-source"}},
		Connections: []Connection{{FromRole: "src", ToRole: "does-not-exist"}},
	}
	_, err := svc.Create("bad", def, nil, "")
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want ErrValidation", err)
	}
}

func TestCreateAndListRoundTrip(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	def := Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}
	wf, err := svc.Create("my workflow", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if wf.Status != StatusStopped {
		t.Errorf("Status = %q, want stopped", wf.Status)
	}
	list, err := svc.List()
	if err != nil || len(list) != 1 || list[0].ID != wf.ID {
		t.Fatalf("List() = %+v, err=%v, want one workflow with ID %s", list, err, wf.ID)
	}
}

// Nutzerwunsch (2026-07-21): "Als Workflow speichern" aus einer bereits
// laufenden Gruppe soll den Workflow nicht fälschlich als "stopped"
// anzeigen. Drei Fälle: vollständige Zuordnung -> sofort "started" mit
// genau dieser Runtime; unvollständige/unbekannte Zuordnung -> abgelehnt
// statt eines widersprüchlichen Zwischenzustands.
func TestCreateWithFullAdoptionStartsImmediately(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	def := Definition{Roles: []Role{
		{Name: "src", NodeType: "omp-source"},
		{Name: "mixer", NodeType: "omp-video-mixer-me"},
	}}
	adopt := map[string]RoleRuntime{
		"src":   {InstanceID: "src-instance-1", NodeID: "src-node-1"},
		"mixer": {InstanceID: "mixer-instance-1", NodeID: "mixer-node-1"},
	}
	wf, err := svc.Create("adopted", def, adopt, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if wf.Status != StatusStarted {
		t.Errorf("Status = %q, want started", wf.Status)
	}
	if wf.Runtime["src"].NodeID != "src-node-1" || wf.Runtime["mixer"].InstanceID != "mixer-instance-1" {
		t.Errorf("Runtime = %+v, want adopted entries preserved", wf.Runtime)
	}

	stored, err := svc.Get(wf.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if stored.Status != StatusStarted || len(stored.Runtime) != 2 {
		t.Errorf("stored workflow = %+v, want persisted started status + full runtime", stored)
	}
}

func TestCreateRejectsPartialAdoption(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	def := Definition{Roles: []Role{
		{Name: "src", NodeType: "omp-source"},
		{Name: "mixer", NodeType: "omp-video-mixer-me"},
	}}
	// Nur "src" abgedeckt, "mixer" fehlt.
	adopt := map[string]RoleRuntime{"src": {InstanceID: "src-instance-1", NodeID: "src-node-1"}}
	_, err := svc.Create("partial", def, adopt, "")
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want ErrValidation", err)
	}
}

func TestCreateRejectsAdoptionForUnknownRole(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	def := Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}
	adopt := map[string]RoleRuntime{"does-not-exist": {InstanceID: "x", NodeID: "y"}}
	_, err := svc.Create("bad-adopt", def, adopt, "")
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want ErrValidation", err)
	}
}

func TestDeleteRequiresStopped(t *testing.T) {
	store := newFakeStore()
	svc := &Service{store: store}
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")

	running := wf
	running.Status = StatusStarted
	store.Put(running)

	if err := svc.Delete(wf.ID); !errors.Is(err, ErrNotStopped) {
		t.Fatalf("Delete() error = %v, want ErrNotStopped", err)
	}

	stopped := wf
	stopped.Status = StatusStopped
	store.Put(stopped)
	if err := svc.Delete(wf.ID); err != nil {
		t.Fatalf("Delete() error = %v, want nil", err)
	}
}

// TestCreatePublishesWorkflowUpdated ist ein S2-Regressionstest
// (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md): per Live-CDP-Test
// gefunden, dass Create() als einziger Schreibpfad kein "workflow.
// updated" broadcastete — ein extern (nicht über workflows-view.ts'
// eigenes #createWorkflow(), das nach dem POST selbst pollt) angelegter
// Workflow blieb dadurch in jedem anderen offenen Tab bis zum
// 30s-Fallback-Poll unsichtbar.
func TestCreatePublishesWorkflowUpdated(t *testing.T) {
	pub := &fakeEventPublisher{}
	svc := &Service{store: newFakeStore(), events: pub}

	if _, err := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, ""); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if len(pub.snapshot()) != 1 || pub.snapshot()[0] != "workflow.updated" {
		t.Errorf("published events = %v, want [workflow.updated]", pub.snapshot())
	}
}

// TestDeletePublishesWorkflowUpdated — gleicher Grund wie bei Create().
func TestDeletePublishesWorkflowUpdated(t *testing.T) {
	store := newFakeStore()
	svc := &Service{store: store}
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")

	pub := &fakeEventPublisher{}
	svc.events = pub
	if err := svc.Delete(wf.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	if len(pub.snapshot()) != 1 || pub.snapshot()[0] != "workflow.updated" {
		t.Errorf("published events = %v, want [workflow.updated]", pub.snapshot())
	}
}

func TestStartProvisionsRolesAndConnectsOnRegistration(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, g, l)

	def := Definition{
		Roles: []Role{
			{Name: "src", NodeType: "omp-source"},
			{Name: "view", NodeType: "omp-viewer"},
		},
		Connections: []Connection{{FromRole: "src", ToRole: "view"}},
	}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	starting, _ := svc.Get(wf.ID)
	if starting.Status != StatusStarting {
		t.Fatalf("Status right after Start() = %q, want starting", starting.Status)
	}

	// Registrierung simulieren, nachdem der Launcher "gestartet" hat.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		startedCount := len(l.started)
		l.mu.Unlock()
		if startedCount == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	srcInstance, viewInstance := l.instanceIDFor("omp-source"), l.instanceIDFor("omp-viewer")
	nodes.add(registry.NodeView{ID: "node-src", InstanceID: srcInstance, Senders: []registry.SenderView{{ID: "send-1"}}})
	nodes.add(registry.NodeView{ID: "node-view", InstanceID: viewInstance, Receivers: []registry.ReceiverView{{ID: "recv-1"}}})

	started := waitForStatus(t, svc, wf.ID, StatusStarted)
	if started.Runtime["src"].NodeID != "node-src" || started.Runtime["view"].NodeID != "node-view" {
		t.Fatalf("Runtime = %+v, want resolved node IDs", started.Runtime)
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.calls) != 1 || g.calls[0].fromSender != "send-1" || g.calls[0].toReceiver != "recv-1" {
		t.Fatalf("connect calls = %+v, want one send-1 -> recv-1", g.calls)
	}
}

// TestStartWaitsForReceiverRegisteredAfterNode: der Node meldet sich vor seinen IS-04-Receivern an (dynamisch erzeugte
// Ziele); Start() muss auf den Receiver warten statt mit "has no receiver" zu scheitern.
func TestStartWaitsForReceiverRegisteredAfterNode(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(5 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, g, l)

	def := Definition{
		Roles:       []Role{{Name: "src", NodeType: "omp-source"}, {Name: "view", NodeType: "omp-viewer"}},
		Connections: []Connection{{FromRole: "src", ToRole: "view"}},
	}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		n := len(l.started)
		l.mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	srcInstance, viewInstance := l.instanceIDFor("omp-source"), l.instanceIDFor("omp-viewer")
	nodes.add(registry.NodeView{ID: "node-src", InstanceID: srcInstance, Senders: []registry.SenderView{{ID: "send-1"}}})
	nodes.add(registry.NodeView{ID: "node-view", InstanceID: viewInstance})
	go func() {
		time.Sleep(300 * time.Millisecond)
		nodes.mu.Lock()
		defer nodes.mu.Unlock()
		for i := range nodes.nodes {
			if nodes.nodes[i].ID == "node-view" {
				nodes.nodes[i].Receivers = []registry.ReceiverView{{ID: "recv-1"}}
			}
		}
	}()

	waitForStatus(t, svc, wf.ID, StatusStarted)
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.calls) != 1 || g.calls[0].toReceiver != "recv-1" {
		t.Fatalf("connect calls = %+v, want one -> recv-1", g.calls)
	}
}

// TestStartProvisionsServiceBindingForControlPlaneRole deckt
// ARCHITECTURE.md §24.1 / UMSETZUNG.md C16 ab: eine Rolle mit
// NodeType "omp-playout-automation" bekommt bei Start() automatisch
// eine Workflow-gescopte VerbOperate-Bindung auf ihre eigene
// Instanz-ID — eine reine Medien-Rolle (omp-source) dagegen nicht.
func TestStartProvisionsServiceBindingForControlPlaneRole(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	az := &fakeAuthzBinder{}
	svc := &Service{store: newFakeStore(), nodes: nodes, graph: g, launcher: l, authz: az}
	svc.RegisterControlPlaneType("omp-playout-automation") // der Kern kennt den Typ nicht mehr; das Playout-Modul meldet ihn an

	def := Definition{
		Roles: []Role{
			{Name: "src", NodeType: "omp-source"},
			{Name: "automation", NodeType: "omp-playout-automation"},
		},
	}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if len(az.snapshot()) >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	bindings := az.snapshot()
	if len(bindings) != 1 {
		t.Fatalf("bindings created = %+v, want exactly 1 (only the control-plane role)", bindings)
	}
	automationInstanceID := l.instanceIDFor("omp-playout-automation")
	b := bindings[0]
	if b.Subject != automationInstanceID || b.WorkflowID != wf.ID || b.NodeID != authz.AnyNode || b.Verb != authz.VerbOperate {
		t.Fatalf("binding = %+v, want {Subject:%s WorkflowID:%s NodeID:%s Verb:%s}",
			b, automationInstanceID, wf.ID, authz.AnyNode, authz.VerbOperate)
	}
}

// TestStartResolvesConnectionByLabel deckt Kapitel 12 Teil 1
// (docs/END-GOAL-FEATURES.md §12.3a) ab: omp-source registriert zwei
// unbenannte Sender (Video, Audio) in dieser Reihenfolge — ohne
// FromSender-Label würde immer der erste (Video) gewählt.
func TestStartResolvesConnectionByLabel(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, g, l)

	def := Definition{
		Roles: []Role{
			{Name: "src", NodeType: "omp-source"},
			{Name: "view", NodeType: "omp-viewer"},
		},
		Connections: []Connection{{FromRole: "src", FromSender: "Audio", ToRole: "view"}},
	}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		startedCount := len(l.started)
		l.mu.Unlock()
		if startedCount == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	srcInstance, viewInstance := l.instanceIDFor("omp-source"), l.instanceIDFor("omp-viewer")
	nodes.add(registry.NodeView{ID: "node-src", InstanceID: srcInstance, Senders: []registry.SenderView{
		{ID: "send-video", Label: "Video"},
		{ID: "send-audio", Label: "Audio"},
	}})
	nodes.add(registry.NodeView{ID: "node-view", InstanceID: viewInstance, Receivers: []registry.ReceiverView{{ID: "recv-1"}}})

	waitForStatus(t, svc, wf.ID, StatusStarted)

	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.calls) != 1 || g.calls[0].fromSender != "send-audio" {
		t.Fatalf("connect calls = %+v, want one send-audio -> recv-1", g.calls)
	}
}

// TestStartResolvesCrosspointConnectionViaMethodInvoke deckt die
// Kapitel-12-Erweiterung ab (docs/decisions.md 2026-07-18): eine
// Zielrolle ohne IS-04-Receiver, aber mit bekanntem Crosspoint-Node-Typ
// (omp-video-mixer-me), wird über einen Methodenaufruf statt IS-05
// Connect verkabelt — kein graph.Connect-Aufruf.
func TestStartResolvesCrosspointConnectionViaMethodInvoke(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	methods := &fakeMethodInvoker{}
	svc := newTestService(newFakeStore(), nodes, g, l)
	svc.methods = methods

	def := Definition{
		Roles: []Role{
			{Name: "cam1", NodeType: "omp-source"},
			{Name: "mix", NodeType: "omp-video-mixer-me"},
		},
		Connections: []Connection{{FromRole: "cam1", ToRole: "mix"}},
	}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		startedCount := len(l.started)
		l.mu.Unlock()
		if startedCount == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	camInstance, mixInstance := l.instanceIDFor("omp-source"), l.instanceIDFor("omp-video-mixer-me")
	nodes.add(registry.NodeView{ID: "node-cam1", InstanceID: camInstance, Senders: []registry.SenderView{{ID: "send-cam1"}}})
	nodes.add(registry.NodeView{ID: "node-mix", InstanceID: mixInstance, APIBaseURL: "http://node-mix:9360"})
	// Simuliert den (in Wirklichkeit asynchronen) discovery_loop des
	// Zielnodes, der "send-cam1" irgendwann selbst entdeckt — ohne das
	// würde waitForCrosspointInput bis registrationTimeout warten und
	// der Workflow in "failed" statt "started" enden (s. Live-Fund
	// 2026-07-18, docs/decisions.md).
	methods.mu.Lock()
	methods.inputs = []string{"send-cam1"}
	methods.mu.Unlock()

	waitForStatus(t, svc, wf.ID, StatusStarted)

	g.mu.Lock()
	graphCalls := len(g.calls)
	g.mu.Unlock()
	if graphCalls != 0 {
		t.Fatalf("graph.Connect calls = %d, want 0 (crosspoint target must not use IS-05)", graphCalls)
	}

	methods.mu.Lock()
	defer methods.mu.Unlock()
	if len(methods.calls) != 1 {
		t.Fatalf("method invoke calls = %+v, want exactly one", methods.calls)
	}
	call := methods.calls[0]
	if call.baseURL != "http://node-mix:9360" || call.method != "crosspoint.take" || call.args["senderId"] != "send-cam1" {
		t.Fatalf("method call = %+v, want crosspoint.take(senderId=send-cam1) on node-mix", call)
	}
}

// TestStartFailsWhenCrosspointInputNeverAppears deckt den Live-Fund vom
// 2026-07-18 ab (docs/decisions.md): eine Crosspoint-Zielrolle, die den
// gewünschten Sender nie unter ihren entdeckten Eingängen meldet
// (discovery_loop lief nicht/anders), darf den Take()-Aufruf nicht
// einfach verlieren — der Workflow muss "failed" mit erklärender
// Fehlermeldung enden, statt "started" ohne wirksame Verkabelung.
func TestStartFailsWhenCrosspointInputNeverAppears(t *testing.T) {
	// 300ms statt der sonst üblichen 100ms (s. TestStartFailsWhen-
	// RegistrationTimesOut): derselbe ctx budgetiert hier sowohl die
	// Node-Registrierung (muss zuerst erfolgreich durchlaufen, sonst
	// testet dieser Fall nur den bereits anderswo abgedeckten
	// Registrierungs-Timeout) als auch den anschließenden Crosspoint-Wait.
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(300 * time.Millisecond)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	methods := &fakeMethodInvoker{} // inputs bleibt leer: "send-cam1" erscheint nie
	svc := newTestService(newFakeStore(), nodes, g, l)
	svc.methods = methods

	def := Definition{
		Roles: []Role{
			{Name: "cam1", NodeType: "omp-source"},
			{Name: "mix", NodeType: "omp-video-mixer-me"},
		},
		Connections: []Connection{{FromRole: "cam1", ToRole: "mix"}},
	}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		startedCount := len(l.started)
		l.mu.Unlock()
		if startedCount == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	camInstance, mixInstance := l.instanceIDFor("omp-source"), l.instanceIDFor("omp-video-mixer-me")
	nodes.add(registry.NodeView{ID: "node-cam1", InstanceID: camInstance, Senders: []registry.SenderView{{ID: "send-cam1"}}})
	nodes.add(registry.NodeView{ID: "node-mix", InstanceID: mixInstance, APIBaseURL: "http://node-mix:9360"})

	failed := waitForStatus(t, svc, wf.ID, StatusFailed)
	if failed.Error == "" {
		t.Fatalf("Error = %q, want a non-empty explanation", failed.Error)
	}

	methods.mu.Lock()
	defer methods.mu.Unlock()
	if len(methods.calls) != 0 {
		t.Fatalf("method invoke calls = %+v, want 0 (must not take() before the input is confirmed discovered)", methods.calls)
	}
}

// TestStartFailsWhenTargetHasNoReceiverAndNoCrosspointMapping deckt den
// Fehlerfall ab: eine Zielrolle ohne Receiver und ohne bekannte
// Crosspoint-Methode (z. B. omp-multiviewer) darf nicht still
// übersprungen werden.
func TestStartFailsWhenTargetHasNoReceiverAndNoCrosspointMapping(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	originalWait := portWaitTimeout.Load()
	portWaitTimeout.Store(100 * time.Millisecond)
	defer func() { portWaitTimeout.Store(originalWait) }()
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, g, l)

	def := Definition{
		Roles: []Role{
			{Name: "src", NodeType: "omp-source"},
			{Name: "mv", NodeType: "omp-multiviewer"},
		},
		Connections: []Connection{{FromRole: "src", ToRole: "mv"}},
	}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		startedCount := len(l.started)
		l.mu.Unlock()
		if startedCount == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	srcInstance, mvInstance := l.instanceIDFor("omp-source"), l.instanceIDFor("omp-multiviewer")
	nodes.add(registry.NodeView{ID: "node-src", InstanceID: srcInstance, Senders: []registry.SenderView{{ID: "send-1"}}})
	nodes.add(registry.NodeView{ID: "node-mv", InstanceID: mvInstance})

	failed := waitForStatus(t, svc, wf.ID, StatusFailed)
	if failed.Error == "" {
		t.Fatalf("Error = %q, want a non-empty explanation", failed.Error)
	}
}

// TestCreateRejectsMultipleConnectionsToSameCrosspointTarget: zwei
// Kameras, die beide direkt auf denselben Bildmischer verkabelt werden
// sollen, sind zum Startzeitpunkt unauflösbar (welcher Sender gewinnt?)
// — muss schon bei Create() abgelehnt werden, nicht erst beim Start.
func TestCreateRejectsMultipleConnectionsToSameCrosspointTarget(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	def := Definition{
		Roles: []Role{
			{Name: "cam1", NodeType: "omp-source"},
			{Name: "cam2", NodeType: "omp-source"},
			{Name: "mix", NodeType: "omp-video-mixer-me"},
		},
		Connections: []Connection{
			{FromRole: "cam1", ToRole: "mix"},
			{FromRole: "cam2", ToRole: "mix"},
		},
	}
	_, err := svc.Create("regie", def, nil, "")
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want ErrValidation", err)
	}
}

// TestStartPassesResolutionSettingsAsExtraEnv ist die Kern-Verifikation
// für Kapitel 15 (docs/END-GOAL-FEATURES.md §15.3c, 2026-07-17, seit
// 2026-09-11 auf das benannte Settings.ProgramFormat-Preset umgestellt,
// s. formats.go): ein gesetztes Workflow-Format landet als
// OMP_WIDTH/OMP_HEIGHT/OMP_FRAMERATE_NUM/OMP_FRAMERATE_DEN-extraEnv bei
// jedem Rollen-Start. Ein Workflow OHNE Settings darf dagegen kein
// extraEnv erzeugen (leer = Node behält ihren eigenen Default).
func TestStartPassesResolutionSettingsAsExtraEnv(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(200 * time.Millisecond)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, g, l)

	def := Definition{
		Roles:    []Role{{Name: "src", NodeType: "omp-source"}},
		Settings: Settings{ProgramFormat: "720p60"},
	}
	wf, err := svc.Create("hires", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		_, ok := l.lastExtraEnv["omp-source"]
		l.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	l.mu.Lock()
	env := l.lastExtraEnv["omp-source"]
	l.mu.Unlock()
	if env["OMP_WIDTH"] != "1280" || env["OMP_HEIGHT"] != "720" || env["OMP_FRAMERATE_NUM"] != "60" || env["OMP_FRAMERATE_DEN"] != "1" {
		t.Fatalf("extraEnv = %+v, want OMP_WIDTH=1280 OMP_HEIGHT=720 OMP_FRAMERATE_NUM=60 OMP_FRAMERATE_DEN=1", env)
	}

	// Zweiter Workflow ohne Settings: kein extraEnv-Eintrag für die Auflösung.
	def2 := Definition{Roles: []Role{{Name: "src", NodeType: "omp-viewer"}}}
	wf2, err := svc.Create("no-settings", def2, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf2.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		_, ok := l.lastExtraEnv["omp-viewer"]
		l.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	l.mu.Lock()
	env2 := l.lastExtraEnv["omp-viewer"]
	l.mu.Unlock()
	if _, ok := env2["OMP_WIDTH"]; ok {
		t.Errorf("extraEnv = %+v, want no OMP_WIDTH for a workflow without Settings", env2)
	}
	if _, ok := env2["OMP_HEIGHT"]; ok {
		t.Errorf("extraEnv = %+v, want no OMP_HEIGHT for a workflow without Settings", env2)
	}
}

// TestCreateRejectsUnknownFormat deckt den Nutzerwunsch 2026-07-28 ab
// (einstellbares Standard-Format je Rolle): ein Tippfehler/unbekannter
// Preset-Name wird sofort bei Create() abgelehnt, nicht erst beim Start
// stillschweigend ignoriert.
func TestCreateRejectsUnknownFormat(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	def := Definition{Roles: []Role{{Name: "src", NodeType: "omp-source", Format: "4k-does-not-exist"}}}
	if _, err := svc.Create("regie", def, nil, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want ErrValidation", err)
	}
}

// TestStartAppliesPerRoleFormatIndependently deckt den Nutzerwunsch
// 2026-07-28 ab: zwei Rollen im selben Workflow mit unterschiedlichem
// Role.Format bekommen unterschiedliche OMP_WIDTH/OMP_HEIGHT/
// OMP_FRAMERATE_NUM/OMP_FRAMERATE_DEN — die Rollen dürfen sich nicht
// gegenseitig beeinflussen (roleEnv ist eine eigene Map pro Rolle, s.
// runStart-Doku), und eine dritte Rolle ohne Format bleibt unverändert
// (Node-eigener Default, kein OMP_WIDTH gesetzt).
func TestStartAppliesPerRoleFormatIndependently(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(200 * time.Millisecond)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, g, l)

	def := Definition{Roles: []Role{
		{Name: "cheap", NodeType: "omp-source", Format: "480p25"},
		{Name: "flagship", NodeType: "omp-viewer", Format: "1080p50"},
	}}
	wf, err := svc.Create("mixed-formats", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		_, ok1 := l.lastExtraEnv["omp-source"]
		_, ok2 := l.lastExtraEnv["omp-viewer"]
		l.mu.Unlock()
		if ok1 && ok2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	l.mu.Lock()
	cheapEnv := l.lastExtraEnv["omp-source"]
	flagshipEnv := l.lastExtraEnv["omp-viewer"]
	l.mu.Unlock()

	if cheapEnv["OMP_WIDTH"] != "848" || cheapEnv["OMP_HEIGHT"] != "480" || cheapEnv["OMP_FRAMERATE_NUM"] != "25" {
		t.Fatalf("cheap role extraEnv = %+v, want 480p25", cheapEnv)
	}
	if flagshipEnv["OMP_WIDTH"] != "1920" || flagshipEnv["OMP_HEIGHT"] != "1080" || flagshipEnv["OMP_FRAMERATE_NUM"] != "50" {
		t.Fatalf("flagship role extraEnv = %+v, want 1080p50", flagshipEnv)
	}
}

// TestInstanceRestartedRewiresAffectedRole ist die workflows-Seite von
// K7-Teil-1 (docs/END-GOAL-FEATURES.md §7.3a/§7.6, launcher.
// RestartObserver): nachdem eine Rollen-Instanz vom Launcher automatisch
// neu gestartet wurde (neue Registrierung unter derselben Instanz-ID,
// aber neuer Node-/Sender-ID — ein Neustart bekommt i. d. R. eine neue
// NMOS-Node-Identität), muss der Workflow die betroffene Connection neu
// auflösen, ohne dass der Nutzer den Workflow manuell neu startet.
func TestInstanceRestartedRewiresAffectedRole(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, g, l)

	def := Definition{
		Roles: []Role{
			{Name: "src", NodeType: "omp-source"},
			{Name: "view", NodeType: "omp-viewer"},
		},
		Connections: []Connection{{FromRole: "src", ToRole: "view"}},
	}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		startedCount := len(l.started)
		l.mu.Unlock()
		if startedCount == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	srcInstance, viewInstance := l.instanceIDFor("omp-source"), l.instanceIDFor("omp-viewer")
	nodes.add(registry.NodeView{ID: "node-src", InstanceID: srcInstance, Senders: []registry.SenderView{{ID: "send-1"}}})
	nodes.add(registry.NodeView{ID: "node-view", InstanceID: viewInstance, Receivers: []registry.ReceiverView{{ID: "recv-1"}}})
	waitForStatus(t, svc, wf.ID, StatusStarted)

	g.mu.Lock()
	initialCalls := len(g.calls)
	g.mu.Unlock()
	if initialCalls != 1 {
		t.Fatalf("connect calls after start = %d, want 1", initialCalls)
	}

	// Neustart simulieren: die alte Registrierung ist bewusst noch NICHT
	// weg (per SIGKILL beendete Prozesse melden sich nicht selbst ab —
	// die alte NMOS-Registrierung lebt bis zu ihrem Heartbeat-Timeout
	// neben der neuen weiter). Live per kill -9 gefunden: ohne die
	// excludeNodeID-Unterscheidung in awaitFreshRegistration matcht
	// findByInstanceID sofort die alte, noch nicht abgelaufene
	// Registrierung und die Connection bleibt auf deren (bald totem)
	// Sender stehen, statt auf den neuen umzuschwenken.
	nodes.add(registry.NodeView{ID: "node-src-2", InstanceID: srcInstance, Senders: []registry.SenderView{{ID: "send-2"}}})
	svc.InstanceRestarted(srcInstance)

	deadline = time.Now().Add(2 * time.Second)
	var wfAfter Workflow
	for time.Now().Before(deadline) {
		wfAfter, err = svc.Get(wf.ID)
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if wfAfter.Runtime["src"].NodeID == "node-src-2" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if wfAfter.Runtime["src"].NodeID != "node-src-2" {
		t.Fatalf("Runtime[\"src\"].NodeID = %q, want it updated to node-src-2 after the restart", wfAfter.Runtime["src"].NodeID)
	}

	waitForConnectCalls(g, 2)
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.calls) != 2 {
		t.Fatalf("connect calls after restart = %+v, want a second call with the new sender", g.calls)
	}
	if g.calls[1].fromSender != "send-2" || g.calls[1].toReceiver != "recv-1" {
		t.Errorf("second connect call = %+v, want send-2 -> recv-1", g.calls[1])
	}
}

// TestInstanceRestartedIgnoresInstanceOutsideAnyWorkflow stellt sicher,
// dass ein direkt über den Katalog gestarteter Node (kein Workflow)
// keinen Effekt hat — InstanceRestarted muss dafür still bleiben, nicht
// mit einem Fehler oder einem Registrierungs-Timeout enden.
func TestInstanceRestartedIgnoresInstanceOutsideAnyWorkflow(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	svc.InstanceRestarted("some-standalone-instance")
	// rewireAfterRestart läuft in einer eigenen Goroutine — kurz Zeit
	// geben, damit ein eventueller (falscher) Zugriff überhaupt
	// stattfinden könnte, dann prüfen, dass nichts angelegt wurde.
	time.Sleep(50 * time.Millisecond)
	wfs, err := svc.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(wfs) != 0 {
		t.Errorf("List() = %+v, want no workflows created as a side effect", wfs)
	}
}

// TestRestartRoleAppliesNewFormatAndReconnects (Nutzerwunsch 2026-07-29:
// "scaler hat immer noch keine Auswahl im Property-Editor für Format")
// deckt den gewählten Ansatz ab: nur EINE Rolle eines laufenden
// Workflows neu starten, mit neuem role.Format, ohne den Rest zu
// stoppen — Format landet in der Definition, alte Instanz wird
// gestoppt, neue mit den passenden OMP_WIDTH/HEIGHT/FRAMERATE-Envs
// gestartet, betroffene Connections werden neu angewendet.
func TestRestartRoleAppliesNewFormatAndReconnects(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, g, l)

	def := Definition{
		Roles: []Role{
			{Name: "src", NodeType: "omp-source"},
			{Name: "scaler", NodeType: "omp-scaler"},
		},
		Connections: []Connection{{FromRole: "src", ToRole: "scaler"}},
	}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		startedCount := len(l.started)
		l.mu.Unlock()
		if startedCount == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	srcInstance, scalerInstance := l.instanceIDFor("omp-source"), l.instanceIDFor("omp-scaler")
	nodes.add(registry.NodeView{ID: "node-src", InstanceID: srcInstance, Senders: []registry.SenderView{{ID: "send-1", Format: formatVideo}}})
	nodes.add(registry.NodeView{ID: "node-scaler", InstanceID: scalerInstance, Receivers: []registry.ReceiverView{{ID: "recv-1", Format: formatVideo}}})
	waitForStatus(t, svc, wf.ID, StatusStarted)

	if err := svc.RestartRole(context.Background(), wf.ID, "scaler", "1080p50", nil); err != nil {
		t.Fatalf("RestartRole() error = %v", err)
	}

	// role.Format persistiert sofort, synchron (nicht erst nach dem
	// Hintergrund-Neustart) — Nutzer soll die Auswahl sofort im
	// Property-Panel bestätigt sehen.
	wfAfterCall, err := svc.Get(wf.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	gotFormat := ""
	for _, r := range wfAfterCall.Definition.Roles {
		if r.Name == "scaler" {
			gotFormat = r.Format
		}
	}
	if gotFormat != "1080p50" {
		t.Fatalf("role.Format = %q, want 1080p50 immediately after RestartRole()", gotFormat)
	}

	// Neue Registrierung für die neue Instanz simulieren (anderer Sender
	// als zuvor, wie bei einem echten Rebuild mit neuer Auflösung).
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		stoppedOld := len(l.stopped) > 0 && l.stopped[0] == scalerInstance
		l.mu.Unlock()
		if stoppedOld {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	newScalerInstance := l.instanceIDFor("omp-scaler")
	if newScalerInstance == scalerInstance {
		t.Fatalf("expected a new omp-scaler instance to have been started, still see the old one %q", scalerInstance)
	}
	nodes.add(registry.NodeView{ID: "node-scaler-2", InstanceID: newScalerInstance, Receivers: []registry.ReceiverView{{ID: "recv-2", Format: formatVideo}}})

	deadline = time.Now().Add(2 * time.Second)
	var wfAfter Workflow
	for time.Now().Before(deadline) {
		wfAfter, err = svc.Get(wf.ID)
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if wfAfter.Runtime["scaler"].NodeID == "node-scaler-2" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if wfAfter.Runtime["scaler"].NodeID != "node-scaler-2" {
		t.Fatalf("Runtime[\"scaler\"].NodeID = %q, want it updated to node-scaler-2 after the role restart", wfAfter.Runtime["scaler"].NodeID)
	}

	l.mu.Lock()
	env := l.lastExtraEnv["omp-scaler"]
	l.mu.Unlock()
	if env["OMP_WIDTH"] != "1920" || env["OMP_HEIGHT"] != "1080" || env["OMP_FRAMERATE_NUM"] != "50" {
		t.Errorf("new instance extraEnv = %+v, want 1920x1080@50 from the 1080p50 preset", env)
	}

	waitForConnectCalls(g, 2)
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.calls) != 2 {
		t.Fatalf("connect calls after role restart = %+v, want a second call reconnecting to the new receiver", g.calls)
	}
	if g.calls[1].fromSender != "send-1" || g.calls[1].toReceiver != "recv-2" {
		t.Errorf("second connect call = %+v, want send-1 -> recv-2", g.calls[1])
	}
}

// TestRestartRoleCapturesAndRestoresNodeState (Nutzerfund 2026-08-24:
// "multiviewer-pip-layout nach Rollen-Neustart verloren") deckt eine
// zuvor fehlende Verdrahtung ab: RestartRole nutzte das bereits für
// executeMigration (migration.go)/promoteStandby (failover.go) gebaute
// Capture/Restore-Muster (state.go, GET/POST /state) nicht — ein
// Format-/Ebenen-Neustart im Property-Panel verlor dadurch jeden Node-
// internen /state-Zustand (z. B. omp-multiviewer-customs Pip-Layout),
// obwohl Connections danach korrekt neu angewendet wurden.
func TestRestartRoleCapturesAndRestoresNodeState(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	var mu sync.Mutex
	var postedBodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/state":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"state":{"pips":[{"id":"p1"}]}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/state":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			postedBodies = append(postedBodies, string(body))
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	svc := &Service{store: newFakeStore(), nodes: nodes, graph: g, launcher: l, migrations: newMigrationState(), httpClient: http.DefaultClient}

	def := Definition{Roles: []Role{{Name: "mv", NodeType: "omp-multiviewer-custom"}}}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		startedCount := len(l.started)
		l.mu.Unlock()
		if startedCount == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mvInstance := l.instanceIDFor("omp-multiviewer-custom")
	nodes.add(registry.NodeView{ID: "node-mv", InstanceID: mvInstance, APIBaseURL: srv.URL})
	waitForStatus(t, svc, wf.ID, StatusStarted)

	if err := svc.RestartRole(context.Background(), wf.ID, "mv", "", nil); err != nil {
		t.Fatalf("RestartRole() error = %v", err)
	}

	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		stoppedOld := len(l.stopped) > 0 && l.stopped[0] == mvInstance
		l.mu.Unlock()
		if stoppedOld {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	newInstance := l.instanceIDFor("omp-multiviewer-custom")
	if newInstance == mvInstance {
		t.Fatalf("expected a new omp-multiviewer-custom instance after restart, still see %q", mvInstance)
	}
	nodes.add(registry.NodeView{ID: "node-mv-2", InstanceID: newInstance, APIBaseURL: srv.URL})

	deadline = time.Now().Add(2 * time.Second)
	var wfAfter Workflow
	for time.Now().Before(deadline) {
		wfAfter, err = svc.Get(wf.ID)
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if wfAfter.Runtime["mv"].NodeID == "node-mv-2" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if wfAfter.Runtime["mv"].NodeID != "node-mv-2" {
		t.Fatalf("Runtime[\"mv\"].NodeID = %q, want node-mv-2", wfAfter.Runtime["mv"].NodeID)
	}

	// restoreOneRoleState läuft asynchron innerhalb von runRestartRole,
	// NACH awaitRegistration — und awaitRegistration persistiert NodeID
	// bereits selbst (Zwischen-Commit, service.go). Die oben gepollte
	// NodeID garantiert den POST also NICHT (frühere Annahme hier war
	// falsch, sporadischer Fehlschlag unter Voll-Last, Nachtrag 270) —
	// auf den POST selbst warten.
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(postedBodies)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(postedBodies) == 0 {
		t.Fatalf("expected the captured /state to be POSTed back to the new instance, got no POST /state calls")
	}
	if !strings.Contains(postedBodies[len(postedBodies)-1], `"p1"`) {
		t.Fatalf("last POST /state body = %q, want it to contain the captured pip layout", postedBodies[len(postedBodies)-1])
	}
}

func TestRestartRoleRejectsUnknownFormat(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	def := Definition{Roles: []Role{{Name: "scaler", NodeType: "omp-scaler"}}}
	wf, _ := svc.Create("wf", def, nil, "")
	started := wf
	started.Status = StatusStarted
	started.Runtime = map[string]RoleRuntime{"scaler": {InstanceID: "inst-1", NodeID: "node-1"}}

	store := svc.store.(*fakeStore)
	store.Put(started)

	err := svc.RestartRole(context.Background(), wf.ID, "scaler", "not-a-real-format", nil)
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("RestartRole() error = %v, want ErrValidation", err)
	}
}

func TestRestartRoleRequiresStartedWorkflow(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	def := Definition{Roles: []Role{{Name: "scaler", NodeType: "omp-scaler"}}}
	wf, _ := svc.Create("wf", def, nil, "") // stays "stopped"

	err := svc.RestartRole(context.Background(), wf.ID, "scaler", "1080p50", nil)
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("RestartRole() error = %v, want ErrNotRunning", err)
	}
}

// TestRestartRoleMixerLevelsIndependentOfFormat (Nutzerwunsch 2026-08-24:
// "im laufenden Betrieb im property panel, mit restart aber reconnect
// aller zuvor aufgelegten quellen") deckt den *int-Grund aus
// handleRestartWorkflowRole ab: ein Restart, der nur mixerLevels setzt
// (format=="", mixerLevels!=nil), darf role.Format nicht auf ""
// zurücksetzen, und umgekehrt darf ein reiner Format-Restart
// (mixerLevels==nil) eine zuvor gesetzte role.MixerLevels nicht auf 0
// zurücksetzen — das omp-video-mixer-me-eigene UI-Bundle (Ebenen-
// Sektion) und die generische Format-Sektion im Property-Panel
// (flow-canvas.ts) sind unabhängige Buttons/Requests.
func TestRestartRoleMixerLevelsIndependentOfFormat(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes := &fakeNodeLister{}
	g := &fakeGraph{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, g, l)

	def := Definition{Roles: []Role{{Name: "mixer", NodeType: "omp-video-mixer-me"}}}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		startedCount := len(l.started)
		l.mu.Unlock()
		if startedCount == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mixerInstance := l.instanceIDFor("omp-video-mixer-me")
	nodes.add(registry.NodeView{ID: "node-mixer", InstanceID: mixerInstance})
	waitForStatus(t, svc, wf.ID, StatusStarted)

	levels := 3
	if err := svc.RestartRole(context.Background(), wf.ID, "mixer", "", &levels); err != nil {
		t.Fatalf("RestartRole(mixerLevels=3) error = %v", err)
	}
	wfAfter, err := svc.Get(wf.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	role, _ := roleByName(wfAfter, "mixer")
	if role.MixerLevels != 3 || role.Format != "" {
		t.Fatalf("role after mixerLevels-only restart = %+v, want MixerLevels=3, Format=\"\"", role)
	}

	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		stoppedOld := len(l.stopped) > 0 && l.stopped[0] == mixerInstance
		l.mu.Unlock()
		if stoppedOld {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	secondInstance := l.instanceIDFor("omp-video-mixer-me")
	if secondInstance == mixerInstance {
		t.Fatalf("expected a new omp-video-mixer-me instance after restart, still see %q", mixerInstance)
	}
	nodes.add(registry.NodeView{ID: "node-mixer-2", InstanceID: secondInstance})

	deadline = time.Now().Add(2 * time.Second)
	var wfAfter2 Workflow
	for time.Now().Before(deadline) {
		wfAfter2, err = svc.Get(wf.ID)
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if wfAfter2.Runtime["mixer"].NodeID == "node-mixer-2" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if wfAfter2.Runtime["mixer"].NodeID != "node-mixer-2" {
		t.Fatalf("Runtime[\"mixer\"].NodeID = %q, want node-mixer-2", wfAfter2.Runtime["mixer"].NodeID)
	}

	l.mu.Lock()
	env := l.lastExtraEnv["omp-video-mixer-me"]
	l.mu.Unlock()
	if env["OMP_ME_LEVELS"] != "3" {
		t.Fatalf("extraEnv after mixerLevels restart = %+v, want OMP_ME_LEVELS=3", env)
	}

	// Zweiter Restart: nur format setzen (mixerLevels==nil) — darf die
	// zuvor gesetzte MixerLevels==3 NICHT auf 0 zurücksetzen.
	if err := svc.RestartRole(context.Background(), wf.ID, "mixer", "1080p50", nil); err != nil {
		t.Fatalf("RestartRole(format only) error = %v", err)
	}
	wfAfter3, err := svc.Get(wf.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	role3, _ := roleByName(wfAfter3, "mixer")
	if role3.MixerLevels != 3 || role3.Format != "1080p50" {
		t.Fatalf("role after format-only restart = %+v, want MixerLevels still 3, Format=1080p50", role3)
	}
}

func TestStartFailsWhenRegistrationTimesOut(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(100 * time.Millisecond)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")

	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	failed := waitForStatus(t, svc, wf.ID, StatusFailed)
	if failed.Error == "" {
		t.Errorf("Error = %q, want a timeout message", failed.Error)
	}
}

func TestStartFailsWhenLauncherErrors(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{startErr: errors.New("boom")})
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")

	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	failed := waitForStatus(t, svc, wf.ID, StatusFailed)
	if failed.Error == "" {
		t.Errorf("Error = %q, want a launcher-error message", failed.Error)
	}
}

func TestStopStopsAllRunningRoles(t *testing.T) {
	store := newFakeStore()
	l := &fakeLauncher{}
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, l)

	wf, _ := svc.Create("wf", Definition{Roles: []Role{
		{Name: "src", NodeType: "omp-source"},
		{Name: "view", NodeType: "omp-viewer"},
	}}, nil, "")
	running := wf
	running.Status = StatusStarted
	running.Runtime = map[string]RoleRuntime{
		"src":  {InstanceID: "inst-src", NodeID: "node-src"},
		"view": {InstanceID: "inst-view", NodeID: "node-view"},
	}
	store.Put(running)

	if err := svc.Stop(context.Background(), wf.ID, false); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	stopped := waitForStatus(t, svc, wf.ID, StatusStopped)
	if len(stopped.Runtime) != 0 {
		t.Errorf("Runtime = %+v, want empty after stop", stopped.Runtime)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.stopped) != 2 {
		t.Fatalf("stopped instances = %v, want 2", l.stopped)
	}
}

// Regression (Nutzerfund 2026-11-05): wurde der Node einer Rolle von Hand im laufenden Workflow gestoppt, meldete der Launcher
// beim Workflow-Stopp "unknown instance" — der ganze Workflow wurde "failed" und ließ sich nicht mehr löschen.
func TestStopTreatsAlreadyGoneInstanceAsStopped(t *testing.T) {
	store := newFakeStore()
	l := &fakeLauncher{stopErrs: map[string]error{"inst-view": launcher.ErrUnknownInstance}}
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, l)

	wf, _ := svc.Create("wf", Definition{Roles: []Role{
		{Name: "src", NodeType: "omp-source"},
		{Name: "view", NodeType: "omp-viewer"},
	}}, nil, "")
	running := wf
	running.Status = StatusStarted
	running.Runtime = map[string]RoleRuntime{
		"src":  {InstanceID: "inst-src", NodeID: "node-src"},
		"view": {InstanceID: "inst-view", NodeID: "node-view"},
	}
	store.Put(running)

	if err := svc.Stop(context.Background(), wf.ID, false); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	stopped := waitForStatus(t, svc, wf.ID, StatusStopped)
	if stopped.Error != "" {
		t.Errorf("Error = %q, want empty", stopped.Error)
	}
}

func TestStopRequiresRunning(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")

	if err := svc.Stop(context.Background(), wf.ID, false); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Stop() error = %v, want ErrNotRunning", err)
	}
}

// --- D7 Teil 2: Stop-Sicherheitsabfrage (confirm_stop) ---

func TestStopRequiresConfirmationWhenConfirmStopSet(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	def := Definition{
		Roles:    []Role{{Name: "src", NodeType: "omp-source"}},
		Settings: Settings{ConfirmStop: true},
	}
	wf, _ := svc.Create("wf", def, nil, "")
	started := wf
	started.Status = StatusStarted
	store.Put(started)

	if err := svc.Stop(context.Background(), wf.ID, false); !errors.Is(err, ErrConfirmationRequired) {
		t.Fatalf("Stop(confirm=false) error = %v, want ErrConfirmationRequired", err)
	}

	// Nach der abgelehnten Anfrage muss der Workflow weiterhin "started"
	// sein (kein Teilfortschritt Richtung "stopping").
	stillStarted, _ := svc.Get(wf.ID)
	if stillStarted.Status != StatusStarted {
		t.Fatalf("Status after rejected Stop() = %q, want unchanged %q", stillStarted.Status, StatusStarted)
	}

	if err := svc.Stop(context.Background(), wf.ID, true); err != nil {
		t.Fatalf("Stop(confirm=true) error = %v, want nil", err)
	}
}

func TestStopWithoutConfirmStopSettingIgnoresConfirmFlag(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")
	started := wf
	started.Status = StatusStarted
	store.Put(started)

	// Kein confirm_stop gesetzt: confirm=false (unverändertes
	// Vor-D7-Teil-2-Verhalten) darf nicht plötzlich abgelehnt werden.
	if err := svc.Stop(context.Background(), wf.ID, false); err != nil {
		t.Fatalf("Stop(confirm=false) error = %v, want nil (ConfirmStop not set)", err)
	}
}

// --- Nachtrag 99: Auto-Placement ersetzt die harte D7-Teil-2-Vorprüfung ---

// fakeResourcePrecheck simuliert *placement.Engine für service_test.go
// (keine echte Engine mit Postgres-Profile-Store nötig, gleiches Muster
// wie fakeLauncher/fakeNodeLister/fakeGraph). altHostID ist der Host, auf
// den SelectHost ausweicht, wenn PreferredHostID in deniedHosts steht —
// ein simples Test-Double, keine echte Kandidatenliste wie die reale
// Engine (die hat eigene SelectHost-Tests in placement_test.go).
type fakeResourcePrecheck struct {
	deniedHosts map[string]string // hostID -> Ablehnungsgrund
	altHostID   string
}

func (f *fakeResourcePrecheck) CheckHost(hostID, nodeType string) (string, bool) {
	if reason, denied := f.deniedHosts[hostID]; denied {
		return reason, false
	}
	return "", true
}

func (f *fakeResourcePrecheck) SelectHost(req placement.PlacementRequest, _ placement.Occupancy) placement.PlacementResult {
	if reason, denied := f.deniedHosts[req.PreferredHostID]; denied && req.PreferredHostID != "" {
		return placement.PlacementResult{HostID: f.altHostID, Reason: "ausgewichen: " + reason}
	}
	return placement.PlacementResult{HostID: req.PreferredHostID}
}

func (f *fakeResourcePrecheck) ProjectedLoad(nodeType, hostID string) profiles.Snapshot {
	return profiles.Snapshot{}
}

func TestStartFallsBackToAlternativeHostWhenPreferredIsOverloaded(t *testing.T) {
	nodes := &fakeNodeLister{}
	l := &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, &fakeGraph{}, l)
	svc.resources = &fakeResourcePrecheck{
		deniedHosts: map[string]string{"host-1": "CPU 95% über dem Schwellwert"},
		altHostID:   "host-2",
	}

	def := Definition{Roles: []Role{{Name: "src", NodeType: "omp-source", HostID: "host-1"}}}
	wf, _ := svc.Create("wf", def, nil, "")

	// Nachtrag 99: Start() schlägt nicht mehr wegen Ressourcenüberlastung
	// fehl — es findet immer einen Host (hier: den simulierten Ausweich-
	// host-2 statt des überlasteten host-1).
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v, want nil (must succeed by placing on an alternative host)", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		startedCount := len(l.started)
		l.mu.Unlock()
		if startedCount == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	srcInstance := l.instanceIDFor("omp-source")
	nodes.add(registry.NodeView{ID: "node-src", InstanceID: srcInstance})

	started := waitForStatus(t, svc, wf.ID, StatusStarted)
	if started.Runtime["src"].HostID != "host-2" {
		t.Fatalf("Runtime[src].HostID = %q, want %q (resolved via SelectHost fallback, not the overloaded preference)", started.Runtime["src"].HostID, "host-2")
	}
}

func TestStartIgnoresResourceCheckForLocalRoles(t *testing.T) {
	store := newFakeStore()
	l := &fakeLauncher{}
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, l)
	// Alle Hosts abgelehnt — betrifft aber nur Rollen mit gesetzter
	// HostID; eine lokale Rolle (HostID leer) hat dafür heute keine
	// Telemetrie-Grundlage (s. checkResources-Doku) und darf nicht
	// blockiert werden.
	svc.resources = &fakeResourcePrecheck{deniedHosts: map[string]string{"": "sollte nie geprüft werden"}}

	def := Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}
	wf, _ := svc.Create("wf", def, nil, "")

	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v, want nil (local role must not be resource-checked)", err)
	}
}

// --- D7 Teil 2: Schedule-Validierung ---

func TestCreateRejectsScheduleWithUnknownKind(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	def := Definition{
		Roles:     []Role{{Name: "src", NodeType: "omp-source"}},
		Schedules: []Schedule{{ID: "s1", Kind: "monthly", Action: ScheduleActionStart}},
	}
	if _, err := svc.Create("wf", def, nil, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want ErrValidation", err)
	}
}

func TestCreateRejectsOnceScheduleWithoutAt(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	def := Definition{
		Roles:     []Role{{Name: "src", NodeType: "omp-source"}},
		Schedules: []Schedule{{ID: "s1", Kind: ScheduleOnce, Action: ScheduleActionStart}},
	}
	if _, err := svc.Create("wf", def, nil, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want ErrValidation", err)
	}
}

func TestCreateRejectsDailyScheduleWithInvalidTimeOfDay(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	def := Definition{
		Roles:     []Role{{Name: "src", NodeType: "omp-source"}},
		Schedules: []Schedule{{ID: "s1", Kind: ScheduleDaily, Action: ScheduleActionStart, TimeOfDay: "25:00"}},
	}
	if _, err := svc.Create("wf", def, nil, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want ErrValidation", err)
	}
}

func TestCreateRejectsWeeklyScheduleWithoutWeekday(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	def := Definition{
		Roles:     []Role{{Name: "src", NodeType: "omp-source"}},
		Schedules: []Schedule{{ID: "s1", Kind: ScheduleWeekly, Action: ScheduleActionStart, TimeOfDay: "08:00"}},
	}
	if _, err := svc.Create("wf", def, nil, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want ErrValidation", err)
	}
}

func TestCreateAcceptsValidSchedules(t *testing.T) {
	svc := &Service{store: newFakeStore()}
	at := time.Now().Add(time.Hour)
	weekday := 3
	def := Definition{
		Roles: []Role{{Name: "src", NodeType: "omp-source"}},
		Schedules: []Schedule{
			{ID: "s1", Kind: ScheduleOnce, Action: ScheduleActionStart, At: &at},
			{ID: "s2", Kind: ScheduleDaily, Action: ScheduleActionStop, TimeOfDay: "22:00"},
			{ID: "s3", Kind: ScheduleWeekly, Action: ScheduleActionStart, TimeOfDay: "08:00", Weekday: &weekday},
		},
	}
	if _, err := svc.Create("wf", def, nil, ""); err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
}

// --- Kapitel 12 Teil 3: Pause/Resume ---

func TestPauseStopsRunningRolesAndLandsInPaused(t *testing.T) {
	store := newFakeStore()
	l := &fakeLauncher{}
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, l)

	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")
	running := wf
	running.Status = StatusStarted
	running.Runtime = map[string]RoleRuntime{"src": {InstanceID: "inst-src", NodeID: "node-src"}}
	store.Put(running)

	if err := svc.Pause(context.Background(), wf.ID, false); err != nil {
		t.Fatalf("Pause() error = %v", err)
	}

	paused := waitForStatus(t, svc, wf.ID, StatusPaused)
	if len(paused.Runtime) != 0 {
		t.Errorf("Runtime = %+v, want empty after pause (same resource effect as stop)", paused.Runtime)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.stopped) != 1 || l.stopped[0] != "inst-src" {
		t.Errorf("launcher.Stop() calls = %+v, want exactly one for inst-src", l.stopped)
	}
}

func TestPauseRequiresRunning(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")

	if err := svc.Pause(context.Background(), wf.ID, false); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Pause() error = %v, want ErrNotRunning", err)
	}
}

func TestPauseRequiresConfirmationWhenConfirmStopSet(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	def := Definition{
		Roles:    []Role{{Name: "src", NodeType: "omp-source"}},
		Settings: Settings{ConfirmStop: true},
	}
	wf, _ := svc.Create("wf", def, nil, "")
	started := wf
	started.Status = StatusStarted
	store.Put(started)

	if err := svc.Pause(context.Background(), wf.ID, false); !errors.Is(err, ErrConfirmationRequired) {
		t.Fatalf("Pause(confirm=false) error = %v, want ErrConfirmationRequired", err)
	}
	if err := svc.Pause(context.Background(), wf.ID, true); err != nil {
		t.Fatalf("Pause(confirm=true) error = %v, want nil", err)
	}
}

func TestStartResumesFromPaused(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	store := newFakeStore()
	nodes := &fakeNodeLister{}
	l := &fakeLauncher{}
	svc := newTestService(store, nodes, &fakeGraph{}, l)

	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")
	paused := wf
	paused.Status = StatusPaused
	store.Put(paused)

	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() from paused error = %v, want nil (Resume = normaler Start)", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		started := len(l.started) > 0
		l.mu.Unlock()
		if started {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	l.mu.Lock()
	startCount := len(l.started)
	l.mu.Unlock()
	if startCount != 1 {
		t.Fatalf("launcher.Start() calls = %d, want exactly 1 (fresh provisioning on resume)", startCount)
	}
}

func TestDeleteAllowsPaused(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")
	paused := wf
	paused.Status = StatusPaused
	store.Put(paused)

	if err := svc.Delete(wf.ID); err != nil {
		t.Fatalf("Delete() from paused error = %v, want nil", err)
	}
}

func TestUpdateAllowsPaused(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")
	paused := wf
	paused.Status = StatusPaused
	store.Put(paused)

	if _, err := svc.Update(wf.ID, "renamed", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}); err != nil {
		t.Fatalf("Update() from paused error = %v, want nil", err)
	}
}

// Bugfix 2026-07-26 (Nutzerwunsch: einen laufenden Workflow "wie eine
// Gruppe" betreten und den aktuellen Live-Stand als neue Definition
// speichern) — Update() akzeptiert jetzt auch "started", s. dortige
// Doku für die Sicherheitsbegründung.
func TestUpdateAllowsStarted(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")
	started := wf
	started.Status = StatusStarted
	store.Put(started)

	if _, err := svc.Update(wf.ID, "renamed", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}); err != nil {
		t.Fatalf("Update() from started error = %v, want nil", err)
	}
}

// --- Kapitel 12 Teil 3: Export/Import ---

func TestExportRoundTripsDefinition(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	def := Definition{
		Roles:       []Role{{Name: "src", NodeType: "omp-source"}, {Name: "view", NodeType: "omp-viewer"}},
		Connections: []Connection{{FromRole: "src", ToRole: "view"}},
	}
	wf, err := svc.Create("Regieplatz 1", def, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	exported, err := svc.Export(wf.ID, false)
	if err != nil {
		t.Fatalf("Export() error = %v", err)
	}
	if exported.Name != "Regieplatz 1" || len(exported.Definition.Roles) != 2 || len(exported.Definition.Connections) != 1 {
		t.Fatalf("Export() = %+v, want roundtripped definition", exported)
	}
	if exported.Version != exportVersion {
		t.Fatalf("Export().Version = %d, want %d", exported.Version, exportVersion)
	}
}

func TestExportUnknownWorkflowReturnsNotFound(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})
	if _, err := svc.Export("does-not-exist", false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Export() error = %v, want ErrNotFound", err)
	}
}

// TestExportOmitsBindingsByDefault deckt den in ExportedWorkflow.Bindings
// dokumentierten Grundsatz ab ("ohne Nutzerdaten mitzuschleppen"): ohne
// includeBindings=true bleibt das Feld leer, selbst wenn Bindungen für
// den Workflow existieren.
func TestExportOmitsBindingsByDefault(t *testing.T) {
	az := &fakeAuthzBinder{}
	svc := &Service{store: newFakeStore(), nodes: &fakeNodeLister{}, graph: &fakeGraph{}, launcher: &fakeLauncher{}, authz: az}
	wf, err := svc.Create("Regieplatz 1", Definition{Roles: []Role{{Name: "mixer", NodeType: "omp-video-mixer-me"}}}, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := az.Create("bildmeister", wf.ID, "mixer", authz.VerbOperate); err != nil {
		t.Fatalf("az.Create() error = %v", err)
	}

	exported, err := svc.Export(wf.ID, false)
	if err != nil {
		t.Fatalf("Export() error = %v", err)
	}
	if len(exported.Bindings) != 0 {
		t.Fatalf("Export(includeBindings=false).Bindings = %+v, want empty", exported.Bindings)
	}

	exportedWithBindings, err := svc.Export(wf.ID, true)
	if err != nil {
		t.Fatalf("Export(includeBindings=true) error = %v", err)
	}
	if len(exportedWithBindings.Bindings) != 1 || exportedWithBindings.Bindings[0].Subject != "bildmeister" || exportedWithBindings.Bindings[0].Role != "mixer" {
		t.Fatalf("Export(includeBindings=true).Bindings = %+v, want one bildmeister/mixer binding", exportedWithBindings.Bindings)
	}
}

// TestDeleteCascadesRoleBindings deckt den Nutzerwunsch 2026-07-28 ab:
// ein endgültig gelöschter Workflow darf keine verwaisten Bindungen
// zurücklassen.
func TestDeleteCascadesRoleBindings(t *testing.T) {
	az := &fakeAuthzBinder{}
	svc := &Service{store: newFakeStore(), nodes: &fakeNodeLister{}, graph: &fakeGraph{}, launcher: &fakeLauncher{}, authz: az}
	wf, err := svc.Create("Regieplatz 1", Definition{Roles: []Role{{Name: "mixer", NodeType: "omp-video-mixer-me"}}}, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := az.Create("bildmeister", wf.ID, "mixer", authz.VerbOperate); err != nil {
		t.Fatalf("az.Create() error = %v", err)
	}
	if _, err := az.Create("other-user", "some-other-workflow", authz.AnyNode, authz.VerbAdmin); err != nil {
		t.Fatalf("az.Create() error = %v", err)
	}

	if err := svc.Delete(wf.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	remaining, err := az.LoadByWorkflow(wf.ID)
	if err != nil {
		t.Fatalf("LoadByWorkflow() error = %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("LoadByWorkflow(%s) after Delete = %+v, want empty", wf.ID, remaining)
	}
	if len(az.snapshot()) != 1 {
		t.Fatalf("unrelated bindings for other workflows = %+v, want exactly the one untouched binding", az.snapshot())
	}
}

// TestImportRestoresBindingsFromExport deckt den Nutzerwunsch
// 2026-07-28 ab: Export(includeBindings=true) → Import stellt dieselben
// Bindungen gegen die neue Workflow-ID wieder her.
func TestImportRestoresBindingsFromExport(t *testing.T) {
	az := &fakeAuthzBinder{}
	l := &fakeLauncher{catalog: []launcher.CatalogEntry{{Type: "omp-video-mixer-me"}}}
	svc := &Service{store: newFakeStore(), nodes: &fakeNodeLister{}, graph: &fakeGraph{}, launcher: l, authz: az}

	wf, err := svc.Create("Regieplatz 1", Definition{Roles: []Role{{Name: "mixer", NodeType: "omp-video-mixer-me"}}}, nil, "")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := az.Create("bildmeister", wf.ID, "mixer", authz.VerbOperate); err != nil {
		t.Fatalf("az.Create() error = %v", err)
	}
	exported, err := svc.Export(wf.ID, true)
	if err != nil {
		t.Fatalf("Export() error = %v", err)
	}

	if err := svc.Delete(wf.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	reimported, err := svc.Import(exported, "")
	if err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	if reimported.ID == wf.ID {
		t.Fatalf("Import() reused the deleted workflow's id, want a fresh one")
	}

	restored, err := az.LoadByWorkflow(reimported.ID)
	if err != nil {
		t.Fatalf("LoadByWorkflow() error = %v", err)
	}
	if len(restored) != 1 || restored[0].Subject != "bildmeister" || restored[0].NodeID != "mixer" || restored[0].Verb != authz.VerbOperate {
		t.Fatalf("LoadByWorkflow(%s) after Import = %+v, want the restored bildmeister/mixer binding", reimported.ID, restored)
	}
}

func TestImportRejectsUnknownNodeType(t *testing.T) {
	l := &fakeLauncher{catalog: []launcher.CatalogEntry{{Type: "omp-source"}}}
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, l)

	exported := ExportedWorkflow{
		Version: 1,
		Name:    "Imported",
		Definition: Definition{
			Roles: []Role{{Name: "gone", NodeType: "omp-does-not-exist"}},
		},
	}
	if _, err := svc.Import(exported, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("Import() error = %v, want ErrValidation (unknown catalog type must not create an import torso)", err)
	}
}

func TestImportCreatesStoppedWorkflow(t *testing.T) {
	l := &fakeLauncher{catalog: []launcher.CatalogEntry{{Type: "omp-source"}}}
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, l)

	exported := ExportedWorkflow{
		Version:    1,
		Name:       "Imported Regieplatz",
		Definition: Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}},
	}
	wf, err := svc.Import(exported, "")
	if err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	if wf.Name != "Imported Regieplatz" || wf.Status != StatusStopped || len(wf.Definition.Roles) != 1 {
		t.Fatalf("Import() = %+v, want a new stopped workflow with the imported definition", wf)
	}
}

func TestImportDedupesNameCollisionWithSuffix(t *testing.T) {
	l := &fakeLauncher{catalog: []launcher.CatalogEntry{{Type: "omp-source"}}}
	svc := newTestService(newFakeStore(), &fakeNodeLister{}, &fakeGraph{}, l)

	def := Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}
	if _, err := svc.Create("Regieplatz 1", def, nil, ""); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	imported, err := svc.Import(ExportedWorkflow{Version: 1, Name: "Regieplatz 1", Definition: def}, "")
	if err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	if imported.Name == "Regieplatz 1" {
		t.Fatalf("Import().Name = %q, want a disambiguated suffix (name collision), not the original", imported.Name)
	}
}

// --- Kapitel 12 Teil 4: Workflow-Scope-AuthZ (FindRoleForNode) ---

func TestFindRoleForNodeReturnsWorkflowAndRole(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})

	wf, _ := svc.Create("Regieplatz 1", Definition{Roles: []Role{
		{Name: "mixer", NodeType: "omp-video-mixer-me"},
		{Name: "audio", NodeType: "omp-audio-mixer"},
	}}, nil, "")
	started := wf
	started.Status = StatusStarted
	started.Runtime = map[string]RoleRuntime{
		"mixer": {InstanceID: "inst-mixer", NodeID: "node-mixer"},
		"audio": {InstanceID: "inst-audio", NodeID: "node-audio"},
	}
	store.Put(started)

	workflowID, workflowName, role, ok := svc.FindRoleForNode("node-mixer")
	if !ok || workflowID != wf.ID || workflowName != "Regieplatz 1" || role != "mixer" {
		t.Fatalf("FindRoleForNode(node-mixer) = (%q, %q, %q, %v), want (%q, %q, %q, true)", workflowID, workflowName, role, ok, wf.ID, "Regieplatz 1", "mixer")
	}
}

func TestFindRoleForNodeNotFoundForUnknownNode(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})

	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")
	started := wf
	started.Status = StatusStarted
	started.Runtime = map[string]RoleRuntime{"src": {InstanceID: "inst-src", NodeID: "node-src"}}
	store.Put(started)

	if _, _, _, ok := svc.FindRoleForNode("node-manually-started"); ok {
		t.Fatalf("FindRoleForNode(unrelated node) ok = true, want false")
	}
}

// Kapitel 27 / P1c: Zuordnung über die Launcher-Instanz-ID (Playout-Channel-
// Bindung an eine Rolle statt an eine wechselnde Instanz-ID).
func TestFindRoleForInstance(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{})

	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "automation", NodeType: "omp-playout-automation"}}}, nil, "")
	started := wf
	started.Status = StatusStarted
	started.Runtime = map[string]RoleRuntime{"automation": {InstanceID: "inst-1", NodeID: "node-1"}}
	store.Put(started)

	if id, role, ok := svc.FindRoleForInstance("inst-1"); !ok || id != wf.ID || role != "automation" {
		t.Fatalf("FindRoleForInstance(inst-1) = (%q, %q, %v)", id, role, ok)
	}
	// Nach einem Neustart besetzt eine neue Instanz dieselbe Rolle.
	restarted := started
	restarted.Runtime = map[string]RoleRuntime{"automation": {InstanceID: "inst-2", NodeID: "node-2"}}
	store.Put(restarted)
	if _, role, ok := svc.FindRoleForInstance("inst-2"); !ok || role != "automation" {
		t.Fatalf("FindRoleForInstance(inst-2) after restart: role=%q ok=%v", role, ok)
	}
	if _, _, ok := svc.FindRoleForInstance("inst-1"); ok {
		t.Fatal("the old instance no longer holds the role")
	}
	if _, _, ok := svc.FindRoleForInstance(""); ok {
		t.Fatal("empty instance id must not match")
	}
}

// Kapitel 39.6: eine unbeschriftete Verbindung auf einen Ausgangs-Anker verbindet Bild UND Ton.
func TestApplyConnectionAnchorConnectsEveryMatchingFormat(t *testing.T) {
	g := &fakeGraph{}
	l := &fakeLauncher{catalog: []launcher.CatalogEntry{{Type: "anchor-type", Anchor: true}}}
	svc := newTestService(newFakeStore(), nil, g, l)
	from := registry.NodeView{Senders: []registry.SenderView{
		{ID: "s-audio", Format: formatAudio, Label: "A"},
		{ID: "s-video-lowres", Format: formatVideo, Label: "Src Lowres"},
		{ID: "s-video", Format: formatVideo, Label: "Src"},
	}}
	to := registry.NodeView{Receivers: []registry.ReceiverView{
		{ID: "r-video", Format: formatVideo, Label: "Video"},
		{ID: "r-audio", Format: formatAudio, Label: "Audio"},
	}}
	if err := svc.applyConnection(context.Background(), Connection{FromRole: "a", ToRole: "b"}, from, to, "anchor-type"); err != nil {
		t.Fatalf("applyConnection: %v", err)
	}
	want := []connectCall{{"s-video", "r-video"}, {"s-audio", "r-audio"}}
	if len(g.calls) != 2 || g.calls[0] != want[0] || g.calls[1] != want[1] {
		t.Fatalf("calls = %+v, want %+v", g.calls, want)
	}
	// Quelle ohne Ton: nur das Bild wird verbunden, kein Fehler
	g.calls = nil
	videoOnly := registry.NodeView{Senders: []registry.SenderView{{ID: "v", Format: formatVideo, Label: "V"}}}
	if err := svc.applyConnection(context.Background(), Connection{FromRole: "a", ToRole: "b"}, videoOnly, to, "anchor-type"); err != nil {
		t.Fatalf("applyConnection (video only): %v", err)
	}
	if len(g.calls) != 1 || g.calls[0] != (connectCall{"v", "r-video"}) {
		t.Fatalf("calls = %+v, want only video", g.calls)
	}
	// Normaler Typ (kein Anker): unverändert nur der erste Receiver
	g.calls = nil
	if err := svc.applyConnection(context.Background(), Connection{FromRole: "a", ToRole: "b"}, from, to, "plain-type"); err != nil {
		t.Fatalf("applyConnection (plain): %v", err)
	}
	if len(g.calls) != 1 {
		t.Fatalf("plain type: calls = %+v, want exactly one", g.calls)
	}
}

// fakeAlertRules ist ein Test-Double für AlertRuleBinder (Kap. 83).
type fakeAlertRules struct {
	routes []alertsink.Route
	noCfg  bool
}

func (f *fakeAlertRules) WorkflowRules(id string) ([]alertsink.Route, error) {
	var out []alertsink.Route
	for _, r := range f.routes {
		for _, w := range r.Workflows {
			if w == id {
				r.Workflows = []string{}
				out = append(out, r)
			}
		}
	}
	return out, nil
}
func (f *fakeAlertRules) AddWorkflowRules(id string, rules []alertsink.Route) error {
	if f.noCfg {
		return alertsink.ErrNoMailConfig
	}
	for _, r := range rules {
		r.Workflows = []string{id}
		f.routes = append(f.routes, r)
	}
	return nil
}
func (f *fakeAlertRules) RemoveWorkflow(id string) error {
	var out []alertsink.Route
	for _, r := range f.routes {
		var rest []string
		for _, w := range r.Workflows {
			if w != id {
				rest = append(rest, w)
			}
		}
		if len(r.Workflows) > 0 && len(rest) == 0 {
			continue
		}
		r.Workflows = rest
		out = append(out, r)
	}
	f.routes = out
	return nil
}

func TestAlertRulesFollowWorkflowLifecycle(t *testing.T) {
	ar := &fakeAlertRules{}
	l := &fakeLauncher{catalog: []launcher.CatalogEntry{{Type: "omp-video-mixer-me"}}}
	svc := &Service{store: newFakeStore(), nodes: &fakeNodeLister{}, graph: &fakeGraph{}, launcher: l, alertRules: ar}
	def := Definition{Roles: []Role{{Name: "mixer", NodeType: "omp-video-mixer-me"}}}
	wf, _ := svc.Create("Regieplatz 1", def, nil, "")
	other, _ := svc.Create("Regieplatz 2", def, nil, "")
	ar.routes = []alertsink.Route{
		{Name: "nur 1", Enabled: true, Workflows: []string{wf.ID}, To: "a@example.org"},
		{Name: "beide", Enabled: true, Workflows: []string{wf.ID, other.ID}, To: "b@example.org"},
		{Name: "global", Enabled: true, To: "c@example.org"},
	}

	// Ohne includeBindings kein Alarm-Export; mit: nur die Regeln dieses Workflows, ohne Workflow-Zuordnung.
	if e, _ := svc.Export(wf.ID, false); len(e.AlertRules) != 0 {
		t.Fatalf("Standard-Export darf keine Regeln enthalten: %+v", e.AlertRules)
	}
	exported, err := svc.Export(wf.ID, true)
	if err != nil || len(exported.AlertRules) != 2 || len(exported.AlertRules[0].Workflows) != 0 {
		t.Fatalf("Export: %+v %v", exported.AlertRules, err)
	}

	// Löschen räumt auf: „nur 1“ verschwindet (sonst würde sie global), „beide“ behält nur den anderen.
	if err := svc.Delete(wf.ID); err != nil {
		t.Fatal(err)
	}
	if len(ar.routes) != 2 || ar.routes[0].Name != "beide" || len(ar.routes[0].Workflows) != 1 || ar.routes[0].Workflows[0] != other.ID || ar.routes[1].Name != "global" {
		t.Fatalf("nach Löschen: %+v", ar.routes)
	}

	// Import stellt sie für den neuen Workflow wieder her.
	re, err := svc.Import(exported, "")
	if err != nil || len(re.ImportNotes) != 0 {
		t.Fatalf("Import: %v %+v", err, re.ImportNotes)
	}
	n := 0
	for _, r := range ar.routes {
		if len(r.Workflows) == 1 && r.Workflows[0] == re.ID {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("wiederhergestellte Regeln: %d, erwartet 2 (%+v)", n, ar.routes)
	}

	// Ohne eingerichtete Mail-Konfiguration: Import klappt, Hinweis in der Antwort.
	ar.noCfg = true
	re2, err := svc.Import(exported, "")
	if err != nil || len(re2.ImportNotes) != 1 {
		t.Fatalf("Import ohne Konfiguration: %v %+v", err, re2.ImportNotes)
	}
}

func TestRoleTopologyChanged(t *testing.T) {
	base := Definition{Roles: []Role{{Name: "A", NodeType: "x"}, {Name: "B", NodeType: "y"}},
		Connections: []Connection{{FromRole: "A", ToRole: "B"}}}
	same := base
	same.Title = "neu"
	same.Roles = []Role{{Name: "B", NodeType: "y", Format: "480p25"}, {Name: "A", NodeType: "x"}}
	if roleTopologyChanged(base, same) {
		t.Fatal("Titel/Format/Reihenfolge duerfen den Zustand nicht ungueltig machen")
	}
	ren := base
	ren.Roles = []Role{{Name: "A2", NodeType: "x"}, {Name: "B", NodeType: "y"}}
	if !roleTopologyChanged(base, ren) {
		t.Fatal("Umbenennen einer Rolle muss erkannt werden")
	}
}

// fakeGroups ist ein GroupDirectory mit festen Gruppen (ID → Name).
type fakeGroups map[string]string

func (g fakeGroups) GroupName(id string) (string, bool) { n, ok := g[id]; return n, ok }
func (g fakeGroups) GroupIDByName(name string) (string, bool) {
	for id, n := range g {
		if n == name {
			return id, true
		}
	}
	return "", false
}

// TestExportCarriesGroupNameAndType: ein Gruppenrecht steht im Export mit Typ und Namen, nicht nur mit der Gruppen-ID.
func TestExportCarriesGroupNameAndType(t *testing.T) {
	az := &fakeAuthzBinder{}
	svc := &Service{store: newFakeStore(), nodes: &fakeNodeLister{}, graph: &fakeGraph{}, launcher: &fakeLauncher{}, authz: az}
	svc.SetGroupDirectory(fakeGroups{"g-1": "Bildmeister"})
	wf, err := svc.Create("Regieplatz 1", Definition{Roles: []Role{{Name: "mixer", NodeType: "omp-video-mixer-me"}}}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := az.CreateGroupBinding("g-1", wf.ID, "mixer", authz.VerbOperate); err != nil {
		t.Fatal(err)
	}
	if _, err := az.Create("anna", wf.ID, "mixer", authz.VerbOperate); err != nil {
		t.Fatal(err)
	}
	exp, err := svc.Export(wf.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	var group, user *ExportedBinding
	for i := range exp.Bindings {
		switch exp.Bindings[i].SubjectType {
		case authz.SubjectTypeGroup:
			group = &exp.Bindings[i]
		default:
			user = &exp.Bindings[i]
		}
	}
	if group == nil || group.Subject != "g-1" || group.SubjectName != "Bildmeister" {
		t.Fatalf("Gruppenbindung = %+v, want g-1/Bildmeister/group", group)
	}
	if user == nil || user.Subject != "anna" || user.SubjectName != "anna" {
		t.Fatalf("Nutzerbindung = %+v, want anna", user)
	}
}

// TestImportRestoresGroupBindingByName: auf einem anderen System hat die Gruppe eine andere ID — der Import findet sie
// über den Namen und legt eine Gruppenbindung an (früher entstand ein wirkungsloses Nutzerrecht mit der Gruppen-ID).
func TestImportRestoresGroupBindingByName(t *testing.T) {
	az := &fakeAuthzBinder{}
	svc := &Service{store: newFakeStore(), nodes: &fakeNodeLister{}, graph: &fakeGraph{}, launcher: &fakeLauncher{catalog: []launcher.CatalogEntry{{Type: "omp-video-mixer-me"}}}, authz: az}
	svc.SetGroupDirectory(fakeGroups{"neu-42": "Bildmeister"})
	in := ExportedWorkflow{Version: 1, Name: "X", Definition: Definition{Roles: []Role{{Name: "mixer", NodeType: "omp-video-mixer-me"}}},
		Bindings: []ExportedBinding{
			{Subject: "alt-7", SubjectType: authz.SubjectTypeGroup, SubjectName: "Bildmeister", Role: "mixer", Verb: authz.VerbOperate},
			{Subject: "alt-8", SubjectType: authz.SubjectTypeGroup, SubjectName: "Gibt es nicht", Role: "mixer", Verb: authz.VerbOperate},
		}}
	wf, err := svc.Import(in, "")
	if err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	got := az.snapshot()
	if len(got) != 1 || got[0].Subject != "neu-42" || got[0].SubjectType != authz.SubjectTypeGroup || got[0].WorkflowID != wf.ID {
		t.Fatalf("Bindungen = %+v, want eine Gruppenbindung auf neu-42", got)
	}
	if len(wf.ImportNotes) != 1 || !strings.Contains(wf.ImportNotes[0], "Gibt es nicht") {
		t.Fatalf("ImportNotes = %v, want ein Hinweis zur unbekannten Gruppe", wf.ImportNotes)
	}
}

// fakeHosts ist ein HostDirectory mit festen Hosts (ID → Label).
type fakeHosts map[string]string

func (h fakeHosts) HostLabel(id string) (string, bool) { l, ok := h[id]; return l, ok }

func previewTestService() *Service {
	l := &fakeLauncher{catalog: []launcher.CatalogEntry{{Type: "omp-video-mixer-me"}, {Type: "omp-viewer"}}}
	svc := &Service{store: newFakeStore(), nodes: &fakeNodeLister{}, graph: &fakeGraph{}, launcher: l, authz: &fakeAuthzBinder{}}
	svc.SetHostDirectory(fakeHosts{"host-1": "Regie-PC"})
	svc.SetGroupDirectory(fakeGroups{"g-1": "Bildmeister"})
	return svc
}

func issueCodes(r ImportReport) map[string]string {
	m := map[string]string{}
	for _, i := range r.Issues {
		m[i.Code] = i.Level
	}
	return m
}

// TestPreviewFlagsProblemsWithoutChangingAnything: unbekannter Node-Typ = Fehler, unbekannter Host/Gruppe = Warnung.
func TestPreviewFlagsProblemsWithoutChangingAnything(t *testing.T) {
	svc := previewTestService()
	in := ExportedWorkflow{Name: "Regie", Definition: Definition{Roles: []Role{
		{Name: "mixer", NodeType: "omp-video-mixer-me", HostID: "host-9"},
		{Name: "x", NodeType: "omp-gibt-es-nicht"},
	}}, Bindings: []ExportedBinding{{Subject: "g-x", SubjectType: "group", SubjectName: "Weg", Role: "mixer", Verb: authz.VerbOperate}}}
	rep, err := svc.Preview(in, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := issueCodes(rep)
	if c["unknown-node-type"] != "error" || c["unknown-host"] != "warn" || c["unknown-group"] != "warn" {
		t.Fatalf("Issues = %+v", rep.Issues)
	}
	if rep.CanImport {
		t.Fatal("CanImport muss bei einem Fehler false sein")
	}
	if all, _ := svc.store.List(); len(all) != 0 {
		t.Fatalf("Preview hat etwas angelegt: %+v", all)
	}
}

// TestPreviewFindsExistingWorkflowAndDiff: gleicher Name → exists + Unterschiede; sonst nichts.
func TestPreviewFindsExistingWorkflowAndDiff(t *testing.T) {
	svc := previewTestService()
	if _, err := svc.Create("Regie", Definition{Roles: []Role{{Name: "mixer", NodeType: "omp-video-mixer-me"}, {Name: "alt", NodeType: "omp-viewer"}}}, nil, ""); err != nil {
		t.Fatal(err)
	}
	in := ExportedWorkflow{Name: "Regie", Definition: Definition{
		Roles:       []Role{{Name: "mixer", NodeType: "omp-video-mixer-me", HostID: "host-1"}, {Name: "neu", NodeType: "omp-viewer"}},
		Connections: []Connection{{FromRole: "mixer", ToRole: "neu"}},
	}}
	rep, err := svc.Preview(in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Exists == nil || rep.Exists.Name != "Regie" || !rep.Exists.CanReplace {
		t.Fatalf("Exists = %+v", rep.Exists)
	}
	d := rep.Diff
	if d == nil || len(d.RolesAdded) != 1 || d.RolesAdded[0] != "neu" || len(d.RolesRemoved) != 1 || d.RolesRemoved[0] != "alt" ||
		len(d.RolesChanged) != 1 || d.RolesChanged[0] != "mixer" || d.ConnectionsAdded != 1 {
		t.Fatalf("Diff = %+v", d)
	}
	if rep.NewName != "Regie (2)" {
		t.Fatalf("NewName = %q", rep.NewName)
	}
	other := in
	other.Name = "Ganz neu"
	rep2, _ := svc.Preview(other, nil)
	if rep2.Exists != nil {
		t.Fatalf("Exists für unbekannten Namen = %+v", rep2.Exists)
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{{"2026.11.6.1", "2026.11.6.1", 0}, {"2026.11.7", "2026.11.6.1", 1}, {"2026.10.0", "2026.11.6.1", -1}, {"2026.11.6", "2026.11.6.0", 0}, {"dev", "2026.11.6", 0}, {"", "2026.11.6", 0}, {"v2027.1", "2026.11.6.1", 1}}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// TestUnknownFieldsReportsOnlyRealValues: ein Feld einer neueren Version mit Wert wird gemeldet, ein leeres/false nicht.
func TestUnknownFieldsReportsOnlyRealValues(t *testing.T) {
	raw := []byte(`{"version":1,"name":"x","definition":{"roles":[{"name":"a","nodeType":"t","zukunft":"ja","leer":false}],"connections":[],"neuesFeld":{"x":1}}}`)
	got := UnknownFields(raw)
	want := map[string]bool{"definition.roles[].zukunft": true, "definition.neuesFeld": true}
	if len(got) != 2 || !want[got[0]] || !want[got[1]] {
		t.Fatalf("UnknownFields = %v", got)
	}
	if extra := UnknownFields([]byte(`{"version":1,"name":"x","definition":{"roles":[{"name":"a","nodeType":"t"}],"connections":[]}}`)); len(extra) != 0 {
		t.Fatalf("UnknownFields(bekannte Datei) = %v", extra)
	}
}

// TestImportReplaceKeepsIdAndName: ersetzen ändert die Definition, nicht ID und Name; Bindungen kommen hinzu, nicht doppelt.
func TestImportReplaceKeepsIdAndName(t *testing.T) {
	svc := previewTestService()
	az := svc.authz.(*fakeAuthzBinder)
	wf, err := svc.Create("Regie", Definition{Roles: []Role{{Name: "mixer", NodeType: "omp-video-mixer-me"}}}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := az.Create("anna", wf.ID, "mixer", authz.VerbOperate); err != nil {
		t.Fatal(err)
	}
	in := ExportedWorkflow{Name: "Regie", Definition: Definition{Roles: []Role{{Name: "mixer", NodeType: "omp-video-mixer-me"}, {Name: "mon", NodeType: "omp-viewer"}}},
		Bindings: []ExportedBinding{
			{Subject: "anna", Role: "mixer", Verb: authz.VerbOperate},                                                // schon vorhanden
			{Subject: "ben", Role: "mon", Verb: authz.VerbOperate},                                                   // neu
			{Subject: "alt", SubjectType: "group", SubjectName: "Bildmeister", Role: "mon", Verb: authz.VerbOperate}, // Gruppe über Namen
		}}
	got, err := svc.ImportReplace(wf.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != wf.ID || got.Name != "Regie" || len(got.Definition.Roles) != 2 {
		t.Fatalf("Ergebnis = %+v", got)
	}
	if all, _ := svc.store.List(); len(all) != 1 {
		t.Fatalf("Ersetzen darf keinen zweiten Workflow anlegen: %d", len(all))
	}
	if n := len(az.snapshot()); n != 3 { // anna (alt) + ben + Gruppe
		t.Fatalf("Bindungen = %+v, want 3", az.snapshot())
	}
}

// Reshape (106.13): Rollen eines laufenden Workflows kommen und gehen, die übrigen laufen ununterbrochen weiter.
func TestReshapeAddsAndRemovesRolesWithoutStoppingOthers(t *testing.T) {
	original, originalPoll := registrationTimeout.Load(), registrationPollInterval.Load()
	registrationTimeout.Store(2 * time.Second)
	registrationPollInterval.Store(10 * time.Millisecond)
	defer func() { registrationTimeout.Store(original); registrationPollInterval.Store(originalPoll) }()

	nodes, g, l := &fakeNodeLister{}, &fakeGraph{}, &fakeLauncher{}
	svc := newTestService(newFakeStore(), nodes, g, l)
	def := Definition{
		Roles:       []Role{{Name: "src", NodeType: "omp-source"}, {Name: "scaler", NodeType: "omp-scaler"}},
		Connections: []Connection{{FromRole: "src", ToRole: "scaler"}},
	}
	wf, err := svc.Create("regie", def, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		n := len(l.started)
		l.mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	src, scaler := l.instanceIDFor("omp-source"), l.instanceIDFor("omp-scaler")
	nodes.add(registry.NodeView{ID: "node-src", InstanceID: src, Senders: []registry.SenderView{{ID: "send-1", Format: formatVideo}}})
	nodes.add(registry.NodeView{ID: "node-scaler", InstanceID: scaler, Receivers: []registry.ReceiverView{{ID: "recv-1", Format: formatVideo}}})
	waitForStatus(t, svc, wf.ID, StatusStarted)

	// neue Rolle „viewer“ (mit Verbindung vom Scaler), Rolle „src“ bleibt
	def2 := Definition{
		Roles:       []Role{{Name: "src", NodeType: "omp-source"}, {Name: "scaler", NodeType: "omp-scaler"}, {Name: "viewer", NodeType: "omp-viewer"}},
		Connections: []Connection{{FromRole: "src", ToRole: "scaler"}, {FromRole: "src", ToRole: "viewer"}},
	}
	if err := svc.Reshape(context.Background(), wf.ID, "regie", def2); err != nil {
		t.Fatalf("Reshape: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	viewer := ""
	for time.Now().Before(deadline) && viewer == "" {
		viewer = l.instanceIDFor("omp-viewer")
		time.Sleep(5 * time.Millisecond)
	}
	if viewer == "" {
		t.Fatal("neue Rolle wurde nicht gestartet")
	}
	nodes.add(registry.NodeView{ID: "node-viewer", InstanceID: viewer, Receivers: []registry.ReceiverView{{ID: "recv-v", Format: formatVideo}}})
	waitForConnectCalls(g, 2)
	g.mu.Lock()
	last := g.calls[len(g.calls)-1]
	g.mu.Unlock()
	if last.fromSender != "send-1" || last.toReceiver != "recv-v" {
		t.Fatalf("neue Rolle muss verdrahtet werden: %+v", last)
	}
	l.mu.Lock()
	for _, s := range l.stopped {
		if s == src || s == scaler {
			l.mu.Unlock()
			t.Fatalf("bestehende Rolle %q darf nicht gestoppt werden", s)
		}
	}
	l.mu.Unlock()

	// Rolle „scaler“ entfällt: nur ihre Instanz wird gestoppt
	def3 := Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}, {Name: "viewer", NodeType: "omp-viewer"}}, Connections: []Connection{{FromRole: "src", ToRole: "viewer"}}}
	if err := svc.Reshape(context.Background(), wf.ID, "regie", def3); err != nil {
		t.Fatalf("Reshape 2: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	stopped := false
	for time.Now().Before(deadline) && !stopped {
		l.mu.Lock()
		for _, s := range l.stopped {
			if s == scaler {
				stopped = true
			}
			if s == src || s == viewer {
				l.mu.Unlock()
				t.Fatalf("Rolle %q darf bleiben", s)
			}
		}
		l.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	if !stopped {
		t.Fatal("entfernte Rolle wurde nicht gestoppt")
	}
	got, _ := svc.Get(wf.ID)
	if _, ok := got.Runtime["scaler"]; ok || got.Runtime["src"].InstanceID != src {
		t.Fatalf("Runtime nach Reshape: %+v", got.Runtime)
	}
	// nicht laufend: Fehler
	if err := svc.Reshape(context.Background(), "gibt-es-nicht", "x", def3); err == nil {
		t.Fatal("unbekannter Workflow")
	}
}

// Stop (und danach Löschen) während eines laufenden Starts: keine Rolle darf übrig bleiben (live: MCR-Multiviewer lief
// nach dem Löschen seines Workflows weiter).
func TestStopDuringStartLeavesNoInstance(t *testing.T) {
	store := newFakeStore()
	l := &fakeLauncher{}
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, l) // Nodes registrieren sich nie: Start bleibt hängen
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "a", NodeType: "omp-source"}, {Name: "b", NodeType: "omp-viewer"}}}, nil, "")
	if err := svc.Start(context.Background(), wf.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if err := svc.Stop(context.Background(), wf.ID, true); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	waitForStatus(t, svc, wf.ID, StatusStopped)
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.stopped) != len(l.started) {
		t.Fatalf("gestartet %d, gestoppt %v", len(l.started), l.stopped)
	}
	if err := svc.Delete(wf.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
}

// Wie oben für den Neustart einer Rolle: die neue Instanz darf einen Stop nicht überleben.
func TestStopDuringRestartRoleLeavesNoInstance(t *testing.T) {
	store := newFakeStore()
	l := &fakeLauncher{}
	svc := newTestService(store, &fakeNodeLister{}, &fakeGraph{}, l)
	wf, _ := svc.Create("wf", Definition{Roles: []Role{{Name: "src", NodeType: "omp-source"}}}, nil, "")
	running := wf
	running.Status = StatusStarted
	running.Runtime = map[string]RoleRuntime{"src": {InstanceID: "inst-alt", NodeID: "node-alt"}}
	store.Put(running)
	if err := svc.RestartRole(context.Background(), wf.ID, "src", "", nil); err != nil {
		t.Fatalf("RestartRole() error = %v", err)
	}
	time.Sleep(20 * time.Millisecond) // neue Instanz gestartet, wartet auf Registrierung
	if err := svc.Stop(context.Background(), wf.ID, true); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	waitForStatus(t, svc, wf.ID, StatusStopped)
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.started {
		id := l.started[i] + "-instance-" + strconv.Itoa(i+1)
		if !slices.Contains(l.stopped, id) {
			t.Fatalf("Instanz %s läuft weiter, gestoppt: %v", id, l.stopped)
		}
	}
}
