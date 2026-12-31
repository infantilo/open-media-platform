// Package launcher startet/stoppt Node-Instanzen aus einem festen
// Katalog heraus (UMSETZUNG.md C8, ARCHITECTURE.md §6.2 "Stufe 0" des
// später geplanten vollen Workflow-Bereitstellungs-Konzepts): bewusst
// nur "starte ein bekanntes, vorgebautes Binary als Subprozess, mehrfach
// instanziierbar auf einem Host" — kein Rollen-Template, keine
// Platzierung, kein Bundle-Start.
//
// Seit D6 Teil 2 (ARCHITECTURE.md §18.5) optional **remote-fähig**: mit
// leerem hostID verhält sich Start()/Stop() exakt wie vor diesem
// Schritt (lokaler os/exec-Subprozess); mit gesetztem hostID gehen
// Start-/Stop-Kommandos stattdessen per NATS-Request/Reply an den
// passenden omp-host-agent (omp.host.<hostId>.cmd). Die Sicherheits-
// grenze "nur Katalog-Einträge, keine freien Kommandos" bleibt
// bestehen, wandert für den Remote-Fall aber zum Host-Agent (der
// prüft gegen seinen *eigenen* lokalen Katalog, s.
// host-agent/internal/catalog) — der Orchestrator schickt nur einen
// Typnamen, keinen Befehl (docs/decisions.md D6 Teil 2).
package launcher

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/infantilo/openmediaplatform/jobwire"
	"github.com/infantilo/openmediaplatform/podmanrun"
	"io"
	"log/slog"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/gpu"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeauth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeoptions"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/tools/contract-check/checker"
	"github.com/nats-io/nats.go"
)

// crashStderrLines ist die Anzahl der zuletzt geschriebenen stderr-Zeilen
// einer Instanz, die bei einem unerwarteten Prozessende in
// Instance.CrashMessage aufgenommen werden (UI-Nutzerfund: "crash müssen
// angezeigt werden" — ohne Kontext aus der Ausgabe selbst wäre der Toast/
// die Kachel-Markierung nur "Prozess beendet", nicht hilfreich fürs
// Debugging). Bewusst klein gehalten, keine vollständige Log-Aggregation.
const crashStderrLines = 5

// Crash-Loop-Bremse (ARCHITECTURE.md §6.3 Stufe 2, docs/END-GOAL-
// FEATURES.md §7.3a/§7.4 K7-Teil-1, Entscheidung docs/decisions.md
// 2026-07-14 "Entscheidungssitzung END-GOAL-FEATURES Kapitel 10" Punkt
// 8): maxCrashRestarts Neustarts innerhalb crashRestartWindow, danach
// wird eskaliert (Auto-Restart gestoppt, Instanz bleibt "crashed" statt
// endlos weiterzuversuchen wie im PIPELINE-CONTROLLER-Vorbild).
// crashRestartBackoff ist bewusst ein fester Delay (PIPELINE-
// CONTROLLER-Muster `supervisor.js:183–192`), keine exponentielle
// Backoff-Kurve — bei einem harten Obergrenzen-Cutoff ist die
// Eskalation selbst schon der Schutz vor einem hämmernden Neustart-
// Sturm, eine wachsende Verzögerung wäre zusätzliche Komplexität ohne
// zusätzlichen Nutzen hier.
// Bewusst (noch) kein Katalog-/Workflow-Rollen-Feld dafür (Ziel-Design
// nennt `restartPolicy{maxRestarts,backoffMs,window}` als spätere
// Ausbaustufe) — dieser erste Schritt deckt die im Phasenplan
// verlangte Verifikation (kill -9 -> Neustart -> Wiederverkabelung)
// mit einer für alle Instanzen einheitlichen Policy ab; pro-Typ/-Rolle
// Konfigurierbarkeit ist dokumentierte Folgearbeit, kein stiller Gap.
// var statt const: Tests verkürzen Fenster/Backoff, um nicht real 60s
// warten zu müssen (gleiches Muster wie stopGracePeriod).
//
// Gezählt werden Abstürze in Folge: zurückgesetzt wird erst, wenn die Instanz seit dem letzten Absturz crashRestartWindow
// lang durchlief. Ein festes Fenster ab dem ersten Absturz ließ einen Node, der alle ~13 s abstürzt, endlos neu starten.
// Die Wartezeit verdoppelt sich je Absturz (2, 4, 8 s …) bis crashRestartBackoffMax.
var (
	// atomic: Supervise-Goroutinen lesen den Wert, während Tests ihn setzen.
	maxCrashRestarts       atomic.Int64
	crashRestartWindow     = 2 * time.Minute
	crashRestartBackoff    = 2 * time.Second
	crashRestartBackoffMax = 15 * time.Second
)

func init() { maxCrashRestarts.Store(5) }

var (
	// ErrUnknownType wird geliefert, wenn Start() mit einem Typ
	// aufgerufen wird, der nicht im Katalog steht.
	ErrUnknownType = errors.New("launcher: unknown catalog type")
	// ErrUnsupportedRunner wird geliefert, wenn ein Katalog-Eintrag
	// einen anderen Runner als "process" verlangt (noch nicht
	// implementiert, ARCHITECTURE.md §6.2).
	ErrUnsupportedRunner = errors.New("launcher: unsupported runner")
	// ErrUnknownInstance wird geliefert, wenn Stop() mit einer
	// unbekannten Instanz-ID aufgerufen wird.
	ErrUnknownInstance = errors.New("launcher: unknown instance")
	// ErrRemoteUnavailable wird geliefert, wenn Start()/Stop() mit
	// gesetztem hostID aufgerufen wird, der Launcher aber ohne
	// NATSRequester konstruiert wurde (kein Kommandokanal verdrahtet).
	ErrRemoteUnavailable = errors.New("launcher: remote hosts not available (no NATS connection configured)")
	// ErrStopDeferred wird (umhüllt) von Stop() geliefert, wenn der Host einer entfernten Instanz nicht
	// antwortete: der Stop ist vorgemerkt (Instance.StopPending) und wird nachgeholt, statt die Instanz zu
	// vergessen. Aufrufer dürfen das als "wird erledigt" werten.
	ErrStopDeferred = errors.New("launcher: stop deferred until the host is reachable again")
	// ErrNotStopPending: Discard gilt nur für entfernte Instanzen, deren Stop noch aussteht.
	ErrNotStopPending = errors.New("launcher: instance has no pending stop, stop it first")
)

// stopGracePeriod ist die Wartezeit zwischen SIGTERM und SIGKILL beim
// Stoppen einer Instanz (UMSETZUNG.md C8: "SIGTERM, Grace, SIGKILL").
// Kein const, damit launcher_test.go sie für den SIGKILL-Testfall
// verkürzen kann, ohne 3s pro Testlauf zu warten.
var stopGracePeriod = 3 * time.Second

// remoteCommandTimeout ist die Wartezeit auf die Antwort eines
// Host-Agent-Kommandos (§18.5) — deutlich über der Größenordnung eines
// Prozess-Starts (Registrierung selbst läuft asynchron danach), aber
// endlich, damit ein nicht erreichbarer/abgestürzter Host-Agent
// `POST /api/v1/instances` nicht unbegrenzt hängen lässt.
const remoteCommandTimeout = 5 * time.Second

// remoteStopTimeout: Wartezeit auf die Antwort eines Remote-Stops. Der Host-Agent führt Befehle nacheinander aus und jeder
// Node fährt graceful herunter (1–3 s); liegen mehrere Rollen eines Workflows auf einem Host, überschritten die hinteren
// die 5 s von remoteCommandTimeout, obwohl der Agent sie danach ausführte („stop finished with errors: … nats: timeout“,
// Nutzerfund 2026-11-10) — der Workflow stand dann auf „failed“, obwohl alles gestoppt war.
const remoteStopTimeout = 45 * time.Second

// NATSRequester schickt eine Request/Reply-Anfrage über NATS
// (implementiert von einem schmalen Adapter um *nats.Conn in main.go —
// launcher.go bleibt dadurch frei von einer direkten nats.go-
// Abhängigkeit, gleiches Entkopplungsmuster wie EventPublisher/
// NodeLister in anderen Paketen). nil bedeutet "kein Kommandokanal
// verdrahtet" — Start()/Stop() mit einem hostID scheitern dann mit
// ErrRemoteUnavailable, rein lokaler Betrieb (hostID "") bleibt
// unberührt.
type NATSRequester interface {
	RequestBytes(subject string, data []byte, timeout time.Duration) ([]byte, error)
}

// Instance ist eine laufende (oder nach einem Orchestrator-Neustart per
// PID wiedererkannte) Node-Instanz.
type Instance struct {
	// WebPort: Port der eigenen Weboberfläche einer Fremdfunktion (Katalogfeld foreign); 0 sonst. Die UI baut daraus den Link.
	WebPort int `json:"webPort,omitempty"`
	// WebHost: Adresse des Hosts, auf dem diese Oberfläche läuft; leer = der Orchestrator-Rechner.
	WebHost string `json:"webHost,omitempty"`
	ID      string `json:"id"`
	Type    string `json:"type"`
	Label   string `json:"label"`
	PID     int    `json:"pid"`
	// HostID ist die Host-Agent-ID, auf der diese Instanz läuft
	// (ARCHITECTURE.md §18.5, UMSETZUNG.md D6 Teil 2) — leer für lokal
	// (auf demselben Host wie der Orchestrator) gestartete Instanzen,
	// das vor D6 Teil 2 einzig existierende Verhalten.
	HostID string `json:"hostId,omitempty"`
	// Delegate (Kap. 157): Host-Agent auf dem Orchestrator-Rechner, der diese lokale Instanz ausführt. HostID bleibt
	// leer — für Platzierung, MXL und Rechte ist sie lokal; nur Start, Stopp und Überwachung gehen über den Agenten.
	Delegate string `json:"delegate,omitempty"`
	// Crashed ist gesetzt, wenn der Subprozess beendet wurde, ohne dass
	// Stop() ihn dazu gebracht hat (z. B. Pipeline-Init-Fehler). Anders
	// als ein per Stop() beendeter Prozess bleibt die Instanz dafür in
	// List() sichtbar, statt spurlos zu verschwinden, bis der Nutzer sie
	// per DELETE /api/v1/instances/<id> wegklickt oder neu startet.
	// Für entfernt gestartete Instanzen (HostID gesetzt) noch nicht
	// unterstützt (dokumentierte Folgearbeit, docs/decisions.md D6 Teil
	// 2 — der Host-Agent meldet einen Absturz noch nicht zurück).
	Crashed bool `json:"crashed,omitempty"`
	// StopPending: die Instanz soll gestoppt werden, ihr Host war dafür aber nicht erreichbar. Sie bleibt geführt
	// (und gespeichert), bis der Host-Agent den Stop bestätigt hat — RetryPendingStops holt ihn nach, sobald der
	// Host wieder Telemetrie sendet. So läuft nach einer Netztrennung keine vergessene Instanz weiter (Abgrenzung
	// nach Failover/Umzug). Eine vorgemerkte Instanz wird nie neu gestartet oder wiederhergestellt.
	StopPending bool `json:"stopPending,omitempty"`
	// Outdated: das Binary dieses Typs wurde seit dem Prozessstart
	// ersetzt (System-Update) — die Instanz läuft noch mit dem alten
	// Stand, bis sie neu gestartet wird. Wird erst beim Ausliefern der
	// Liste berechnet (httpapi.instancesWithOutdated), nicht gespeichert.
	Outdated bool `json:"outdated,omitempty"`
	// CrashMessage ist der Wait()-Fehler plus die letzten
	// crashStderrLines Zeilen stderr der Instanz, nur gesetzt wenn Crashed.
	CrashMessage string `json:"crashMessage,omitempty"`
	// RestartCount zählt automatische Neustarts nach einem unerwarteten
	// Prozessende seit dem ursprünglichen Start (K7-Teil-1) — nicht auf
	// das Crash-Loop-Fenster begrenzt, damit ein Operator im UI sieht,
	// wie oft eine Instanz insgesamt schon neu gestartet ist (gleiches
	// Prinzip wie PIPELINE CONTROLLERs `supervisor.js:412`-Zähler).
	RestartCount int `json:"restartCount,omitempty"`
	// ExtraEnv ist das beim ursprünglichen Start übergebene extraEnv
	// (s. Start-Doku) — für lokale Instanzen nur zur Vollständigkeit
	// mitgeführt (der eigentliche Neustart-Pfad liest es dort aus der
	// supervise()-Goroutine-Closure, nicht aus diesem Feld); für
	// entfernte Instanzen (S3) ist dieses Feld die **einzige** Quelle,
	// aus der HandleRemoteExit ein extraEnv beim automatischen Neustart
	// erneut mitschicken kann, weil es dort keine langlebige
	// Supervisor-Goroutine gibt, die es sich sonst merken könnte.
	ExtraEnv map[string]string `json:"extraEnv,omitempty"`
	// LaunchSecret (ARCHITECTURE.md §24.1, UMSETZUNG.md C16) beweist
	// gegenüber `POST /api/v1/instances/<id>/service-token`, dass der
	// Aufrufer tatsächlich der vom Orchestrator gestartete Prozess ist
	// (per OMP_LAUNCH_SECRET-Env-Variable an genau diese Instanz
	// übergeben). `json:"-"` hält es aus jeder API-Antwort heraus
	// (List() etc. serialisieren Instance direkt) — kein UI-sichtbares
	// Feld. Nicht gespeichert: es wird aus Server-Schlüssel und Instanz-ID
	// abgeleitet (secret.go) und überlebt so Neustart und Führungswechsel.
	// Für lokal gestartete Instanzen (Prozess/Podman) UND seit
	// Nachtrag 205 (2026-09-11, Live-Fund beim Verifizieren von
	// Kapitel 6 Teil 7) auch für remote-host-gestartete Instanzen
	// gesetzt (`startRemote`/`remoteCommand.LaunchSecret`) — bis dahin
	// bekam der Host-Agent-Pfad (S3) gar kein Secret, jeder Fernaufruf
	// eines dort gestarteten Control-Plane-Nodes schlug deshalb fehl
	// (docs/decisions.md Nachtrag 81/C16 nannte das als bekannte
	// Lücke, jetzt geschlossen).
	LaunchSecret string `json:"-"`
	// CPUPercent/RSSBytes (Kapitel 14 Teil 2, docs/END-GOAL-
	// FEATURES.md §14.3b): nur für lokal laufende Instanzen (HostID=="")
	// von Launcher.sampleLocalResources() befüllt, für entfernte
	// Instanzen von httpapi.handleListInstances anhand
	// hosts.Metrics.Instances gemischt (Launcher kennt das hosts-Paket
	// bewusst nicht, s. Run()-Doku). Pointer statt Wert: nil heißt "noch
	// kein Sample" (z. B. direkt nach dem Start), nicht "0%" — ein
	// legitimer Idle-Wert von echten 0% muss vom UI unterscheidbar
	// bleiben. Absichtlich NICHT in l.instances[id] selbst gesetzt,
	// sondern erst beim Lesen in List() gemischt (s. dort) — sonst würde
	// jeder Store.Put()-Aufruf (Neustart, Stop) eine flüchtige
	// Telemetrie-Momentaufnahme in Postgres einfrieren.
	CPUPercent *float64 `json:"cpuPercent,omitempty"`
	// HostCPUPercent: derselbe Verbrauch bezogen auf ALLE Kerne des Hosts (0–100 %), damit die Summe der Instanzen mit der
	// Host-Auslastung vergleichbar ist. CPUPercent bleibt „Prozent eines Kerns“ (kann über 100 liegen; der Scheduler rechnet damit).
	// Nur für lokale Instanzen gesetzt.
	HostCPUPercent *float64 `json:"hostCpuPercent,omitempty"`
	RSSBytes       *uint64  `json:"rssBytes,omitempty"`
	// GPUPercent: Auslastung der konfigurierten GPU durch diese Instanz
	// (Prozent einer GPU), vom Host-Agent gemeldet und wie CPUPercent erst
	// beim Lesen gemischt. nil = nicht gemessen (nur entfernte Hosts mit
	// konfigurierter GPU liefern es), nie "0 %".
	GPUPercent *float64 `json:"gpuPercent,omitempty"`
	// GPUMemBytes: von dieser Instanz belegter VRAM (nil = nicht gemessen).
	GPUMemBytes *uint64 `json:"gpuMemBytes,omitempty"`
	// ContainerID ist gesetzt für `runner:"podman"`-Instanzen (Kapitel
	// 17 Teil 4) — leer für Prozess-Instanzen (dort ist PID die
	// Lebenszyklus-Kennung). Beide Felder sind bewusst nie gleichzeitig
	// aussagekräftig (eine Instanz ist entweder ein lokaler Subprozess
	// oder ein Container, nie beides).
	ContainerID string `json:"containerId,omitempty"`
	// Version ist die CatalogEntry.Version, mit der diese Instanz
	// gestartet wurde (§17 Teil 5) — leer für statische Einträge und für
	// unversionierte Importe (unverändertes Verhalten). Wird einmal bei
	// der Erstellung gesetzt und danach nie mehr verändert (auch nicht
	// durch einen automatischen Neustart, s. supervise/supervisePodman:
	// die dort verwendete CatalogEntry ist über die Goroutine-Closure
	// bereits auf die zum Start-Zeitpunkt aufgelöste Version festgelegt)
	// — genau das meint "Instanz merkt sich ihre Version" im
	// Dokument: ein späterer Import einer neueren Version desselben Typs
	// ändert nichts an bereits laufenden/neu gestarteten Instanzen der
	// alten Version.
	Version string `json:"version,omitempty"`
	// NodeVersion ist die Versions-ID aus dem Versionsspeicher
	// (nodeversions, Kapitel 28), aus deren Binary diese Instanz gestartet
	// wurde — leer, wenn das im Katalog verzeichnete (installierte) Binary
	// lief. Wie Version einmal beim Start festgelegt und bei automatischen
	// Neustarts beibehalten.
	NodeVersion string `json:"nodeVersion,omitempty"`
	// OptionsApplied ist der Stand der Node-Optionen (Hash der wirksamen Werte), mit dem der
	// Prozess zuletzt (neu) gestartet wurde (Kapitel 29). Persistiert, damit „Neustart nötig“
	// einen Orchestrator-Neustart überlebt; leer = ohne Optionen gestartet.
	OptionsApplied string `json:"optionsApplied,omitempty"`
	// Origin ist die Orchestrator-URL der Instanz, die diese lokal (HostID leer) gestartet hat.
	// Im Cluster teilen sich mehrere Orchestratoren die instances-Tabelle; nur der Starter darf
	// seine lokalen Instanzen nach einem Neustart/Reboot wiederherstellen (RestoreLocal).
	Origin string `json:"origin,omitempty"`
}

// EventPublisher verteilt ein SSE-Event an alle verbundenen Flow-Editor-
// Clients (implementiert von *sse.Hub) — optional, darf nil sein (z. B.
// in Tests), gleiches Muster wie graph.EventPublisher.
type EventPublisher interface {
	Broadcast(sse.Event)
}

// RestartObserver wird benachrichtigt, sobald der Launcher eine Instanz
// nach einem unerwarteten Prozessende automatisch neu gestartet hat
// (K7-Teil-1, docs/END-GOAL-FEATURES.md §7.3a) — implementiert von
// *workflows.Service, das daraufhin die betroffene Workflow-Rolle neu
// verkabelt (generalisiert den bisher nur an den Workflow-Start
// gebundenen node.added-Glue aus D7 Teil 1 auf "dieselbe Rolle ist
// nach einem Neustart wieder da"). Optional (darf unverdrahtet
// bleiben, z. B. in Tests) — ein manuell über den Katalog gestarteter
// Node ohne Workflow-Zugehörigkeit braucht keinen Beobachter.
type RestartObserver interface {
	InstanceRestarted(instanceID string)
}

// FailoverObserver wird benachrichtigt, sobald die Crash-Loop-Bremse
// (maxCrashRestarts je crashRestartWindow) für eine Instanz greift und der
// Launcher endgültig aufgibt, sie automatisch neu zu starten (K7 Teil 4,
// docs/END-GOAL-FEATURES.md §7.4/§7.5 Punkt 2: dieselbe Schwelle wird als
// Failover-Trigger wiederverwendet, keine eigene Konfiguration) —
// implementiert von *workflows.Service, das daraufhin prüft, ob die
// betroffene Rolle eine warme Standby-Rolle hat und diese übernehmen
// lässt. Optional (darf unverdrahtet bleiben), gleiches Muster wie
// RestartObserver.
type FailoverObserver interface {
	InstanceGaveUp(instanceID string)
}

// ExitObserver ist optional zusätzlich zu FailoverObserver: wird beim ERSTEN unerwarteten Prozessende einer Instanz
// gerufen, noch bevor der Launcher sie neu startet (Kapitel 109 Stufe A). Mit einem warmen Standby ist kein
// Neustart-Versuch abzuwarten — die Übernahme kann sofort laufen. Die Methode muss sofort zurückkehren (sie wird mit
// gehaltenem l.mu gerufen) und die eigentliche Arbeit asynchron erledigen.
type ExitObserver interface {
	InstanceExited(instanceID string)
}

// restartState hält die Crash-Loop-Buchführung einer Instanz (nicht
// persistiert — ein Orchestrator-Neustart ist ein anderer, bereits
// separat behandelter Fehlerfall, s. loadState).
type restartState struct {
	lastCrash     time.Time
	countInWindow int
	total         int
}

