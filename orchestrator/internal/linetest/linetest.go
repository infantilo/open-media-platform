// Package linetest ist die Leitungsprobe vor der Sendung: eine Prüfquelle wird in freie Eingänge eingespeist, am Messpunkt
// werden Ankunft, Laufzeit und Bild-Ton-Versatz gemessen, danach wird alles wieder abgebaut. Sie läuft nie, solange ein
// beteiligter Node auf Sendung ist.
package linetest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
)

var (
	ErrOnAir    = errors.New("linetest: ein beteiligter Node ist auf Sendung (oder der Tally-Stand ist noch unbekannt)")
	ErrOccupied = errors.New("linetest: der gewählte Eingang ist belegt oder passt nicht")
	ErrPath     = errors.New("linetest: vom Eingang führt kein Weg zum Messpunkt")
)

const (
	sourceType = "omp-source"
	scopeType  = "omp-scope"
)

type Platform interface {
	StartType(nodeType, nearInstance, label string) (string, error)
	Graph(ctx context.Context) graph.Graph
	Connect(ctx context.Context, senderID, receiverID string) error
}

// Control bedient die Nodes (mit den Rechten des Auslösers).
type Control interface {
	Set(ctx context.Context, nodeID, param string, value any) error
	Get(ctx context.Context, nodeID, param string) (any, error)
	Invoke(ctx context.Context, nodeID, method string, args map[string]any) error
}

type Request struct {
	// Entry: Node, dessen freie Video- und Audio-Eingänge gespeist werden; Exit: Node, an dessen Ausgängen gemessen wird.
	Entry string `json:"entry"`
	Exit  string `json:"exit"`
}

type Report struct {
	Entry     string    `json:"entry"`
	Exit      string    `json:"exit"`
	At        time.Time `json:"at"`
	Arrived   bool      `json:"arrived"`
	State     string    `json:"state"`
	OffsetMs  *float64  `json:"avOffsetMs,omitempty"`
	LatencyMs *float64  `json:"latencyMs,omitempty"`
	Samples   int       `json:"samples,omitempty"`
}

type Tester struct {
	Platform Platform
	// OnAir: true, wenn einer der Nodes auf Sendung ist oder das noch niemand weiß.
	OnAir func(nodeIDs []string) bool
	// Adopt meldet eine Hilfsinstanz zum Aufräumen an.
	Adopt func(ctx context.Context, instanceID string) error
	// Release beendet die Hilfsinstanz und vergisst den Eintrag.
	Release func(ctx context.Context, instanceID string) error
	// Pause wartet (im Test leer).
	Pause func(ctx context.Context, d time.Duration) error
}

func kind(format string) string { return format[strings.LastIndex(format, ":")+1:] }

func port(ports []graph.Port, k string) (graph.Port, bool) {
	for _, p := range ports {
		if kind(p.Format) == k {
			return p, true
		}
	}
	return graph.Port{}, false
}

// involved: alles, was das Prüfsignal erreichen kann, und alles, was in den Messpunkt führt. reaches sagt, ob Entry → Exit.
func involved(g graph.Graph, entry, exit string) (ids []string, reaches bool) {
	owner := map[string]string{}
	for _, n := range g.Nodes {
		for _, p := range append(append([]graph.Port{}, n.Inputs...), n.Outputs...) {
			owner[p.ID] = n.ID
		}
	}
	walk := func(start string, down bool) map[string]bool {
		seen := map[string]bool{start: true}
		for todo := []string{start}; len(todo) > 0; todo = todo[1:] {
			for _, e := range g.Edges {
				a, b := owner[e.FromSender], owner[e.ToReceiver]
				if !down {
					a, b = b, a
				}
				if a == todo[0] && b != "" && !seen[b] {
					seen[b] = true
					todo = append(todo, b)
				}
			}
		}
		return seen
	}
	down, up := walk(entry, true), walk(exit, false)
	reaches = down[exit]
	for id := range up {
		down[id] = true
	}
	for id := range down {
		ids = append(ids, id)
	}
	return ids, reaches
}

