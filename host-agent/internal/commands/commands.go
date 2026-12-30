// Package commands verarbeitet Start-/Stop-Kommandos, die der
// Orchestrator über NATS Request/Reply schickt (ARCHITECTURE.md §18.5,
// UMSETZUNG.md D6 Teil 2: "Instanz-Launcher wird Remote-fähig") — das
// Host-Agent-Gegenstück zu orchestrator/internal/launcher.
//
// Seit S3 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) meldet der
// Executor ein unerwartetes Prozessende zusätzlich als NATS-Event
// (omp.host.<hostId>.events) an den Orchestrator zurück — das
// Gegenstück zu orchestrator/internal/launcher.supervise()'s lokalem
// cmd.Wait()-Ende. Die eigentliche Crash-Loop-Bremse/Neustart-
// Entscheidung bleibt beim Orchestrator (Launcher.HandleRemoteExit):
// der Host-Agent meldet nur den Fakt "Instanz X mit Exit-Code Y
// beendet", trifft selbst keine Wiederanlauf-Entscheidung — dieselbe
// Verantwortungsteilung wie beim Start-Kommando (Agent führt aus, der
// Orchestrator entscheidet).
package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/infantilo/openmediaplatform/host-agent/internal/catalog"
	"github.com/infantilo/openmediaplatform/host-agent/internal/jobs"
	"github.com/infantilo/openmediaplatform/host-agent/internal/microsvc"
	"github.com/infantilo/openmediaplatform/host-agent/internal/mxlflows"
	"github.com/infantilo/openmediaplatform/jobwire"
	"github.com/infantilo/openmediaplatform/nodeoptions"
	"github.com/infantilo/openmediaplatform/podmanrun"
)

// Publisher ist die von Executor für ExitEvent-Publishing (S3) genutzte
// Teilmenge von *nats.Conn — als Interface gehalten, damit Tests einen
// Fake statt einer echten NATS-Verbindung einsetzen können (gleiches
// Muster wie orchestrator/internal/launcher.NATSRequester).
type Publisher interface {
	Publish(subject string, data []byte) error
}

// stopGracePeriod ist die Wartezeit zwischen SIGTERM und SIGKILL —
// gleicher Wert wie orchestrator/internal/launcher.
const stopGracePeriod = 3 * time.Second

// crashStderrLines — gleicher Wert/Zweck wie
// orchestrator/internal/launcher.crashStderrLines.
const crashStderrLines = 5

