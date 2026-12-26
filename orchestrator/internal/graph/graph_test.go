package graph

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/is05"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logbus"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/tracing"
)

func strPtr(s string) *string { return &s }

// fakeLogPublisher — Test-Double für LogPublisher (ARCHITECTURE.md
// §25.1/§25.2): erfasst jeden veröffentlichten Eintrag samt des dabei
// aus ctx gelesenen Trace, um zu prüfen, dass eine fehlgeschlagene
// IS-05-Operation tatsächlich korreliert (nicht bloß irgendeine
// trace_id, sondern dieselbe, die auch am ausgehenden PATCH hing).
type fakeLogPublisher struct {
	entries []logbus.Entry
	traces  []string
}

func (f *fakeLogPublisher) Publish(ctx context.Context, e logbus.Entry) {
	f.entries = append(f.entries, e)
	f.traces = append(f.traces, tracing.TraceID(ctx))
}

func TestBuildNodesMapsPortsAndHealth(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-1", Label: "Node 1", Online: true,
		Devices:   []registry.DeviceView{{ID: "dev-1"}},
		Senders:   []registry.SenderView{{ID: "send-1", Label: "Sender 1", Format: "urn:x-nmos:format:video"}},
		Receivers: []registry.ReceiverView{{ID: "recv-1", Label: "Receiver 1", Format: "urn:x-nmos:format:video"}},
	}}

	nodes := buildNodes(views)

	if len(nodes) != 1 {
		t.Fatalf("len(nodes) = %d, want 1", len(nodes))
	}
	n := nodes[0]
	if n.Health != "ok" {
		t.Errorf("Health = %q, want ok", n.Health)
	}
	if len(n.Outputs) != 1 || n.Outputs[0].ID != "send-1" || n.Outputs[0].Format != "urn:x-nmos:format:video" {
		t.Errorf("Outputs = %+v, want one send-1 with video format", n.Outputs)
	}
	if len(n.Inputs) != 1 || n.Inputs[0].ID != "recv-1" || n.Inputs[0].Format != "urn:x-nmos:format:video" {
		t.Errorf("Inputs = %+v, want one recv-1 with video format", n.Inputs)
	}
}

func TestBuildNodesOfflineHealth(t *testing.T) {
	views := []registry.NodeView{{ID: "node-1", Online: false, Devices: []registry.DeviceView{{ID: "dev-1"}}}}
	nodes := buildNodes(views)
	if nodes[0].Health != "offline" {
		t.Errorf("Health = %q, want offline", nodes[0].Health)
	}
}

// TestBuildNodesExcludesNodesWithoutDevices deckt den Nutzerfund
// 2026-08-20 ab: die NMOS-Registry trägt sich selbst ohne jedes Device in
// ihre eigene Node-Liste ein — eine solche Ressource darf nicht als
// klickbare Kachel im Flow-Editor landen (Properties-Tab hätte dort
// nichts zu laden, s. buildNodes-Moduldoku).
func TestBuildNodesExcludesNodesWithoutDevices(t *testing.T) {
	views := []registry.NodeView{
		{ID: "registry-self", Label: "omp-registry", Online: true},
		{ID: "node-1", Label: "Node 1", Online: true, Devices: []registry.DeviceView{{ID: "dev-1"}}},
	}

	nodes := buildNodes(views)

	if len(nodes) != 1 || nodes[0].ID != "node-1" {
		t.Fatalf("buildNodes() = %+v, want only node-1 (device-less registry-self excluded)", nodes)
	}
}

func TestFindNodeByReceiver(t *testing.T) {
	views := []registry.NodeView{
		{ID: "node-1", Receivers: []registry.ReceiverView{{ID: "recv-1"}}},
		{ID: "node-2", Receivers: []registry.ReceiverView{{ID: "recv-2"}}},
	}

	n, ok := findNodeByReceiver(views, "recv-2")
	if !ok || n.ID != "node-2" {
		t.Fatalf("findNodeByReceiver = %+v, %v; want node-2, true", n, ok)
	}

	_, ok = findNodeByReceiver(views, "does-not-exist")
	if ok {
		t.Fatal("findNodeByReceiver(unknown) ok = true, want false")
	}
}

