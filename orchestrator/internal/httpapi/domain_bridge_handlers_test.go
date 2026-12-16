package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

// bridgeWorld: Graph, Launcher und Registry in einem — ein Start legt die Brücke als Node an.
type bridgeWorld struct {
	fakeLauncherService
	nodes  []registry.NodeView
	edges  []graph.Edge
	starts []map[string]string
	silent bool // Brücke meldet sich nicht an
	stops  []string
}

func (w *bridgeWorld) Graph(context.Context) graph.Graph { return graph.Graph{Edges: w.edges} }
func (w *bridgeWorld) Connect(_ context.Context, from, to string) error {
	w.edges = append(w.edges, graph.Edge{ID: to, FromSender: from, ToReceiver: to})
	return nil
}
func (w *bridgeWorld) Disconnect(context.Context, string) error { return nil }
func (w *bridgeWorld) Stop(id string) error                     { w.stops = append(w.stops, id); return nil }
func (w *bridgeWorld) StartLabeled(nodeType, _, host, _ string, env map[string]string) (launcher.Instance, error) {
	w.starts = append(w.starts, env)
	id := "bridge" + string(rune('0'+len(w.starts)))
	w.instances = append(w.instances, launcher.Instance{ID: id, Type: nodeType, HostID: host, ExtraEnv: env})
	if !w.silent {
		w.nodes = append(w.nodes, registry.NodeView{ID: "n-" + id, InstanceID: id,
			Receivers: []registry.ReceiverView{{ID: id + "-rv", Format: vf}, {ID: id + "-ra", Format: af}},
			Senders:   []registry.SenderView{{ID: id + "-sv", Format: vf}, {ID: id + "-sa", Format: af}}})
	}
	return w.instances[len(w.instances)-1], nil
}
func (w *bridgeWorld) Get(id string) (launcher.Instance, bool) {
	for _, i := range w.instances {
		if i.ID == id {
			return i, true
		}
	}
	return launcher.Instance{}, false
}
func (w *bridgeWorld) List() []launcher.Instance { return w.instances }

type bridgeNodes struct{ w *bridgeWorld }

func (n bridgeNodes) List() []registry.NodeView            { return n.w.nodes }
func (n bridgeNodes) Get(string) (registry.NodeView, bool) { return registry.NodeView{}, false }
func (n bridgeNodes) PollDuration() time.Duration          { return 0 }

const (
	vf = "urn:x-nmos:format:video"
	af = "urn:x-nmos:format:audio"
)

func newBridgeWorld() (*bridgeWorld, *domainBridges) {
	w := &bridgeWorld{}
	studio := map[string]string{"OMP_MXL_DOMAIN_NAME": "studio"}
	w.instances = []launcher.Instance{{ID: "src"}, {ID: "v1", ExtraEnv: studio}, {ID: "v2", ExtraEnv: studio}, {ID: "far", HostID: "h2", ExtraEnv: studio}}
	sink := func(id, inst string) registry.NodeView {
		return registry.NodeView{ID: id, InstanceID: inst, Receivers: []registry.ReceiverView{{ID: id + "-v", Format: vf}, {ID: id + "-a", Format: af}}}
	}
	w.nodes = []registry.NodeView{
		{ID: "s", InstanceID: "src", Senders: []registry.SenderView{
			{ID: "sv", Format: vf, Width: 1920, Height: 1080, RateNum: 50, RateDen: 1},
			{ID: "sa", Format: af, ChannelCount: 8, SampleRate: 48000}}},
		sink("k1", "v1"), sink("k2", "v2"), sink("kf", "far"),
	}
	return w, &domainBridges{gs: w, ls: w, ds: bridgeDomains{}, nodes: bridgeNodes{w}}
}

func TestDomainBridgeStartsOnceAndSharesPictureAndSound(t *testing.T) {
	w, b := newBridgeWorld()
	for _, p := range [][2]string{{"sv", "k1-v"}, {"sa", "k1-a"}, {"sv", "k2-v"}} {
		if _, err := b.connect(context.Background(), p[0], p[1]); err != nil {
			t.Fatalf("connect %v: %v", p, err)
		}
	}
	if len(w.starts) != 1 {
		t.Fatalf("starts = %d, want one shared bridge", len(w.starts))
	}
	env := w.starts[0]
	for k, v := range map[string]string{"OMP_WIDTH": "1920", "OMP_HEIGHT": "1080", "OMP_FRAMERATE_NUM": "50", "OMP_AUDIO_CHANNELS": "8", "OMP_MXL_TARGET_DOMAIN_NAME": "studio"} {
		if env[k] != v {
			t.Errorf("env[%s] = %q, want %q", k, env[k], v)
		}
	}
	// Quelle einmal in die Brücke (Bild und Ton), dann je Ziel eine Kante aus der Brücke.
	if len(w.edges) != 5 {
		t.Fatalf("edges = %v", w.edges)
	}
}

func TestDomainBridgeRefusals(t *testing.T) {
	_, b := newBridgeWorld()
	for name, p := range map[string][2]string{"other host": {"sv", "kf-v"}, "kind mismatch": {"sv", "k1-a"}} {
		_, err := b.connect(context.Background(), p[0], p[1])
		be, ok := err.(bridgeError)
		if !ok || be.status != http.StatusConflict {
			t.Errorf("%s: err = %v, want 409", name, err)
		}
	}
}

func TestDomainBridgeStopsBridgeThatNeverRegisters(t *testing.T) {
	w, b := newBridgeWorld()
	w.silent = true
	old, oldPoll := bridgeRegisterTimeout, bridgeRegisterPoll
	bridgeRegisterTimeout, bridgeRegisterPoll = 20*time.Millisecond, time.Millisecond
	defer func() { bridgeRegisterTimeout, bridgeRegisterPoll = old, oldPoll }()
	if _, err := b.connect(context.Background(), "sv", "k1-v"); err == nil {
		t.Fatal("want error")
	}
	if len(w.stops) != 1 || len(w.edges) != 0 {
		t.Fatalf("stops = %v, edges = %v", w.stops, w.edges)
	}
}