// allowedExtraEnvKeys ist die Allowlist für Request.ExtraEnv (S3) —
// **nicht** frei durchgereicht, sonst könnte ein kompromittierter/
// fehlerhafter Orchestrator beliebige Umgebungsvariablen in einen
// Subprozess auf diesem Host einschleusen. Das widerspräche der
// dokumentierten Sicherheitsgrenze (Paketkommentar oben: "der
// Agent-lokale Katalog entscheidet, was läuft", nicht der
// Orchestrator) — die Allowlist ist die gleiche Grenze, nur für
// Umgebungsvariablen statt für den Node-Typ. Zunächst nur die beiden
// Kapitel-15-Werte (Workflow-Auflösung); Erweiterung ist additiv, kein
// Format-Wechsel.
var allowedExtraEnvKeys = map[string]bool{
	"OMP_WIDTH":  true,
	"OMP_HEIGHT": true,
	// Getrennte MXL-Domain (Kap. 103): nur der NAME; den Pfad leitet buildEnv aus der lokalen Standarddomain ab.
	podmanrun.DomainNameKey:       true,
	podmanrun.TargetDomainNameKey: true, // Zieldomain einer Domain-Brücke
	podmanrun.HistoryKey:          true, // Puffer je MXL-Fluss (ms), als Domänenoption geschrieben
	podmanrun.SandboxKey:          true, // abgeschottete Domain: Node in der Mount-Sandbox starten
	"OMP_WORKFLOW_ID":             true, // 2026-09-30: Workflow-Zugehörigkeit als NMOS-Node-Tag, s. workflows/state.go workflowIDEnvKey
	// Kap. 81: stabiler Zustandsschlüssel der Instanz (launcher.StateKeyEnv) — der Orchestrator setzt ihn bei JEDEM Start;
	// ohne diesen Eintrag lehnte der Agent jeden Remote-Start ab. Nur ein Dateiname-Baustein, kein Geheimnis.
	"OMP_STATE_KEY": true,
	// Latenzausgleich eines Workflows (Kap. 129): Ja/Nein und eine Zahl in ms, kein Pfad.
	"OMP_SYNC_ALIGN":     true,
	"OMP_SYNC_OUTPUT_MS": true,
	"OMP_ROLE_SEED":      true, // Bug 2026-08-10: stabile node_id/device_id über einen Workflow-Neustart hinweg, s. workflows/state.go withRoleSeed
	// D13-Fix (2026-08-20): Role.RequiredIOPort (workflows/ioports.go
	// ioPortExtraEnv) reicht den geclaimten physischen Port an die
	// Instanz weiter — auf einem lokal (Orchestrator-Prozess selbst)
	// gestarteten Node griff das bereits, auf einem per Host-Agent
	// entfernt gestarteten Node (der eigentliche Zielfall für I/O-Karten,
	// die typischerweise NICHT auf der Orchestrator-Maschine stecken)
	// lehnte diese Allowlist die Anfrage bislang komplett ab
	// ("extraEnv key ... not allowed") — live mit einem echten Host-Agent
	// gefunden, s. docs/decisions.md.
	"OMP_CARD_PORTS":  true,
	"OMP_CARD_VENDOR": true,
	// Die Programm-/Rollenformate setzen zusätzlich zur Auflösung die Bildrate (workflows/formats.go
	// formatExtraEnv): ohne diese beiden Schlüssel lehnte der Agent jeden Remote-Start eines Workflows
	// mit Format ab ("extraEnv key OMP_FRAMERATE_DEN not allowed"). OMP_ME_LEVELS: Role.MixerLevels.
	"OMP_MIXER_PST_OUTPUT": true,
	"OMP_HTTPS_PORT":       true,
	// Plugin-Host (Kapitel 139), ebenfalls Role.Env.
	"OMP_PLUGIN_LAYOUT":          true,
	"OMP_PLUGIN_LATENCY_RESERVE": true,
	"OMP_DEINTERLACE_METHOD":     true, // Role.Env (workflows/formats.go allowedRoleEnv)
	"OMP_FRAMERATE_NUM":          true,
	"OMP_FRAMERATE_DEN":          true,
	"OMP_ME_LEVELS":              true,
	// Playout-Puffer (Kapitel 39, Role.Env): Tiefe, Wiederaufnahme, Haltebild, Speichergrenze, Kanäle.
	"OMP_BUFFER_MS":          true,
	"OMP_RESUME_MS":          true,
	"OMP_REFILL_PERMILLE":    true,
	"OMP_RADIO_TARGET_LABEL": true, "OMP_STUDIO_MIXER_LABEL": true, "OMP_STUDIO_GPIO_LABEL": true, "OMP_GPIO_INPUTS": true, "OMP_GPIO_OUTPUTS": true, // Radio-Moderationsplatz (Kap. 89)
	"OMP_AUDIO_MIXER_AUTO_AUDIO_ROLES": true,                                                                                                                                                                         // Mischer: reine Ton-Rollen selbst auf Kanäle legen
	"OMP_FAILOVER_VIDEO":               true, "OMP_FAILOVER_PROFILE": true, "OMP_FAILOVER_WIDTH": true, "OMP_FAILOVER_HEIGHT": true, "OMP_FAILOVER_FPS": true, "OMP_FAILOVER_CLIP": true, "OMP_FAILOVER_STILL": true, // Havarieumschalter
	// Hauptkontrollraum (Kapitel 106.10, modules/mcr RoleEnvHook): Startumgebung der Leitungs-Nodes aus der Datenbank.
	"OMP_HOUSE_FORMAT": true, "OMP_NORMALIZE_MODE": true, "OMP_AUDIO_MAP": true,
	"OMP_CONTRIB_URI": true, "OMP_CONTRIB_MODE": true, "OMP_CONTRIB_LATENCY_MS": true, "OMP_CONTRIB_STREAMID": true, "OMP_CONTRIB_AUDIO_PIDS": true,
	"OMP_CONTRIB_RELAY_URI": true, "OMP_CONTRIB_RELAY_MODE": true, "OMP_CONTRIB_PASSPHRASE_FILE": true,
	"OMP_CONTRIB_AUDIO_BITRATE_KBPS": true, "OMP_CONTRIB_VIDEO_ENABLED": true, "OMP_CONTRIB_VIDEO_BITRATE_KBPS": true,
	"OMP_CONTRIB_AUDIO_ENABLED": true, "OMP_CONTRIB_AUDIO_TRACKS": true, "OMP_CONTRIB_VIDEO_QUALITY": true,
	"OMP_2110_GATEWAY_LISTEN_PORT": true, "OMP_2110_GATEWAY_MULTICAST_GROUP": true, "OMP_2110_GATEWAY_WIDTH": true, "OMP_2110_GATEWAY_HEIGHT": true,
	"OMP_2110_GATEWAY_FPS_NUM": true, "OMP_2110_GATEWAY_FPS_DEN": true, "OMP_2110_GATEWAY_AUDIO_LISTEN_PORT": true,
	"OMP_2110_GATEWAY_AUDIO_MULTICAST_GROUP": true, "OMP_2110_GATEWAY_AUDIO_CHANNELS": true,
	// Eigene GStreamer-Pipeline (Kapitel 110): nur Vorlagen-KENNUNG und Startwerte; Vorlagenverzeichnis und Positivliste legt allein
	// der Administrator dieses Rechners fest.
	"OMP_GST_TEMPLATE": true, "OMP_GST_PARAMS": true,
	"OMP_SCOPE_MODE": true, "OMP_HLS_URL": true, "OMP_HLS_MAX_BITRATE_KBPS": true,
	// Host-Brücken beim Umzug (Kap. 108, hostbridge): Format/Adressen der Gateway-Ketten und Herkunftsmarken.
	"OMP_FABRICS_WIDTH": true, "OMP_FABRICS_HEIGHT": true, "OMP_FABRICS_FPS_NUM": true, "OMP_FABRICS_FPS_DEN": true,
	"OMP_FABRICS_TARGET_URL": true, "OMP_FABRICS_PROVIDER": true,
	"OMP_2110_GATEWAY_DEST_HOST": true, "OMP_2110_GATEWAY_DEST_PORT": true,
	"OMP_AES67_GATEWAY_LISTEN_PORT": true, "OMP_AES67_GATEWAY_DEST_HOST": true, "OMP_AES67_GATEWAY_DEST_PORT": true,
	"OMP_AES67_GATEWAY_CHANNELS": true, "OMP_AES67_GATEWAY_SAMPLE_RATE": true,
	"OMP_SRT_GATEWAY_WIDTH": true, "OMP_SRT_GATEWAY_HEIGHT": true, "OMP_SRT_GATEWAY_FPS": true,
	"OMP_SRT_GATEWAY_SRT_URI": true, "OMP_SRT_GATEWAY_ST2110_HOST": true, "OMP_SRT_GATEWAY_ST2110_PORT": true,
	"OMP_BRIDGE_OWNER": true, "OMP_BRIDGE_ID": true, "OMP_BRIDGE_ROLE": true,
	"OMP_HOLD_MODE":      true,
	"OMP_BUFFER_MAX_MIB": true,
	"OMP_AUDIO_CHANNELS": true,
	// Ziele der Playout-Automation, aus den Rollen des Workflows vorbelegt (workflows/autotargets.go).
	"OMP_PLAYOUT_TARGET_PLAYER_A_LABEL":    true,
	"OMP_PLAYOUT_TARGET_PLAYER_B_LABEL":    true,
	"OMP_PLAYOUT_TARGET_MIXER_LABEL":       true,
	"OMP_PLAYOUT_TARGET_AUDIO_MIXER_LABEL": true,
	"OMP_PLAYOUT_TARGET_GRAPHICS_LABEL":    true,
}

