package graph

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/is05"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

// Remembered ist eine gemerkte Verbindung als Instanz + Portname auf beiden Seiten. Die IS-04-IDs taugen nicht:
// einzeln gestartete Nodes würfeln sie bei jedem Prozessstart neu.
type Remembered struct {
	ReceiverInstance, ReceiverPort string
	SenderInstance, SenderPort     string
}

type portKey struct{ instance, port string }

func (r Remembered) key() portKey { return portKey{r.ReceiverInstance, r.ReceiverPort} }

// Memory speichert die Verbindungen dauerhaft (nil = nichts merken).
type Memory interface {
	Remember(Remembered) error
	Forget(receiverInstance, receiverPort string) error
	List() ([]Remembered, error)
}

// receiverRef/senderRef: Instanz + Portname eines Ports ("" , false: extern oder unbekannt).
func receiverRef(views []registry.NodeView, id string) (string, string, bool) {
	for _, n := range views {
		for _, r := range n.Receivers {
			if r.ID == id && n.InstanceID != "" && r.Label != "" {
				return n.InstanceID, r.Label, true
			}
		}
	}
	return "", "", false
}

func senderRef(views []registry.NodeView, id string) (string, string, bool) {
	for _, n := range views {
		for _, snd := range n.Senders {
			if snd.ID == id && n.InstanceID != "" && snd.Label != "" {
				return n.InstanceID, snd.Label, true
			}
		}
	}
	return "", "", false
}

// SetMemory ist vor Run aufzurufen.
func (s *Service) SetMemory(m Memory) { s.memory = m }

// remember merkt sich die Verbindung, sofern beide Enden zu Instanzen gehören (nur diese stellt der Launcher wieder her).
func (s *Service) remember(views []registry.NodeView, senderID, receiverID string) {
	if s.memory == nil {
		return
	}
	ri, rp, ok1 := receiverRef(views, receiverID)
	si, sp, ok2 := senderRef(views, senderID)
	if !ok1 || !ok2 {
		return
	}
	r := Remembered{ReceiverInstance: ri, ReceiverPort: rp, SenderInstance: si, SenderPort: sp}
	s.mu.Lock()
	unchanged := s.remembered[r.key()] == r
	s.mu.Unlock()
	if unchanged {
		return
	}
	if err := s.memory.Remember(r); err != nil {
		slog.Warn("graph: remember connection failed", "instance", ri, "port", rp, "error", err)
		return
	}
	s.mu.Lock()
	s.remembered[r.key()] = r
	s.mu.Unlock()
}

func (s *Service) forget(views []registry.NodeView, receiverID string) {
	if s.memory == nil {
		return
	}
	instance, port, ok := receiverRef(views, receiverID)
	if !ok {
		return
	}
	s.mu.Lock()
	delete(s.remembered, portKey{instance, port})
	s.mu.Unlock()
	if err := s.memory.Forget(instance, port); err != nil {
		slog.Warn("graph: forget connection failed", "instance", instance, "port", port, "error", err)
	}
}

// Recall liefert die gemerkten Verbindungen, an denen eine der Instanzen beteiligt ist. Vor dem Wiederverbinden
// aufrufen: was danach geschaltet wird, überschreibt den gemerkten Stand.
func (s *Service) Recall(instanceIDs []string) []Remembered {
	if s.memory == nil || len(instanceIDs) == 0 {
		return nil
	}
	all, err := s.memory.List()
	if err != nil {
		slog.Warn("graph: recall connections failed", "error", err)
		return nil
	}
	want := map[string]bool{}
	for _, id := range instanceIDs {
		want[id] = true
	}
	var out []Remembered
	for _, r := range all {
		if want[r.ReceiverInstance] || want[r.SenderInstance] {
			out = append(out, r)
		}
	}
	return out
}

// restorePoll: Abstand der Versuche beim Wiederherstellen (Tests verkürzen ihn).
var restorePoll = 2 * time.Second

// resolve sucht zu Instanz + Portname die aktuelle Node und Port-ID. Gibt es mehrere Treffer (alte Anmeldung noch
// nicht abgelaufen), ist nichts eindeutig und es wird weiter gewartet.
func resolve(views []registry.NodeView, instance, port string, sender bool) (registry.NodeView, string, bool) {
	var node registry.NodeView
	var id string
	found := 0
	for _, n := range views {
		if n.InstanceID != instance {
			continue
		}
		if sender {
			for _, p := range n.Senders {
				if p.Label == port {
					node, id, found = n, p.ID, found+1
				}
			}
			continue
		}
		for _, p := range n.Receivers {
			if p.Label == port {
				node, id, found = n, p.ID, found+1
			}
		}
	}
	return node, id, found == 1
}

