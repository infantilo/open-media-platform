// Package netflows bildet die Ansicht „Medienflüsse“ (Kapitel 115.11): je Verbindung Weg und Zustand, aus dem, was die
// Empfangsseite selbst misst. Wo nichts gemessen wird, heißt der Zustand „unmeasured“ — nie „ok“.
package netflows

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netstat"
)

// Zustände, aufsteigend nach Schwere.
const (
	Unmeasured = "unmeasured"
	OK         = "ok"
	Degraded   = "degraded"
	Bad        = "bad"
)

var rank = map[string]int{Unmeasured: 0, OK: 1, Degraded: 2, Bad: 3}

// Monitor ist der BCP-008-Gesamtstatus eines Nodes (leer = Node hat keinen Monitor).
type Monitor struct{ Status, Message string }

// Flow ist eine Verbindung oder ein redundanter Netzeingang.
type Flow struct {
	ID       string `json:"id"`
	From     string `json:"from"`
	FromPort string `json:"fromPort"`
	To       string `json:"to"`
	ToPort   string `json:"toPort"`
	FromNode string `json:"fromNodeId"`
	ToNode   string `json:"toNodeId"`
	FromHost string `json:"fromHost"`
	ToHost   string `json:"toHost"`
	Path     string `json:"path"` // mxl | rtp | srt | rist | other
	State    string `json:"state"`
	Message  string `json:"message"`
	// Redundancy: Zustand nach ST 2022-7 (nur Netzeingänge), sonst leer.
	Redundancy string `json:"redundancy,omitempty"`
	// Reader: Meldung des MXL-Lesers (nur Weg mxl, nur wenn er meldet).
	Reader *ReaderInfo `json:"reader,omitempty"`
	// Since: seit wann der Zustand gilt (Beobachtung des Orchestrators).
	Since time.Time `json:"since"`
}

// ReaderRef benennt eine MXL-Verbindung, deren Lesermeldung gesucht wird.
type ReaderRef struct{ ReceiverID, SenderNode, SenderID, ReceiverNode string }

// ReaderSample ist die Meldung des lesenden Prozesses: kleinste Reserve im letzten Zeitraum, Zähler seit Prozessbeginn.
type ReaderSample struct {
	ReserveMs     int64
	Late, Dropped uint64
}

// ReaderInfo: Reserve und Zuwachs der Zähler seit der vorigen Erhebung.
type ReaderInfo struct {
	ReserveMs int64  `json:"reserveMs"`
	Late      uint64 `json:"late"`
	Dropped   uint64 `json:"dropped"`
}

// applyReaders verrechnet die Lesermeldungen: verlorene Grains = gestört, zu spät = eingeschränkt. Die Zähler wirken
// nur durch ihren Zuwachs (alte Aussetzer bleiben nicht hängen). Es gilt der schlechtere Zustand von Monitor und Leser.
func applyReaders(flows []Flow, now, before map[string]ReaderSample) {
	for i := range flows {
		f := &flows[i]
		cur, ok := now[f.ID]
		if !ok || f.Path != "mxl" || f.Redundancy != "" {
			continue
		}
		info := ReaderInfo{ReserveMs: cur.ReserveMs}
		if prev, known := before[f.ID]; known {
			if cur.Late > prev.Late {
				info.Late = cur.Late - prev.Late
			}
			if cur.Dropped > prev.Dropped {
				info.Dropped = cur.Dropped - prev.Dropped
			}
		}
		state := OK
		if info.ReserveMs < 0 || info.Late > 0 {
			state = Degraded
		}
		if info.Dropped > 0 {
			state = Bad
		}
		if rank[state] > rank[f.State] {
			f.State = state
		}
		f.Reader = &info
	}
}

func sortFlows(out []Flow) {
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].State] != rank[out[j].State] {
			return rank[out[i].State] > rank[out[j].State]
		}
		if out[i].To != out[j].To {
			return out[i].To < out[j].To
		}
		return out[i].ID < out[j].ID
	})
}

// View ist die Antwort von GET /api/v1/net/flows.
type View struct {
	Flows  []Flow         `json:"flows"`
	Counts map[string]int `json:"counts"`
	// Unprotected: Netzeingänge mit zweitem Weg, die gerade nicht „Protected“ sind.
	Unprotected int       `json:"unprotected"`
	At          time.Time `json:"at"`
}

// PathOf leitet den Weg aus dem Transport-URN des Senders ab.
func PathOf(transport string) string {
	for _, p := range []string{"mxl", "srt", "rist", "rtp"} {
		if strings.Contains(transport, p) {
			return p
		}
	}
	return "other"
}

func stateOfMonitor(s string) string {
	switch s {
	case "Healthy":
		return OK
	case "PartiallyHealthy":
		return Degraded
	case "Unhealthy":
		return Bad
	}
	return Unmeasured
}

func stateOfRedundancy(s string) string {
	switch s {
	case "Protected":
		return OK
	case "Degraded", "SingleA", "SingleB":
		return Degraded
	case "Down":
		return Bad
	}
	return Unmeasured
}