// Request ist die auf omp.host.<hostId>.cmd empfangene Nachricht.
type Request struct {
	// Domain: Name einer getrennten MXL-Domain für die Aktion "mxl-flows" (leer/"default" = Standarddomain), Kap. 103.
	Domain     string `json:"domain,omitempty"`
	Action     string `json:"action"` // "start" | "stop" | "update"
	TraceID    string `json:"traceId,omitempty"`
	Type       string `json:"type,omitempty"`
	InstanceID string `json:"instanceId"`
	Label      string `json:"label,omitempty"`
	// ExtraEnv überschreibt den Katalog-eigenen env-Block für passende
	// Schlüssel (S3, gleiches Feld/Zweck wie
	// orchestrator/internal/launcher.Start — Kapitel-15-Workflow-
	// Settings wie die Programm-Auflösung). Jeder Schlüssel muss in
	// allowedExtraEnvKeys stehen, sonst lehnt start() die gesamte
	// Anfrage ab (s. Feld-Kommentar dort).
	ExtraEnv map[string]string `json:"extraEnv,omitempty"`
	// LaunchSecret (ARCHITECTURE.md §24.1) — Live-Fund 2026-09-11 beim
	// Verifizieren von Kapitel 6 Teil 7: bis hierhin bekam eine remote-
	// host-gestartete Instanz weder dieses Secret noch
	// OMP_ORCHESTRATOR_URL mit (dokumentierte Lücke, s. orchestrator/
	// internal/launcher.Instance.LaunchSecret-Doku, "Remote-Host-Agent-
	// Pfad bekommt das noch nicht mit") — jeder Fernaufruf eines
	// gestarteten Control-Plane-Nodes (z. B. omp-playout-automation)
	// schlug dadurch mit "kein Service-Token verfügbar" fehl, sobald er
	// nicht auf dem Orchestrator-eigenen Host lief. Leer = Katalog-
	// Einträge, die kein Service-Token brauchen (fast alle) — harmlos,
	// kein Node liest eine ungenutzte Env-Variable.
	LaunchSecret string `json:"launchSecret,omitempty"`
	// Secrets: verschlüsselte Passphrase-Dateien je Variable (secrets.go).
	Secrets map[string]string `json:"secrets,omitempty"`
	// NodeAPIToken (Audit 2026-10-23 B1): Node-API-Token der Plattform; der gestartete Node bekommt es als OMP_NODE_API_TOKEN und verlangt es dann
	// in jeder Anfrage an seine HTTP-API. Es kommt nur in signierten Startkommandos (s. cmdauth) und nicht über ExtraEnv.
	NodeAPIToken string `json:"nodeApiToken,omitempty"`
	// NodePeerToken: bei "Token je Host" das eingeschränkte Token für Node-zu-Node-Aufrufe (OMP_NODE_PEER_TOKEN).
	NodePeerToken string `json:"nodePeerToken,omitempty"`
	// ServiceToken (Kapitel 48): Dienst-Token des Orchestrators; der gestartete Node bekommt es als OMP_SERVICE_TOKEN (nimmt Dienst-Routen
	// nur damit an). Leer (älterer Orchestrator) = der Wert aus der Umgebung des Agents wird vererbt, falls gesetzt.
	ServiceToken string `json:"serviceToken,omitempty"`
	// System-Update (Action "update", s. update.go): Pfad (relativ zum
	// eigenen Orchestrator, inkl. Einmal-Token), erwartete Version und
	// SHA-256 des Pakets.
	// Options (Kapitel 29): vom Orchestrator gewünschte Node-Optionen (Umgebungsvariablen).
	// Anders als ExtraEnv KEINE feste Allowlist, sondern das agent-LOKALE Schema
	// (node-options.json neben dem Katalog): nur dort für diesen Typ deklarierte Schlüssel
	// werden übernommen, jeder Wert wird auf DIESEM Host geprüft (Pfade gegen sein
	// Dateisystem). Unbekannte Schlüssel werden ignoriert und gemeldet (Response.Detail),
	// ein ungültiger Wert eines deklarierten Schlüssels lässt den Start scheitern.
	Options map[string]string `json:"options,omitempty"`
	// CommandKey: Action "provision-key" (jobwire.ActionProvisionKey) — der Schlüssel für signierte Kommandos.
	CommandKey string `json:"commandKey,omitempty"`
	// Path/Kind: Action "check-path" — Pfadprüfung auf diesem Host (Antwort: Detail = JSON).
	Path string `json:"path,omitempty"`
	Kind string `json:"kind,omitempty"`
	// FileOp: Action "files" (Kap. 86) — Dateiliste/Existenzprüfung/Papierkorb in einer Wurzel dieses Hosts (jobwire.RunFileOp).
	FileOp *jobwire.FileOp `json:"fileOp,omitempty"`
	// Jobs (Aktionen exec, exec-cancel, exec-list, exec-pause, exec-resume, exec-nice; docs/entwuerfe/ENTWURF-FFMPEG-HOSTWAHL.md).
	JobID    string   `json:"jobId,omitempty"`
	Tool     string   `json:"tool,omitempty"`
	Args     []string `json:"args,omitempty"`
	TimeoutS int      `json:"timeoutS,omitempty"`
	Nice     int      `json:"nice,omitempty"`
	// Version: gewünschte Version eines importierten Microservice (Kap. 85); leer = neueste installierte.
	Version string `json:"version,omitempty"`
	// Bundle (Aktionen catalog-install/-remove, s. microsvc.go): Download-Pfad, Prüfsumme usw.
	BundlePath   string `json:"bundlePath,omitempty"`
	BundleSHA256 string `json:"bundleSha256,omitempty"`
	// DistKey: öffentlicher Verteilschlüssel (Action catalog-trust).
	DistKey       string `json:"distKey,omitempty"`
	UpdatePath    string `json:"updatePath,omitempty"`
	UpdateVersion string `json:"updateVersion,omitempty"`
	UpdateSHA256  string `json:"updateSha256,omitempty"`
}

