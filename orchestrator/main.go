package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/infantilo/openmediaplatform/jobwire"
	"github.com/infantilo/openmediaplatform/jobwire/clocksync"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/clusterupdate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/kpi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netflows"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netstat"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/operations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/playout"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/portstats"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/probes"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/problems"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/profile"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/uiorigin"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/accessrules"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/alarmacks"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/assetlinks"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/audit"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/backup"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/blackbox"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/catalogdist"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/cluster"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/config"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/consoles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/db"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/directory"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/domainaudit"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/eventbus"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/events"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ffmpegtools"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/foreignstate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/freeze"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/funcdir"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/groups"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/health"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostcmd"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostrestart"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostsoftware"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/housekeeping"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/incidents"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ioports"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/is05"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/layouts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/linetest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/locations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logbus"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/logrotate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/maintenance"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/materialize"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	agentaccessmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/agentaccess"
	audiorulesmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/audiorules"
	cleanupmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/cleanup"
	extsvcmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
	filesmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/files"
	ingestmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/ingest"
	jobsmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/jobs"
	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	playoutmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/playout"
	reviewmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mtls"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxldomains"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeauth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeoptions"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeversions"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/organizations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/outbox"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/profiles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/runtimesettings"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/series"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/snapshots"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sourcetags"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/storagebackends"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/supervisorclient"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/support"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/supportaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/timeline"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/trends"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/updates"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/version"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/why"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
	"github.com/infantilo/openmediaplatform/update"
)

// healthStaleAfter ist der Schwellwert für die NATS-Health-basierte
// Offline-Erkennung (UMSETZUNG.md B4: "~10s"), deutlich unter
// registration_expiry_interval (12s, deploy/nmos/registry.json), damit
// eine tote Node schon als offline markiert wird, bevor die Registry sie
// vollständig entfernt.
const healthStaleAfter = 10 * time.Second

// natsRequester adaptiert *nats.Conn auf launcher.NATSRequester —
// launcher.go bleibt dadurch frei von einer direkten nats.go-
// Abhängigkeit (s. dortiger Paketkommentar, UMSETZUNG.md D6 Teil 2).
type natsRequester struct{ nc *nats.Conn }

// hostSigner signiert Kommandos an Host-Agents (Audit 2026-10-23 B2); gesetzt, sobald die Datenbank bereit ist.
var hostSigner atomic.Pointer[hostcmd.Signer]

func (r natsRequester) RequestBytes(subject string, data []byte, timeout time.Duration) ([]byte, error) {
	if sg := hostSigner.Load(); sg != nil {
		return sg.Request(subject, data, timeout)
	}
	msg, err := r.nc.Request(subject, data, timeout)
	if err != nil {
		return nil, err
	}
	return msg.Data, nil
}

// ioPortAdapter adaptiert *ioports.Store auf workflows.IOPortClaimer —
// reshaped nur GetClaim (ioports.Claim → Klartext-Strings), alle
// anderen Methoden haben identische Signaturen und werden direkt
// durchgereicht (s. Kommentar bei SetIOPortClaimer unten).
type ioPortAdapter struct{ store *ioports.Store }

func (a ioPortAdapter) Claim(cardType, direction, preferredHostID, workflowID, role, instanceID string) (string, string, bool, error) {
	return a.store.Claim(cardType, direction, preferredHostID, workflowID, role, instanceID)
}

func (a ioPortAdapter) UpdateInstanceID(workflowID, role, instanceID string) error {
	return a.store.UpdateInstanceID(workflowID, role, instanceID)
}

func (a ioPortAdapter) Release(workflowID, role string) error {
	return a.store.Release(workflowID, role)
}

func (a ioPortAdapter) GetClaim(workflowID, role string) (hostID, portID string, found bool, err error) {
	c, ok, err := a.store.GetClaim(workflowID, role)
	if err != nil || !ok {
		return "", "", ok, err
	}
	return c.HostID, c.PortID, true, nil
}

func (a ioPortAdapter) ReleasePort(hostID, portID string) error {
	return a.store.ReleasePort(hostID, portID)
}

// hostEventsSubjectPrefix/-Suffix identifizieren die S3-Prozessende-
// Events eines Host-Agent ("omp.host.<hostId>.events") — gleiches
// Muster wie eventbus.go's hostIDFromMetricsSubject, hier lokal statt
// dort, weil der Konsument (launcherSvc.HandleRemoteExit) erst nach
// eventbus.Connect existiert (s. Kommentar bei der Subscription unten).
const (
	hostEventsSubjectPrefix = "omp.host."
	hostEventsSubjectSuffix = ".events"
)

func hostIDFromEventsSubject(subject string) (string, bool) {
	rest, ok := strings.CutPrefix(subject, hostEventsSubjectPrefix)
	if !ok {
		return "", false
	}
	hostID, ok := strings.CutSuffix(rest, hostEventsSubjectSuffix)
	if !ok || hostID == "" {
		return "", false
	}
	return hostID, true
}

// leaderPollInterval ist der Abstand, in dem runWhileLeader/
// subscribeWhileLeader den aktuellen Führungsstatus prüfen (D12 Teil 3,
// ARCHITECTURE.md §19.3 Punkt 6) — in derselben Größenordnung wie die
// übrigen Kontroll-Ticker dieser Datei (placement.EvaluateInterval/
// failoverCheckInterval, je 5s), damit ein Führungswechsel nicht
// spürbar länger braucht, bis der neue Leader die cluster-weiten
// Entscheidungsschleifen übernimmt, als die Schleifen selbst ohnehin
// zum Reagieren bräuchten.
const leaderPollInterval = 2 * time.Second

// processEventsStreamName/processEventsRetention (Kapitel 21 Phase 5
// Teil 1, A8/B9): EIN gemeinsamer JetStream-Stream für alle Domain-
// Events der Process-/Asset-Domäne (heute: B9 Asset-Lifecycle-Events
// über internal/outbox) — gleiches "ein Stream pro Zuverlässigkeits-
// Zweck"-Muster wie logbus.StreamName (OMP_LOGS), aber bewusst NICHT
// über dasselbe "omp.>" wie ein hypothetischer Alles-Stream: würde sich
// mit OMP_LOGS/Host-Metrics-Subjects unnötig überschneiden (doppelte
// Speicherung derselben Nachrichten in zwei Streams). 30 Tage statt
// logbus' 72h-Default: Domain-Events (Asset-Lifecycle, künftige
// Workflow-Trigger) sind niedriges Volumen mit potenziell länger
// nötiger Nachvollziehbarkeit, kein Log-Volumen-Problem.
const (
	processEventsStreamName = "OMP_EVENTS"
	processEventsRetention  = 30 * 24 * time.Hour
)

// runWhileLeader startet fn (typischerweise ein Run(ctx)-Hintergrund-
// Loop wie placement.Engine.Run/workflows.Scheduler.Run/
// workflows.Service.RunFailoverWatcher) nur, solange diese Instanz
// aktueller Raft-Leader ist — verliert sie die Führung, wird fns
// Kontext storniert (fn muss ctx.Done() beachten, wie es die genannten
// Loops bereits für den äußeren main.go-ctx tun); gewinnt sie sie
// zurück (oder erneut), startet fn neu. Reines Polling statt einer
// Leadership-Notify-Subscription (cluster.Node liefert aktuell keine
// öffentliche Fan-out-API dafür, nur den intern von watchLeadership
// verbrauchten Kanal) — bei leaderPollInterval=2s ist das Verhalten
// praktisch ununterscheidbar von einer Push-Benachrichtigung, ohne
// cluster.Node um eine zweite Concurrency-Grundierung zu erweitern.
func runWhileLeader(ctx context.Context, clusterNode *cluster.Node, fn func(context.Context)) {
	ticker := time.NewTicker(leaderPollInterval)
	defer ticker.Stop()

	var stop func()
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	for {
		switch isLeader := clusterNode.IsLeader(); {
		case isLeader && stop == nil:
			stop = startLeaderSession(ctx, fn)
		case !isLeader && stop != nil:
			stop()
			stop = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// startLeaderSession startet fn in einer eigenen Goroutine mit einem von
// ctx abgeleiteten, eigenständig stornierbaren Kontext und liefert die
// Storno-Funktion zurück — ausgelagert aus runWhileLeader, damit
// `context.WithCancel`s Cancel-Funktion direkt an ihrem Entstehungsort
// zurückgegeben (statt in einer Schleife bedingt wiederverwendet) wird;
// `go vet`s lostcancel-Analyse verfolgt eine an den Aufrufer
// zurückgegebene Cancel-Funktion zuverlässig, eine in einer
// Schleifenvariable wiederverwendete dagegen nicht immer.
func startLeaderSession(ctx context.Context, fn func(context.Context)) func() {
	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(loopCtx)
	}()
	// Beenden wartet auf das Ende der Sitzung, damit eine neue nicht neben der alten läuft.
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(leaderStopWait):
			slog.Warn("leader session did not end in time")
		}
	}
}

