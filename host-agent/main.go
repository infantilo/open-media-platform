// omp-host-agent (ARCHITECTURE.md §18, UMSETZUNG.md D6): meldet einen
// Host über ein einmaliges Bootstrap-Token beim Orchestrator an,
// veröffentlicht danach periodisch CPU/RAM-Telemetrie über NATS
// (omp.host.<hostId>.metrics) und führt Start-/Stop-Kommandos für
// Node-Instanzen auf diesem Host aus (omp.host.<hostId>.cmd, §18.5,
// D6 Teil 2 — internal/commands). Kein NMOS-Node selbst (§18.1:
// "produziert/konsumiert keine Medien, kein IS-12/14-Descriptor").
//
// **Scope-Entscheidungen** (dokumentiert, s. docs/decisions.md D6 Teil
// 1/2): kein mTLS-Zertifikats-Bootstrap über step-ca (§18.3 Punkt 3) —
// das Bootstrap-Token bleibt die Zugriffskontrolle für die
// Registrierung. Die eigentliche Sicherheitsgrenze für den
// Kommandokanal ist der **agent-lokale Katalog** (internal/catalog):
// ein Start-Kommando kann nur einen dort freigegebenen Node-Typ
// auslösen, nie einen beliebigen Befehl — dieselbe Grenze wie beim
// lokalen Orchestrator-Launcher (C8), nur pro Host statt zentral.
//
// Telemetrie/Kommandokanal (NATS) selbst können seit ARCHITECTURE.md
// §20.4 optional per mTLS verschlüsselt werden (OMP_NATS_TLS_ENABLED,
// s. loadNatsTLSConfig unten + `make nats-tls-up`) — Default weiterhin
// **aus** (Klartext wie zuvor), additiv wie überall sonst im Projekt.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"github.com/infantilo/openmediaplatform/jobwire/clocksync"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/infantilo/openmediaplatform/host-agent/internal/catalog"
	"github.com/infantilo/openmediaplatform/host-agent/internal/commands"
	"github.com/infantilo/openmediaplatform/host-agent/internal/jobs"
	"github.com/infantilo/openmediaplatform/host-agent/internal/microsvc"
	"github.com/infantilo/openmediaplatform/host-agent/internal/state"
	"github.com/infantilo/openmediaplatform/host-agent/internal/telemetry"
	"github.com/infantilo/openmediaplatform/jobwire"
	"github.com/infantilo/openmediaplatform/nodeoptions"
)

// defaultNatsURL zeigt auf den per `make up` gestarteten Drei-Knoten-
// NATS-Cluster (ARCHITECTURE.md §19.3 Punkt 7, UMSETZUNG.md D14) —
// dieselbe Adressliste/Konstante wie orchestrator/internal/config
// (eigenständige Go-Module, bewusste kleine Duplikation, gleiches Muster
// wie der Rest des projektweiten Wire-Formats). `nats.Connect` teilt die
// kommagetrennte Liste selbst auf.
const defaultNatsURL = "nats://localhost:4222,nats://localhost:4223,nats://localhost:4224"

// defaultCatalogPath sucht den Katalog des OMP-Repos, wenn
// OMP_HOST_AGENT_CATALOG_PATH nicht gesetzt ist: <Binary-Verzeichnis>/../deploy/
// catalog.json (Binary liegt in bin/) bzw. ./deploy/catalog.json. Ohne Katalog
// lehnt der Agent jeden Start-Befehl mit "unknown catalog type" ab — ein
// leerer Katalog ist nur gewollt, wenn man ihn ausdrücklich so konfiguriert
// (dann Variable auf einen nicht existierenden Pfad ist ein Fehler; leer
// bleibt der Rückfall, falls nichts gefunden wird).
func defaultCatalogPath() string {
	var cands []string
	if exe, err := os.Executable(); err == nil {
		cands = append(cands, filepath.Join(filepath.Dir(exe), "..", "deploy", "catalog.json"))
	}
	cands = append(cands, filepath.Join("deploy", "catalog.json"))
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	return ""
}