// instanceStore ist die von Launcher genutzte Teilmenge von *Store —
// als Interface gehalten (gleiches Muster wie workflows.workflowStore),
// damit Launcher-Tests einen In-Memory-Fake statt einer echten
// Postgres-Verbindung einsetzen können, wo es nicht um die Persistenz
// selbst geht.
type instanceStore interface {
	Put(Instance) error
	Delete(id string) error
	List() ([]Instance, error)
}

// countingStore zählt die Schreibzugriffe dieses Mitglieds. Alle laufen unter l.mu — SyncRemoteFromStore erkennt
// daran, ob sein außerhalb der Sperre gelesener Stand noch gilt (Kap. 147).
type countingStore struct {
	instanceStore
	writes atomic.Uint64
}

func (c *countingStore) Put(i Instance) error   { c.writes.Add(1); return c.instanceStore.Put(i) }
func (c *countingStore) Delete(id string) error { c.writes.Add(1); return c.instanceStore.Delete(id) }

func (l *Launcher) storeWrites() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if c, ok := l.store.(*countingStore); ok {
		return c.writes.Load()
	}
	return 0
}

// catalogStore ist die von Launcher genutzte Teilmenge von
// *CatalogStore (§17 Teil 4) — gleiches Interface-Muster wie
// instanceStore, gleicher Test-Grund. Nil ist ein gültiger Wert (kein
// Import-Feature verdrahtet, z. B. in den meisten bestehenden Tests) —
// ImportCatalogEntry/RemoveCatalogEntry scheitern dann mit
// ErrCatalogImportUnavailable statt einer Nil-Pointer-Panik.
type catalogStore interface {
	Put(CatalogEntry) error
	Delete(entryType, version string) error
	List() ([]CatalogEntry, error)
}

// catalogKey kombiniert Type+Version zum internen Schlüssel von
// Launcher.importedCatalog (§17 Teil 5) — \x00 als Trenner, da es in
// keinem gültigen Typnamen/Versionsstring vorkommen kann (beide sind
// von Importeuren gesetzter Freitext, aber ein NUL-Byte ist in JSON-
// Strings ohnehin nicht darstellbar).
func catalogKey(nodeType, version string) string {
	return nodeType + "\x00" + version
}

// Launcher startet/stoppt Node-Instanzen aus dem Katalog als lokale
// Subprozesse (os/exec) und hält deren {id, type, pid} persistent (seit
// S4 in Postgres, `instances`-Tabelle, s. store.go — vorher
// data/instances.json), damit ein Orchestrator-Neustart noch laufende
// Kind-Prozesse per PID-Check wiedererkennt statt sie zu verwaisen
// (UMSETZUNG.md C8).
//
// Seit §17 Teil 4 zweigeteilter Katalog: staticCatalog kommt
// unverändert aus deploy/catalog.json (versionierte, vom Projekt selbst
// gepflegte Node-Typen), importedCatalog sind zur Laufzeit per
// `POST /api/v1/catalog` hinzugefügte Fremd-Einträge (Postgres-
// persistiert, s. catalog_store.go) — bewusst zwei getrennte Quellen
// statt einer Migration von catalog.json nach Postgres: die statischen
// Einträge bleiben eine reguläre, per Code-Review versionierte Datei,
// nur importierte Fremd-Einträge bekommen die neue, andere
// Vertrauensstufe.
// ServiceTokenEnv: Umgebungsvariable, mit der ein gestarteter Node das Dienst-Token des Orchestrators erhält (Kapitel 48).
const ServiceTokenEnv = "OMP_SERVICE_TOKEN"

// SetServiceToken setzt das Dienst-Token, das jede vom Launcher gestartete Instanz (lokal, Podman, Host-Agent) bekommt.
// Mit ihm weist sich das Dienst-Gateway gegenüber Nodes aus, die einen Dienst anbieten. Leer = keins. Auf Hosts mit
// Host-Agent geht es wie das Node-API-Token im signierten Startkommando mit und hat dort Vorrang vor einem Wert aus der
// Umgebung des Agents (die Signatur verschlüsselt nicht: Vertraulichkeit auf der Leitung gibt nur NATS-TLS).
func (l *Launcher) SetServiceToken(token string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.serviceToken = token
}

// SetNodeTokenScope schaltet auf ein Node-API-Token je Host: hostToken liefert es für einen Host ("" = lokal),
// peerToken ist das eingeschränkte Token für Node-zu-Node-Aufrufe. Vor dem ersten Start aufrufen.
func (l *Launcher) SetNodeTokenScope(hostToken func(hostID string) string, peerToken string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hostToken, l.peerToken = hostToken, peerToken
}

// nodeTokenFor ist das Node-API-Token, das eine Instanz auf hostID bekommt. Ohne l.mu aufrufen oder halten —
// die Felder ändern sich nach dem Start nicht (s. SetNodeTokenScope).
// ExecHost ist der Host, dessen Agent die Instanz ausführt ("" = der Orchestrator selbst).
func (i Instance) ExecHost() string {
	if i.Delegate != "" {
		return i.Delegate
	}
	return i.HostID
}

// SetLocalAgent (Kap. 157): lokale Starts übernimmt der Host-Agent auf diesem Rechner. resolve liefert dessen Host-ID;
// ein Fehler verhindert den Start, statt still selbst zu starten. nil = wie bisher.
func (l *Launcher) SetLocalAgent(resolve func() (string, error)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.localAgent = resolve
}

func (l *Launcher) localAgentID() (string, error) {
	l.mu.Lock()
	resolve := l.localAgent
	l.mu.Unlock()
	if resolve == nil {
		return "", nil
	}
	return resolve()
}

// route: an welchen Host geht ein Start für hostID?
func (l *Launcher) route(hostID string) (string, error) {
	if hostID != "" {
		return hostID, nil
	}
	return l.localAgentID()
}

func (l *Launcher) nodeTokenFor(hostID string) string {
	if l.hostToken != nil {
		return l.hostToken(hostID)
	}
	return l.nodeAPIToken
}

// SetNodeAPIToken setzt das Node-API-Token (Audit 2026-10-23 B1, internal/nodeauth): jede vom Launcher gestartete Instanz bekommt es als
// OMP_NODE_API_TOKEN und verlangt es dann in jeder Anfrage an ihre HTTP-API. Auf Hosts mit Host-Agent geht es im signierten Startkommando mit.
func (l *Launcher) SetNodeAPIToken(token string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.nodeAPIToken = token
}

type Launcher struct {
	// OnReplace: nach dem Start eines Ersatz-Nodes (Abrechnung übernimmt die Zuordnung); nil = nichts.
	OnReplace   func(oldID, newID string)
	secretRoots func() []string
	hostKey     func(hostID string) (string, error)
	localAgent  func() (string, error) // Kap. 157, s. SetLocalAgent

	// secretKey: Schlüssel der Launch-Secrets (secret.go); nach dem Start unverändert.
	secretKey []byte

	startReserver StartReserver
	// MxlHistoryMs liefert den Puffer je MXL-Fluss (Betriebswert OMP_MXL_HISTORY_MS) für jeden Start; nil oder ≤ 0 = MXL-Standard.
	MxlHistoryMs func() int
	// serviceToken s. SetServiceToken (nur unter mu schreiben; Lesen im Startpfad ohne Sperre ist unkritisch, weil es
	// einmal beim Start des Orchestrators gesetzt wird, bevor Instanzen gestartet werden).
	serviceToken string
	// nodeAPIToken s. SetNodeAPIToken (gleiche Sperr-Regel wie serviceToken).
	nodeAPIToken string
	// hostToken/peerToken s. SetNodeTokenScope (nil/"" = ein Token für alle).
	hostToken func(hostID string) string
	peerToken string
	// respawned: IDs der Instanzen, die RestoreLocal nach Neustart/Reboot frisch (leer) gestartet hat.
	respawned []string
	// remoteRestored: nach jeder auf einem Host wiederhergestellten Instanz (SetRemoteRestoredHook).
	remoteRestored func(instanceID string)

	binaryResolver BinaryResolver
	binaryLookup   BinaryLookup
	// Kapitel 29: einstellbare Node-Optionen (Schema je Typ + gespeicherte Werte).
	optionSchema map[string][]nodeoptions.Option
	optionStore  *nodeoptions.Store
	// optionsApplied: Instanz-ID → Hash der beim letzten (Neu-)Start wirksamen Optionswerte
	// (nicht persistiert; nach einem Orchestrator-Neustart unbekannt = nicht „veraltet“).
	optionsApplied map[string]string
	staticCatalog  []CatalogEntry
	registryURL    string
	natsURL        string
	// orchestratorURL (ARCHITECTURE.md §24.1, UMSETZUNG.md C16) — per
	// SetOrchestratorURL statt Konstruktor-Parameter gesetzt, um die
	// zahlreichen bestehenden New/newWithStore-Aufrufstellen (Tests)
	// nicht anfassen zu müssen; wie registryURL/natsURL nur einmal beim
	// Start gesetzt, vor dem ersten bedienten Request, deshalb ohne
	// Mutex gelesen.
	orchestratorURL  string
	store            instanceStore
	catalog          catalogStore
	events           EventPublisher
	nc               NATSRequester
	restartObserver  RestartObserver
	failoverObserver FailoverObserver

	mu             sync.Mutex
	instances      map[string]Instance
	pendingRestore []Instance // beim Laden nicht mehr laufende, nicht abgestürzte Instanzen (RestoreLocal/RestoreRemote)
	// remoteMissing/remoteBusy (ReconcileRemote): Zähler aufeinanderfolgender Agent-Meldungen, in denen eine als
	// laufend geführte entfernte Instanz fehlte, bzw. Instanzen, deren (Neu-)Start gerade läuft.
	remoteMissing map[string]int
	remoteBusy    map[string]bool
	// unconfirmed: Remote-Starts ohne Antwort in der Zeit; der Agent startet evtl. noch (s. startRemotePre).
	unconfirmed map[string]time.Time
	// rewireWhenSeen: unbeantwortete Neustarts, die neu zu verkabeln sind, sobald der Agent die Instanz meldet.
	rewireWhenSeen map[string]bool
	// seenInStore (SyncRemoteFromStore): entfernte Instanzen, deren Zeile dieser Prozess schon in der Tabelle sah.
	seenInStore map[string]bool
	// adoptedAtLoad: beim Laden noch laufende lokale Instanzen (per PID bzw. Container wiedererkannt). Sie sind keine
	// Kindprozesse dieses Orchestrators mehr; RestoreLocal hängt ihnen wieder eine Überwachung an (superviseAdopted).
	adoptedAtLoad []string
	// deadAtLoad: beim Laden nicht mehr laufende lokale Zeilen mit Herkunft (Origin), die nicht wiederhergestellt
	// werden (abgestürzt, Podman). Ob die Zeile diesem Orchestrator gehört, steht erst nach SetOrchestratorURL fest —
	// RestoreLocal löscht nur die eigenen; die eines Cluster-Partners bleiben unberührt.
	deadAtLoad      []Instance
	importedCatalog map[string]CatalogEntry
	// remoteTypeCheck (Kap. 85): prüft vor einem Remote-Start, ob der importierte Microservice auf dem Host installiert ist.
	remoteTypeCheck func(nodeType, version, hostID string) error
	restarts        map[string]*restartState

	// procState/resourceSamples (Kapitel 14 Teil 2) — Zustand für
	// sampleLocalResources(), keyed by Instanz-ID (nicht PID: ein
	// Neustart bekommt eine neue PID, das alte Ticks-Delta wäre falsch;
	// die Instanz-ID bleibt über einen Neustart hinweg gleich, s.
	// supervise()). resourceSamples ist bewusst getrennt von l.instances
	// gehalten (s. Instance.CPUPercent-Doku) — List() mischt erst beim
	// Lesen.
	procState        map[string]procCPUState
	containerCgroups map[string]containerCgroup
	resourceSamples  map[string]instanceResourceSample
	// gpuProbe misst die GPU des lokalen Hosts (Default gpu.Probe, in
	// Tests ersetzbar); localGPU ist der zuletzt gemessene Host-Pool.
	gpuProbe func(context.Context) gpu.Result
	localGPU *LocalGPUSample
	// localHost: letzte Messung von CPU/RAM/Netz des lokalen Hosts (nur
	// aus sampleLocalResources unter l.mu beschrieben).
	localHost      *LocalHostSample
	localHostState localHostState

	// totalRestarts zählt jeden tatsächlichen automatischen Neustart
	// (lokal wie remote, beide laufen durch recordRestartLocked) seit
	// Prozessstart kumulativ (S8, docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md:
	// "Launcher (Instanzen, Restarts)" für /metrics) — bewusst ein
	// eigener, nie sinkender Zähler statt der Summe der aktuell in
	// `instances` befindlichen `RestartCount`-Werte: Letztere sänke
	// fälschlich, sobald eine Instanz gestoppt/entfernt wird, was einen
	// Prometheus-Counter-Konsumenten (z. B. den S8-Soak-Test) in die
	// Irre führen würde.
	totalRestarts atomic.Uint64
}

// SetRestartObserver verdrahtet einen Beobachter für automatische
// Neustarts nach dem Konstruieren (main.go: workflows.Service braucht
// den Launcher als Konstruktor-Argument, kann also nicht schon selbst
// beim launcher.New()-Aufruf als Beobachter übergeben werden). Nicht
// nebenläufigkeitsgeschützt — vor dem ersten Start()-Aufruf verdrahten,
// wie die übrigen main.go-Service-Verkabelungen auch.
func (l *Launcher) SetRestartObserver(o RestartObserver) {
	l.restartObserver = o
}

// SetFailoverObserver verdrahtet einen Beobachter für endgültig
// aufgegebene (Crash-Loop-erschöpfte) Instanzen — gleiches Verdrahtungs-
// Muster/gleicher Zeitpunkt wie SetRestartObserver.
func (l *Launcher) SetFailoverObserver(o FailoverObserver) {
	l.failoverObserver = o
}

// New erstellt einen Launcher und lädt einen zuvor in store
// persistierten Stand (S4: `instances`-Tabelle statt
// data/instances.json) — Einträge, deren PID keinem laufenden Prozess
// mehr entspricht, werden verworfen (der Kind-Prozess kann zwischen
// zwei Orchestrator-Läufen jederzeit beendet worden sein, das ist kein
// Fehler). events/nc dürfen nil sein (z. B. in Tests) — nc nil bedeutet
// "kein Kommandokanal", Start()/Stop() mit einem hostID scheitern dann
// mit ErrRemoteUnavailable statt einer Nil-Pointer-Panik; rein lokaler
// Betrieb funktioniert unverändert. catalogStore darf ebenfalls nil
// sein (§17 Teil 4: kein Import-Feature verdrahtet) — Import-
// Katalog-Einträge sind dann leer, ImportCatalogEntry/
// RemoveCatalogEntry scheitern mit ErrCatalogImportUnavailable.
// Konkrete *Store-/*CatalogStore-Parameter (statt der intern genutzten
// Interfaces) der Einfachheit halber für main.go — Tests im Paket
// selbst rufen stattdessen das unexportierte newWithStore mit
// In-Memory-Fakes auf (gleiches Muster wie workflows.NewService/
// workflowStore).
// SetOrchestratorURL setzt die vom Launcher an jede neu gestartete
// lokale Instanz durchgereichte OMP_ORCHESTRATOR_URL (ARCHITECTURE.md
// §24.1) — von main.go direkt nach New() aufgerufen, bevor der
// HTTP-Server Anfragen bedient.
func (l *Launcher) SetOrchestratorURL(url string) {
	l.orchestratorURL = url
}

func New(catalog []CatalogEntry, registryURL, natsURL string, store *Store, events EventPublisher, nc NATSRequester, catalogDB *CatalogStore) *Launcher {
	// catalogDB explizit in ein catalogStore-Interface umwandeln statt
	// den *CatalogStore direkt durchzureichen: ein nil *CatalogStore, das
	// in eine Interface-Variable gesteckt wird, ergibt sonst ein
	// nicht-nil-Interface, das einen nil-Pointer umschließt (klassische
	// Go-Falle) — l.catalog == nil in loadImportedCatalog() würde dann
	// fälschlich false liefern und mit einer Nil-Pointer-Panik in
	// (*CatalogStore).List() abstürzen.
	var cs catalogStore
	if catalogDB != nil {
		cs = catalogDB
	}
	return newWithStore(catalog, registryURL, natsURL, store, events, nc, cs)
}

func newWithStore(staticCatalog []CatalogEntry, registryURL, natsURL string, store instanceStore, events EventPublisher, nc NATSRequester, catalog catalogStore) *Launcher {
	l := &Launcher{
		staticCatalog:    staticCatalog,
		registryURL:      registryURL,
		natsURL:          natsURL,
		store:            &countingStore{instanceStore: store},
		catalog:          catalog,
		events:           events,
		nc:               nc,
		instances:        map[string]Instance{},
		importedCatalog:  map[string]CatalogEntry{},
		restarts:         map[string]*restartState{},
		procState:        map[string]procCPUState{},
		containerCgroups: map[string]containerCgroup{},
		resourceSamples:  map[string]instanceResourceSample{},
		gpuProbe:         gpu.Probe,
		secretKey:        randomKey(),
	}
	l.loadState()
	l.loadImportedCatalog()
	return l
}

// loadImportedCatalog liest zuvor importierte Katalog-Einträge aus
// Postgres (§17 Teil 4) — Gegenstück zu loadState() für Instanzen. Kein
// Fehler, wenn l.catalog nil ist (Import-Feature nicht verdrahtet).
func (l *Launcher) loadImportedCatalog() {
	if l.catalog == nil {
		return
	}
	entries, err := l.catalog.List()
	if err != nil {
		slog.Warn("launcher: failed to read persisted catalog imports", "error", err)
		return
	}
	for _, e := range entries {
		l.importedCatalog[catalogKey(e.Type, e.Version)] = e
	}
}

// Catalog liefert die geladenen Katalog-Einträge (GET /api/v1/catalog)
// — statische deploy/catalog.json-Einträge zuerst, danach importierte
// (§17 Teil 4/5, mehrere Versionen desselben Typs erscheinen als
// getrennte Einträge), stabil sortiert nach (Typ, Version) für eine
// reihenfolgestabile API-Antwort (Go-Map-Iteration wäre sonst jitterig,
// gleicher Grund wie List()).
func (l *Launcher) Catalog() []CatalogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]CatalogEntry, 0, len(l.staticCatalog)+len(l.importedCatalog))
	for _, e := range l.staticCatalog {
		out = append(out, e.withOrigin(false))
	}
	imported := make([]CatalogEntry, 0, len(l.importedCatalog))
	for _, e := range l.importedCatalog {
		imported = append(imported, e.withOrigin(true))
	}
	sort.Slice(imported, func(i, j int) bool {
		if imported[i].Type != imported[j].Type {
			return imported[i].Type < imported[j].Type
		}
		return imported[i].Version < imported[j].Version
	})
	return append(out, imported...)
}

// ErrCatalogImportUnavailable wird geliefert, wenn ImportCatalogEntry/
// RemoveCatalogEntry aufgerufen werden, aber kein CatalogStore
// verdrahtet ist (§17 Teil 4 nicht konfiguriert).
var ErrCatalogImportUnavailable = errors.New("launcher: catalog import not available (no catalog store configured)")

// ErrCatalogMissingOrigin: ein Import ohne Herkunftsangaben wird abgelehnt (wer, welche Version, welche Lizenz).
var ErrCatalogMissingOrigin = errors.New("launcher: catalog entry needs vendor, softwareVersion and license")

// ErrCatalogTypeExists wird von ImportCatalogEntry geliefert, wenn der
// Typname bereits statisch vergeben ist (jede Version wäre eine
// Kollision mit dem reservierten Projekt-Namensraum) ODER bereits ein
// importierter Eintrag mit demselben (Type, Version)-Paar existiert —
// Import darf weder einen Projekt-eigenen Node-Typ noch eine bereits
// importierte Version stillschweigend überschreiben. Zwei importierte
// Einträge desselben Typs mit **unterschiedlicher** Version sind
// dagegen ausdrücklich erlaubt (§17 Teil 5).
var ErrCatalogTypeExists = errors.New("launcher: catalog type/version already exists")

// ErrCatalogTypeNotImported wird von RemoveCatalogEntry geliefert, wenn
// das (Type, Version)-Paar kein importierter Eintrag ist (unbekannt
// oder ein statischer Projekt-Eintrag — letzterer ist über diese API
// nie entfernbar).
var ErrCatalogTypeNotImported = errors.New("launcher: catalog type/version is not an imported entry")

// ErrCatalogTypeInUse wird von RemoveCatalogEntry geliefert, wenn noch
// mindestens eine Instanz mit genau diesem (Type, Version)-Paar läuft
// (§17.3d Punkt iv: "Löschen-Semantik: nur wenn keine laufende Instanz
// mehr referenziert").
var ErrCatalogTypeInUse = errors.New("launcher: catalog type/version is still referenced by a running instance")

