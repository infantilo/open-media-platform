package main

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alarmacks"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/consoles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	playoutmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/playout"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxldomains"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/operations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/playout"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
	"github.com/nats-io/nats.go"
)

// startWorkflows: Workflow-Dienst und seine Verdrahtung.
func (a *app) startWorkflows() {
	cfg := a.cfg
	ctx := a.ctx
	hub := a.hub
	hostMetricsTracker := a.hostMetricsTracker
	nc := a.nc
	busUp := a.busUp
	database := a.database
	filesMod := a.filesMod
	retentionRunner := a.retentionRunner
	logRotator := a.logRotator
	nodeHTTPClient := a.nodeHTTPClient
	store := a.store
	graphSvc := a.graphSvc
	poller := a.poller
	launcherSvc := a.launcherSvc
	authzStore := a.authzStore
	ioPortStore := a.ioPortStore
	placementEngine := a.placementEngine
	// Workflow-Bereitstellung & -Verteilung (ARCHITECTURE.md §6.2,
	// UMSETZUNG.md D7 Teil 1/Teil 2): bündelt mehrere launcherSvc.Start()-
	// Aufrufe zu einem benannten Workflow, verkabelt die Rollen automatisch
	// gemäß Verbindungs-Template, sobald sie in der Registry erscheinen,
	// und prüft vor jedem Start die Ressourcenlage der Ziel-Hosts
	// (placementEngine.CheckHost).
	workflowSvc := workflows.NewService(workflows.NewStore(database), store, graphSvc, launcherSvc, hub, nodeHTTPClient, placementEngine, authzStore)
	// Playout-Fachwissen im Workflow-Dienst (Automations-Ziele, Control-Plane-Typ) kommt über die Erweiterungspunkte der
	// Modul-Schnittstelle (Kapitel 36.5), nicht mehr aus dem Kern.
	mxlDomainStore := mxldomains.NewStore(database, os.Getenv("OMP_MXL_DOMAIN")) // Kap. 103
	// Schreibstände aller Flows dieses Rechners: Grundlage für „fließt / steht“ an den Leitungen.
	flowSampler := &flowstate.Sampler{Domains: func(context.Context) map[string]string {
		out := map[string]string{}
		domains, err := mxlDomainStore.List()
		if err != nil {
			slog.Debug("flow state: cannot list domains", "error", err)
		}
		for _, d := range domains {
			out[d.Name] = d.Path
		}
		return out
	}}
	remoteFlows := &remoteProbes{}
	flowSampler.Remote = remoteFlows.snapshot
	graphSvc.SetMedia(flowSampler.Media)
	workflowSvc.SetDomains(mxlDomainStore)
	workflowSvc.SetIdentity(cfg.OrchestratorURL) // Umzugs-Journal: wer einen Umzug führt
	playoutmod.Register(workflowSvc)
	// Rollen umbenennen: Playout-Channels sind an (Workflow, Rollenname) gebunden und ziehen mit.
	workflowSvc.RegisterRoleRenameHook(func(workflowID string, m map[string]string) error {
		return playout.NewStore(database).RenameChannelRoles(workflowID, m)
	})
	// Video folgt Audio (Kapitel 46) steuert Bild- und Tonmischer fern und braucht wie die Automation ein Service-Token.
	workflowSvc.RegisterControlPlaneType("omp-vfa")
	workflowSvc.RegisterControlPlaneType("omp-radio-automation") // Radio-Automation (Kapitel 89/RB4): steuert den Segue-Player über den Proxy
	workflowSvc.RegisterControlPlaneType("omp-studio-logic")     // Studio-Logik (Kapitel 89/RC2): liest Mischer + GPIO und schaltet Rotlicht/Stummschaltung über den Proxy
	// Lauf-Historie (Scheduler: geplant vs. real) samt täglicher Bereinigung.
	workflowRunStore := workflows.NewRunStore(database)
	workflowSvc.SetRunRecorder(workflowRunStore)
	workflowSvc.SetOperations(operations.NewStore(database))
	workflowSvc.ReconcileRuns()
	// Nach Reboot/Absturz startet der Launcher die Nodes leer neu: ihr Zustand kommt aus dem Workflow zurück,
	// und die periodische Sicherung darf den leeren Stand nicht über den gespeicherten schreiben.
	workflowSvc.MarkRespawned(launcherSvc.RespawnedAtBoot())
	ackStore := alarmacks.NewStore(database)
	retentionRunner.Before = filesMod.RecordUsage
	retentionRunner.After = func() {
		if _, err := ackStore.PurgeStale(); err != nil {
			slog.Warn("housekeeping: alarm acks", "error", err)
		}
	}
	go retentionRunner.Run(ctx)
	go logRotator.Run(ctx)
	// D13: ioPortAdapter reshapes *ioports.Store.GetClaim (liefert
	// ioports.Claim) auf die schlanken Klartext-Strings, die
	// workflows.IOPortClaimer erwartet — gleiches Adapter-Muster wie
	// natsRequester oben (workflows bleibt frei von einer direkten
	// ioports-Paket-Abhängigkeit, s. dortige IOPortClaimer-Doku).
	workflowSvc.SetIOPortClaimer(ioPortAdapter{store: ioPortStore})
	// Nutzerfund 2026-09-03: lässt `workflows.Service.runStop` den
	// Node-Graph-Cache (`poller`, oben) sofort statt erst nach bis zu
	// `registry.PollInterval` (2s) auffrischen, sobald eine Rollen-
	// Instanz tatsächlich gestoppt ist — behebt Nachreißer-Flackern im
	// Flow-Editor beim Workflow-Stop (s. workflows/service.go::runStop).
	workflowSvc.SetRegistryPoller(poller)

	// Kapitel 12 Teil 4 (docs/END-GOAL-FEATURES.md §12.3e): löst
	// Rollenbindungen für die Operator-Console auf, jetzt inkl. echter
	// Workflow-ID/-Label statt consoles.StubWorkflowID — braucht
	// workflowSvc als WorkflowRoleFinder, daher erst hier konstruierbar
	// (nicht mehr direkt nach authzStore wie vor diesem Kapitel).
	consoleResolver := consoles.NewResolver(authzStore, workflowSvc)

	// K7-Teil-1 (docs/END-GOAL-FEATURES.md §7.3a/§7.6): nach jedem
	// automatischen Launcher-Neustart einer abgestürzten Instanz die
	// betroffene Workflow-Rolle neu verkabeln, statt auf den nächsten
	// manuellen Workflow-Start zu warten. Erst hier verdrahtbar, da
	// workflowSvc launcherSvc als Konstruktor-Argument braucht.
	launcherSvc.SetRestartObserver(workflowSvc)

	// K7-Teil-4 (docs/END-GOAL-FEATURES.md §7.4, Hot-Standby): Crash-Loop-
	// Trigger (launcher gibt eine Instanz endgültig auf) + Host-Offline-
	// Trigger (hostMetricsTracker, bereits oben für Placement/Profile
	// verdrahtet, hier wiederverwendet statt eines zweiten Telemetrie-
	// Konsumenten). RunFailoverWatcher deckt zusätzlich die periodische
	// Bedienzustands-Erfassung für Rollen mit Standby ab (s. failover.go).
	launcherSvc.SetFailoverObserver(workflowSvc)
	workflowSvc.SetHostMetrics(hostMetricsTracker)
	hostBeats := hosts.NewBeats()
	workflowSvc.SetHostBeats(hostBeats)
	if nc != nil {
		if _, err := nc.Subscribe("omp.host.*.beat", func(msg *nats.Msg) {
			if parts := strings.Split(msg.Subject, "."); len(parts) == 4 {
				hostBeats.Touch(parts[2])
			}
		}); err != nil {
			slog.Warn("hosts: heartbeat subscribe failed, host failures are detected by telemetry only", "error", err)
		}
	}
	if nc != nil {
		workflowSvc.SetBusCheck(busUp)
	}
	workflowSvc.SetLocalLoad(func() (float64, float64, bool) {
		sample := launcherSvc.LocalHost()
		if sample == nil {
			return 0, 0, false
		}
		return sample.CPUPercent, sample.MemPercent, true
	})

	a.workflowSvc = workflowSvc
	a.mxlDomainStore = mxlDomainStore
	a.flowSampler = flowSampler
	a.remoteFlows = remoteFlows
	a.workflowRunStore = workflowRunStore
	a.consoleResolver = consoleResolver
}
