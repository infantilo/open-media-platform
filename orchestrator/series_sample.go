package main

import (
	"context"
	"syscall"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/portstats"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/series"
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
			s.store.Add(subject, "rate", label, "1/s", float64(p.Units-old.Units)/now.Sub(prevAt).Seconds(), now)
			lost := p.Missed + p.Rejected + p.Overrun
			was := old.Missed + old.Rejected + old.Overrun
			if lost >= was {
				s.store.Add(subject, "lost", label, "", float64(lost-was), now)
			}
		}
		prev, prevAt = cur, now
		for _, w := range s.ports.AllWork() {
			s.store.Add("node:"+w.Node+"/work/"+w.Name, "work_p99_ms", labels[w.Node]+" "+w.Name, "ms", w.WallP99, now)
		}
		_, flows := s.flows.Flows()
		for _, f := range flows {
			if f.Media.Rate != nil {
				s.store.Add("flow:"+f.ID, "rate", name(f.ID), "1/s", f.Media.Rate.Effective, now)
			}
		}
		instanceNode := map[string]string{}
		for _, n := range s.nodes.List() {
			instanceNode[n.InstanceID] = n.ID
		}
		for _, i := range httpapi.InstancesWithMetrics(s.launcher, s.metrics) {
			node := instanceNode[i.ID]
			if node == "" {
				continue
			}
			if i.CPUPercent != nil {
				s.store.Add("node:"+node, "cpu", labels[node], "%", *i.CPUPercent, now)
			}
			if i.RSSBytes != nil {
				s.store.Add("node:"+node, "ram", labels[node], "MiB", float64(*i.RSSBytes)/(1<<20), now)
			}
		}
		if list, err := s.hosts.ListHosts(); err == nil {
			for _, h := range list {
				m, ok := s.metrics.Get(h.ID)
				if !ok || now.Sub(m.ReceivedAt) > 30*time.Second {
					continue
				}
				s.store.Add("host:"+h.ID, "cpu", h.Label, "%", m.CPUPercent, now)
				if m.MemTotalBytes > 0 {
					s.store.Add("host:"+h.ID, "ram", h.Label, "%", 100*float64(m.MemUsedBytes)/float64(m.MemTotalBytes), now)
				}
			}
		}
		if lh := s.launcher.LocalHost(); lh != nil {
			s.store.Add("host:local", "cpu", "Orchestrator", "%", lh.CPUPercent, now)
			s.store.Add("host:local", "ram", "Orchestrator", "%", lh.MemPercent, now)
		}
		if pct, ok := shmUsedPercent(s.shmPath); ok {
			s.store.Add("host:local", "shm", "Orchestrator", "%", pct, now)
			s.onShm(pct)
		}
		s.store.Prune(now)
	}
}
