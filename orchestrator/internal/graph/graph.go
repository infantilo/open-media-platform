// Package graph liefert die Graph-API des Flow-Editors (UMSETZUNG.md B1):
// eine reine Projektion des Standard-Zustands (IS-04-Registry-Snapshot +
// IS-05-Active-Endpoints der Receiver) — kein eigenes Datenmodell
// (ARCHITECTURE.md §4.5a).
package graph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/errcodes"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/problems"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/is05"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logbus"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/tracing"
)

// ReconcileInterval ist der Abstand zwischen zwei vollen Edge-Cache-
// Neuaufbauten im Hintergrund (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md
// S1) — fängt Abweichungen ab, die an Service.Connect/Disconnect und den
// gezielten Node-Event-Abgleich (HandleNodeEvent) vorbei entstanden sind
// (z. B. eine Connection, die direkt per curl am Node geschaltet wurde).
const ReconcileInterval = 60 * time.Second

// Port ist ein Ein- oder Ausgang einer Kachel (Receiver bzw. Sender).
// Format kommt unverändert aus dem IS-04-Snapshot (registry.SenderView/
// ReceiverView) und erlaubt der UI, inkompatible Ports beim Drag & Drop
// zu erkennen (UMSETZUNG.md B3) — der Orchestrator selbst entscheidet
// nichts über Kompatibilität. Transport (seit Kapitel 13 Teil 2,
// docs/END-GOAL-FEATURES.md §13.4) ebenso unverändert durchgereicht —
// die UI nutzt ihn, um MXL-Kanten (host-lokal, §13.1) über Host-
// Zonengrenzen hinweg im Warn-Stil zu rendern.
type Port struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Format    string `json:"format"`
	Transport string `json:"transport,omitempty"`
	// GroupHint: roher NMOS-grouphint-Tag des Senders (nur Outputs), s.
	// registry.SenderView.GroupHint.
	GroupHint string `json:"groupHint,omitempty"`
}

// Node ist eine Kachel im Flow-Editor.
type Node struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Inputs  []Port `json:"inputs"`
	Outputs []Port `json:"outputs"`
	Health  string `json:"health"`
	// InstanceID ist gesetzt, wenn der Node vom Instanz-Launcher gestartet
	// wurde (UMSETZUNG.md C8) — Grundlage für den Stop-Control an der
	// Kachel (ui/graph/flow-canvas.ts).
	InstanceID string `json:"instanceId,omitempty"`
	// Problems: vom Node gemeldete, noch anstehende Probleme (Port = ID des betroffenen Ein-/Ausgangs).
	Problems []problems.Problem `json:"problems,omitempty"`
}

// Edge ist eine IS-05-Connection zwischen Sender und Receiver. Die ID
// entspricht der Receiver-ID: ein Receiver hat immer höchstens eine
// aktive Connection, das macht die Receiver-ID zu einer natürlichen,
// eindeutigen Edge-ID ohne zusätzliches Datenmodell.
type Edge struct {
	ID         string `json:"id"`
	FromSender string `json:"fromSender"`
	ToReceiver string `json:"toReceiver"`
	State      string `json:"state"`
	// Media: gemessener Zustand (fließt, steht …); nur bei MXL-Leitungen.
	Media *flowstate.Media `json:"media,omitempty"`
}

// Graph ist der Body von GET /api/v1/graph.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

var (
	// ErrUnknownReceiver wird geliefert, wenn keine Node im aktuellen
	// Registry-Snapshot einen Receiver mit der angefragten ID besitzt.
	ErrUnknownReceiver = errors.New("graph: unknown receiver")
	// ErrNodeUnreachable wird geliefert, wenn die Node keine bekannte
	// API-Basis-URL hat (kein "api.endpoints"-Eintrag in ihrem
	// IS-04-Node-Resource).
	ErrNodeUnreachable = errors.New("graph: node has no reachable api endpoint")
	// ErrRoutingLoop wird geliefert, wenn die angefragte Verbindung eine
	// Feedback-Schleife im Node-Signalfluss schließen würde (Node A
	// speist über eine Kette von Kanten am Ende wieder sich selbst).
	ErrRoutingLoop = errors.New("graph: connecting would create a routing loop")
	// ErrIncompatible: der Flow des Senders erfüllt die Receiver Capabilities nicht (BCP-004-01).
	ErrIncompatible = errors.New("graph: receiver does not accept the sender's media type")
)

// NodeLister liefert den zuletzt bekannten Node-Snapshot (implementiert
// von *registry.Store).
type NodeLister interface {
	List() []registry.NodeView
}

// is05Client ist die von Service genutzte Teilmenge von *is05.Client —
// als Interface gehalten, damit Service-Tests ohne echte HTTP-Aufrufe
// auskommen.
type is05Client interface {
	GetActive(ctx context.Context, connectionAPIs []string, receiverID string) (is05.ActiveResource, error)
	PatchStaged(ctx context.Context, connectionAPIs []string, receiverID string, senderID *string, masterEnable bool) error
	PatchSenderStaged(ctx context.Context, connectionAPIs []string, senderID string, masterEnable bool) error
}