// advertiseHost liefert die IP, unter der dieser Host für den Orchestrator
// erreichbar ist: OMP_HOST_AGENT_ADVERTISE_HOST, sonst die ausgehende Adresse
// Richtung Orchestrator (UDP-"Connect" sendet nichts). Läuft der Orchestrator
// auf demselben Rechner (Loopback), bleibt es beim Node-Default 127.0.0.1 ("").
func advertiseHost(orchestratorURL string) string {
	if v := os.Getenv("OMP_HOST_AGENT_ADVERTISE_HOST"); v != "" {
		return v
	}
	u, err := url.Parse(orchestratorURL)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	if ip := net.ParseIP(u.Hostname()); (ip != nil && ip.IsLoopback()) || u.Hostname() == "localhost" {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	c, err := net.Dial("udp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return ""
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok && !a.IP.IsLoopback() {
		return a.IP.String()
	}
	return ""
}

func envOr(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

// requireCommandKey: nur ein ausdrückliches „false“ (oder 0) lässt unsignierte Kommandos zu; leer oder unlesbar nicht.
func requireCommandKey(value string) bool {
	v, err := strconv.ParseBool(value)
	return err != nil || v
}

func envBool(key string) bool {
	v, _ := strconv.ParseBool(os.Getenv(key))
	return v
}

// loadNatsTLSConfig baut die *tls.Config für eine mTLS-gesicherte
// NATS-Verbindung (ARCHITECTURE.md §20.4 Restlücke "NATS-
// Verschlüsselung") — liefert (nil, nil), solange
// OMP_NATS_TLS_ENABLED nicht gesetzt ist, dann verbindet nats.Connect
// unten unverändert per Klartext. Eigene, kleine Kopie von
// orchestrator/internal/mtls.ClientTLSConfig statt eines Imports über
// die Modulgrenze hinweg (host-agent ist ein eigenständiges Go-Modul,
// gleiches "bewusste Duplikation"-Muster wie defaultNatsURL oben und
// wie orchestrator/internal/mtls' eigene Moduldoku es für den
// Node-seitigen Fall bereits beschreibt). Zertifikat ist bewusst EIN
// geteiltes "nats-client"-Zertifikat für Orchestrator/host-agent/jede
// Rust-Node-Instanz (Scope-Vereinfachung, keine echte Pro-Instanz-
// Identität), nicht ein host-agent-eigenes.
func loadNatsTLSConfig() (*tls.Config, error) {
	if enabled, _ := strconv.ParseBool(envOr("OMP_NATS_TLS_ENABLED", "false")); !enabled {
		return nil, nil
	}
	certFile := envOr("OMP_NATS_TLS_CERT_FILE", "../.run/mtls/nats-client.crt")
	keyFile := envOr("OMP_NATS_TLS_KEY_FILE", "../.run/mtls/nats-client.key")
	caFile := envOr("OMP_NATS_TLS_CA_FILE", "../.run/mtls/root_ca.crt")

	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("nats tls: load client cert/key: %w", err)
	}
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("nats tls: read CA file: %w", err)
	}
	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("nats tls: no valid certificates found in %s", caFile)
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      caPool,
		MinVersion:   tls.VersionTLS12,
	}, nil
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	// Audit 2026-10-23 M1: TAI-Versatz setzen und die Uhr stellen, wenn kein Zeitdienst es tut (braucht CAP_SYS_TIME, sonst nur Meldung).
	go clocksync.Run(context.Background(), clocksync.ConfigFromEnv())

	orchestratorURL := envOr("OMP_ORCHESTRATOR_URL", "http://localhost:8000")
	registryURL := envOr("OMP_REGISTRY_URL", "http://127.0.0.1:8010")
	natsURL := envOr("OMP_NATS_URL", defaultNatsURL)
	statePath := envOr("OMP_HOST_AGENT_STATE_FILE", ".omp-host-agent-state.json")
	catalogPath := envOr("OMP_HOST_AGENT_CATALOG_PATH", defaultCatalogPath())
	// Registrierte Node-Adressen müssen für den Orchestrator erreichbar sein:
	// Nodes melden sich mit OMP_HOST (Default 127.0.0.1) in der NMOS-Registry,
	// der Orchestrator-Proxy ruft diese Adresse auf — auf einem entfernten Host
	// ergäbe das 502 (Nutzerfund 2026-10-11). Kinder erben die Umgebung des
	// Agents (commands.buildEnv), also hier einmal setzen.
	if _, set := os.LookupEnv("OMP_HOST"); !set {
		if h := advertiseHost(orchestratorURL); h != "" {
			os.Setenv("OMP_HOST", h)
			slog.Info("node advertise host", "OMP_HOST", h)
		}
	}
	ioPortsPath := envOr("OMP_HOST_AGENT_IO_PORTS_PATH", "")
	// Netzwerk-Interface für die Bandbreiten-Telemetrie (Nutzerauftrag
	// 2026-09-02; seit 2026-10-07 automatisch): leer/"auto" = Interface der
	// Default-Route, Name = dieses Interface, "off" = aus (Sample.Net nil).
	netIface := telemetry.ResolveNetIface(envOr("OMP_HOST_AGENT_NET_IFACE", ""))
	// GPU-Telemetrie (Nutzerauftrag 2026-09-17; seit 2026-10-01 automatisch):
	// ohne OMP_HOST_AGENT_GPU_INDEX werden alle vom Treiber gemeldeten GPUs
	// als Pool gemessen — ist keine da (kein nvidia-smi), bleibt Sample.Gpu
	// nil ("nicht gemessen"). Zahl = nur diese GPU, "off" = aus.
	gpuIndex, gpuEnabled, gpuErr := telemetry.ParseGPUSpec(envOr("OMP_HOST_AGENT_GPU_INDEX", ""))
	if gpuErr != nil {
		slog.Error("invalid OMP_HOST_AGENT_GPU_INDEX", "error", gpuErr)
		os.Exit(1)
	}
	telemetryInterval := 5 * time.Second

	cat, err := catalog.Load(catalogPath)
	if err != nil {
		slog.Error("catalog load failed", "path", catalogPath, "error", err)
		os.Exit(1)
	}
	slog.Info("catalog loaded", "path", catalogPath, "entries", len(cat))
	bridgeCaps := telemetry.DetectBridgeCaps(func(nodeType string) string {
		if e, ok := catalog.Find(cat, nodeType); ok && len(e.Command) > 0 {
			return e.Command[0]
		}
		return ""
	}, telemetry.LibraryFound("libmxl-fabrics"))
	slog.Info("bridge capabilities", "fabrics", bridgeCaps.Fabrics, "st2110", bridgeCaps.ST2110, "aes67", bridgeCaps.AES67, "srt", bridgeCaps.SRT)

	// I/O-Karten-Inventar (ARCHITECTURE.md §6.1 Erweiterung 2026-07-10,
	// UMSETZUNG.md D13) — nur beim allerersten Registrieren gebraucht
	// (s. Aufrufstelle unten), hier schon geladen, damit ein falscher
	// Pfad den Agent-Start sofort sichtbar abbricht statt erst beim
	// ersten Registrierungsversuch.
	ioPorts, err := loadIOPorts(ioPortsPath)
	if err != nil {
		slog.Error("io ports load failed", "path", ioPortsPath, "error", err)
		os.Exit(1)
	}
	if ioPortsPath != "" {
		slog.Info("io port inventory loaded", "path", ioPortsPath, "ports", len(ioPorts))
	}

	hostname, err := os.Hostname()
	if err != nil {
		slog.Error("hostname lookup failed", "error", err)
		os.Exit(1)
	}
	label := envOr("OMP_HOST_AGENT_LABEL", hostname)

	st, registered, err := state.Load(statePath)
	if err != nil {
		slog.Error("state load failed", "path", statePath, "error", err)
		os.Exit(1)
	}

	if !registered {
		token := os.Getenv("OMP_HOST_AGENT_BOOTSTRAP_TOKEN")
		if token == "" {
			slog.Error("not registered yet and OMP_HOST_AGENT_BOOTSTRAP_TOKEN is unset — obtain a token via POST /api/v1/admin/hosts/bootstrap-tokens")
			os.Exit(1)
		}
		hostID, cmdKey, err := register(orchestratorURL, token, label, hostname, ioPorts)
		if err != nil {
			slog.Error("registration failed", "error", err)
			os.Exit(1)
		}
		st = state.State{HostID: hostID, Label: label, CmdKey: cmdKey}
		if err := state.Save(statePath, st); err != nil {
			slog.Error("state save failed", "path", statePath, "error", err)
			os.Exit(1)
		}
		slog.Info("registered", "host_id", st.HostID, "label", label)
	} else {
		slog.Info("already registered, resuming telemetry", "host_id", st.HostID, "label", st.Label)
	}

	natsTLSConfig, err := loadNatsTLSConfig()
	if err != nil {
		slog.Error("nats tls config failed", "error", err)
		os.Exit(1)
	}
	natsOpts := []nats.Option{
		nats.Name("omp-host-agent"),
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
	}
	if natsTLSConfig != nil {
		natsOpts = append(natsOpts, nats.Secure(natsTLSConfig))
	}
	nc, err := nats.Connect(natsURL, natsOpts...)
	if err != nil {
		slog.Error("nats connect failed", "error", err)
		os.Exit(1)
	}
	defer nc.Close()

	// Nodes bekommen die Node-Zugangsdaten (OMP_NODE_NATS_URL), nicht die des Agents.
	executor := commands.NewExecutor(cat, registryURL, envOr("OMP_NODE_NATS_URL", natsURL), orchestratorURL, st.HostID, nc)
	// Zustand (Kommandoschlüssel) und Katalog (bestimmt, was gestartet wird) sind für Dateioperationen tabu.
	catalogDir := ""
	if catalogPath != "" {
		catalogDir = filepath.Dir(catalogPath)
	}
	executor.SetProtectedPaths(statePath, catalogDir, envOr("OMP_HOST_AGENT_SECRETS_DIR", filepath.Join(filepath.Dir(statePath), "secrets")))
	// Kapitel 29: agent-lokales Optionsschema (Sicherheitsgrenze: der Host entscheidet, welche
	// Variablen der Orchestrator pro Node-Typ setzen darf). Fehlt die Datei, bleibt alles wie früher.
	optionsPath := envOr("OMP_HOST_AGENT_NODE_OPTIONS", filepath.Join(filepath.Dir(catalogPath), "node-options.json"))
	if catalogPath != "" {
		if schema, err := nodeoptions.LoadFile(optionsPath); err == nil {
			executor.SetNodeOptions(schema)
			slog.Info("node options loaded", "path", optionsPath, "types", len(schema))
		} else if !os.IsNotExist(err) {
			slog.Error("node-options.json invalid — options disabled on this host", "path", optionsPath, "error", err)
		}
	}
	// System-Update auf diesem Host (docs/entwuerfe/ENTWURF-SYSTEM-UPDATE.md): der
	// Agent prüft Pakete mit seinem EIGENEN Vertrauensanker. Ohne
	// Schlüsseldatei lehnt er jedes Paket ab.
	if selfPath, err := os.Executable(); err == nil {
		executor.SetUpdateConfig(commands.UpdateConfig{
			KeyFile:       envOr("OMP_UPDATE_PUBKEY_FILE", filepath.Join(filepath.Dir(statePath), "update-trusted.pub")),
			AllowUnsigned: strings.EqualFold(envOr("OMP_UPDATE_ALLOW_UNSIGNED", "false"), "true"),
			SelfPath:      selfPath,
			Dir:           envOr("OMP_UPDATE_DIR", filepath.Join(filepath.Dir(statePath), "updates")),
		})
	}
	// Importierte Microservices (Kap. 85): Installationen, Vertrauensanker und Allowlist der Vertrauens-Erweiterungen
	// liegen agent-lokal. OMP_MICROSERVICE_ALLOW: Kommaliste aus mxlAccess,mediaRead,hostNetwork,extraPort,dataDir
	// (Standard: alle; "none" = keine).
	if ms, err := microsvc.NewStore(envOr("OMP_MICROSERVICE_DIR", filepath.Join(filepath.Dir(statePath), "microservices")),
		microsvc.ParseAllow(os.Getenv("OMP_MICROSERVICE_ALLOW"))); err == nil {
		if f := os.Getenv("OMP_MICROSERVICE_PUBKEY"); f != "" { // optional: Verteilschlüssel vorab per Konfiguration
			if terr := ms.TrustKey(f); terr != nil {
				slog.Warn("OMP_MICROSERVICE_PUBKEY not applied", "error", terr)
			}
		}
		executor.SetMicroservices(ms)
		slog.Info("microservice store ready", "dir", ms.Dir(), "installed", len(ms.List()))
	} else {
		slog.Warn("microservice store unavailable — imported microservices disabled on this host", "error", err)
	}
	// Job-Ausführung (ffmpeg/ffprobe im Auftrag des Orchestrators, docs/entwuerfe/ENTWURF-FFMPEG-HOSTWAHL.md): nur mit tools.json
	// neben dem Katalog — der Host entscheidet, was und wo ausgeführt werden darf.
	toolsPath := envOr("OMP_HOST_AGENT_TOOLS", filepath.Join(filepath.Dir(catalogPath), "tools.json"))
	if catalogPath != "" {
		if jc, err := jobs.LoadFile(toolsPath); err == nil {
			jr := jobs.NewRunner(jc, st.HostID, envOr("OMP_HOST_AGENT_JOBS_DIR", filepath.Join(filepath.Dir(statePath), "jobs")), nc)
			if n := jr.CleanupStale(); n > 0 {
				slog.Warn("orphaned job processes from a previous agent run were terminated", "count", n)
			}
			executor.SetJobs(jr)
			go jr.Probe()
			slog.Info("job execution enabled", "path", toolsPath, "tools", len(jc.Tools), "roots", jc.JobRoots)
		} else if !os.IsNotExist(err) {
			slog.Error("tools.json invalid — job execution disabled on this host", "path", toolsPath, "error", err)
		}
	}
	cmdSubject := fmt.Sprintf("omp.host.%s.cmd", st.HostID)
	secretsDir := envOr("OMP_HOST_AGENT_SECRETS_DIR", filepath.Join(filepath.Dir(statePath), "secrets"))
	if abs, err := filepath.Abs(secretsDir); err == nil {
		secretsDir = abs // die Nodes laufen in einem anderen Verzeichnis
	}
	gate := &commands.Gate{
		RequireKey:         requireCommandKey(os.Getenv("OMP_HOST_AGENT_REQUIRE_KEY")),
		AllowNATSProvision: envBool("OMP_HOST_AGENT_ALLOW_NATS_PROVISION"),
		EncryptedTransport: natsTLSConfig != nil,
		Verifier:           jobwire.NewVerifier(st.CmdKey),
		Persist: func(key string) error {
			st.CmdKey = key
			return state.Save(statePath, st)
		},
	}
	executor.SetSecrets(secretsDir, gate.Verifier.Key)
	if reset, _ := strconv.ParseBool(envOr("OMP_HOST_AGENT_RESET_TERM", "false")); reset && st.MaxTerm != 0 {
		// Notausgang: wurde der Raft-Speicher des Orchestrators neu angelegt, beginnen die Amtszeiten wieder bei 1 und der Agent würde jedes
		// Kommando als „früherer Leader“ abweisen. Einmal mit dieser Variable starten, dann wieder ohne.
		slog.Warn("leader term reset on request", "was", st.MaxTerm)
		st.MaxTerm = 0
		_ = state.Save(statePath, st)
	}
	gate.Verifier.SetTerm(st.MaxTerm, func(term uint64) {
		st.MaxTerm = term
		if err := state.Save(statePath, st); err != nil {
			slog.Warn("could not persist the leader term", "error", err)
		}
	})
	switch {
	case st.CmdKey != "":
	case !gate.RequireKey:
		slog.Warn("INSECURE: no command key and OMP_HOST_AGENT_REQUIRE_KEY=false — every NATS participant can start processes on this host")
	case gate.AllowNATSProvision:
		slog.Warn("no command key yet — waiting for the orchestrator to send one over NATS (the first sender wins; remove OMP_HOST_AGENT_ALLOW_NATS_PROVISION afterwards)")
	default:
		slog.Error("no command key — all commands are refused. Register this host again, or start once with OMP_HOST_AGENT_ALLOW_NATS_PROVISION=1")
	}
	var perInstance commands.KeyedQueue
	cmdSub, err := nc.Subscribe(cmdSubject, func(msg *nats.Msg) {
		req, err := commands.DecodeRequest(msg.Data)
		if err != nil {
			_ = msg.Respond(commands.EncodeResponse(commands.Response{OK: false, Error: "invalid request: " + err.Error()}))
			return
		}
		if resp, stop := gate.Admit(msg.Subject, msg.Data, func(k string) string { return msg.Header.Get(k) }, req); stop {
			_ = msg.Respond(commands.EncodeResponse(resp))
			return
		}
		slog.Info("command received", "action", req.Action, "type", req.Type, "instance_id", req.InstanceID, "trace_id", req.TraceID)
		handle := func() {
			resp := executor.Handle(req)
			if !resp.OK {
				slog.Warn("command failed", "action", req.Action, "instance_id", req.InstanceID, "error", resp.Error)
			}
			_ = msg.Respond(commands.EncodeResponse(resp))
		}
		if req.Action == "update" {
			// Download + Prüfung kann Minuten dauern — nicht den
			// Subscription-Callback blockieren (Start/Stop-Kommandos
			// müssen weiter durchkommen).
			go handle()
			return
		}
		if req.InstanceID != "" && (req.Action == "start" || req.Action == "stop" || req.Action == "kill") {
			perInstance.Go(req.InstanceID, handle)
			return
		}
		handle()
	})
	if err != nil {
		slog.Error("command subscribe failed", "subject", cmdSubject, "error", err)
		os.Exit(1)
	}
	defer cmdSub.Unsubscribe()
	slog.Info("listening for commands", "subject", cmdSubject)

	subject := fmt.Sprintf("omp.host.%s.metrics", st.HostID)
	slog.Info("publishing telemetry", "subject", subject, "interval", telemetryInterval)
	if netIface != "" {
		slog.Info("network bandwidth telemetry enabled", "iface", netIface)
	} else {
		slog.Info("network bandwidth telemetry disabled (OMP_HOST_AGENT_NET_IFACE=off or no default route)")
	}
	if gpuEnabled {
		probeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if g, ok := telemetry.TakeGPU(probeCtx, gpuIndex); ok {
			slog.Info("gpu telemetry enabled", "gpus", g.Count, "index", gpuIndex, "vram_bytes", g.MemTotalBytes)
		} else {
			slog.Info("gpu telemetry: keine NVIDIA-GPU erkannt (nvidia-smi fehlt oder meldet keine GPU) — wird bei jedem Tick erneut versucht")
		}
		cancel()
	} else {
		slog.Info("gpu telemetry disabled (OMP_HOST_AGENT_GPU_INDEX=off)")
	}

	// Kapitel 14 Teil 2 (docs/END-GOAL-FEATURES.md §14.3b): additive
	// Pro-Instanz-Messung im selben Tick-Takt wie die Host-Telemetrie —
	// ein eigener ProcessSampler statt Momentwerten, weil CPU% ein Delta
	// über zwei Ticks braucht (s. telemetry.ProcessSampler-Doku).
	procSampler := telemetry.NewProcessSampler()
	ptpService := ptpServiceFromEnv(os.Getenv)

	// Lebenszeichen im Sekundentakt, unabhängig von der (länger messenden) Telemetrie: damit erkennt der Orchestrator
	// einen Host-Ausfall für die Standby-Übernahme nach Sekunden.
	go func() {
		beat := strings.TrimSuffix(subject, ".metrics") + ".beat"
		for range time.Tick(time.Second) {
			if nc.IsConnected() {
				_ = nc.Publish(beat, nil)
			}
		}
	}()
	ticker := time.NewTicker(telemetryInterval)
	defer ticker.Stop()
	// Selbst-Abgrenzung (Kapitel 100 Punkt 3, Standard 30 s): erreicht der Agent den Bus länger als
	// OMP_HOST_AGENT_FENCE_AFTER nicht, beendet er seine Instanzen selbst. Der Orchestrator hat die Rollen dann
	// längst auf einen anderen Host geholt (Failover/Wiederanlauf) — ohne dies sendeten bei einer reinen Trennung
	// vom Steuernetz zwei Instanzen derselben Rolle weiter. Die Frist muss deutlich über der Ausfallerkennung des
	// Orchestrators liegen und kürzer sein als alles, was man an Doppelsendung hinnehmen will.
	fenceAfter := fenceAfterFromEnv(os.Getenv("OMP_HOST_AGENT_FENCE_AFTER"))
	fence := &fencer{after: fenceAfter, busDown: orchestratorReportsBusDown(orchestratorURL)}
	var cpuMeter telemetry.CPUMeter
	// Absichtliches Beenden (SIGTERM/SIGINT) meldet sich per Goodbye-
	// Nachricht ab, damit der Orchestrator es von einem Absturz/
	// Netzausfall unterscheiden kann (telemetry.Sample.Goodbye).
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	for {
		select {
		case <-ticker.C:
		case sig := <-sigCh:
			slog.Info("shutdown requested, sending goodbye", "signal", sig.String())
			executor.ShutdownJobs()
			if payload, err := json.Marshal(telemetry.Sample{Goodbye: true}); err == nil {
				if err := nc.Publish(subject, payload); err != nil {
					slog.Warn("goodbye publish failed", "error", err)
				}
			}
			if err := nc.FlushTimeout(2 * time.Second); err != nil {
				slog.Warn("goodbye flush failed", "error", err)
			}
			return
		}
		if fence.check(time.Now(), nc.IsConnected()) {
			if n := executor.StopAll(); n > 0 {
				slog.Error("orchestrator bus unreachable, instances stopped (self-fencing)", "since", fence.lostSince, "instances", n)
			}
		}
		// Take() blockiert kurz zur CPU%-Messung (s. telemetry.Take) —
		// bewusst deutlich kürzer als telemetryInterval, damit der
		// Tick-Takt nicht spürbar driftet.
		sample, err := telemetry.Take(200*time.Millisecond, netIface)
		if err != nil {
			slog.Warn("telemetry sample failed", "error", err)
			continue
		}

		sample.CPUPercent = cpuMeter.Percent(sample.CPUPercent)
		sample.FenceAfterSeconds = int(fenceAfter / time.Second)

		if gpuEnabled {
			// Eigener, kurzer Timeout statt telemetryInterval: TakeGPU
			// braucht (anders als Take()) kein Sleep-Fenster, ein
			// hängendes nvidia-smi soll trotzdem nicht den Tick blockieren
			// (s. TakeGPU-Doku).
			gpuCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if gpu, ok := telemetry.TakeGPU(gpuCtx, gpuIndex); ok {
				sample.Gpu = &gpu
			}
			cancel()
		}

		// GPU je Prozess: nur wenn eine GPU konfiguriert ist UND pmon lief —
		// sonst bleibt GpuPercent der Instanzen nil ("nicht gemessen").
		var gpuProcs map[int]telemetry.GPUProc
		var parents map[int]int
		if gpuEnabled && sample.Gpu != nil {
			pmonCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if procs, ok := telemetry.TakeGPUProcs(pmonCtx, gpuIndex); ok {
				gpuProcs, parents = procs, telemetry.ParentPIDs()
			}
			cancel()
		}

		sample.Bridges = &bridgeCaps
		running := executor.Instances()
		keepPIDs := make(map[int]bool, len(running))
		sample.RunningInstanceIDs = make([]string, 0, len(running))
		for _, inst := range running {
			sample.RunningInstanceIDs = append(sample.RunningInstanceIDs, inst.InstanceID)
			keepPIDs[inst.PID] = true
			cpu, rss, ok := procSampler.Sample(inst.PID)
			if !ok {
				continue
			}
			is := telemetry.InstanceSample{
				InstanceID: inst.InstanceID,
				CPUPercent: cpu,
				RSSBytes:   rss,
				Outdated:   inst.Outdated,
			}
			if gpuProcs != nil {
				g := telemetry.GPUForTree(gpuProcs, parents, inst.PID)
				is.GpuPercent = &g.SM
				if g.HasFB {
					is.GpuMemBytes = &g.FBBytes
				}
			}
			sample.Instances = append(sample.Instances, is)
		}
		// Auch Instanzen im Anlauf melden: der Orchestrator hält sie sonst für verloren.
		sample.RunningInstanceIDs = append(sample.RunningInstanceIDs, executor.StartingIDs()...)
		procSampler.Prune(keepPIDs)
		sample.Jobs = executor.JobsInfo()
		if c, ok := telemetry.TakeClock(); ok {
			sample.Clock = &c
		}
		if ptpService != nil {
			s := telemetry.TakePTPService(context.Background(), *ptpService)
			sample.PTPService = &s
		}
		sample.Sensors = telemetry.TakeSensors()
		sample.Nics = telemetry.TakeNICs()

		payload, err := json.Marshal(sample)
		if err != nil {
			slog.Warn("telemetry marshal failed", "error", err)
			continue
		}
		if err := nc.Publish(subject, payload); err != nil {
			slog.Warn("telemetry publish failed", "error", err)
		}
	}
}