// fakeIS05Client ist ein Test-Double für is05Client, damit Service-Tests
// ohne echte HTTP-Aufrufe an einen Mock-Node auskommen.
type fakeIS05Client struct {
	active  map[string]is05.ActiveResource
	patched map[string]struct {
		senderID     *string
		masterEnable bool
	}
	senderPatched map[string]bool
	// senderErr lässt PatchSenderStaged für die angegebene Sender-ID
	// fehlschlagen — simuliert einen Node ohne Sender-Connection-API.
	senderErr map[string]bool
	// receiverErr lässt PatchStaged für die angegebene Receiver-ID
	// fehlschlagen — ARCHITECTURE.md §25.1: der primäre Fehlerfall, den
	// der zentrale Log-Kanal sichtbar machen soll.
	receiverErr map[string]bool
	// getActiveCalls zählt GetActive-Aufrufe — Grundlage für S1-Tests,
	// die belegen, dass Graph() nach dem initialen Cache-Aufbau keine
	// weiteren IS-05-Roundtrips mehr auslöst.
	getActiveCalls int
}

func newFakeIS05Client() *fakeIS05Client {
	return &fakeIS05Client{
		active: map[string]is05.ActiveResource{},
		patched: map[string]struct {
			senderID     *string
			masterEnable bool
		}{},
		senderPatched: map[string]bool{},
		senderErr:     map[string]bool{},
		receiverErr:   map[string]bool{},
	}
}

func (f *fakeIS05Client) GetActive(ctx context.Context, connectionAPIs []string, receiverID string) (is05.ActiveResource, error) {
	f.getActiveCalls++
	return f.active[receiverID], nil
}

func (f *fakeIS05Client) PatchStaged(ctx context.Context, connectionAPIs []string, receiverID string, senderID *string, masterEnable bool) error {
	if f.receiverErr[receiverID] {
		return fmt.Errorf("fake: receiver %s unreachable", receiverID)
	}
	f.patched[receiverID] = struct {
		senderID     *string
		masterEnable bool
	}{senderID, masterEnable}
	f.active[receiverID] = is05.ActiveResource{SenderID: senderID, MasterEnable: masterEnable}
	return nil
}

func (f *fakeIS05Client) PatchSenderStaged(ctx context.Context, connectionAPIs []string, senderID string, masterEnable bool) error {
	if f.senderErr[senderID] {
		return fmt.Errorf("fake: sender %s has no connection API", senderID)
	}
	f.senderPatched[senderID] = masterEnable
	return nil
}

type fakeNodeLister struct{ views []registry.NodeView }

func (f fakeNodeLister) List() []registry.NodeView { return f.views }

func TestServiceGraphIncludesActiveEdges(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-1", APIBaseURL: "http://mock:9001",
		Receivers: []registry.ReceiverView{{ID: "recv-1"}},
	}}
	client := newFakeIS05Client()
	client.active["recv-1"] = is05.ActiveResource{SenderID: strPtr("send-1"), MasterEnable: true}

	svc := NewService(fakeNodeLister{views}, client, nil, nil)
	svc.reconcileOnce(context.Background()) // S1: Graph() liest den Cache, nicht mehr live
	g := svc.Graph(context.Background())

	if len(g.Edges) != 1 {
		t.Fatalf("edges = %+v, want one edge", g.Edges)
	}
	if g.Edges[0].ID != "recv-1" || g.Edges[0].FromSender != "send-1" || g.Edges[0].ToReceiver != "recv-1" {
		t.Errorf("edge = %+v, unexpected shape", g.Edges[0])
	}
}

func TestServiceGraphOmitsInactiveReceivers(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-1", APIBaseURL: "http://mock:9001",
		Receivers: []registry.ReceiverView{{ID: "recv-1"}},
	}}
	client := newFakeIS05Client()

	svc := NewService(fakeNodeLister{views}, client, nil, nil)
	svc.reconcileOnce(context.Background())
	g := svc.Graph(context.Background())

	if len(g.Edges) != 0 {
		t.Fatalf("edges = %+v, want none (receiver not connected)", g.Edges)
	}
}

func TestServiceConnectPatchesReceiver(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-1", APIBaseURL: "http://mock:9001",
		Receivers: []registry.ReceiverView{{ID: "recv-1"}},
	}}
	client := newFakeIS05Client()
	svc := NewService(fakeNodeLister{views}, client, nil, nil)

	if err := svc.Connect(context.Background(), "send-1", "recv-1"); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}

	patched := client.patched["recv-1"]
	if patched.senderID == nil || *patched.senderID != "send-1" || !patched.masterEnable {
		t.Errorf("patched = %+v, want sender-1/true", patched)
	}
}