// Response ist die Antwort auf Request.
type Response struct {
	OK    bool   `json:"ok"`
	PID   int    `json:"pid,omitempty"`
	Error string `json:"error,omitempty"`
	// Port/Address: Weboberfläche einer gestarteten Fremdfunktion (Katalogfeld foreign).
	Port    int    `json:"port,omitempty"`
	Address string `json:"address,omitempty"`
	// Detail: Zusatzinformation bei Erfolg (z. B. Update-Ergebnis).
	Detail string `json:"detail,omitempty"`
}

// ExitEvent ist die auf omp.host.<hostId>.events veröffentlichte
// Nachricht (S3) — orchestrator/internal/launcher dupliziert diese
// Struktur als remoteExitEvent (gleiches Muster wie
// remoteCommand/remoteResponse für das Kommando-Wire-Format, s. dortiger
// Kommentar: eigenständige Go-Module, kein gemeinsames drittes Paket
// für ein derart schmales Format).
type ExitEvent struct {
	InstanceID string `json:"instanceId"`
	// ExitCode ist -1, wenn der Prozess durch ein Signal beendet wurde
	// (Go-Konvention, os.ProcessState.ExitCode()).
	ExitCode   int    `json:"exitCode"`
	StderrTail string `json:"stderrTail,omitempty"`
}

// runningInstance bündelt den laufenden Subprozess mit seinem
// stderr-Tail-Puffer (für ExitEvent.StderrTail bei einem unerwarteten
// Ende, gleicher Zweck wie orchestrator/internal/launcher.tailBuffer).
type runningInstance struct {
	cmd        *exec.Cmd // nil bei Container-Instanzen (Kap. 85)
	stderrTail *tailBuffer
	binPath    string // Katalog-Command[0], für die "veraltet"-Erkennung
	// containerID ist gesetzt für runner:"podman" (s. podman.go).
	containerID string
	nodeType    string
	version     string
}

// Executor führt Start-/Stop-Kommandos für die auf diesem Host lokal
// laufenden Instanzen aus.
type Executor struct {
	catalog         []catalog.Entry
	registryURL     string
	natsURL         string
	orchestratorURL string
	hostID          string
	nc              Publisher
	upd             *UpdateConfig
	// installed: per Bundle installierte Microservices (Kap. 85), nil = Funktion auf diesem Host aus.
	installed *microsvc.Store
	// nodeOptions: agent-lokales Optionsschema je Node-Typ (Kapitel 29), nil = keine Optionen.
	nodeOptions map[string][]nodeoptions.Option

	jobs *jobs.Runner
	// protected: Pfade, die Dateioperationen nie erreichen (SetProtectedPaths).
	protected []string

	secretsDir string
	secretKey  func() string

	mu        sync.Mutex
	instances map[string]*runningInstance
	// stopping merkt sich Instanz-IDs, für die stop() bereits SIGTERM/
	// SIGKILL geschickt hat (S3) — die Wait()-Goroutine in start()
	// braucht dieses Signal, um ein erwartetes Prozessende (kein
	// ExitEvent) von einem echten Absturz (ExitEvent + Crash-Loop-
	// Bremse beim Orchestrator) zu unterscheiden. Gleiche Grundidee wie
	// orchestrator/internal/launcher.supervise()'s "noch in l.instances
	// getrackt?"-Prüfung, hier als eigene Map statt als Nebenwirkung
	// der Lösch-Reihenfolge, weil instances hier weiterhin bis zum
	// tatsächlichen Prozessende gebraucht wird (Stop-Polling-Schleife
	// unten prüft "noch drin?").
	stopping map[string]bool
	// starting: Instanz-IDs, deren Start gerade läuft. Die Prüfung "läuft schon?" und das Eintragen in instances
	// liegen einen Prozessstart auseinander — zwei gleichzeitige Start-Kommandos für dieselbe ID (Wiederherstellung
	// und Abgleich des Orchestrators) starteten sonst zwei Prozesse.
	starting map[string]bool
}