const leaderStopWait = 15 * time.Second

// subscribeWhileLeader hält subject nur abonniert, solange diese
// Instanz Leader ist — gleiches Gating-Prinzip wie runWhileLeader, aber
// für eine NATS-Subscription statt eines Run(ctx)-Loops (der
// Host-Exit-Event-Konsument unten ist kein solcher Loop, sondern eine
// dauerhafte Registrierung). Verliert die Instanz die Führung, wird die
// Subscription beendet — ein danach eintreffendes Exit-Event erreicht
// dann nur noch den neuen Leader, kein doppeltes Verarbeiten durch
// mehrere Instanzen gleichzeitig (ARCHITECTURE.md §19.3 Punkt 5: löst
// den bei der D12-Teil-3-Analyse gefundenen echten Multi-Instanz-Bug —
// jede Instanz abonniert denselben Broadcast-Subject, hätte ohne dieses
// Gating unabhängig voneinander ihre eigene, rein lokale Crash-Loop-
// Zählung hochgezählt und unabhängig doppelt neu gestartet/failover-
// befördert).
func subscribeWhileLeader(ctx context.Context, clusterNode *cluster.Node, nc *nats.Conn, subject string, handler nats.MsgHandler) {
	var sub *nats.Subscription
	unsub := func() {
		if sub != nil {
			_ = sub.Unsubscribe()
			sub = nil
		}
	}
	defer unsub()

	ticker := time.NewTicker(leaderPollInterval)
	defer ticker.Stop()
	for {
		switch isLeader := clusterNode.IsLeader(); {
		case isLeader && sub == nil:
			s, err := nc.Subscribe(subject, handler)
			if err != nil {
				slog.Warn("leader-gated subscribe failed, will retry", "subject", subject, "error", err)
			} else {
				sub = s
			}
		case !isLeader && sub != nil:
			unsub()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func main() {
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
	defer stop()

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
	var remoteReconcile atomic.Pointer[func(hostID string, running []string)]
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
		defer nc.Close()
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
	defer database.Close()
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
	audioRulesSvc := &audiorulesmod.Services{}
	reviewMod := reviewmod.New(nil)                  // der Asset-Store folgt weiter unten (assetStore), vor dem Mounten der Routen
	ingestMod := ingestmod.New(ingestmod.Services{}) // Kern-Dienste folgen weiter unten (vor dem Mounten der Routen)
	extsvcMod := extsvcmod.New(extsvcmod.Services{}) // Registry, Launcher und Node-Client folgen weiter unten
	jobsMod := jobsmod.New()                         // ffmpeg-Jobs: Host-Auswahl, Lastverteilung, Sendeschutz (Kapitel 52)
	filesMod := filesmod.New()                       // Dateien: Explorer, Papierkorb, „Datei fehlt“ (Kapitel 86); Anbindungen folgen unten
	cleanupMod := cleanupmod.New()                   // Aufräumen: Übersicht, Aufbewahrung, Logs (Medienregeln liegen beim Dateien-Modul)
	mcrMod := mcrmod.New()                           // Hauptkontrollraum (Kapitel 106): Workflow-Dienst und Nodes folgen unten
	if err := extsvcMod.SetSecretKey(cfg.StorageSecretKey); err != nil {
		slog.Warn("Geheimnisse der Plätze: OMP_STORAGE_SECRET_KEY ungültig", "error", err)
	}
	registerModules(modules, playoutSvc, audioRulesSvc, reviewMod, ingestMod, extsvcMod, jobsMod, filesMod, mcrMod)
	if err := modules.Register(cleanupMod); err != nil {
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
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := clusterNode.Shutdown(shutdownCtx); err != nil {
			slog.Warn("cluster shutdown failed", "error", err)
		}
	}()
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

	// Nutzer-/Rollenmodell (ARCHITECTURE.md §12, UMSETZUNG.md D3 Teil 2)
	// — ersetzt die bisherige data/role-bindings.json (C13-Stub) durch
	// die authz-Tabelle; JWTSecret hat Vorrang vor JWTSecretFile (echte
	// Deployments speisen ein eigenes Secret ein statt eines
	// auto-generierten).
	if v, err := strconv.Atoi(os.Getenv("OMP_AUTH_MIN_PASSWORD")); err == nil && v >= 8 {
		auth.MinPasswordLength = v
	}
	authSvc := auth.NewService(auth.NewStore(database), jwtSecret)
	// Signaturschlüssel rotierbar halten — nicht, wenn das Geheimnis fest per OMP_AUTH_JWT_SECRET vorgegeben ist.
	var rotateSigningKey func(context.Context, bool) error
	if cfg.JWTSecret == "" {
		ring, err := auth.NewKeyRing(context.Background(), database, secretBox, jwtSecret)
		if err != nil {
			slog.Error("token signing keys unavailable", "error", err)
			os.Exit(1)
		}
		authSvc.UseKeyRing(ring)
		rotateSigningKey = ring.Rotate
	}
	authzStore := authz.NewStore(database)
	// Neustart einer freistehenden Instanz vergibt eine neue ID: ihre Rechte gehen mit, sonst darf eine Automation danach nichts mehr steuern.
	nodeOptionStore.OnMove = authzStore.MoveInstanceBindings
	// Active-Directory-/LDAP-Anmeldung (internal/directory): Einstellungen in der Oberfläche (Tabelle directory_config),
	// Rückfall auf OMP_LDAP_*; Änderungen wirken sofort. Fehlkonfiguration beendet den Start nicht (lokale Konten bleiben).
	dirMap := directory.NewMapStore(database)
	dirMap.OnChange = authzStore.Invalidate
	var envUrls []string
	for _, u := range strings.Split(cfg.LDAPURL, ",") {
		if u = strings.TrimSpace(u); u != "" {
			envUrls = append(envUrls, u)
		}
	}
	dirMgr, derr := directory.NewManager(database, cfg.StorageSecretKey, directory.Settings{
		Enabled: len(envUrls) > 0, URLs: envUrls, StartTLS: cfg.LDAPStartTLS, AllowPlain: cfg.LDAPAllowPlain, CAFile: cfg.LDAPCAFile,
		BaseDN: cfg.LDAPBaseDN, BindDN: cfg.LDAPBindDN, UserFilter: cfg.LDAPUserFilter, UserAttr: cfg.LDAPUserAttr,
		GroupBaseDN: cfg.LDAPGroupBaseDN, GroupFilter: cfg.LDAPGroupFilter, RequiredGroup: cfg.LDAPRequiredGroup, TimeoutS: cfg.LDAPTimeoutS,
	}, cfg.LDAPBindPassword)
	if derr != nil {
		slog.Error("LDAP/Active Directory: OMP_STORAGE_SECRET_KEY ungültig, Verzeichnis-Anmeldung bleibt aus", "err", derr)
		os.Exit(1)
	}
	if err := dirMgr.Reload(ctx); err != nil {
		slog.Error("LDAP/Active Directory: Konfiguration unbrauchbar, Verzeichnis-Anmeldung bleibt aus", "err", err)
	} else if dirMgr.Enabled() {
		slog.Info("LDAP/Active Directory: Anmeldung aktiv")
	}
	authSvc.SetDirectory(dirMgr, dirMap)
	go dirMgr.Watch(ctx, 20*time.Second)
	// Kapitel 21 B14 (Nachtrag 283) — s. internal/organizations-Paketdoku.
	orgStore := organizations.NewStore(database)
	// Nutzerauftrag 2026-09-24: gruppenbasierte Rechteverwaltung — s.
	// internal/groups-Paketdoku. Unconditional wie orgStore (kein Env-
	// Var-Gate wie bei den Storage-Backends, da Gruppen kein Secret
	// verschlüsseln und keine externe Infrastruktur brauchen).
	groupStore := groups.NewStore(database)
	// Zugriffsregeln: wer welche Quellen/Senken sehen und schalten darf (Whitelist/Blacklist je Nutzer, Gruppe, global)
	accessRuleStore := accessrules.NewStore(database)
	accessEngine := &accessrules.Engine{Store: accessRuleStore, GroupIDs: func(username string) []string {
		gs, err := groupStore.GroupsForUser(username)
		if err != nil {
			return nil
		}
		ids := make([]string, 0, len(gs))
		for _, g := range gs {
			ids = append(ids, g.ID)
		}
		return ids
	}}
	groupStore.OnChange = authzStore.Invalidate // Audit H7: Mitgliedschaftsänderung verwirft den Rechte-Cache sofort
	auditStore := audit.NewStore(database, hub)
	// S5 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md): Startup- + täglicher
	// Retention-Lauf, löscht Audit-Zeilen älter als cfg.AuditRetentionDays.
	// Fachliches Domain-Audit (Kapitel 21 B13), additiv zu auditStore oben
	// — s. internal/domainaudit-Paketdoku. Teilt sich cfg.AuditRetentionDays
	// (kein eigener Konfigurationswert: reine Verdopplung ohne fachlichen
	// Unterschied zwischen den beiden Aufbewahrungsfristen).
	domainAuditStore := domainaudit.NewStore(database, hub)

	// Asset<->Workflow-Verknüpfung (Kapitel 21 B10, Nachtrag 277,
	// Nutzerentscheidung 2026-09-23: generische Link-API).
	assetLinkStore := assetlinks.NewStore(database)

	// Storage-Backend-Registry (Nutzerauftrag 2026-09-24: super-admin-
	// verwaltete, live hinzufügbare/entfernbare S3/MinIO-Ziele — löst
	// Kapitel 21 B5s einzelnes, fest über OMP_MINIO_* konfiguriertes
	// objectstore.Client ab, Nachtrag 280/285). Additiv wie mTLS: leerer
	// OMP_STORAGE_SECRET_KEY lässt storageBackendStore als nil-Interface,
	// sowohl die Verwaltungs- als auch die Presigned-URL-Endpunkte
	// antworten dann 503/404 statt zu crashen. Ein GESETZTER, aber
	// ungültiger Schlüssel (falsche Länge/Kodierung) ist dagegen fatal —
	// anders als "Feature nicht konfiguriert" deutet das auf einen
	// Tippfehler hin, den ein Admin sofort sehen soll, nicht erst beim
	// ersten fehlschlagenden Backend-Zugriff.
	// storageBackendSvc bleibt bewusst ein Interface-Wert (nicht der
	// konkrete *storagebackends.Store), obwohl storageBackendStore unten
	// selbst schon der konkrete Typ ist — ein nil *storagebackends.Store
	// in ein Interface eingepackt wäre NICHT `== nil` (klassische Go-
	// Falle), server.go's `if options.storageBackends != nil` würde dann
	// fälschlich "aktiv" sehen, obwohl gar kein Store existiert. Diese
	// Variable wird nur zugewiesen, wenn wirklich ein Store entstand.
	var storageBackendSvc httpapi.StorageBackendService
	var storageBackendStore *storagebackends.Store
	if cfg.StorageSecretKey != "" {
		var err error
		storageBackendStore, err = storagebackends.NewStore(database, cfg.StorageSecretKey)
		if err != nil {
			slog.Error("storage backends: invalid OMP_STORAGE_SECRET_KEY", "error", err)
			os.Exit(1)
		}

		// Einmalige Migrations-Komfortfunktion: ein bestehendes Dev-Setup
		// mit den alten OMP_MINIO_*-Variablen, aber noch ohne ein einziges
		// registriertes Backend, bekommt automatisch einen sichtbaren,
		// voll bedienbaren Eintrag dafür — kein "hidden config" mehr (s.
		// Nutzerauftrag), sondern ab dem ersten Start in der UI (Admin-
		// istration > Storage) sichtbar und danach normal editierbar/
		// löschbar wie jedes andere Backend.
		if existing, err := storageBackendStore.List(); err == nil && len(existing) == 0 && cfg.MinioEndpoint != "" {
			seedInput := storagebackends.Input{
				Name: "Default (aus OMP_MINIO_* migriert)", Provider: "minio",
				Endpoint: cfg.MinioEndpoint, Bucket: cfg.MinioBucket,
				AccessKey: cfg.MinioAccessKey, SecretKey: cfg.MinioSecretKey, UseSSL: cfg.MinioUseSSL,
			}
			if seeded, err := storageBackendStore.Create(ctx, seedInput, "system"); err != nil {
				slog.Warn("storage backends: could not auto-migrate legacy OMP_MINIO_* config", "error", err)
			} else {
				slog.Info("storage backends: auto-migrated legacy OMP_MINIO_* config into a visible backend",
					"id", seeded.ID, "name", seeded.Name, "hint", "safe to remove OMP_MINIO_* once confirmed working in Administration > Storage")
			}
		}

		activeCount := 0
		if failed, err := storageBackendStore.WarmAll(ctx); err != nil {
			slog.Warn("storage backends: could not list backends to pre-warm", "error", err)
		} else if len(failed) > 0 {
			slog.Warn("storage backends: some backends are currently unreachable (will retry lazily on first use)", "backends", failed)
		} else if all, err := storageBackendStore.List(); err == nil {
			activeCount = len(all)
		}
		slog.Info("storage backends: enabled", "count", activeCount)
		storageBackendSvc = storageBackendStore
	} else {
		slog.Info("storage backends: disabled (OMP_STORAGE_SECRET_KEY unset) — set it to a base64-encoded 32-byte key to enable Administration > Storage")
	}

	// Remote-Host-Erkennung (ARCHITECTURE.md §18, UMSETZUNG.md D6 Teil 1).
	hostStore := hosts.NewStore(database)
	if nc != nil {
		sg := &hostcmd.Signer{Conn: nc, Keys: hostStore, Term: clusterNode.Term}
		hostSigner.Store(sg)
		// Hosts aus der Zeit vor der Signatur bekommen ihren Schlüssel, sobald sie online sind (nicht erst beim ersten Kommando).
		safego.Go("hostcmd.provision", func() {
			tick := time.NewTicker(20 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					hs, err := hostStore.ListHosts()
					if err != nil {
						continue
					}
					for _, h := range hs {
						if m, ok := hostMetricsTracker.Get(h.ID); ok && time.Since(m.ReceivedAt) < 15*time.Second {
							sg.EnsureProvisioned(h.ID, 3*time.Second)
						}
					}
				}
			}
		})
	}

	// I/O-Karten als erstklassige Host-Ressource (ARCHITECTURE.md §6.1
	// Erweiterung 2026-07-10, UMSETZUNG.md D13) — Postgres-Atomarität
	// reicht für "genau einmal cluster-weit geclaimt" bereits aus (s.
	// internal/ioports-Paketkommentar), kein Bezug zur Raft-Cluster-
	// Schicht (D12) nötig.
	ioPortStore := ioports.NewStore(database)

	// Verbrauchsprofile pro Node-Typ (Kapitel 14 Teil 3, docs/END-GOAL-
	// FEATURES.md §14.3c) — tastet dieselben Instanz-/Host-Telemetrie-
	// Quellen ab wie placementEngine (unten), aggregiert sie aber pro
	// (Typ,Host) statt pro Host zu warnen. Eigenständiges Paket statt
	// Erweiterung von placement (andere Zuständigkeit: Datengrundlage/
	// Schätzung, nicht Alarm/Vorschlag). Vor placementEngine konstruiert
	// (Kapitel 14 Teil 4): dessen CheckHost braucht profileStore als
	// ProfileReader, um den Bedarf des zu startenden Node-Typs auf die
	// Host-Momentwerte zu projizieren, statt nur mit ihnen allein zu
	// rechnen.
	profileStore := profiles.NewStore(database)
	jobsMod.History, jobsMod.Profiles = hostHistory, profileStore
	// Trend-Daten (Kapitel 54): Stundenwerte der Host-Telemetrie in Postgres (30 Tage) — überleben Neustarts, Grundlage der
	// Auto-Kalibrierung der Live-Reserve und der 7-/30-Tage-Ansicht.
	hourStore := hosts.NewHourStore(database)
	if rows, herr := hourStore.Load(ctx, time.Now().Add(-30*24*time.Hour)); herr != nil {
		slog.Warn("trend: Stundenwerte nicht lesbar", "error", herr)
	} else {
		for id, r := range rows {
			hostHistory.Seed(id, r)
		}
	}
	hostHistory.OnHour = func(id string, row hosts.HourRow) {
		if serr := hourStore.Save(id, row); serr != nil {
			slog.Warn("trend: Stundenwert nicht gespeichert", "host", id, "error", serr)
		}
	}
	// Der Orchestrator-Rechner selbst ist kein Host-Agent und sendet keine Telemetrie über NATS: hier alle 5 s ins Verlaufsmodell
	// eintragen (Host-ID "local"), samt Live-Anteil der lokal gestarteten Instanzen.
	go recordLocalHost(ctx, launcherSvc, hostHistory)
	profileCollector := profiles.NewCollector(launcherSvc, hostMetricsTracker, profileStore)
	go profileCollector.Run(ctx)

	// Resource-Aware Placement — advisory-only Ausbaustufe (ARCHITECTURE.md
	// §6.1, UMSETZUNG.md D6 Teil 3): beobachtet die seit D6 Teil 1
	// vorhandene Host-Telemetrie, warnt aber nur — kein automatischer
	// Eingriff, s. Paketkommentar internal/placement. Vor workflowSvc
	// konstruiert (D7 Teil 2): dessen Ressourcen-Vorprüfung nutzt dieselbe
	// Engine (CheckHost) als harte Start-Vorbedingung.
	placementThresholds := placement.Thresholds{
		CPUPercent:        cfg.PlacementCPUThreshold,
		MemPercent:        cfg.PlacementMemThreshold,
		NetPercent:        cfg.PlacementNetThreshold,
		GpuPercent:        cfg.PlacementGpuThreshold,
		HealthyCPUPercent: cfg.PlacementHealthyCPUThreshold,
		HealthyMemPercent: cfg.PlacementHealthyMemThreshold,
		HealthyNetPercent: cfg.PlacementHealthyNetThreshold,
		HealthyGpuPercent: cfg.PlacementHealthyGpuThreshold,
	}
	// Kap. 157: läuft auf diesem Rechner ein Host-Agent, übernimmt er die lokalen Starts (Vorgabe: aus). Er ist dann in
	// der Platzierung kein eigener Host.
	var placementHosts placement.HostLister = hostStore
	if agent := os.Getenv("OMP_LOCAL_AGENT_HOST"); agent != "" {
		launcherSvc.SetLocalAgent(func() (string, error) { return hosts.LocalAgentID(hostStore, agent) })
		placementHosts = hosts.Without(hostStore, agent)
		slog.Info("local instances are run by the host agent on this machine", "host", agent)
	}
	placementEngine := placement.NewEngine(placementHosts, hostMetricsTracker, launcherSvc, hub, placementThresholds, profileStore)
	// Trend-Vorwarnung (Kapitel 54): OMP_PLACEMENT_PREDICT = off | warn (Standard: Alarm + Vorschlag) | act (auch automatische
	// Eskalation der Rolle, bevor die Schwelle erreicht ist); OMP_PLACEMENT_PREDICT_HORIZON_MIN = Vorlauf in Minuten (Standard 60).
	prediction := placement.DefaultPrediction
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("OMP_PLACEMENT_PREDICT"))); v == "off" || v == "warn" || v == "act" {
		prediction.Mode = v
	}
	if v, perr := strconv.Atoi(os.Getenv("OMP_PLACEMENT_PREDICT_HORIZON_MIN")); perr == nil && v >= 5 && v <= 480 {
		prediction.Horizon = time.Duration(v) * time.Minute
	}
	placementEngine.SetPrediction(hostHistory, prediction)
	launcherSvc.SetStartReserver(placementEngine)
	// D12 Teil 3: nur die aktuelle Leader-Instanz wertet aus/löst
	// Migrations-Empfehlungen aus (s. runWhileLeader-Doku) — ohne dieses
	// Gating würde jede Cluster-Instanz unabhängig denselben Alarm
	// erkennen und unabhängig eine Migration anstoßen (migration.go:
	// claimMigrationAttempt schützt nur innerhalb EINES Prozesses, nicht
	// clusterweit).
	// Instanzen auf Hosts kommen später und vielleicht ohne Neustart zurück: nur Fehlendes verbinden.
	launcherSvc.SetRemoteRestoredHook(func(instanceID string) {
		safego.Go("graph.restoreRemote", func() {
			restoreCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			if missing := graphSvc.Restore(restoreCtx, graphSvc.Recall([]string{instanceID}), false); missing > 0 {
				slog.Warn("graph: connections not restored after host restart", "instance", instanceID, "missing", missing)
			}
		})
	})
	go runWhileLeader(ctx, clusterNode, func(ctx context.Context) {
		launcherSvc.RestoreRemote()
		<-ctx.Done()
	})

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
		go runWhileLeader(ctx, clusterNode, func(ctx context.Context) { watchPlacementAlarms(ctx, hub, sink) })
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
		go runWhileLeader(ctx, clusterNode, func(ctx context.Context) { alertsink.NodeAlerts(ctx, hub, sink) })
		go runWhileLeader(ctx, clusterNode, func(ctx context.Context) { watchDomainLimits(ctx, workflowSvc, sink) })
		go runWhileLeader(ctx, clusterNode, func(ctx context.Context) { watchReaderReserve(ctx, mxlDomainStore, sink) })
		// Kapitel 129: Vorhaltezeit der Workflows mit Latenzausgleich halten (tut ohne die Einstellung nichts).
		go runWhileLeader(ctx, clusterNode, func(ctx context.Context) {
			workflowSvc.RunSyncKeeper(ctx, func(wf workflows.Workflow, role string, ms int64) {
				slog.Warn("sync delay: input too late", "workflow", wf.ID, "role", role, "overrunMs", ms)
				sink.Send(alertsink.Alert{Kind: "sync-delay-overrun", Subject: wf.ID + "/" + role, Name: wf.Name,
					Message: fmt.Sprintf("Workflow %s: %s bekommt einen Eingang %d ms zu spät für die gemeinsame Latenz", wf.Name, role, ms)})
			})
		})
		go runWhileLeader(ctx, clusterNode, func(ctx context.Context) { (&alertsink.HealthWatch{Sink: sink}).Run(ctx, hub) })
		go runWhileLeader(ctx, clusterNode, func(ctx context.Context) {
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
		go runWhileLeader(ctx, clusterNode, func(ctx context.Context) {
			watchPTPAgreement(ctx, 5*time.Second, netStats, hostStore, hostMetricsTracker, sink)
		})
		go runWhileLeader(ctx, clusterNode, func(ctx context.Context) {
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
	go runWhileLeader(ctx, clusterNode, func(ctx context.Context) {
		alertsink.Heartbeat(ctx, os.Getenv("OMP_ALERT_HEARTBEAT_URL"), time.Duration(getEnvIntMain("OMP_ALERT_HEARTBEAT_SECONDS", 60))*time.Second)
	})
	// Periodische Sicherung des Bedienzustands laufender Workflows
	// (OMP_ROLE_STATE_BACKUP_INTERVAL, Default 60s, "0" = aus).
	go runWhileLeader(ctx, clusterNode, workflowSvc.RunRoleStateBackup)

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
	go runWhileLeader(ctx, clusterNode, afterLeaderLoad(maintenanceMgr, leaderLoadAlarm, placementEngine.Run))
	go runWhileLeader(ctx, clusterNode, afterLeaderLoad(maintenanceMgr, leaderLoadAlarm, workflowSvc.RunFailoverWatcher))
	go runWhileLeader(ctx, clusterNode, afterLeaderLoad(maintenanceMgr, leaderLoadAlarm, func(ctx context.Context) {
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
	go runWhileLeader(ctx, clusterNode, afterLeaderLoad(maintenanceMgr, leaderLoadAlarm, workflowScheduler.Run))

	// Log-Projektor (ARCHITECTURE.md §25.2, UMSETZUNG.md D19) — Raft-
	// Leader-gegated wie placementEngine.Run oben (docs/decisions.md
	// Nachtrag 149: ohne Gating würde jede Cluster-Instanz unabhängig
	// dieselben JetStream-Zeilen projizieren). Durable-Consumer-Name
	// (logbus.RunProjector-Doku) übersteht einen Leader-Wechsel ohne
	// Datenverlust/-Duplikate.
	go runWhileLeader(ctx, clusterNode, func(ctx context.Context) {
		logbus.RunProjector(ctx, nc, logStore)
	})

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
	go runWhileLeader(ctx, clusterNode, func(ctx context.Context) { mcrMod.WatchAlarms(ctx, hub) }) // Alarmhistorie (106.13d)
	go mcrMod.WatchTally(ctx, hub)                                                                  // auf JEDER Instanz: ein neuer Leader kennt den Tally-Stand sofort
	extsvcMod.S = extsvcmod.Services{Nodes: store, Secrets: serviceSecrets{l: launcherSvc, token: serviceToken}, HTTP: &http.Client{Transport: nodeauth.Wrap(nodeTransport), Timeout: 10 * time.Second}, Tokens: authSvc}
	processStore := process.NewStore(database)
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
	go runWhileLeader(ctx, clusterNode, func(leaderCtx context.Context) {
		if err := processEngine.RecoverAll(); err != nil {
			slog.Error("process: recover all executions failed", "error", err)
		}
		<-leaderCtx.Done()
		processEngine.Shutdown()
	})
	// Zeitpläne der Prozesse (Kap. 124) — braucht kein JetStream, nur der Leader startet.
	go runWhileLeader(ctx, clusterNode, process.NewScheduleRunner(processStore, processEngine).Run)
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
			go runWhileLeader(ctx, clusterNode, outboxRelay.Run)

			triggerListener := process.NewTriggerListener(processStore, processEngine, processJS, processEventsStreamName)
			go runWhileLeader(ctx, clusterNode, func(leaderCtx context.Context) {
				triggerListener.Start()
				<-leaderCtx.Done()
				triggerListener.Stop()
			})
		}()
	}

	backupSvc := backup.NewService(backup.ParsePatroniNodes(cfg.PatroniNodes), cfg.BackupDir, cfg.BackupKeep).WithExtras(cfg.BackupKeyFiles, cfg.BackupPassphrase, cfg.BackupCopyDir)
	backupSvc.Warn = func(msg string, err error) { slog.Warn(msg, "error", err) }
	if cfg.BackupPassphrase == "" {
		slog.Info("backup: ohne OMP_BACKUP_PASSPHRASE kein Schlüsselbündel (Update-Schlüssel, mTLS-CA, Dateigeheimnisse sind nicht gesichert)")
	}
	if cfg.BackupIntervalHours > 0 {
		go runWhileLeader(ctx, clusterNode, func(ctx context.Context) {
			backup.RunSchedule(ctx, time.Duration(cfg.BackupIntervalHours)*time.Hour, 10*time.Minute, time.Hour, backupSvc.Newest,
				func(ctx context.Context) (string, error) {
					r, err := backupSvc.Create(ctx)
					return r.Name, err
				})
		})
	}
	supervisorClient := supervisorclient.New(cfg.SupervisorURL)
	updateDist := &updates.Distributor{
		Downloads: updates.NewDownloads(),
		Hosts: func() ([]updates.HostRef, error) {
			hs, err := hostStore.ListHosts()
			if err != nil {
				return nil, err
			}
			out := make([]updates.HostRef, 0, len(hs))
			for _, h := range hs {
				out = append(out, updates.HostRef{ID: h.ID, Label: h.Label})
			}
			return out, nil
		},
		Online: func(hostID string) bool {
			m, ok := hostMetricsTracker.Get(hostID)
			return ok && time.Since(m.ReceivedAt) < 20*time.Second
		},
		Request: func(subject string, data []byte, timeout time.Duration) ([]byte, error) {
			if launcherNATS == nil {
				return nil, errors.New("kein NATS verbunden")
			}
			return launcherNATS.RequestBytes(subject, data, timeout)
		},
	}
	// Kap. 85: importierte Container-Microservices auf Hosts verteilen. Soll-Zustand in Postgres, Abgleich nur auf dem Leader.
	catalogDist := &catalogdist.Service{
		Repo:   catalogdist.NewStore(database),
		Tokens: updates.NewDownloads(),
		Dir:    catalogBundleDir(cfg.UpdateDir),
		Hosts: func() ([]catalogdist.HostRef, error) {
			hs, err := updateDist.Hosts()
			if err != nil {
				return nil, err
			}
			out := make([]catalogdist.HostRef, 0, len(hs))
			for _, h := range hs {
				out = append(out, catalogdist.HostRef{ID: h.ID, Label: h.Label})
			}
			return out, nil
		},
		Online:  updateDist.Online,
		Request: updateDist.Request,
		Entry: func(typ, version string) (json.RawMessage, string, string, bool) {
			if e, ok := launcherSvc.ImportedEntry(typ, version); ok && e.Image != "" && e.Version == version {
				raw, err := json.Marshal(e)
				if err != nil {
					return nil, "", "", false
				}
				return raw, e.Image, e.Label, true
			}
			return nil, "", "", false
		},
	}
	// Kap. 85: Anzeige „welcher Host läuft mit welcher Version“ (Hosts-Tab).
	hostSoftwareSvc := &hostsoftware.Service{
		Hosts: func() ([]hostsoftware.HostRef, error) {
			hs, err := updateDist.Hosts()
			out := make([]hostsoftware.HostRef, 0, len(hs))
			for _, h := range hs {
				out = append(out, hostsoftware.HostRef{ID: h.ID, Label: h.Label})
			}
			return out, err
		},
		Online:  updateDist.Online,
		Request: updateDist.Request,
		Orchestrator: func() hostsoftware.Build {
			v := version.Current()
			return hostsoftware.Build{Version: v.Version, Commit: v.Commit, BuiltAt: v.BuiltAt, Release: v.Release}
		},
		Local: func() hostsoftware.Host {
			v := version.Current()
			h := hostsoftware.Host{Label: "Orchestrator", Nodes: []hostsoftware.Node{}, Agent: &hostsoftware.Build{Version: v.Version, Commit: v.Commit, BuiltAt: v.BuiltAt, Release: v.Release}}
			running, outdated := map[string]int{}, map[string]int{}
			for _, in := range httpapi.InstancesWithMetrics(launcherSvc, hostMetricsTracker) {
				if in.HostID != "" {
					continue
				}
				running[in.Type]++
				if in.Outdated {
					outdated[in.Type]++
				}
			}
			for _, e := range launcherSvc.Catalog() {
				n := hostsoftware.Node{Type: e.Type, Runner: e.Runner, Running: running[e.Type], Outdated: outdated[e.Type]}
				if n.Runner == "" {
					n.Runner = "process"
				}
				if e.Runner == "podman" {
					n.Version, n.Source = e.Version, "image"
				} else if len(e.Command) > 0 {
					n.Binary = filepath.Base(e.Command[0])
					st := update.StampOf(e.Command[0])
					n.Version, n.Commit, n.BuiltAt, n.Modified, n.Error = st.Version, st.Commit, st.BuiltAt, st.Modified, st.Error
					n.Size = st.Size
					if st.Error == "" {
						n.Source = "binary"
					}
				}
				h.Nodes = append(h.Nodes, n)
			}
			return h
		},
	}
	launcherSvc.SetRemoteTypeCheck(catalogDist.CheckStart)
	placementEngine.SetTypeAvailability(func(nodeType, hostID string) (bool, bool) {
		if e, ok := launcherSvc.ImportedEntry(nodeType, ""); ok {
			return true, catalogDist.InstalledOn(nodeType, e.Version, hostID)
		}
		return false, false
	})
	go runWhileLeader(ctx, clusterNode, catalogDist.Run)
	// Kap. 111: Verzeichnis fremder Medienfunktionen. Lädt nur auf Knopfdruck eines Administrators etwas aus dem Netz.
	funcdir.Release = version.Release
	functionDir := &funcdir.Service{Store: funcdir.NewStore(database), Catalog: launcherSvc, Dist: catalogDist, Images: funcdir.PodmanImages{},
		Audit: func(actor, objectID, action string, details map[string]any) {
			domainAuditStore.Log(actor, "function_directory", objectID, action, details)
		}}
	if err := functionDir.SyncFixed(os.Getenv("OMP_FUNCTION_DIRECTORIES")); err != nil {
		slog.Warn("function directory: sources from OMP_FUNCTION_DIRECTORIES not applied", "error", err)
	}
	// Kapitel 28: Versionsspeicher für Node-Binaries; produktive Version gilt für
	// neu gestartete lokale Instanzen. Gestempelte, installierte Binaries werden
	// im Hintergrund archiviert (Rückkehr nach einem Update).
	nodeVersionStore := nodeversions.New(cfg.NodeVersionsDir)
	launcherSvc.SetBinaryResolver(nodeVersionStore.Resolve)
	launcherSvc.SetBinaryLookup(func(name, id string) (string, bool) {
		p, err := nodeVersionStore.Path(name, id)
		return p, err == nil
	})
	safego.Go("nodeversions.registerInstalled", func() {
		paths := map[string]string{}
		for _, c := range launcherSvc.Catalog() {
			if (c.Runner == "process" || c.Runner == "") && len(c.Command) > 0 {
				paths[filepath.Base(c.Command[0])] = c.Command[0]
			}
		}
		added, _ := nodeVersionStore.RegisterInstalled(paths)
		if len(added) > 0 {
			slog.Info("node-versionen: installierte Binaries archiviert", "count", len(added))
		}
	})
	updateSvc := updates.New(cfg.UpdateDir, cfg.UpdatePubKeyFile, cfg.UpdateAllowUnsigned, runtime.GOOS+"/"+runtime.GOARCH, 0)

	// Cluster-Rolling-Update (Kap. 84): Zustand in Postgres, Treiber nur auf dem Leader.
	clusterRolloutToken := clusterupdate.DeriveToken(jwtSecret)
	clusterRollout := &clusterupdate.Driver{
		Store: clusterupdate.NewPGStore(database),
		Members: &clusterupdate.HTTPMembers{
			Client: nodeHTTPClient,
			Token:  clusterRolloutToken,
			IssueURL: func(packageID string) string {
				return strings.TrimRight(cfg.OrchestratorURL, "/") + "/api/v1/host-updates/" + packageID + "?token=" + updateDist.Downloads.Issue(packageID)
			},
		},
		Local: clusterNode,
		Hosts: &clusterupdate.DistributorHosts{Dist: updateDist, Get: updateSvc.Get},
	}
	go runWhileLeader(ctx, clusterNode, clusterRollout.Run)
	// Follower melden ihre HTTP-Adresse dem Leader (Cluster ohne Join gegründet): sonst fehlt sie im FSM und der Rollout
	// kann dieses Mitglied nicht ansteuern.
	go announceToLeader(ctx, clusterNode, cfg.OrchestratorURL, clusterRollout.Members.(*clusterupdate.HTTPMembers))

	// Dienste, die das Playout-Modul vom Kern braucht (Mount geschieht erst in NewHandler unten).
	*playoutSvc = playoutmod.Services{
		Authz: authzStore, Roles: workflowSvc, Preflight: preflightSvc, Launcher: launcherSvc, NodeValues: nodeOptionStore,
		Nodes:   store,
		Release: reviewmod.NewStore(database),
		NodeParam: func(ctx context.Context, ch playout.Channel, name string) (json.RawMessage, error) {
			instance := ch.Instance
			if ch.WorkflowID != "" {
				if wf, err := workflowSvc.Get(ch.WorkflowID); err == nil && wf.Runtime[ch.Role].InstanceID != "" {
					instance = wf.Runtime[ch.Role].InstanceID
				}
			}
			nodes := mcrNodes{nodes: store, http: nodeHTTPClient}
			base, ok := nodes.BaseURL(instance)
			if instance == "" || !ok {
				return nil, playoutmod.ErrNoInstance
			}
			b, code, err := nodes.Do(ctx, http.MethodGet, base+"/params/"+name, nil)
			if err != nil {
				return nil, err
			}
			if code != http.StatusOK {
				return nil, fmt.Errorf("HTTP %d", code)
			}
			var v struct {
				Value json.RawMessage `json:"value"`
			}
			err = json.Unmarshal(b, &v)
			return v.Value, err
		},
	}
	audioRulesSvc.Roles = workflowSvc
	audioRulesSvc.LabelOf = func(id string) string {
		if in, ok := launcherSvc.Get(id); ok {
			return in.Label
		}
		return ""
	}
	if nc != nil {
		playoutSvc.Publisher = nc
	}
	moduleDeps := module.Deps{Hooks: module.NewHooks(), DB: database, Audit: domainAuditStore, Settings: moduleSettings{nodeSettingsStore}, Access: moduleAccess{authzStore}, Actor: httpapi.ActorFromRequest,
		Hosts: hostStore, HostMetrics: hostMetricsTracker, Instances: moduleInstances{launcherSvc}, Placement: placementEngine,
		HostJobs: func(hostID string) (n int) {
			for _, j := range jobDisp.List(jobrun.StateRunning) {
				if j.Host == hostID {
					n++
				}
			}
			return n
		},
		ScheduledRuns: func(from, to time.Time) ([]module.ScheduledRun, error) {
			runs, err := workflowSvc.ScheduledRuns(from, to)
			out := make([]module.ScheduledRun, len(runs))
			for i, r := range runs {
				out[i] = module.ScheduledRun(r)
			}
			return out, err
		}}
	// Audit H1: zweiter Ursprung für Node-Oberflächen (nur mit OMP_UI_ORIGIN_LISTEN).
	var uiIso *httpapi.UIIsolation
	uiMgr := uiorigin.NewManager()
	if cfg.UIOriginListen != "" {
		_, port, perr := net.SplitHostPort(cfg.UIOriginListen)
		if perr != nil || port == "" {
			slog.Error("OMP_UI_ORIGIN_LISTEN ungültig (erwartet host:port oder :port)", "value", cfg.UIOriginListen)
			os.Exit(1)
		}
		uiIso = &httpapi.UIIsolation{Manager: uiMgr, Port: port, URLBase: cfg.UIOriginURL, Types: cfg.UIIsolationTypes, ShellHost: func(t string) bool {
			for _, e := range launcherSvc.Catalog() {
				if e.Type == t {
					return e.ShellHost
				}
			}
			return false
		}}
	}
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
	go runWhileLeader(ctx, clusterNode, probeManager.Run)
	// Leitungsprobe: gesperrt, solange ein beteiligter Node auf Sendung ist oder der Tally-Stand noch unbekannt ist.
	tallyBoard := mcrmod.NewTallyBoard()
	go tallyBoard.Watch(ctx, hub)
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
	go runWhileLeader(ctx, clusterNode, func(ctx context.Context) {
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

	// KI-Zugang (Kap. 119): nur mit OMP_MODULES_ENABLE=agentaccess.
	var agentOpts []httpapi.HandlerOption
	if modules.Active(agentaccessmod.Name) {
		agentStore, agent := newAgentAccess(database, authzStore, moduleSettings{nodeSettingsStore}, hostStore)
		agent.Asset = func(id string) (string, bool) {
			a, err := assetStore.GetAsset(id)
			return a.Title, err == nil
		}
		agentOpts = append(agentOpts, httpapi.WithAgentAccess(agent))
		go watchAgentExpiry(ctx, clusterNode, agentStore, alertSink, domainAuditStore)
	}

	if opt, err := startIS10(ctx, database, is10Users{auth: authSvc, authz: authzStore}, secretBox); err != nil {
		slog.Error("IS-10 setup failed", "error", err)
		os.Exit(1)
	} else if opt != nil {
		agentOpts = append(agentOpts, opt)
	}

	// Neustart von Orchestrator und Hosts aus der Oberfläche (Kap. 135).
	restartDeps := httpapi.RestartDeps{
		Roles:     workflowSvc.RolesOn,
		Instances: maintenanceInstances{launcherSvc}.ListOnHost,
		AgentInfo: func(hostID string) (hostrestart.AgentInfo, error) { return hostAgentInfo(launcherNATS, hostID) },
		ApplyMember: func(ctx context.Context, addr string, term uint64) error {
			return clusterRollout.Members.Apply(ctx, addr, clusterupdate.KindRestart, "", "", term)
		},
	}
	if cfg.SupervisorURL != "" {
		restartDeps.LocalRestart = supervisorClient.TriggerRestart
	}
	restartDeps.Hosts = &hostrestart.Manager{
		Maint: maintenanceMgr,
		Send:  func(hostID string, mode hostrestart.Mode) error { return sendHostRestart(launcherNATS, hostID, mode) },
		Started: func(hostID string) (time.Time, error) {
			i, err := hostAgentInfo(launcherNATS, hostID)
			return i.StartedAt, err
		},
	}

	registerOpsMetrics(ctx, clusterNode, database, busUp, func() (online, offline, maint int) {
		all, err := hostStore.ListHosts()
		if err != nil {
			return
		}
		for _, h := range all {
			if m, ok := hostMetricsTracker.Get(h.ID); ok && !m.Goodbye && time.Since(m.ReceivedAt) < 30*time.Second {
				online++
			} else {
				offline++
			}
			if _, on := maintenanceMgr.Status(h.ID); on {
				maint++
			}
		}
		return
	})
	handler := httpapi.NewHandler(cfg, store, hub, graphSvc, layoutStore, snapshotSvc, launcherSvc, consoleResolver, nodeHTTPClient, authSvc, authzStore, audit.NewAsyncLogger(auditStore, 16384), auditStore, hostStore, hostMetricsTracker, hostHistory, workflowSvc, placementEngine, profileStore, placementThresholds, nodeSettingsStore, backupSvc, supervisorClient, clusterNode, ioPortStore, logStore, logPublisher, processStore, processEngine, assetStore, httpapi.WithBusStatus(func() (bool, bool) { return busUp(), clusterNode.IsLeader() }), httpapi.WithAlarmAckStore(alarmacks.NewStore(database)), httpapi.WithScriptCommands(scriptCommandNames), httpapi.WithFFmpegTools(ffmpegToolsStore), httpapi.WithDomainAudit(domainAuditStore, domainAuditStore), httpapi.WithAssetLinks(assetLinkStore), httpapi.WithStorageBackends(storageBackendSvc), httpapi.WithOrganizations(orgStore), httpapi.WithGroups(groupStore), httpapi.WithAccessRules(accessRuleStore, accessEngine), httpapi.WithDirectory(dirMgr, dirMap), httpapi.WithSigningKeyRotator(rotateSigningKey), httpapi.WithSourceTags(sourcetags.NewStore(database)), httpapi.WithSourceNamer(mcrMod.SourceName), httpapi.WithMXLDomains(mxlDomainStore), httpapi.WithFlowState(flowSampler), httpapi.WithWorkflowRuns(workflowRunStore), httpapi.WithUpdates(updateSvc, supervisorClient, backupSvc), httpapi.WithUpdateDistributor(updateDist), httpapi.WithCatalogDistributor(catalogDist), httpapi.WithFunctionDirectory(functionDir), httpapi.WithHostSoftware(hostSoftwareSvc), httpapi.WithClusterRollout(clusterRollout, clusterRolloutToken), httpapi.WithLeaderForwarding(httpapi.LeaderForwarding{Key: clusterRolloutToken, SelfURL: cfg.OrchestratorURL, Prepare: maintenanceMgr.Restore}), httpapi.WithNodeVersions(nodeVersionStore), httpapi.WithSettings(nodeOptionStore, systemSettingsStore, startupSkipped), httpapi.WithAlertMail(alertMailStore), httpapi.WithAlertStatus(alertStatusFn), httpapi.WithLocations(locations.NewStore(database)), httpapi.WithMaintenance(maintenanceMgr), httpapi.WithRestart(restartDeps), httpapi.WithProfile(profileName, profileFindings), httpapi.WithDBHealth(func(ctx context.Context) (housekeeping.Health, error) {
		h, err := housekeeping.CheckHealth(ctx, database)
		housekeeping.AddVolume(&h, os.Getenv("OMP_DB_VOLUME_PATH"))
		return h, err
	}), httpapi.WithMediaKPI(kpiTracker), httpapi.WithPortStats(portTracker), httpapi.WithSeries(seriesStore), httpapi.WithBaseline(func(ctx context.Context, label, metric string, from, to time.Time) []trends.Band {
		pts, err := trendCol.History(ctx, "diag:"+label, "diag."+metric)
		if err != nil {
			return []trends.Band{}
		}
		return trends.Bands(pts, from, to, time.Now())
	}), httpapi.WithShm(shmNow), httpapi.WithPortHints(func() []why.PortHint { return portHints(portTracker.All()) }), httpapi.WithProbes(probeManager), httpapi.WithLineTest(lineTester), httpapi.WithFit(func(ctx context.Context, nodeType, host string) trends.Fit {
		cpu, known := 0.0, false
		if host == "" {
			host = "local"
			if lh := launcherSvc.LocalHost(); lh != nil {
				cpu, known = lh.CPUPercent, true
			}
		} else if m, ok := hostMetricsTracker.Get(host); ok && time.Since(m.ReceivedAt) < 30*time.Second {
			cpu, known = m.CPUPercent, true
		}
		pts, err := trendCol.History(ctx, fitSubject(nodeType, host), "diag.fit_cpu")
		if err != nil {
			pts = nil
		}
		return trends.EvaluateFit(pts, cpu, known)
	}), httpapi.WithIncidents(incidentStore, handoverExtra), httpapi.WithNetStats(netStats), httpapi.WithNetFlows(flows.Snapshot), httpapi.WithPTPView(ptpView(netStats, store, launcherSvc, hostStore, hostMetricsTracker)), httpapi.WithHostSysinfo(launcherSvc.SysinfoOnHost), httpapi.WithTimeline(timelineSrc), httpapi.WithFreeze(freezer, freezeStore), httpapi.WithTrends(trendAnalyzer), httpapi.WithSupportAccess(supportaccess.NewStore(database)), httpapi.WithDelegation(extsvcMod), httpapi.OptionalUIIsolation(uiIso), httpapi.WithHostKeyRotation(func(id string) error {
		sg := hostSigner.Load()
		if sg == nil {
			return errors.New("no command channel")
		}
		return sg.Rotate(id, 5*time.Second)
	}), httpapi.WithModules(modules, moduleDeps), httpapi.WithSlots(slotSources(modules, extsvcMod, mcrMod, launcherSvc)), httpapi.Options(agentOpts...))

	startModules(ctx, modules, moduleDeps, clusterNode)

	startPprof()
	slog.Info("starting orchestrator",
		"listen", cfg.Listen,
		"registry_url", cfg.RegistryURL,
		"nats_url", config.RedactURLs(cfg.NatsURL),
		"ui_dir", cfg.UIDir,
	)

	if uiIso != nil {
		tokens, _ := os.ReadFile(filepath.Join(cfg.UIDir, "design-tokens.css"))
		kit, _ := os.ReadFile(filepath.Join(cfg.UIDir, "dist", "node-ui-kit.js"))
		uiSrv := &http.Server{Addr: cfg.UIOriginListen, Handler: httpapi.LimitRequests(uiMgr.Handler(uiorigin.Config{
			Main: handler, ExtraPaths: cfg.UIIsolationExtra, HostJS: []byte(uiorigin.HostJS), DesignTokens: tokens, KitJS: kit,
			NodeHosts: func() []string { return httpapi.NodeHosts(store.List()) },
		}))}
		httpapi.ConfigureServer(uiSrv)
		go func() {
			if err := uiSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				slog.Error("zweiter Ursprung für Node-Oberflächen gestoppt", "error", err)
			}
		}()
		slog.Info("Node-Oberflächen isoliert (zweiter Ursprung)", "listen", cfg.UIOriginListen, "types", cfg.UIIsolationTypes, "extraPaths", cfg.UIIsolationExtra)
	}
	srv := &http.Server{Addr: cfg.Listen, Handler: httpapi.LimitRequests(handler)}
	httpapi.ConfigureServer(srv)
	endRequests := cancellableRequests(srv)
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if err != nil && err != http.ErrServerClosed {
			slog.Error("orchestrator stopped", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		// SIGTERM/SIGINT (z. B. deploy/dev/stop-omp.sh): sauber
		// herunterfahren statt nur auf das nächste SIGKILL zu warten —
		// ctx wurde bisher nur an den Poller weitergereicht, ohne dass
		// der HTTP-Server je darauf reagierte.
		slog.Info("shutdown signal received, draining")
		drain(srv, endRequests, time.Second, 3*time.Second)
	}
}

// hostCommand schickt dem Host-Agent ein (signiertes) Kommando ohne Parameter und liefert dessen Detail-Text.
func hostCommand(bus launcher.NATSRequester, hostID, action string) (string, error) {
	if bus == nil {
		return "", errors.New("kein Kommandokanal zu den Hosts (NATS)")
	}
	payload, err := json.Marshal(map[string]string{"action": action})
	if err != nil {
		return "", err
	}
	data, err := bus.RequestBytes(fmt.Sprintf("omp.host.%s.cmd", hostID), payload, 3*time.Second)
	if err != nil {
		return "", fmt.Errorf("Host-Agent nicht erreichbar: %w", err)
	}
	var resp struct {
		OK     bool   `json:"ok"`
		Error  string `json:"error"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", err
	}
	if !resp.OK {
		return "", errors.New(resp.Error)
	}
	return resp.Detail, nil
}

func hostAgentInfo(bus launcher.NATSRequester, hostID string) (hostrestart.AgentInfo, error) {
	var info hostrestart.AgentInfo
	detail, err := hostCommand(bus, hostID, "agent-info")
	if err == nil {
		err = json.Unmarshal([]byte(detail), &info)
	}
	return info, err
}

func sendHostRestart(bus launcher.NATSRequester, hostID string, mode hostrestart.Mode) error {
	action := "restart-agent"
	if mode == hostrestart.ModeReboot {
		action = "reboot"
	}
	_, err := hostCommand(bus, hostID, action)
	return err
}

// maintenanceInstances liefert dem Wartungsmodus die auf einem Host laufenden Instanzen.
type maintenanceInstances struct{ l *launcher.Launcher }

func (m maintenanceInstances) ListOnHost(hostID string) []maintenance.Item {
	var out []maintenance.Item
	bound := map[string]bool{}
	for _, e := range m.l.Catalog() {
		if e.HostBound {
			bound[e.Type] = true
		}
	}
	for _, inst := range m.l.List() {
		if inst.HostID == hostID {
			reason := maintenance.ReasonStandalone
			if bound[inst.Type] {
				reason = maintenance.ReasonHostBound
			}
			out = append(out, maintenance.Item{Kind: "instance", InstanceID: inst.ID, Label: inst.Label, Reason: reason})
		}
	}
	return out
}

// getEnvIntMain liest eine ganze Zahl aus der Umgebung (Standard bei fehlender/ungültiger Angabe).
// catalogBundleDir: Zwischenspeicher der gebauten Microservice-Bundles (Kap. 85).
func catalogBundleDir(updateDir string) string {
	if d := os.Getenv("OMP_CATALOG_BUNDLE_DIR"); d != "" {
		return d
	}
	return filepath.Join(updateDir, "catalog-bundles")
}

func getEnvIntMain(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// freezeFileName: Dateiname einer Pipeline-Momentaufnahme („Kamera-1-1a2b3c4d.json“).
func freezeFileName(label, id string) string {
	var b strings.Builder
	for _, r := range label {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteRune('-')
		}
	}
	if b.Len() == 0 {
		b.WriteString("node")
	}
	return b.String() + "-" + id[:min(8, len(id))] + ".json"
}

// announceToLeader: solange diese Instanz Follower ist und das FSM ihre eigene HTTP-Adresse nicht (oder anders) kennt,
// wird sie dem Leader gemeldet.
func announceToLeader(ctx context.Context, n *cluster.Node, selfURL string, m *clusterupdate.HTTPMembers) {
	if selfURL == "" || m.Token == "" {
		return
	}
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if n.IsLeader() {
			continue
		}
		st := n.Status()
		if st.LeaderHTTPAddr == "" || st.PeerHTTPAddrs[st.NodeID] == selfURL {
			continue
		}
		actx, cancel := context.WithTimeout(ctx, 5*time.Second)
		if err := m.Announce(actx, st.LeaderHTTPAddr, st.NodeID, selfURL); err != nil {
			slog.Debug("cluster: Adress-Meldung an Leader fehlgeschlagen", "error", err)
		}
		cancel()
	}
}

// groupDirectory passt den Gruppenspeicher an workflows.GroupDirectory an.
type groupDirectory struct{ store *groups.Store }

func (d groupDirectory) GroupName(id string) (string, bool) {
	g, err := d.store.Get(id)
	if err != nil {
		return "", false
	}
	return g.Name, true
}

func (d groupDirectory) GroupIDByName(name string) (string, bool) {
	list, err := d.store.List()
	if err != nil {
		return "", false
	}
	for _, g := range list {
		if g.Name == name {
			return g.ID, true
		}
	}
	return "", false
}

// hostDirectory passt den Hostspeicher an workflows.HostDirectory an.
type hostDirectory struct{ store *hosts.Store }

func (d hostDirectory) HostLabel(id string) (string, bool) {
	list, err := d.store.ListHosts()
	if err != nil {
		return "", false
	}
	for _, h := range list {
		if h.ID == id {
			return h.Label, true
		}
	}
	return "", false
}

// liveSetting liest einen Betriebswert bei jedem Aufruf neu: gespeicherte Überschreibung, sonst Umgebung/Standard.
func liveSetting(store *runtimesettings.Store, base config.Config) func(string) int {
	return func(key string) int {
		d, ok := runtimesettings.Find(key)
		if !ok {
			return 0
		}
		if ov, err := store.Overrides(); err != nil {
			slog.Warn("einstellungen: nicht lesbar, Aufräumen ausgesetzt", "error", err)
			return 0 // lieber nichts löschen als mit der falschen Frist
		} else if raw, set := ov[key]; set {
			if v, err := d.Parse(raw); err == nil {
				return int(v)
			}
		}
		v, _ := strconv.Atoi(d.Value(&base))
		return v
	}
}

// mxlHistorySource: Puffer je MXL-Fluss für jeden Node-Start — der gespeicherte Betriebswert gilt sofort (ohne Neustart des
// Orchestrators), sonst der Startwert. Kurz zwischengespeichert, damit ein Workflow-Start nicht je Rolle die DB fragt.
func mxlHistorySource(store *runtimesettings.Store, startup int) func() int {
	var mu sync.Mutex
	var at time.Time
	val := startup
	return func() int {
		mu.Lock()
		defer mu.Unlock()
		if store != nil && time.Since(at) > 10*time.Second {
			at = time.Now()
			val = startup
			if ov, err := store.Overrides(); err == nil {
				if v, err := strconv.Atoi(ov["OMP_MXL_HISTORY_MS"]); err == nil && v > 0 {
					val = v
				}
			}
		}
		return val
	}
}