// TestServiceConnectPublishesLogOnPatchStagedFailure — ARCHITECTURE.md
// §25.1/§25.2 (UMSETZUNG.md D19): der primäre "wenn IS-05 fehlschlägt"
// Fall — bislang gab es dafür keinerlei serverseitiges Log. Prüft nicht
// nur, dass etwas veröffentlicht wird, sondern dass es dieselbe trace_id
// trägt, die auch der (hier fehlgeschlagene) ausgehende PATCH gesehen
// hätte — genau die Korrelation, die das Diagnose-Cockpit (§25.3)
// braucht, um von einem Fehler direkt zur Ursache zu springen.
func TestServiceConnectPublishesLogOnPatchStagedFailure(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-1", APIBaseURL: "http://mock:9001",
		Receivers: []registry.ReceiverView{{ID: "recv-1"}},
	}}
	client := newFakeIS05Client()
	client.receiverErr["recv-1"] = true
	logs := &fakeLogPublisher{}
	svc := NewService(fakeNodeLister{views}, client, nil, logs)

	err := svc.Connect(context.Background(), "send-1", "recv-1")
	if err == nil {
		t.Fatal("Connect() error = nil, want the injected PatchStaged failure")
	}

	if len(logs.entries) != 1 {
		t.Fatalf("logs.entries = %+v, want exactly one published entry", logs.entries)
	}
	entry := logs.entries[0]
	if entry.Level != "error" {
		t.Errorf("Level = %q, want %q", entry.Level, "error")
	}
	if entry.NodeID != "node-1" {
		t.Errorf("NodeID = %q, want %q", entry.NodeID, "node-1")
	}
	if !strings.Contains(entry.Message, "PatchStaged") {
		t.Errorf("Message = %q, want it to mention PatchStaged", entry.Message)
	}
	if logs.traces[0] == "" {
		t.Error("published entry carries no trace_id in ctx — Connect must call tracing.Ensure before failing")
	}
}

// TestServiceConnectPublishesLogOnSenderPatchFailure covers the
// existing best-effort sender-side failure path (previously only
// slog.Warn, now also correlated via the central log channel).
func TestServiceConnectPublishesLogOnSenderPatchFailure(t *testing.T) {
	views := []registry.NodeView{
		{ID: "node-1", APIBaseURL: "http://mock:9001", Receivers: []registry.ReceiverView{{ID: "recv-1"}}},
		{ID: "node-2", APIBaseURL: "http://mock:9002", Senders: []registry.SenderView{{ID: "send-A"}}},
	}
	client := newFakeIS05Client()
	client.senderErr["send-A"] = true
	logs := &fakeLogPublisher{}
	svc := NewService(fakeNodeLister{views}, client, nil, logs)

	if err := svc.Connect(context.Background(), "send-A", "recv-1"); err != nil {
		t.Fatalf("Connect() error = %v, want the best-effort sender failure to not fail Connect itself", err)
	}

	if len(logs.entries) != 1 || logs.entries[0].Level != "warn" {
		t.Fatalf("logs.entries = %+v, want exactly one warn-level entry", logs.entries)
	}
	if logs.entries[0].NodeID != "node-2" {
		t.Errorf("NodeID = %q, want %q (the sender's node)", logs.entries[0].NodeID, "node-2")
	}
}

func TestServiceConnectUnknownReceiverReturnsError(t *testing.T) {
	svc := NewService(fakeNodeLister{nil}, newFakeIS05Client(), nil, nil)
	if err := svc.Connect(context.Background(), "send-1", "does-not-exist"); err != ErrUnknownReceiver {
		t.Fatalf("Connect() error = %v, want ErrUnknownReceiver", err)
	}
}

func TestServiceConnectRejectsSelfLoop(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-A", APIBaseURL: "http://a",
		Senders:   []registry.SenderView{{ID: "send-A"}},
		Receivers: []registry.ReceiverView{{ID: "recv-A"}},
	}}
	svc := NewService(fakeNodeLister{views}, newFakeIS05Client(), nil, nil)

	if err := svc.Connect(context.Background(), "send-A", "recv-A"); err != ErrRoutingLoop {
		t.Fatalf("Connect() error = %v, want ErrRoutingLoop", err)
	}
}

