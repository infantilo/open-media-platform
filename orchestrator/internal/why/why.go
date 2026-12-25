// Package why beantwortet „Warum fließt hier nichts?“: vom betroffenen Node rückwärts bis zur ersten Stelle, an der
// etwas hineingeht, aber nicht herauskommt. Reine Funktion über die Fakten, die der Orchestrator ohnehin hat.
package why

import (
	"slices"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
)

const (
	Confirmed = "confirmed"
	Probable  = "probable"
	Unknown   = "unknown"

	// changeWindow: Änderungen aus dieser Zeit vor Beginn der Störung werden genannt (nie als Ursache).
	changeWindow = 10 * time.Minute
	maxChanges   = 5
	// ShmFull: ab dieser Belegung des gemeinsamen Speichers gilt er als voll (Prozent).
	ShmFull = 90
)

// Change ist ein Eintrag der Zeitleiste; Subject ist eine Node-, Leitungs- oder Instanz-ID.
type Change struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Subject string    `json:"subject,omitempty"`
	Actor   string    `json:"actor,omitempty"`
}

// Facts sind alle Angaben, aus denen die Antwort entsteht.
type Facts struct {
	Nodes   []graph.Node
	Edges   []graph.Edge
	Changes []Change
	Now     time.Time
	// ShmPercent: Belegung des gemeinsamen Speichers (0 = nicht gemessen).
	ShmPercent float64
}

type Step struct {
	Text string `json:"text"`
	// Node: Kachel, an der der Handgriff passiert (leer = ohne Bezug).
	Node string `json:"node,omitempty"`
}

type Station struct {
	NodeID string `json:"nodeId"`
	Label  string `json:"label"`
	// In: Zustand der Leitung in diese Station (leer = Anfang der Kette).
	In string `json:"in,omitempty"`
}

type Result struct {
	Rule       string    `json:"rule"`
	Severity   string    `json:"severity"` // ok | warn | error
	Confidence string    `json:"confidence"`
	Headline   string    `json:"headline"`
	Cause      string    `json:"cause"`
	Root       string    `json:"root,omitempty"`
	Since      time.Time `json:"since,omitzero"`
	Evidence   []string  `json:"evidence,omitempty"`
	Steps      []Step    `json:"steps,omitempty"`
	Chain      []Station `json:"chain,omitempty"`
	Changes    []Change  `json:"changes,omitempty"`
	// Hints: Bild-/Tonhinweise entlang der Kette (ändern weder Regel noch Schwere).
	Hints []string `json:"hints,omitempty"`
}

// bad: die Leitung liefert nicht, was sie soll.
func bad(m *flowstate.Media) bool {
	if m == nil {
		return false
	}
	switch m.State {
	case flowstate.Stalled, flowstate.NoWriter, flowstate.Waiting, flowstate.Rejected, flowstate.Degraded:
		return true
	}
	return m.Losing
}

type index struct {
	nodes map[string]graph.Node
	owner map[string]string // Port → Node
	into  map[string][]graph.Edge
}

func build(f Facts) index {
	ix := index{nodes: map[string]graph.Node{}, owner: map[string]string{}, into: map[string][]graph.Edge{}}
	for _, n := range f.Nodes {
		ix.nodes[n.ID] = n
		for _, p := range slices.Concat(n.Inputs, n.Outputs) {
			ix.owner[p.ID] = n.ID
		}
	}
	for _, e := range f.Edges {
		to := ix.owner[e.ToReceiver]
		ix.into[to] = append(ix.into[to], e)
	}
	for _, list := range ix.into {
		slices.SortFunc(list, func(a, b graph.Edge) int {
			if a.ID < b.ID {
				return -1
			}
			return 1
		})
	}
	return ix
}

// finding ist das Ergebnis der Suche, noch ohne Text.
type finding struct {
	rule, severity, confidence string
	node                       graph.Node
	source                     graph.Node // Gegenstelle der Leitung, falls wichtig
	media                      *flowstate.Media
	detail                     string // Meldung des Nodes
}

// Explain sucht vom Node target aus rückwärts.
func Explain(f Facts, target, lang string) Result {
	ix := build(f)
	start, ok := ix.nodes[target]
	if !ok {
		return render(finding{rule: "node-gone", severity: "error", confidence: Probable, node: graph.Node{ID: target, Label: target}}, lang)
	}
	chain := []Station{{NodeID: start.ID, Label: start.Label}}
	found := walk(ix, start, map[string]bool{}, &chain)
	// Voller Speicher erklärt jede Störung am Medienweg: keine neuen Bilder mehr, egal wo.
	if f.ShmPercent >= ShmFull && found.severity != "ok" && found.rule != "not-connected" {
		found.rule, found.severity, found.confidence = "shm-full", "error", Probable
	}
	r := render(found, lang)
	r.Root = found.node.ID
	if found.media != nil {
		r.Since = found.media.Since
	}
	slices.Reverse(chain)
	r.Chain = chain
	if r.Rule != "healthy" {
		r.Changes = changes(f, chain, r.Since)
	}
	return r
}