type ioPort struct {
	PortID    string `json:"portId"`
	CardType  string `json:"cardType"`
	Direction string `json:"direction"`
	Label     string `json:"label,omitempty"`
}

type registerRequest struct {
	Token        string          `json:"token"`
	Label        string          `json:"label"`
	Hostname     string          `json:"hostname"`
	Capabilities json.RawMessage `json:"capabilities"`
	IOPorts      []ioPort        `json:"ioPorts,omitempty"`
}

type registerResponse struct {
	HostID string `json:"hostId"`
	// CommandKey: Schlüssel für signierte Kommandos (leer bei einem Orchestrator aus der Zeit vor der Signatur).
	CommandKey string `json:"commandKey,omitempty"`
}

// loadIOPorts liest das I/O-Karten-Inventar dieses Hosts aus einer
// JSON-Datei (ARCHITECTURE.md §6.1 Erweiterung 2026-07-10, §18.4,
// UMSETZUNG.md D13) — bewusst KONFIGURIERT statt automatisch erkannt:
// herstellerspezifische Laufzeit-Erkennung (z. B. Blackmagic DeckLink
// über dessen SDK) bräuchte echte Hardware zum Testen, die auf der
// Single-Host-Dev-Maschine nicht existiert (UMSETZUNG.md §0 Punkt 7 —
// "nichts einbauen, das nur mit Broadcast-Hardware testbar wäre").
// Gleiches Muster wie catalog.Load: Pfad leer = kein Inventar
// (unverändertes Verhalten vor D13), keine Datei am Pfad ist ein
// Fehler (ein konfigurierter, aber falscher Pfad soll aber nicht still
// ignoriert werden). Eine echte SDK-Erkennung kann diese Datei später
// ersetzen/generieren, ohne das Registrierungs-Wireformat zu ändern.
func loadIOPorts(path string) ([]ioPort, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read io ports file: %w", err)
	}
	var ports []ioPort
	if err := json.Unmarshal(data, &ports); err != nil {
		return nil, fmt.Errorf("parse io ports file: %w", err)
	}
	return ports, nil
}