func TestServiceConnectRejectsTwoNodeLoop(t *testing.T) {
	views := []registry.NodeView{
		{ID: "node-A", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "send-A"}}, Receivers: []registry.ReceiverView{{ID: "recv-A"}}},
		{ID: "node-B", APIBaseURL: "http://b", Senders: []registry.SenderView{{ID: "send-B"}}, Receivers: []registry.ReceiverView{{ID: "recv-B"}}},
	}
	client := newFakeIS05Client()
	client.active["recv-B"] = is05.ActiveResource{SenderID: strPtr("send-A"), MasterEnable: true} // bestehend: A -> B

	svc := NewService(fakeNodeLister{views}, client, nil, nil)
	svc.reconcileOnce(context.Background()) // A -> B muss im Cache stehen, damit die Schleifenprüfung sie sieht

	// B -> A würde die Schleife A -> B -> A schließen.
	if err := svc.Connect(context.Background(), "send-B", "recv-A"); err != ErrRoutingLoop {
		t.Fatalf("Connect() error = %v, want ErrRoutingLoop", err)
	}
}

func TestServiceConnectAllowsChainWithoutLoop(t *testing.T) {
	views := []registry.NodeView{
		{ID: "node-A", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "send-A"}}, Receivers: []registry.ReceiverView{{ID: "recv-A"}}},
		{ID: "node-B", APIBaseURL: "http://b", Senders: []registry.SenderView{{ID: "send-B"}}, Receivers: []registry.ReceiverView{{ID: "recv-B"}}},
		{ID: "node-C", APIBaseURL: "http://c", Senders: []registry.SenderView{{ID: "send-C"}}, Receivers: []registry.ReceiverView{{ID: "recv-C"}}},
	}
	client := newFakeIS05Client()
	client.active["recv-B"] = is05.ActiveResource{SenderID: strPtr("send-A"), MasterEnable: true} // A -> B

	svc := NewService(fakeNodeLister{views}, client, nil, nil)
	svc.reconcileOnce(context.Background())

	if err := svc.Connect(context.Background(), "send-B", "recv-C"); err != nil { // B -> C, keine Schleife
		t.Fatalf("Connect() error = %v, want nil", err)
	}
}

func TestServiceConnectRejectsThreeNodeLoop(t *testing.T) {
	views := []registry.NodeView{
		{ID: "node-A", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "send-A"}}, Receivers: []registry.ReceiverView{{ID: "recv-A"}}},
		{ID: "node-B", APIBaseURL: "http://b", Senders: []registry.SenderView{{ID: "send-B"}}, Receivers: []registry.ReceiverView{{ID: "recv-B"}}},
		{ID: "node-C", APIBaseURL: "http://c", Senders: []registry.SenderView{{ID: "send-C"}}, Receivers: []registry.ReceiverView{{ID: "recv-C"}}},
	}
	client := newFakeIS05Client()
	client.active["recv-B"] = is05.ActiveResource{SenderID: strPtr("send-A"), MasterEnable: true} // A -> B
	client.active["recv-C"] = is05.ActiveResource{SenderID: strPtr("send-B"), MasterEnable: true} // B -> C

	svc := NewService(fakeNodeLister{views}, client, nil, nil)
	svc.reconcileOnce(context.Background())

	// C -> A würde A -> B -> C -> A schließen.
	if err := svc.Connect(context.Background(), "send-C", "recv-A"); err != ErrRoutingLoop {
		t.Fatalf("Connect() error = %v, want ErrRoutingLoop", err)
	}
}

func TestServiceDisconnectPatchesReceiverWithNilSender(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-1", APIBaseURL: "http://mock:9001",
		Receivers: []registry.ReceiverView{{ID: "recv-1"}},
	}}
	client := newFakeIS05Client()
	svc := NewService(fakeNodeLister{views}, client, nil, nil)

	if err := svc.Disconnect(context.Background(), "recv-1"); err != nil {
		t.Fatalf("Disconnect() error = %v", err)
	}

	patched := client.patched["recv-1"]
	if patched.senderID != nil || patched.masterEnable {
		t.Errorf("patched = %+v, want nil sender / false", patched)
	}
}

func TestServiceConnectAlsoEnablesSender(t *testing.T) {
	views := []registry.NodeView{
		{ID: "node-A", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "send-A"}}},
		{ID: "node-B", APIBaseURL: "http://b", Receivers: []registry.ReceiverView{{ID: "recv-B"}}},
	}
	client := newFakeIS05Client()
	svc := NewService(fakeNodeLister{views}, client, nil, nil)

	if err := svc.Connect(context.Background(), "send-A", "recv-B"); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}

	if enabled, ok := client.senderPatched["send-A"]; !ok || !enabled {
		t.Errorf("senderPatched[send-A] = %v, %v; want true, true", enabled, ok)
	}
}