// ErrCatalogVersionAmbiguous wird von Start()/resolveCatalogEntry
// geliefert (§17 Teil 5), wenn kein Version-Wert angegeben wurde, aber
// mehr als eine importierte Version desselben Typs existiert — anders
// als bei einer einzigen (oder gar keiner) importierten Version reicht
// "type" allein dann nicht mehr, um eindeutig zu bestimmen, welche
// gestartet werden soll. Versions trägt die verfügbaren Werte, damit
// der Aufrufer (UI/API-Client) gezielt nachfragen kann.
type ErrCatalogVersionAmbiguous struct {
	Type     string
	Versions []string
}

func (e *ErrCatalogVersionAmbiguous) Error() string {
	return fmt.Sprintf("launcher: catalog type %q has multiple versions (%s), version must be specified", e.Type, strings.Join(e.Versions, ", "))
}

// ImportedEntry liefert den importierten (nicht statischen) Container-Eintrag für Typ und Version. Ist version leer und
// der Typ nur einmal importiert, ist es dieser eine Eintrag.
func (l *Launcher) ImportedEntry(nodeType, version string) (CatalogEntry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.importedCatalog[catalogKey(nodeType, version)]; ok && e.Runner == runnerPodman {
		return e, true
	}
	if version != "" {
		return CatalogEntry{}, false
	}
	var found CatalogEntry
	n := 0
	for _, e := range currentVersions(l.importedVersionsOfTypeLocked(nodeType)) {
		if e.Runner == runnerPodman {
			found, n = e, n+1
		}
	}
	return found, n == 1
}

// SetRemoteTypeCheck setzt die Prüfung „Typ auf Host installiert?“ (Kap. 85) für importierte Container-Typen.
func (l *Launcher) SetRemoteTypeCheck(f func(nodeType, version, hostID string) error) {
	l.mu.Lock()
	l.remoteTypeCheck = f
	l.mu.Unlock()
}

// ErrCatalogInvalidEntry wird von ImportCatalogEntry geliefert, wenn
// entry schon formal nicht importierbar ist (kein Typname, kein
// runnerPodman, kein Image) — Import ist per Nutzerentscheidung
// (2026-07-20) ausschließlich für Container-Images vorgesehen, ein
// Prozess-Kommando-Import würde bedeuten, ein Fremd-Binary direkt auf
// dem Host laufen zu lassen (die Namensraum-Isolation aus podman.go
// gäbe es dafür nicht).
var ErrCatalogImageMissing = errors.New("launcher: image of foreign function is not available locally (podman pull first)")

var ErrCatalogInvalidEntry = errors.New("launcher: catalog entry is not a valid podman-runner entry (type/image required)")

// ImportCatalogEntry fügt entry als neuen, importierten Katalog-Eintrag
// hinzu (§17 Teil 4). Vor der Persistenz läuft immer die
// C9-Mindestprüfung (Nutzerentscheidung 2026-07-20, s. admission.go):
// entry wird als eigener Wegwerf-Container gestartet und muss den
// vollständigen Node-Contract-Check bestehen (kein FAIL), sonst wird
// der Import abgelehnt — dieser Weg ist der einzige Weg, Einträge in
// importedCatalog zu bekommen, es gibt also keinen Aufrufer, der die
// Prüfung umgehen könnte.
func (l *Launcher) ImportCatalogEntry(entry CatalogEntry) error {
	if l.catalog == nil {
		return ErrCatalogImportUnavailable
	}
	if entry.Type == "" || entry.Runner != runnerPodman || entry.Image == "" || !podmanrun.ValidGPU(entry.GPU) {
		return ErrCatalogInvalidEntry
	}
	entry.Vendor, entry.License = strings.TrimSpace(entry.Vendor), strings.TrimSpace(entry.License)
	entry.SoftwareVersion, entry.Origin = strings.TrimSpace(entry.SoftwareVersion), ""
	if !entry.ownPackage() && (entry.Vendor == "" || entry.SoftwareVersion == "" || entry.License == "") {
		return ErrCatalogMissingOrigin
	}

	l.mu.Lock()
	_, staticExists := findStatic(l.staticCatalog, entry.Type)
	old, importedExists := l.importedCatalog[catalogKey(entry.Type, entry.Version)]
	// Früher ohne Herkunftsangaben importiert: derselbe Eintrag (gleiches Image) ergänzt NUR diese drei Felder. Entfernen und neu
	// importieren würde sonst das Datenvolume des Nodes kosten.
	if importedExists && old.Image == entry.Image && (old.Vendor == "" || old.SoftwareVersion == "" || old.License == "") {
		old.Vendor, old.SoftwareVersion, old.License = entry.Vendor, entry.SoftwareVersion, entry.License
		defer l.mu.Unlock()
		if err := l.catalog.Put(old); err != nil {
			return err
		}
		l.importedCatalog[catalogKey(old.Type, old.Version)] = old
		return nil
	}
	if staticExists || importedExists {
		l.mu.Unlock()
		return ErrCatalogTypeExists
	}
	l.mu.Unlock()

	if entry.Foreign {
		// Fremdfunktion: kein Node-Contract zu prüfen, aber das Image muss da sein (sonst scheitert erst der Start).
		if !podmanrun.ImageExists(entry.Image) {
			return fmt.Errorf("%w: %s (%s)", ErrCatalogImageMissing, entry.Image, entry.Type)
		}
	} else {
		results, err := runAdmissionCheck(entry, l.registryURL, l.natsURL)
		if err != nil {
			return fmt.Errorf("launcher: admission check for %q: %w", entry.Type, err)
		}
		for _, r := range results {
			if r.Status == checker.StatusFail {
				return &ErrAdmissionCheckFailed{Results: results}
			}
		}
	}

	if err := l.catalog.Put(entry); err != nil {
		return fmt.Errorf("launcher: persist imported catalog entry %q: %w", entry.Type, err)
	}

	l.mu.Lock()
	l.importedCatalog[catalogKey(entry.Type, entry.Version)] = entry
	l.mu.Unlock()
	return nil
}

// RemoveCatalogEntry entfernt einen zuvor importierten Katalog-Eintrag
// (§17 Teil 5: identifiziert durch das Paar nodeType/version, nicht nur
// nodeType — mehrere Versionen desselben Typs können parallel
// existieren) — abgelehnt, wenn er gar nicht importiert wurde (unbekannt
// oder ein statischer Eintrag) oder noch mindestens eine Instanz mit
// genau diesem (Typ, Version) läuft.
func (l *Launcher) RemoveCatalogEntry(nodeType, version string) error {
	if l.catalog == nil {
		return ErrCatalogImportUnavailable
	}

	l.mu.Lock()
	if _, ok := l.importedCatalog[catalogKey(nodeType, version)]; !ok {
		l.mu.Unlock()
		return ErrCatalogTypeNotImported
	}
	for _, inst := range l.instances {
		if inst.Type == nodeType && inst.Version == version {
			l.mu.Unlock()
			return ErrCatalogTypeInUse
		}
	}
	l.mu.Unlock()

	if err := l.catalog.Delete(nodeType, version); err != nil {
		return fmt.Errorf("launcher: delete imported catalog entry %q (version %q): %w", nodeType, version, err)
	}

	l.mu.Lock()
	removed := l.importedCatalog[catalogKey(nodeType, version)]
	delete(l.importedCatalog, catalogKey(nodeType, version))
	stillUsed := l.imageUsedLocked(removed.Image)
	typeStillImported := false
	for _, e := range l.importedCatalog {
		if e.Type == nodeType {
			typeStillImported = true
		}
	}
	l.mu.Unlock()

	// Deinstallation heißt: auch das Image (mit Engine, Modellen …) verschwindet vom Host — es sei denn, ein anderer Eintrag nutzt es noch.
	if removed.Image != "" && !stillUsed {
		if err := removeContainerImage(removed.Image); err != nil {
			return fmt.Errorf("launcher: catalog entry %q removed, but its image could not be deleted: %w", nodeType, err)
		}
		// Aus dem Verzeichnis per Digest geholt: das Image besteht ohne Namen weiter, bis es über seine ID entfernt wird.
		if removed.Directory != nil {
			if err := removeUnnamedImage(removed.Directory.ImageID); err != nil {
				slog.Warn("launcher: image of a removed directory entry could not be deleted", "type", nodeType, "error", err)
			}
		}
	}
	// letzte Version des Typs weg: auch dessen dauerhafte Daten
	if removed.DataDir != "" && !typeStillImported {
		if err := removeDataVolume(nodeType); err != nil {
			return fmt.Errorf("launcher: catalog entry %q removed, but its data volume could not be deleted: %w", nodeType, err)
		}
	}
	return nil
}

// imageUsedLocked: nutzt ein statischer oder importierter Katalog-Eintrag dieses Image? Aufrufer hält l.mu.
func (l *Launcher) imageUsedLocked(image string) bool {
	if image == "" {
		return false
	}
	for _, e := range l.staticCatalog {
		if e.Image == image {
			return true
		}
	}
	for _, e := range l.importedCatalog {
		if e.Image == image {
			return true
		}
	}
	return false
}

func findStatic(entries []CatalogEntry, nodeType string) (CatalogEntry, bool) {
	for _, e := range entries {
		if e.Type == nodeType {
			return e, true
		}
	}
	return CatalogEntry{}, false
}

// importedVersionsOfType liefert alle importierten Versionen von
// nodeType (unsortiert) — gebraucht für die Mehrdeutigkeits-Auflösung
// in resolveCatalogEntry sowie für die Fehlermeldung in
// ErrCatalogVersionAmbiguous. Aufrufer muss l.mu bereits halten.
func (l *Launcher) importedVersionsOfTypeLocked(nodeType string) []CatalogEntry {
	var matches []CatalogEntry
	for _, e := range l.importedCatalog {
		if e.Type == nodeType {
			matches = append(matches, e)
		}
	}
	return matches
}

// currentVersions lässt abgelöste Versionen weg (CatalogEntry.Superseded), solange eine andere übrig bleibt.
func currentVersions(all []CatalogEntry) []CatalogEntry {
	var cur []CatalogEntry
	for _, e := range all {
		if !e.Superseded {
			cur = append(cur, e)
		}
	}
	if len(cur) == 0 {
		return all
	}
	return cur
}

// ActivateCatalogVersion macht (nodeType, version) zur geltenden Version: alle übrigen importierten Versionen des Typs gelten als
// abgelöst. Laufende Instanzen behalten ihre Version.
func (l *Launcher) ActivateCatalogVersion(nodeType, version string) error {
	if l.catalog == nil {
		return ErrCatalogImportUnavailable
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.importedCatalog[catalogKey(nodeType, version)]; !ok {
		return ErrCatalogTypeNotImported
	}
	for _, e := range l.importedVersionsOfTypeLocked(nodeType) {
		if old := e.Superseded; old != (e.Version != version) {
			e.Superseded = !old
			if err := l.catalog.Put(e); err != nil {
				return err
			}
			l.importedCatalog[catalogKey(e.Type, e.Version)] = e
		}
	}
	return nil
}

// resolveCatalogEntry löst (nodeType, version) auf einen konkreten
// CatalogEntry auf (§17 Teil 5) — Start()s eigentliche Katalog-Suche.
// Ein leerer version-Wert ist kein Sonderfall, sondern der Normalfall
// für alle statischen Einträge (die haben keine Version) und für
// importierte Typen mit genau einer Version: nur wenn ein Typ mehrere
// importierte Versionen hat UND version leer gelassen wurde, ist eine
// explizite Auswahl nötig (ErrCatalogVersionAmbiguous) — unverändertes
// Verhalten für jeden Aufrufer, der (wie vor §17 Teil 5) nie eine
// Version übergibt und auch nie mehrere Versionen desselben Typs
// importiert hat.
func (l *Launcher) resolveCatalogEntry(nodeType, version string) (CatalogEntry, error) {
	if version != "" {
		entry, ok := l.findEntry(nodeType, version)
		if !ok {
			return CatalogEntry{}, ErrUnknownType
		}
		return entry, nil
	}

	if entry, ok := findStatic(l.staticCatalog, nodeType); ok {
		return entry, nil
	}

	l.mu.Lock()
	matches := currentVersions(l.importedVersionsOfTypeLocked(nodeType))
	l.mu.Unlock()

	switch len(matches) {
	case 0:
		return CatalogEntry{}, ErrUnknownType
	case 1:
		return matches[0], nil
	default:
		versions := make([]string, len(matches))
		for i, m := range matches {
			versions[i] = m.Version
		}
		sort.Strings(versions)
		return CatalogEntry{}, &ErrCatalogVersionAmbiguous{Type: nodeType, Versions: versions}
	}
}

// List liefert alle aktuell bekannten Instanzen (GET /api/v1/instances).
// Mischt für lokale Instanzen den zuletzt von sampleLocalResources()
// gemessenen CPU%/RSS-Stand ein (Kapitel 14 Teil 2) — eine reine
// Lesekopie, l.instances selbst bleibt unverändert (s.
// Instance.CPUPercent-Doku).
func (l *Launcher) List() []Instance {
	l.mu.Lock()
	defer l.mu.Unlock()
	list := make([]Instance, 0, len(l.instances))
	for _, inst := range l.instances {
		if rs, ok := l.resourceSamples[inst.ID]; ok {
			cpu, rss := rs.cpuPercent, rs.rssBytes
			inst.CPUPercent = &cpu
			if inst.HostID == "" && runtime.NumCPU() > 0 {
				hp := cpu / float64(runtime.NumCPU())
				inst.HostCPUPercent = &hp
			}
			inst.RSSBytes = &rss
			inst.GPUPercent, inst.GPUMemBytes = rs.gpuPercent, rs.gpuMem
		}
		list = append(list, inst)
	}
	return list
}

// LocalGPUSample ist die zuletzt gemessene GPU-Pool-Momentaufnahme des
// Hosts, auf dem der Orchestrator läuft (Auslastung gemittelt, Speicher
// summiert über Count GPUs).
type LocalGPUSample struct {
	Count       int
	UtilPercent float64
	MemUsed     uint64
	MemTotal    uint64
}

// LocalGPU liefert die zuletzt gemessene lokale GPU; nil = nicht gemessen
// (keine NVIDIA-GPU / nvidia-smi nicht verfügbar).
func (l *Launcher) LocalGPU() *LocalGPUSample {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.localGPU == nil {
		return nil
	}
	c := *l.localGPU
	return &c
}

// LocalHost liefert die zuletzt gemessene Last des lokalen Hosts; nil =
// noch nicht gemessen.
func (l *Launcher) LocalHost() *LocalHostSample {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.localHost == nil {
		return nil
	}
	c := *l.localHost
	if c.Net != nil {
		n := *c.Net
		c.Net = &n
	}
	return &c
}

// TotalRestarts liefert die kumulative Anzahl automatischer Neustarts
// (lokal + remote) seit Prozessstart (S8) — s. totalRestarts-Doku.
func (l *Launcher) TotalRestarts() uint64 {
	return l.totalRestarts.Load()
}

// Rename ändert das Anzeige-Label einer Instanz (Nutzerwunsch 2026-10-09). Die
// Instanz-ID bleibt; das Label wird persistiert und bei jedem Neustart (Crash-Restart,
// Re-Adoption) als OMP_LABEL wiederverwendet. Die laufende NMOS-Registrierung
// aktualisiert der Aufrufer (httpapi.handlePatchInstance).
func (l *Launcher) Rename(id, label string) error {
	label = strings.TrimSpace(label)
	if label == "" {
		return errors.New("launcher: label must not be empty")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	inst, ok := l.instances[id]
	if !ok {
		return ErrUnknownInstance
	}
	inst.Label = label
	l.instances[id] = inst
	return l.persistInstanceLocked(id)
}

// Get liefert eine einzelne Instanz per ID (ARCHITECTURE.md §24.1,
// UMSETZUNG.md C16) — u. a. für die Service-Token-Ausgabe, die
// LaunchSecret braucht, das List() zwar mitliefert (kein json:"-" bei
// direktem Feldzugriff, das Tag betrifft nur die JSON-Serialisierung),
// aber ein einzelner Lookup ist hier klarer als ein Full-Scan über
// List() im Aufrufer.
func (l *Launcher) Get(id string) (Instance, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	inst, ok := l.instances[id]
	if ok {
		inst.LaunchSecret = l.secretFor(id) // auch für aus der Datenbank geladene Instanzen
	}
	return inst, ok
}

// ForeignLocals liefert die auf dem Rechner eines anderen Cluster-Mitglieds laufenden „lokalen“ Instanzen (Kap. 149):
// sie stehen in der geteilten Tabelle, werden hier aber nicht geführt.
func (l *Launcher) ForeignLocals() []Instance {
	saved, err := l.store.List()
	if err != nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Instance
	for _, inst := range saved {
		if _, here := l.instances[inst.ID]; here || inst.ExecHost() != "" || inst.Origin == "" || inst.Origin == l.orchestratorURL {
			continue
		}
		out = append(out, inst)
	}
	return out
}

// resourceSampleInterval — gleicher Takt wie der Host-Agent (Kapitel 14
// Teil 1/2 einheitlich 5s), damit lokale und entfernte Instanzen
// vergleichbar aktuelle Werte zeigen (s. host-agent/main.go
// telemetryInterval).
const resourceSampleInterval = 5 * time.Second

// Run sampelt periodisch CPU%/RSS aller lokal laufenden Instanzen aus
// /proc/<pid> (Kapitel 14 Teil 2, docs/END-GOAL-FEATURES.md §14.3b) —
// das lokale Gegenstück zu host-agent/internal/telemetry.ProcessSampler.
// Entfernte Instanzen (HostID gesetzt) liefern ihre Werte stattdessen
// über den Host-Agent-Metrik-Payload (hosts.Metrics.Instances) —
// httpapi.handleListInstances mischt beide Quellen beim Response-Bau
// zusammen. Launcher kennt das hosts-Paket bewusst nicht (keine neue
// Paketabhängigkeit nur für eine Anzeige-Ergänzung). Läuft bis ctx
// endet, wie registry.Poller.Run/placement.Engine.Run.
func (l *Launcher) Run(ctx context.Context) {
	ticker := time.NewTicker(resourceSampleInterval)
	defer ticker.Stop()
	tick := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.sampleLocalResources()
			if tick++; tick%2 == 0 { // alle 10 s
				l.SyncRemoteFromStore()
			}
		}
	}
}