// mxlParamPatcher ist optional: ein is05-Client, der MXL-Transportparameter
// des Senders lesen und beim Verbinden mitsenden kann. Fremdfunktionen
// (mxl-stack) loesen den Fluss nicht selbst aus sender_id auf.
type mxlParamPatcher interface {
	SenderMXLParams(ctx context.Context, connectionAPIs []string, senderID string) []map[string]any
	PatchStagedParams(ctx context.Context, connectionAPIs []string, receiverID string, senderID *string, masterEnable bool, params []map[string]any) error
}

// patchConnect verbindet receiverID mit senderID; haengt die MXL-Parameter
// des Senders an, wenn dieser welche meldet und der Client es kann.
func (s *Service) patchConnect(ctx context.Context, views []registry.NodeView, receiverAPIs []string, receiverID, senderID string) error {
	if mp, ok := s.is05.(mxlParamPatcher); ok {
		if params := s.mxlParamsFor(ctx, mp, views, senderID); params != nil {
			err := mp.PatchStagedParams(ctx, receiverAPIs, receiverID, &senderID, true, params)
			if err == nil || params[0]["mxl_domain_id"] != "auto" {
				return err
			}
			// Manche Fremdfunktionen verlangen für `mxl_domain_id` eine UUID und lehnen `auto` ab: dann mit der Domain des
			// Senders (gilt auf demselben Rechner; nur dort laufen Fremdfunktionen).
			sn, found := findNodeByPort(views, senderID)
			if !found {
				return err
			}
			own := mp.SenderMXLParams(ctx, sn.ConnectionAPIs(senderID), senderID)
			if len(own) == 0 || !isUUID(own[0]["mxl_domain_id"]) {
				return err
			}
			params[0]["mxl_domain_id"] = own[0]["mxl_domain_id"]
			return mp.PatchStagedParams(ctx, receiverAPIs, receiverID, &senderID, true, params)
		}
	}
	return s.is05.PatchStaged(ctx, receiverAPIs, receiverID, &senderID, true)
}

// mxlParamsFor liefert die MXL-Transportparameter des Senders mit einer echten Flow-UUID. Unsere eigenen Nodes melden im
// IS-05-/active teils "auto" als mxl_flow_id (der Fluss entsteht erst beim Verbinden); dann gilt der in IS-04 gemeldete Fluss
// des Senders, und fehlt auch der, werden keine Parameter gesendet (die Funktion lehnt Nicht-UUIDs mit 400 ab).
func (s *Service) mxlParamsFor(ctx context.Context, mp mxlParamPatcher, views []registry.NodeView, senderID string) []map[string]any {
	sn, found := findNodeByPort(views, senderID)
	if !found {
		return nil
	}
	params := mp.SenderMXLParams(ctx, sn.ConnectionAPIs(senderID), senderID)
	if params == nil {
		return nil
	}
	// Die Domain-ID des Senders gilt nicht für den Empfänger (je Rechner eine eigene, und Flows können gespiegelt sein):
	// der Empfänger löst `auto` selbst auf.
	if _, ok := params[0]["mxl_domain_id"]; ok {
		params = append([]map[string]any(nil), params...)
		first := maps.Clone(params[0])
		first["mxl_domain_id"] = "auto"
		params[0] = first
	}
	if isUUID(params[0]["mxl_flow_id"]) {
		return params
	}
	for _, sd := range sn.Senders {
		if sd.ID == senderID && isUUID(sd.FlowID) {
			out := make([]map[string]any, len(params))
			for i, m := range params {
				c := map[string]any{}
				for k, v := range m {
					c[k] = v
				}
				out[i] = c
			}
			out[0]["mxl_flow_id"] = sd.FlowID
			return out
		}
	}
	return nil
}

// checkCapabilities lehnt nur ab, was sicher nicht passt: beide Seiten bekannt und der Medientyp nicht aufgeführt.
// transportBus: Sender/Receiver einer Steuerdaten-Leitung (omp-node-sdk `datalink`).
const transportBus = "urn:x-omp:transport:bus"

func checkCapabilities(views []registry.NodeView, senderID, receiverID string) error {
	var mediaType, from, to string
	var accepted []string
	for _, n := range views {
		for _, s := range n.Senders {
			if s.ID == senderID {
				mediaType, from = s.MediaType, s.Transport
			}
		}
		for _, r := range n.Receivers {
			if r.ID == receiverID {
				accepted, to = r.AcceptedMediaTypes, r.Transport
			}
		}
	}
	// Steuerdaten-Leitungen (z. B. PTZ) passen nur zueinander, nie auf Bild oder Ton.
	if (from == transportBus) != (to == transportBus) && from != "" && to != "" {
		return fmt.Errorf("%w: control wire and media port", ErrIncompatible)
	}
	known := strings.HasPrefix(mediaType, "video/") || strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "application/")
	if !known || len(accepted) == 0 || slices.Contains(accepted, mediaType) {
		return nil
	}
	return fmt.Errorf("%w: %s, accepted: %s", ErrIncompatible, mediaType, strings.Join(accepted, ", "))
}