func TestServiceConnectSucceedsEvenIfSenderHasNoConnectionAPI(t *testing.T) {
	views := []registry.NodeView{
		{ID: "node-A", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "send-A"}}},
		{ID: "node-B", APIBaseURL: "http://b", Receivers: []registry.ReceiverView{{ID: "recv-B"}}},
	}
	client := newFakeIS05Client()
	client.senderErr["send-A"] = true
	svc := NewService(fakeNodeLister{views}, client, nil, nil)

	if err := svc.Connect(context.Background(), "send-A", "recv-B"); err != nil {
		t.Fatalf("Connect() error = %v, want nil (sender-side failure must not be fatal)", err)
	}

	patched := client.patched["recv-B"]
	if patched.senderID == nil || *patched.senderID != "send-A" || !patched.masterEnable {
		t.Errorf("receiver patch = %+v, want send-A/true despite sender-side failure", patched)
	}
}

func TestServiceDisconnectAlsoDisablesPreviousSender(t *testing.T) {
	views := []registry.NodeView{
		{ID: "node-A", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "send-A"}}},
		{ID: "node-B", APIBaseURL: "http://b", Receivers: []registry.ReceiverView{{ID: "recv-B"}}},
	}
	client := newFakeIS05Client()
	client.active["recv-B"] = is05.ActiveResource{SenderID: strPtr("send-A"), MasterEnable: true}
	svc := NewService(fakeNodeLister{views}, client, nil, nil)
	svc.reconcileOnce(context.Background()) // Disconnect liest den vorherigen Sender jetzt aus dem Cache

	if err := svc.Disconnect(context.Background(), "recv-B"); err != nil {
		t.Fatalf("Disconnect() error = %v", err)
	}

	if enabled, ok := client.senderPatched["send-A"]; !ok || enabled {
		t.Errorf("senderPatched[send-A] = %v, %v; want false, true", enabled, ok)
	}
}

// Ein MXL-Sender bedient weitere Leser und bleibt an; ein anderer Sender bleibt an, solange noch ein Empfänger dranhängt.
func TestServiceDisconnectKeepsSharedSenderRunning(t *testing.T) {
	for name, views := range map[string][]registry.NodeView{
		"mxl": {
			{ID: "node-A", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "send-A", Transport: transportMXL}}},
			{ID: "node-B", APIBaseURL: "http://b", Receivers: []registry.ReceiverView{{ID: "recv-B"}}},
		},
		"second receiver": {
			{ID: "node-A", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "send-A"}}},
			{ID: "node-B", APIBaseURL: "http://b", Receivers: []registry.ReceiverView{{ID: "recv-B"}, {ID: "recv-C"}}},
		},
	} {
		client := newFakeIS05Client()
		for _, r := range views[1].Receivers {
			client.active[r.ID] = is05.ActiveResource{SenderID: strPtr("send-A"), MasterEnable: true}
		}
		svc := NewService(fakeNodeLister{views}, client, nil, nil)
		svc.reconcileOnce(context.Background())

		if err := svc.Disconnect(context.Background(), "recv-B"); err != nil {
			t.Fatalf("%s: Disconnect() error = %v", name, err)
		}
		if _, patched := client.senderPatched["send-A"]; patched {
			t.Errorf("%s: sender was disabled although it is still needed", name)
		}
	}
}

// fakeEventPublisher ist ein Test-Double für EventPublisher, das nur die
// Typen der empfangenen Events sammelt.
type fakeEventPublisher struct{ types []string }

func (f *fakeEventPublisher) Broadcast(e sse.Event) { f.types = append(f.types, e.Type) }

func TestServiceConnectPublishesEdgeAddedEvent(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-1", APIBaseURL: "http://mock:9001",
		Receivers: []registry.ReceiverView{{ID: "recv-1"}},
	}}
	pub := &fakeEventPublisher{}
	svc := NewService(fakeNodeLister{views}, newFakeIS05Client(), pub, nil)

	if err := svc.Connect(context.Background(), "send-1", "recv-1"); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}

	if len(pub.types) != 1 || pub.types[0] != "edge.added" {
		t.Errorf("published events = %v, want [edge.added]", pub.types)
	}
}

func TestServiceDisconnectPublishesEdgeRemovedEvent(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-1", APIBaseURL: "http://mock:9001",
		Receivers: []registry.ReceiverView{{ID: "recv-1"}},
	}}
	pub := &fakeEventPublisher{}
	svc := NewService(fakeNodeLister{views}, newFakeIS05Client(), pub, nil)

	if err := svc.Disconnect(context.Background(), "recv-1"); err != nil {
		t.Fatalf("Disconnect() error = %v", err)
	}

	if len(pub.types) != 1 || pub.types[0] != "edge.removed" {
		t.Errorf("published events = %v, want [edge.removed]", pub.types)
	}
}