// sampleLocalResources misst utime+stime-Delta und VmRSS jeder lokal
// laufenden Instanz (HostID=="") — Kern von Run(). Ein Fehlschlag bei
// einer einzelnen PID (z. B. Prozess zwischen List-Aufbau und Messung
// beendet) überspringt nur diese Instanz, bricht den gesamten Tick
// nicht ab (gleiche Nachsicht wie der übrige Telemetrie-Code).
func (l *Launcher) sampleLocalResources() {
	// GPU vor dem Lock messen: nvidia-smi darf den Launcher bei einem
	// hängenden Treiber nicht blockieren (eigener 3-s-Timeout in gpu.Probe).
	var gres gpu.Result
	if l.gpuProbe != nil {
		gres = l.gpuProbe(context.Background())
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.localHost = l.localHostState.sample(os.Getenv("OMP_LOCAL_NET_IFACE"))

	if gres.Host != nil {
		l.localGPU = &LocalGPUSample{Count: gres.Host.Count, UtilPercent: gres.Host.UtilPercent, MemUsed: gres.Host.MemUsed, MemTotal: gres.Host.MemTotal}
	} else {
		l.localGPU = nil
	}

	active := make(map[string]bool, len(l.instances))
	for id, inst := range l.instances {
		if inst.ExecHost() != "" {
			continue
		}
		active[id] = true

		var (
			ticks, rss uint64
			err        error
			gpuPID     = inst.PID
		)
		if inst.ContainerID != "" {
			// Container: Messung über dessen cgroup (alle Prozesse im Container); Pfad einmal ermitteln und merken
			cg, ok := l.containerCgroups[id]
			if !ok || cg.dir == "" {
				if cg, err = containerCgroupLookup(inst.ContainerID); err != nil {
					continue
				}
				l.containerCgroups[id] = cg
			}
			gpuPID = cg.pid
			if cg.dir != "" {
				ticks, rss, err = containerUsage(cg.dir)
			} else {
				ticks, rss, err = processTreeUsage(cg.pid)
			}
			if err != nil {
				delete(l.containerCgroups, id) // Container neu gestartet o. ä.: beim nächsten Mal neu suchen
				continue
			}
		} else {
			if ticks, err = processTimes(inst.PID); err != nil {
				continue
			}
			if rss, err = processRSSBytes(inst.PID); err != nil {
				continue
			}
		}
		now := time.Now()
		prev, hadPrev := l.procState[id]
		l.procState[id] = procCPUState{ticks: ticks, at: now}
		if !hadPrev {
			continue
		}
		elapsed := now.Sub(prev.at).Seconds()
		if elapsed <= 0 || ticks < prev.ticks {
			continue
		}
		cpuPercent := (float64(ticks-prev.ticks) / clockTicksPerSecond / elapsed) * 100
		rs := instanceResourceSample{cpuPercent: cpuPercent, rssBytes: rss}
		if gres.Host != nil && gres.Procs != nil {
			g := gpu.ForTree(gres.Procs, gres.Parents, gpuPID)
			rs.gpuPercent = &g.SM
			if g.HasFB {
				rs.gpuMem = &g.FB
			}
		}
		l.resourceSamples[id] = rs
	}

	// Zustand nicht mehr lokal aktiver Instanzen entfernen (gestoppt,
	// abgestürzt, oder gerade auf einen Host verlagert) — verhindert
	// unbegrenztes Wachstum über die Prozesslaufzeit des Orchestrators
	// hinweg.
	for id := range l.procState {
		if !active[id] {
			delete(l.containerCgroups, id)
			delete(l.procState, id)
			delete(l.resourceSamples, id)
		}
	}
}

// Start sucht nodeType im Katalog und startet ihn — lokal als
// Subprozess (hostID leer, UMSETZUNG.md C8) oder auf einem entfernten,
// per omp-host-agent registrierten Host (hostID gesetzt, §18.5,
// UMSETZUNG.md D6 Teil 2). Die eigentliche Registry-Erscheinung läuft
// in beiden Fällen über die normale Selbstregistrierung des gestarteten
// Nodes — Start() fasst den Graph selbst nicht an.
// Start startet nodeType — lokal (hostID leer) oder auf einem entfernten
// Host (§18.5). extraEnv überschreibt den Katalog-eigenen `env`-Block
// für passende Schlüssel, gewinnt aber nie gegen die fünf vom Launcher
// selbst vorgegebenen OMP_*-Variablen (s. `buildEnv`) — gedacht für
// Workflow-Settings wie die Programm-Auflösung (Kapitel 15,
// docs/END-GOAL-FEATURES.md §15.3c), die pro Workflow-Start variieren,
// ohne den Katalog selbst zu ändern. Darf nil sein (z. B. ein direkter
// Katalog-Start über die Palette, ohne Workflow-Kontext).
// Seit S3 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) auch für Remote-
// Starts wirksam — der Host-Agent prüft jeden extraEnv-Schlüssel gegen
// seine eigene Allowlist (host-agent/internal/commands.
// allowedExtraEnvKeys, zunächst nur OMP_WIDTH/OMP_HEIGHT) und lehnt die
// gesamte Start-Anfrage ab, wenn ein nicht gelisteter Schlüssel dabei
// ist — die Sicherheitsgrenze aus dem Paketkommentar ("nur
// Katalog-Einträge, keine freien Kommandos") bleibt intakt, sie gilt
// jetzt zusätzlich für Umgebungsvariablen statt nur für den Node-Typ.
func (l *Launcher) Start(nodeType, version, hostID string, extraEnv map[string]string) (Instance, error) {
	return l.StartLabeled(nodeType, version, hostID, "", extraEnv)
}

// StartLabeled ist Start plus optionalem customLabel (Nutzerwunsch
// 2026-07-28: Quellen tauchten in Kreuzschienen-Dropdowns nur als
// "<Typ> (<Instanz-ID-Kurzform>)" auf, ohne Möglichkeit, sie sinnvoll zu
// benennen). Leer = unverändertes Verhalten (automatisch generiertes
// Label aus Katalog-Label/Node-Typ + Instanz-ID-Kurzform); nicht-leer
// ersetzt dieses Label 1:1 (wird u. a. zu OMP_LABEL und damit zum NMOS-
// Sender-Label, s. omp-node-sdk::node::start).
func (l *Launcher) StartLabeled(nodeType, version, hostID, customLabel string, extraEnv map[string]string) (Instance, error) {
	hostID, err := l.route(hostID)
	if err != nil {
		return Instance{}, err
	}
	if hostID != "" {
		return l.startRemote(nodeType, version, hostID, customLabel, extraEnv, "")
	}
	_, extraEnv = popTraceID(nodeType, hostID, customLabel, extraEnv)
	return l.startLocal(nodeType, version, customLabel, extraEnv, "", "")
}

// ErrInvalidStartOption: eine Option des Startdialogs ist unbekannt oder ungültig (nichts wurde gestartet).
var ErrInvalidStartOption = errors.New("launcher: ungültige Start-Option")

// StartWithOptions wie StartLabeled, mit Instanz-Optionswerten (Startdialog des Flow-Editors): sie werden gegen das Schema des Node-Typs geprüft und
// als Instanz-Werte gespeichert, BEVOR der Prozess startet — er liest sie also schon beim ersten Start. Schlägt der Start fehl, werden sie wieder entfernt.
// Ein unbekannter Schlüssel oder ein ungültiger Wert verhindert den Start (Fehler, nichts gestartet).
func (l *Launcher) StartWithOptions(nodeType, version, hostID, customLabel string, extraEnv, options map[string]string) (Instance, error) {
	if len(options) == 0 {
		return l.StartLabeled(nodeType, version, hostID, customLabel, extraEnv)
	}
	l.mu.Lock()
	schema, store := l.optionSchema[nodeType], l.optionStore
	l.mu.Unlock()
	if store == nil || len(schema) == 0 {
		return Instance{}, fmt.Errorf("%w: %s hat keine einstellbaren Optionen", ErrInvalidStartOption, nodeType)
	}
	clean := map[string]string{}
	for k, v := range options {
		opt, ok := nodeoptions.Find(schema, k)
		if !ok {
			return Instance{}, fmt.Errorf("%w: unbekannte Option %q für %s", ErrInvalidStartOption, k, nodeType)
		}
		// Pfade werden nur lokal auf dem Orchestrator geprüft; auf einem Remote-Host gelten sie dort (der Host-Agent prüft sie gegen sein Dateisystem).
		val, _, err := nodeoptions.ValidateWith(opt, v, hostID == "")
		if err != nil {
			return Instance{}, fmt.Errorf("%w: %q: %v", ErrInvalidStartOption, k, err)
		}
		if val != "" {
			clean[k] = val
		}
	}
	hostID, err := l.route(hostID) // nach der Optionsprüfung: ein lokaler Start prüft Pfade gegen diesen Rechner
	if err != nil {
		return Instance{}, err
	}
	var storedID string
	pre := func(id string) {
		storedID = id
		for k, v := range clean {
			if err := store.Set(nodeoptions.ScopeInstance, id, k, v, "start-dialog"); err != nil {
				slog.Warn("launcher: Startoption nicht gespeichert", "instance", id, "option", k, "error", err)
			}
		}
	}
	var inst Instance
	if hostID != "" {
		inst, err = l.startRemotePre(nodeType, version, hostID, customLabel, extraEnv, "", pre)
	} else {
		inst, err = l.startLocalPre(nodeType, version, customLabel, extraEnv, "", "", pre)
	}
	if err != nil && storedID != "" {
		_ = store.DeleteInstance(storedID)
	}
	return inst, err
}

// startLocal — unverändertes Verhalten aus C8 (OMP_INSTANCE_ID/
// OMP_LABEL/OMP_PORT=0 sowie die Registry-/NATS-URLs des Orchestrators
// als Subprozess-Umgebung, Ergebnis persistiert) plus optionales
// extraEnv (s. `Start`-Doku). version (§17 Teil 5) wählt zwischen
// mehreren importierten Versionen desselben Typs — leer heißt "die
// einzige/statische Version", s. resolveCatalogEntry.
func (l *Launcher) startLocal(nodeType, version, customLabel string, extraEnv map[string]string, optionsFrom, pin string) (Instance, error) {
	return l.startLocalPre(nodeType, version, customLabel, extraEnv, optionsFrom, pin, nil)
}

// startLocalPre wie startLocal; pre(id) läuft, sobald die Instanz-ID feststeht und bevor der Prozess seine Optionen liest (Startdialog: Instanz-Werte).
func (l *Launcher) startLocalPre(nodeType, version, customLabel string, extraEnv map[string]string, optionsFrom, pin string, pre func(id string)) (Instance, error) {
	entry, err := l.resolveCatalogEntry(nodeType, version)
	if err != nil {
		return Instance{}, err
	}

	id, err := newInstanceID()
	if err != nil {
		return Instance{}, fmt.Errorf("launcher: generate instance id: %w", err)
	}
	if pre != nil {
		pre(id)
	}
	extraEnv = withStateKey(extraEnv, id, optionsFrom)
	extraEnv = l.withMxlHistory(extraEnv)
	label := customLabel
	if label == "" {
		label = fmt.Sprintf("%s (%s)", entry.Label, id[:8])
	}
	launchSecret := l.secretFor(id)

	if entry.Runner == runnerPodman {
		return l.startPodmanLocal(nodeType, entry, id, label, launchSecret, extraEnv, optionsFrom)
	}
	if entry.Runner != runnerProcess {
		return Instance{}, ErrUnsupportedRunner
	}

	entry, nodeVersion, perr := l.applyBinary(entry, pin)
	if perr != nil {
		return Instance{}, perr
	}
	cmd, stderrTail, err := l.execEntry(entry, id, label, launchSecret, l.withOptions(nodeType, id, optionsFrom, extraEnv))
	if err != nil {
		return Instance{}, fmt.Errorf("launcher: start %s: %w", nodeType, err)
	}

	inst := Instance{OptionsApplied: l.appliedFor(id), ID: id, Type: nodeType, Label: label, PID: cmd.Process.Pid, ExtraEnv: extraEnv, Version: entry.Version, NodeVersion: nodeVersion, LaunchSecret: launchSecret, Origin: l.orchestratorURL}

	l.mu.Lock()
	l.instances[id] = inst
	if err := l.persistInstanceLocked(id); err != nil {
		slog.Warn("launcher: failed to persist instance state", "error", err)
	}
	l.mu.Unlock()

	// Der Orchestrator ist Elternprozess und muss auf das Prozessende
	// warten, sonst bleibt ein Zombie zurück, auch wenn niemand DELETE
	// /api/v1/instances/<id> aufruft (Kind stirbt z. B. durch einen
	// Pipeline-Fehler von selbst). supervise behandelt ein solches
	// unerwartetes Ende: automatischer Neustart in derselben Instanz-ID
	// (K7-Teil-1), solange die Crash-Loop-Bremse nicht greift — vorher
	// verschwand die Instanz einfach spurlos aus der Kachel-Ansicht,
	// sobald die NMOS-Registrierung ablief, ohne jedes Signal in der UI.
	// extraEnv wandert mit, damit ein automatischer Neustart dieselben
	// Workflow-Settings (z. B. Auflösung) wieder anwendet, nicht die
	// Katalog-Defaults.
	safego.Go("launcher.supervise", func() { l.supervise(id, nodeType, entry, label, extraEnv, cmd, stderrTail) })

	return inst, nil
}

// SetNodeOptions aktiviert die einstellbaren Node-Optionen (Kapitel 29): Schema je
// Node-Typ und der Wertespeicher. Beides darf nil sein (dann tut der Launcher wie früher).
func (l *Launcher) SetNodeOptions(schema map[string][]nodeoptions.Option, store *nodeoptions.Store) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.optionSchema = schema
	l.optionStore = store
}

// NodeOptions liefert das Optionsschema eines Node-Typs (leer = keine).
func (l *Launcher) NodeOptions(nodeType string) []nodeoptions.Option {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.optionSchema[nodeType]
}

// optionValues liefert die wirksamen, im Schema deklarierten Werte:
// Typ-Werte und Instanz-Werte getrennt (Fehler beim Lesen = keine Werte, der Start geht vor).
func (l *Launcher) optionValues(nodeType, instanceID string) (typeVals, instVals map[string]string) {
	l.mu.Lock()
	schema, store := l.optionSchema[nodeType], l.optionStore
	l.mu.Unlock()
	if len(schema) == 0 || store == nil {
		return nil, nil
	}
	keep := func(m map[string]string, err error) map[string]string {
		out := map[string]string{}
		if err != nil {
			slog.Warn("launcher: node-optionen nicht lesbar", "type", nodeType, "error", err)
			return out
		}
		for k, v := range m {
			if _, ok := nodeoptions.Find(schema, k); ok && v != "" {
				out[k] = v
			}
		}
		return out
	}
	return keep(store.Values(nodeoptions.ScopeType, nodeType)), keep(store.Values(nodeoptions.ScopeInstance, instanceID))
}

func hashOptions(a, b map[string]string) string {
	keys := make([]string, 0, len(a)+len(b))
	merged := map[string]string{}
	for k, v := range a {
		merged[k] = v
	}
	for k, v := range b {
		merged[k] = v
	}
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString(k + "=" + merged[k] + "\n")
	}
	return sb.String()
}

// withOptions mischt die Optionswerte in extraEnv: Typ-Wert < extraEnv (Workflow, z. B.
// Format-Preset) < Instanz-Wert. Gibt eine neue Map zurück (Instance.ExtraEnv bleibt
// unverändert, sonst würden alte Werte bei späteren Neustarts festgeschrieben) und merkt
// sich, welche Optionen für diese Instanz jetzt wirksam sind. valuesFrom (optional): Instanz,
// deren Instanz-Werte statt der eigenen gelten (Neustart per Stop + Start mit neuer ID).
func (l *Launcher) withOptions(nodeType, instanceID, valuesFrom string, extraEnv map[string]string) map[string]string {
	typeVals, instVals := l.optionLayers(nodeType, instanceID, valuesFrom)
	if len(typeVals) == 0 && len(instVals) == 0 && l.serviceToken == "" && l.nodeAPIToken == "" {
		return extraEnv
	}
	out := make(map[string]string, len(typeVals)+len(extraEnv)+len(instVals)+2)
	if l.serviceToken != "" {
		out[ServiceTokenEnv] = l.serviceToken // nur im Start-Umfeld, nie in Instance.ExtraEnv (das bleibt unverändert)
	}
	if t := l.nodeTokenFor(""); t != "" {
		out[nodeauth.Env] = t // ebenso nur im Start-Umfeld
	}
	if l.peerToken != "" {
		out[nodeauth.PeerEnv] = l.peerToken
	}
	for k, v := range typeVals {
		out[k] = v
	}
	for k, v := range extraEnv {
		out[k] = v
	}
	for k, v := range instVals {
		out[k] = v
	}
	return out
}

// StartInheriting startet wie StartLabeled, übernimmt aber die Instanz-Optionen der
// Instanz `optionsFrom` (Neustart mit neuer ID: die Einstellungen sollen von Anfang an gelten).
func (l *Launcher) StartInheriting(nodeType, version, hostID, customLabel string, extraEnv map[string]string, optionsFrom string) (inst Instance, err error) {
	defer func() { l.replaced(optionsFrom, inst, err) }()
	hostID, err = l.route(hostID)
	if err != nil {
		return Instance{}, err
	}
	if hostID != "" {
		return l.startRemote(nodeType, version, hostID, customLabel, extraEnv, optionsFrom)
	}
	return l.startLocal(nodeType, version, customLabel, extraEnv, optionsFrom, "")
}

// PinInstalled ist der Pin-Wert für „das im Katalog verzeichnete (installierte) Binary“.
const PinInstalled = "@installed"

// StartPinned startet wie StartInheriting, aber aus einer BESTIMMTEN Binary-Version (Pin = Versions-ID
// des Versionsspeichers, PinInstalled = Katalog-Binary, "" = produktive Version). Gebraucht für den
// Rollback eines gescheiterten Rollouts (zurück auf den Stand der alten Instanz). Remote-Hosts
// beziehen ihre Binaries über den Host-Agent — dort gilt der Pin nicht.
func (l *Launcher) StartPinned(nodeType, version, hostID, customLabel string, extraEnv map[string]string, optionsFrom, pin string) (inst Instance, err error) {
	defer func() { l.replaced(optionsFrom, inst, err) }()
	hostID, err = l.route(hostID)
	if err != nil {
		return Instance{}, err
	}
	if hostID != "" {
		return l.startRemote(nodeType, version, hostID, customLabel, extraEnv, optionsFrom)
	}
	return l.startLocal(nodeType, version, customLabel, extraEnv, optionsFrom, pin)
}

// replaced meldet, dass ein Node als Ersatz (oder Kopie) eines anderen gestartet wurde.
func (l *Launcher) replaced(oldID string, inst Instance, err error) {
	if err == nil && oldID != "" && inst.ID != oldID && l.OnReplace != nil {
		l.OnReplace(oldID, inst.ID)
	}
}

// BinaryLookup liefert den Pfad einer bestimmten Binary-Version (Kapitel 28 Schritt 3).
type BinaryLookup func(binaryName, versionID string) (path string, ok bool)

// SetBinaryLookup aktiviert Pins auf bestimmte Versionen.
func (l *Launcher) SetBinaryLookup(f BinaryLookup) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.binaryLookup = f
}

// applyBinary wählt das Binary: Pin vor produktiver Version vor Katalog-Binary.
func (l *Launcher) applyBinary(entry CatalogEntry, pin string) (CatalogEntry, string, error) {
	switch pin {
	case "":
		e, id := l.applyProductiveBinary(entry)
		return e, id, nil
	case PinInstalled:
		return entry, "", nil
	}
	l.mu.Lock()
	lookup := l.binaryLookup
	l.mu.Unlock()
	if lookup == nil || len(entry.Command) == 0 {
		return entry, "", fmt.Errorf("launcher: Version %q nicht verfügbar (kein Versionsspeicher)", pin)
	}
	path, ok := lookup(filepath.Base(entry.Command[0]), pin)
	if !ok {
		return entry, "", fmt.Errorf("launcher: Version %q von %s nicht im Versionsspeicher", pin, filepath.Base(entry.Command[0]))
	}
	cmd := append([]string(nil), entry.Command...)
	cmd[0] = path
	entry.Command = cmd
	return entry, pin, nil
}

// appliedFor liefert den beim Start gemerkten Optionsstand einer (neuen) Instanz.
func (l *Launcher) appliedFor(instanceID string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.optionsApplied[instanceID]
}

// optionLayers liest Typ- und Instanz-Werte und merkt sich den Stand als „für diese
// Instanz wirksam“ (Grundlage von OptionsChanged).
func (l *Launcher) optionLayers(nodeType, instanceID, valuesFrom string) (typeVals, instVals map[string]string) {
	if valuesFrom == "" {
		valuesFrom = instanceID
	}
	typeVals, instVals = l.optionValues(nodeType, valuesFrom)
	h := hashOptions(typeVals, instVals)
	l.mu.Lock()
	if l.optionsApplied == nil {
		l.optionsApplied = map[string]string{}
	}
	l.optionsApplied[instanceID] = h
	if inst, ok := l.instances[instanceID]; ok && inst.OptionsApplied != h {
		inst.OptionsApplied = h // Neustart einer bestehenden Instanz: Stand nachziehen und persistieren
		l.instances[instanceID] = inst
		if l.store != nil {
			if err := l.persistInstanceLocked(instanceID); err != nil {
				slog.Warn("launcher: failed to persist instance state", "error", err)
			}
		}
	}
	l.mu.Unlock()
	return typeVals, instVals
}

// remoteOptions: die Optionen für einen Remote-Start. Gleiche Rangfolge wie lokal (Typ <
// extraEnv < Instanz), aber extraEnv geht separat und bleibt über die Allowlist des Agents
// geschützt — hier nur Typ-Werte, die extraEnv nicht ohnehin setzt, plus Instanz-Werte.
func (l *Launcher) remoteOptions(nodeType, instanceID, valuesFrom string, extraEnv map[string]string) map[string]string {
	typeVals, instVals := l.optionLayers(nodeType, instanceID, valuesFrom)
	if len(typeVals) == 0 && len(instVals) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range typeVals {
		if _, set := extraEnv[k]; !set {
			out[k] = v
		}
	}
	for k, v := range instVals {
		out[k] = v
	}
	return out
}

// CheckPathOnHost prüft einen Pfad auf dem Dateisystem eines Remote-Hosts (Host-Agent).
func (l *Launcher) CheckPathOnHost(hostID, path, kind string) (nodeoptions.PathInfo, error) {
	if l.nc == nil {
		return nodeoptions.PathInfo{}, ErrRemoteUnavailable
	}
	resp, err := l.sendCommand(hostID, remoteCommand{Action: "check-path", Path: path, Kind: kind})
	if err != nil {
		return nodeoptions.PathInfo{}, err
	}
	if !resp.OK {
		return nodeoptions.PathInfo{}, fmt.Errorf("host %s: %s", hostID, resp.Error)
	}
	var info nodeoptions.PathInfo
	if err := json.Unmarshal([]byte(resp.Detail), &info); err != nil {
		return nodeoptions.PathInfo{}, fmt.Errorf("host %s: unlesbare Antwort: %w", hostID, err)
	}
	return info, nil
}

// FileOp führt eine Dateioperation (Kap. 86) auf einem Host aus: hostID leer = der Orchestrator-Rechner (direkt),
// sonst über den Host-Agent des Hosts. Das Ergebnis ist das JSON der jeweiligen jobwire-Ergebnisart.
func (l *Launcher) FileOp(hostID string, op jobwire.FileOp) ([]byte, error) {
	if hostID == "" {
		return jobwire.RunFileOpTimeout(op, 0) // mit Frist: ein hängender Mount blockiert den Orchestrator nie
	}
	if l.nc == nil {
		return nil, ErrRemoteUnavailable
	}
	timeout := remoteCommandTimeout
	if jobwire.OpTimeout(op.Op) > remoteCommandTimeout { // ändernde Operationen dürfen länger dauern (Papierkorb, Leeren)
		timeout = jobwire.WriteOpNATSTimeout
	}
	resp, err := l.sendCommandT(hostID, remoteCommand{Action: jobwire.ActionFiles, FileOp: &op}, timeout)
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("host %s: %s", hostID, resp.Error)
	}
	return []byte(resp.Detail), nil
}

// CardConnector ist ein von einem Host-Agent erkannter Capture-Karten-Anschluss (Kap. 76).
type CardConnector struct {
	Vendor string `json:"vendor"`
	Device int    `json:"device"`
	Dir    string `json:"dir"` // "in" | "out"
	Name   string `json:"name"`
}