// NewExecutor erstellt einen Executor. registryURL/natsURL werden an
// jede gestartete Instanz weitergereicht (dieselben Werte, mit denen
// sich der Host-Agent selbst am Facility-Bus orientiert — auf der
// Single-Host-Dev-Maschine identisch zu den Orchestrator-eigenen
// URLs, auf echten Mehr-Host-Setups Betreiberverantwortung, s.
// docs/decisions.md D6 Teil 2). hostID/nc (S3) werden für
// ExitEvent-Publishing gebraucht — nc darf nil sein (z. B. in Tests),
// dann bleibt publishExit ein No-Op statt eine Nil-Pointer-Panik.
func NewExecutor(cat []catalog.Entry, registryURL, natsURL, orchestratorURL, hostID string, nc Publisher) *Executor {
	return &Executor{
		catalog:         cat,
		registryURL:     registryURL,
		natsURL:         natsURL,
		orchestratorURL: orchestratorURL,
		hostID:          hostID,
		nc:              nc,
		instances:       map[string]*runningInstance{},
		stopping:        map[string]bool{},
	}
}

// SetNodeOptions setzt das agent-lokale Optionsschema (Kapitel 29).
func (e *Executor) SetNodeOptions(schema map[string][]nodeoptions.Option) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nodeOptions = schema
}

// applyOptions prüft die gewünschten Optionen gegen das lokale Schema und liefert die
// zu setzenden Variablen sowie die ignorierten Schlüssel.
func (e *Executor) applyOptions(nodeType string, want map[string]string) (valid map[string]string, ignored []string, err error) {
	e.mu.Lock()
	schema := e.nodeOptions[nodeType]
	e.mu.Unlock()
	valid = map[string]string{}
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		opt, ok := nodeoptions.Find(schema, k)
		if !ok {
			ignored = append(ignored, k)
			continue
		}
		v, _, verr := nodeoptions.Validate(opt, want[k])
		if verr != nil {
			return nil, nil, fmt.Errorf("%s: %w", k, verr)
		}
		if v != "" {
			valid[k] = v
		}
	}
	return valid, ignored, nil
}

// InstanceInfo ist eine minimale Momentaufnahme einer laufenden
// Instanz (nur ID+PID) — für die Pro-Instanz-Telemetrie in main.go
// (Kapitel 14 Teil 2, docs/END-GOAL-FEATURES.md §14.3b), kein
// vollständiger State-Export.
type InstanceInfo struct {
	InstanceID string
	PID        int
	// Outdated: das Binary wurde seit dem Prozessstart ersetzt (Update).
	Outdated bool
}

// StartingIDs: Instanzen, deren Start gerade läuft.
func (e *Executor) StartingIDs() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, 0, len(e.starting))
	for id := range e.starting {
		out = append(out, id)
	}
	return out
}

// Instances liefert eine Momentaufnahme aller aktuell laufenden
// Instanzen (nur ID+PID).
func (e *Executor) Instances() []InstanceInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]InstanceInfo, 0, len(e.instances))
	for id, ri := range e.instances {
		if ri.containerID != "" {
			out = append(out, InstanceInfo{InstanceID: id, PID: podmanrun.PID(ri.containerID)})
			continue
		}
		pid := ri.cmd.Process.Pid
		out = append(out, InstanceInfo{InstanceID: id, PID: pid, Outdated: binaryNewerThanProcess(ri.binPath, pid)})
	}
	return out
}

