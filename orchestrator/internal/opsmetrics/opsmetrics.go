// Package opsmetrics sammelt Kennzahlen der Steuerung (Kap. 151) und schreibt sie im Prometheus-Textformat (ohne
// Client-Bibliothek, wie internal/httpapi/metrics.go). Merkmale sind nur feste Wörter, nie Workflow- oder Hostnamen.
package opsmetrics

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"sync"
	"time"
)

type series struct{ name, labels string }

var (
	mu         sync.Mutex
	counters   = map[series]float64{}
	collectors []func(Writer)
)

// help: Beschreibung und Art je Name. Was hier fehlt, wird als Zähler ohne Beschreibung geschrieben.
var help = map[string][2]string{
	"omp_operations_total":                 {"counter", "Finished control operations by operation and result since process start."},
	"omp_operation_duration_seconds_total": {"counter", "Summed duration of finished control operations."},
	"omp_alerts_total":                     {"counter", "External alert deliveries by result."},
	"omp_cluster_member_lost_total":        {"counter", "Times a cluster member stopped responding (counted on the leader)."},
	"omp_bus_disconnects_total":            {"counter", "Times the message bus connection was found lost."},
	"omp_db_probe_failures_total":          {"counter", "Failed database probes."},
}

// Add erhöht den Zähler name mit den fertigen Merkmalen labels (z. B. `result="sent"`, leer erlaubt).
func Add(name, labels string, v float64) {
	mu.Lock()
	defer mu.Unlock()
	counters[series{name, labels}] += v
}

// Operation zählt einen abgeschlossenen Vorgang (start, stop, migrate, failover, recover) samt Dauer.
func Operation(op, result string, began time.Time) {
	labels := fmt.Sprintf("operation=%q,result=%q", op, result)
	Add("omp_operations_total", labels, 1)
	Add("omp_operation_duration_seconds_total", labels, time.Since(began).Seconds())
}

// Writer schreibt Momentwerte eines Sammlers.
type Writer struct{ w io.Writer }

func (w Writer) head(name, text, typ string) {
	fmt.Fprintf(w.w, "# HELP %s %s\n# TYPE %s %s\n", name, text, name, typ)
}

func (w Writer) sample(name, labels string, v float64) {
	if labels != "" {
		labels = "{" + labels + "}"
	}
	fmt.Fprintf(w.w, "%s%s %s\n", name, labels, strconv.FormatFloat(v, 'f', -1, 64))
}

// Value schreibt eine einzelne Kennzahl (typ "gauge" oder "counter").
func (w Writer) Value(name, text, typ string, v float64) {
	w.head(name, text, typ)
	w.sample(name, "", v)
}

// Labeled schreibt eine Kennzahl mit mehreren Ausprägungen eines Merkmals.
func (w Writer) Labeled(name, text, typ, label string, values map[string]float64) {
	w.head(name, text, typ)
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		w.sample(name, fmt.Sprintf("%s=%q", label, k), values[k])
	}
}

// Collect meldet einen Sammler an, der bei jedem Abruf läuft.
func Collect(f func(Writer)) {
	mu.Lock()
	defer mu.Unlock()
	collectors = append(collectors, f)
}

// Write schreibt Zähler und Sammler.
func Write(out io.Writer) {
	mu.Lock()
	keys := make([]series, 0, len(counters))
	values := make(map[series]float64, len(counters))
	for k, v := range counters {
		keys, values[k] = append(keys, k), v
	}
	cs := slices.Clone(collectors)
	mu.Unlock()
	slices.SortFunc(keys, func(a, b series) int {
		if a.name != b.name {
			if a.name < b.name {
				return -1
			}
			return 1
		}
		if a.labels < b.labels {
			return -1
		}
		return 1
	})
	w, last := Writer{out}, ""
	for _, k := range keys {
		if k.name != last {
			h, ok := help[k.name]
			if !ok {
				h = [2]string{"counter", k.name}
			}
			w.head(k.name, h[1], h[0])
			last = k.name
		}
		w.sample(k.name, k.labels, values[k])
	}
	for _, f := range cs {
		f(w)
	}
}