func isUUID(v any) bool {
	str, ok := v.(string)
	if !ok || len(str) != 36 {
		return false
	}
	for i, c := range str {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'):
			return false
		}
	}
	return true
}

// EventPublisher verteilt ein SSE-Event an alle verbundenen Flow-Editor-
// Clients (implementiert von *sse.Hub). Schließt eine Lücke aus B4: bis
// hierhin lösten nur Node-Inventar-Änderungen ("node.added" etc., siehe
// registry.Poller) ein Neuladen des Graphen im Browser aus — eine Kante,
// die ein anderer Client (oder ein Skript) über die API erzeugt/trennt,
// blieb im eigenen Tab unsichtbar bis zum manuellen Reload. Optional
// (darf nil sein, z. B. in Tests) wie registry.Poller.OnChange.
type EventPublisher interface {
	Broadcast(sse.Event)
}

// LogPublisher veröffentlicht eine strukturierte Log-Zeile auf den
// zentralen Log-Kanal (ARCHITECTURE.md §25.2, implementiert von
// *logbus.Publisher) — trägt bei einem fehlschlagenden IS-05-Aufruf die
// trace_id aus ctx, damit die Ursache im Diagnose-Cockpit (§25.3)
// hostübergreifend nachvollziehbar bleibt. Optional (darf nil sein, z. B.
// in Tests) — gleiches additives Muster wie EventPublisher.
type LogPublisher interface {
	Publish(ctx context.Context, e logbus.Entry)
}

// Service baut den Graphen und führt IS-05-Verbindungsänderungen aus.
//
// Edges werden in edges gecacht (S1): GET /api/v1/graph liest nur noch
// den Cache statt pro Aufruf einen IS-05-GetActive-Roundtrip je Receiver
// zu machen (vorher N×M — N Nodes × M Receiver — bei jedem einzelnen
// GET). Der Cache wird gehalten durch: den initialen Full-Rebuild
// (Run/reconcileOnce beim Start), eigene Connect/Disconnect-Aufrufe
// (mutieren den Cache direkt), HandleNodeEvent (node.removed entfernt
// Kanten, node.added gleicht nur die neue Node ab) und einen
// periodischen Full-Rebuild alle ReconcileInterval als Netz gegen extern
// (an OMP vorbei) geschaltete Connections.
type Service struct {
	nodes  NodeLister
	is05   is05Client
	events EventPublisher
	logs   LogPublisher

	mu    sync.RWMutex
	edges map[string]Edge // Schlüssel: Receiver-ID == Edge-ID
	// flows: zuletzt gesehener Flow je Sender (Kap. 107.6a). Wechselt der Flow eines Senders bei gleicher Sender-ID (z. B. Matrix-Ausgang
	// mit neuer Kanalzahl), müssen angeschlossene Empfänger neu aktiviert werden, sonst zeigen sie noch auf den alten Flow.
	flows map[string]string
	// memory/remembered: dauerhaft gemerkte Verbindungen (memory.go).
	memory     Memory
	remembered map[portKey]Remembered
	problems   func(nodeID string) []problems.Problem
	flowMedia  func(flowID string) (flowstate.Media, bool)
	losses     func(nodeID, dir, flowID string) (uint64, bool)
	sentMedia  map[string]*flowstate.Media // zuletzt gemeldet, je Leitung (nur RefreshMedia)
	watch      mediaWatch
	onChange   func(MediaChange)
	onAlarm    func(SourceAlarm)
}

// SetProblems hängt die anstehenden Node-Probleme an die Kacheln.
func (s *Service) SetProblems(f func(nodeID string) []problems.Problem) { s.problems = f }

// SetLosses liefert die vom Node gezählten Verluste je Ein-/Ausgang (Paket portstats).
func (s *Service) SetLosses(f func(nodeID, dir, flowID string) (uint64, bool)) { s.losses = f }

// receiverLost: was der Empfänger in der letzten Minute an diesem Flow verloren hat.
func (s *Service) receiverLost(views []registry.NodeView, senderID, receiverID string) (uint64, bool) {
	if s.losses == nil {
		return 0, false
	}
	node, ok := findNodeByReceiver(views, receiverID)
	if !ok {
		return 0, false
	}
	for _, n := range views {
		for _, snd := range n.Senders {
			if snd.ID == senderID {
				return s.losses(node.ID, "in", snd.FlowID)
			}
		}
	}
	return 0, false
}

// SetMedia liefert den gemessenen Zustand je MXL-Flow (Paket flowstate).
func (s *Service) SetMedia(f func(flowID string) (flowstate.Media, bool)) { s.flowMedia = f }

// NewService verbindet einen NodeLister mit einem IS-05-Client und
// (optional, darf nil sein) einem EventPublisher für Live-Updates sowie
// einem LogPublisher für den zentralen Log-Kanal (ARCHITECTURE.md
// §25.2, UMSETZUNG.md D19).
func NewService(nodes NodeLister, client is05Client, events EventPublisher, logs LogPublisher) *Service {
	return &Service{nodes: nodes, is05: client, events: events, logs: logs, edges: map[string]Edge{}, flows: map[string]string{}, remembered: map[portKey]Remembered{}}
}

