package main

// Kapitel 115.11: Sicht „Medienflüsse“ aus Graph, BCP-008-Status der Empfänger und ST-2022-7-Messung.

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netflows"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

// nodeHostNames: Node-ID → Hostname über die Instanz-Kennung ("local" = Rechner des Orchestrators).
func nodeHostNames(nodes *registry.Store, instances *launcher.Launcher, hostStore *hosts.Store) func([]string) map[string]string {
	return func(ids []string) map[string]string {
		names := map[string]string{"": "local"}
		if all, err := hostStore.ListHosts(); err == nil {
			for _, h := range all {
				names[h.ID] = h.Label
			}
		}
		byInstance := map[string]string{}
		for _, in := range instances.List() {
			byInstance[in.ID] = in.HostID
		}
		out := map[string]string{}
		for _, id := range ids {
			if n, ok := nodes.Get(id); ok {
				if host, known := byInstance[n.InstanceID]; known {
					out[id] = names[host]
				}
			}
		}
		return out
	}
}

// monitorReader liest `monitor.overallStatus` je Node (höchstens 8 Abfragen zugleich, 2 s je Abfrage).
func monitorReader(nodes *registry.Store, client *http.Client) func(context.Context, []string) map[string]netflows.Monitor {
	get := func(ctx context.Context, url string) string {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return ""
		}
		resp, err := client.Do(req)
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		var body struct {
			Value any `json:"value"`
		}
		if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&body) != nil {
			return ""
		}
		s, _ := body.Value.(string)
		return s
	}
	return func(ctx context.Context, ids []string) map[string]netflows.Monitor {
		out := map[string]netflows.Monitor{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		slots := make(chan struct{}, 8)
		for _, id := range ids {
			n, ok := nodes.Get(id)
			if !ok || n.APIBaseURL == "" {
				continue
			}
			wg.Add(1)
			slots <- struct{}{}
			go func() {
				defer func() { <-slots; wg.Done() }()
				m := netflows.Monitor{Status: get(ctx, n.APIBaseURL+"/params/monitor.overallStatus")}
				if m.Status == "PartiallyHealthy" || m.Status == "Unhealthy" {
					m.Message = get(ctx, n.APIBaseURL+"/params/monitor.overallStatusMessage")
				}
				mu.Lock()
				out[id] = m
				mu.Unlock()
			}()
		}
		wg.Wait()
		return out
	}
}
