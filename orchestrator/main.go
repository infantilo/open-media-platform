package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/cluster"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/clusterupdate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/config"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/groups"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostcmd"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostrestart"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ioports"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/maintenance"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/runtimesettings"
	"github.com/nats-io/nats.go"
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
func runWhileLeader(ctx context.Context, clusterNode *cluster.Node, name string, fn func(context.Context)) {
	fn = leaderProcs.track(name, fn)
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
	a := &app{}
	defer a.close()
	a.startBase()
	a.startPlatform()
	a.startLauncher()
	a.startIdentity()
	a.startHosts()
	a.startWorkflows()
	a.startAlerting()
	a.startContent()
	a.startMaintenance()
	a.startModuleServices()
	a.startObservability()
	a.requireWired()
	a.serve()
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