// Run führt die Probe aus (rund 30 s) und baut alles wieder ab, auch bei Fehlern und Abbruch.
func (t *Tester) Run(ctx context.Context, req Request, ctl Control) (Report, error) {
	g := t.Platform.Graph(ctx)
	nodes := map[string]graph.Node{}
	for _, n := range g.Nodes {
		nodes[n.ID] = n
	}
	entry, exit := nodes[req.Entry], nodes[req.Exit]
	rep := Report{Entry: entry.Label, Exit: exit.Label, At: time.Now().UTC()}
	inV, okV := port(entry.Inputs, "video")
	inA, okA := port(entry.Inputs, "audio")
	outV, okOV := port(exit.Outputs, "video")
	outA, okOA := port(exit.Outputs, "audio")
	if !okV || !okA || !okOV || !okOA {
		return rep, ErrOccupied
	}
	for _, e := range g.Edges {
		if e.ToReceiver == inV.ID || e.ToReceiver == inA.ID {
			return rep, ErrOccupied
		}
	}
	ids, reaches := involved(g, req.Entry, req.Exit)
	if !reaches {
		return rep, ErrPath
	}
	if t.OnAir(ids) {
		return rep, ErrOnAir
	}

	var started []string
	defer func() {
		// Auch nach Abbruch durch den Aufrufer abbauen.
		done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		for _, id := range started {
			if err := t.Release(done, id); err != nil {
				slog.Warn("line test cleanup failed, expires by itself", "instance", id, "error", err)
			}
		}
	}()
	start := func(nodeType, near, label string) (graph.Node, error) {
		id, err := t.Platform.StartType(nodeType, near, label)
		if err != nil {
			return graph.Node{}, fmt.Errorf("linetest: %s starten: %w", nodeType, err)
		}
		started = append(started, id)
		if err := t.Adopt(ctx, id); err != nil {
			return graph.Node{}, err
		}
		for range 45 {
			for _, n := range t.Platform.Graph(ctx).Nodes {
				if n.InstanceID == id && len(n.Inputs)+len(n.Outputs) > 0 {
					return n, nil
				}
			}
			if err := t.Pause(ctx, time.Second); err != nil {
				return graph.Node{}, err
			}
		}
		return graph.Node{}, fmt.Errorf("linetest: %s meldet sich nicht", nodeType)
	}
	source, err := start(sourceType, entry.InstanceID, "Leitungsprobe Quelle")
	if err != nil {
		return rep, err
	}
	scope, err := start(scopeType, exit.InstanceID, "Leitungsprobe Messung")
	if err != nil {
		return rep, err
	}
	sv, ok1 := port(source.Outputs, "video")
	sa, ok2 := port(source.Outputs, "audio")
	mv, ok3 := port(scope.Inputs, "video")
	ma, ok4 := port(scope.Inputs, "audio")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return rep, errors.New("linetest: Prüfquelle oder Messgerät ohne passende Anschlüsse")
	}
	for _, p := range []string{"testSignalAvMarker", "testSignalTimestamp"} {
		if err := ctl.Set(ctx, source.ID, p, true); err != nil {
			return rep, err
		}
	}
	// Noch einmal unmittelbar vor dem Einspeisen: inzwischen kann jemand auf Sendung gegangen sein.
	if t.OnAir(ids) {
		return rep, ErrOnAir
	}
	for _, c := range [][2]string{{sv.ID, inV.ID}, {sa.ID, inA.ID}, {outV.ID, mv.ID}, {outA.ID, ma.ID}} {
		if err := t.Platform.Connect(ctx, c[0], c[1]); err != nil {
			return rep, fmt.Errorf("linetest: verbinden: %w", err)
		}
	}
	wait := func(d time.Duration) error {
		for ; d > 0; d -= time.Second {
			if err := t.Pause(ctx, time.Second); err != nil {
				return err
			}
			if t.OnAir(ids) {
				return ErrOnAir
			}
		}
		return nil
	}
	if err := wait(5 * time.Second); err != nil {
		return rep, err
	}
	if err := ctl.Invoke(ctx, scope.ID, "avMarker.measure", map[string]any{"seconds": 10}); err != nil {
		return rep, err
	}
	for range 30 {
		if err := wait(time.Second); err != nil {
			return rep, err
		}
		state, err := ctl.Get(ctx, scope.ID, "avMarkerState")
		if err != nil {
			return rep, err
		}
		rep.State, _ = state.(string)
		if rep.State != "läuft" && rep.State != "" {
			break
		}
	}
	number := func(param string) *float64 {
		v, err := ctl.Get(ctx, scope.ID, param)
		if f, ok := v.(float64); ok && err == nil {
			return &f
		}
		return nil
	}
	rep.Arrived = rep.State == "gemessen"
	rep.OffsetMs, rep.LatencyMs = number("avMarkerOffsetMs"), number("testSignalLatencyMs")
	if n := number("avMarkerSamples"); n != nil {
		rep.Samples = int(*n)
	}
	return rep, nil
}