// publishLog — s. LogPublisher-Doku. Stiller No-Op ohne konfigurierten
// LogPublisher (additiv, gleiche Linie wie publish()/EventPublisher).
func (s *Service) publishLog(ctx context.Context, level, message, nodeID string) {
	if s.logs == nil {
		return
	}
	s.logs.Publish(ctx, logbus.Entry{Level: level, Message: message, NodeID: nodeID, Source: "orchestrator"})
}

// Run füllt den Edge-Cache initial und hält ihn danach per periodischem
// Full-Rebuild (ReconcileInterval) aktuell, bis ctx endet — analog zu
// registry.Poller.Run. Bis zum ersten Durchlauf liefert Graph() einen
// leeren Edge-Satz (gleiches Anlaufverhalten wie registry.Store vor dem
// ersten Poll).
func (s *Service) Run(ctx context.Context) {
	s.reconcileOnce(ctx)

	ticker := time.NewTicker(ReconcileInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.reconcileOnce(ctx)
		}
	}
}

// reconcileOnce baut den Edge-Cache komplett neu aus dem aktuellen
// IS-05-Zustand (derselbe teure N×M-GetActive-Durchlauf wie früher pro
// GET /api/v1/graph, jetzt nur noch alle ReconcileInterval) und
// protokolliert Abweichungen vom bisherigen Cache-Stand.
func (s *Service) reconcileOnce(ctx context.Context) {
	views := s.nodes.List()
	fresh := s.buildEdgesMap(ctx, views)

	s.mu.Lock()
	previous := s.edges
	s.edges = fresh
	s.mu.Unlock()

	logEdgeDivergence(previous, fresh)
	// Auch außerhalb von Connect geschaltete (und vor dieser Fassung bestehende) Verbindungen merken. Verschwundene
	// bleiben gemerkt: nach einem Neustart sind die Nodes zunächst unverbunden.
	for receiver, e := range fresh {
		s.remember(views, e.FromSender, receiver)
	}
}

// logEdgeDivergence meldet Kanten, die sich zwischen zwei Cache-Ständen
// unterscheiden — z. B. eine Connection, die extern (per curl direkt am
// Node) an Connect/Disconnect vorbei geschaltet wurde.
func logEdgeDivergence(previous, fresh map[string]Edge) {
	for id, freshEdge := range fresh {
		if prevEdge, ok := previous[id]; !ok {
			slog.Info("graph reconcile: edge appeared outside Connect/Disconnect", "receiver", id, "sender", freshEdge.FromSender)
		} else if prevEdge != freshEdge {
			slog.Info("graph reconcile: edge changed outside Connect/Disconnect", "receiver", id, "was_sender", prevEdge.FromSender, "now_sender", freshEdge.FromSender)
		}
	}
	for id := range previous {
		if _, ok := fresh[id]; !ok {
			slog.Info("graph reconcile: edge disappeared outside Connect/Disconnect", "receiver", id)
		}
	}
}

// HandleNodeEvent hält den Edge-Cache bei Node-Inventar-Änderungen
// aktuell (angeschlossen an registry.Poller.OnChange, s. main.go):
// "node.removed" entfernt sämtliche Kanten der verschwundenen Node ohne
// jeden weiteren IS-05-Aufruf; "node.added" gleicht gezielt nur die
// Receiver der neuen Node per GetActive ab (kein voller Rebuild).
// "node.updated" bleibt unbehandelt — ein Receiver-Satz-Wechsel auf
// einer bestehenden Node wird spätestens vom nächsten periodischen
// reconcileOnce (Run) erfasst.
func (s *Service) HandleNodeEvent(ctx context.Context, eventType string, node registry.NodeView) {
	if eventType == "node.added" || eventType == "node.updated" {
		// Flow-Wechsel bei gleicher Sender-ID: Empfänger im Hintergrund neu aktivieren (IS-05-Aufrufe nicht im Poller-Takt).
		for _, id := range s.noteSenderFlows(node) {
			go s.Rewire(context.WithoutCancel(ctx), id)
		}
	}
	switch eventType {
	case "node.removed":
		s.mu.Lock()
		for _, r := range node.Receivers {
			delete(s.edges, r.ID)
		}
		s.mu.Unlock()
	case "node.added":
		if node.APIBaseURL == "" {
			return
		}
		for _, r := range node.Receivers {
			active, err := s.is05.GetActive(ctx, node.ConnectionAPIs(r.ID), r.ID)
			if err != nil {
				slog.Warn("is05 GetActive failed for newly added node", "receiver", r.ID, "error", err)
				continue
			}
			if active.SenderID != nil && active.MasterEnable {
				s.setEdge(Edge{ID: r.ID, FromSender: *active.SenderID, ToReceiver: r.ID, State: edgeState(s.nodes.List(), *active.SenderID)})
			}
		}
	}
}

// edgeState: "active", wenn die Registry den Sender kennt; sonst "stale". Ein Empfänger kann nach einem Neustart aus
// seinem eigenen gespeicherten Stand noch auf einen Sender zeigen, den es nicht mehr gibt (neue IS-04-ID); eine solche
// Kante liefert kein Bild und darf nicht als aktiv gelten. Die Oberfläche zeichnet alles außer "active" grau.
func edgeState(views []registry.NodeView, senderID string) string {
	if _, ok := findNodeByPort(views, senderID); ok {
		return "active"
	}
	return "stale"
}