// Build bildet die Liste. monitors: je Empfänger-Node; hosts: Node-ID → Hostname.
func Build(g graph.Graph, monitors map[string]Monitor, redundancy []netstat.Essence, hosts map[string]string) []Flow {
	type end struct {
		node graph.Node
		port graph.Port
	}
	senders, receivers := map[string]end{}, map[string]end{}
	labels := map[string]string{}
	for _, n := range g.Nodes {
		labels[n.ID] = n.Label
		for _, p := range n.Outputs {
			senders[p.ID] = end{n, p}
		}
		for _, p := range n.Inputs {
			receivers[p.ID] = end{n, p}
		}
	}
	out := []Flow{}
	for _, e := range g.Edges {
		from, okF := senders[e.FromSender]
		to, okT := receivers[e.ToReceiver]
		if !okF || !okT {
			continue
		}
		m := monitors[to.node.ID]
		f := Flow{ID: e.ToReceiver, From: from.node.Label, FromPort: from.port.Label, To: to.node.Label, ToPort: to.port.Label,
			FromNode: from.node.ID, ToNode: to.node.ID, FromHost: hosts[from.node.ID], ToHost: hosts[to.node.ID],
			Path: PathOf(from.port.Transport), State: stateOfMonitor(m.Status), Message: m.Message}
		out = append(out, f)
	}
	for _, r := range redundancy {
		// Abgemeldete Nodes: die letzte Messung lebt bis zu ihrem Verfall weiter, gilt aber nicht mehr.
		if _, present := labels[r.NodeID]; !present {
			continue
		}
		out = append(out, Flow{ID: r.NodeID + "/" + r.Essence, FromPort: r.Essence, To: labels[r.NodeID], ToPort: r.Essence, ToNode: r.NodeID,
			ToHost: hosts[r.NodeID], Path: "rtp", State: stateOfRedundancy(r.State), Redundancy: r.State})
	}
	sortFlows(out)
	return out
}

// Change ist ein Zustandswechsel einer Verbindung (für die Zeitleiste).
type Change struct {
	Flow     Flow
	Previous string
}

type seen struct {
	state string
	since time.Time
}

// Collector hält die letzte Sicht.
type Collector struct {
	Graph      func(context.Context) graph.Graph
	Monitors   func(context.Context, []string) map[string]Monitor
	Redundancy func() []netstat.Essence
	Hosts      func([]string) map[string]string
	OnChange   func(Change)
	// Readers: Lesermeldungen je Empfänger-Port (nil = keine Quelle).
	Readers func(context.Context, []ReaderRef) map[string]ReaderSample

	lastReaders map[string]ReaderSample // nur von Refresh benutzt

	mu    sync.Mutex
	view  View
	state map[string]seen
}

// Refresh liest alles neu.
func (c *Collector) Refresh(ctx context.Context, now time.Time) {
	g := c.Graph(ctx)
	receivers := map[string]string{}
	for _, n := range g.Nodes {
		for _, p := range n.Inputs {
			receivers[p.ID] = n.ID
		}
	}
	wanted := map[string]bool{}
	for _, e := range g.Edges {
		if id, ok := receivers[e.ToReceiver]; ok {
			wanted[id] = true
		}
	}
	var ids, all []string
	for id := range wanted {
		ids = append(ids, id)
	}
	for _, n := range g.Nodes {
		all = append(all, n.ID)
	}
	flows := Build(g, c.Monitors(ctx, ids), c.Redundancy(), c.Hosts(all))
	if c.Readers != nil {
		senderNode := map[string]string{}
		for _, n := range g.Nodes {
			for _, p := range n.Outputs {
				senderNode[p.ID] = n.ID
			}
		}
		paths := map[string]string{}
		for _, f := range flows {
			paths[f.ID] = f.Path
		}
		var refs []ReaderRef
		for _, e := range g.Edges {
			if paths[e.ToReceiver] == "mxl" {
				refs = append(refs, ReaderRef{ReceiverID: e.ToReceiver, SenderNode: senderNode[e.FromSender], SenderID: e.FromSender, ReceiverNode: receivers[e.ToReceiver]})
			}
		}
		samples := c.Readers(ctx, refs)
		applyReaders(flows, samples, c.lastReaders)
		c.lastReaders = samples
		sortFlows(flows)
	}
	c.apply(flows, now)
}

func (c *Collector) apply(flows []Flow, now time.Time) {
	var changes []Change
	c.mu.Lock()
	next := map[string]seen{}
	v := View{Flows: flows, Counts: map[string]int{OK: 0, Degraded: 0, Bad: 0, Unmeasured: 0}, At: now}
	for i := range flows {
		f := &flows[i]
		prev, known := c.state[f.ID]
		cur := seen{f.State, now}
		if known && prev.state == f.State {
			cur.since = prev.since
		}
		f.Since = cur.since
		next[f.ID] = cur
		// Nur echte Wechsel zwischen gemessenen Zuständen oder hin zu Störungen.
		if known && prev.state != f.State {
			changes = append(changes, Change{*f, prev.state})
		}
		v.Counts[f.State]++
		if f.Redundancy != "" && f.Redundancy != "Protected" {
			v.Unprotected++
		}
	}
	c.state, c.view = next, v
	c.mu.Unlock()
	if c.OnChange != nil {
		for _, ch := range changes {
			c.OnChange(ch)
		}
	}
}

// Snapshot liefert die letzte Sicht.
func (c *Collector) Snapshot() View {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.view
	if v.Flows == nil {
		v.Flows, v.Counts = []Flow{}, map[string]int{OK: 0, Degraded: 0, Bad: 0, Unmeasured: 0}
	}
	return v
}

// Run frischt bis zum Abbruch auf.
func (c *Collector) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			c.Refresh(ctx, now)
		}
	}
}