func TestServiceConnectErrorDoesNotPublish(t *testing.T) {
	pub := &fakeEventPublisher{}
	svc := NewService(fakeNodeLister{nil}, newFakeIS05Client(), pub, nil)

	if err := svc.Connect(context.Background(), "send-1", "does-not-exist"); err != ErrUnknownReceiver {
		t.Fatalf("Connect() error = %v, want ErrUnknownReceiver", err)
	}
	if len(pub.types) != 0 {
		t.Errorf("published events = %v, want none", pub.types)
	}
}

// --- S1: Edge-Cache-Verhalten (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) ---

func TestGraphDoesNotCallIS05PerRequest(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-1", APIBaseURL: "http://mock:9001",
		Receivers: []registry.ReceiverView{{ID: "recv-1"}},
	}}
	client := newFakeIS05Client()
	client.active["recv-1"] = is05.ActiveResource{SenderID: strPtr("send-1"), MasterEnable: true}

	svc := NewService(fakeNodeLister{views}, client, nil, nil)
	svc.reconcileOnce(context.Background())
	callsAfterReconcile := client.getActiveCalls

	for i := 0; i < 5; i++ {
		svc.Graph(context.Background())
	}

	if client.getActiveCalls != callsAfterReconcile {
		t.Errorf("getActiveCalls after 5x Graph() = %d, want unchanged at %d (Graph must read the cache, not IS-05)", client.getActiveCalls, callsAfterReconcile)
	}
}

func TestHandleNodeEventRemovedDeletesEdges(t *testing.T) {
	node := registry.NodeView{
		ID: "node-1", APIBaseURL: "http://mock:9001",
		Receivers: []registry.ReceiverView{{ID: "recv-1"}},
	}
	views := []registry.NodeView{node}
	client := newFakeIS05Client()
	client.active["recv-1"] = is05.ActiveResource{SenderID: strPtr("send-1"), MasterEnable: true}

	svc := NewService(fakeNodeLister{views}, client, nil, nil)
	svc.reconcileOnce(context.Background())

	if g := svc.Graph(context.Background()); len(g.Edges) != 1 {
		t.Fatalf("edges before removal = %+v, want one", g.Edges)
	}

	svc.HandleNodeEvent(context.Background(), "node.removed", node)

	if g := svc.Graph(context.Background()); len(g.Edges) != 0 {
		t.Errorf("edges after node.removed = %+v, want none", g.Edges)
	}
}

func TestHandleNodeEventAddedPopulatesEdgesWithoutFullReconcile(t *testing.T) {
	existingNode := registry.NodeView{
		ID: "node-existing", APIBaseURL: "http://existing",
		Receivers: []registry.ReceiverView{{ID: "recv-existing"}},
	}
	newNode := registry.NodeView{
		ID: "node-new", APIBaseURL: "http://new",
		Receivers: []registry.ReceiverView{{ID: "recv-new"}},
	}
	client := newFakeIS05Client()
	client.active["recv-new"] = is05.ActiveResource{SenderID: strPtr("send-new"), MasterEnable: true}

	// Cache noch nie befüllt (kein reconcileOnce) — HandleNodeEvent muss
	// trotzdem nur den neuen Node abfragen, nicht existingNode.
	svc := NewService(fakeNodeLister{[]registry.NodeView{existingNode, newNode}}, client, nil, nil)
	svc.HandleNodeEvent(context.Background(), "node.added", newNode)

	g := svc.Graph(context.Background())
	if len(g.Edges) != 1 || g.Edges[0].ToReceiver != "recv-new" {
		t.Fatalf("edges = %+v, want exactly recv-new", g.Edges)
	}
	if client.getActiveCalls != 1 {
		t.Errorf("getActiveCalls = %d, want 1 (only the new node's receiver)", client.getActiveCalls)
	}
}