// noteSenderFlows merkt sich den Flow jedes Senders der Node und liefert die Sender, deren Flow sich seit dem letzten Stand geändert hat.
// Ein kurzzeitig fehlender Sender (Abmelden und neu Anmelden) ändert den gemerkten Stand nicht.
func (s *Service) noteSenderFlows(node registry.NodeView) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var changed []string
	for _, snd := range node.Senders {
		if snd.FlowID == "" {
			continue
		}
		if prev, ok := s.flows[snd.ID]; ok && prev != snd.FlowID {
			changed = append(changed, snd.ID)
		}
		s.flows[snd.ID] = snd.FlowID
	}
	return changed
}

// Rewire aktiviert alle Empfänger neu, die mit senderID verbunden sind (gleicher Sender, IS-05-PATCH mit derselben Sender-ID: der Node
// löst den Flow dabei neu auf). Keine Schleifenprüfung und kein Sender-PATCH nötig: die Verbindung besteht ja schon.
// Rückgabe: Anzahl erfolgreich neu aktivierter Empfänger.
func (s *Service) Rewire(ctx context.Context, senderID string) int {
	ctx = tracing.Ensure(ctx)
	views := s.nodes.List()
	n := 0
	for _, e := range s.snapshotEdges() {
		if e.FromSender != senderID {
			continue
		}
		node, ok := findNodeByReceiver(views, e.ToReceiver)
		if !ok || node.APIBaseURL == "" {
			continue
		}
		if err := s.patchConnect(ctx, views, node.ConnectionAPIs(e.ToReceiver), e.ToReceiver, senderID); err != nil {
			slog.Warn("graph rewire: receiver reactivation failed", "receiver", e.ToReceiver, "sender", senderID, "error", err)
			s.publishLog(ctx, "warn", fmt.Sprintf("flow of sender %s changed; reactivating receiver %s failed: %v", senderID, e.ToReceiver, err), node.ID)
			continue
		}
		n++
	}
	if n > 0 {
		slog.Info("graph rewire: receivers reactivated after flow change", "sender", senderID, "receivers", n)
	}
	return n
}

func (s *Service) setEdge(e Edge) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.edges[e.ID] = e
}

func (s *Service) deleteEdge(receiverID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.edges, receiverID)
}

func (s *Service) lookupEdge(receiverID string) (Edge, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.edges[receiverID]
	return e, ok
}

// Edges liefert eine sortierte Kopie der aktuellen Kanten (für Prüfungen außerhalb des Pakets, z. B. Migration).
func (s *Service) Edges() []Edge { return s.snapshotEdges() }