// Handle verarbeitet eine eingehende Anfrage und liefert die Antwort.
func (e *Executor) Handle(req Request) Response {
	switch req.Action {
	case "start":
		return e.start(req)
	case "stop":
		return e.stop(req)
	case "kill":
		return e.kill(req)
	case "update":
		return e.update(req)
	case "software":
		return e.software()
	case "agent-info":
		return e.agentInfo()
	case "restart-agent":
		return e.restartAgent()
	case "reboot":
		return e.reboot()
	case "catalog-trust", "catalog-install", "catalog-remove", "catalog-list":
		return e.handleMicroservice(req)
	case "mxl-heads":
		// Schreibstände der Flows für die Messung der Leitungen (klein und häufig, anders als mxl-flows).
		dir := podmanrun.MxlDomainPath()
		if req.Domain != "" && req.Domain != "default" {
			dp, ok := podmanrun.DomainPath(req.Domain)
			if !ok {
				return Response{OK: false, Error: "invalid domain name"}
			}
			dir = dp
		}
		data, _ := json.Marshal(mxlflows.Probes(dir, mxlflows.Options{}))
		return Response{OK: true, Detail: string(data)}
	case "mxl-flows":
		// Flows einer MXL-Domain dieses Hosts mit Schreiber und Rest-Erkennung (Admin → MXL-Flows für entfernte Hosts).
		dir := podmanrun.MxlDomainPath()
		if req.Domain != "" && req.Domain != "default" {
			dp, ok := podmanrun.DomainPath(req.Domain)
			if !ok {
				return Response{OK: false, Error: "invalid domain name"}
			}
			dir = dp
		}
		flows, err := mxlflows.Scan(dir, mxlflows.Options{})
		if err != nil {
			return Response{OK: false, Error: err.Error()}
		}
		data, _ := json.Marshal(map[string]any{"domain": dir, "flows": flows})
		return Response{OK: true, Detail: string(data)}
	case "check-path":
		if req.Path == "" {
			return Response{OK: false, Error: "path required"}
		}
		data, _ := json.Marshal(nodeoptions.CheckPath(req.Path, req.Kind))
		return Response{OK: true, Detail: string(data)}
	case jobwire.ActionFiles:
		return e.handleFiles(req)
	case "list-cards":
		// Erkannte Anschlüsse der Capture-Karten dieses Hosts (Start-Assistent, Kap. 76): das Karten-Node-Binary
		// fragt die Herstellerplugins ab (`--list-cards`) und gibt JSON aus.
		entry, ok := catalog.Find(e.catalog, "omp-capture-card")
		if !ok || len(entry.Command) == 0 {
			return Response{OK: true, Detail: "[]"}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, entry.Command[0], append(append([]string{}, entry.Command[1:]...), "--list-cards")...).Output()
		if err != nil {
			return Response{OK: false, Error: fmt.Sprintf("Kartenerkennung: %v", err)}
		}
		if !json.Valid(out) {
			return Response{OK: false, Error: "Kartenerkennung: keine gültige JSON-Ausgabe"}
		}
		return Response{OK: true, Detail: strings.TrimSpace(string(out))}
	case jobwire.ActionSysinfo:
		// Nur Lesen: Platten, Speicher, Last, Prozesse, Kernel-Meldungen dieses Rechners (Support, Kap. 72).
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		targets := []jobwire.DiskTarget{{Path: "/", Label: "System"}}
		if wd, err := os.Getwd(); err == nil {
			targets = append(targets, jobwire.DiskTarget{Path: wd, Label: "Agent"})
		}
		data, _ := json.Marshal(jobwire.CollectSysinfo(ctx, targets))
		return Response{OK: true, Detail: string(data)}
	case jobwire.ActionExec, jobwire.ActionCancel, jobwire.ActionList, jobwire.ActionPause, jobwire.ActionResume, jobwire.ActionNice:
		return e.handleJob(req)
	default:
		return Response{OK: false, Error: fmt.Sprintf("unknown action %q", req.Action)}
	}
}

func (e *Executor) start(req Request) Response {
	entry, ok := e.findEntry(req.Type, req.Version)
	if !ok {
		return Response{OK: false, Error: fmt.Sprintf("unknown catalog type %q on this host", req.Type)}
	}
	if entry.Runner != catalog.RunnerProcess && entry.Runner != catalog.RunnerPodman {
		return Response{OK: false, Error: fmt.Sprintf("unsupported runner %q", entry.Runner)}
	}
	if req.InstanceID == "" {
		return Response{OK: false, Error: "instanceId required"}
	}
	// Idempotent: ein Orchestrator, der nach einem eigenen Neustart seine
	// persistierten Instanzen wiederherstellt, schickt "start" auch für Instanzen,
	// die hier noch laufen — nicht doppelt starten, sondern die laufende melden.
	e.mu.Lock()
	if ri, running := e.instances[req.InstanceID]; running {
		pid := 0
		if ri.containerID != "" {
			pid = podmanrun.PID(ri.containerID)
		} else if ri.cmd != nil && ri.cmd.Process != nil {
			pid = ri.cmd.Process.Pid
		}
		e.mu.Unlock()
		return Response{OK: true, PID: pid}
	}
	if e.starting[req.InstanceID] {
		e.mu.Unlock()
		return Response{OK: false, Error: "start of this instance is already in progress"}
	}
	if e.starting == nil {
		e.starting = map[string]bool{}
	}
	e.starting[req.InstanceID] = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.starting, req.InstanceID)
		e.mu.Unlock()
	}()
	// Läuft die Instanz noch als verwaister Prozess eines früheren Agents (den dieser nicht mehr führt und dessen
	// Ende er nie melden könnte), wird sie beendet, statt eine zweite daneben zu starten.
	reapOrphans(req.InstanceID, stopGracePeriod)
	for k := range req.ExtraEnv {
		if !allowedExtraEnvKeys[k] {
			return Response{OK: false, Error: fmt.Sprintf("extraEnv key %q not allowed", k)}
		}
	}

	opts, ignored, oerr := e.applyOptions(req.Type, req.Options)
	if oerr != nil {
		return Response{OK: false, Error: fmt.Sprintf("option rejected on this host: %v", oerr)}
	}
	extra := map[string]string{}
	for k, v := range req.ExtraEnv {
		extra[k] = v
	}
	for k, v := range opts {
		extra[k] = v
	}
	if err := e.writeSecrets(req.InstanceID, req.Secrets, extra); err != nil {
		return Response{OK: false, Error: err.Error()}
	}

	if entry.Runner == catalog.RunnerPodman {
		return e.startPodman(req, entry, extra, ignored)
	}

	stderrTail := newTailBuffer(crashStderrLines)
	argv := wrapRealtime(entry.Type, withCPUAffinity(toCatalogRealtime(entry.Realtime), extra), entry.Command)
	ensureMxlDomain()
	env := buildEnv(entry.Env, extra, req.InstanceID, req.Label, e.registryURL, e.natsURL, e.orchestratorURL, req.LaunchSecret)
	if req.NodeAPIToken != "" {
		env = append(env, "OMP_NODE_API_TOKEN="+req.NodeAPIToken)
	}
	if req.NodePeerToken != "" {
		env = append(env, "OMP_NODE_PEER_TOKEN="+req.NodePeerToken)
	}
	if req.ServiceToken != "" {
		env = append(env, "OMP_SERVICE_TOKEN="+req.ServiceToken) // letzter Eintrag gewinnt gegen einen vererbten
	}
	// Abgeschottete MXL-Domain (Kap. 103, D7): Mount-Sandbox, die nur die Domain(s) des Nodes sieht; nicht möglich → kein Start.
	argv, env, serr := podmanrun.WrapSandbox(argv, env)
	if serr != nil {
		return Response{OK: false, Error: fmt.Sprintf("MXL-Sandbox: %v", serr)}
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env
	cmd.Stdout = os.Stdout
	cmd.Stderr = io.MultiWriter(os.Stderr, stderrTail)

	if err := cmd.Start(); err != nil {
		return Response{OK: false, Error: fmt.Sprintf("start: %v", err)}
	}

	e.mu.Lock()
	e.instances[req.InstanceID] = &runningInstance{cmd: cmd, stderrTail: stderrTail, binPath: entry.Command[0], nodeType: entry.Type, version: entry.Version}
	e.mu.Unlock()

	pid := cmd.Process.Pid
	go func() {
		// Reapt den Kindprozess (verhindert Zombies). S3: anders als
		// vorher wird ein unerwartetes Ende jetzt aktiv als ExitEvent an
		// den Orchestrator zurückgemeldet (publishExit) — ein per
		// stop() erwartetes Ende (e.stopping) bleibt weiterhin ein
		// reines Log, kein Event (der Orchestrator weiß in dem Fall
		// bereits, dass die Instanz weg ist, er hat den Stop ja selbst
		// ausgelöst).
		waitErr := cmd.Wait()
		e.mu.Lock()
		expected := e.stopping[req.InstanceID]
		delete(e.instances, req.InstanceID)
		delete(e.stopping, req.InstanceID)
		e.mu.Unlock()

		if expected {
			slog.Info("host-agent: instance stopped", "instance_id", req.InstanceID, "type", req.Type)
			return
		}

		exitCode := -1
		if cmd.ProcessState != nil {
			exitCode = cmd.ProcessState.ExitCode()
		}
		slog.Warn("host-agent: instance exited unexpectedly", "instance_id", req.InstanceID, "type", req.Type, "error", waitErr, "exit_code", exitCode)
		e.publishExit(req.InstanceID, exitCode, stderrTail.String())
	}()

	detail := ""
	if len(ignored) > 0 {
		detail = "ignored options (not declared in this host's node-options.json): " + strings.Join(ignored, ", ")
	}
	return Response{OK: true, PID: pid, Detail: detail}
}