func TestReconcileOnceCatchesExternallyMadeConnection(t *testing.T) {
	views := []registry.NodeView{{
		ID: "node-1", APIBaseURL: "http://mock:9001",
		Receivers: []registry.ReceiverView{{ID: "recv-1"}},
	}}
	client := newFakeIS05Client()

	svc := NewService(fakeNodeLister{views}, client, nil, nil)
	svc.reconcileOnce(context.Background())
	if g := svc.Graph(context.Background()); len(g.Edges) != 0 {
		t.Fatalf("edges before external change = %+v, want none", g.Edges)
	}

	// Simuliert eine Connection, die per curl direkt am Node geschaltet
	// wurde — an Connect() vorbei, also nicht im Cache.
	client.active["recv-1"] = is05.ActiveResource{SenderID: strPtr("send-external"), MasterEnable: true}

	svc.reconcileOnce(context.Background())

	g := svc.Graph(context.Background())
	if len(g.Edges) != 1 || g.Edges[0].FromSender != "send-external" {
		t.Errorf("edges after reconcile = %+v, want one from send-external", g.Edges)
	}
}

func TestDisconnectReadsPreviousSenderFromCacheNotIS05(t *testing.T) {
	views := []registry.NodeView{
		{ID: "node-A", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "send-A"}}},
		{ID: "node-B", APIBaseURL: "http://b", Receivers: []registry.ReceiverView{{ID: "recv-B"}}},
	}
	client := newFakeIS05Client()
	svc := NewService(fakeNodeLister{views}, client, nil, nil)

	if err := svc.Connect(context.Background(), "send-A", "recv-B"); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	callsAfterConnect := client.getActiveCalls

	if err := svc.Disconnect(context.Background(), "recv-B"); err != nil {
		t.Fatalf("Disconnect() error = %v", err)
	}

	if client.getActiveCalls != callsAfterConnect {
		t.Errorf("getActiveCalls changed during Disconnect (%d -> %d), want unchanged (previous sender must come from cache)", callsAfterConnect, client.getActiveCalls)
	}
	if enabled, ok := client.senderPatched["send-A"]; !ok || enabled {
		t.Errorf("senderPatched[send-A] = %v, %v; want false, true (previous sender correctly identified via cache)", enabled, ok)
	}
}

func TestNoteSenderFlowsReportsOnlyRealChanges(t *testing.T) {
	svc := NewService(fakeNodeLister{}, newFakeIS05Client(), nil, nil)
	node := func(flow string) registry.NodeView {
		return registry.NodeView{ID: "n", Senders: []registry.SenderView{{ID: "s1", FlowID: flow}, {ID: "s2"}}}
	}
	if c := svc.noteSenderFlows(node("f1")); len(c) != 0 {
		t.Fatalf("erste Beobachtung ist keine Änderung: %v", c)
	}
	if c := svc.noteSenderFlows(node("f1")); len(c) != 0 {
		t.Fatalf("gleicher Flow: %v", c)
	}
	// kurzzeitig ohne Sender (Abmelden/Anmelden) ändert nichts, danach neuer Flow wird erkannt
	if c := svc.noteSenderFlows(registry.NodeView{ID: "n"}); len(c) != 0 {
		t.Fatalf("Sender fehlt: %v", c)
	}
	if c := svc.noteSenderFlows(node("f2")); len(c) != 1 || c[0] != "s1" {
		t.Fatalf("neuer Flow: %v", c)
	}
}

func TestRewireReactivatesOnlyReceiversOfThatSender(t *testing.T) {
	views := []registry.NodeView{
		{ID: "node-A", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "send-A", FlowID: "f2"}}},
		{ID: "node-B", APIBaseURL: "http://b", Receivers: []registry.ReceiverView{{ID: "recv-B"}}},
		{ID: "node-C", APIBaseURL: "http://c", Receivers: []registry.ReceiverView{{ID: "recv-C"}, {ID: "recv-D"}}},
	}
	client := newFakeIS05Client()
	client.active["recv-B"] = is05.ActiveResource{SenderID: strPtr("send-A"), MasterEnable: true}
	client.active["recv-C"] = is05.ActiveResource{SenderID: strPtr("send-A"), MasterEnable: true}
	client.active["recv-D"] = is05.ActiveResource{SenderID: strPtr("send-X"), MasterEnable: true}
	svc := NewService(fakeNodeLister{views}, client, nil, nil)
	svc.reconcileOnce(context.Background())

	client.receiverErr["recv-C"] = true // ein Empfänger nicht erreichbar: die anderen werden trotzdem neu aktiviert
	if n := svc.Rewire(context.Background(), "send-A"); n != 1 {
		t.Fatalf("Rewire = %d, want 1", n)
	}
	if p, ok := client.patched["recv-B"]; !ok || p.senderID == nil || *p.senderID != "send-A" || !p.masterEnable {
		t.Errorf("recv-B nicht neu aktiviert: %+v", p)
	}
	if _, ok := client.patched["recv-D"]; ok {
		t.Error("recv-D hängt an einem anderen Sender und darf nicht berührt werden")
	}
}

