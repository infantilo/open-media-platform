package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	billingmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/billing"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/infantilo/openmediaplatform/jobwire/clocksync"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/blackbox"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/cluster"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/config"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/db"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/eventbus"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/events"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/foreignstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/health"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/housekeeping"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/is05"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/kpi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/layouts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logbus"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logrotate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	agentaccessmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/agentaccess"
	audiorulesmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/audiorules"
	cleanupmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/cleanup"
	extsvcmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
	federationmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/federation"
	feedmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/feed"
	filesmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/files"
	ingestmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/ingest"
	jobsmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/jobs"
	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	playoutmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/playout"
	reviewmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mtls"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netstat"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeauth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeoptions"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/outbox"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/portstats"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/problems"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/profile"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/runtimesettings"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/snapshots"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/timeline"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// startBase: Profil, Ereignisse, NATS, Datenbank und Module.
func (a *app) startBase() {
	http.DefaultTransport = nodeauth.Wrap(http.DefaultTransport)
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	// Audit 2026-10-23 M1: auch der Orchestrator-Rechner stellt seinen TAI-Versatz und seine Uhr, wenn kein Zeitdienst es tut.
	go clocksync.Run(context.Background(), clocksync.ConfigFromEnv())

	cfg := config.Load()

	// Audit 2026-10-23 B4/B5: Produktionsprofil. OMP_PROFILE=production verweigert den Start bei offenen kritischen Befunden
	// (bewusst Akzeptiertes in OMP_PROFILE_ACCEPT); sonst werden sie nur gemeldet und unter GET /api/v1/admin/profile angeboten.
	profileFindings := profile.Evaluate(profile.Inputs{
		PostgresURL: cfg.PostgresURL, NatsURL: cfg.NatsURL, NatsTLS: cfg.NatsTLSEnabled, RegistryTLS: cfg.RegistryTLSEnabled, NodeMTLS: cfg.MTLSEnabled,
		JWTSecret: cfg.JWTSecret, BootstrapOpen: cfg.BootstrapOpen, UpdateAllowUnsigned: cfg.UpdateAllowUnsigned, BackupPassphrase: cfg.BackupPassphrase,
		BackupCopyDir: cfg.BackupCopyDir, MetricsToken: cfg.MetricsToken, ClusterPeers: cfg.ClusterPeers,
	})
	profileName := os.Getenv("OMP_PROFILE")
	if profileName == "" {
		profileName = "dev"
	}
	if err := profile.Enforce(profileName, profileFindings, profile.Accepted(os.Getenv("OMP_PROFILE_ACCEPT"))); err != nil {
		slog.Error("orchestrator start refused", "error", err)
		os.Exit(1)
	}
	if n := len(profileFindings); n > 0 {
		slog.Warn("Konfiguration entspricht nicht dem Produktionsprofil", "profile", profileName, "findings", n, "details", "GET /api/v1/admin/profile", "enforce", "OMP_PROFILE=production")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	a.onClose(stop)

	hub := sse.NewHub()
	// Audit M7: Medien-Kennzahlen (Verfügbarkeit, Ausfälle) aus den Health-Ereignissen der Nodes.
	kpiTracker := kpi.NewTracker()
	// Flugschreiber (Kap. 72.10): die letzten 15 Minuten der Node-Kennzahlen und Prozesswerte in 5-s-Auflösung, Grundlage von „Einfrieren“.
	flightBox := blackbox.New()
	// Kapitel 115: Netz-Messwerte der Nodes (ST 2022-7 je Weg).
	netStats := netstat.New()
	// Anstehende Node-Probleme (z. B. Bildformat passt nicht) aus den Health-Ereignissen: Kachel, Leitung, Alarme, Diagnose.
	problemTracker := problems.NewTracker()
	portTracker := portstats.NewTracker()
	go func() {
		ch, cancel := hub.Subscribe()
		defer cancel()
		for ev := range ch {
			netStats.Observe(ev)
			portTracker.Observe(ev)
			if problemTracker.Observe(ev) {
				data, _ := json.Marshal(map[string]string{"nodeId": strings.TrimPrefix(ev.Type, "omp.health.")})
				hub.Broadcast(sse.Event{Type: problems.EventType, Data: data})
			}
			if id, label, ready, kpis, ok := kpi.FromEvent(ev); ok {
				kpiTracker.Observe(id, label, ready, kpis, time.Now())
				flightBox.Record(id, label, ready, kpis, time.Now())
			}
		}
	}()
	healthTracker := health.NewTracker()
	hostMetricsTracker := hosts.NewTracker()
	remoteReconcile := &atomic.Pointer[func(hostID string, running []string)]{}
	hostHistory := hosts.NewHistory()

	// ARCHITECTURE.md §20.4 Restlücke "NATS-Verschlüsselung" — eigenes
	// Zertifikat (nats-client.{crt,key}, s. `make nats-tls-up`-Doku im
	// Makefile), NICHT cfg.MTLSCertFile (andere Gegenstelle/SANs).
	// natsTLSConfig bleibt nil, solange OMP_NATS_TLS_ENABLED aus ist —
	// eventbus.Connect() nutzt dann unverändert Klartext.
	natsTLSConfig, err := mtls.ClientTLSConfig(mtls.Config{
		Enabled:  cfg.NatsTLSEnabled,
		CertFile: cfg.NatsTLSCertFile,
		KeyFile:  cfg.NatsTLSKeyFile,
		CAFile:   cfg.NatsTLSCAFile,
	})
	if err != nil {
		slog.Error("nats tls config failed", "error", err)
		os.Exit(1)
	}

	nc, err := eventbus.Connect(cfg.NatsURL, hub, healthTracker.Touch, func(hostID string, payload []byte) {
		if !hostMetricsTracker.Touch(hostID, payload) {
			slog.Warn("host metrics payload not parsable, dropped", "host_id", hostID)
			return
		}
		// Kapitel 14 Teil 1: dieselbe geparste Metrics erneut aus dem
		// Tracker lesen statt den Payload ein zweites Mal zu parsen —
		// Touch() hat ihn gerade validiert und mit ReceivedAt versehen.
		if m, ok := hostMetricsTracker.Get(hostID); ok && !m.Goodbye {
			hostHistory.Record(hostID, m)
			// Kapitel 100 Punkt 1: Abgleich der Instanz-Buchführung mit dem, was der Agent als laufend meldet
			// (erst verdrahtet, sobald Launcher und Cluster-Knoten existieren).
			if f := remoteReconcile.Load(); f != nil {
				(*f)(hostID, m.RunningInstanceIDs)
			}
		}
	}, natsTLSConfig)
	if err != nil {
		slog.Error("nats connect failed, continuing without event bus", "error", err)
	} else {
		a.onClose(nc.Close)
	}
	// busUp: erreichbar nach Hin- und Rückweg (bus_probe.go); ohne Bus-Verbindung beim Start wie bisher „ja“.
	busUp := func() bool { return true }
	if nc != nil {
		busUp = watchBus(context.Background(), nc.IsConnected, nc.FlushTimeout)
	}

	// Postgres ist ab hier hart erforderlich (anders als NATS oben, das
	// best-effort degradiert) — Layouts/Snapshots (UMSETZUNG.md D1) haben
	// ohne DB kein sinnvolles Fallback-Verhalten, ein halb funktionierender
	// Orchestrator wäre irreführender als ein klarer Start-Abbruch.
	database, err := db.Connect(cfg.PostgresURL)
	if err != nil {
		slog.Error("postgres connect failed", "error", err, "hint", "make up starten (startet u.a. Postgres)")
		os.Exit(1)
	}
	a.onClose(func() { database.Close() })
	if v := os.Getenv("OMP_API_STABILITY_MONTHS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			httpapi.APIStabilityMonths = n
		} else {
			slog.Warn("OMP_API_STABILITY_MONTHS ignored: not a number >= 0", "value", v, "using", httpapi.APIStabilityMonths)
		}
	}

	if err := db.Migrate(database); err != nil {
		slog.Error("postgres migration failed", "error", err)
		os.Exit(1)
	}
	if ahead, err := db.Ahead(context.Background(), database); err != nil {
		slog.Warn("db: schema version check failed", "error", err)
	} else if len(ahead) > 0 {
		// Kap. 153: erlaubt (abwärtsverträgliche Migrationen), aber sichtbar.
		slog.Warn("database schema is newer than this orchestrator", "unknown_migrations", ahead)
		profileFindings = append(profileFindings, profile.Finding{ID: "db-schema-newer", Severity: profile.Warning,
			Message: fmt.Sprintf("Die Datenbank ist neuer als dieser Orchestrator (%d unbekannte Migration(en), neueste %s).", len(ahead), ahead[len(ahead)-1]),
			Hint:    "Auf die neuere Version aktualisieren. Ein Rücksprung auf diese Version ist möglich, neuere Funktionen fehlen."})
	}
	// Module (Kapitel 36): eigene Migrationen nach dem Kernschema. Ein Modul mit fehlgeschlagener Migration wird als
	// `failed` markiert und nicht gemountet; der Kern startet trotzdem.
	modules := module.NewRegistry(module.DisabledFromEnv()...).Enable(module.EnabledFromEnv()...)
	playoutSvc := &playoutmod.Services{}
	feedSvc := &feedmod.Services{}
	audioRulesSvc := &audiorulesmod.Services{}
	reviewMod := reviewmod.New(nil)                  // der Asset-Store folgt weiter unten (assetStore), vor dem Mounten der Routen
	ingestMod := ingestmod.New(ingestmod.Services{}) // Kern-Dienste folgen weiter unten (vor dem Mounten der Routen)
	extsvcMod := extsvcmod.New(extsvcmod.Services{}) // Registry, Launcher und Node-Client folgen weiter unten
	jobsMod := jobsmod.New()                         // ffmpeg-Jobs: Host-Auswahl, Lastverteilung, Sendeschutz (Kapitel 52)
	filesMod := filesmod.New()                       // Dateien: Explorer, Papierkorb, „Datei fehlt“ (Kapitel 86); Anbindungen folgen unten
	cleanupMod := cleanupmod.New()                   // Aufräumen: Übersicht, Aufbewahrung, Logs (Medienregeln liegen beim Dateien-Modul)
	billingMod := billingmod.New()                   // Abrechnung: Kostenstellen und Verbrauchsbuch; Quelle folgt unten
	mcrMod := mcrmod.New()                           // Hauptkontrollraum (Kapitel 106): Workflow-Dienst und Nodes folgen unten
	if err := extsvcMod.SetSecretKey(cfg.StorageSecretKey); err != nil {
		slog.Warn("Geheimnisse der Plätze: OMP_STORAGE_SECRET_KEY ungültig", "error", err)
	}
	registerModules(modules, playoutSvc, audioRulesSvc, reviewMod, ingestMod, extsvcMod, jobsMod, filesMod, mcrMod, feedSvc, billingMod)
	if err := modules.Register(cleanupMod); err != nil {
		slog.Error("register module", "error", err)
		os.Exit(1)
	}
	federationMod := federationmod.New() // Föderation zwischen Anlagen (Modul standardmäßig aus); Workflow-Ausgänge folgen unten
	if err := modules.Register(federationMod); err != nil {
		slog.Error("register module", "error", err)
		os.Exit(1)
	}
	if err := modules.Register(agentaccessmod.New()); err != nil {
		slog.Error("register module", "error", err)
		os.Exit(1)
	}
	if err := modules.Migrate(ctx, database); err != nil {
		slog.Error("module migration failed (affected modules are not mounted)", "error", err)
	}

	a.cfg = cfg
	a.federationMod = federationMod
	a.profileFindings = profileFindings
	a.profileName = profileName
	a.ctx = ctx
	a.hub = hub
	a.kpiTracker = kpiTracker
	a.flightBox = flightBox
	a.netStats = netStats
	a.problemTracker = problemTracker
	a.portTracker = portTracker
	a.healthTracker = healthTracker
	a.hostMetricsTracker = hostMetricsTracker
	a.remoteReconcile = remoteReconcile
	a.hostHistory = hostHistory
	a.nc = nc
	a.busUp = busUp
	a.database = database
	a.modules = modules
	a.playoutSvc = playoutSvc
	a.feedSvc = feedSvc
	a.audioRulesSvc = audioRulesSvc
	a.reviewMod = reviewMod
	a.ingestMod = ingestMod
	a.extsvcMod = extsvcMod
	a.jobsMod = jobsMod
	a.filesMod = filesMod
	a.cleanupMod = cleanupMod
	a.mcrMod = mcrMod
	a.billingMod = billingMod
}

