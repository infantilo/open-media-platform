package main

import (
	"context"
	"slices"
	"syscall"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/portstats"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/series"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/trends"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/why"
)

// shmUsedPercent: Belegung des gemeinsamen Speichers dieses Rechners; false, wenn nicht messbar.
func shmUsedPercent(path string) (float64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil || st.Blocks == 0 {
		return 0, false
	}
	return 100 * float64(st.Blocks-st.Bavail) / float64(st.Blocks), true
}

type seriesSources struct {
	store    *series.Store
	ports    *portstats.Tracker
	flows    *flowstate.Sampler
	nodes    *registry.Store
	launcher *launcher.Launcher
	hosts    *hosts.Store
	metrics  *hosts.Tracker
	shmPath  string
	onShm    func(percent float64)
	// trend bekommt jeden Wert zusätzlich für den Langzeitvergleich (Schlüssel: Beschriftung, die Neustarts übersteht).
	trend *trends.Collector
}

// sampleSeries schreibt alle 10 s die Messreihen fort.
func sampleSeries(ctx context.Context, s seriesSources) {
	prev := map[string]portstats.NodePort{}
	var prevAt time.Time
	t := time.NewTicker(series.Step)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now()
		add := func(subject, metric, label, unit string, v float64) {
			s.store.Add(subject, metric, label, unit, v, now)
			if s.trend != nil {
				s.trend.Observe("diag:"+label, label, "diag."+metric, v, now)
			}
		}
		labels := map[string]string{}
		flowNames := map[string]string{}
		for _, n := range s.nodes.List() {
			labels[n.ID] = n.Label
			for _, snd := range n.Senders {
				flowNames[snd.FlowID] = n.Label + " / " + snd.Label
			}
		}
		name := func(flow string) string {
			if n := flowNames[flow]; n != "" {
				return n
			}
			return flow[:min(8, len(flow))]
		}
		cur := map[string]portstats.NodePort{}
		for _, p := range s.ports.All() {
			k := p.Node + "/" + p.Dir + "/" + p.Flow
			cur[k] = p
			old, ok := prev[k]
			if !ok || p.Units < old.Units {
				continue
			}
			subject := "node:" + k
			dir := map[string]string{"in": "←", "out": "→"}[p.Dir]
			label := labels[p.Node] + " " + dir + " " + name(p.Flow)
			add(subject, "rate", label, "1/s", float64(p.Units-old.Units)/now.Sub(prevAt).Seconds())
			if c := p.Content; c != nil {
				add(subject, "dark_pct", label, "%", float64(c.DarkPct))
				add(subject, "still_s", label, "s", float64(c.SameForSec))
			}
			if a := p.Audio; a != nil && len(a.PeakDb) > 0 {
				add(subject, "peak_db", label, "dBFS", slices.Max(a.PeakDb))
				if a.Corr != nil {
					add(subject, "phase", label, "r", *a.Corr)
				}
			}
			lost := p.Missed + p.Rejected + p.Overrun
			was := old.Missed + old.Rejected + old.Overrun
			if lost >= was {
				add(subject, "lost", label, "", float64(lost-was))
			}
		}
		prev, prevAt = cur, now
		for _, w := range s.ports.AllWork() {
			add("node:"+w.Node+"/work/"+w.Name, "work_p99_ms", labels[w.Node]+" "+w.Name, "ms", w.WallP99)
		}
		_, flows := s.flows.Flows()
		for _, f := range flows {
			if f.Media.Rate != nil {
				add("flow:"+f.ID, "rate", name(f.ID), "1/s", f.Media.Rate.Effective)
			}
		}
		instanceNode := map[string]string{}
		for _, n := range s.nodes.List() {
			instanceNode[n.InstanceID] = n.ID
		}
		for _, i := range httpapi.InstancesWithMetrics(s.launcher, s.metrics) {
			// Erfahrungswerte je Node-Typ und Rechner für „passt das?“.
			if s.trend != nil && i.HostCPUPercent != nil {
				host := i.HostID
				if host == "" {
					host = "local"
				}
				s.trend.Observe(fitSubject(i.Type, host), i.Type, "diag.fit_cpu", *i.HostCPUPercent, now)
			}
			node := instanceNode[i.ID]
			if node == "" {
				continue
			}
			if i.CPUPercent != nil {
				add("node:"+node, "cpu", labels[node], "%", *i.CPUPercent)
			}
			if i.RSSBytes != nil {
				add("node:"+node, "ram", labels[node], "MiB", float64(*i.RSSBytes)/(1<<20))
			}
		}
		if list, err := s.hosts.ListHosts(); err == nil {
			for _, h := range list {
				m, ok := s.metrics.Get(h.ID)
				if !ok || now.Sub(m.ReceivedAt) > 30*time.Second {
					continue
				}
				add("host:"+h.ID, "cpu", h.Label, "%", m.CPUPercent)
				if m.MemTotalBytes > 0 {
					add("host:"+h.ID, "ram", h.Label, "%", 100*float64(m.MemUsedBytes)/float64(m.MemTotalBytes))
				}
			}
		}
		if lh := s.launcher.LocalHost(); lh != nil {
			add("host:local", "cpu", "Orchestrator", "%", lh.CPUPercent)
			add("host:local", "ram", "Orchestrator", "%", lh.MemPercent)
		}
		if pct, ok := shmUsedPercent(s.shmPath); ok {
			add("host:local", "shm", "Orchestrator", "%", pct)
			s.onShm(pct)
		}
		s.store.Prune(now)
	}
}

// portHints übersetzt die gemeldeten Bild-/Tonwerte in Hinweise für „Warum?“.
func portHints(ports []portstats.NodePort) []why.PortHint {
	var out []why.PortHint
	for _, p := range ports {
		h := why.PortHint{Node: p.Node, Dir: p.Dir}
		if c := p.Content; c != nil {
			h.Video, h.Still, h.Dark = true, c.SameForSec >= why.StillAfterSec, c.DarkPct >= why.DarkPct
		}
		if a := p.Audio; a != nil {
			h.Audio, h.Silent = true, a.SilentForSec >= why.SilentAfterSec
		}
		if h.Video || h.Audio {
			out = append(out, h)
		}
	}
	return out
}

func fitSubject(nodeType, host string) string { return "fit:" + nodeType + "@" + host }