// CardsOnHost fragt den Host-Agent nach den erkannten Capture-Karten-Anschlüssen (Aktion list-cards).
func (l *Launcher) CardsOnHost(hostID string) ([]CardConnector, error) {
	if l.nc == nil {
		return nil, ErrRemoteUnavailable
	}
	resp, err := l.sendCommand(hostID, remoteCommand{Action: "list-cards"})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("host %s: %s", hostID, resp.Error)
	}
	var out []CardConnector
	if err := json.Unmarshal([]byte(resp.Detail), &out); err != nil {
		return nil, fmt.Errorf("host %s: unlesbare Antwort: %w", hostID, err)
	}
	return out, nil
}

// MXLFlowsOnHost fragt den Host-Agent nach den Flows einer MXL-Domain dieses Hosts (Aktion mxl-flows): Schreiber und
// Rest-Erkennung, der Agent scannt sein eigenes /dev/shm. Antwort: {"domain": Pfad, "flows": [...]}.
func (l *Launcher) MXLFlowsOnHost(hostID, domain string) (json.RawMessage, error) {
	if l.nc == nil {
		return nil, ErrRemoteUnavailable
	}
	resp, err := l.sendCommand(hostID, remoteCommand{Action: "mxl-flows", Domain: domain})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("host %s: %s", hostID, resp.Error)
	}
	return json.RawMessage(resp.Detail), nil
}

// MXLHeadsOnHost holt die Schreibstände der Flows einer Domain (Aktion mxl-heads). Kurze Frist: wird alle paar Sekunden
// gefragt. Ein älterer Agent kennt die Aktion nicht und antwortet mit einem Fehler.
func (l *Launcher) MXLHeadsOnHost(hostID, domain string) (json.RawMessage, error) {
	if l.nc == nil {
		return nil, ErrRemoteUnavailable
	}
	resp, err := l.sendCommandT(hostID, remoteCommand{Action: "mxl-heads", Domain: domain}, 3*time.Second)
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("host %s: %s", hostID, resp.Error)
	}
	return json.RawMessage(resp.Detail), nil
}

// SysinfoOnHost holt den Rechnerzustand eines Remote-Hosts (Host-Agent, Aktion sysinfo; Support, Kap. 72). Ein älterer
// Agent kennt die Aktion nicht und antwortet mit einem Fehler.
func (l *Launcher) SysinfoOnHost(hostID string) (jobwire.Sysinfo, error) {
	if l.nc == nil {
		return jobwire.Sysinfo{}, ErrRemoteUnavailable
	}
	resp, err := l.sendCommand(hostID, remoteCommand{Action: jobwire.ActionSysinfo})
	if err != nil {
		return jobwire.Sysinfo{}, err
	}
	if !resp.OK {
		return jobwire.Sysinfo{}, fmt.Errorf("host %s: %s", hostID, resp.Error)
	}
	var s jobwire.Sysinfo
	if err := json.Unmarshal([]byte(resp.Detail), &s); err != nil {
		return jobwire.Sysinfo{}, fmt.Errorf("host %s: unlesbare Antwort: %w", hostID, err)
	}
	return s, nil
}

// OptionsChanged meldet, ob sich die Optionswerte einer laufenden Instanz seit ihrem
// (Neu-)Start geändert haben (Neustart nötig). Instanzen ohne gespeicherten Stand (vor
// Kapitel 29 gestartet) gelten als „ohne Optionen gestartet“.
func (l *Launcher) OptionsChanged(nodeType, instanceID string) bool {
	l.mu.Lock()
	inst, known := l.instances[instanceID]
	l.mu.Unlock()
	if !known {
		return false
	}
	applied := inst.OptionsApplied
	typeVals, instVals := l.optionValues(nodeType, instanceID)
	return hashOptions(typeVals, instVals) != applied
}

// BinaryResolver liefert zu einem Binary-Namen (z. B. "omp-audio-mixer") den
// Pfad und die Versions-ID der als produktiv markierten Version, oder
// ("", "") wenn das Katalog-Binary gelten soll (Kapitel 28).
type BinaryResolver func(binaryName string) (path, versionID string)

// SetBinaryResolver aktiviert den Versionsspeicher für lokale Prozess-Starts.
// Gilt nur für neu gestartete Instanzen; laufende bleiben bei ihrem Binary.
func (l *Launcher) SetBinaryResolver(r BinaryResolver) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.binaryResolver = r
}

// ProductiveVersion: Versions-ID, die ein Neustart des Binaries `binaryName`
// jetzt bekäme ("" = installiertes Katalog-Binary).
func (l *Launcher) ProductiveVersion(binaryName string) string {
	l.mu.Lock()
	resolve := l.binaryResolver
	l.mu.Unlock()
	if resolve == nil {
		return ""
	}
	_, id := resolve(binaryName)
	return id
}

// applyProductiveBinary ersetzt bei gesetzter produktiver Version das Binary
// des Eintrags (Kopie des Command-Slices — der Katalog bleibt unverändert).
func (l *Launcher) applyProductiveBinary(entry CatalogEntry) (CatalogEntry, string) {
	l.mu.Lock()
	resolve := l.binaryResolver
	l.mu.Unlock()
	if resolve == nil || len(entry.Command) == 0 {
		return entry, ""
	}
	path, id := resolve(filepath.Base(entry.Command[0]))
	if path == "" {
		return entry, ""
	}
	cmd := append([]string(nil), entry.Command...)
	cmd[0] = path
	entry.Command = cmd
	return entry, id
}

// startPodmanLocal — Podman-Pendant zu startLocal (Kapitel 17 Teil 4):
// gleiche Instanz-ID-/Label-/Persistenz-/Supervise-Struktur, aber ein
// Container statt eines Subprozesses. Wird von startLocal aufgerufen,
// nachdem id/label bereits vergeben sind (gemeinsamer erster Teil).
// StateSync: ist für den Typ dieser Fremd-Instanz die Zustandssicherung über config/export und config/import eingeschaltet (Katalogfeld foreignState)?
func (l *Launcher) StateSync(in Instance) bool {
	if e, ok := l.findEntry(in.Type, in.Version); ok {
		return e.Foreign && e.ForeignState
	}
	return false
}

