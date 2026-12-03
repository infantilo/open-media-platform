package httpapi

import (
	"encoding/json"
	"net/http"
	"runtime"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// Energie je Workflow: eine SCHÄTZUNG. Gemessen wird nur die Leistung je Rechner (RAPL = CPU-Paket, Batterie =
// ganzes Gerät); sie wird nach dem Anteil der Workflow-Instanzen an der gerade belegten CPU-Zeit verteilt. Damit
// trägt der Anteil auch einen Teil des Leerlaufverbrauchs; GPU, Netz und Speicher gehen nicht gesondert ein.

type energyHost struct {
	PowerW    *float64
	Source    string
	BusyCores float64
}

type energyInstance struct {
	HostID string
	Cores  *float64 // nil = CPU-Last unbekannt
}

type workflowEnergy struct {
	ID string `json:"id"`
	// Watts: Summe der messbaren Anteile; nil = für keine Instanz bestimmbar (nie 0 als Ersatzwert).
	Watts   *float64 `json:"watts,omitempty"`
	Counted int      `json:"counted"`
	Total   int      `json:"total"` // Counted < Total = Teilwert
	Sources []string `json:"sources,omitempty"`
}

func estimateWorkflowEnergy(id string, instances []energyInstance, hosts map[string]energyHost, usedByHost map[string]float64) workflowEnergy {
	out := workflowEnergy{ID: id, Total: len(instances)}
	var sum float64
	seen := map[string]bool{}
	for _, in := range instances {
		h, ok := hosts[in.HostID]
		if !ok || h.PowerW == nil || in.Cores == nil {
			continue
		}
		// Nenner mindestens so groß wie die Summe aller Instanzen: Messzeitpunkte weichen ab, nie mehr als 100 % verteilen.
		busy := max(h.BusyCores, usedByHost[in.HostID])
		if busy <= 0 {
			continue
		}
		sum += *h.PowerW * *in.Cores / busy
		out.Counted++
		if !seen[h.Source] {
			seen[h.Source] = true
			out.Sources = append(out.Sources, h.Source)
		}
	}
	if out.Counted > 0 {
		out.Watts = &sum
	}
	return out
}

// handleWorkflowEnergy liefert GET /api/v1/workflows/energy für alle gestarteten, sichtbaren Workflows.
func handleWorkflowEnergy(svc WorkflowService, catalog CatalogReader, registry HostRegistry, metrics HostMetricsReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := svc.List()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		hosts := map[string]energyHost{}
		cores := map[string]*float64{}
		hostOf := map[string]string{}
		used := map[string]float64{}
		if catalog != nil {
			if lh := catalog.LocalHost(); lh != nil && lh.Sensors != nil {
				hosts[""] = energyHost{PowerW: lh.Sensors.PowerW, Source: lh.Sensors.PowerSource, BusyCores: lh.CPUPercent / 100 * float64(runtime.NumCPU())}
			}
			instances := catalog.List()
			if metrics != nil {
				mergeInstanceMetrics(instances, metrics)
			}
			for _, in := range instances {
				hostOf[in.ID] = in.HostID
				if in.CPUPercent != nil {
					c := *in.CPUPercent / 100
					cores[in.ID] = &c
					used[in.HostID] += c
				}
			}
		}
		if registry != nil && metrics != nil {
			all, err := registry.ListHosts()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			for _, h := range all {
				m, ok := metrics.Get(h.ID)
				if !ok || m.Goodbye || m.Sensors == nil || time.Since(m.ReceivedAt) >= placement.HostOnlineThreshold {
					continue
				}
				hosts[h.ID] = energyHost{PowerW: m.Sensors.PowerW, Source: m.Sensors.PowerSource, BusyCores: m.CPUPercent / 100 * float64(hostNumCPU(h.Capabilities))}
			}
		}
		out := []workflowEnergy{}
		for _, wf := range list {
			if wf.Status != workflows.StatusStarted || !orgMatches(r, wf.OwnerOrgID) {
				continue
			}
			var ins []energyInstance
			for _, rt := range wf.Runtime {
				if rt.InstanceID != "" {
					ins = append(ins, energyInstance{HostID: hostOf[rt.InstanceID], Cores: cores[rt.InstanceID]})
				}
			}
			out = append(out, estimateWorkflowEnergy(wf.ID, ins, hosts, used))
		}
		writeJSON(w, http.StatusOK, map[string]any{"workflows": out})
	}
}

func hostNumCPU(capabilities []byte) int {
	var caps struct {
		NumCPU int `json:"numCPU"`
	}
	_ = json.Unmarshal(capabilities, &caps)
	return caps.NumCPU
}