// publishExit meldet ein unerwartetes Prozessende auf
// omp.host.<hostId>.events (S3) — Best-effort wie der übrige NATS-
// Einsatz im Stack: ein Publish-Fehler wird geloggt, blockiert aber
// nicht die Reaper-Goroutine (der Prozess ist ohnehin schon beendet,
// es gibt hier nichts mehr "abzubrechen"). nc == nil (z. B. in Tests)
// macht dies zu einem No-Op statt einer Nil-Pointer-Panik.
func (e *Executor) publishExit(instanceID string, exitCode int, stderrTail string) {
	if e.nc == nil {
		return
	}
	payload, err := json.Marshal(ExitEvent{InstanceID: instanceID, ExitCode: exitCode, StderrTail: stderrTail})
	if err != nil {
		slog.Warn("host-agent: exit event marshal failed", "instance_id", instanceID, "error", err)
		return
	}
	subject := fmt.Sprintf("omp.host.%s.events", e.hostID)
	if err := e.nc.Publish(subject, payload); err != nil {
		slog.Warn("host-agent: exit event publish failed", "instance_id", instanceID, "error", err)
	}
}

func (e *Executor) stop(req Request) Response {
	defer e.removeSecrets(req.InstanceID)
	e.mu.Lock()
	running, ok := e.instances[req.InstanceID]
	if ok {
		e.stopping[req.InstanceID] = true
	}
	e.mu.Unlock()
	if !ok {
		// Idempotent wie der Orchestrator-Launcher: eine bereits
		// beendete/unbekannte Instanz ist kein Fehler.
		return Response{OK: true}
	}
	if running.containerID != "" {
		return e.stopPodman(req.InstanceID, running)
	}
	cmd := running.cmd

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		return Response{OK: true} // wahrscheinlich schon beendet
	}

	deadline := time.Now().Add(stopGracePeriod)
	for time.Now().Before(deadline) {
		e.mu.Lock()
		_, stillRunning := e.instances[req.InstanceID]
		e.mu.Unlock()
		if !stillRunning {
			return Response{OK: true}
		}
		time.Sleep(100 * time.Millisecond)
	}

	e.mu.Lock()
	_, stillRunning := e.instances[req.InstanceID]
	e.mu.Unlock()
	if stillRunning {
		_ = cmd.Process.Kill()
	}
	return Response{OK: true}
}

// DecodeRequest/EncodeResponse kapseln das Wire-Format (JSON über den
// NATS-Request/Reply-Payload) — eigene Funktionen statt Inline-
// json.Marshal an jeder Aufrufstelle, damit main.go den Fehlerfall
// (kaputtes JSON) einheitlich behandelt.
func DecodeRequest(payload []byte) (Request, error) {
	var req Request
	err := json.Unmarshal(payload, &req)
	return req, err
}

func EncodeResponse(resp Response) []byte {
	data, _ := json.Marshal(resp)
	return data
}