// register meldet den Host einmalig beim Orchestrator an (§18.3 Punkt
// 3) — capabilities ist bewusst minimal (OS/Arch/CPU-Zahl).
func register(orchestratorURL, token, label, hostname string, ioPorts []ioPort) (hostID, cmdKey string, err error) {
	capabilities, err := json.Marshal(map[string]any{
		"os":     runtime.GOOS,
		"arch":   runtime.GOARCH,
		"numCPU": runtime.NumCPU(),
	})
	if err != nil {
		return "", "", err
	}

	body, err := json.Marshal(registerRequest{Token: token, Label: label, Hostname: hostname, Capabilities: capabilities, IOPorts: ioPorts})
	if err != nil {
		return "", "", err
	}

	resp, err := http.Post(orchestratorURL+"/api/v1/hosts/register", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", "", fmt.Errorf("register: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		return "", "", fmt.Errorf("register: orchestrator returned %s", resp.Status)
	}
	var parsed registerResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", "", fmt.Errorf("register: decode response: %w", err)
	}
	if parsed.HostID == "" {
		return "", "", fmt.Errorf("register: orchestrator did not return a hostId")
	}
	return parsed.HostID, parsed.CommandKey, nil
}

// fenceAfterFromEnv liest OMP_HOST_AGENT_FENCE_AFTER (Go-Dauer, z. B. "90s"). Leer = Standard (30 s), "0" oder "off"
// = aus. Ungültig oder unter 30 s: Standard — eine kürzere Frist beendete die Sendung schon bei einem kurzen Aussetzer.
func fenceAfterFromEnv(v string) time.Duration {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return defaultFenceAfter
	case "0", "off":
		return 0
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < defaultFenceAfter {
		slog.Warn("OMP_HOST_AGENT_FENCE_AFTER invalid (need a duration of at least 30s, or off), using 30s", "value", v)
		return defaultFenceAfter
	}
	return d
}

// ptpServiceFromEnv: Abfrage des PTP-Dienstes (Kap. 115.15), Standard aus.
func ptpServiceFromEnv(get func(string) string) *telemetry.PTPServiceConfig {
	switch strings.ToLower(get("OMP_HOST_AGENT_PTP_SERVICE")) {
	case "on", "1", "true":
	default:
		return nil
	}
	cfg := &telemetry.PTPServiceConfig{Socket: "/var/run/ptp4l"}
	if v := get("OMP_HOST_AGENT_PTP_SOCKET"); v != "" {
		cfg.Socket = v
	}
	if v := get("OMP_HOST_AGENT_PTP_DOMAIN"); v != "" {
		d, err := strconv.Atoi(v)
		if err != nil || d < 0 || d > 255 {
			slog.Warn("OMP_HOST_AGENT_PTP_DOMAIN invalid, using 0", "value", v)
		} else {
			cfg.Domain = d
		}
	}
	slog.Info("ptp service query enabled", "socket", cfg.Socket, "domain", cfg.Domain)
	return cfg
}
