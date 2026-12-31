package main

import (
	"context"
	"encoding/json"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	billingmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/billing"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ffmpegtools"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/materialize"
	extsvcmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
	federationmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/federation"
	ingestmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/ingest"
	jobsmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/jobs"
	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeauth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/outbox"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
)

// startContent: Assets, Dateien, Jobs, Module-Dienste und Prozesse.
func (a *app) startContent() {
	ctx := a.ctx
	hub := a.hub
	hostMetricsTracker := a.hostMetricsTracker
	nc := a.nc
	busUp := a.busUp
	database := a.database
	modules := a.modules
	reviewMod := a.reviewMod
	ingestMod := a.ingestMod
	extsvcMod := a.extsvcMod
	jobsMod := a.jobsMod
	filesMod := a.filesMod
	mcrMod := a.mcrMod
	processJS := a.processJS
	ensureProcessStream := a.ensureProcessStream
	nodeTransport := a.nodeTransport
	nodeHTTPClient := a.nodeHTTPClient
	clusterNode := a.clusterNode
	store := a.store
	graphSvc := a.graphSvc
	launcherSvc := a.launcherSvc
	serviceToken := a.serviceToken
	authSvc := a.authSvc
	authzStore := a.authzStore
	storageBackendStore := a.storageBackendStore
	hostStore := a.hostStore
	profileStore := a.profileStore
	workflowSvc := a.workflowSvc
	alertSink := a.alertSink
	// Kapitel 21 Phase 5 Teil 1 (Workflow Engine + Asset/Content Domain
	// Model): verdrahtet die seit Phase 2-4 nur intern getesteten Pakete
	// internal/process/internal/outbox tatsächlich in den laufenden
	// Orchestrator — vorher lief keine Zeile davon außerhalb von Tests.
	// internal/asset (asset.NewStore) wurde in Phase 5 Teil 1 bewusst
	// NICHT konstruiert (kein Aufrufer ohne HTTP-API, s. Nachtrag 263) —
	// jetzt, mit der Asset-API aus Phase 5 Teil 3, hat es einen echten
	// Aufrufer und wird hier gebaut. `WithOutbox(outboxStore)` aktiviert
	// B9 (Asset-Domain-Events, bereits seit Phase 4 Teil 1 im Store
	// vorbereitet, bis jetzt aber nie tatsächlich ausgelöst, weil nie ein
	// Aufrufer CreateAsset/UpdateAssetStatus/... rief).
	outboxStore := outbox.NewStore(database)
	assetStore := asset.NewStore(database, asset.WithOutbox(outboxStore))
	// Kap. 86: Dateien-Modul — Host-Operationen, Asset-Store, Ereignisse, Standard-Orte (Medien, Proxys, Untertitel).
	filesMod.Hosts, filesMod.Assets = launcherSvc, assetStore
	filesMod.Events = func(subject string, payload any) {
		if raw, err := json.Marshal(payload); err == nil {
			if _, err := outboxStore.EnqueueDB(subject, raw, ""); err != nil {
				slog.Warn("files: Ereignis nicht eingereiht", "subject", subject, "error", err)
			}
		}
	}
	filesMod.DefaultRoots = defaultFileRoots()
	reviewMod.Assets = assetStore
	reviewMod.Remote = extsvcMod
	extsvcMod.Builtin = func(kind string) []string {
		var out []string
		for _, mi := range modules.SlotModules() {
			for _, p := range mi.Provides {
				if p.Slot == kind {
					out = append(out, mi.Name)
				}
			}
		}
		return out
	}
	// „SRT erzeugen“ (Eingangskontrolle, Prozess-Schritt): die laufenden Auto-Untertitel-Nodes — Instanzen des Typs omp-subtitle-asr,
	// deren Node im Verzeichnis online ist.
	reviewMod.SubtitleNodes = subtitleNodes(launcherSvc, store)
	ingestFFmpeg, _ := exec.LookPath("ffmpeg")
	// ffmpeg-Jobs (Kapitel 52): Dispatcher verdrahten — Weg zu den Host-Agents, Pfadprüfung auf Hosts, gebuchte Live-Zeit
	// der Aufnahmen; QC, Proxy, Ingest-Nachbearbeitung und Script-Schritte laufen darüber.
	jobDisp := jobsMod.Dispatcher()
	if nc != nil {
		jobDisp.Bus = jobrun.NATSBus{Conn: nc, Signer: hostSigner.Load()}
	}
	jobDisp.CheckPath = func(hostID, path, kind string) (bool, string) {
		info, perr := launcherSvc.CheckPathOnHost(hostID, path, kind)
		switch {
		case perr != nil:
			return false, perr.Error()
		case !info.Exists:
			return false, "nicht vorhanden: " + path
		case kind == "dir" && !info.IsDir:
			return false, path + " ist kein Verzeichnis"
		case kind != "dir" && !info.Readable:
			return false, path + " nicht lesbar"
		}
		return true, ""
	}
	jobDisp.Busy = jobsmod.BusyFromBookings(ingestMod.BusyOn)
	degraded := newDegradedTracker(func(nodeID string) (string, bool) {
		n, ok := store.Get(nodeID)
		if !ok || n.InstanceID == "" {
			return "", false
		}
		for _, inst := range launcherSvc.List() {
			if inst.ID == n.InstanceID {
				if inst.HostID == "" {
					return jobrun.LocalHostID, true
				}
				return inst.HostID, true
			}
		}
		return "", false
	})
	safego.Go("degradedTracker", func() { degraded.run(ctx, hub) })
	jobDisp.Degraded = degraded.Degraded
	jobDisp.OnWaiting = jobWaitHook
	late := func() { degraded.lateReader(jobrun.LocalHostID) }
	lateReaderHook.Store(&late)
	reviewMod.QCRunner = &jobrun.Runner{D: jobDisp, Caller: "qc", Class: jobrun.ClassBatch}
	reviewMod.ProxyRunner = &jobrun.Runner{D: jobDisp, Caller: "proxy", Class: jobrun.ClassInteractive}
	ingestMod.S = ingestmod.Services{Assets: assetStore, Launcher: launcherSvc, Nodes: store, Graph: graphSvc, FFmpeg: ingestFFmpeg,
		Jobs:  &jobrun.Runner{D: jobDisp, Caller: "convert", Class: jobrun.ClassScheduled},
		BusUp: busUp}
	workflowSvc.RegisterRoleEnvHook(mcrMod.RoleEnvHook)
	a.federationMod.SetOutputs(federationOutputs{workflowSvc})
	a.federationMod.SetAlerter(func(al alertsink.Alert) { alertSink.Send(al) })
	a.federationMod.SetLinks(federationLinks{wf: workflowSvc, nodes: mcrNodes{nodes: store, http: nodeHTTPClient}})
	workflowSvc.RegisterRoleEnvHook(federationRoleEnv(a.federationMod))
	// AP6: Passphrase-Dateien aus diesen Verzeichnissen reisen bei Fernstarts verschlüsselt zum Host.
	launcherSvc.SetSecretFiles(
		func() []string { return []string{federationmod.LinkConfigFromEnv().SecretsDir, mcrSecretsDir()} },
		func(hostID string) (string, error) { key, _, err := hostStore.CommandKey(hostID); return key, err })
	// Nach allen Verdrahtungen des Dienstes: vom Launcher nach Reboot neu gestartete Nodes wieder verbinden.
	// Zuerst die Verbindungen aus der Workflow-Definition, danach der gemerkte letzte Stand (auch von Hand gezogene
	// oder umgesteckte Verbindungen). Vor beidem abgerufen, weil das Wiederverbinden den Speicher überschreibt.
	respawned := launcherSvc.RespawnedAtBoot()
	remembered := graphSvc.Recall(respawned)
	definitionDone := workflowSvc.RewireRespawned(respawned)
	safego.Go("graph.restoreAfterBoot", func() {
		select {
		case <-definitionDone:
		case <-ctx.Done():
			return
		}
		restoreCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		if missing := graphSvc.Restore(restoreCtx, remembered, true); missing > 0 {
			slog.Warn("graph: connections not restored after boot", "missing", missing)
		}
	})
	mcrMod.SetCatalogStages(func() []mcrmod.StageType { return catalogStages(launcherSvc) })
	mcrMod.SetRuntime(&mcrmod.Runtime{Alerter: func(a alertsink.Alert) { alertSink.Send(a) }, Wf: workflowSvc, Nodes: mcrNodes{nodes: store, http: nodeHTTPClient}, SecretsDir: mcrSecretsDir,
		Sources: mcrFabric{nodes: store, graph: graphSvc},
		Monitor: mcrFabric{nodes: store, graph: graphSvc},
		Tally:   mcrmod.NewTallyBoard(),
		Sender: func(label string) (string, bool, bool) {
			for _, n := range store.List() {
				if n.Label == label && n.InstanceID != "" {
					return n.InstanceID, n.Online, true
				}
			}
			return "", false, false
		},
		NodeAlive: func(nodeID string) bool {
			for _, n := range store.List() {
				if n.ID == nodeID {
					return n.Online
				}
			}
			return false
		},
		Resolve: func(nodeID string) (string, string, bool) {
			wid, _, role, ok := workflowSvc.FindRoleForNode(nodeID)
			return wid, role, ok
		},
		Recorder: mcrRecorder{m: ingestMod},
		Binder:   mcrBinder{s: authzStore},
		GPIO:     mcrGPIO{nodes: store, do: mcrNodes{nodes: store, http: nodeHTTPClient}.Do}.Set,
		Capacity: mcrCapacity{hosts: hostStore, metrics: hostMetricsTracker, local: launcherSvc, profiles: profileStore},
		Intercom: &mcrmod.Intercom{Svc: extsvcMod, Fabric: mcrFabric{nodes: store, graph: graphSvc}}})
	go runWhileLeader(ctx, clusterNode, "mcr-alarms", func(ctx context.Context) { mcrMod.WatchAlarms(ctx, hub) }) // Alarmhistorie (106.13d)
	go mcrMod.WatchTally(ctx, hub)                                                                                // auf JEDER Instanz: ein neuer Leader kennt den Tally-Stand sofort
	extsvcMod.S = extsvcmod.Services{Nodes: store, Secrets: serviceSecrets{l: launcherSvc, token: serviceToken}, HTTP: &http.Client{Transport: nodeauth.Wrap(nodeTransport), Timeout: 10 * time.Second}, Tokens: authSvc}
	processStore := process.NewStore(database)
	billingSrc := billingSource{launcher: launcherSvc, workflows: workflowSvc, events: mcrMod, processes: processStore, hosts: hostStore, metrics: hostMetricsTracker,
		db: database, jobs: jobDisp, localAgent: func() string {
			name := os.Getenv("OMP_LOCAL_AGENT_HOST")
			if name == "" {
				return ""
			}
			id, _ := hosts.LocalAgentID(hostStore, name)
			return id
		}}
	a.billingMod.Source, a.billingMod.Parents = billingSrc, billingSrc.Parents
	// Startet ein Node als Ersatz eines anderen (Neustart, Umzug), behält er dessen Kostenstelle.
	launcherSvc.OnReplace = func(oldID, newID string) {
		if err := a.billingMod.Inherit(context.Background(), billingmod.SubjectInstance, oldID, newID); err != nil {
			slog.Warn("billing: Zuordnung nicht übernommen", "old", oldID, "new", newID, "error", err)
		}
	}
	ingestMod.Costs, filesMod.Costs, reviewMod.Costs = a.billingMod, a.billingMod, a.billingMod
	// EventPublisher = nc direkt (erfüllt process.EventPublisher: Publish
	// (subject string, payload []byte) error) — "workflow -> event"
	// bleibt bewusst fire-and-forget wie der Rest von internal/eventbus,
	// s. engine.go-Moduldoku; kein Outbox-Umweg für diese Richtung.
	processEngine := process.NewEngine(processStore, process.WithEventPublisher(processAlertPublisher{inner: nc, onFailed: processFailureAlerter(processStore, alertSink)}))
	// MediaFunction/ServiceCall brauchen keine zusätzliche Sicherheits-
	// entscheidung (HTTP-Client + registry.Store genügen) — anders als
	// Script (s. u.), daher immer registriert.
	// Kapitel 27 / P8: Materialisierung als Prozess-Schritt (Playout-Preflight).
	var matObjects materialize.ObjectBackends
	if storageBackendStore != nil {
		matObjects = storageBackendStore
	}
	matManager := materialize.NewManager(assetStore, matObjects)
	processEngine.Register(process.StepTypeMaterialize, materialize.Executor{Manager: matManager})
	preflightSvc := materialize.Preflight{Manager: matManager, Starter: &materialize.Starter{Store: processStore, Engine: processEngine}}
	processEngine.Register(process.StepTypeServiceCall, process.NewServiceCallExecutor(nodeHTTPClient))
	if modules.Active("files") {
		processEngine.Register(process.StepTypeFileTransfer, process.NewFileTransferExecutor(fileTransferSteps{files: filesMod}))
	}
	processEngine.Register(process.StepTypeSubtitles, process.NewSubtitleExecutor(newSubtitleSteps(assetStore, reviewMod.SubtitleNodes)))
	processEngine.Register(process.StepTypeMediaFunction, process.NewMediaFunctionExecutor(process.NewRegistryNodeResolver(store), nodeHTTPClient))
	processEngine.Register(process.StepTypeHumanTask, process.NewHumanTaskExecutor(processStore, process.NewRegistryNodeResolver(store), nodeHTTPClient))
	// Script (Aufgaben-Zusatzwunsch "Datei-Workflows nach Möglichkeit auf
	// ffmpeg aufbauen"): die Allow-Liste wird per exec.LookPath ERMITTELT,
	// nicht geraten (kein Raten, s. CLAUDE.md/UMSETZUNG.md §0) — ein auf
	// diesem Host nicht installiertes Programm bleibt draußen, Script-
	// Schritte, die es referenzieren, scheitern dann ehrlich mit "nicht
	// in der Allow-Liste" statt eines Pfad-Ratespiels.
	scriptAllowList := map[string]string{}
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if path, err := exec.LookPath(name); err == nil {
			scriptAllowList[name] = path
		} else {
			slog.Warn("process: script executor: command not found, Script-Schritte dafür bleiben abgelehnt", "command", name)
		}
	}
	scriptCommandNames := make([]string, 0, len(scriptAllowList))
	for name := range scriptAllowList {
		scriptCommandNames = append(scriptCommandNames, name)
	}
	// UMSETZUNG.md Kapitel 22 (W1): dieselbe Allow-Liste wie oben liefert
	// gleich den ffmpeg-Pfad für die Introspektion mit — kein zweites
	// exec.LookPath, kein zweites Sicherheitsmodell. scriptAllowList["ffmpeg"]
	// ist "" (Go-Zero-Wert), wenn ffmpeg auf diesem Host fehlt;
	// ffmpegtools.Store bleibt dann nutzbar, meldet aber Available()==false.
	ffmpegToolsStore := ffmpegtools.NewStore(scriptAllowList["ffmpeg"])
	if scriptEval, err := process.NewEvaluator(); err == nil {
		processEngine.Register(process.StepTypeScript, process.NewScriptExecutor(scriptAllowList, scriptEval, process.WithJobRunner(jobDisp)))
	} else {
		slog.Error("process: script executor: evaluator init failed, Script-Schritte bleiben unregistriert", "error", err)
	}

	// D12 Teil 3: gleiches Leader-Gating wie placementEngine.Run/
	// workflowScheduler.Run oben — RecoverAll() unabhängig auf jeder
	// Instanz aufzurufen wäre harmlos (CAS-Schutz, s. Engine-Doku), aber
	// sinnlose Mehrfacharbeit; nur der Leader treibt Executions aktiv an.
	// Engine.Shutdown() beim Führungsverlust statt nur RecoverAll()
	// einmalig: eine Instanz, die die Führung verliert, darf ihre eigenen
	// aktiven Zyklen nicht unbeaufsichtigt weiterlaufen lassen (der neue
	// Leader startet sie über sein eigenes RecoverAll() ohnehin neu).
	go runWhileLeader(ctx, clusterNode, "process-engine", func(leaderCtx context.Context) {
		if err := processEngine.RecoverAll(); err != nil {
			slog.Error("process: recover all executions failed", "error", err)
		}
		<-leaderCtx.Done()
		processEngine.Shutdown()
	})
	// Zeitpläne der Prozesse (Kap. 124) — braucht kein JetStream, nur der Leader startet.
	go runWhileLeader(ctx, clusterNode, "process-schedules", process.NewScheduleRunner(processStore, processEngine).Run)
	// Outbox-Relay/TriggerListener bleiben aus, wenn kein JetStream
	// erreichbar ist (processJS == nil, s. o.) — Asset-State-Changes und
	// Prozess-Ausführung selbst funktionieren unverändert weiter, nur
	// ohne Event-Zustellung bzw. Event-getriebenen Prozessstart.
	if processJS != nil {
		go func() {
			for delay := time.Second; ; delay = min(2*delay, time.Minute) {
				err := ensureProcessStream()
				if err == nil {
					break
				}
				slog.Error("process: jetstream stream setup failed, retrying (domain events are queued meanwhile)", "error", err, "retry_in", delay)
				select {
				case <-ctx.Done():
					return
				case <-time.After(delay):
				}
			}
			outboxRelay := outbox.NewRelay(outboxStore, processJS)
			go runWhileLeader(ctx, clusterNode, "outbox-relay", outboxRelay.Run)

			triggerListener := process.NewTriggerListener(processStore, processEngine, processJS, processEventsStreamName)
			go runWhileLeader(ctx, clusterNode, "process-triggers", func(leaderCtx context.Context) {
				triggerListener.Start()
				<-leaderCtx.Done()
				triggerListener.Stop()
			})
		}()
	}

	a.assetStore = assetStore
	a.jobDisp = jobDisp
	a.processStore = processStore
	a.processEngine = processEngine
	a.preflightSvc = preflightSvc
	a.scriptCommandNames = scriptCommandNames
	a.ffmpegToolsStore = ffmpegToolsStore
}
