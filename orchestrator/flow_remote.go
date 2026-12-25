package main

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxldomains"
)

// remoteProbeMaxAge: ältere Antworten gelten nicht mehr — die Leitung ist dann „nicht gemessen“.
const remoteProbeMaxAge = 10 * time.Second

// remoteProbes holt die Schreibstände der Flows von den Hosts, auf denen Instanzen laufen. Jeder Host wird für sich
// abgefragt: ein hängender Host hält weder die anderen noch die Abtastung auf.
type remoteProbes struct {
	mu    sync.Mutex
	got   map[string][]flowstate.Probe // Host → letzte Antwort
	at    map[string]time.Time
	busy  map[string]bool
	since time.Duration
}

func (r *remoteProbes) snapshot() []flowstate.Probe {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []flowstate.Probe
	for host, list := range r.got {
		if time.Since(r.at[host]) <= remoteProbeMaxAge {
			out = append(out, list...)
		}
	}
	return out
}

func (r *remoteProbes) run(ctx context.Context, instances *launcher.Launcher, domains *mxldomains.Store) {
	r.got, r.at, r.busy = map[string][]flowstate.Probe{}, map[string]time.Time{}, map[string]bool{}
	t := time.NewTicker(flowstate.Interval)
	defer t.Stop()
	for {
		var hosts []string
		for _, i := range instances.List() {
			if i.HostID != "" && !slices.Contains(hosts, i.HostID) {
				hosts = append(hosts, i.HostID)
			}
		}
		for _, host := range hosts {
			r.mu.Lock()
			skip := r.busy[host]
			r.busy[host] = true
			r.mu.Unlock()
			if skip {
				continue
			}
			go r.fetch(host, instances, domains)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (r *remoteProbes) fetch(host string, instances *launcher.Launcher, domains *mxldomains.Store) {
	list, err := domains.List()
	var all []flowstate.Probe
	for _, d := range list {
		name := d.Name
		if d.Default {
			name = ""
		}
		var raw json.RawMessage
		if raw, err = instances.MXLHeadsOnHost(host, name); err != nil {
			break
		}
		var probes []flowstate.Probe
		if err = json.Unmarshal(raw, &probes); err != nil {
			break
		}
		for i := range probes {
			probes[i].Domain = d.Name + "@" + host
		}
		all = append(all, probes...)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.busy[host] = false
	if err == nil {
		r.got[host], r.at[host] = all, time.Now()
	}
}