// startPlatform: Gespeicherte Einstellungen, Logbus, mTLS, Cluster, Registry und Graph.
func (a *app) startPlatform() {
	cfg := a.cfg
	ctx := a.ctx
	hub := a.hub
	problemTracker := a.problemTracker
	portTracker := a.portTracker
	healthTracker := a.healthTracker
	nc := a.nc
	database := a.database
	cleanupMod := a.cleanupMod
	// Kapitel 29: in der UI gesetzte Betriebswerte überschreiben Umgebung/Defaults (wirksam
	// ab diesem Start). Ungültige Einträge werden übersprungen und gemeldet, nie angewendet.
	systemSettingsStore := runtimesettings.NewStore(database)
	cfgBase := cfg // ohne gespeicherte Überschreibungen: Grundlage für sofort wirkende Werte
	var startupSkipped []string
	if overrides, oerr := systemSettingsStore.Overrides(); oerr != nil {
		slog.Warn("einstellungen: Überschreibungen nicht lesbar", "error", oerr)
	} else if startupSkipped = runtimesettings.Apply(&cfg, overrides); len(startupSkipped) > 0 {
		slog.Warn("einstellungen: Überschreibungen verworfen", "details", startupSkipped)
	}

	liveInt := liveSetting(systemSettingsStore, cfgBase)
	// Aufräumen (internal/housekeeping): ein Lauf für alle Aufbewahrungsfristen, Logrotation in .run.
	retentionRunner := &housekeeping.Runner{DB: database, Value: liveInt}
	logRotator := &logrotate.Rotator{Dir: cfg.LogDir, Limit: func() (int, int) { return liveInt("OMP_LOG_FILE_MAX_MB"), liveInt("OMP_LOG_FILE_KEEP") }}
	cleanupMod.Runner, cleanupMod.Rotator, cleanupMod.Settings, cleanupMod.Base = retentionRunner, logRotator, systemSettingsStore, cfgBase

	// Zentraler Log-Kanal (ARCHITECTURE.md §25.2, UMSETZUNG.md D19) —
	// baut auf dem bereits laufenden NATS-JetStream-Cluster auf (D14),
	// keine neue Infrastruktur. Beobachtbarkeit ist nicht kritischer
	// Pfad (anders als mTLS oben): ein Fehler beim Stream-Setup
	// degradiert auf einen stillen No-Op-Publisher statt den gesamten
	// Prozess abzubrechen — dieselbe "best-effort"-Linie wie der
	// NATS-Connect oben (nc == nil).
	logPublisher, err := logbus.NewPublisher(ctx, nc, cfg.LogRetentionHours)
	if err != nil {
		slog.Error("logbus publisher setup failed, continuing without centralized logging", "error", err)
		logPublisher = &logbus.Publisher{}
	}
	logStore := logbus.NewStore(database, hub)
	// Ereignis-Zeitleiste (Kap. 72.6): zeichnet Betriebsereignisse aus dem Hub auf; Bedienungen, Domänen-Audit und Fehler-Logs
	// kommen beim Lesen aus ihren Tabellen dazu.
	timelineStore := timeline.NewStore(database)

	// Kapitel 21 Phase 5 Teil 1 (A8/B9): JetStream-Stream für die
	// Subject `omp.files.>` (Kapitel 86, Dateiverwaltung: missing/deleted/recovered/trash-emergency) gehört in diesen Stream:
	// ohne ihn findet der Outbox-Relay keinen Stream und scheitert je Ereignis dauerhaft mit „context deadline exceeded“.
	// Process-/Asset-Domain-Events (s. processEventsStreamName-Doku
	// oben) — Setup läuft auf JEDER Instanz (CreateOrUpdateStream ist
	// idempotent, gleiche Linie wie logbus' Stream-Setup oben, kein
	// Leader-Gating nötig). nc == nil degradiert wie der Rest dieser
	// Datei: processJS bleibt nil, asset.Store.enqueueEvent bleibt
	// nil-sicher (State-Changes funktionieren unverändert, nur ohne
	// Event-Zustellung), Outbox-Relay/TriggerListener werden unten gar
	// nicht erst gestartet.
	var processJS jetstream.JetStream
	// Der Stream kann beim Start (noch) scheitern, z. B. ohne NATS-Quorum: dann weiter versuchen statt die
	// Ereigniszustellung bis zum nächsten Neustart abzuschalten (Review 2026-12-23 F10).
	ensureProcessStream := func() error {
		_, err := outbox.EnsureStream(ctx, processJS, jetstream.StreamConfig{
			Name:     processEventsStreamName,
			Subjects: []string{"omp.asset.>", "omp.process.>", "omp.files.>", "omp.alarm.>", "omp.ingest.>"},
			MaxAge:   processEventsRetention,
			Storage:  jetstream.FileStorage,
			// Gleiche Replikationstiefe wie OMP_LOGS/der 3-Knoten-NATS-
			// Cluster selbst (D14) — Domain-Events überleben denselben
			// Knotenausfall wie der Rest der Control-Plane.
			Replicas: 3,
		})
		return err
	}
	if nc != nil {
		events.SetPublisher(nc)
		processJS, err = jetstream.New(nc)
		if err != nil {
			slog.Error("process: jetstream init failed, continuing without domain event delivery", "error", err)
			processJS = nil
		}
	}

	// mTLS Orchestrator↔Nodes (UMSETZUNG.md D3, ARCHITECTURE.md §4.6) —
	// opt-in über cfg.MTLSEnabled, Default aus. Ein nicht erreichbares
	// Zertifikat bei aktiviertem mTLS ist ein harter Fehler (ähnlich
	// Postgres oben): mit OMP_MTLS_ENABLED=true, aber kaputter Cert-
	// Konfiguration still auf Klartext zurückzufallen wäre die
	// gefährlichere Variante (sieht sicher aus, ist es nicht). Die
	// NMOS-Registry-Verbindung (Poller unten) war hier bei D3 bewusst
	// ausgeklammert — seit UMSETZUNG.md D16 eigenständig über
	// cfg.RegistryTLSEnabled/mtls.TrustedCAConfig abgedeckt (AMWA
	// BCP-003-01), s. dort.
	nodeTLSConfig, err := mtls.ClientTLSConfig(mtls.Config{
		Enabled:  cfg.MTLSEnabled,
		CertFile: cfg.MTLSCertFile,
		KeyFile:  cfg.MTLSKeyFile,
		CAFile:   cfg.MTLSCAFile,
	})
	if err != nil {
		slog.Error("mtls config failed", "error", err)
		os.Exit(1)
	}
	// Bewusst nur Dial-/Response-Header-Timeout, kein Client.Timeout
	// (Nutzerfund 2026-07-28: das nmos-cpp-Registry-Self-Registrierungs-
	// href zeigte auf eine seit einem Neustart unerreichbare Container-
	// interne IP — der Parameter-Panel-Klick hing daraufhin ~30s an der
	// OS-Standard-TCP-Connect-Timeout, statt zeitnah einen Fehler zu
	// zeigen). Ein Client.Timeout würde dieselbe Deadline auch auf
	// bewusst lang laufende Antworten anwenden (z. B. den MJPEG-Preview-
	// Multipart-Stream-Proxy, handleNodeStreamProxy) und diese nach
	// Ablauf abbrechen — DialContext/ResponseHeaderTimeout begrenzen nur
	// Verbindungsaufbau bzw. Warten auf die erste Antwort, nicht das
	// Lesen eines bereits begonnenen, absichtlich offenen Streams.
	nodeTransport := &http.Transport{
		TLSClientConfig:       nodeTLSConfig,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		ResponseHeaderTimeout: 5 * time.Second,
		// Viele Operatoren/Proxy-Aufrufe pro Node: Go-Default wäre 2 Idle-
		// Verbindungen pro Host (ständiger Neuaufbau unter Last).
		MaxIdleConns:        512,
		MaxIdleConnsPerHost: 128,
		IdleConnTimeout:     90 * time.Second,
	}
	nodeHTTPClient := &http.Client{Transport: nodeauth.Wrap(nodeTransport)}
	if nodeTLSConfig != nil {
		slog.Info("mtls enabled for orchestrator-to-node requests")
	}

	// Orchestrator-Cluster (ARCHITECTURE.md §19.3, UMSETZUNG.md D12) —
	// vor allen Hintergrund-Loops konstruiert, weil deren Aktiv/Passiv-
	// Gating erst mit D12 Teil 3 kommt (bis dahin laufen alle Loops
	// unverändert auf jeder Instanz, s. dortiger Plan). Läuft immer, kein
	// Ein-/Ausschalter wie mTLS: ein Ein-Knoten-Cluster (ClusterPeers
	// leer, ClusterJoin false) ist der heutige Single-Host-Normalfall.
	// Reuse derselben mTLS-Zertifikate/-CA wie Orchestrator↔Node (§4.6)
	// für den Raft-Transport, statt einer zweiten, eigenen PKI-
	// Konfiguration — beide Richtungen sichern dieselbe Vertrauensgrenze
	// (step-ca). HTTPAddr reused OrchestratorURL (D12 Teil 2, s.
	// cluster.Config.HTTPAddr-Doku) statt eines eigenen Feldes.
	clusterFoundingPeers, err := cluster.ParsePeers(cfg.ClusterPeers)
	if err != nil {
		slog.Error("cluster peer config invalid", "error", err, "value", cfg.ClusterPeers)
		os.Exit(1)
	}
	clusterNode, err := cluster.New(cluster.Config{
		NodeID:   cfg.ClusterNodeID,
		RaftAddr: cfg.ClusterRaftAddr,
		HTTPAddr: cfg.OrchestratorURL,
		DataDir:  cfg.ClusterDataDir,
		TLS: mtls.Config{
			Enabled:  cfg.MTLSEnabled,
			CertFile: cfg.MTLSCertFile,
			KeyFile:  cfg.MTLSKeyFile,
			CAFile:   cfg.MTLSCAFile,
		},
		FoundingPeers: clusterFoundingPeers,
		SkipBootstrap: cfg.ClusterJoin,
	})
	if err != nil {
		slog.Error("cluster start failed", "error", err)
		os.Exit(1)
	}
	a.onClose(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := clusterNode.Shutdown(shutdownCtx); err != nil {
			slog.Warn("cluster shutdown failed", "error", err)
		}
	})
	slog.Info("cluster started", "node_id", cfg.ClusterNodeID, "raft_addr", cfg.ClusterRaftAddr, "founding_peers", len(clusterFoundingPeers), "skip_bootstrap", cfg.ClusterJoin)

	// NMOS-Registry-TLS (AMWA BCP-003-01, UMSETZUNG.md D16) — eigener
	// Opt-in-Schalter statt cfg.MTLSEnabled mitzubenutzen: die Registry-
	// Verbindung ist reines Server-TLS (Query-/Registration-API prüft
	// keine Client-Zertifikate), kein eigenes Orchestrator-Zertifikat
	// nötig, s. mtls.TrustedCAConfig. Bei RegistryURL=http://... bleibt
	// registryTLSConfig ungenutzt (Go's http.Transport ignoriert
	// TLSClientConfig für Klartext-Requests) — Default-Verhalten
	// unverändert, solange OMP_REGISTRY_TLS_ENABLED nicht gesetzt ist.
	registryTLSConfig, err := mtls.TrustedCAConfig(cfg.RegistryTLSEnabled, cfg.RegistryTLSCAFile)
	if err != nil {
		slog.Error("registry tls config failed", "error", err)
		os.Exit(1)
	}
	registryHTTPClient := &http.Client{Transport: &http.Transport{
		TLSClientConfig:       registryTLSConfig,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		ResponseHeaderTimeout: 5 * time.Second,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
	}}
	if registryTLSConfig != nil {
		slog.Info("tls enabled for orchestrator-to-registry requests")
	}

	store := registry.NewStore()
	graphSvc := graph.NewService(store, is05.NewClient(nodeHTTPClient), hub, logPublisher)
	// Probleme der Nodes, dazu die gemessene Überschreitung des Rechenzeit-Budgets (Text ohne laufende Zahlen).
	graphSvc.SetProblems(func(id string) []problems.Problem {
		list := problemTracker.Get(id)
		for _, w := range portTracker.Overloaded(id) {
			list = append(slices.Clone(list), problems.Problem{Message: fmt.Sprintf("Rechenzeit über dem Budget (%s, %.0f ms je Verarbeitungsschritt): Bild oder Ton kommt verspätet oder fehlt. Weniger rechenaufwendig einstellen, Last des Hosts prüfen.", w.Name, w.BudgetMs)})
		}
		return list
	})
	graphSvc.SetLosses(portTracker.Lost)

	registryClient := registry.NewClient(cfg.RegistryURL, registryHTTPClient)
	poller := registry.NewPoller(registryClient, store)
	poller.HealthTracker = healthTracker
	poller.HealthStaleAfter = healthStaleAfter
	poller.OnChange = func(eventType string, node registry.NodeView) {
		// S1 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md): hält den
		// Graph-Edge-Cache bei Node-Zu-/Abgang aktuell, statt bis zum
		// nächsten periodischen Reconcile (graph.ReconcileInterval) zu
		// warten — node.added/node.removed sind die einzigen für den
		// Cache relevanten Event-Typen (s. Service.HandleNodeEvent).
		graphSvc.HandleNodeEvent(ctx, eventType, node)

		data, err := json.Marshal(node)
		if err != nil {
			slog.Warn("failed to marshal node for event", "error", err)
			return
		}
		hub.Broadcast(sse.Event{Type: eventType, Data: data})
	}
	if cfg.RegistrySubscribe {
		registryClient.Subscribe(ctx)
	}
	go poller.Run(ctx)
	graphSvc.SetMemory(graph.SQLMemory{DB: database})
	go graphSvc.Run(ctx)
	layoutStore := layouts.NewStore(database)
	snapshotSvc := snapshots.NewService(store, graphSvc, snapshots.NewStore(database), nodeHTTPClient)

	a.systemSettingsStore = systemSettingsStore
	a.startupSkipped = startupSkipped
	a.retentionRunner = retentionRunner
	a.logRotator = logRotator
	a.logPublisher = logPublisher
	a.logStore = logStore
	a.timelineStore = timelineStore
	a.processJS = processJS
	a.ensureProcessStream = ensureProcessStream
	a.nodeTransport = nodeTransport
	a.nodeHTTPClient = nodeHTTPClient
	a.clusterNode = clusterNode
	a.store = store
	a.graphSvc = graphSvc
	a.registryClient = registryClient
	a.poller = poller
	a.layoutStore = layoutStore
	a.snapshotSvc = snapshotSvc
	a.cfg = cfg // samt gespeicherter Überschreibungen
}