// webHostRe: die vom Host-Agent gemeldete Adresse landet in URLs und in der CSP der Shell, deshalb nur Name oder IP.
var webHostRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$`)

// applyRemoteWeb übernimmt Port und Adresse der Weboberfläche einer auf einem Host gestarteten Fremdfunktion.
func (l *Launcher) applyRemoteWeb(inst *Instance, resp remoteResponse) {
	e, ok := l.findEntry(inst.Type, inst.Version)
	if !ok || !e.Foreign {
		return
	}
	if resp.Port <= 0 || resp.Port > 65535 || !webHostRe.MatchString(resp.Address) {
		slog.Warn("launcher: host agent reported no usable web address for a third-party function (old agent?)", "id", inst.ID, "host_id", inst.HostID)
		inst.WebPort, inst.WebHost = 0, ""
		return
	}
	inst.WebPort, inst.WebHost = resp.Port, resp.Address
}

// WebTarget liefert "host:port" der Weboberfläche einer Fremdinstanz ("" = keine).
func (in Instance) WebTarget() string {
	if in.WebPort <= 0 {
		return ""
	}
	host := in.WebHost
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(in.WebPort))
}

// foreignWebPort: bei Fremdfunktionen ist der vorab gewählte Port der ihrer Weboberfläche ({{port}}).
func foreignWebPort(e CatalogEntry, port int) int {
	if e.Foreign {
		return port
	}
	return 0
}

func (l *Launcher) startPodmanLocal(nodeType string, entry CatalogEntry, id, label, launchSecret string, extraEnv map[string]string, optionsFrom string) (Instance, error) {
	containerID, hostPort, err := runPodmanEntry(entry, id, label, launchSecret, l.withOptions(nodeType, id, optionsFrom, extraEnv), l.registryURL, l.orchestratorURL, l.natsURL)
	if err != nil {
		return Instance{}, fmt.Errorf("launcher: start %s: %w", nodeType, err)
	}

	inst := Instance{WebPort: foreignWebPort(entry, hostPort), OptionsApplied: l.appliedFor(id), ID: id, Type: nodeType, Label: label, ContainerID: containerID, ExtraEnv: extraEnv, Version: entry.Version, LaunchSecret: launchSecret, Origin: l.orchestratorURL}

	l.mu.Lock()
	l.instances[id] = inst
	if err := l.persistInstanceLocked(id); err != nil {
		slog.Warn("launcher: failed to persist instance state", "error", err)
	}
	l.mu.Unlock()

	safego.Go("launcher.supervisePodman", func() { l.supervisePodman(id, nodeType, entry, label, extraEnv, containerID) })

	return inst, nil
}

// execEntry startet den Subprozess für einen Katalog-Eintrag unter einer
// gegebenen (bei einem Neustart: wiederverwendeten) Instanz-ID/-Label —
// gemeinsamer Kern von startLocal und supervise's Neustart-Zweig.
func (l *Launcher) execEntry(entry CatalogEntry, id, label, launchSecret string, extraEnv map[string]string) (*exec.Cmd, *tailBuffer, error) {
	argv := wrapRealtime(entry.Type, withCPUAffinity(entry.Realtime, extraEnv), entry.Command)
	env := buildEnv(entry.Env, extraEnv, id, label, launchSecret, l.registryURL, l.orchestratorURL, l.natsURL)
	// Abgeschottete MXL-Domain (Kap. 103, D7): der Node startet in einer Mount-Sandbox, die nur seine Domain(s) sieht. Ist sie
	// verlangt, aber nicht möglich, startet er nicht (kein stilles Weiterlaufen ohne Abschottung).
	argv, env, err := podmanrun.WrapSandbox(argv, env)
	if err != nil {
		return nil, nil, fmt.Errorf("MXL-Sandbox: %w", err)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env
	// Node-Ausgaben (Pipeline-Fehler etc.) an den Orchestrator-Log
	// weiterreichen statt sie im Subprozess verschwinden zu lassen —
	// kein eigenes Log-Aggregations-System für diesen Schritt. stderrTail
	// spiegelt zusätzlich die letzten Zeilen mit, als Kontext für eine
	// eventuelle Crash-Meldung, ohne den Log-Passthrough anzufassen.
	stderrTail := newTailBuffer(crashStderrLines)
	cmd.Stdout = os.Stdout
	if path, ok := regularFileOf(os.Stderr); ok {
		// Läuft der Orchestrator mit stderr in einer Datei (Normalfall: `>> orchestrator.log 2>&1`), bekommt der Node
		// diese Datei DIREKT als stderr statt einer Pipe. Mit Pipe starb jeder Node, den ein Orchestrator-Neustart
		// überlebte, beim nächsten Schreiben auf stderr (kein Leser mehr → EPIPE): Player A beim Laden, die
		// Automation sofort (Nutzerfund 2026-11-10). Die letzten Zeilen für die Crash-Meldung kommen dann aus der Datei.
		cmd.Stderr = os.Stderr
		stderrTail.fromFile(path)
	} else {
		cmd.Stderr = io.MultiWriter(os.Stderr, stderrTail)
	}

	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return cmd, stderrTail, nil
}

// supervise wartet auf das Prozessende einer lokalen Instanz und
// startet sie bei einem unerwarteten Ende automatisch neu, in derselben
// Instanz-ID (K7-Teil-1, docs/END-GOAL-FEATURES.md §7.3a) — solange die
// Crash-Loop-Bremse (maxCrashRestarts je crashRestartWindow) das
// zulässt. Läuft als eigene Goroutine je Instanz, endet entweder wenn
// Stop() die Instanz aus l.instances entfernt hat oder wenn die
// Crash-Loop-Bremse greift.
func (l *Launcher) supervise(id, nodeType string, entry CatalogEntry, label string, extraEnv map[string]string, cmd *exec.Cmd, stderrTail *tailBuffer) {
	l.superviseWait(id, nodeType, entry, label, extraEnv, cmd.Wait, stderrTail)
}

// superviseWait ist supervise mit austauschbarem ersten Warten: wait blockiert bis zum Ende des laufenden
// Prozesses. Für selbst gestartete Kindprozesse ist das cmd.Wait, für nach einem Orchestrator-Neustart
// wiedererkannte Prozesse (kein Kind mehr) ein PID-Poll (superviseAdopted). Nach dem ersten Neustart ist der
// Prozess in beiden Fällen ein Kind und es gilt wieder cmd.Wait.
func (l *Launcher) superviseWait(id, nodeType string, entry CatalogEntry, label string, extraEnv map[string]string, wait func() error, stderrTail *tailBuffer) {
	for {
		waitErr := wait()

		l.mu.Lock()
		current, stillTracked := l.instances[id]
		if !stillTracked {
			// Stop() hat die Instanz bereits entfernt — erwartetes Ende.
			l.mu.Unlock()
			return
		}
		msg := crashMessage(waitErr, stderrTail.String())
		shouldRestart, restartCount := l.recordRestartLocked(id)
		if !shouldRestart {
			current.Crashed = true
			current.CrashMessage = fmt.Sprintf(
				"%s (Crash-Loop erkannt: %d Neustarts in %s — Auto-Restart gestoppt)",
				msg, maxCrashRestarts.Load(), crashRestartWindow)
			current.RestartCount = restartCount
			l.instances[id] = current
			if err := l.persistInstanceLocked(id); err != nil {
				slog.Warn("launcher: failed to persist instance state", "error", err)
			}
			l.mu.Unlock()

			slog.Warn("launcher: crash loop detected, giving up auto-restart",
				"id", id, "type", nodeType, "restarts", restartCount)
			l.publishCrash(current)
			if l.failoverObserver != nil {
				l.failoverObserver.InstanceGaveUp(id)
			}
			return
		}
		l.mu.Unlock()

		slog.Warn("launcher: instance exited unexpectedly, restarting",
			"id", id, "type", nodeType, "error", waitErr, "attempt", restartCount)
		time.Sleep(l.restartDelay(id))

		l.mu.Lock()
		beforeRestart, stillTracked := l.instances[id]
		if !stillTracked {
			// Stop() während des Backoffs — nicht mehr neu starten.
			l.mu.Unlock()
			return
		}
		l.mu.Unlock()

		// LaunchSecret aus dem getrackten Zustand statt als eigener
		// Parameter (ARCHITECTURE.md §24.1) — dieselbe Instanz-ID
		// behält über einen Crash-Neustart hinweg auch dasselbe Secret,
		// kein neues Provisioning nötig.
		newCmd, newStderrTail, err := l.execEntry(entry, id, beforeRestart.Label, l.secretFor(id), l.withOptions(nodeType, id, "", extraEnv))
		if err != nil {
			l.mu.Lock()
			current, stillTracked := l.instances[id]
			if stillTracked {
				current.Crashed = true
				current.CrashMessage = fmt.Sprintf("Neustart fehlgeschlagen: %v", err)
				current.RestartCount = restartCount
				l.instances[id] = current
				if saveErr := l.persistInstanceLocked(id); saveErr != nil {
					slog.Warn("launcher: failed to persist instance state", "error", saveErr)
				}
			}
			l.mu.Unlock()
			if stillTracked {
				l.publishCrash(current)
				if l.failoverObserver != nil {
					l.failoverObserver.InstanceGaveUp(id)
				}
			}
			return
		}

		l.mu.Lock()
		current, stillTracked = l.instances[id]
		if !stillTracked {
			// Stop() lief exakt während des Neustarts — den frisch
			// gestarteten Ersatzprozess wieder beenden, nicht verwaisen
			// lassen.
			l.mu.Unlock()
			_ = newCmd.Process.Kill()
			return
		}
		current.PID = newCmd.Process.Pid
		current.Crashed = false
		current.CrashMessage = ""
		current.RestartCount = restartCount
		l.instances[id] = current
		if err := l.persistInstanceLocked(id); err != nil {
			slog.Warn("launcher: failed to persist instance state", "error", err)
		}
		l.mu.Unlock()

		l.publishRestarted(current)
		if l.restartObserver != nil {
			l.restartObserver.InstanceRestarted(id)
		}

		wait, stderrTail = newCmd.Wait, newStderrTail
	}
}

// adoptPollInterval: Takt, in dem eine wiedererkannte (nicht mehr als Kindprozess wartbare) Instanz auf ihr Ende
// geprüft wird. var statt const, damit Tests ihn verkürzen können.
var adoptPollInterval = time.Second

// errAdoptedExit beschreibt das Ende eines wiedererkannten Prozesses (Exit-Code und stderr sind nicht mehr greifbar).
var errAdoptedExit = errors.New("nach Orchestrator-Neustart wiedererkannter Prozess beendet")

// superviseAdopted überwacht eine nach einem Orchestrator-Neustart per PID/Container wiedererkannte lokale Instanz.
// Ohne dies bliebe ihr Absturz unbemerkt: kein instance.crashed, kein automatischer Neustart, kein Failover — der
// ursprüngliche supervise-Lauf endete mit dem alten Orchestrator-Prozess.
func (l *Launcher) superviseAdopted(inst Instance) {
	entry, err := l.resolveCatalogEntry(inst.Type, inst.Version)
	if err == nil && inst.ContainerID == "" {
		if entry.Runner != runnerProcess {
			err = ErrUnsupportedRunner
		} else {
			entry, _, err = l.applyBinary(entry, inst.NodeVersion)
		}
	}
	if inst.ContainerID != "" {
		if err != nil {
			slog.Warn("launcher: adopted container cannot be supervised, catalog entry missing", "id", inst.ID, "type", inst.Type, "error", err)
			return
		}
		l.supervisePodman(inst.ID, inst.Type, entry, inst.Label, inst.ExtraEnv, inst.ContainerID)
		return
	}
	pid := inst.PID
	wait := func() error {
		for processAlive(pid) {
			time.Sleep(adoptPollInterval)
			l.mu.Lock()
			cur, tracked := l.instances[inst.ID]
			l.mu.Unlock()
			if !tracked || cur.PID != pid {
				return nil // gestoppt oder bereits anderweitig ersetzt
			}
		}
		return errAdoptedExit
	}
	if err != nil {
		// Kein (passender) Katalogeintrag mehr: Neustart unmöglich, das Ende wird aber gemeldet.
		resolveErr := err
		_ = wait()
		l.mu.Lock()
		cur, tracked := l.instances[inst.ID]
		if tracked && cur.PID == pid {
			cur.Crashed = true
			cur.CrashMessage = fmt.Sprintf("%v (kein Neustart möglich: %v)", errAdoptedExit, resolveErr)
			l.instances[inst.ID] = cur
			if perr := l.persistInstanceLocked(inst.ID); perr != nil {
				slog.Warn("launcher: failed to persist instance state", "error", perr)
			}
		}
		l.mu.Unlock()
		if tracked && cur.PID == pid {
			l.publishCrash(cur)
			if l.failoverObserver != nil {
				l.failoverObserver.InstanceGaveUp(inst.ID)
			}
		}
		return
	}
	l.superviseWait(inst.ID, inst.Type, entry, inst.Label, inst.ExtraEnv, wait, newTailBuffer(crashStderrLines))
}

// supervisePodman — Podman-Pendant zu supervise() (Kapitel 17 Teil 4):
// identische Crash-Loop-Brems-/Neustart-/Buchführungslogik, aber
// `waitPodmanContainer`/`runPodmanEntry` statt `cmd.Wait()`/`execEntry`.
// Bewusst eine eigene, parallele Funktion statt einer gemeinsamen
// Abstraktion über beide Runner hinweg — die beiden Lebenszyklus-
// Modelle (Kind-Prozess-PID vs. Container-ID) unterscheiden sich genug
// (Exit-Code-Herkunft, Neustart-Mechanik), dass eine erzwungene
// gemeinsame Schnittstelle mehr Komplexität einführen würde, als sie
// spart — gleiches Duplikations-Prinzip wie an anderen Stellen dieses
// Projekts (z. B. host-agent/launcher, beide mit eigener, unabhängiger
// Ressourcen-Sample-Logik).
func (l *Launcher) supervisePodman(id, nodeType string, entry CatalogEntry, label string, extraEnv map[string]string, containerID string) {
	for {
		exitCode, waitErr := waitPodmanContainer(containerID)

		l.mu.Lock()
		current, stillTracked := l.instances[id]
		if !stillTracked {
			// Stop() hat die Instanz bereits entfernt — erwartetes Ende.
			l.mu.Unlock()
			return
		}
		msg := podmanCrashMessage(exitCode, waitErr)
		shouldRestart, restartCount := l.recordRestartLocked(id)
		if !shouldRestart {
			current.Crashed = true
			current.CrashMessage = fmt.Sprintf(
				"%s (Crash-Loop erkannt: %d Neustarts in %s — Auto-Restart gestoppt)",
				msg, maxCrashRestarts.Load(), crashRestartWindow)
			current.RestartCount = restartCount
			l.instances[id] = current
			if err := l.persistInstanceLocked(id); err != nil {
				slog.Warn("launcher: failed to persist instance state", "error", err)
			}
			l.mu.Unlock()

			slog.Warn("launcher: container crash loop detected, giving up auto-restart",
				"id", id, "type", nodeType, "restarts", restartCount)
			l.publishCrash(current)
			if l.failoverObserver != nil {
				l.failoverObserver.InstanceGaveUp(id)
			}
			return
		}
		l.mu.Unlock()

		slog.Warn("launcher: container exited unexpectedly, restarting",
			"id", id, "type", nodeType, "exitCode", exitCode, "attempt", restartCount)
		time.Sleep(l.restartDelay(id))

		l.mu.Lock()
		beforeRestart, stillTracked := l.instances[id]
		if !stillTracked {
			l.mu.Unlock()
			return
		}
		l.mu.Unlock()

		newContainerID, newPort, err := runPodmanEntry(entry, id, beforeRestart.Label, l.secretFor(id), l.withOptions(nodeType, id, "", extraEnv), l.registryURL, l.orchestratorURL, l.natsURL)
		if err != nil {
			l.mu.Lock()
			current, stillTracked := l.instances[id]
			if stillTracked {
				current.Crashed = true
				current.CrashMessage = fmt.Sprintf("Neustart fehlgeschlagen: %v", err)
				current.RestartCount = restartCount
				l.instances[id] = current
				if saveErr := l.persistInstanceLocked(id); saveErr != nil {
					slog.Warn("launcher: failed to persist instance state", "error", saveErr)
				}
			}
			l.mu.Unlock()
			if stillTracked {
				l.publishCrash(current)
				if l.failoverObserver != nil {
					l.failoverObserver.InstanceGaveUp(id)
				}
			}
			return
		}

		l.mu.Lock()
		current, stillTracked = l.instances[id]
		if !stillTracked {
			// Stop() lief exakt während des Neustarts — den frisch
			// gestarteten Ersatz-Container wieder beenden, nicht
			// verwaisen lassen.
			l.mu.Unlock()
			_ = stopPodmanContainer(newContainerID, stopGracePeriod)
			return
		}
		current.ContainerID = newContainerID
		current.WebPort = foreignWebPort(entry, newPort)
		current.Crashed = false
		current.CrashMessage = ""
		current.RestartCount = restartCount
		l.instances[id] = current
		if err := l.persistInstanceLocked(id); err != nil {
			slog.Warn("launcher: failed to persist instance state", "error", err)
		}
		l.mu.Unlock()

		l.publishRestarted(current)
		if l.restartObserver != nil {
			l.restartObserver.InstanceRestarted(id)
		}

		containerID = newContainerID
	}
}

// podmanCrashMessage baut dieselbe Art Kurzbeschreibung wie
// crashMessage (s. dort), hier aus einem Podman-Exit-Code statt einem
// Go-`*exec.ExitError`.
func podmanCrashMessage(exitCode int, waitErr error) string {
	if waitErr != nil {
		return fmt.Sprintf("Container-Überwachung fehlgeschlagen: %v", waitErr)
	}
	return fmt.Sprintf("Container beendet mit Exit-Code %d", exitCode)
}

// recordRestartLocked führt die Crash-Loop-Buchführung für id fort und
// meldet, ob noch ein automatischer Neustart erlaubt ist. Aufrufer muss
// l.mu bereits halten.
func (l *Launcher) recordRestartLocked(id string) (shouldRestart bool, totalRestarts int) {
	st, ok := l.restarts[id]
	now := time.Now()
	if !ok {
		st = &restartState{}
		l.restarts[id] = st
	}
	if now.Sub(st.lastCrash) > crashRestartWindow {
		st.countInWindow = 0
	}
	st.lastCrash = now
	st.countInWindow++
	st.total++
	l.totalRestarts.Add(1)
	if eo, ok := l.failoverObserver.(ExitObserver); ok {
		eo.InstanceExited(id)
	}
	if int64(st.countInWindow) > maxCrashRestarts.Load() {
		return false, st.total
	}
	return true, st.total
}

// StartReserver nimmt Remote-Starts als Last-Vormerkung entgegen (placement.Engine).
type StartReserver interface {
	Reserve(hostID, nodeType, instanceID string)
	Release(instanceID string)
}

// SetStartReserver verdrahtet die Vormerkung.
func (l *Launcher) SetStartReserver(r StartReserver) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.startReserver = r
}

// restartDelay: Wartezeit vor dem nächsten Neustart von id, doppelt so lang je Absturz in Folge.
func (l *Launcher) restartDelay(id string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := crashRestartBackoff
	if st, ok := l.restarts[id]; ok {
		for i := 1; i < st.countInWindow && d < crashRestartBackoffMax; i++ {
			d *= 2
		}
	}
	return max(min(d, crashRestartBackoffMax), crashRestartBackoff)
}

// startRemote schickt ein Start-Kommando an den Host-Agent von hostID
// (§18.5). Anders als startLocal prüft der Orchestrator hier **nicht**
// gegen seinen eigenen Katalog — er schickt nur den Typnamen, der
// Host-Agent löst ihn gegen seinen *eigenen* lokalen Katalog auf (die
// Sicherheitsgrenze "nur Katalog-Einträge" liegt für den Remote-Fall
// beim Agent, s. Paketkommentar). ErrUnknownType/ErrUnsupportedRunner
// werden deshalb hier nicht geprüft; ein unbekannter Typ auf dem
// Zielhost kommt als Fehler in der Kommando-Antwort zurück. extraEnv
// (S3) wird mitgeschickt — der Host-Agent prüft es gegen seine eigene
// Allowlist, s. `Start`-Doku.
func (l *Launcher) startRemote(nodeType, version, hostID, customLabel string, extraEnv map[string]string, optionsFrom string) (Instance, error) {
	return l.startRemotePre(nodeType, version, hostID, customLabel, extraEnv, optionsFrom, nil)
}

func (l *Launcher) startRemotePre(nodeType, version, hostID, customLabel string, extraEnv map[string]string, optionsFrom string, pre func(id string)) (Instance, error) {
	if l.nc == nil {
		return Instance{}, ErrRemoteUnavailable
	}
	traceID, extraEnv := popTraceID(nodeType, hostID, customLabel, extraEnv)
	// Kap. 85: ein importierter Container-Microservice läuft nur auf Hosts, auf denen er installiert ist.
	if _, static := findStatic(l.staticCatalog, nodeType); !static {
		if entry, ok := l.ImportedEntry(nodeType, version); ok {
			version = entry.Version
			l.mu.Lock()
			check := l.remoteTypeCheck
			l.mu.Unlock()
			if check != nil {
				if err := check(nodeType, entry.Version, hostID); err != nil {
					return Instance{}, err
				}
			}
		}
	}

	// Kap. 157: läuft die Instanz über den Agenten dieses Rechners, wird sie als lokal geführt.
	recorded, delegate := hostID, ""
	if agent, err := l.localAgentID(); err == nil && agent != "" && agent == hostID {
		recorded, delegate = "", hostID
	}
	id, err := newInstanceID()
	if err != nil {
		return Instance{}, fmt.Errorf("launcher: generate instance id: %w", err)
	}
	if pre != nil {
		pre(id)
	}
	l.mu.Lock()
	reserver := l.startReserver
	l.mu.Unlock()
	if reserver != nil {
		reserver.Reserve(recorded, nodeType, id)
	}
	// Bei jedem Fehler ist die Vormerkung hinfällig.
	started := false
	defer func() {
		if !started && reserver != nil {
			reserver.Release(id)
		}
	}()
	extraEnv = withStateKey(extraEnv, id, optionsFrom)
	extraEnv = l.withMxlHistory(extraEnv)
	label := customLabel
	if label == "" {
		label = fmt.Sprintf("%s (%s)", nodeType, id[:8])
	}
	// Live-Fund 2026-09-11 (Kapitel 6 Teil 7): dieselbe Secret-
	// Erzeugung wie startLocal (s. dortige Doku) — bis hierhin bekam
	// eine remote-host-gestartete Instanz gar kein Secret, jeder
	// Fernaufruf eines Control-Plane-Nodes (z. B.
	// omp-playout-automation) auf einem Host-Agent-Host schlug deshalb
	// mit "kein Service-Token verfügbar" fehl.
	launchSecret := l.secretFor(id)

	// Kap. 150: schon vor dem Kommando speichern. Fällt dieses Mitglied aus, während der Agent startet, kennt der
	// Nachfolger die Instanz trotzdem und kann sie beenden — sonst liefe sie unverwaltet weiter.
	l.mu.Lock()
	if l.remoteBusy == nil {
		l.remoteBusy = map[string]bool{}
	}
	l.remoteBusy[id] = true
	l.instances[id] = Instance{ID: id, Type: nodeType, Version: version, Label: label, HostID: recorded, Delegate: delegate, ExtraEnv: extraEnv, LaunchSecret: launchSecret}
	if err := l.persistInstanceLocked(id); err != nil {
		slog.Warn("launcher: failed to persist instance state", "error", err)
	}
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.remoteBusy, id)
		if started {
			return
		}
		delete(l.instances, id)
		delete(l.seenInStore, id)
		if l.store != nil {
			if err := l.store.Delete(id); err != nil {
				slog.Warn("launcher: failed to remove instance state", "id", id, "error", err)
			}
		}
	}()

	resp, err := l.sendCommand(hostID, remoteCommand{
		Action:       "start",
		TraceID:      traceID,
		Type:         nodeType,
		Version:      version,
		InstanceID:   id,
		Label:        label,
		ExtraEnv:     extraEnv,
		Options:      l.remoteOptions(nodeType, id, optionsFrom, extraEnv),
		LaunchSecret: launchSecret,
		NodeAPIToken: l.nodeTokenFor(recorded), NodePeerToken: l.peerToken,
		ServiceToken: l.serviceToken,
	})
	// Zeitüberschreitung heißt nicht „nicht gestartet“: der Agent kann noch arbeiten (Container laden, ausgelasteter
	// Host). Die Instanz bleibt geführt; meldet der Agent sie auch nach unconfirmedGrace nicht, startet
	// ReconcileRemote sie wie eine verlorene mit derselben ID neu. Sonst liefe sie unverwaltet weiter.
	unanswered := errors.Is(err, nats.ErrTimeout) || errors.Is(err, context.DeadlineExceeded)
	if err != nil && !unanswered {
		return Instance{}, fmt.Errorf("launcher: remote start on host %s: %w", hostID, err)
	}
	if unanswered {
		slog.Warn("launcher: no reply to remote start, keeping the instance as unconfirmed", "id", id, "host_id", hostID)
		l.mu.Lock()
		if l.unconfirmed == nil {
			l.unconfirmed = map[string]time.Time{}
		}
		l.unconfirmed[id] = time.Now()
		l.mu.Unlock()
	} else if !resp.OK {
		return Instance{}, fmt.Errorf("launcher: remote start on host %s failed: %s", hostID, resp.Error)
	}

	started = true
	inst := Instance{OptionsApplied: l.appliedFor(id), ID: id, Type: nodeType, Version: version, Label: label, PID: resp.PID, HostID: recorded, Delegate: delegate, ExtraEnv: extraEnv, LaunchSecret: launchSecret}
	if !unanswered {
		l.applyRemoteWeb(&inst, resp)
	}
	l.mu.Lock()
	l.instances[id] = inst
	if err := l.persistInstanceLocked(id); err != nil {
		slog.Warn("launcher: failed to persist instance state", "error", err)
	}
	l.mu.Unlock()

	return inst, nil
}

// remoteCommand/remoteResponse spiegeln host-agent/internal/commands'
// Request/Response-Wire-Format (JSON über NATS-Request/Reply) —
// bewusst hier dupliziert statt importiert: host-agent ist ein
// eigenständiges Go-Modul (analog nodes/mock), kein gemeinsames
// drittes Paket für ein derart schmales Format.
type remoteCommand struct {
	// Secrets: je Variable der verschlüsselte Inhalt ihrer Datei (secrets.go).
	Secrets map[string]string `json:"secrets,omitempty"`
	// Domain: MXL-Domainname für die Aktion "mxl-flows" (Kap. 103).
	Domain string `json:"domain,omitempty"`
	Action string `json:"action"`
	// TraceID: Kennung des auslösenden Vorgangs fürs Log des Host-Agents (ältere Agents ignorieren das Feld).
	TraceID string `json:"traceId,omitempty"`
	Type    string `json:"type,omitempty"`
	// Version: Version eines importierten Microservice (Kap. 85); leer = neueste auf dem Host.
	Version    string            `json:"version,omitempty"`
	InstanceID string            `json:"instanceId"`
	Label      string            `json:"label,omitempty"`
	ExtraEnv   map[string]string `json:"extraEnv,omitempty"`
	// LaunchSecret (ARCHITECTURE.md §24.1) — Live-Fund 2026-09-11 beim
	// Verifizieren von Kapitel 6 Teil 7: fehlte hier bisher komplett, s.
	// Instance.LaunchSecret-Doku ("Remote-Host-Agent-Pfad bekommt das
	// noch nicht mit"). host-agent/internal/commands.Request spiegelt
	// dieses Feld (dieselbe bewusste Wire-Format-Duplikation wie der
	// Rest von remoteCommand).
	LaunchSecret string `json:"launchSecret,omitempty"`
	// NodeAPIToken: s. Launcher.SetNodeAPIToken; der Host-Agent setzt es als OMP_NODE_API_TOKEN (Audit B1).
	NodeAPIToken string `json:"nodeApiToken,omitempty"`
	// NodePeerToken: s. Launcher.SetNodeTokenScope (OMP_NODE_PEER_TOKEN).
	NodePeerToken string `json:"nodePeerToken,omitempty"`
	// ServiceToken: s. Launcher.SetServiceToken; der Host-Agent setzt es als OMP_SERVICE_TOKEN (Kapitel 48).
	ServiceToken string `json:"serviceToken,omitempty"`
	// Options (Kapitel 29): Node-Optionen; der Host-Agent prüft sie gegen sein EIGENES Schema.
	Options map[string]string `json:"options,omitempty"`
	// Path/Kind: Action "check-path".
	Path string `json:"path,omitempty"`
	Kind string `json:"kind,omitempty"`
	// FileOp: Action "files" (Kapitel 86).
	FileOp *jobwire.FileOp `json:"fileOp,omitempty"`
}

type remoteResponse struct {
	OK    bool   `json:"ok"`
	PID   int    `json:"pid,omitempty"`
	Error string `json:"error,omitempty"`
	// Port/Address: Weboberfläche eines gestarteten Containers, s. applyRemoteWeb.
	Port    int    `json:"port,omitempty"`
	Address string `json:"address,omitempty"`
	// Detail: Zusatzinfo (z. B. ignorierte Optionen, Pfadprüfung als JSON).
	Detail string `json:"detail,omitempty"`
}

func (l *Launcher) sendCommand(hostID string, cmd remoteCommand) (remoteResponse, error) {
	return l.sendCommandT(hostID, cmd, remoteCommandTimeout)
}

func (l *Launcher) sendCommandT(hostID string, cmd remoteCommand, timeout time.Duration) (remoteResponse, error) {
	if cmd.Action == "start" {
		cmd.Secrets = l.sealedSecrets(hostID, cmd.InstanceID, cmd.ExtraEnv)
	}
	payload, err := json.Marshal(cmd)
	if err != nil {
		return remoteResponse{}, err
	}
	subject := fmt.Sprintf("omp.host.%s.cmd", hostID)
	data, err := l.nc.RequestBytes(subject, payload, timeout)
	if err != nil {
		return remoteResponse{}, err
	}
	var resp remoteResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return remoteResponse{}, fmt.Errorf("decode response: %w", err)
	}
	// Älterer Host-Agent (Versionsunterschied beim Update): kennt OMP_STATE_KEY nicht und lehnt das ganze
	// Kommando ab. Dann einmal ohne den Schlüssel wiederholen — die Instanz läuft (der Zustand des Nodes ist
	// dann an die Instanz-ID statt an den Schlüssel gebunden), statt dass jeder Remote-Start scheitert.
	if !resp.OK && cmd.ExtraEnv[StateKeyEnv] != "" && strings.Contains(resp.Error, `"`+StateKeyEnv+`" not allowed`) {
		slog.Warn("launcher: Host-Agent kennt OMP_STATE_KEY nicht (veraltet) — Start ohne Zustandsschlüssel", "host", hostID)
		stripped := make(map[string]string, len(cmd.ExtraEnv))
		for k, v := range cmd.ExtraEnv {
			if k != StateKeyEnv {
				stripped[k] = v
			}
		}
		cmd.ExtraEnv = stripped
		return l.sendCommand(hostID, cmd)
	}
	return resp, nil
}

// remoteExitEvent spiegelt host-agent/internal/commands.ExitEvent
// (bewusst dupliziert, s. remoteCommand-Kommentar oben).
type remoteExitEvent struct {
	InstanceID string `json:"instanceId"`
	ExitCode   int    `json:"exitCode"`
	StderrTail string `json:"stderrTail,omitempty"`
}

// HandleRemoteExit verarbeitet ein vom Host-Agent gemeldetes
// unerwartetes Prozessende (S3, docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md
// — omp.host.<hostId>.events, main.go verdrahtet dies an eine eigene
// NATS-Subscription). Remote-Pendant zu supervise()'s lokalem
// cmd.Wait()-Ende: gleiche Crash-Loop-Bremse (recordRestartLocked),
// gleiche instance.crashed/instance.restarted-Events, Neustart als
// Remote-Start-Kommando statt eines lokalen os/exec-Aufrufs. hostID
// kommt aus dem NATS-Subject, nicht aus dem Payload — der Host-Agent
// kann laut NATS-Subject-Konvention nur für sich selbst Events
// veröffentlichen, nie im Namen eines anderen Hosts (dieselbe
// Vertrauensgrenze wie bei omp.host.<hostId>.metrics).
func (l *Launcher) HandleRemoteExit(hostID string, payload []byte) {
	var ev remoteExitEvent
	if err := json.Unmarshal(payload, &ev); err != nil {
		slog.Warn("launcher: malformed remote exit event", "host_id", hostID, "error", err)
		return
	}
	if ev.InstanceID == "" {
		return
	}
	// Während Backoff und Start-Kommando fehlt die Instanz beim Agent zu Recht — ReconcileRemote zählt das nicht.
	l.setRemoteBusy(ev.InstanceID, true)
	defer l.setRemoteBusy(ev.InstanceID, false)

	l.mu.Lock()
	current, tracked := l.instances[ev.InstanceID]
	l.mu.Unlock()
	if !tracked {
		// Im Cluster kann ein anderes Mitglied die Instanz gestartet haben (geteilte Tabelle).
		current, tracked = l.adoptRemoteFromStore(ev.InstanceID)
	}
	if !tracked || current.ExecHost() != hostID || current.StopPending {
		// Unbekannte/fremde Instanz — z. B. ein bereits per Stop()
		// entfernter Eintrag, dessen Exit-Event nach der lokalen
		// Buchführung ankam (Race zwischen Stop() und Prozessende,
		// gleiche Race-Klasse wie beim lokalen supervise(), s. dortige
		// "noch in l.instances getrackt?"-Prüfung).
		return
	}

	msg := ev.StderrTail
	if msg == "" {
		msg = "Prozess unerwartet beendet"
	}
	if ev.ExitCode != 0 {
		msg = fmt.Sprintf("exit code %d: %s", ev.ExitCode, msg)
	}

	l.mu.Lock()
	shouldRestart, restartCount := l.recordRestartLocked(ev.InstanceID)
	if !shouldRestart {
		current.Crashed = true
		current.CrashMessage = fmt.Sprintf(
			"%s (Crash-Loop erkannt: %d Neustarts in %s — Auto-Restart gestoppt)",
			msg, maxCrashRestarts.Load(), crashRestartWindow)
		current.RestartCount = restartCount
		l.instances[ev.InstanceID] = current
		if err := l.persistInstanceLocked(ev.InstanceID); err != nil {
			slog.Warn("launcher: failed to persist instance state", "error", err)
		}
		l.mu.Unlock()

		slog.Warn("launcher: remote crash loop detected, giving up auto-restart",
			"id", ev.InstanceID, "host_id", hostID, "restarts", restartCount)
		l.publishCrash(current)
		if l.failoverObserver != nil {
			l.failoverObserver.InstanceGaveUp(ev.InstanceID)
		}
		return
	}
	l.mu.Unlock()

	slog.Warn("launcher: remote instance exited unexpectedly, restarting",
		"id", ev.InstanceID, "host_id", hostID, "exit_code", ev.ExitCode, "attempt", restartCount)
	time.Sleep(l.restartDelay(ev.InstanceID))

	l.mu.Lock()
	current, tracked = l.instances[ev.InstanceID]
	l.mu.Unlock()
	if !tracked || current.StopPending {
		// Stop() während des Backoffs — nicht mehr neu starten.
		return
	}

	resp, err := l.sendCommand(hostID, remoteCommand{
		Action:     "start",
		Type:       current.Type,
		Version:    current.Version,
		InstanceID: ev.InstanceID,
		Label:      current.Label,
		ExtraEnv:   current.ExtraEnv,
		Options:    l.remoteOptions(current.Type, ev.InstanceID, "", current.ExtraEnv),
		// Dieselbe Instanz-ID behält über einen Crash-Neustart hinweg
		// auch dasselbe Secret (Live-Fund 2026-09-11, gleiches Prinzip
		// wie beim lokalen Restart-Pfad, s. execEntry-Aufrufstelle
		// oben im Datei/"LaunchSecret aus dem getrackten Zustand"-Doku).
		LaunchSecret: l.secretFor(ev.InstanceID),
		NodeAPIToken: l.nodeTokenFor(hostID), NodePeerToken: l.peerToken,
		ServiceToken: l.serviceToken,
	})
	if err != nil {
		// Keine Antwort heißt nicht „nicht gestartet“, und ein Netzaussetzer ist kein Grund aufzugeben (Review
		// 2026-12-23 F7): die Instanz bleibt unbestätigt. Meldet der Agent sie, wird sie neu verkabelt; fehlt sie nach
		// unconfirmedGrace, stößt ReconcileRemote den nächsten Versuch an (mit Crash-Loop-Bremse).
		slog.Warn("launcher: no reply to remote restart, keeping the instance as unconfirmed", "id", ev.InstanceID, "host_id", hostID, "error", err)
		l.mu.Lock()
		if l.unconfirmed == nil {
			l.unconfirmed = map[string]time.Time{}
		}
		l.unconfirmed[ev.InstanceID] = time.Now()
		if l.rewireWhenSeen == nil {
			l.rewireWhenSeen = map[string]bool{}
		}
		l.rewireWhenSeen[ev.InstanceID] = true
		l.mu.Unlock()
		return
	}
	if !resp.OK {
		errMsg := resp.Error
		l.mu.Lock()
		current, tracked = l.instances[ev.InstanceID]
		if tracked {
			current.Crashed = true
			current.CrashMessage = fmt.Sprintf("Neustart fehlgeschlagen: %s", errMsg)
			current.RestartCount = restartCount
			l.instances[ev.InstanceID] = current
			if saveErr := l.persistInstanceLocked(ev.InstanceID); saveErr != nil {
				slog.Warn("launcher: failed to persist instance state", "error", saveErr)
			}
		}
		l.mu.Unlock()
		if tracked {
			l.publishCrash(current)
			if l.failoverObserver != nil {
				l.failoverObserver.InstanceGaveUp(ev.InstanceID)
			}
		}
		return
	}

	web := current
	l.applyRemoteWeb(&web, resp) // nimmt selbst l.mu (findEntry), deshalb vor der Sperre
	l.mu.Lock()
	current, tracked = l.instances[ev.InstanceID]
	if !tracked || current.StopPending {
		// Stop() lief exakt während des Neustart-Kommandos — den frisch
		// gestarteten Ersatzprozess wieder stoppen, nicht verwaisen
		// lassen (gleiches Prinzip wie supervise()'s "newCmd.Process.Kill()").
		l.mu.Unlock()
		_, _ = l.sendCommand(hostID, remoteCommand{Action: "stop", InstanceID: ev.InstanceID})
		return
	}
	current.PID = resp.PID
	current.WebHost, current.WebPort = web.WebHost, web.WebPort
	current.Crashed = false
	current.CrashMessage = ""
	current.RestartCount = restartCount
	l.instances[ev.InstanceID] = current
	if err := l.persistInstanceLocked(ev.InstanceID); err != nil {
		slog.Warn("launcher: failed to persist instance state", "error", err)
	}
	l.mu.Unlock()

	l.publishRestarted(current)
	if l.restartObserver != nil {
		l.restartObserver.InstanceRestarted(ev.InstanceID)
	}
}

// publishCrash meldet ein "instance.crashed"-SSE-Event, falls ein
// EventPublisher konfiguriert ist (main.go verdrahtet den sse.Hub, Tests
// lassen es i. d. R. nil).
func (l *Launcher) publishCrash(inst Instance) {
	if l.events == nil {
		return
	}
	data, err := json.Marshal(inst)
	if err != nil {
		return
	}
	l.events.Broadcast(sse.Event{Type: "instance.crashed", Data: data})
}

// publishRestarted meldet einen erfolgreichen automatischen Neustart
// (K7-Teil-1) — eigener Event-Typ statt einer Variante von
// "instance.crashed", damit die UI zwischen "hängt tot in crashed" und
// "hat sich selbst erholt" unterscheiden kann, statt beides gleich rot
// darzustellen.
func (l *Launcher) publishRestarted(inst Instance) {
	if l.events == nil {
		return
	}
	data, err := json.Marshal(inst)
	if err != nil {
		return
	}
	l.events.Broadcast(sse.Event{Type: "instance.restarted", Data: data})
}

// crashMessage baut die für Toast/Kachel-Tooltip angezeigte Meldung aus
// dem Wait()-Fehler (nil bei exit 0, z. B. ein Node, der sich selbst ohne
// Fehler beendet) und dem stderr-Tail des Subprozesses.
func crashMessage(waitErr error, stderrTail string) string {
	msg := "Prozess unerwartet beendet"
	if waitErr != nil {
		msg = waitErr.Error()
	}
	if stderrTail != "" {
		msg += ": " + stderrTail
	}
	return msg
}

// Stop trennt id — SIGTERM, Wartezeit stopGracePeriod, dann SIGKILL,
// falls der Prozess danach noch lebt (UMSETZUNG.md C8). id wird sofort
// aus dem persistierten Stand entfernt, unabhängig davon, wie lange das
// eigentliche Beenden dauert.
// Stop trennt id — lokal per SIGTERM/Wartezeit/SIGKILL (UMSETZUNG.md
// C8) oder, für eine mit HostID gestartete Instanz, per Stop-Kommando
// an den zuständigen Host-Agent (§18.5, UMSETZUNG.md D6 Teil 2). id
// wird in beiden Fällen sofort aus dem persistierten Stand entfernt,
// unabhängig davon, wie lange das eigentliche Beenden dauert.
func (l *Launcher) Stop(id string) error {
	l.mu.Lock()
	inst, ok := l.instances[id]
	l.mu.Unlock()
	if !ok {
		// Im Cluster kann ein anderes Mitglied die Instanz gestartet haben (geteilte Tabelle).
		inst, ok = l.adoptRemoteFromStore(id)
	}
	if !ok {
		return ErrUnknownInstance
	}

	if inst.ExecHost() == "" {
		l.forget(id)
		return l.stopLocal(inst)
	}

	// Entfernte Instanz: erst als "wird gestoppt" markieren (ab jetzt startet sie niemand mehr neu), dann den Agent
	// fragen. Vergessen wird sie erst, wenn der Agent den Stop bestätigt hat.
	l.mu.Lock()
	if cur, still := l.instances[id]; still {
		cur.StopPending = true
		l.instances[id] = cur
		delete(l.restarts, id)
		delete(l.remoteMissing, id)
	}
	l.mu.Unlock()
	l.setRemoteBusy(id, true) // der Tabellen-Abgleich darf die Markierung nicht mit dem gespeicherten Stand überschreiben
	defer l.setRemoteBusy(id, false)

	err := l.stopRemote(inst)
	if err == nil {
		l.forget(id)
		return nil
	}
	l.mu.Lock()
	if _, still := l.instances[id]; still {
		if perr := l.persistInstanceLocked(id); perr != nil {
			slog.Warn("launcher: failed to persist instance state", "error", perr)
		}
	}
	l.mu.Unlock()
	slog.Warn("launcher: remote stop failed, keeping the instance as stop-pending", "id", id, "host_id", inst.ExecHost(), "error", err)
	return fmt.Errorf("%w: %v", ErrStopDeferred, err)
}

// forget entfernt id aus Buchführung und Speicher.
func (l *Launcher) forget(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.instances, id)
	// Crash-Loop-Buchführung endet mit der Instanz — ein bewusst
	// gestoppter, später erneut gestarteter Node (neue Instanz-ID)
	// fängt bei der Bremse wieder bei null an.
	delete(l.restarts, id)
	delete(l.remoteMissing, id)
	if err := l.store.Delete(id); err != nil {
		slog.Warn("launcher: failed to persist instance state", "error", err)
	}
}

// Discard entfernt den Eintrag einer entfernten Instanz mit vorgemerktem Stop, ohne auf die Bestätigung ihres Hosts zu
// warten (Bedienerentscheidung für dauerhaft weggefallene Hosts). Läuft sie dort doch noch, führt der Orchestrator sie
// danach nicht mehr und stoppt sie auch nicht nach. Andere Instanzen: ErrNotStopPending.
func (l *Launcher) Discard(id string) error {
	inst, ok := l.Get(id)
	if !ok {
		inst, ok = l.adoptRemoteFromStore(id)
	}
	if !ok {
		return ErrUnknownInstance
	}
	if inst.ExecHost() == "" || !inst.StopPending {
		return ErrNotStopPending
	}
	slog.Warn("launcher: stop-pending instance discarded without confirmation from its host", "id", id, "host_id", inst.ExecHost(), "type", inst.Type, "label", inst.Label)
	l.forget(id)
	return nil
}

// RetryPendingStops holt vorgemerkte Stops (Instance.StopPending) für hostID nach. Aufruf, sobald der Host wieder
// Telemetrie sendet (main.go, nur Leader). Der Stop ist beim Agent idempotent: läuft die Instanz nach einem
// Host-Neustart ohnehin nicht mehr, bestätigt er trotzdem. Liefert die IDs, für die ein Versuch gestartet wurde.
func (l *Launcher) RetryPendingStops(hostID string) []string {
	if hostID == "" || l.nc == nil {
		return nil
	}
	var pending []Instance
	l.mu.Lock()
	for id, inst := range l.instances {
		if inst.ExecHost() == hostID && inst.StopPending && !l.remoteBusy[id] {
			if l.remoteBusy == nil {
				l.remoteBusy = map[string]bool{}
			}
			l.remoteBusy[id] = true
			pending = append(pending, inst)
		}
	}
	l.mu.Unlock()
	ids := make([]string, 0, len(pending))
	for _, inst := range pending {
		inst := inst
		ids = append(ids, inst.ID)
		safego.Go("launcher.retryPendingStop", func() {
			defer l.setRemoteBusy(inst.ID, false)
			if err := l.stopRemote(inst); err != nil {
				return // nächster Versuch mit der nächsten Meldung des Hosts
			}
			l.forget(inst.ID)
			slog.Info("launcher: deferred stop completed", "id", inst.ID, "host_id", inst.ExecHost())
		})
	}
	return ids
}

// adoptRemoteFromStore lädt eine hier unbekannte, aber in der geteilten Tabelle stehende ENTFERNTE Instanz in die
// eigene Buchführung (Cluster: ein anderes Mitglied hat sie gestartet). Lokale Instanzen eines anderen Mitglieds
// werden nicht übernommen — ihr Prozess liegt auf dessen Rechner.
func (l *Launcher) adoptRemoteFromStore(id string) (Instance, bool) {
	saved, err := l.store.List()
	if err != nil {
		return Instance{}, false
	}
	for _, inst := range saved {
		if inst.ID != id || inst.ExecHost() == "" {
			continue
		}
		l.mu.Lock()
		if cur, ok := l.instances[id]; ok {
			inst = cur
		} else {
			l.instances[id] = inst
		}
		if l.seenInStore == nil {
			l.seenInStore = map[string]bool{}
		}
		l.seenInStore[id] = true
		l.mu.Unlock()
		return inst, true
	}
	return Instance{}, false
}

// SyncRemoteFromStore gleicht die Buchführung ENTFERNTER Instanzen mit der im Cluster geteilten Tabelle ab: Zeilen,
// die ein anderes Mitglied angelegt hat, werden übernommen; hier geführte Instanzen, deren Zeile ein anderes Mitglied
// gelöscht hat (gestoppt), verschwinden. Der Launcher-Zustand lag vorher nur im Speicher des Mitglieds, das die
// Instanz gestartet hatte — nach einem Führungswechsel verwarf der neue Leader deren Exit-Ereignisse, und Stop über
// ein anderes Mitglied meldete "unbekannte Instanz". Instanzen in Arbeit (Start/Stop/Wiederherstellung) und noch
// zur Wiederherstellung vorgemerkte bleiben unberührt. Lokale Instanzen sind nicht betroffen.
func (l *Launcher) SyncRemoteFromStore() {
	// Außerhalb der Sperre lesen (eine hängende Datenbank darf Instanzliste, Start und Stop nicht aufhalten) und nur
	// anwenden, wenn dieses Mitglied seither nichts geschrieben hat: sonst wäre der Stand beim Vergleich überholt
	// (frisch gestartete Instanz "fehlt"). Dann kommt der nächste Lauf dran.
	before := l.storeWrites()
	saved, err := l.store.List()
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if c, ok := l.store.(*countingStore); ok && c.writes.Load() != before {
		return
	}
	byID := make(map[string]Instance, len(saved))
	for _, inst := range saved {
		byID[inst.ID] = inst
	}
	if l.seenInStore == nil {
		l.seenInStore = map[string]bool{}
	}
	pending := make(map[string]bool, len(l.pendingRestore))
	for _, inst := range l.pendingRestore {
		pending[inst.ID] = true
	}
	for id, inst := range byID {
		if inst.ExecHost() == "" || pending[id] || l.remoteBusy[id] {
			continue
		}
		l.seenInStore[id] = true
		cur, ok := l.instances[id]
		if !ok {
			l.instances[id] = inst
			continue
		}
		// Von einem anderen Mitglied geänderter Stand (Neustart, Absturz, Stop-Vormerkung) gewinnt, solange hier
		// nichts in Arbeit ist: geschrieben wird immer von dem Mitglied, das gerade handelt.
		if cur.PID != inst.PID || cur.Crashed != inst.Crashed || cur.StopPending != inst.StopPending || cur.RestartCount != inst.RestartCount || cur.Label != inst.Label {
			l.instances[id] = inst
		}
	}
	for id, inst := range l.instances {
		if inst.ExecHost() == "" || l.remoteBusy[id] {
			continue
		}
		if _, ok := byID[id]; ok {
			continue
		}
		if !l.seenInStore[id] {
			// Nie in der Tabelle gesehen: das Speichern beim Start ist gescheitert (Datenbank kurz weg). Die Instanz
			// läuft — nachtragen statt vergessen.
			if err := l.persistInstanceLocked(id); err != nil {
				slog.Warn("launcher: failed to persist instance state", "error", err)
			}
			continue
		}
		delete(l.instances, id)
		delete(l.restarts, id)
		delete(l.remoteMissing, id)
		delete(l.seenInStore, id)
	}
	for id := range l.seenInStore {
		if _, ok := byID[id]; !ok {
			delete(l.seenInStore, id)
		}
	}
}

func (l *Launcher) stopLocal(inst Instance) error {
	if inst.ContainerID != "" {
		// `podman stop --time` erledigt SIGTERM/Wartezeit/SIGKILL bereits
		// selbst (s. podman.go-Doku) — kein eigenes Poll-Intervall wie
		// beim Prozess-Zweig unten nötig.
		return stopPodmanContainer(inst.ContainerID, stopGracePeriod)
	}

	process, err := os.FindProcess(inst.PID)
	if err != nil {
		return nil // Prozess existiert nicht mehr
	}
	if err := process.Signal(syscall.SIGTERM); err != nil {
		return nil // wahrscheinlich schon beendet
	}

	deadline := time.Now().Add(stopGracePeriod)
	for time.Now().Before(deadline) {
		if !processAlive(inst.PID) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	if processAlive(inst.PID) {
		_ = process.Kill()
		// SIGKILL wirkt asynchron: kurz warten, bis der Prozess wirklich weg
		// ist (die supervise()-Goroutine reapt ihn), damit Stop() mit
		// "Prozess beendet" zurückkehrt statt mit "Kill gesendet".
		killDeadline := time.Now().Add(2 * time.Second)
		for processAlive(inst.PID) && time.Now().Before(killDeadline) {
			time.Sleep(10 * time.Millisecond)
		}
	}
	return nil
}

func (l *Launcher) stopRemote(inst Instance) error {
	if l.nc == nil {
		return ErrRemoteUnavailable
	}
	resp, err := l.sendCommandT(inst.ExecHost(), remoteCommand{Action: "stop", InstanceID: inst.ID}, remoteStopTimeout)
	if err != nil {
		return fmt.Errorf("launcher: remote stop on host %s: %w", inst.ExecHost(), err)
	}
	if !resp.OK {
		return fmt.Errorf("launcher: remote stop on host %s failed: %s", inst.ExecHost(), resp.Error)
	}
	return nil
}

// findEntry ist eine exakte (Type, Version)-Suche — statische Einträge
// haben immer Version=="" (kein Match, wenn version davon abweicht).
// Für die im Normalfall gewünschte, mehrdeutigkeitstolerante Suche s.
// resolveCatalogEntry.
func (l *Launcher) findEntry(nodeType, version string) (CatalogEntry, bool) {
	if version == "" {
		if e, ok := findStatic(l.staticCatalog, nodeType); ok {
			return e, true
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.importedCatalog[catalogKey(nodeType, version)]
	return e, ok
}

func (l *Launcher) loadState() {
	saved, err := l.store.List()
	if err != nil {
		slog.Warn("launcher: failed to read persisted instance state", "error", err)
		return
	}
	l.seenInStore = map[string]bool{}
	for _, inst := range saved {
		l.seenInStore[inst.ID] = true
		// Vorgemerkter Stop einer entfernten Instanz: weiter führen (RetryPendingStops), nie wiederherstellen.
		if inst.ExecHost() != "" && inst.StopPending {
			l.instances[inst.ID] = inst
			continue
		}
		// Abgestürzte entfernte Instanz: ihr Prozess ist hier nie sichtbar. Sie bleibt (rot) geführt, statt dass ein
		// Neustart des Orchestrators sie aus der gemeinsamen Tabelle löscht.
		if inst.ExecHost() != "" && inst.Crashed {
			l.instances[inst.ID] = inst
			continue
		}
		// Kapitel 17 Teil 4: ContainerID gesetzt heißt Podman-Instanz,
		// podmanContainerRunning statt processAlive prüfen — gleiche
		// Nachsicht/Wiedererkennungslogik wie beim Prozess-Runner, nur
		// mit `podman inspect` statt Signal 0.
		alive := processAlive(inst.PID)
		if inst.ContainerID != "" {
			alive = podmanContainerRunning(inst.ContainerID)
		}
		if alive {
			l.instances[inst.ID] = inst
			if inst.ExecHost() == "" && !inst.Crashed {
				l.adoptedAtLoad = append(l.adoptedAtLoad, inst.ID)
			}
			continue
		}
		// Nicht mehr laufend (Reboot/Absturz des Orchestrators): eine nicht abgestürzte Prozess-
		// Instanz bleibt für die Wiederherstellung vorgemerkt (RestoreLocal/RestoreRemote), alles
		// andere (abgestürzt, Podman) wird wie bisher verworfen.
		if !inst.Crashed && inst.ContainerID == "" {
			l.pendingRestore = append(l.pendingRestore, inst)
			continue
		}
		// Lokale Zeile mit Herkunft: sie kann einem Cluster-Partner auf einem anderen Rechner gehören, dessen
		// Prozess/Container hier gar nicht sichtbar ist. Erst RestoreLocal kennt die eigene Adresse und entscheidet.
		if inst.ExecHost() == "" && inst.Origin != "" {
			l.deadAtLoad = append(l.deadAtLoad, inst)
			continue
		}
		if err := l.store.Delete(inst.ID); err != nil {
			slog.Warn("launcher: failed to drop dead instance from persisted state", "id", inst.ID, "error", err)
		}
	}
}

// persistInstanceLocked schreibt den aktuellen Stand von id (S4: in die
// `instances`-Tabelle statt der früheren instances.json-Komplettdatei —
// ein gezieltes Upsert der einen geänderten Instanz statt eines
// Voll-Dumps aller Instanzen bei jeder Änderung). Aufrufer muss l.mu
// bereits halten und id muss in l.instances existieren.
func (l *Launcher) persistInstanceLocked(id string) error {
	err := l.store.Put(l.instances[id])
	if err == nil {
		if l.seenInStore == nil {
			l.seenInStore = map[string]bool{}
		}
		l.seenInStore[id] = true
	}
	return err
}

// processAlive prüft per Signal 0 (Standard-Unix-Idiom, sendet kein
// echtes Signal), ob pid einem noch laufenden, für uns sichtbaren
// Prozess gehört. Bekannte Einschränkung: PID-Wiederverwendung durch das
// OS kann nach längerer Zeit fälschlich "lebt noch" ergeben — laut
// UMSETZUNG.md C8 akzeptierter Trade-off des einfachen PID-Checks.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return process.Signal(syscall.Signal(0)) == nil
}

// buildEnv baut die Subprozess-Umgebung: gefilterte geerbte Umgebung (envfilter.go) + Katalog-
// eigene env{} + die fünf vom Launcher vorgegebenen Variablen, die immer
// gewinnen (Korrektheitsgarantie: eine Instanz läuft unter der vom
// Launcher vergebenen ID und sucht sich selbst einen freien Port,
// UMSETZUNG.md C8) — als Map gemergt statt als Slice mit möglichen
// Duplikaten, weil doppelte Keys in envp technisch nicht sauber
// spezifiziert sind.
func buildEnv(entryEnv, extraEnv map[string]string, instanceID, label, launchSecret, registryURL, orchestratorURL, natsURL string) []string {
	// Freigabeliste statt voller Vererbung (envfilter.go, HAERTUNG-PLAN M1).
	merged := envInherited(os.Environ())
	for k, v := range entryEnv {
		merged[k] = v
	}
	// extraEnv (z. B. Workflow-Settings wie die Auflösung, s. Start-Doku)
	// überschreibt den Katalog-eigenen env-Block, aber nicht die sieben
	// folgenden Launcher-eigenen Variablen.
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
	// OMP_ORCHESTRATOR_URL/OMP_LAUNCH_SECRET (ARCHITECTURE.md §24.1,
	// UMSETZUNG.md C16) — Control-Plane-Nodes (z. B.
	// omp-playout-automation) nutzen sie, um sich ein Workflow-gescoptes
	// Service-Token zu holen (POST /api/v1/instances/<id>/service-token)
	// statt Ziel-Nodes direkt anzusprechen. Leer für Katalog-Einträge,
	// die das nicht brauchen (Medien-Pipeline-Nodes) — harmlos, kein
	// Node liest eine ungenutzte Env-Variable.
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

// tailBuffer ist ein io.Writer, der nebenläufig sicher die letzten
// maxLines geschriebenen Zeilen vorhält — Grundlage für crashMessage().
// Kein bufio.Scanner (der bräuchte einen io.Reader auf der Gegenseite);
// stattdessen zeilenweises Zerlegen der geschriebenen Bytes selbst, weil
// cmd.Stderr nur einen io.Writer erwartet.
type tailBuffer struct {
	mu       sync.Mutex
	maxLines int
	lines    []string
	partial  strings.Builder
	// Dateimodus (s. execEntry): Zeilen stammen aus dem Ende der gemeinsamen Log-Datei, ab Startoffset.
	path   string
	offset int64
}

// regularFileOf liefert den Pfad, wenn f eine normale Datei ist (kein Terminal, keine Pipe).
func regularFileOf(f *os.File) (string, bool) {
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", false
	}
	path, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(int(f.Fd())))
	if err != nil || path == "" || strings.HasSuffix(path, " (deleted)") {
		return "", false
	}
	return path, true
}

// fromFile schaltet in den Dateimodus: String() liest die letzten Zeilen ab dem aktuellen Dateiende.
func (b *tailBuffer) fromFile(path string) {
	b.path = path
	if st, err := os.Stat(path); err == nil {
		b.offset = st.Size()
	}
}

func (b *tailBuffer) fileTail() string {
	f, err := os.Open(b.path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() <= b.offset {
		return ""
	}
	start := st.Size() - 16*1024
	if start < b.offset {
		start = b.offset
	}
	buf := make([]byte, st.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(buf)), "\n")
	if len(lines) > b.maxLines {
		lines = lines[len(lines)-b.maxLines:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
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

// String liefert die zuletzt gepufferten Zeilen (inklusive einer noch
// nicht mit '\n' abgeschlossenen letzten Zeile), Newline-getrennt.
func (b *tailBuffer) String() string {
	if b.path != "" {
		return b.fileTail()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	lines := b.lines
	if b.partial.Len() > 0 {
		lines = append(append([]string{}, lines...), b.partial.String())
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// StateKeyEnv ist der Schlüssel, unter dem ein Node eigenen dauerhaften Zustand (z. B. die
// Einladungen des Handy-Gateways) ablegt. Anders als die Instanz-ID überlebt er einen manuellen
// Neustart (Stop + Start mit neuer ID): er steht im gespeicherten ExtraEnv der Instanz, und
// Neustart und Migration geben dieses ExtraEnv an die neue Instanz weiter.
const StateKeyEnv = "OMP_STATE_KEY"

// withMxlHistory setzt den aktuellen Puffer je MXL-Fluss (podmanrun.HistoryKey); der Startort schreibt ihn als
// Domänenoption. Ein gespeicherter älterer Wert wird ersetzt. Die übergebene Map wird nicht verändert.
func (l *Launcher) withMxlHistory(extraEnv map[string]string) map[string]string {
	if l.MxlHistoryMs == nil {
		return extraEnv
	}
	ms := l.MxlHistoryMs()
	if ms <= 0 {
		return extraEnv
	}
	out := make(map[string]string, len(extraEnv)+1)
	for k, v := range extraEnv {
		out[k] = v
	}
	out[podmanrun.HistoryKey] = strconv.Itoa(ms)
	return out
}

// withStateKey liefert extraEnv mit gesetztem [StateKeyEnv]. Ein geerbter Wert bleibt. Fehlt er
// (Erststart, oder Instanz aus der Zeit vor dem Schlüssel), gilt die ID der Vorgängerinstanz
// (`optionsFrom`, deren Node den Zustand unter seiner Instanz-ID abgelegt hat), sonst die neue ID.
// Die übergebene Map wird nicht verändert.
func withStateKey(extraEnv map[string]string, id, optionsFrom string) map[string]string {
	if extraEnv[StateKeyEnv] != "" {
		return extraEnv
	}
	key := id
	if optionsFrom != "" {
		key = optionsFrom
	}
	out := make(map[string]string, len(extraEnv)+1)
	for k, v := range extraEnv {
		out[k] = v
	}
	out[StateKeyEnv] = key
	return out
}

// newInstanceID erzeugt eine zufällige ID (gleiches Muster wie
// snapshots.newID — 16 Zufallsbytes hex-codiert, kein UUID-Format nötig,
// da der Wert nur als OMP_INSTANCE_ID/IS-04-Tag-Wert verwendet wird,
// keine eigene IS-04-Resource-ID ist).
func newInstanceID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// RestoreLocal startet die vor einem Neustart/Reboot laufenden lokalen Prozess-Instanzen unter
// ihrer alten ID wieder (gleiche NMOS-IDs, Label, Optionen, Binärversion). Nur Instanzen, die
// dieser Orchestrator selbst gestartet hat (Origin) — im Cluster gehören die übrigen dem Partner.
// Aufruf einmal nach SetOrchestratorURL. Instanzen anderer Herkunft und entfernte Instanzen
// bleiben vorgemerkt (RestoreRemote).
func (l *Launcher) RestoreLocal() {
	l.mu.Lock()
	pending := l.pendingRestore
	l.pendingRestore = nil
	l.mu.Unlock()

	var rest []Instance
	for _, inst := range pending {
		if inst.ExecHost() != "" {
			rest = append(rest, inst)
			continue
		}
		if inst.Origin != "" && inst.Origin != l.orchestratorURL {
			continue // gehört dem anderen Orchestrator, dessen Zeile bleibt unberührt
		}
		if err := l.respawnLocal(inst); err != nil {
			slog.Warn("launcher: restore local instance failed", "id", inst.ID, "type", inst.Type, "error", err)
			inst.Crashed = true
			inst.CrashMessage = fmt.Sprintf("Wiederherstellung nach Neustart fehlgeschlagen: %v", err)
			l.mu.Lock()
			l.instances[inst.ID] = inst
			_ = l.persistInstanceLocked(inst.ID)
			l.mu.Unlock()
			continue
		}
		slog.Info("launcher: restored local instance", "id", inst.ID, "type", inst.Type)
		l.mu.Lock()
		l.respawned = append(l.respawned, inst.ID)
		l.mu.Unlock()
	}
	l.mu.Lock()
	l.pendingRestore = rest
	dead := l.deadAtLoad
	l.deadAtLoad = nil
	var adopt []Instance
	for _, id := range l.adoptedAtLoad {
		// Nur eigene Instanzen: laufen mehrere Orchestratoren auf demselben Rechner, erkennt jeder dieselbe PID wieder —
		// überwachen (und neu starten) darf sie nur ihr Starter.
		if inst, ok := l.instances[id]; ok && (inst.Origin == "" || inst.Origin == l.orchestratorURL) {
			adopt = append(adopt, inst)
		}
	}
	l.adoptedAtLoad = nil
	l.mu.Unlock()

	for _, inst := range dead {
		if inst.Origin != l.orchestratorURL {
			continue // Zeile eines Cluster-Partners
		}
		if err := l.store.Delete(inst.ID); err != nil {
			slog.Warn("launcher: failed to drop dead instance from persisted state", "id", inst.ID, "error", err)
		}
	}
	for _, inst := range adopt {
		inst := inst
		safego.Go("launcher.superviseAdopted", func() { l.superviseAdopted(inst) })
	}
}

// RespawnedAtBoot liefert die IDs der von RestoreLocal frisch gestarteten Instanzen (sie laufen ohne
// ihren früheren Zustand und müssen aus dem Workflow-Zustand befüllt werden).
func (l *Launcher) RespawnedAtBoot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.respawned...)
}

func (l *Launcher) respawnLocal(inst Instance) error {
	entry, err := l.resolveCatalogEntry(inst.Type, inst.Version)
	if err != nil {
		return err
	}
	if entry.Runner != runnerProcess {
		return ErrUnsupportedRunner
	}
	entry, nodeVersion, err := l.applyBinary(entry, inst.NodeVersion)
	if err != nil {
		return err
	}
	secret := l.secretFor(inst.ID)
	cmd, stderrTail, err := l.execEntry(entry, inst.ID, inst.Label, secret, l.withOptions(inst.Type, inst.ID, "", inst.ExtraEnv))
	if err != nil {
		return err
	}
	inst.PID = cmd.Process.Pid
	inst.LaunchSecret = secret
	inst.NodeVersion = nodeVersion
	inst.Origin = l.orchestratorURL
	inst.Crashed, inst.CrashMessage = false, ""
	l.mu.Lock()
	l.instances[inst.ID] = inst
	if err := l.persistInstanceLocked(inst.ID); err != nil {
		slog.Warn("launcher: failed to persist instance state", "error", err)
	}
	l.mu.Unlock()
	id, typ, label, extra := inst.ID, inst.Type, inst.Label, inst.ExtraEnv
	safego.Go("launcher.supervise", func() { l.supervise(id, typ, entry, label, extra, cmd, stderrTail) })
	return nil
}

// SetRemoteRestoredHook meldet jede von RestoreRemote wiederhergestellte Instanz (Verbindungen nachziehen).
func (l *Launcher) SetRemoteRestoredHook(hook func(instanceID string)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.remoteRestored = hook
}

// RestoreRemote stellt vorgemerkte Instanzen auf Host-Agents wieder her (Kommando "start" mit der
// alten Instanz-ID; der Agent meldet eine noch laufende Instanz idempotent zurück). Nur auf dem
// Cluster-Leader aufrufen. Ist der Host noch nicht erreichbar (Reboot: Agent startet gerade),
// wird bis zu restoreRemoteWindow lang alle restoreRemoteInterval wiederholt.
func (l *Launcher) RestoreRemote() {
	l.mu.Lock()
	pending := l.pendingRestore
	l.pendingRestore = nil
	l.mu.Unlock()
	for _, inst := range pending {
		if inst.ExecHost() == "" {
			continue
		}
		inst := inst
		safego.Go("launcher.restoreRemote", func() { l.restoreRemoteOne(inst) })
	}
}

const (
	restoreRemoteWindow   = 10 * time.Minute
	restoreRemoteInterval = 10 * time.Second
)

func (l *Launcher) restoreRemoteOne(inst Instance) {
	secret := l.secretFor(inst.ID)
	// Die Vormerkung stammt vom Start dieses Orchestrators, die Führung kann er viel später übernehmen. Hat ein
	// anderes Cluster-Mitglied die Instanz inzwischen gestoppt (Zeile gelöscht) oder den Stop vorgemerkt, darf sie
	// nicht wieder auferstehen (Review 2026-12-23 F8).
	row, found, readOK := l.persisted(inst.ID)
	if readOK && !found {
		slog.Info("launcher: skip restore, instance was removed meanwhile", "id", inst.ID, "host_id", inst.ExecHost())
		return
	}
	if found && (row.StopPending || row.Crashed) {
		slog.Info("launcher: skip restore, instance is marked stopped or crashed", "id", inst.ID, "host_id", inst.ExecHost())
		l.mu.Lock()
		l.instances[inst.ID] = row
		l.mu.Unlock()
		return
	}
	l.setRemoteBusy(inst.ID, true)
	defer l.setRemoteBusy(inst.ID, false)
	// Sofort sichtbar machen (Kachel mit „startet…“), statt erst nach dem ersten Erfolg.
	l.mu.Lock()
	l.instances[inst.ID] = inst
	l.mu.Unlock()
	deadline := time.Now().Add(restoreRemoteWindow)
	var lastErr string
	for {
		l.mu.Lock()
		cur, tracked := l.instances[inst.ID]
		l.mu.Unlock()
		if !tracked || cur.StopPending {
			return // Stop() während der Wiederholungen
		}
		row, found, readOK := l.persisted(inst.ID)
		if found && row.StopPending {
			l.mu.Lock()
			l.instances[inst.ID] = row
			l.mu.Unlock()
			return
		}
		if readOK && !found {
			l.mu.Lock()
			delete(l.instances, inst.ID)
			l.mu.Unlock()
			slog.Info("launcher: abort restore, instance was removed meanwhile", "id", inst.ID, "host_id", inst.ExecHost())
			return
		}
		resp, err := l.sendCommand(inst.ExecHost(), remoteCommand{
			Action: "start", Type: inst.Type, Version: inst.Version, InstanceID: inst.ID, Label: inst.Label,
			ExtraEnv: inst.ExtraEnv, Options: l.remoteOptions(inst.Type, inst.ID, "", inst.ExtraEnv),
			LaunchSecret: secret, NodeAPIToken: l.nodeTokenFor(inst.HostID), NodePeerToken: l.peerToken, ServiceToken: l.serviceToken,
		})
		if err == nil && resp.OK {
			inst.PID = resp.PID
			inst.LaunchSecret = secret
			l.applyRemoteWeb(&inst, resp)
			inst.Crashed, inst.CrashMessage = false, ""
			l.mu.Lock()
			l.instances[inst.ID] = inst
			_ = l.persistInstanceLocked(inst.ID)
			l.mu.Unlock()
			slog.Info("launcher: restored remote instance", "id", inst.ID, "type", inst.Type, "host_id", inst.ExecHost())
			l.mu.Lock()
			hook := l.remoteRestored
			l.mu.Unlock()
			if hook != nil {
				hook(inst.ID)
			}
			return
		}
		if err != nil {
			lastErr = err.Error()
		} else {
			lastErr = resp.Error
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(restoreRemoteInterval)
	}
	inst.Crashed = true
	inst.CrashMessage = "Wiederherstellung nach Neustart fehlgeschlagen: " + lastErr
	l.mu.Lock()
	l.instances[inst.ID] = inst
	_ = l.persistInstanceLocked(inst.ID)
	l.mu.Unlock()
	l.publishCrash(inst)
}

// persisted liest die Zeile der Instanz aus der (im Cluster geteilten) Tabelle. readOK=false: nicht lesbar — dann
// lieber eine Instanz zu viel wiederherstellen als eine laufende Sendung nicht.
func (l *Launcher) persisted(id string) (inst Instance, found, readOK bool) {
	saved, err := l.store.List()
	if err != nil {
		return Instance{}, false, false
	}
	for _, inst := range saved {
		if inst.ID == id {
			return inst, true, true
		}
	}
	return Instance{}, false, true
}

// remoteMissingThreshold: so viele Agent-Meldungen in Folge (Takt 5 s) muss eine Instanz fehlen, bevor sie als
// beendet gilt. Eine einzelne Meldung kann vor einem gerade erfolgten Start entstanden sein.
const remoteMissingThreshold = 3

// unconfirmedGrace: so lange darf ein unbeantworteter Start dauern, bevor die Instanz als nicht gestartet gilt.
const unconfirmedGrace = 60 * time.Second

func (l *Launcher) setRemoteBusy(id string, on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if on {
		if l.remoteBusy == nil {
			l.remoteBusy = map[string]bool{}
		}
		l.remoteBusy[id] = true
		delete(l.remoteMissing, id)
		return
	}
	delete(l.remoteBusy, id)
}

// ReconcileRemote gleicht die Buchführung mit der Liste der Instanzen ab, die der Host-Agent von hostID in seiner
// Telemetrie als laufend meldet (running; nur mit einer echten Liste aufrufen, nie für Agents ohne das Feld).
// Eine hier als laufend geführte Instanz, die remoteMissingThreshold-mal in Folge fehlt, wird wie ein gemeldetes
// Prozessende behandelt (HandleRemoteExit: Crash-Loop-Bremse, Neustart unter derselben ID, Neuverkabelung).
//
// Das deckt die Fälle ab, in denen es kein Exit-Ereignis gibt: Neustart des Host-Agents (er führt seine Instanzen
// nur im Speicher, systemd beendet die Kindprozesse mit), Neustart des Hosts, ein verlorenes Ereignis, ein
// Führungswechsel im Moment des Absturzes. Nur auf dem Cluster-Leader aufrufen. Liefert die IDs, für die ein
// Neustart angestoßen wurde.
func (l *Launcher) ReconcileRemote(hostID string, running []string) []string {
	if hostID == "" {
		return nil
	}
	present := make(map[string]bool, len(running))
	for _, id := range running {
		present[id] = true
	}
	var lost []string
	var back []Instance
	l.mu.Lock()
	if l.remoteMissing == nil {
		l.remoteMissing = map[string]int{}
	}
	for id, inst := range l.instances {
		if inst.ExecHost() != hostID {
			continue
		}
		if present[id] {
			delete(l.unconfirmed, id)
			// Als abgestürzt geführt, der Agent meldet sie aber als laufend: heilen (F7).
			if !inst.StopPending && !l.remoteBusy[id] && (inst.Crashed || l.rewireWhenSeen[id]) {
				delete(l.rewireWhenSeen, id)
				inst.Crashed, inst.CrashMessage = false, ""
				l.instances[id] = inst
				if err := l.persistInstanceLocked(id); err != nil {
					slog.Warn("launcher: failed to persist instance state", "error", err)
				}
				back = append(back, inst)
				continue
			}
		}
		if at, ok := l.unconfirmed[id]; ok && time.Since(at) < unconfirmedGrace {
			continue
		}
		if inst.Crashed || inst.StopPending || l.remoteBusy[id] || present[id] {
			delete(l.remoteMissing, id)
			continue
		}
		l.remoteMissing[id]++
		if l.remoteMissing[id] >= remoteMissingThreshold {
			delete(l.remoteMissing, id)
			lost = append(lost, id)
		}
	}
	for id := range l.remoteMissing {
		if _, tracked := l.instances[id]; !tracked {
			delete(l.remoteMissing, id)
		}
	}
	l.mu.Unlock()

	for _, inst := range back {
		slog.Info("launcher: remote instance is running again, rewiring", "id", inst.ID, "host_id", hostID)
		l.publishRestarted(inst)
		if l.restartObserver != nil {
			id := inst.ID
			safego.Go("launcher.rewireSeen", func() { l.restartObserver.InstanceRestarted(id) })
		}
	}

	for _, id := range lost {
		slog.Warn("launcher: remote instance no longer reported by its host agent, restarting", "id", id, "host_id", hostID)
		payload, err := json.Marshal(remoteExitEvent{InstanceID: id, ExitCode: -1,
			StderrTail: "vom Host-Agent nicht mehr als laufend gemeldet (Neustart des Agents oder des Hosts)"})
		if err != nil {
			continue
		}
		safego.Go("launcher.reconcileRemote", func() { l.HandleRemoteExit(hostID, payload) })
	}
	return lost
}

// ErrNotRunning wird von Kick geliefert, wenn die Instanz abgestürzt geführt wird oder ihr Stop vorgemerkt ist.
var ErrNotRunning = errors.New("launcher: instance is not running")

// Kick beendet den Prozess einer Instanz hart (SIGKILL), ohne sie aus der Buchführung zu nehmen: das Ende gilt als
// Absturz und läuft durch dieselbe Überwachung wie jeder andere (Crash-Loop-Bremse, Neustart unter derselben ID,
// Neuverkabelung). Gedacht für hängende Instanzen — Prozess lebt, liefert aber nichts mehr und reagiert auf nichts.
// Entfernte Instanzen brauchen einen Host-Agent, der das Kommando "kill" kennt.
func (l *Launcher) Kick(id string) error {
	l.mu.Lock()
	inst, ok := l.instances[id]
	l.mu.Unlock()
	if !ok {
		inst, ok = l.adoptRemoteFromStore(id)
	}
	if !ok {
		return ErrUnknownInstance
	}
	if inst.Crashed || inst.StopPending {
		return ErrNotRunning
	}
	if inst.ExecHost() != "" {
		if l.nc == nil {
			return ErrRemoteUnavailable
		}
		resp, err := l.sendCommand(inst.ExecHost(), remoteCommand{Action: "kill", InstanceID: id})
		if err != nil {
			return fmt.Errorf("launcher: remote kill on host %s: %w", inst.ExecHost(), err)
		}
		if !resp.OK {
			return fmt.Errorf("launcher: remote kill on host %s failed: %s", inst.ExecHost(), resp.Error)
		}
		return nil
	}
	if inst.ContainerID != "" {
		return killPodmanContainer(inst.ContainerID)
	}
	if inst.PID <= 0 {
		return ErrNotRunning
	}
	return syscall.Kill(inst.PID, syscall.SIGKILL)
}

// TraceEnvKey trägt die Kennung des auslösenden Vorgangs bis hierher (Kap. 151). Sie gehört nicht zur Umgebung der
// Instanz und wird vor dem Start entfernt; an den Host-Agent geht sie als Feld des Kommandos.
const TraceEnvKey = "OMP_TRACE_ID"

func popTraceID(nodeType, hostID, label string, extraEnv map[string]string) (string, map[string]string) {
	id := extraEnv[TraceEnvKey]
	if id == "" {
		return "", extraEnv
	}
	extraEnv = maps.Clone(extraEnv)
	delete(extraEnv, TraceEnvKey)
	slog.Info("launcher: starting instance", "trace_id", id, "type", nodeType, "label", label, "host_id", hostID)
	return id, extraEnv
}