type fakeMXLParams struct {
	fakeIS05Client
	params []map[string]any
}

func (f *fakeMXLParams) SenderMXLParams(context.Context, []string, string) []map[string]any {
	return f.params
}
func (f *fakeMXLParams) PatchStagedParams(context.Context, []string, string, *string, bool, []map[string]any) error {
	return nil
}

// TestMXLParamsForReplacesAutoFlowID: ein Sender, der "auto" meldet, bekommt den IS-04-Fluss; ohne UUID gibt es keine Parameter.
func TestMXLParamsForReplacesAutoFlowID(t *testing.T) {
	const flow = "11111111-2222-3333-4444-555555555555"
	view := func(flowID string) []registry.NodeView {
		return []registry.NodeView{{ID: "n", Senders: []registry.SenderView{{ID: "s", FlowID: flowID}}}}
	}
	mk := func(id any) *fakeMXLParams {
		return &fakeMXLParams{params: []map[string]any{{"mxl_domain_id": "d", "mxl_flow_id": id}}}
	}
	svc := &Service{}
	if got := svc.mxlParamsFor(context.Background(), mk("auto"), view(flow), "s"); got == nil || got[0]["mxl_flow_id"] != flow {
		t.Fatalf("auto + IS-04 flow: got %v", got)
	}
	if got := svc.mxlParamsFor(context.Background(), mk("auto"), view(""), "s"); got != nil {
		t.Fatalf("auto without flow: got %v, want nil", got)
	}
	if got := svc.mxlParamsFor(context.Background(), mk(flow), view(""), "s"); got == nil || got[0]["mxl_flow_id"] != flow {
		t.Fatalf("uuid passthrough: got %v", got)
	}
}

func TestCheckCapabilities(t *testing.T) {
	views := []registry.NodeView{{
		Senders:   []registry.SenderView{{ID: "v", MediaType: "video/v210"}, {ID: "old"}},
		Receivers: []registry.ReceiverView{{ID: "a", AcceptedMediaTypes: []string{"audio/float32"}}, {ID: "any"}},
	}}
	if err := checkCapabilities(views, "v", "a"); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("video in Audio-Empfänger: %v", err)
	}
	for _, c := range [][2]string{{"v", "any"}, {"old", "a"}, {"unbekannt", "a"}} {
		if err := checkCapabilities(views, c[0], c[1]); err != nil {
			t.Errorf("%v: %v", c, err)
		}
	}
}

// rejectAuto: wie eine Fremdfunktion, die für mxl_domain_id nur UUIDs annimmt.
type rejectAuto struct {
	*fakeMXLParams
	got []any
}

func (r *rejectAuto) PatchStagedParams(_ context.Context, _ []string, _ string, _ *string, _ bool, p []map[string]any) error {
	r.got = append(r.got, p[0]["mxl_domain_id"])
	if p[0]["mxl_domain_id"] == "auto" {
		return errors.New("400")
	}
	return nil
}

func TestPatchConnectRetriesWithSenderDomain(t *testing.T) {
	const dom, flow = "22222222-2222-3333-4444-555555555555", "11111111-2222-3333-4444-555555555555"
	fake := &rejectAuto{fakeMXLParams: &fakeMXLParams{params: []map[string]any{{"mxl_domain_id": dom, "mxl_flow_id": flow}}}}
	s := &Service{is05: fake}
	views := []registry.NodeView{{ID: "n", Senders: []registry.SenderView{{ID: "s", FlowID: flow}}}}
	if err := s.patchConnect(context.Background(), views, nil, "r", "s"); err != nil {
		t.Fatal(err)
	}
	if len(fake.got) != 2 || fake.got[0] != "auto" || fake.got[1] != dom {
		t.Fatalf("Versuche: %v", fake.got)
	}
}

// Eine Kante zu einem Sender, den die Registry nicht (mehr) kennt, gilt nicht als aktiv: der Empfänger meldet sie aus
// seinem eigenen gespeicherten Stand, sie liefert aber kein Bild.
func TestEdgeStateMarksUnknownSenderStale(t *testing.T) {
	views := []registry.NodeView{{ID: "n1", Senders: []registry.SenderView{{ID: "send-1"}}}}
	if got := edgeState(views, "send-1"); got != "active" {
		t.Errorf("known sender: state = %q, want active", got)
	}
	if got := edgeState(views, "old-sender"); got != "stale" {
		t.Errorf("unknown sender: state = %q, want stale", got)
	}
}