// Restore stellt die Verbindungen wieder her, sobald beide Enden angemeldet sind. override=true (Nodes wurden sicher
// frisch gestartet): der gemerkte Stand ersetzt auch eine inzwischen gesetzte Verbindung. override=false (Node lief
// vielleicht durch): nur ein unverbundener Empfänger wird verbunden, und nur wenn der Eintrag noch gilt. Liefert die
// Zahl der bis zum Ende von ctx nicht wiederhergestellten Verbindungen.
func (s *Service) Restore(ctx context.Context, wanted []Remembered, override bool) int {
	pending := wanted
	for len(pending) > 0 {
		var next []Remembered
		views := s.nodes.List()
		for _, r := range pending {
			receiver, receiverID, ok1 := resolve(views, r.ReceiverInstance, r.ReceiverPort, false)
			_, senderID, ok2 := resolve(views, r.SenderInstance, r.SenderPort, true)
			if !ok1 || !ok2 || receiver.APIBaseURL == "" {
				next = append(next, r)
				continue
			}
			if !override && !s.stillRemembered(r) {
				continue // inzwischen getrennt oder anders verbunden
			}
			active, err := s.is05.GetActive(ctx, receiver.ConnectionAPIs(receiverID), receiverID)
			if err != nil {
				next = append(next, r)
				continue
			}
			if connected := active.SenderID != nil && active.MasterEnable; connected && (*active.SenderID == senderID || !override) && !s.mxlFlowStale(ctx, views, active, senderID) {
				continue
			}
			if err := s.Connect(ctx, senderID, receiverID); err != nil {
				slog.Warn("graph: restore connection failed", "connection", r, "error", err)
				next = append(next, r)
				continue
			}
			slog.Info("graph: connection restored", "connection", r)
		}
		pending = next
		if len(pending) == 0 {
			break
		}
		select {
		case <-ctx.Done():
			return len(pending)
		case <-time.After(restorePoll):
		}
	}
	return 0
}

// mxlFlowStale: der Empfänger ist mit dem richtigen Sender verbunden, hält aber (aus seinem eigenen gespeicherten Stand)
// eine veraltete MXL-Flow-ID — der Sender hat nach einem Neustart einen neuen Fluss. Dann muss neu verbunden werden.
func (s *Service) mxlFlowStale(ctx context.Context, views []registry.NodeView, active is05.ActiveResource, senderID string) bool {
	if active.SenderID == nil || *active.SenderID != senderID {
		return false
	}
	mp, ok := s.is05.(mxlParamPatcher)
	if !ok {
		return false
	}
	sn, found := findNodeByPort(views, senderID)
	if !found {
		return false
	}
	want := mp.SenderMXLParams(ctx, sn.ConnectionAPIs(senderID), senderID)
	if want == nil {
		return false
	}
	have := ""
	if len(active.TransportParams) > 0 {
		have, _ = active.TransportParams[0]["mxl_flow_id"].(string)
	}
	return have != want[0]["mxl_flow_id"]
}

func (s *Service) stillRemembered(r Remembered) bool {
	all, err := s.memory.List()
	if err != nil {
		return false
	}
	for _, cur := range all {
		if cur == r {
			return true
		}
	}
	return false
}

// SQLMemory ist der Speicher in Postgres (Tabelle graph_connections).
type SQLMemory struct{ DB *sql.DB }

// Remember legt die Verbindung ab (je Empfänger-Port eine).
func (m SQLMemory) Remember(r Remembered) error {
	_, err := m.DB.Exec(`INSERT INTO graph_connections (receiver_instance, receiver_port, sender_instance, sender_port, updated_at)
		VALUES ($1,$2,$3,$4,now()) ON CONFLICT (receiver_instance, receiver_port) DO UPDATE SET sender_instance=$3, sender_port=$4, updated_at=now()`,
		r.ReceiverInstance, r.ReceiverPort, r.SenderInstance, r.SenderPort)
	return err
}

// Forget entfernt die Verbindung eines Empfänger-Ports.
func (m SQLMemory) Forget(receiverInstance, receiverPort string) error {
	_, err := m.DB.Exec(`DELETE FROM graph_connections WHERE receiver_instance = $1 AND receiver_port = $2`, receiverInstance, receiverPort)
	return err
}

// List liefert alle gemerkten Verbindungen.
func (m SQLMemory) List() ([]Remembered, error) {
	rows, err := m.DB.Query(`SELECT receiver_instance, receiver_port, sender_instance, sender_port FROM graph_connections`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Remembered
	for rows.Next() {
		var r Remembered
		if err := rows.Scan(&r.ReceiverInstance, &r.ReceiverPort, &r.SenderInstance, &r.SenderPort); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
