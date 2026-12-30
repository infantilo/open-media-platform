package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/jobwire"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/blackbox"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/freeze"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/housekeeping"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/incidents"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/linetest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logbus"
	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netflows"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/probes"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/series"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/support"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/timeline"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/trends"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/version"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/why"
)

// startObservability: Zeitleiste, Trends, Momentaufnahmen, Proben und Störungsfälle.
func (a *app) startObservability() {
	cfg := a.cfg
	ctx := a.ctx
	hub := a.hub
	flightBox := a.flightBox
	netStats := a.netStats
	portTracker := a.portTracker
	hostMetricsTracker := a.hostMetricsTracker
	hostHistory := a.hostHistory
	database := a.database
	logStore := a.logStore
	timelineStore := a.timelineStore
	nodeHTTPClient := a.nodeHTTPClient
	clusterNode := a.clusterNode
	store := a.store
	graphSvc := a.graphSvc
	launcherSvc := a.launcherSvc
	auditStore := a.auditStore
	domainAuditStore := a.domainAuditStore
	hostStore := a.hostStore
	mxlDomainStore := a.mxlDomainStore
	flowSampler := a.flowSampler
	remoteFlows := a.remoteFlows
	alertSink := a.alertSink
	// Zeitleiste (Kap. 72.6): Quellen zusammenführen, Hub aufzeichnen, Start und alte Zeilen aufräumen.
	timelineSrc := timeline.Sources{Store: timelineStore, Audit: auditStore, Domain: domainAuditStore, Logs: logStore}
	// Rückblick (Kap. 134): Sendeprotokoll und Störungsfälle zum Zeitfenster.
	timelineSrc.AsRun = aroundAsRun(database)
	timelineSrc.Incidents = aroundIncidents(incidents.NewStore(database))
	timelineSrc.LogSince = oldestLog(database)
	timelineRec := timeline.NewRecorder()
	timelineRec.HostLabel = func(id string) string {
		list, _ := hostStore.ListHosts()
		for _, h := range list {
			if h.ID == id {
				return h.Label
			}
		}
		return ""
	}
	// Baseline und Trends (Kap. 72.11): Stundenverlauf von Instanzen und Orchestrator (trend_hourly), Hosts aus host_metrics_hourly;
	// die Auswertung erkennt Abweichungen vom Üblichen und stetiges Wachstum.
	trendCol := trends.NewCollector(database)
	go trendCol.RunFlush(ctx, func(err error) { slog.Warn("trend flush failed", "error", err) })
	machineMem := func() float64 {
		if b, err := os.ReadFile("/proc/meminfo"); err == nil {
			total, _ := jobwire.ParseMeminfo(string(b))
			return float64(total)
		}
		return 0
	}
	trendAnalyzer := trends.NewAnalyzer(trendCol, trends.Sources{
		Hosts: func() []trends.HostHours {
			list, err := hostStore.ListHosts()
			if err != nil {
				return nil
			}
			var out []trends.HostHours
			for _, h := range list {
				w, ok := hostHistory.Window(h.ID, 30*24*time.Hour)
				if !ok || len(w.Hours) == 0 {
					continue
				}
				hh := trends.HostHours{ID: h.ID, Label: h.Label}
				for _, r := range w.Hours {
					hh.CPU = append(hh.CPU, trends.Point{T: r.Hour, Avg: r.CPUAvg, Max: r.CPUMax})
					hh.Mem = append(hh.Mem, trends.Point{T: r.Hour, Avg: r.MemAvg, Max: r.MemMax})
					hh.Net = append(hh.Net, trends.Point{T: r.Hour, Avg: r.NetMax, Max: r.NetMax})
				}
				out = append(out, hh)
			}
			return out
		},
		Limit: func(subject, metric string) float64 {
			switch metric {
			case "host.mem":
				return 100
			case "proc.rss", "orch.heap":
				return machineMem()
			case "db.size":
				// Obergrenze = heutige Größe + freier Platz des Datenträgers (nur wenn OMP_DB_VOLUME_PATH gesetzt ist).
				if h, err := housekeeping.CheckHealth(context.Background(), database); err == nil {
					if housekeeping.AddVolume(&h, os.Getenv("OMP_DB_VOLUME_PATH")); h.Volume != nil {
						return float64(h.DatabaseBytes + h.Volume.FreeBytes)
					}
				}
			}
			return 0
		},
	})
	// Datenbankgröße stündlich auswertbar machen (Wachstum, „voll in N Tagen“ bei gesetztem OMP_DB_VOLUME_PATH).
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-tick.C:
				if h, err := housekeeping.CheckHealth(ctx, database); err == nil {
					trendCol.Observe("database", "Datenbank", "db.size", float64(h.DatabaseBytes), now)
				}
			}
		}
	}()
	go trendAnalyzer.Run(ctx, func(err error) { slog.Warn("trend analysis failed", "error", err) })
	// Einfrieren (Kap. 72.10): Quellen für die Momentaufnahme; die Automatik friert bei Absturz, Medien weg, Host verstummt und Failover ein
	// (abschaltbar mit OMP_AUTO_FREEZE=0).
	freezeStore := freeze.NewStore(database)
	// nodeDiag holt eine Diagnoseantwort von den Nodes des Ausschnitts (Dateiname → JSON).
	nodeDiag := func(path string, limit int64) func(context.Context, []string, int) (map[string][]byte, error) {
		return func(ctx context.Context, scope []string, max int) (map[string][]byte, error) {
			want := map[string]bool{}
			for _, id := range scope {
				want[id] = true
			}
			// Parallel und mit kurzem Zeitlimit: ein hängender Node darf die Momentaufnahme nicht um Sekunden verzögern.
			var picked []registry.NodeView
			for _, n := range store.List() {
				if len(picked) >= max {
					break
				}
				if n.Online && n.APIBaseURL != "" && (len(want) == 0 || want[n.ID]) {
					picked = append(picked, n)
				}
			}
			out := map[string][]byte{}
			var mu sync.Mutex
			var wg sync.WaitGroup
			for _, n := range picked {
				wg.Add(1)
				go func(n registry.NodeView) {
					defer wg.Done()
					pctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
					defer cancel()
					req, err := http.NewRequestWithContext(pctx, http.MethodGet, n.APIBaseURL+path, nil)
					if err != nil {
						return
					}
					resp, err := nodeHTTPClient.Do(req)
					if err != nil {
						return
					}
					defer resp.Body.Close()
					if resp.StatusCode != http.StatusOK {
						return
					}
					if body, rerr := io.ReadAll(io.LimitReader(resp.Body, limit)); rerr == nil {
						mu.Lock()
						out[freezeFileName(n.Label, n.ID)] = body
						mu.Unlock()
					}
				}(n)
			}
			wg.Wait()
			return out, nil
		}
	}
	freezer := freeze.New(freeze.Deps{
		Box:      flightBox,
		Timeline: func(since, until time.Time) (any, error) { return timelineSrc.Query(since, until, 2000, true) },
		Logs: func(since, until time.Time) (any, error) {
			return logStore.Query(logbus.Filter{Since: since, Until: until, Limit: 2000})
		},
		Nodes:     func() (any, error) { return store.List(), nil },
		Instances: func() (any, error) { return httpapi.InstancesWithMetrics(launcherSvc, hostMetricsTracker), nil },
		Graph:     func(ctx context.Context) (any, error) { return graphSvc.Graph(ctx), nil },
		Hosts: func() (any, error) {
			list, err := hostStore.ListHosts()
			if err != nil {
				return nil, err
			}
			out := make([]map[string]any, 0, len(list))
			for _, h := range list {
				row := map[string]any{"id": h.ID, "label": h.Label, "hostname": h.Hostname}
				if m, ok := hostMetricsTracker.Get(h.ID); ok {
					row["metrics"] = m
				}
				out = append(out, row)
			}
			return out, nil
		},
		HostSeries: func(window time.Duration) (any, error) {
			list, err := hostStore.ListHosts()
			if err != nil {
				return nil, err
			}
			out := map[string]any{}
			for _, h := range list {
				if w, ok := hostHistory.Window(h.ID, window); ok {
					out[h.Label+" ("+h.ID[:min(8, len(h.ID))]+")"] = w
				}
			}
			return out, nil
		},
		Pipelines: nodeDiag("/diag/pipelines", 1<<20),
		Frames:    nodeDiag("/diag/frames", 8<<20),
	}, freezeStore)
	freezer.AutoEnabled = os.Getenv("OMP_AUTO_FREEZE") != "0"
	incidentStore := incidents.NewStore(database)
	incidentHook := incidents.NewWebhook(os.Getenv("OMP_INCIDENT_WEBHOOK_URL"), os.Getenv("OMP_INCIDENT_WEBHOOK_SECRET"))
	probeManager := &probes.Manager{DB: database, Platform: probePlatform{launcher: launcherSvc, graph: graphSvc, metrics: hostMetricsTracker}}
	go runWhileLeader(ctx, clusterNode, "probes", probeManager.Run)
	// Leitungsprobe: gesperrt, solange ein beteiligter Node auf Sendung ist oder der Tally-Stand noch unbekannt ist.
	tallyBoard := mcrmod.NewTallyBoard()
	go tallyBoard.Watch(ctx, hub)
	// Föderation AP10: ist ein Node eines Empfangs-Workflows auf Sendung?
	if a.federationMod != nil {
		a.federationMod.SetOnAir(federationOnAir(a.workflowSvc, store, tallyBoard))
		a.federationMod.SetLamps(federationLamps(a.workflowSvc, store, a.nc.Publish))
	}
	lineTester := &linetest.Tester{
		Platform: probePlatform{launcher: launcherSvc, graph: graphSvc, metrics: hostMetricsTracker},
		OnAir: func(ids []string) bool {
			return !tallyBoard.Settled() || slices.ContainsFunc(ids, func(id string) bool { return len(tallyBoard.Givers(id)) > 0 })
		},
		Adopt: func(ctx context.Context, id string) error {
			return probeManager.Adopt(ctx, id, "Leitungsprobe", "system", 3*time.Minute)
		},
		Release: probeManager.Remove,
		Pause: func(ctx context.Context, d time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
				return nil
			}
		},
	}
	seriesStore := series.NewStore()
	shmPath := os.Getenv("OMP_MXL_DOMAIN")
	if shmPath == "" {
		shmPath = "/dev/shm"
	}
	shmNow := func() float64 { pct, _ := shmUsedPercent(shmPath); return pct }
	handoverExtra := func() []support.File {
		file := func(name string, v any) support.File {
			b, _ := json.MarshalIndent(v, "", "  ")
			return support.File{Name: name, Data: b}
		}
		at, flows := flowSampler.Flows()
		return []support.File{file("flows.json", map[string]any{"sampledAt": at, "flows": flows}), file("ports.json", map[string]any{"ports": portTracker.All(), "work": portTracker.AllWork()})}
	}
	// Prozesswerte (CPU, Speicher je Instanz) alle 5 s in den Flugschreiber.
	ticks := 0
	go func() {
		tick := time.NewTicker(blackbox.Interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-tick.C:
				ticks++
				for _, in := range httpapi.InstancesWithMetrics(launcherSvc, hostMetricsTracker) {
					flightBox.RecordProc(in.ID, in.Label, in.CPUPercent, in.RSSBytes, now)
					// Stundenverlauf für Baseline und Trends: nach Typ und Name, damit er einen Neustart der Instanz überlebt.
					subject := "instance:" + in.Type + ":" + in.Label
					if in.CPUPercent != nil {
						trendCol.Observe(subject, in.Label, "proc.cpu", *in.CPUPercent, now)
					}
					if in.RSSBytes != nil {
						trendCol.Observe(subject, in.Label, "proc.rss", float64(*in.RSSBytes), now)
					}
					// Offene Dateien und Threads nur für Prozesse auf diesem Rechner, einmal pro Minute (Lecks zeigen sich über Stunden).
					if ticks%12 == 0 && in.HostID == "" && in.PID > 0 && !in.Crashed {
						if p, err := support.ReadProcess(in.PID); err == nil {
							trendCol.Observe(subject, in.Label, "proc.fds", float64(p.OpenFDs), now)
							trendCol.Observe(subject, in.Label, "proc.threads", float64(p.Threads), now)
						}
					}
				}
			}
		}
	}()
	// Der Orchestrator selbst: Speicher, Goroutinen, offene Dateien alle 30 s (ein Leck im Orchestrator zeigt sich genauso).
	go func() {
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-tick.C:
				var ms runtime.MemStats
				runtime.ReadMemStats(&ms)
				trendCol.Observe("orchestrator", "Orchestrator", "orch.heap", float64(ms.HeapAlloc), now)
				trendCol.Observe("orchestrator", "Orchestrator", "orch.goroutines", float64(runtime.NumGoroutine()), now)
				if p, err := support.ReadProcess(os.Getpid()); err == nil {
					trendCol.Observe("orchestrator", "Orchestrator", "orch.fds", float64(p.OpenFDs), now)
				}
			}
		}
	}()
	timelineSink := func(e timeline.Event) {
		if err := timelineStore.Insert(e); err != nil {
			slog.Warn("timeline insert failed", "kind", e.Kind, "error", err)
			return
		}
		hub.Broadcast(sse.Event{Type: "timeline.appended", Data: json.RawMessage("null")})
		label, _ := e.Data["label"].(string)
		freezer.Observe(e.Kind, label)
	}
	trendAnalyzer.OnNew = func(f trends.Finding) {
		timelineSink(timeline.Event{At: time.Now(), Kind: "trend", Severity: timeline.SevWarn, Subject: f.Subject,
			Data: map[string]any{"label": f.Label, "metric": f.Metric, "kind": f.Kind, "unit": f.Unit, "value": f.Value, "baseline": f.Baseline,
				"hours": f.Hours, "hoursToLimit": f.HoursToLimit}})
	}
	timelineSrc.OnMarker = func(actor, note string) {
		alertSink.Send(alertsink.Alert{Kind: "marker", Subject: "marker", Name: "Marker", Message: strings.TrimSpace("Marker gesetzt von " + actor + ". " + note)})
	}
	freezer.OnFrozen = func(m freeze.Meta) {
		alertSink.Send(alertsink.Alert{Kind: "freeze", Subject: m.ID, Name: "Momentaufnahme", Message: strings.TrimSpace("Momentaufnahme erstellt (" + m.Trigger + "): " + m.Reason + " " + m.Note)})
		timelineSink(timeline.Event{At: m.CreatedAt, Kind: "freeze", Severity: timeline.SevInfo, Subject: m.ID, Actor: m.CreatedBy,
			Data: map[string]any{"trigger": m.Trigger, "reason": m.Reason, "note": m.Note, "minutes": m.WindowMinutes}})
		hub.Broadcast(sse.Event{Type: "freeze.created", Data: json.RawMessage("null")})
	}
	timelineSink(timeline.Event{At: time.Now(), Kind: "orchestrator.started", Severity: timeline.SevInfo, Subject: cfg.ClusterNodeID, Data: map[string]any{"version": version.Version}})
	go timelineRec.Run(ctx, hub, timelineSink)
	// Zustandswechsel der Leitungen auf die Zeitleiste; steht eine Quelle länger, ein Alarm (nur wo eine Regel ihn nennt).
	graphSvc.OnMedia(func(c graph.MediaChange) {
		sev := timeline.SevInfo
		if c.New == flowstate.Stalled || c.New == flowstate.NoWriter || c.New == flowstate.Degraded {
			sev = timeline.SevWarn
		}
		timelineSink(timeline.Event{At: time.Now(), Kind: "flow.state", Severity: sev, Subject: c.Edge.ToReceiver,
			Data: map[string]any{"edge": c.Edge.ID, "source": c.Source, "from": c.Old, "to": c.New, "reason": c.Reason, "flapping": c.Flapping}})
	}, func(a graph.SourceAlarm) {
		if alertSink == nil {
			return
		}
		al := alertsink.Alert{Kind: "flow-recovered", Subject: a.SenderID, Name: a.Source, Message: "Signal läuft wieder"}
		if a.Raised {
			al.Kind, al.Message = "flow-stalled", "seit 15 s kein Signal ("+map[string]string{flowstate.Stalled: "Quelle steht", flowstate.NoWriter: "niemand schreibt"}[a.State]+")"
		}
		alertSink.Send(al)
	})
	go remoteFlows.run(ctx, launcherSvc, mxlDomainStore)
	shmFull := false
	go sampleSeries(ctx, seriesSources{store: seriesStore, trend: trendCol, ports: portTracker, flows: flowSampler, nodes: store, launcher: launcherSvc,
		hosts: hostStore, metrics: hostMetricsTracker, shmPath: shmPath, onShm: func(pct float64) {
			// Ein Alarm je Überschreiten; zurückgesetzt erst deutlich darunter.
			switch {
			case pct >= why.ShmFull && !shmFull && alertSink != nil:
				shmFull = true
				alertSink.Send(alertsink.Alert{Kind: "shm-full", Subject: "shm", Name: "Orchestrator-Host", Message: fmt.Sprintf("gemeinsamer Speicher zu %.0f %% belegt", pct)})
			case pct < why.ShmFull-5:
				shmFull = false
			}
		}})
	go flowSampler.Run(ctx, graphSvc.RefreshMedia)
	// Störungsfälle: nur der führende Orchestrator führt sie.
	go runWhileLeader(ctx, clusterNode, "incidents", func(ctx context.Context) {
		incidents.Run(ctx, incidentStore, func(ctx context.Context) why.Facts {
			g := graphSvc.Graph(ctx)
			now := time.Now()
			facts := why.Facts{Nodes: g.Nodes, Edges: g.Edges, Now: now, ShmPercent: shmNow()}
			if items, err := timelineSrc.Query(now.Add(-30*time.Minute), now, 500, false); err == nil {
				for _, i := range items {
					facts.Changes = append(facts.Changes, why.Change{At: i.At, Kind: i.Kind, Subject: i.Subject, Actor: i.Actor})
				}
			}
			return facts
		}, func(changed []incidents.Incident) {
			hub.Broadcast(sse.Event{Type: "incident.changed", Data: json.RawMessage("null")})
			if incidentHook != nil {
				for _, m := range incidentHook.Due(changed) {
					go incidentHook.Send(ctx, m)
				}
			}
		},
			func(err error) { slog.Warn("incidents", "error", err) })
	})
	// Kapitel 115.11: Medienflüsse alle 10 s; Zustandswechsel in die Zeitleiste.
	flows := &netflows.Collector{
		Graph: graphSvc.Graph, Monitors: monitorReader(store, nodeHTTPClient), Redundancy: netStats.Snapshot,
		Hosts: nodeHostNames(store, launcherSvc, hostStore), Readers: mxlReaders(store, launcherSvc, mxlDomainStore),
		OnChange: func(c netflows.Change) {
			sev := timeline.SevInfo
			if c.Flow.State == netflows.Degraded || c.Flow.State == netflows.Bad {
				sev = timeline.SevWarn
			}
			timelineSink(timeline.Event{At: c.Flow.Since, Kind: "net.flow", Severity: sev, Subject: c.Flow.ToNode,
				Data: map[string]any{"label": c.Flow.To + " · " + c.Flow.ToPort, "from": c.Flow.From, "state": c.Flow.State, "previous": c.Previous, "path": c.Flow.Path}})
		},
	}
	go flows.Run(ctx, 10*time.Second)

	a.timelineSrc = timelineSrc
	a.trendCol = trendCol
	a.trendAnalyzer = trendAnalyzer
	a.freezeStore = freezeStore
	a.freezer = freezer
	a.incidentStore = incidentStore
	a.probeManager = probeManager
	a.lineTester = lineTester
	a.seriesStore = seriesStore
	a.shmNow = shmNow
	a.handoverExtra = handoverExtra
	a.flows = flows
}
