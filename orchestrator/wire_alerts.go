package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/events"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logbus"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/maintenance"
	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// startAlerting: Alarme, Überwachung und die davon abhängigen Leader-Abläufe.
func (a *app) startAlerting() {
	cfg := a.cfg
	ctx := a.ctx
	hub := a.hub
	netStats := a.netStats
	hostMetricsTracker := a.hostMetricsTracker
	nc := a.nc
	database := a.database
	reviewMod := a.reviewMod
	filesMod := a.filesMod
	mcrMod := a.mcrMod
	logStore := a.logStore
	clusterNode := a.clusterNode
	store := a.store
	graphSvc := a.graphSvc
	launcherSvc := a.launcherSvc
	groupStore := a.groupStore
	domainAuditStore := a.domainAuditStore
	hostStore := a.hostStore
	placementEngine := a.placementEngine
	workflowSvc := a.workflowSvc
	mxlDomainStore := a.mxlDomainStore
	// D12 Teil 3: gleiches Leader-Gating wie placementEngine.Run oben —
	// der Host-Offline-Trigger (Stufe 2 in failover.go) würde sonst auf
	// jeder Cluster-Instanz unabhängig denselben Host als offline
	// erkennen und unabhängig promoteStandby auslösen. Der
	// Crash-Loop-Trigger (Stufe 1, launcherSvc.SetFailoverObserver oben)
	// braucht dieses Gating dagegen nicht separat: er feuert nur aus dem
	// bereits leader-gated HandleRemoteExit-Pfad (subscribeWhileLeader
	// oben) bzw. aus dem von Natur aus single-owner lokalen
	// os/exec-Supervise-Pfad.
	// Audit 2026-10-23 M7: externes Alarming. Nur der Leader sendet (sonst käme jeder Alarm einmal je Orchestrator); ohne OMP_ALERT_WEBHOOK_URL passiert nichts.
	alertMailer, mailErr := alertsink.NewMailer(os.Getenv("OMP_ALERT_SMTP_HOST"), os.Getenv("OMP_ALERT_SMTP_PORT"), os.Getenv("OMP_ALERT_SMTP_USER"),
		os.Getenv("OMP_ALERT_SMTP_PASSWORD"), os.Getenv("OMP_ALERT_SMTP_FROM"), os.Getenv("OMP_ALERT_SMTP_TO"), os.Getenv("OMP_ALERT_SMTP_SECURITY"))
	if mailErr != nil {
		slog.Error("E-Mail-Alarmierung deaktiviert: ungültige Konfiguration", "error", mailErr)
	}
	var alertStatusFn func(alertsink.Alert) *alertsink.StatusReport
	var alertSink *alertsink.Sink // auch für Prozess-Alarme (process_alerts.go)
	// Kap. 83: in der Oberfläche eingestellte E-Mail-Alarmierung (Datenbank) hat Vorrang vor den Umgebungsvariablen.
	alertMailStore, mserr := alertsink.NewMailStore(database, cfg.StorageSecretKey, alertMailer)
	if mserr != nil {
		slog.Error("E-Mail-Alarmierung: Einstellungen in der Oberfläche nicht verfügbar", "error", mserr)
	}
	alertSink = alertsink.NewWithMail(os.Getenv("OMP_ALERT_WEBHOOK_URL"), os.Getenv("OMP_ALERT_WEBHOOK_TOKEN"), alertMailer)
	if sink := alertSink; sink != nil {
		// Kap. 148: Alarme bleiben in der Datenbank, bis sie zugestellt sind.
		sink.Outbox = alertsink.SQLOutbox{DB: database}
		// Jeder Alarm ist zugleich ein Bus-Ereignis „omp.alarm.<Art>“ und damit als Auslöser für Prozesse wählbar.
		sink.OnAlert = func(a alertsink.Alert) { events.Emit("omp.alarm."+a.Kind, a) }
		// 106.13d: MCR-Signalalarme tragen Event, Leitung und Event-Workflow (Regeln je Event, Texte, Webhook-Felder).
		sink.Enrich = mcrMod.EnrichAlert
		if alertMailStore != nil {
			sink.MailProvider = alertMailStore.Current
		}
		go runWhileLeader(ctx, clusterNode, "alert-placement", func(ctx context.Context) { watchPlacementAlarms(ctx, hub, sink) })
		jobWaitHook = func(jobID, caller, reason string) {
			sink.Send(alertsink.Alert{Kind: "job-waiting", Subject: jobID, Name: caller, Message: reason})
		}
		// Kap. 83: Eingangs-Ereignisse (QC nicht bestanden/nicht ausführbar, Datei abgelehnt).
		reviewMod.Alerter = func(kind, assetID, title, message string) {
			sink.Send(alertsink.Alert{Kind: kind, Subject: assetID, Name: title, Message: message})
		}
		// Kap. 86: Dateien (fehlende Datei, Notfall-Leerung, Erzwingen) über alle Alarmwege.
		filesMod.Alerter = func(kind, severity, subject, name, message string) {
			sink.Send(alertsink.Alert{Kind: kind, Severity: severity, Subject: subject, Name: name, Message: message})
		}
		// Kap. 83: manuelle Benutzeraktionen aus dem Domänen-Audit (Opt-in: nur Regeln, die „Manuelle Benutzeraktion“ nennen).
		domainAuditStore.SetObserver(userActionAlerter(sink))
		// Kap. 83: Alarm → Workflow(s) für Regeln je Workflow. Host-Alarme gehören zu allen laufenden Workflows mit einer Rolle auf dem Host.
		workflowSvc.SetHostDirectory(hostDirectory{hostStore})    // Importprüfung: kennt der Orchestrator die Hosts einer Datei?
		workflowSvc.SetGroupDirectory(groupDirectory{groupStore}) // Rollenbindungen von Gruppen: Name im Export, Auflösung beim Import
		if alertMailStore != nil {
			workflowSvc.SetAlertRules(alertMailStore) // Kap. 83: Regeln je Workflow beim Löschen aufräumen, beim Export/Import mitnehmen
		}
		sink.Resolve = func(a alertsink.Alert) []alertsink.WorkflowRef {
			var refs []workflows.NameRef
			switch a.Kind {
			case "host-offline", "host-online", "load-high", "load-recovered":
				hostID, _, _ := strings.Cut(a.Subject, "/")
				refs = workflowSvc.WorkflowsOnHost(hostID)
			default:
				if r, ok := workflowSvc.WorkflowOfSubject(a.Subject); ok {
					refs = []workflows.NameRef{r}
				}
			}
			out := make([]alertsink.WorkflowRef, 0, len(refs))
			for _, r := range refs {
				out = append(out, alertsink.WorkflowRef{ID: r.ID, Name: r.Name})
			}
			return out
		}
		alertStatusFn = alertStatusProvider(clusterNode, store, graphSvc, hostStore, hostMetricsTracker, workflowSvc)
		sink.StatusProvider = alertStatusFn
		slog.Info("externes Alarming aktiv", "webhook", sink.URL != "", "email_env", sink.Mail != nil)
		go sink.Run(ctx)
		go runWhileLeader(ctx, clusterNode, "alert-node-health", func(ctx context.Context) { alertsink.NodeAlerts(ctx, hub, sink) })
		go runWhileLeader(ctx, clusterNode, "alert-domain-limits", func(ctx context.Context) { watchDomainLimits(ctx, workflowSvc, sink) })
		go runWhileLeader(ctx, clusterNode, "alert-reader-reserve", func(ctx context.Context) { watchReaderReserve(ctx, mxlDomainStore, sink) })
		// Kapitel 129: Vorhaltezeit der Workflows mit Latenzausgleich halten (tut ohne die Einstellung nichts).
		go runWhileLeader(ctx, clusterNode, "sync-keeper", func(ctx context.Context) {
			workflowSvc.RunSyncKeeper(ctx, func(wf workflows.Workflow, role string, ms int64) {
				slog.Warn("sync delay: input too late", "workflow", wf.ID, "role", role, "overrunMs", ms)
				sink.Send(alertsink.Alert{Kind: "sync-delay-overrun", Subject: wf.ID + "/" + role, Name: wf.Name,
					Message: fmt.Sprintf("Workflow %s: %s bekommt einen Eingang %d ms zu spät für die gemeinsame Latenz", wf.Name, role, ms)})
			})
		})
		go runWhileLeader(ctx, clusterNode, "alert-health-watch", func(ctx context.Context) { (&alertsink.HealthWatch{Sink: sink}).Run(ctx, hub) })
		go runWhileLeader(ctx, clusterNode, "alert-load", func(ctx context.Context) {
			alertsink.WatchLoad(ctx, 5*time.Second, time.Duration(getEnvIntMain("OMP_ALERT_LOAD_SECONDS", 120))*time.Second, float64(getEnvIntMain("OMP_ALERT_CPU_PERCENT", 95)), float64(getEnvIntMain("OMP_ALERT_MEM_PERCENT", 95)), float64(getEnvIntMain("OMP_ALERT_TEMP_C", 85)), func() map[string]alertsink.Load {
				out := map[string]alertsink.Load{}
				all, err := hostStore.ListHosts()
				if err != nil {
					return out
				}
				for _, h := range all {
					m, ok := hostMetricsTracker.Get(h.ID)
					if !ok || m.Goodbye || time.Since(m.ReceivedAt) >= 15*time.Second {
						continue
					}
					mem := 0.0
					if m.MemTotalBytes > 0 {
						mem = float64(m.MemUsedBytes) / float64(m.MemTotalBytes) * 100
					}
					load := alertsink.Load{Name: h.Label, CPUPercent: m.CPUPercent, MemPercent: mem}
					if m.Sensors != nil && m.Sensors.TempC != nil {
						load.TempC = *m.Sensors.TempC
					}
					out[h.ID] = load
				}
				return out
			}, sink)
		})
		go runWhileLeader(ctx, clusterNode, "alert-ptp", func(ctx context.Context) {
			watchPTPAgreement(ctx, 5*time.Second, netStats, hostStore, hostMetricsTracker, sink)
		})
		go runWhileLeader(ctx, clusterNode, "alert-hosts", func(ctx context.Context) {
			alertsink.WatchHosts(ctx, 5*time.Second, 20*time.Second, func() (map[string]alertsink.HostState, error) {
				all, err := hostStore.ListHosts()
				if err != nil {
					return nil, err
				}
				out := map[string]alertsink.HostState{}
				for _, h := range all {
					m, ok := hostMetricsTracker.Get(h.ID)
					out[h.ID] = alertsink.HostState{Name: h.Label, Online: ok && !m.Goodbye && time.Since(m.ReceivedAt) < 15*time.Second}
				}
				return out, nil
			}, alertsink.SQLHostState{DB: database}, sink)
		})
	}
	// Kap. 148: Lebensmeldung nach außen (standardmäßig aus), nur vom Leader.
	go runWhileLeader(ctx, clusterNode, "heartbeat", func(ctx context.Context) {
		alertsink.Heartbeat(ctx, os.Getenv("OMP_ALERT_HEARTBEAT_URL"), time.Duration(getEnvIntMain("OMP_ALERT_HEARTBEAT_SECONDS", 60))*time.Second)
	})
	// Periodische Sicherung des Bedienzustands laufender Workflows
	// (OMP_ROLE_STATE_BACKUP_INTERVAL, Default 60s, "0" = aus).
	go runWhileLeader(ctx, clusterNode, "role-state-backup", workflowSvc.RunRoleStateBackup)

	// D6 Teil 4 (ARCHITECTURE.md §6.1 Erweiterung 2026-07-13 Punkt 2):
	// automatisierte Placement-Eskalation (auto-confirm-window/auto) —
	// placementEngine bleibt dabei workflow-unwissend, sie reicht nur
	// ihren ohnehin berechneten Alarm-Stand an workflowSvc durch, das die
	// betroffene Rolle auflöst und je nach Role.Placement.Escalation
	// reagiert (s. migration.go). Erst hier verdrahtbar (workflowSvc
	// existiert erst ab hier), gleiches Nachträglich-Verdrahtungsmuster
	// wie SetRestartObserver/SetFailoverObserver oben.
	placementEngine.SetAdviceObserver(workflowSvc)
	// Wartungsmodus für Hosts: Sperre + Make-before-break-Evakuierung (internal/maintenance).
	maintenanceMgr := maintenance.NewManager(hostStore, placementEngine, workflowSvc, maintenanceInstances{launcherSvc}, hub)
	if err := maintenanceMgr.Restore(); err != nil {
		slog.Warn("maintenance: restore failed", "error", err)
	}
	go syncMaintenance(ctx, maintenanceMgr, 10*time.Second)
	// Kap. 147: Platzierung, Übernahme, Umzug und Zeitpläne beginnen erst, wenn der neue Leader den Stand der Datenbank
	// geladen hat. Die Lage des eigentlichen Gatings (D12 Teil 3) bleibt: nur der Leader führt sie aus.
	leaderLoadAlarm := func(err error) {
		alertSink.Send(alertsink.Alert{Kind: "leader-load-failed", Severity: "critical", Subject: "orchestrator",
			Message: "Neuer Leader kann den Wartungsstand nicht laden, Platzierung und Übernahme warten: " + err.Error()})
	}
	go clusterNode.WatchMembers(ctx, 10*time.Second, func(id string, lost bool) {
		a := alertsink.Alert{Kind: "cluster-member-lost", Subject: id, Name: id, Message: "Orchestrator antwortet nicht, die Ausfallreserve ist gemindert"}
		if !lost {
			a = alertsink.Alert{Kind: "cluster-member-back", Subject: id, Name: id, Message: "Orchestrator antwortet wieder"}
		}
		alertSink.Send(a)
	})
	go runWhileLeader(ctx, clusterNode, "placement", afterLeaderLoad(maintenanceMgr, leaderLoadAlarm, placementEngine.Run))
	go runWhileLeader(ctx, clusterNode, "failover", afterLeaderLoad(maintenanceMgr, leaderLoadAlarm, workflowSvc.RunFailoverWatcher))
	go runWhileLeader(ctx, clusterNode, "maintenance-resume", afterLeaderLoad(maintenanceMgr, leaderLoadAlarm, func(ctx context.Context) {
		maintenanceMgr.ResumeAfterRestart(ctx, 45*time.Second, clusterNode.IsLeader)
		<-ctx.Done()
		maintenanceMgr.CancelEvacuations()
	}))

	// D7 Teil 2 (ARCHITECTURE.md §6.2 Punkt 1): führt Start/Stop-
	// Zeitpläne aus, unabhängig vom HTTP-Handler.
	workflowScheduler := workflows.NewScheduler(workflowSvc)
	// D12 Teil 3: Leader-Gating wie oben — der Scheduler selbst ist seit
	// dem Persist-vor-Feuern-Fix (scheduler.go, docs/decisions.md
	// Nachtrag 149) auch ohne Gating korrekt (kein Doppel-Feuern), aber
	// ungegatet würden N-1 Instanzen bei jedem Tick nutzlos dieselbe
	// Auswertung wiederholen.
	workflowAlert := func(kind, workflowID, name, message string) {
		alertSink.Send(alertsink.Alert{Kind: kind, Severity: "critical", Subject: workflowID, Name: name,
			Message: "Workflow " + name + ": " + message, Workflows: []alertsink.WorkflowRef{{ID: workflowID, Name: name}}})
	}
	workflowSvc.SetAlert(workflowAlert)
	// Kap. 156: Heilung „außer Sendung“ — unbekannter Tally-Stand gilt als auf Sendung.
	healTally := mcrmod.NewTallyBoard()
	go healTally.Watch(ctx, hub)
	workflowSvc.SetOnAir(func(ids []string) bool {
		return !healTally.Settled() || slices.ContainsFunc(ids, func(id string) bool { return len(healTally.Givers(id)) > 0 })
	})
	workflowScheduler.Alert = func(workflowID, name, message string) { workflowAlert("schedule-failed", workflowID, name, message) }
	go runWhileLeader(ctx, clusterNode, "scheduler", afterLeaderLoad(maintenanceMgr, leaderLoadAlarm, workflowScheduler.Run))

	// Log-Projektor (ARCHITECTURE.md §25.2, UMSETZUNG.md D19) — Raft-
	// Leader-gegated wie placementEngine.Run oben (docs/decisions.md
	// Nachtrag 149: ohne Gating würde jede Cluster-Instanz unabhängig
	// dieselben JetStream-Zeilen projizieren). Durable-Consumer-Name
	// (logbus.RunProjector-Doku) übersteht einen Leader-Wechsel ohne
	// Datenverlust/-Duplikate.
	go runWhileLeader(ctx, clusterNode, "log-projector", func(ctx context.Context) {
		logbus.RunProjector(ctx, nc, logStore)
	})

	a.alertStatusFn = alertStatusFn
	a.alertSink = alertSink
	a.alertMailStore = alertMailStore
	a.maintenanceMgr = maintenanceMgr
}