// ensureMxlDomain legt das MXL-Domain-Verzeichnis an (liegt auf tmpfs
// /dev/shm und ist nach jedem Reboot weg — ohne es scheitert jeder MXL-Node mit
// "Failed to create MXL instance", Nutzerfund 2026-10-11; der Orchestrator-
// Host legt es in start-omp.sh an, ein reiner Host-Agent bisher nicht).
func ensureMxlDomain() {
	dir := os.Getenv("OMP_MXL_DOMAIN")
	if dir == "" {
		dir = "/dev/shm/omp-mxl"
	}
	_ = os.MkdirAll(dir, 0o755)
}

// buildEnv — identische Logik zu orchestrator/internal/launcher.buildEnv
// (bewusste kleine Duplikation, s. Paketkommentar oben). extraEnv (S3)
// ist bereits gegen allowedExtraEnvKeys geprüft, bevor start() hierher
// aufruft — buildEnv selbst kennt die Allowlist nicht, reine
// Merge-Funktion.
func buildEnv(entryEnv, extraEnv map[string]string, instanceID, label, registryURL, natsURL, orchestratorURL, launchSecret string) []string {
	// Freigabeliste statt voller Vererbung (envfilter.go, HAERTUNG-PLAN M1).
	merged := envInherited(os.Environ())
	for k, v := range entryEnv {
		merged[k] = v
	}
	for k, v := range extraEnv {
		merged[k] = v
	}
	// Getrennte MXL-Domains (Kap. 103): Namen → Pfade (<lokale Standarddomain>-<name>), Verzeichnisse anlegen.
	podmanrun.ApplyDomainEnv(merged)
	merged["OMP_INSTANCE_ID"] = instanceID
	merged["OMP_LABEL"] = label
	merged["OMP_PORT"] = "0"
	merged["OMP_REGISTRY_URL"] = registryURL
	merged["OMP_NATS_URL"] = natsURL
	// OMP_ORCHESTRATOR_URL/OMP_LAUNCH_SECRET (ARCHITECTURE.md §24.1) —
	// Live-Fund 2026-09-11 (Kapitel 6 Teil 7): fehlten hier bisher
	// komplett, s. Request.LaunchSecret-Doku. Gleiche Konvention wie
	// orchestrator/internal/launcher.buildEnv: URL immer gesetzt
	// (harmlos ungenutzt für Nodes ohne Peer-Fernsteuerung), Secret nur
	// bei tatsächlichem Bedarf (leer = weiterhin kein
	// OMP_LAUNCH_SECRET im Kind-Prozess-Environment).
	merged["OMP_ORCHESTRATOR_URL"] = orchestratorURL
	if launchSecret != "" {
		merged["OMP_LAUNCH_SECRET"] = launchSecret
	}

	env := make([]string, 0, len(merged))
	for k, v := range merged {
		env = append(env, k+"="+v)
	}
	return env
}

// tailBuffer — identische Logik zu
// orchestrator/internal/launcher.tailBuffer (bewusste kleine
// Duplikation, s. Paketkommentar oben).
type tailBuffer struct {
	mu       sync.Mutex
	maxLines int
	lines    []string
	partial  strings.Builder
}

func newTailBuffer(maxLines int) *tailBuffer {
	return &tailBuffer{maxLines: maxLines}
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range p {
		if c == '\n' {
			b.appendLine(b.partial.String())
			b.partial.Reset()
			continue
		}
		b.partial.WriteByte(c)
	}
	return len(p), nil
}

func (b *tailBuffer) appendLine(line string) {
	b.lines = append(b.lines, line)
	if len(b.lines) > b.maxLines {
		b.lines = b.lines[len(b.lines)-b.maxLines:]
	}
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	lines := b.lines
	if b.partial.Len() > 0 {
		lines = append(append([]string{}, lines...), b.partial.String())
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// StopAll beendet alle laufenden Instanzen dieses Agents (Selbst-Abgrenzung, s. main.go: der Agent hat den
// Orchestrator länger als die eingestellte Frist nicht erreicht). Die Enden gelten als erwartet — es gibt keine
// Exit-Ereignisse, der Orchestrator hat die Rollen inzwischen ohnehin anderswo untergebracht oder gleicht nach der
// Rückkehr des Hosts ab. Liefert die Zahl der beendeten Instanzen.
func (e *Executor) StopAll() int {
	e.mu.Lock()
	ids := make([]string, 0, len(e.instances))
	for id := range e.instances {
		ids = append(ids, id)
	}
	e.mu.Unlock()
	for _, id := range ids {
		e.stop(Request{Action: "stop", InstanceID: id})
	}
	return len(ids)
}

// kill beendet eine Instanz sofort (SIGKILL), OHNE sie als "wird gestoppt" zu merken: ihr Ende wird wie ein Absturz
// gemeldet (ExitEvent) und der Orchestrator startet sie über seine Crash-Loop-Bremse neu. Für hängende Instanzen
// (Prozess lebt, antwortet aber nicht mehr), bei denen ein SIGTERM nichts mehr bewirkt.
func (e *Executor) kill(req Request) Response {
	e.mu.Lock()
	running, ok := e.instances[req.InstanceID]
	e.mu.Unlock()
	if !ok {
		return Response{OK: false, Error: "instance not running on this host"}
	}
	if running.containerID != "" {
		if err := podmanrun.Kill(running.containerID); err != nil {
			return Response{OK: false, Error: err.Error()}
		}
		return Response{OK: true}
	}
	if err := running.cmd.Process.Kill(); err != nil {
		return Response{OK: false, Error: err.Error()}
	}
	return Response{OK: true}
}
