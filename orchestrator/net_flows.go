package main

// Kapitel 115.11: Sicht „Medienflüsse“ aus Graph, BCP-008-Status der Empfänger und ST-2022-7-Messung.

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxldomains"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxlflows"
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

// mxlReaders sucht je MXL-Verbindung die Meldung des lesenden Prozesses: Flow-ID = IS-04 flow_id des Senders, Leser =
// Instanz des Empfängers auf demselben Host (ältere Nodes ohne Instanz-Angabe: deren PID). Ohne Zuordnung (fremder
// Node, Leser meldet nicht) bleibt die Verbindung ohne Messung.
func mxlReaders(nodes *registry.Store, instances *launcher.Launcher, domains *mxldomains.Store) func(context.Context, []netflows.ReaderRef) map[string]netflows.ReaderSample {
	return func(_ context.Context, refs []netflows.ReaderRef) map[string]netflows.ReaderSample {
		byInstance := map[string]launcher.Instance{}
		for _, in := range instances.List() {
			byInstance[in.ID] = in
		}
		type want struct {
			receiver, flow, instance string
			pid                      int
		}
		wanted := map[string][]want{} // je Host
		for _, r := range refs {
			from, ok1 := nodes.Get(r.SenderNode)
			to, ok2 := nodes.Get(r.ReceiverNode)
			if !ok1 || !ok2 {
				continue
			}
			in, ok := byInstance[to.InstanceID]
			if !ok {
				continue
			}
			for _, s := range from.Senders {
				if s.ID == r.SenderID && s.FlowID != "" {
					wanted[in.HostID] = append(wanted[in.HostID], want{r.ReceiverID, s.FlowID, in.ID, in.PID})
				}
			}
		}
		out := map[string]netflows.ReaderSample{}
		if len(wanted) == 0 {
			return out
		}
		list, err := domains.List()
		if err != nil {
			slog.Warn("net flows: list mxl domains failed", "error", err)
			return out
		}
		for host, w := range wanted {
			found := map[string][]mxlflows.Reader{} // je Flow
			for _, d := range list {
				var flows []mxlflows.Flow
				if host == "" {
					flows, err = mxlflows.Scan(d.Path, mxlflows.Options{})
				} else {
					flows, err = remoteMXLFlows(instances, host, d)
				}
				if err != nil {
					slog.Debug("net flows: mxl scan failed", "host", host, "domain", d.Name, "error", err)
					continue
				}
				for _, f := range flows {
					found[f.ID] = append(found[f.ID], f.Readers...)
				}
			}
			for _, x := range w {
				if s, ok := readerSample(found[x.flow], x.instance, x.pid); ok {
					out[x.receiver] = s
				}
			}
		}
		return out
	}
}

func remoteMXLFlows(instances *launcher.Launcher, host string, d mxldomains.Domain) ([]mxlflows.Flow, error) {
	name := d.Name
	if d.Default {
		name = ""
	}
	raw, err := instances.MXLFlowsOnHost(host, name)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Flows []mxlflows.Flow `json:"flows"`
	}
	err = json.Unmarshal(raw, &resp)
	return resp.Flows, err
}

// readerSample fasst die Leser einer Instanz zusammen: kleinste Reserve, Summe der Zähler.
func readerSample(readers []mxlflows.Reader, instance string, pid int) (s netflows.ReaderSample, ok bool) {
	for _, r := range readers {
		if r.Instance != "" && r.Instance != instance || r.Instance == "" && (pid <= 0 || r.PID != pid) {
			continue
		}
		if !ok || r.ReserveMs < s.ReserveMs {
			s.ReserveMs = r.ReserveMs
		}
		s.Late, s.Dropped, ok = s.Late+r.Late, s.Dropped+r.Dropped, true
	}
	return s, ok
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