// walk: chain läuft vom Ziel zur Quelle und wird erst am Ende umgedreht.
func walk(ix index, n graph.Node, seen map[string]bool, chain *[]Station) finding {
	seen[n.ID] = true
	if n.Health != "" && n.Health != "ok" {
		return finding{rule: "node-unhealthy", severity: "error", confidence: Confirmed, node: n}
	}
	// Ein eigenes Problem am Eingang erklärt den Zustand unmittelbar.
	for _, p := range n.Problems {
		if p.Port != "" {
			for _, e := range ix.into[n.ID] {
				if e.ToReceiver == p.Port {
					return finding{rule: "format-rejected", severity: "error", confidence: Confirmed, node: n, source: ix.nodes[ix.owner[e.FromSender]], media: e.Media, detail: p.Message}
				}
			}
		}
	}
	for _, e := range ix.into[n.ID] {
		if !bad(e.Media) {
			continue
		}
		src, ok := ix.nodes[ix.owner[e.FromSender]]
		if !ok {
			return finding{rule: "source-gone", severity: "error", confidence: Confirmed, node: n, media: e.Media}
		}
		(*chain)[len(*chain)-1].In = e.Media.State
		// Nur der Empfänger verliert, die Leitung selbst läuft: die Stelle ist hier.
		if e.Media.State == flowstate.Flowing {
			return finding{rule: "loss-in-node", severity: "warn", confidence: Probable, node: n, source: src, media: e.Media}
		}
		if seen[src.ID] {
			return finding{rule: "loop", severity: "error", confidence: Unknown, node: n, source: src, media: e.Media}
		}
		*chain = append(*chain, Station{NodeID: src.ID, Label: src.Label})
		up := walk(ix, src, seen, chain)
		if up.rule != "healthy" && up.rule != "unmeasured" && up.rule != "not-connected" {
			return up
		}
		// Oberhalb ist alles in Ordnung: der Fehler entsteht in der Quelle dieser Leitung.
		rule := map[string]string{flowstate.Stalled: "source-stalled", flowstate.NoWriter: "no-writer", flowstate.Waiting: "never-started", flowstate.Degraded: "source-slow", flowstate.Rejected: "format-rejected"}[e.Media.State]
		severity := "error"
		if e.Media.State == flowstate.Degraded {
			severity = "warn"
		}
		return finding{rule: rule, severity: severity, confidence: Confirmed, node: src, source: n, media: e.Media, detail: problemText(src)}
	}
	if len(n.Problems) > 0 {
		return finding{rule: "node-problem", severity: "warn", confidence: Confirmed, node: n, detail: problemText(n)}
	}
	edges := ix.into[n.ID]
	if len(edges) == 0 {
		if len(n.Inputs) > 0 {
			return finding{rule: "not-connected", severity: "warn", confidence: Confirmed, node: n}
		}
		return finding{rule: "healthy", severity: "ok", confidence: Probable, node: n}
	}
	idle, unmeasured := false, 0
	for _, e := range edges {
		switch {
		case e.Media == nil || e.Media.State == flowstate.Unmeasured:
			unmeasured++
		case e.Media.State == flowstate.Idle:
			idle = true
		}
	}
	switch {
	case unmeasured == len(edges):
		return finding{rule: "unmeasured", severity: "warn", confidence: Unknown, node: n}
	case idle:
		return finding{rule: "idle-no-reader", severity: "ok", confidence: Confirmed, node: n}
	}
	return finding{rule: "healthy", severity: "ok", confidence: Confirmed, node: n}
}

func problemText(n graph.Node) string {
	if len(n.Problems) == 0 {
		return ""
	}
	return n.Problems[0].Message
}

func changes(f Facts, chain []Station, since time.Time) []Change {
	if since.IsZero() {
		since = f.Now
	}
	ids := map[string]bool{}
	for _, s := range chain {
		ids[s.NodeID] = true
	}
	for _, n := range f.Nodes {
		if !ids[n.ID] {
			continue
		}
		if n.InstanceID != "" {
			ids[n.InstanceID] = true
		}
		for _, p := range n.Inputs {
			ids[p.ID] = true // Leitungs-ID = Empfänger-ID
		}
	}
	var out []Change
	for _, c := range f.Changes {
		// Gemessene Zustandswechsel sind Folgen, keine Änderungen.
		if c.Kind != "flow.state" && ids[c.Subject] && !c.At.After(since.Add(time.Second*5)) && since.Sub(c.At) <= changeWindow {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Change) int { return b.At.Compare(a.At) })
	return out[:min(len(out), maxChanges)]
}