// snapshotEdges liefert eine sortierte Kopie des aktuellen Edge-Caches —
// sortiert nach ID, damit GET /api/v1/graph eine stabile Reihenfolge
// liefert (weniger UI-Re-Render-Churn) statt Map-Iterationsreihenfolge.
func (s *Service) snapshotEdges() []Edge {
	s.mu.RLock()
	defer s.mu.RUnlock()
	edges := make([]Edge, 0, len(s.edges))
	for _, e := range s.edges {
		edges = append(edges, e)
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return edges
}

// publish sendet ein "edge.added"/"edge.removed"-Event, falls ein
// EventPublisher konfiguriert ist. Der Payload enthält nur die
// Receiver-ID (== Edge-ID) — die UI reagiert ohnehin mit einem vollen
// GET /api/v1/graph (siehe ui/graph/flow-canvas.ts), der Event-Inhalt
// selbst ist nur ein Trigger, keine Datenquelle.
func (s *Service) publish(eventType, receiverID string) {
	if s.events == nil {
		return
	}
	data, err := json.Marshal(map[string]string{"id": receiverID})
	if err != nil {
		return
	}
	s.events.Broadcast(sse.Event{Type: eventType, Data: data})
}

// Graph liefert den kompletten Ist-Zustand: Nodes aus dem Registry-
// Snapshot, Edges aus dem Edge-Cache (S1 — kein IS-05-Roundtrip mehr pro
// Aufruf, s. Service-Dokumentation oben).
func (s *Service) Graph(ctx context.Context) Graph {
	views := s.nodes.List()
	nodes := buildNodes(views)
	if s.problems != nil {
		for i := range nodes {
			if nodes[i].Health == "ok" {
				nodes[i].Problems = s.problems(nodes[i].ID)
			}
		}
	}
	return Graph{Nodes: nodes, Edges: s.withMedia(views, s.snapshotEdges())}
}

const transportMXL = "urn:x-nmos:transport:mxl"

// mediaFor: Zustand der Leitung am Sender; nil bei Verbindungen ohne MXL (Bus, Netz).
func (s *Service) mediaFor(views []registry.NodeView, senderID string) *flowstate.Media {
	for _, n := range views {
		for _, snd := range n.Senders {
			if snd.ID != senderID {
				continue
			}
			if snd.Transport != transportMXL || snd.FlowID == "" {
				return nil
			}
			if m, ok := s.flowMedia(snd.FlowID); ok {
				return &m
			}
			// Flow liegt nicht auf diesem Rechner (oder nirgends): keine Aussage, nie „grün“.
			return &flowstate.Media{State: flowstate.Unmeasured, Reason: flowstate.ReasonNoReport}
		}
	}
	return nil
}

func (s *Service) withMedia(views []registry.NodeView, edges []Edge) []Edge {
	if s.flowMedia == nil {
		return edges
	}
	for i := range edges {
		edges[i].Media = s.mediaFor(views, edges[i].FromSender)
		if edges[i].Media != nil {
			edges[i].Media.Lost, edges[i].Media.Losing = s.receiverLost(views, edges[i].FromSender, edges[i].ToReceiver)
		}
		if edges[i].Media != nil && s.receiverProblem(views, edges[i].ToReceiver) {
			// Der Empfänger nimmt die Quelle nicht an, egal was im Flow ankommt.
			edges[i].Media = &flowstate.Media{State: flowstate.Rejected, Reason: flowstate.ReasonNodeProblem, Since: edges[i].Media.Since}
		}
	}
	return edges
}

// receiverProblem: steht an diesem Eingang ein Problem an?
func (s *Service) receiverProblem(views []registry.NodeView, receiverID string) bool {
	if s.problems == nil {
		return false
	}
	node, ok := findNodeByReceiver(views, receiverID)
	if !ok {
		return false
	}
	for _, p := range s.problems(node.ID) {
		if p.Port == receiverID {
			return true
		}
	}
	return false
}

// OnMedia meldet Zustandswechsel (Zeitleiste) und stehende Quellen (Alarm). Vor dem ersten RefreshMedia setzen.
func (s *Service) OnMedia(change func(MediaChange), alarm func(SourceAlarm)) {
	s.onChange, s.onAlarm = change, alarm
}

// sourceLabel: „Node / Ausgang“ eines Senders.
func sourceLabel(views []registry.NodeView, senderID string) string {
	for _, n := range views {
		for _, snd := range n.Senders {
			if snd.ID == senderID {
				return n.Label + " / " + snd.Label
			}
		}
	}
	return senderID
}

// RefreshMedia meldet Leitungen, deren Zustand sich geändert hat, als "edge.media" (ohne dass die Oberfläche den ganzen
// Graphen neu laden muss).
func (s *Service) RefreshMedia() {
	if s.flowMedia == nil || s.events == nil {
		return
	}
	views := s.nodes.List()
	edges := s.withMedia(views, s.snapshotEdges())
	changes, alarms := s.watch.observe(time.Now(), edges, s.sentMedia, func(id string) string { return sourceLabel(views, id) })
	// Nach außen ohne Sperre.
	defer func() {
		for _, c := range changes {
			if s.onChange != nil {
				s.onChange(c)
			}
		}
		for _, a := range alarms {
			if s.onAlarm != nil {
				s.onAlarm(a)
			}
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]*flowstate.Media, len(edges))
	for _, e := range edges {
		next[e.ID] = e.Media
		if e.Media == nil || !e.Media.Changed(s.sentMedia[e.ID]) {
			continue
		}
		if data, err := json.Marshal(map[string]any{"id": e.ID, "media": e.Media}); err == nil {
			s.events.Broadcast(sse.Event{Type: "edge.media", Data: data})
		}
	}
	s.sentMedia = next
}

// Connect PATCHt den Receiver toReceiver auf fromSender (sofortige
// Aktivierung) — der eigentliche IS-05-PATCH hinter POST
// /api/v1/graph/edges. Lehnt Verbindungen ab, die eine Feedback-
// Schleife im Node-Signalfluss schließen würden (ErrRoutingLoop):
// generische Prüfung über die bestehenden Kanten, ohne Node-Typ-Wissen
// — konservativ angenommen wird, dass jeder Node mit Ein- und
// Ausgängen seine Ausgänge von seinen Eingängen ableitet.
//
// Schaltet zusätzlich (best-effort) den Sender-Ausgang selbst scharf
// (UMSETZUNG.md C3: "IS-05-Connection-API des Nodes steuert ... Start/
// Stop") — ein Fehler dabei bricht die bereits erfolgreiche Receiver-
// Verbindung nicht ab, da nicht jeder Node eine eigene Sender-seitige
// Connection-API implementiert (z. B. der Mock-Node, Schritt A7/B1).
func (s *Service) Connect(ctx context.Context, fromSender, toReceiver string) error {
	// ARCHITECTURE.md §25.1: ein Trace beginnt hier, falls der Aufrufer
	// (z. B. handlePostGraphEdge) noch keinen mitgebracht hat — dieselbe
	// trace_id trägt sowohl den ausgehenden IS-05-PATCH (is05.Client
	// liest sie aus ctx) als auch jede hier veröffentlichte Log-Zeile.
	ctx = tracing.Ensure(ctx)
	views := s.nodes.List()

	receiverNode, ok := findNodeByReceiver(views, toReceiver)
	if !ok {
		return ErrUnknownReceiver
	}
	if receiverNode.APIBaseURL == "" {
		return ErrNodeUnreachable
	}

	senderNode, senderFound := findNodeByPort(views, fromSender)
	if senderFound {
		if senderNode.ID == receiverNode.ID {
			return ErrRoutingLoop
		}
		signalGraph := buildNodeSignalGraph(views, s.snapshotEdges())
		if reachable(signalGraph, receiverNode.ID, senderNode.ID) {
			return ErrRoutingLoop
		}
	}

	if err := checkCapabilities(views, fromSender, toReceiver); err != nil {
		s.publishLog(ctx, "error", err.Error(), receiverNode.ID)
		return err
	}

	if err := s.patchConnect(ctx, views, receiverNode.ConnectionAPIs(toReceiver), toReceiver, fromSender); err != nil {
		s.publishLog(ctx, "error", fmt.Sprintf("is05 PatchStaged failed: %v", err), receiverNode.ID)
		return err
	}

	if senderFound && senderNode.APIBaseURL != "" {
		if err := s.is05.PatchSenderStaged(ctx, senderNode.ConnectionAPIs(fromSender), fromSender, true); err != nil {
			slog.Warn("is05 PatchSenderStaged failed (node may not implement a sender-side connection API)",
				"sender", fromSender, "error", err)
			s.publishLog(ctx, "warn",
				errcodes.Tag("OMP-4001", fmt.Sprintf("is05 PatchSenderStaged failed (node may not implement a sender-side connection API): %v", err)),
				senderNode.ID)
		}
	}

	s.setEdge(Edge{ID: toReceiver, FromSender: fromSender, ToReceiver: toReceiver, State: "active"})
	s.remember(views, fromSender, toReceiver)
	s.publish("edge.added", toReceiver)
	return nil
}

// Disconnect trennt receiverID — der IS-05-PATCH hinter DELETE
// /api/v1/graph/edges/<id>. Schaltet (best-effort, siehe Connect) auch
// den zuvor verbundenen Sender wieder ab, s. mayDisableSender.
func (s *Service) Disconnect(ctx context.Context, receiverID string) error {
	// S. Connect-Kommentar zum selben tracing.Ensure-Aufruf.
	ctx = tracing.Ensure(ctx)
	views := s.nodes.List()

	node, ok := findNodeByReceiver(views, receiverID)
	if !ok {
		return ErrUnknownReceiver
	}
	if node.APIBaseURL == "" {
		return ErrNodeUnreachable
	}

	previousSenderID := ""
	if edge, ok := s.lookupEdge(receiverID); ok {
		previousSenderID = edge.FromSender
	}

	if err := s.is05.PatchStaged(ctx, node.ConnectionAPIs(receiverID), receiverID, nil, false); err != nil {
		s.publishLog(ctx, "error", fmt.Sprintf("is05 PatchStaged (disconnect) failed: %v", err), node.ID)
		return err
	}

	if previousSenderID != "" && s.mayDisableSender(views, previousSenderID, receiverID) {
		if senderNode, ok := findNodeByPort(views, previousSenderID); ok && senderNode.APIBaseURL != "" {
			if err := s.is05.PatchSenderStaged(ctx, senderNode.ConnectionAPIs(previousSenderID), previousSenderID, false); err != nil {
				slog.Warn("is05 PatchSenderStaged failed on disconnect (node may not implement a sender-side connection API)",
					"sender", previousSenderID, "error", err)
				s.publishLog(ctx, "warn",
					errcodes.Tag("OMP-4001", fmt.Sprintf("is05 PatchSenderStaged failed on disconnect (node may not implement a sender-side connection API): %v", err)),
					senderNode.ID)
			}
		}
	}

	s.deleteEdge(receiverID)
	s.forget(views, receiverID)
	s.publish("edge.removed", receiverID)
	return nil
}

// mayDisableSender: `master_enable` false stoppt den Sender wirklich (BCP-007-03 für MXL). Ein MXL-Sender bedient beliebig
// viele Leser, auch solche ohne Kante im Graphen (Multiviewer-Parameter, Aufzeichnung, Prüfaufträge), er bleibt deshalb an.
// Andere Sender nur abschalten, wenn kein weiterer Empfänger an ihnen hängt.
func (s *Service) mayDisableSender(views []registry.NodeView, senderID, leavingReceiverID string) bool {
	for _, v := range views {
		for _, sd := range v.Senders {
			if sd.ID == senderID && sd.Transport == transportMXL {
				return false
			}
		}
		for _, r := range v.Receivers {
			if edge, ok := s.lookupEdge(r.ID); ok && r.ID != leavingReceiverID && edge.FromSender == senderID {
				return false
			}
		}
	}
	return true
}

// buildEdgesMap fragt für jeden Receiver jeder erreichbaren Node den
// IS-05-Active-Endpoint ab — der teure N×M-Durchlauf, der früher bei
// jedem GET /api/v1/graph lief. Läuft jetzt nur noch beim initialen
// Cache-Aufbau und im periodischen Reconcile (s. reconcileOnce).
func (s *Service) buildEdgesMap(ctx context.Context, views []registry.NodeView) map[string]Edge {
	edges := map[string]Edge{}
	for _, v := range views {
		if v.APIBaseURL == "" {
			continue
		}
		for _, r := range v.Receivers {
			active, err := s.is05.GetActive(ctx, v.ConnectionAPIs(r.ID), r.ID)
			if err != nil {
				slog.Warn("is05 GetActive failed", "receiver", r.ID, "error", err)
				continue
			}
			if active.SenderID != nil && active.MasterEnable {
				edges[r.ID] = Edge{
					ID:         r.ID,
					FromSender: *active.SenderID,
					ToReceiver: r.ID,
					State:      edgeState(views, *active.SenderID),
				}
			}
		}
	}
	return edges
}

// buildNodes ordnet Devices/Senders/Receivers eines NodeView den
// Ein-/Ausgangs-Ports einer Kachel zu. Reine Funktion, kein I/O —
// unabhängig von buildEdges testbar.
// buildNodes überspringt IS-04-Node-Ressourcen ohne ein einziges Device
// (Nutzerfund 2026-08-20: die NMOS-Registry selbst — nmos-cpp — trägt
// sich, auch mit RUN_NODE=FALSE, zusätzlich zum reinen Registrierungs-
// dienst als eigene Node-Ressource in ihre eigene Datenbank ein, mit
// einer container-internen, vom Orchestrator-Prozess nicht erreichbaren
// Adresse und OHNE jedes Device — sie taucht sonst als klickbare,
// portlose Kachel in der Flow-Editor-Palette auf, deren Property-Tab
// zwangsläufig "Descriptor konnte nicht geladen werden: Error: 502"
// zeigt, weil dort schlicht kein omp-node-sdk-Descriptor existiert).
// Eine Node-Ressource ohne Device ist nach IS-04 grundsätzlich nutzlos
// für Routing UND Properties (Devices sind die einzigen Träger von
// Sendern/Empfängern) — der Filter ist damit ein generisches IS-04-
// Faktum, keine nmos-cpp-Sonderbehandlung (registry.Client selbst bleibt
// bewusst ungefiltert, s. dortige Moduldoku "kein Orchestrator-
// Sonderwissen" — diese Domänenentscheidung gehört hierher, in die
// OMP-eigene Graph-Schicht).
func buildNodes(views []registry.NodeView) []Node {
	nodes := make([]Node, 0, len(views))
	for _, v := range views {
		if len(v.Devices) == 0 {
			continue
		}
		n := Node{ID: v.ID, Label: v.Label, Inputs: []Port{}, Outputs: []Port{}, Health: health(v), InstanceID: v.InstanceID}
		for _, r := range v.Receivers {
			n.Inputs = append(n.Inputs, Port{ID: r.ID, Label: r.Label, Format: r.Format, Transport: r.Transport})
		}
		for _, sn := range v.Senders {
			n.Outputs = append(n.Outputs, Port{ID: sn.ID, Label: sn.Label, Format: sn.Format, Transport: sn.Transport, GroupHint: sn.GroupHint})
		}
		nodes = append(nodes, n)
	}
	return nodes
}

func health(v registry.NodeView) string {
	if v.Online {
		return "ok"
	}
	return "offline"
}

func findNodeByReceiver(views []registry.NodeView, receiverID string) (registry.NodeView, bool) {
	for _, v := range views {
		for _, r := range v.Receivers {
			if r.ID == receiverID {
				return v, true
			}
		}
	}
	return registry.NodeView{}, false
}

// findNodeByPort findet die Node, zu der ein Port (Sender- oder
// Receiver-ID) gehört — genutzt für die generische Loop-Erkennung, die
// beide Portarten gleich behandelt.
func findNodeByPort(views []registry.NodeView, portID string) (registry.NodeView, bool) {
	for _, v := range views {
		for _, r := range v.Receivers {
			if r.ID == portID {
				return v, true
			}
		}
		for _, sn := range v.Senders {
			if sn.ID == portID {
				return v, true
			}
		}
	}
	return registry.NodeView{}, false
}

// buildNodeSignalGraph bildet ab, welche Nodes über bestehende Kanten
// Signale an welche anderen Nodes weiterreichen (Sender-Node ->
// Receiver-Node). Reine Funktion auf bereits bekannten Views/Edges,
// unabhängig von buildEdges' IS-05-Aufrufen testbar.
func buildNodeSignalGraph(views []registry.NodeView, edges []Edge) map[string][]string {
	g := make(map[string][]string)
	for _, e := range edges {
		senderNode, ok := findNodeByPort(views, e.FromSender)
		if !ok {
			continue
		}
		receiverNode, ok := findNodeByPort(views, e.ToReceiver)
		if !ok {
			continue
		}
		g[senderNode.ID] = append(g[senderNode.ID], receiverNode.ID)
	}
	return g
}

// reachable prüft per Breitensuche, ob to von from aus über g erreichbar
// ist (inklusive from == to).
func reachable(g map[string][]string, from, to string) bool {
	if from == to {
		return true
	}
	visited := map[string]bool{from: true}
	queue := []string{from}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, next := range g[current] {
			if next == to {
				return true
			}
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}
	return false
}