// startLauncher: Launcher samt Tokens und Ereignissen der Host-Agents.
func (a *app) startLauncher() {
	cfg := a.cfg
	ctx := a.ctx
	hub := a.hub
	remoteReconcile := a.remoteReconcile
	nc := a.nc
	database := a.database
	systemSettingsStore := a.systemSettingsStore
	clusterNode := a.clusterNode
	store := a.store
	registryClient := a.registryClient
	catalog, err := launcher.LoadCatalog(cfg.CatalogPath)
	if err != nil {
		slog.Warn("failed to load instance launcher catalog, GUI-Launch bleibt leer", "path", cfg.CatalogPath, "error", err)
		catalog = nil
	}
	// launcherNATS bleibt nil, wenn die initiale NATS-Verbindung (oben)
	// fehlschlug — Remote-Hosts sind dann nicht ansprechbar
	// (ErrRemoteUnavailable), rein lokaler Betrieb (UMSETZUNG.md C8)
	// funktioniert unverändert (gleiche Degradations-Linie wie der Rest
	// des NATS-Einsatzes hier, s. Kommentar bei eventbus.Connect oben).
	var launcherNATS launcher.NATSRequester
	if nc != nil {
		launcherNATS = natsRequester{nc: nc}
	}
	launcherSvc := launcher.New(catalog, cfg.RegistryURL, cfg.NodeNatsURL, launcher.NewStore(database), hub, launcherNATS, launcher.NewCatalogStore(database))
	// Fremdfunktionen (Katalogfeld foreign): Zustandsweg /state über config/export und config/import (internal/foreignstate).
	if fs, err := foreignstate.New(func() []string {
		var targets []string
		for _, in := range launcherSvc.List() {
			if in.WebPort > 0 && launcherSvc.StateSync(in) {
				targets = append(targets, in.WebTarget())
			}
		}
		return targets
	}); err != nil {
		slog.Warn("foreignstate: nicht gestartet", "error", err)
	} else {
		registryClient.SetAPIBaseResolver(func(instanceID string) string {
			if in, ok := launcherSvc.Get(instanceID); ok && in.WebPort > 0 && launcherSvc.StateSync(in) {
				return fs.BaseURL(in.WebTarget())
			}
			return ""
		})
	}
	launcherSvc.MxlHistoryMs = mxlHistorySource(systemSettingsStore, cfg.MxlHistoryMs)
	nodeSettingsStore := launcher.NewNodeSettingsStore(database)
	// ARCHITECTURE.md §24.1, UMSETZUNG.md C16: OMP_ORCHESTRATOR_URL für
	// jede lokal gestartete Instanz — Control-Plane-Nodes nutzen sie,
	// um sich ein Service-Token zu holen und den generischen Proxy
	// statt eines direkten Node-zu-Node-Zugriffs anzusprechen.
	launcherSvc.SetOrchestratorURL(cfg.OrchestratorURL)
	// Kapitel 48: Dienst-Token für das Dienst-Gateway (bleibt über Neustarts gleich, damit weiterlaufende Nodes gültig bleiben).
	serviceToken, err := loadServiceToken(filepath.Dir(cfg.JWTSecretFile))
	if err != nil {
		slog.Error("service token unavailable", "error", err)
		os.Exit(1)
	}
	launcherSvc.SetServiceToken(serviceToken)
	// Audit 2026-10-23 B1: Node-API-Token (s. internal/nodeauth). Aus dem gemeinsamen JWT-Geheimnis abgeleitet, damit alle Orchestrator-
	// Instanzen des Clusters dasselbe Token kennen; OMP_NODE_API_TOKEN überschreibt (z. B. um es mit extern gestarteten Nodes zu teilen).
	// Muss vor RestoreLocal stehen: die dort gestarteten Nodes bekommen es in ihre Umgebung.
	// Review 2026-11-27 B6: mit OMP_AUTH_SECRET_WRAP_KEY_FILE liegen die Geheimnisse verschlüsselt in der Datenbank.
	secretBox, err := auth.LoadSecretBox(os.Getenv(auth.WrapKeyEnv))
	if err != nil {
		slog.Error("secret wrap key unusable", "error", err)
		os.Exit(1)
	}
	jwtSecret := []byte(cfg.JWTSecret)
	if cfg.JWTSecret == "" {
		jwtSecret, err = auth.LoadOrCreateSharedSecret(database, cfg.JWTSecretFile, secretBox)
		if err != nil {
			slog.Error("jwt secret setup failed", "error", err)
			os.Exit(1)
		}
	}
	nodeAPIToken := os.Getenv(nodeauth.Env)
	if nodeAPIToken == "" {
		nodeAPIToken = nodeauth.Derive(jwtSecret)
	}
	launcherSvc.SetNodeAPIToken(nodeAPIToken)
	launcherSvc.SetLaunchSecretKey(jwtSecret)
	nodeauth.SetToken(nodeAPIToken)
	// Review 2026-11-27 B3: auf Wunsch ein Token je Host. Wirkt für ab jetzt gestartete Instanzen; bereits laufende
	// behalten ihr altes Token und müssen nach dem Umschalten neu gestartet werden.
	if os.Getenv(nodeauth.ScopeEnv) == "host" {
		launcherSvc.SetNodeTokenScope(func(hostID string) string { return nodeauth.DeriveHost(jwtSecret, hostID) }, nodeauth.DerivePeer(jwtSecret))
		nodeauth.SetResolver(nodeauth.HostResolver(jwtSecret, func() []nodeauth.Target {
			hostOf := map[string]string{}
			for _, inst := range launcherSvc.List() {
				hostOf[inst.ID] = inst.HostID
			}
			var targets []nodeauth.Target
			for _, view := range store.List() {
				// Extern gestartete Nodes (ohne Instanz) bekommen weiter das Plattform-Token.
				if hostID, ok := hostOf[view.InstanceID]; ok && view.APIBaseURL != "" {
					targets = append(targets, nodeauth.Target{BaseURL: view.APIBaseURL, HostID: hostID})
				}
			}
			return targets
		}))
		slog.Info("node api token scope: one token per host")
	}
	nodeauth.SetExtraHosts(strings.Split(os.Getenv("OMP_NODE_API_TOKEN_HOSTS"), ","))
	// Nach Neustart/Reboot die zuvor laufenden Instanzen wieder starten (lokale hier, Instanzen auf
	// Host-Agents vom Cluster-Leader, s. unten).
	launcherSvc.RestoreLocal()
	// Kapitel 29: einstellbare Node-Optionen (Schema aus node-options.json neben dem Katalog,
	// Werte aus Postgres). Fehlt die Datei, bleibt alles wie früher.
	nodeOptionStore := nodeoptions.NewStore(database)
	if schema, serr := nodeoptions.LoadFile(filepath.Join(filepath.Dir(cfg.CatalogPath), "node-options.json")); serr == nil {
		launcherSvc.SetNodeOptions(schema, nodeOptionStore)
	} else if !errors.Is(serr, os.ErrNotExist) {
		slog.Error("node-optionen: node-options.json ungültig — Optionen deaktiviert", "error", serr)
	}
	// Kapitel 14 Teil 2 (docs/END-GOAL-FEATURES.md §14.3b): periodisches
	// Pro-Instanz-Sampling (CPU%/RSS aus /proc) für lokal laufende
	// Instanzen — das Orchestrator-seitige Gegenstück zum Host-Agent-
	// ProcessSampler.
	go launcherSvc.Run(ctx)

	// S3 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md): Remote-Parität für
	// Instanzen — der Host-Agent meldet ein unerwartetes Prozessende auf
	// omp.host.<hostId>.events (host-agent/internal/commands.
	// Executor.publishExit), der Launcher behandelt es wie das lokale
	// cmd.Wait()-Ende (gleiche Crash-Loop-Bremse, gleiches
	// instance.restarted-Event, s. Launcher.HandleRemoteExit). Eigene
	// Subscription statt eventbus.Connect-Erweiterung (oben, vor
	// launcherSvc' Konstruktion aufgerufen) — HandleRemoteExit existiert
	// erst ab hier. Der generische "omp.>"-Passthrough oben leitet diese
	// Nachrichten zusätzlich als rohes SSE-Event weiter (harmlos, die UI
	// kennt den Typ nicht und ignoriert ihn) — keine doppelte
	// Geschäftslogik, nur ein zweiter, unabhängiger Konsument derselben
	// NATS-Nachricht.
	//
	// D12 Teil 3 (ARCHITECTURE.md §19.3 Punkt 5/6): Leader-gated
	// (subscribeWhileLeader) — jede Cluster-Instanz abonniert denselben
	// Broadcast-Subject, ohne dieses Gating hätte jede unabhängig ihre
	// eigene, rein lokale Crash-Loop-Zählung geführt und unabhängig
	// doppelt neu gestartet/failover-befördert (echter, bei der
	// Teil-3-Analyse gefundener Multi-Instanz-Bug, s.
	// docs/decisions.md Nachtrag 149 — der lokale os/exec-Supervise-Pfad
	// braucht dieses Gating NICHT: nur der Prozess, der ein Kind selbst
	// geforkt hat, kann dessen Ende überhaupt beobachten, das ist
	// bereits von Natur aus single-owner).
	reconcileFn := func(hostID string, running []string) {
		if !clusterNode.IsLeader() { // wie HandleRemoteExit: nur der Leader führt Crash-Zähler und startet neu
			return
		}
		launcherSvc.RetryPendingStops(hostID) // der Host ist wieder da: vorgemerkte Stops nachholen
		if running != nil {                   // nil = älterer Agent ohne die Liste
			launcherSvc.ReconcileRemote(hostID, running)
		}
	}
	remoteReconcile.Store(&reconcileFn)
	if nc != nil {
		go subscribeWhileLeader(ctx, clusterNode, nc, "omp.host.*.events", func(msg *nats.Msg) {
			hostID, ok := hostIDFromEventsSubject(msg.Subject)
			if !ok {
				return
			}
			// Eigene Goroutine je Ereignis: HandleRemoteExit wartet den Neustart-Backoff ab und schickt dann ein
			// Start-Kommando (bis remoteCommandTimeout). Im NATS-Callback liefe das streng nacheinander — fallen auf
			// einem Host viele Instanzen zugleich aus, käme die letzte erst nach Minuten wieder, und Ereignisse
			// anderer Hosts stauten sich dahinter.
			data := append([]byte(nil), msg.Data...)
			safego.Go("launcher.HandleRemoteExit", func() { launcherSvc.HandleRemoteExit(hostID, data) })
		})
	}

	a.launcherNATS = launcherNATS
	a.launcherSvc = launcherSvc
	a.nodeSettingsStore = nodeSettingsStore
	a.serviceToken = serviceToken
	a.secretBox = secretBox
	a.jwtSecret = jwtSecret
	a.nodeOptionStore = nodeOptionStore
}
