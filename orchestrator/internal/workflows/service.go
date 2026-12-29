package workflows

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/operations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/opsmetrics"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/tracing"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/profiles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/version"
)

// crosspointMethod beschreibt, wie eine Zielrolle ohne IS-04-Receiver
// (s. Connection-Doku in types.go) einen Quell-Sender als aktiven
// Eingang übernimmt: Node-Typ → Methodenname + Name des
// Sender-ID-Arguments, direkt aus dem jeweiligen Node-Quelltext
// übernommen (nicht geraten, UMSETZUNG.md §0 Punkt 6):
// nodes/omp-switcher/src/main.rs ("select"), nodes/omp-video-mixer-me/
// src/main.rs ("crosspoint.take" — setzt PGM sofort, ohne den
// gestagten Preset-Wert zu berühren).
//
// omp-audio-mixer bewusst nicht enthalten: dessen Eingänge sind an
// dynamisch angelegte Kanäle gebunden (channel.<id>.setSource), das
// bräuchte zusätzlich Kanal-Anlage/-Zuordnung im Workflow-Template —
// dokumentierte Folgearbeit, nicht Teil dieses Schritts.
// InputsParam ist der Name des Nodes-eigenen (readonly) Parameters, der
// die automatisch entdeckten Eingänge als [{senderId, label}, …] listet
// (beide Node-Typen liefern dasselbe Shape, nur unter verschiedenem
// Namen) — gebraucht von waitForCrosspointInput unten: der Zielnode baut
// seine GStreamer-Eingangs-Pads erst auf, sobald sein eigener
// discovery_loop (Poll-Intervall z. B. 2 s) den Sender selbst gesehen
// hat. Ein Take()/select() davor träfe auf keinen Pad — live gefunden
// 2026-07-18 (docs/decisions.md): der Node verwirft eine solche Auswahl
// kommentarlos (switch_isel() fällt auf "kein Programm" zurück und hat
// keinen Selbstheilungs-Mechanismus für später erscheinende Pads).
type crosspointMethod struct {
	Method      string
	Arg         string
	InputsParam string
}

var crosspointByNodeType = map[string]crosspointMethod{
	"omp-switcher":       {Method: "select", Arg: "senderId", InputsParam: "inputs"},
	"omp-video-mixer-me": {Method: "crosspoint.take", Arg: "senderId", InputsParam: "crosspoint.inputs"},
}

// registrationTimeout ist die Höchstdauer, die Start() auf das
// Erscheinen aller provisionierten Rollen in der NMOS-Registry wartet,
// bevor der Workflow als "failed" markiert wird — großzügig bemessen für
// reale GStreamer-Node-Startzeiten (Pipeline-Aufbau + Discovery), aber
// endlich, damit ein hängender Node den Workflow nicht für immer in
// "starting" belässt.
// var statt const: Tests überschreiben diese Werte, um nicht 20s auf
// einen absichtlich nie erscheinenden Test-Node warten zu müssen
// (gleiches Muster wie launcher.stopGracePeriod).
var registrationTimeout = newDurVar(20 * time.Second)

// registryPollNowTimeout begrenzt einen einzelnen `RegistryPoller.
// PollNow()`-Aufruf (`runStop`, s. dort) — bewusst eine eigene Konstante
// statt an `registrationPollInterval` gekoppelt: Letztere ist eine reine
// Poll-KADENZ (auch von Tests auf 10ms verkürzt, s. dortige Doku), hier
// geht es um ein TIMEOUT-BUDGET für einen echten HTTP-Aufruf an die
// NMOS-Registry, ein unabhängiger Belang.
var registryPollNowTimeout = 2 * time.Second

// Root-Cause-Fix 2026-09-03 (Nutzerfund, weiterhin sichtbares Flackern
// trotz Nachtrag 169s Inkremental-Fix): von 300ms auf 100ms verkürzt —
// verkleinert das verbleibende Zeitfenster, in dem ein bereits im
// Node-Graphen sichtbarer, aber `awaitRegistration` noch nicht
// aufgefallener Node ungebunden bleibt (der eigentliche verbliebene
// Rest-Auslöser des Flackerns, s. `awaitRegistration`-Doku). Betrifft
// zusätzlich `waitForCrosspointInput` (ein echter, aber rein lokaler
// Node-eigener HTTP-Poll) — bei 20s `registrationTimeout` macht das aus
// ~66 Anfragen ~200, für einen einzelnen Workflow-Start unbedenklich.
var registrationPollInterval = newDurVar(100 * time.Millisecond)

// portWaitTimeout: wie lange applyConnection auf noch nicht registrierte Sender/Receiver wartet (awaitPorts).
var portWaitTimeout = newDurVar(15 * time.Second)

var (
	// ErrValidation wird bei einer ungültigen Workflow-Definition
	// geliefert (leere Rollen, doppelte Rollennamen, Verbindungs-Template
	// verweist auf unbekannte Rolle).
	ErrValidation = errors.New("workflows: invalid definition")
	// ErrNotStopped wird geliefert, wenn eine Operation (Löschen, Start)
	// einen gestoppten Workflow verlangt, der Workflow aber gerade läuft
	// oder gestartet wird.
	ErrNotStopped = errors.New("workflows: workflow is not stopped")
	// ErrNotRunning wird geliefert, wenn Stop() auf einen Workflow
	// aufgerufen wird, der nicht gestartet/fehlgeschlagen ist.
	ErrNotRunning = errors.New("workflows: workflow is not running")
	// ErrStaleDefinition: die gespeicherte Definition ist neuer als die, auf der die Änderung beruht (Kap. 146).
	ErrStaleDefinition = errors.New("workflows: Der Workflow wurde inzwischen an anderer Stelle geändert. Nichts gespeichert — bitte neu öffnen und die Änderung erneut vornehmen.")
	// ErrConfirmationRequired wird von Stop() geliefert, wenn
	// Definition.Settings.ConfirmStop gesetzt ist und der Aufruf ohne
	// confirm=true erfolgte (D7 Teil 2, ARCHITECTURE.md §6.2 Punkt 2).
	ErrConfirmationRequired = errors.New("workflows: stop requires confirmation")
)

// NodeLister liefert den zuletzt bekannten Node-Snapshot (implementiert
// von *registry.Store).
type NodeLister interface {
	List() []registry.NodeView
}

// RegistryPoller stößt außer der Reihe einen sofortigen Registry-Poll an
// (implementiert von *registry.Poller, s. dortige `PollNow`-Doku) —
// optional wie `resources`/`hostMetrics`/`ioPorts` (nil = kein Effekt,
// s. `SetRegistryPoller`), damit Tests ohne echten Poller auskommen.
type RegistryPoller interface {
	PollNow(ctx context.Context)
}

// GraphService ist die von Service genutzte Teilmenge von *graph.Service.
type GraphService interface {
	Connect(ctx context.Context, fromSender, toReceiver string) error
}

// Launcher startet/stoppt einzelne Node-Instanzen — lokal oder remote
// (implementiert von *launcher.Launcher, UMSETZUNG.md C8/D6 Teil 2). Ein
// Workflow-Start ist aus Launcher-Sicht nichts anderes als mehrere
// gebündelte Start-Aufrufe.
type Launcher interface {
	// Start-Signatur seit §17 Teil 5 um `version` erweitert
	// (docs/END-GOAL-FEATURES.md §17.4 Teil 5: mehrere Versionen
	// desselben importierten Typs) — Workflows referenzieren Rollen
	// bislang nur über NodeType, nie über eine Version, deshalb ruft
	// service.go Start hier immer mit version="" auf (unverändertes
	// Verhalten: löst sich wie vor §17 Teil 5 auf, solange der Typ nicht
	// mehrdeutig mehrfach importiert wurde).
	Start(nodeType, version, hostID string, extraEnv map[string]string) (launcher.Instance, error)
	// StartLabeled ist Start mit optionalem customLabel (Nutzerwunsch
	// 2026-07-28) — s. dortige Doku. Genutzt hier, um jede Rolle mit
	// ihrem Rollennamen statt einem generischen "<Typ> (<Kurz-ID>)"-Label
	// zu starten, damit Quellen in Kreuzschienen-Dropdowns (Bild-/
	// Audiomischer) sinnvoll benannt sind.
	StartLabeled(nodeType, version, hostID, customLabel string, extraEnv map[string]string) (launcher.Instance, error)
	Stop(id string) error
	// Catalog liefert die bekannten Node-Typen (Kapitel 12 Teil 3,
	// §12.3d: Import validiert unbekannte nodeType-Werte dagegen, statt
	// einen Import-Torso anzulegen).
	Catalog() []launcher.CatalogEntry
}

// EventPublisher verteilt ein SSE-Event an alle verbundenen Flow-Editor-
// Clients (implementiert von *sse.Hub) — informiert die UI über
// Statuswechsel während Start()/Stop() im Hintergrund laufen, ohne dass
// sie pollen muss (gleiches Muster wie graph.EventPublisher).
type EventPublisher interface {
	Broadcast(sse.Event)
}

// AlertRuleBinder verwaltet die auf einen Workflow begrenzten Alarmregeln (implementiert von *alertsink.MailStore).
type AlertRuleBinder interface {
	WorkflowRules(workflowID string) ([]alertsink.Route, error)
	AddWorkflowRules(workflowID string, rules []alertsink.Route) error
	RemoveWorkflow(workflowID string) error
}

// GroupDirectory übersetzt zwischen Gruppen-ID und Gruppenname (Export zeigt/schreibt den Namen, Import löst ihn auf).
type GroupDirectory interface {
	GroupName(id string) (string, bool)
	GroupIDByName(name string) (string, bool)
}

// groupBindingCreator ist die optionale Fähigkeit des AuthzBinder, eine Gruppenbindung anzulegen (authz.Store hat sie).
type groupBindingCreator interface {
	CreateGroupBinding(groupID, workflowID, nodeID string, verb authz.Verb) (authz.Binding, error)
}

// SetGroupDirectory verdrahtet das Gruppenverzeichnis (nil = Gruppenbindungen werden beim Import nicht übernommen).
func (s *Service) SetGroupDirectory(d GroupDirectory) { s.groups = d }

// SetAlertRules verdrahtet die Alarmregeln (nil = aus).
func (s *Service) SetAlertRules(b AlertRuleBinder) { s.alertRules = b }

// AuthzBinder legt Rollenbindungen an (implementiert von *authz.Store,
// ARCHITECTURE.md §24.1, UMSETZUNG.md C16) — Workflow-Start nutzt dies,
// um jeder Control-Plane-Instanz (s. RegisterControlPlaneType) automatisch
// eine Workflow-gescopte VerbOperate-Bindung zu geben. Darf nil sein
// (z. B. bestehende Tests, die AuthZ nicht prüfen) — dann bleibt das
// Provisionieren ersatzlos aus, gleiches Muster wie
// `resources ResourcePrecheck`.
type AuthzBinder interface {
	Create(subject, workflowID, nodeID string, verb authz.Verb) (authz.Binding, error)
	// LoadByWorkflow/DeleteByWorkflow (Nutzerwunsch 2026-07-28): Export
	// kann Workflow-gescopte Bindungen optional mitexportieren (s.
	// Export-Doku), Delete räumt sie beim endgültigen Löschen eines
	// Workflows verwaisungsfrei mit auf.
	LoadByWorkflow(workflowID string) ([]authz.Binding, error)
	DeleteByWorkflow(workflowID string) error
	// DeleteInstanceBinding räumt die Bindung einer einzelnen Instanz auf,
	// sobald sie gestoppt oder durch eine neue ersetzt wird (runStop,
	// runRestartRole) — Gegenstück zum Create()-Aufruf in runStart, s.
	// authz.Store.DeleteInstanceBinding-Doku.
	DeleteInstanceBinding(instanceID, workflowID string) error
}

type workflowStore interface {
	Put(wf Workflow) error
	Get(id string) (Workflow, error)
	List() ([]Workflow, error)
	Delete(id string) error
	UpdateSchedules(id string, schedules []Schedule) error
	SetFolders(assignments map[string]string) error
	Categories() ([]string, error)
	SaveCategories(list []string, perWorkflow map[string]string) error
	UpdateRuntime(wf Workflow) error
	// Mutate: Lesen-Ändern-Schreiben unter Zeilensperre (mutate.go).
	Mutate(id string, fn func(*Workflow) error) (Workflow, error)
	// SetRoleState/GetRoleState (Bugfix 2026-07-26, Migration 0011).
	SetRoleState(id, role string, state json.RawMessage) error
	GetRoleState(id string) (map[string]json.RawMessage, error)
	// ClearRoleState (Bugfix 2026-07-26, s. Update()): ein Definitions-
	// Wechsel invalidiert zuvor erfasste Rollen-Zustände.
	ClearRoleState(id string) error
	// RenameRoleState: Rollen im gesicherten Zustand umbenennen (rename.go).
	RenameRoleState(id string, m map[string]string) error
}

// ResourcePrecheck ist die von *placement.Engine implementierte
// Teilmenge, die workflows.Service für die Host-Platzierung braucht.
// Bewusst als Interface gehalten (nicht *placement.Engine direkt), damit
// service_test.go ohne eine echte Engine (Postgres-Profile-Store etc.)
// auskommt — gleiches Muster wie NodeLister/Launcher/EventPublisher.
type ResourcePrecheck interface {
	// CheckHost liefert (Ablehnungsgrund, ok) für den Start von nodeType
	// auf hostID. ok=true bei freien Ressourcen ODER fehlender Telemetrie
	// (fail-open — ein gerade erst registrierter Host ohne Messwerte ist
	// kein Blocker, gleiche Haltung wie placement.Engine.evaluateOnce bei
	// fehlenden Daten). Seit Kapitel 14 Teil 4 rechnet die Prüfung mit dem
	// Verbrauchsprofil von nodeType (falls bekannt), nicht mehr nur mit
	// dem aktuellen Momentwert des Hosts (docs/END-GOAL-FEATURES.md
	// §14.4 Teil 4). Bleibt öffentlich (u. a. von httpapi genutzt für
	// Diagnose-Zwecke), auch wenn runStart selbst seit Nachtrag 99
	// SelectHost statt CheckHost direkt aufruft.
	CheckHost(hostID, nodeType string) (reason string, ok bool)
	// SelectHost (Nachtrag 99, ARCHITECTURE.md §6.1/§16-Erweiterung)
	// wählt den tatsächlichen Zielhost für EINE Rolle eines
	// Workflow-Starts — ersetzt die vormals harte checkResources-
	// Vorbedingung: der Start soll immer gelingen, s. runStart.
	SelectHost(req placement.PlacementRequest, occ placement.Occupancy) placement.PlacementResult
	// ProjectedLoad liefert das erwartete Verbrauchsprofil von nodeType
	// auf hostID (host-spezifisch oder Typ-Fallback) — von
	// buildOccupancy genutzt, um die Forecast-Zusatzlast bald fälliger
	// Starts ANDERER Workflows zu schätzen (Nachtrag 99), ohne dass
	// workflows selbst eine profiles.Store-Abhängigkeit bräuchte.
	ProjectedLoad(nodeType, hostID string) profiles.Snapshot
}

// IOPortClaimer ist die von *ioports.Store implementierte Teilmenge, die
// workflows.Service für Rollen mit Role.RequiredIOPort braucht
// (ARCHITECTURE.md §6.1 Erweiterung 2026-07-10, UMSETZUNG.md D13) —
// Interface-Entkopplung wie bei NodeLister/Launcher/ResourcePrecheck
// (kein workflows→ioports-Paket-Import nötig).
type IOPortClaimer interface {
	// Claim reserviert atomar einen freien Port (kein stiller Fallback
	// auf einen anderen Host als preferredHostID, falls dieses gesetzt
	// ist — s. ioports.Store.Claim-Doku).
	Claim(cardType, direction, preferredHostID, workflowID, role, instanceID string) (hostID, portID string, ok bool, err error)
	// UpdateInstanceID trägt die tatsächliche Launcher-Instanz-ID nach,
	// sobald sie bekannt ist (Claim läuft VOR der Provisionierung, s.
	// Service.claimIOPortsForStart) — rein für Anzeigezwecke, ändert
	// nichts an der Exklusivität selbst.
	UpdateInstanceID(workflowID, role, instanceID string) error
	Release(workflowID, role string) error
	// GetClaim/ReleasePort (migration.go) — eine laufende Migration hält
	// vorübergehend ZWEI Claims für dasselbe (workflowID, role): den
	// alten (Quellhost, noch aktiv) und den neuen (Zielhost, gerade erst
	// reserviert). Release(workflowID, role) allein wäre hier
	// mehrdeutig (löscht beide) — GetClaim liefert den exakten
	// (hostID, portID) des ALTEN Claims vor dem Umzug, ReleasePort gibt
	// gezielt nur diesen frei, nachdem der Umzug abgeschlossen ist.
	GetClaim(workflowID, role string) (hostID, portID string, found bool, err error)
	ReleasePort(hostID, portID string) error
}

// Service verwaltet Workflow-Definitionen und führt Bundle-Start/-Stop
// aus (ARCHITECTURE.md §6.2, UMSETZUNG.md D7 Teil 1/Teil 2).
type Service struct {
	ledSince atomic.Pointer[time.Time] // Beginn der eigenen Amtszeit, s. recover.go

	// starts: laufende Starts und Rollen-Neustarts (*startRun -> Workflow-ID). Stop/Pause bricht sie ab und wartet, bevor
	// Rollen beendet werden.
	starts sync.Map
	// syncWarnings: Workflow-ID -> []string (Latenzausgleich, s. syncdelay.go).
	syncWarnings sync.Map
	// syncApplied: Workflows, deren Mischer die Vorhaltezeit bekommen haben (zum Zurücknehmen).
	syncApplied sync.Map

	// groupMoves: Instanzen, die gerade gemeinsam (als MXL-Verbund) auf einen Zielhost umziehen (netplace.go).
	groupMoves sync.Map // "<Workflow>|<Rolle>" -> groupMove (Teil eines geplanten Verbund-Umzugs)

	// Erweiterungspunkte (extension.go, Kapitel 36.5)
	extMu        sync.RWMutex
	envHooks     []RoleEnvHook
	controlPlane map[string]bool

	// runs/stopCause: Lauf-Historie (runs.go). stopCause merkt sich je
	// Workflow, ob ein laufender Stop von Hand oder vom Zeitplan kam.
	runs      RunRecorder
	stopCause sync.Map
	// unrestored: Rollen, deren gespeicherter Zustand noch nicht wieder
	// eingespielt ist (state.go, Unrestored-Schutz).
	feedMu        sync.Mutex
	volatileFeeds map[string][]string // Workflow\x00Eingang → Sender, die ihn zuletzt gespeist haben (nur Laufzeit)
	unrestoredMu  sync.Mutex
	unrestored    map[string]int
	autoRestored  sync.Map        // Workflow\x00Rolle → Zeitpunkt des letzten automatischen Einspielens nach Absturz (statehold.go)
	posted        map[string]bool // s. markPosted, unter unrestoredMu
	alert         func(kind, workflowID, name, message string)
	hostBeats     HostBeats
	fastRunning   sync.Map
	// stopping: Workflows, deren runStop in diesem Prozess läuft.
	stopping  sync.Map
	store     workflowStore
	nodes     NodeLister
	graph     GraphService
	launcher  Launcher
	events    EventPublisher
	methods   methodInvoker
	resources ResourcePrecheck
	// httpClient: derselbe ggf. mTLS-fähige Client wie methods, hier
	// zusätzlich direkt gehalten, weil state.go (getNodeState/
	// postNodeState) den rohen JSON-Body des Node-eigenen /state-
	// Endpunkts liest/schreibt (methodInvoker kennt nur das
	// {"value": ...}-Parameter-Format).
	httpClient *http.Client
	// authz (ARCHITECTURE.md §24.1, UMSETZUNG.md C16) — s. AuthzBinder.
	authz AuthzBinder
	// alertRules (Kap. 83): E-Mail-Alarmregeln je Workflow — beim Löschen aufräumen, beim Export/Import mitnehmen. nil = aus.
	// renameHooks: Module, die Rollennamen speichern (rename.go).
	renameHooks []RoleRenameHook
	alertRules  AlertRuleBinder
	// groups: Gruppenname ↔ ID für den Export/Import von Rollenbindungen. nil = aus.
	groups GroupDirectory
	// hostDir: bekannte Hosts für die Importprüfung. nil = keine Prüfung.
	hostDir HostDirectory
	// domains (Kap. 103): Prüfung benannter MXL-Domains beim Start; nil = nicht eingeschaltet.
	domains DomainResolver
	// hostMetrics (K7 Teil 4, failover.go) — s. SetHostMetrics/
	// HostMetricsReader. Nil = Host-Offline-Failover-Trigger bleibt aus
	// (kein Crash, nur ein fehlendes Feature ohne Verdrahtung, gleiches
	// Nil-Safety-Muster wie resources ResourcePrecheck).
	hostMetrics HostMetricsReader
	// Schutz der automatischen Umzüge (hostloss_guard.go).
	busConnected func() bool
	localLoad    func() (cpuPercent, memPercent float64, ok bool)
	busMu        sync.Mutex
	busDownSeen  bool
	busUpSince   time.Time
	// hostUnseen (failover.go): Hosts, von denen dieser Prozess noch nie Telemetrie gesehen hat -> Zeitpunkt der
	// ersten Beobachtung. promoting: laufende Standby-Übernahmen je "<Workflow>|<Rolle>".
	hostUnseenMu sync.Mutex
	hostUnseen   map[string]time.Time
	promoting    sync.Map
	// Befehls-Spiegelung (command_mirror.go): kurzlebiger Cache Node-ID -> Standby-Ziel, und Rollen, deren Standby nachgezogen werden muss.
	mirrorMu      sync.Mutex
	mirrorCache   map[string]mirrorEntry
	resyncPending sync.Map // "<Workflow>|<Primärrolle>"
	// relocating (hostloss.go): Hosts, deren Rollen gerade wegen Ausfalls umziehen bzw. frühester nächster Versuch.
	// standalone (hostloss_standalone.go): Umzug eigenständiger Instanzen bei Host-Ausfall (instancemigrate.Service).
	standalone atomic.Pointer[StandaloneRelocator]
	relocating sync.Map // hostID -> time.Time (nächster Versuch) | struct{}{} (läuft)
	// hang (hang.go): Beobachtung nicht mehr gesund gemeldeter Rollen-Nodes.
	hang hangState
	// identity/nonce (Umzugs-Journal): wer dieser Orchestrator ist und welcher Prozesslauf.
	identity  string
	nonceOnce sync.Once
	nonce     string
	// missing/onAir (reconcile.go, Kap. 156): Soll-Ist-Abgleich fehlender Rollen.
	missing map[string]*missingRole
	onAir   func(nodeIDs []string) bool
	// opLog/opHeld (operations.go, Kap. 156): Buchführung der Vorgänge; opHeld: Workflow-ID -> Vorgang in diesem Prozess.
	opLog  OperationLog
	opHeld sync.Map
	// migrations (D6 Teil 4, migration.go) — Buchführung für
	// auto-confirm-window-Timer und laufende Migrationsversuche. Immer
	// initialisiert (nie nil, s. NewService), damit migration.go ohne
	// Nil-Checks auskommt — anders als resources/authzBinder/hostMetrics
	// ist das keine optionale externe Abhängigkeit, sondern rein
	// interner Zustand.
	migrations *migrationState
	// ioPorts (ARCHITECTURE.md §6.1 Erweiterung 2026-07-10, UMSETZUNG.md
	// D13) — s. SetIOPortClaimer/IOPortClaimer. Nil = Rollen mit
	// Role.RequiredIOPort können nicht bedient werden (Start() lehnt sie
	// dann explizit ab, s. claimIOPortsForStart — anders als
	// resources/hostMetrics ist das KEIN stilles Feature-Fehlen, weil
	// eine deklarierte Hardware-Anforderung sonst unbemerkt ignoriert
	// würde).
	ioPorts IOPortClaimer
	// registryPoller (Nutzerfund 2026-09-03) — s. SetRegistryPoller/
	// RegistryPoller. Nil = `runStop` verlässt sich weiter allein auf den
	// regulären `registry.PollInterval`-Takt (2s) für die Node-Graph-
	// Aktualisierung nach einem Rollen-Stop — kein Crash, nur ein
	// bisschen länger sichtbares Flackern im Flow-Editor (s. dortige Doku
	// bei `runStop`).
	registryPoller RegistryPoller
}

// SetIOPortClaimer verdrahtet den I/O-Port-Store nachträglich (main.go:
// gleiches Nachträglich-Verdrahtungsmuster wie SetHostMetrics — die
// Konstruktions-Reihenfolge in main.go braucht workflowSvc, bevor der
// I/O-Port-Store sinnvoll darauf verweisen kann).
func (s *Service) SetIOPortClaimer(c IOPortClaimer) {
	s.ioPorts = c
}

// SetRegistryPoller verdrahtet den echten `*registry.Poller` nachträglich
// (main.go, gleiches Muster wie SetIOPortClaimer/SetHostMetrics) — s.
// RegistryPoller-Doku und `runStop`.
func (s *Service) SetRegistryPoller(p RegistryPoller) {
	s.registryPoller = p
}

// NewService verbindet Postgres-Store, Node-Registry-Sicht, Graph-Service
// und Instanz-Launcher zu einem Workflow-Service. events darf nil sein
// (z. B. in Tests) — dann bleiben Statuswechsel SSE-still, nur per Poll
// sichtbar. httpClient ist der ggf. mTLS-fähige Client für
// Crosspoint-Methodenaufrufe (s. crosspointByNodeType) — nil bedeutet
// http.DefaultClient (gleiches Muster wie snapshots.NewService).
// resources darf nil sein (z. B. in Tests oder falls die Placement-
// Engine nicht verdrahtet ist) — dann entfällt die Ressourcen-
// Vorprüfung ersatzlos (kein neuer Blocker ohne Datengrundlage).
// authzBinder darf ebenso nil sein (gleiches Nil-Safety-Muster) — dann
// bekommen Control-Plane-Instanzen keine automatische Rollenbindung
// (ARCHITECTURE.md §24.1).
func NewService(store *Store, nodes NodeLister, graphSvc GraphService, l Launcher, events EventPublisher, httpClient *http.Client, resources ResourcePrecheck, authzBinder AuthzBinder) *Service {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Service{store: store, nodes: nodes, graph: graphSvc, launcher: l, events: events, methods: newHTTPMethodInvoker(httpClient), resources: resources, httpClient: httpClient, authz: authzBinder, migrations: newMigrationState()}
}

// Create legt einen neuen Workflow an — gestoppt, es sei denn adopt ist
// gesetzt. adopt (Nutzerwunsch, Kapitel 12 Teil 2 Ergänzung: "Als
// Workflow speichern" aus einer bereits laufenden Gruppe soll den
// Workflow nicht als "stopped" anzeigen, wenn seine Rollen tatsächlich
// schon laufen) ordnet Rollennamen bereits laufenden, registrierten
// Instanzen zu — deckt es ALLE Rollen der Definition ab, startet der
// Workflow direkt im Status "started" mit genau dieser Runtime-Zuordnung,
// ohne den normalen Launcher-Start-Pfad (runStart) zu durchlaufen (die
// Instanzen laufen ja bereits). Eine nur TEILWEISE abgedeckte oder eine
// unbekannte Rollen referenzierende Zuordnung wird abgelehnt
// (ErrValidation) statt einen Workflow in einem widersprüchlichen
// Zwischenzustand anzulegen — leer/nil bedeutet unverändertes
// Alt-Verhalten (immer "stopped", keine Runtime).
// ownerOrgID (Kapitel 21 B14, Nachtrag 283): leer = Default-Organisation
// (ownerOrgIDOrDefault in store.go), gleiche Konvention wie
// auth.Service.CreateUser.
func (s *Service) Create(name string, def Definition, adopt map[string]RoleRuntime, ownerOrgID string) (Workflow, error) {
	if err := validate(def); err != nil {
		return Workflow{}, err
	}
	def = pruneRoleGroups(withStandbyRedundancy(def))
	def.Revision = 1 // eine Kopie oder ein Import beginnt neu
	if len(adopt) > 0 {
		roleNames := make(map[string]bool, len(def.Roles))
		for _, role := range def.Roles {
			roleNames[role.Name] = true
		}
		for roleName := range adopt {
			if !roleNames[roleName] {
				return Workflow{}, fmt.Errorf("%w: adoptRuntime references unknown role %q", ErrValidation, roleName)
			}
		}
		for _, role := range def.Roles {
			if _, ok := adopt[role.Name]; !ok {
				return Workflow{}, fmt.Errorf("%w: adoptRuntime missing role %q", ErrValidation, role.Name)
			}
		}
	}
	id, err := newID()
	if err != nil {
		return Workflow{}, err
	}
	now := time.Now()
	wf := Workflow{
		ID:         id,
		Name:       name,
		Definition: def,
		Status:     StatusStopped,
		CreatedAt:  now,
		UpdatedAt:  now,
		OwnerOrgID: ownerOrgIDOrDefault(ownerOrgID),
	}
	if len(adopt) > 0 {
		wf.Runtime = adopt
		wf.Status = StatusStarted
	}
	if err := s.store.Put(wf); err != nil {
		return Workflow{}, err
	}
	if len(adopt) > 0 {
		s.runOpen(wf, RunSourceAdopted)
	}
	// S2 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md), live-verifiziert
	// per CDP gefunden: Create() fehlte bisher als einziger Schreibpfad
	// das publish() — ein extern (nicht über workflows-view.ts' eigenes
	// #createWorkflow()) angelegter Workflow blieb in jedem anderen
	// offenen Tab bis zum 30s-Fallback-Poll unsichtbar.
	s.publish(wf)
	return wf, nil
}

// List liefert alle gespeicherten Workflows.
func (s *Service) List() ([]Workflow, error) {
	return s.store.List()
}

// ListShared: wie List, aber gecacht und nur lesend zu verwenden (s. Store.ListShared).
func (s *Service) ListShared() ([]Workflow, error) {
	if st, ok := s.store.(interface{ ListShared() ([]Workflow, error) }); ok {
		return st.ListShared()
	}
	return s.store.List()
}

// Get liefert einen einzelnen Workflow.
func (s *Service) Get(id string) (Workflow, error) {
	return s.store.Get(id)
}

// roleIndex nutzt den gecachten Index des echten Stores; Test-Fakes ohne
// roleIndex bauen ihn pro Aufruf aus List() (bisheriges Verhalten).
func (s *Service) roleIndex() (*roleIndex, error) {
	if st, ok := s.store.(interface{ roleIndex() (*roleIndex, error) }); ok {
		return st.roleIndex()
	}
	tmp := &Store{}
	wfs, err := s.store.List()
	if err != nil {
		return nil, err
	}
	return tmp.buildRoleIndex(wfs), nil
}

// FindRoleForNode löst auf, ob nodeID aktuell eine Rolle in einem
// Workflow erfüllt (Kapitel 12 Teil 4, docs/END-GOAL-FEATURES.md
// §12.3e: Workflow-Scope-AuthZ) — genutzt von httpapi.requireVerbOnNode
// und consoles.Resolve, um eine Node-ID auf einen stabilen
// (Workflow, Rolle)-Wirkungsbereich abzubilden, statt sich auf die pro
// Prozessstart neue Node-ID selbst zu verlassen. ok=false, wenn der
// Node zu keinem (noch bekannten) Workflow gehört — z. B. eine manuell
// über den Katalog gestartete Instanz. workflowName ist der
// Definition.Title (Kapitel 12 Teil 6), sofern gesetzt — sonst der
// Name als Fallback (unverändertes Verhalten für Workflows ohne
// Metadaten); die Operator-Konsolen-Auswahl (Kapitel 12 Teil 5) zeigt
// diesen Wert als Kachel-Beschriftung.
func (s *Service) FindRoleForNode(nodeID string) (workflowID, workflowName, role string, ok bool) {
	idx, err := s.roleIndex()
	if err != nil {
		return "", "", "", false
	}
	ref, found := idx.byNode[nodeID]
	if !found {
		return "", "", "", false
	}
	return ref.workflowID, ref.label, ref.role, true
}

// FindRoleForInstance liefert Workflow und Rolle, die die Instanz gerade
// erfüllt (Gegenstück zu FindRoleForNode, aber über die Launcher-Instanz-ID).
// ok=false, wenn die Instanz keiner Workflow-Rolle gehört (z. B. manuell
// über den Katalog gestartet).
func (s *Service) FindRoleForInstance(instanceID string) (workflowID, role string, ok bool) {
	if instanceID == "" {
		return "", "", false
	}
	idx, err := s.roleIndex()
	if err != nil {
		return "", "", false
	}
	ref, found := idx.byInstance[instanceID]
	if !found {
		return "", "", false
	}
	return ref.workflowID, ref.role, true
}

// Delete entfernt einen Workflow — nur im Zustand "stopped" (kein
// stilles Verwaisen laufender Prozesse: erst stoppen, dann löschen).
func (s *Service) Delete(id string) error {
	wf, err := s.store.Get(id)
	if err != nil {
		return err
	}
	if wf.Status != StatusStopped && wf.Status != StatusPaused {
		return ErrNotStopped
	}
	if err := s.store.Delete(id); err != nil {
		return err
	}
	s.cleanupOwnDomain(wf, true)
	// Nutzerwunsch 2026-07-28: ein endgültig gelöschter Workflow darf
	// keine verwaisten Rollenbindungen zurücklassen, die auf eine nicht
	// mehr existierende workflow_id zeigen (sonst zeigt die
	// Administration-Ansicht dauerhaft Bindungen für einen Workflow, den
	// es gar nicht mehr gibt). Best effort wie die Service-Prinzipal-
	// Bindung bei Start() — ein Fehler hier bricht das bereits
	// erfolgreiche Löschen des Workflows selbst nicht mehr ab.
	if s.authz != nil {
		if err := s.authz.DeleteByWorkflow(id); err != nil {
			slog.Warn("workflows: failed to clean up role bindings after delete", "workflow", id, "error", err)
		}
	}
	// Kap. 83: Alarmregeln, die diesen Workflow nennen, aufräumen (best effort wie die Bindungen).
	if s.alertRules != nil {
		if err := s.alertRules.RemoveWorkflow(id); err != nil {
			slog.Warn("workflows: failed to clean up alert rules after delete", "workflow", id, "error", err)
		}
	}
	// S2: gleicher Grund wie bei Create() — ein extern gelöschter
	// Workflow soll auch in anderen offenen Tabs sofort verschwinden.
	// Der Payload trägt den letzten bekannten Stand vor dem Löschen; die
	// UI liest ihn ohnehin nicht, sondern lädt bei Empfang die komplette
	// (jetzt schon aktualisierte) Liste neu.
	s.publish(wf)
	return nil
}

// exportVersion ist das Versionsfeld von ExportedWorkflow — bei einer
// künftigen inkompatiblen Formatänderung hochzuzählen, damit Import()
// eine verständliche Ablehnung statt eines stillen Fehlinterpretierens
// liefern kann (heute noch keine Versionsprüfung nötig, es gibt nur
// Version 1).
const exportVersion = 1

// Export liefert den Datei-Inhalt für GET /api/v1/workflows/{id}/export
// (Kapitel 12 Teil 3, §12.3d) — in jedem Zustand abrufbar (auch
// laufend: der Export beschreibt die Definition, nicht den
// Laufzeitzustand). includeBindings (Nutzerwunsch 2026-07-28, opt-in,
// Default false über den HTTP-Handler) hängt zusätzlich die aktuellen
// Workflow-gescopten Rollenbindungen an — bewusst nicht Teil des
// portablen Standard-Exports (s. ExportedWorkflow.Bindings-Doku), nur
// für den engeren Delete→Import-auf-demselben-System-Fall.
func (s *Service) Export(id string, includeBindings bool) (ExportedWorkflow, error) {
	wf, err := s.store.Get(id)
	if err != nil {
		return ExportedWorkflow{}, err
	}
	wf.Definition.Revision = 0 // gehört zur Installation, nicht in die Datei
	exported := ExportedWorkflow{Version: exportVersion, Name: wf.Name, Definition: wf.Definition,
		Meta: ExportMeta{OrchestratorVersion: version.Version, ExportedAt: time.Now().UTC().Format(time.RFC3339)}}
	if includeBindings && s.authz != nil {
		bindings, err := s.authz.LoadByWorkflow(id)
		if err != nil {
			return ExportedWorkflow{}, err
		}
		for _, b := range bindings {
			eb := ExportedBinding{Subject: b.Subject, SubjectType: b.SubjectType, SubjectName: b.Subject, Role: b.NodeID, Verb: b.Verb}
			if b.SubjectType == authz.SubjectTypeGroup && s.groups != nil {
				if name, ok := s.groups.GroupName(b.Subject); ok {
					eb.SubjectName = name
				}
			}
			exported.Bindings = append(exported.Bindings, eb)
		}
	}
	if includeBindings && s.alertRules != nil {
		rules, err := s.alertRules.WorkflowRules(id)
		if err != nil {
			return ExportedWorkflow{}, err
		}
		exported.AlertRules = rules
	}
	return exported, nil
}

// Import legt aus einer zuvor per Export() erzeugten Datei einen neuen,
// gestoppten Workflow an (§12.3d). Validiert jede Rolle gegen den
// Katalog — ein unbekannter nodeType ergibt eine verständliche
// Ablehnung statt eines Import-Torsos (Definition wörtlich). Eine
// Namenskollision bekommt einen Suffix statt den Import abzulehnen
// ("Suffix oder Fehler" — Suffix gewählt: ein Import soll nicht daran
// scheitern, dass zufällig schon ein gleichnamiger Workflow existiert).
func (s *Service) Import(exported ExportedWorkflow, ownerOrgID string) (Workflow, error) {
	known := map[string]bool{}
	for _, entry := range s.launcher.Catalog() {
		known[entry.Type] = true
	}
	for _, role := range exported.Definition.Roles {
		if !known[role.NodeType] {
			return Workflow{}, fmt.Errorf("%w: role %q references unknown node type %q (not in catalog)", ErrValidation, role.Name, role.NodeType)
		}
	}

	existing, err := s.store.List()
	if err != nil {
		return Workflow{}, err
	}
	name := uniqueWorkflowName(exported.Name, existing)

	wf, err := s.Create(name, exported.Definition, nil, ownerOrgID)
	if err != nil {
		return Workflow{}, err
	}

	// Nutzerwunsch 2026-07-28: mitexportierte Bindungen (s. Export)
	// gegen die neue Workflow-ID wiederherstellen — best effort, ein
	// einzelner Fehler (z. B. ein Subject, das inzwischen gelöscht
	// wurde) bricht den bereits erfolgreichen Import nicht ab.
	if s.authz != nil {
		for _, b := range exported.Bindings {
			if b.SubjectType == authz.SubjectTypeGroup {
				if note := s.importGroupBinding(wf.ID, b); note != "" {
					wf.ImportNotes = append(wf.ImportNotes, note)
				}
				continue
			}
			if _, err := s.authz.Create(b.Subject, wf.ID, b.Role, b.Verb); err != nil {
				slog.Warn("workflows: failed to restore role binding on import", "workflow", wf.ID, "subject", b.Subject, "role", b.Role, "error", err)
			}
		}
	}

	// Kap. 83: mitexportierte Alarmregeln für den neuen Workflow wiederherstellen (best effort, Hinweis in der Antwort).
	if len(exported.AlertRules) > 0 {
		if s.alertRules == nil {
			wf.ImportNotes = append(wf.ImportNotes, "Alarmregeln nicht übernommen: nicht verfügbar")
		} else if err := s.alertRules.AddWorkflowRules(wf.ID, exported.AlertRules); err != nil {
			slog.Warn("workflows: failed to restore alert rules on import", "workflow", wf.ID, "error", err)
			wf.ImportNotes = append(wf.ImportNotes, "Alarmregeln nicht übernommen: "+err.Error())
		}
	}
	return wf, nil
}

// importGroupBinding legt eine Gruppenbindung aus einer Importdatei an. Die Gruppe wird zuerst über ihren Namen gesucht (die ID
// einer anderen Installation gilt hier nicht), danach über die ID. Findet sich keine, bleibt die Bindung weg und der Import
// meldet es als Hinweis; liefert "" bei Erfolg.
func (s *Service) importGroupBinding(workflowID string, b ExportedBinding) string {
	label := b.SubjectName
	if label == "" {
		label = b.Subject
	}
	creator, ok := s.authz.(groupBindingCreator)
	if !ok || s.groups == nil {
		return "Rollenbindung der Gruppe „" + label + "“ nicht übernommen: Gruppen nicht verfügbar"
	}
	id := ""
	if b.SubjectName != "" {
		id, _ = s.groups.GroupIDByName(b.SubjectName)
	}
	if id == "" {
		if _, known := s.groups.GroupName(b.Subject); known {
			id = b.Subject
		}
	}
	if id == "" {
		return "Rollenbindung der Gruppe „" + label + "“ nicht übernommen: Gruppe nicht gefunden"
	}
	if _, err := creator.CreateGroupBinding(id, workflowID, b.Role, b.Verb); err != nil {
		slog.Warn("workflows: failed to restore group binding on import", "workflow", workflowID, "group", id, "role", b.Role, "error", err)
		return "Rollenbindung der Gruppe „" + label + "“ nicht übernommen: " + err.Error()
	}
	return ""
}

func uniqueWorkflowName(name string, existing []Workflow) string {
	used := map[string]bool{}
	for _, wf := range existing {
		used[wf.Name] = true
	}
	if !used[name] {
		return name
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s (%d)", name, i)
		if !used[candidate] {
			return candidate
		}
	}
}

// Update überschreibt Name und Definition eines Workflows — in
// "stopped"/"paused" (§22.3 Punkt 2 / Kapitel 12 Teil 1,
// docs/END-GOAL-FEATURES.md §12.3c: "PUT /api/v1/workflows/{id} …
// §22.3 Punkt 2 einlösen"; Teil 3 §12.3c erweitert das ausdrücklich um
// "paused") UND jetzt auch "started" (Nutzerwunsch 2026-07-26: im
// Flow-Editor einen LAUFENDEN Workflow "wie eine Gruppe" betreten,
// Nodes hinzufügen/verschieben/verbinden, dann "im Workflow
// speichern"). Das ursprüngliche Sicherheitsargument ("kein
// Umschreiben der Definition unter noch laufenden Prozessen, die die
// alte Definition ausführen") gilt für eine BELIEBIGE neue Definition
// — hier ist der Aufrufer (ui/graph/flow-canvas.ts
// #saveRunningWorkflowFromLiveTopology) aber bewusst auf "erfasse den
// AKTUELL laufenden Stand als neue Definition" beschränkt: die neue
// Definition kann per Konstruktion nie von dem abweichen, was gerade
// läuft, es gibt also keinen Inkonsistenz-Fall. Sie wirkt erst beim
// NÄCHSTEN Start/Neustart — die laufenden Prozesse selbst bleiben
// unberührt. "starting"/"failed" bleiben weiterhin gesperrt (zu
// transiente/unklare Zustände für diese Garantie).
func (s *Service) Update(id, name string, def Definition) (Workflow, error) {
	if err := validate(def); err != nil {
		return Workflow{}, err
	}
	def = pruneRoleGroups(withStandbyRedundancy(def))
	// Kap. 146: unter Zeilensperre nur Name und Definition ändern — ein ganzer Put überschrieb eine gleichzeitige
	// Übernahme oder einen Rollen-Neustart mit dem vorher gelesenen Stand.
	var wasStarted, topologyChanged bool
	wf, err := s.store.Mutate(id, func(w *Workflow) error {
		if w.Status != StatusStopped && w.Status != StatusPaused && w.Status != StatusStarted {
			return ErrNotStopped
		}
		// Revision 0: Aufrufer ohne Angabe, keine Prüfung.
		if def.Revision != 0 && def.Revision != w.Definition.revision() {
			return ErrStaleDefinition
		}
		wasStarted = w.Status == StatusStarted
		if wasStarted && w.Definition.Settings.Isolated != def.Settings.Isolated {
			return fmt.Errorf("%w: die MXL-Abschottung lässt sich nur am gestoppten Workflow ändern", ErrValidation)
		}
		topologyChanged = roleTopologyChanged(w.Definition, def)
		def.Revision = w.Definition.revision() + 1
		w.Name, w.Definition = name, def
		return nil
	})
	if err != nil {
		return Workflow{}, err
	}
	// Bugfix 2026-07-26 (Nutzer-Fund: "Mixer merkt sich nach Stop/Start
	// immer noch die Sources"): ein gespeicherter Rollen-Zustand gehört
	// zur ALTEN Topologie (Rollen-Positionen/Verkabelung, s. state.go
	// senderAliasPrefix-Doku) — best effort, kein Abbruch des im Kern
	// bereits erfolgreichen Updates, falls das Leeren selbst fehlschlägt.
	s.clearUnrestoredWorkflow(id)
	if wasStarted {
		// Laufender Workflow: Rollen/Positionen sind per Konstruktion
		// unverändert (Live-Stand als Definition) — Zustand nicht
		// verwerfen, sondern jetzt frisch erfassen (Nutzerfund
		// 2026-10-14: Quellen vergaßen ihr Testbild nach "Im Workflow
		// speichern", weil das Leeren hier den Stop-Snapshot ersetzte).
		go s.pinRoleState(wf) // HTTP pro Rolle: PUT nicht blockieren
	} else if !topologyChanged {
		// Nur Name/Zeitplan/Beschreibung o. Ae. geaendert: der gesicherte Zustand bleibt gueltig (Nutzerfund 2026-11-09).
	} else if err := s.store.ClearRoleState(id); err != nil {
		slog.Warn("workflows: failed to clear role state after update", "workflow", id, "error", err)
	}
	s.publish(wf)
	return wf, nil
}

// roleTopologyChanged: aendern sich Rollen (Name/Typ) oder Verbindungen? Nur dann gehoert ein gesicherter Rollen-Zustand
// zur alten Topologie (s. Update); Name, Zeitplan, Titel, Format usw. machen ihn nicht ungueltig.
func roleTopologyChanged(a, b Definition) bool {
	key := func(d Definition) []string {
		var k []string
		for _, r := range d.Roles {
			k = append(k, "R\x00"+r.Name+"\x00"+r.NodeType)
		}
		for _, c := range d.Connections {
			k = append(k, "C\x00"+c.FromRole+"\x00"+c.FromSender+"\x00"+c.ToRole+"\x00"+c.ToReceiver)
		}
		sort.Strings(k)
		return k
	}
	ka, kb := key(a), key(b)
	if len(ka) != len(kb) {
		return true
	}
	for i := range ka {
		if ka[i] != kb[i] {
			return true
		}
	}
	return false
}

// Start provisioniert alle Rollen eines Workflows (lokal oder remote,
// s. Launcher) und verkabelt sie gemäß Verbindungs-Template, sobald sie
// in der NMOS-Registry erscheinen. Läuft im Hintergrund weiter, nachdem
// Start() zurückkehrt — der Aufrufer sieht sofort den Zwischenzustand
// "starting" und kann per GET /api/v1/workflows/{id} (oder SSE) den
// weiteren Fortschritt beobachten. Das hält den HTTP-Handler kurz, auch
// wenn reale GStreamer-Pipelines mehrere Sekunden zum Hochfahren
// brauchen.
//
// Aus "paused" aufgerufen ist das gleichbedeutend mit "Resume" (Kapitel
// 12 Teil 3, §12.3c: "Resume = normaler Start, inkl. D7-Teil-2-
// Vorprüfung") — kein eigener Resume()-Pfad nötig, da Pause() dieselben
// Prozesse wie Stop() beendet (s. Pause-Doku) und ein Neustart daher
// ohnehin identisch zu einem regulären Start abläuft.
func (s *Service) Start(ctx context.Context, id string) error {
	wf, err := s.store.Get(id)
	if err != nil {
		return err
	}
	if wf.Status != StatusStopped && wf.Status != StatusFailed && wf.Status != StatusPaused {
		return ErrNotStopped
	}

	// D8 Teil 2 (ARCHITECTURE.md §15.1 Punkt 2): Latenzbudget-Preflight
	// VOR jeder Provisionierung (noch kein StatusStarting, noch kein
	// einziger Node gestartet) — reine Berechnung auf Definition+Katalog,
	// kein I/O nötig, deshalb synchron statt in runStart (anders als die
	// eigentliche Host-Platzierung, die auf Live-Telemetrie wartet).
	if err := checkLatencyBudget(wf.Definition, s.launcher.Catalog()); err != nil {
		return err
	}
	// D8 Teil 3 (ARCHITECTURE.md §15.1 Punkt 3): zweiter, ebenfalls rein
	// auf Definition+Katalog rechnender Preflight — schlägt fehl, wenn
	// ein zu kurzer Pfad KEINEN delay-fähigen Node hat oder zwei Pfade
	// widersprüchliche Verzögerungen von derselben Rolle verlangen. Der
	// eigentliche Plan wird hier verworfen (nur die Fehlerprüfung zählt)
	// und in runStart erneut berechnet, nachdem die Rollen registriert
	// sind (dort werden die setOutputDelay-Methodenaufrufe angewendet).
	if _, err := computeDelayPlan(wf.Definition, s.launcher.Catalog()); err != nil {
		return err
	}
	// Kap. 103: genutzte MXL-Domains müssen angelegt sein (Abbruch vor dem ersten Node).
	if err := s.ensureOwnDomain(wf); err != nil {
		return err
	}
	if err := s.checkDomains(domainDef(wf)); err != nil {
		return err
	}
	// D13 (ARCHITECTURE.md §6.1 Erweiterung 2026-07-10): I/O-Karten-Port-
	// Claim als DRITTER Preflight, gleiche Position/Begründung wie die
	// beiden Latenz-Prüfungen oben (VOR StatusStarting) — anders als
	// jene beiden ist das kein reiner Definition+Katalog-Check, sondern
	// mutiert bereits echten, geteilten Zustand (Postgres-Zeilen in
	// io_port_claims), deshalb synchron und mit Rollback bei Teilfehler
	// (s. claimIOPortsForStart-Doku), nicht erst in runStart.
	ioAssignments, err := s.claimIOPortsForStart(wf)
	if err != nil {
		// Belegt ein gleichzeitiger Start den letzten Port, ist „läuft bereits“ die zutreffende Meldung.
		if cur, getErr := s.store.Get(id); getErr == nil && cur.Status != wf.Status {
			return ErrNotStopped
		}
		return err
	}

	// Aus „failed“ laufen u. U. noch Instanzen des gescheiterten Versuchs: sie bleiben in der Runtime, bis runStart sie
	// beendet hat (sonst doppelte Nodes mit gleicher NMOS-ID, Review 2026-12-23 F6).
	if _, err := s.opBegin(opStart, id, triggerOf(ctx)); err != nil {
		if s.ioPorts != nil {
			s.releaseAssignments(wf.ID, ioAssignments)
		}
		return err
	}
	wf, err = s.store.Mutate(id, func(w *Workflow) error {
		if w.Status != StatusStopped && w.Status != StatusFailed && w.Status != StatusPaused {
			return ErrNotStopped
		}
		if w.Status != StatusFailed || w.Runtime == nil {
			w.Runtime = map[string]RoleRuntime{}
		}
		w.Status, w.Error = StatusStarting, ""
		return nil
	})
	if err != nil {
		if s.ioPorts != nil {
			s.releaseAssignments(wf.ID, ioAssignments)
		}
		s.opEnd(id, operations.Failed, err.Error())
		return err
	}
	s.runOpen(wf, triggerOf(ctx))
	s.publish(wf)

	runCtx, finish := s.trackRun(wf.ID)
	// Kap. 151: ein Start ist unter einer Kennung in den Logs zu finden (Orchestrator und Host-Agent).
	traced := tracing.Ensure(ctx)
	runCtx = tracing.WithTrace(runCtx, tracing.TraceID(traced), tracing.SpanID(traced))
	safego.Go("workflows.runStart", func() {
		defer finish()
		began := time.Now()
		log := slog.With("trace_id", tracing.TraceID(traced), "workflow", wf.ID)
		log.Info("workflows: start begins", "roles", len(wf.Definition.Roles))
		s.runStart(runCtx, wf, ioAssignments)
		result, reason := "aborted", ""
		if cur, err := s.store.Get(wf.ID); err == nil {
			switch cur.Status {
			case StatusStarted:
				result = "ok"
			case StatusFailed:
				result, reason = "failed", cur.Error
			}
			for role, rt := range cur.Runtime {
				log.Info("workflows: start role", "role", role, "instance_id", rt.InstanceID, "host_id", rt.HostID)
			}
		}
		switch result {
		case "ok":
			s.opEnd(wf.ID, operations.Done, "")
		case "failed":
			s.opEnd(wf.ID, operations.Failed, reason)
		default:
			s.opEnd(wf.ID, operations.Interrupted, "abgebrochen")
		}
		opsmetrics.Operation("start", result, began)
		log.Info("workflows: start ends", "result", result, "reason", reason, "duration", time.Since(began).String())
	})
	return nil
}

// persistSchedule schreibt die LastFiredAt-Markierungen des Schedulers
// über Store.UpdateSchedules — bewusst **kein** Get()+Put() des ganzen
// Workflows: runStart/runStop/rewireAfterRestart laufen als
// Hintergrund-Goroutinen und schreiben über mehrere Sekunden hinweg
// wiederholt den *gesamten*, zu ihrem eigenen Start erfassten wf-Stand
// zurück — ein zwischenzeitliches Get()+Put() hier würde von einem
// SPÄTEREN dieser Blind-Overwrite-Puts wieder verworfen (live gefunden
// 2026-07-18, docs/decisions.md: ein "once"-Schedule feuerte dadurch
// dreimal). UpdateSchedules ändert nur den definition.schedules-Pfad im
// JSONB-Blob und kollidiert daher nie mit einem parallelen Put(), das
// status/runtime/error schreibt.
func (s *Service) persistSchedule(wf Workflow) error {
	if err := s.store.UpdateSchedules(wf.ID, wf.Definition.Schedules); err != nil {
		return err
	}
	current, err := s.store.Get(wf.ID)
	if err != nil {
		return err
	}
	s.publish(current)
	return nil
}

// claimIOPortsForStart (ARCHITECTURE.md §6.1 Erweiterung 2026-07-10,
// UMSETZUNG.md D13) reserviert atomar einen physischen I/O-Port für
// jede Rolle mit Role.RequiredIOPort, BEVOR irgendetwas provisioniert
// wird — "harte Bedingungen (Port frei?) werden vor weichen (CPU-Trend)
// geprüft", wörtlich aus §6.1. Anders als die CPU/RAM-Platzierung
// (SelectHost, Nachtrag 99: "der Start soll immer gelingen") gibt es
// hier keinen weichen Fallback: findet auch nur eine solche Rolle
// keinen passenden freien Port, werden alle in DIESEM Aufruf bereits
// erfolgreichen Claims sofort wieder freigegeben und der gesamte Start
// ehrlich abgelehnt (kein Teil-Start mit einer unbedienbaren Rolle).
// Liefert (nil, nil), wenn keine Rolle einen Port braucht — der
// bestehende Erfolgspfad ohne I/O-Karten bleibt dadurch unverändert.
func (s *Service) claimIOPortsForStart(wf Workflow) (map[string]ioPortAssignment, error) {
	needsPorts := false
	for _, role := range wf.Definition.Roles {
		if role.RequiredIOPort != nil {
			needsPorts = true
			break
		}
	}
	if !needsPorts {
		return nil, nil
	}
	if s.ioPorts == nil {
		return nil, fmt.Errorf("%w: workflow needs an I/O port but no I/O port inventory is configured on this orchestrator", ErrValidation)
	}

	assignments := map[string]ioPortAssignment{}
	for _, role := range wf.Definition.Roles {
		if role.RequiredIOPort == nil {
			continue
		}
		hostID, portID, ok, err := s.ioPorts.Claim(role.RequiredIOPort.CardType, role.RequiredIOPort.Direction, role.HostID, wf.ID, role.Name, "")
		if err != nil {
			s.releaseAssignments(wf.ID, assignments)
			return nil, fmt.Errorf("workflows: claim io port for role %q: %w", role.Name, err)
		}
		if !ok {
			s.releaseAssignments(wf.ID, assignments)
			if role.HostID != "" {
				return nil, fmt.Errorf("%w: role %q needs a free %s/%s port on host %q, none available (no silent fallback to another host)", ErrValidation, role.Name, role.RequiredIOPort.CardType, role.RequiredIOPort.Direction, role.HostID)
			}
			return nil, fmt.Errorf("%w: role %q needs a free %s/%s port, none available on any host", ErrValidation, role.Name, role.RequiredIOPort.CardType, role.RequiredIOPort.Direction)
		}
		assignments[role.Name] = ioPortAssignment{HostID: hostID, PortID: portID}
	}
	return assignments, nil
}

// releaseAssignments gibt genau die Ports frei, die dieser Aufruf belegt hat. Nicht nach (Workflow, Rolle): das
// träfe auch die Belegung eines gleichzeitigen, erfolgreichen Starts (Kap. 146).
func (s *Service) releaseAssignments(workflowID string, assignments map[string]ioPortAssignment) {
	for role, a := range assignments {
		if err := s.ioPorts.ReleasePort(a.HostID, a.PortID); err != nil {
			slog.Warn("workflows: rollback: release io port claim failed", "workflow", workflowID, "role", role, "error", err)
		}
	}
}

// runStart führt die eigentliche Provisionierung aus (Hintergrund-
// Goroutine, s. Start()). Fehler bei einzelnen Rollen werden gesammelt
// statt beim ersten Fehler abzubrechen (gleiches Muster wie
// snapshots.Service.Apply) — der Workflow landet dann in "failed" mit
// einer verständlichen Fehlermeldung, bereits gestartete Rollen bleiben
// **absichtlich laufen** (kein automatisches Rollback: ein Teil-Start ist
// im Zweifel nützlicher als ein sofortiger Stopp mitten in der
// Provisionierung, und die Rollen sind über den Workflow jederzeit per
// Stop() gebündelt wieder zu beenden).
//
// Host-Platzierung (Nachtrag 99, löst die vormals harte checkResources-
// Vorbedingung ab): pro Rolle, IN Reihenfolge von Definition.Roles
// (damit mehrere Rollen DESSELBEN Starts sich gegenseitig als
// Affinitäts-/Redundanz-Nachbarn sehen, nicht nur bereits laufende
// andere Workflows), s.resources.SelectHost() aufrufen statt role.HostID
// ungeprüft zu verwenden — der Start soll laut Vorgabe IMMER gelingen,
// nur eben ggf. anderswo als in der Definition eingetragen. s.resources
// darf nil sein (z. B. Tests ohne verdrahtete Placement-Engine) — dann
// bleibt role.HostID unverändert wie vor Nachtrag 99.
//
// ioAssignments (D13, s. claimIOPortsForStart) überschreibt für Rollen
// mit Role.RequiredIOPort den SelectHost-Aufruf komplett — der Host
// steht durch den bereits erfolgreichen Port-Claim in Start() fest,
// eine zusätzliche, davon unabhängige CPU/RAM-basierte Umplatzierung
// hier würde den gerade erst geclaimten Port auf dem falschen Host
// zurücklassen.
func (s *Service) runStart(runCtx context.Context, wf Workflow, ioAssignments map[string]ioPortAssignment) {
	s.markSavedRolesUnrestored(wf.ID)
	ctx, cancel := context.WithTimeout(runCtx, registrationTimeout.Load())
	defer cancel()
	// aborted: Stop während des Starts. Die bisher gestarteten Rollen festhalten (Stop beendet sie), nichts Weiteres tun.
	aborted := func() bool {
		if runCtx.Err() == nil {
			return false
		}
		if err := s.saveStart(wf); err != nil {
			slog.Warn("workflows: failed to persist aborted start", "id", wf.ID, "error", err)
		}
		return true
	}
	if err := s.stopStrays(wf); err != nil {
		s.fail(wf, err.Error())
		return
	}
	if len(wf.Runtime) > 0 {
		s.opStep(wf.ID, "Reste früherer Versuche beenden")
		if err := s.stopLeftovers(&wf); err != nil {
			s.fail(wf, err.Error())
			return
		}
		if err := s.saveStart(wf); err != nil {
			slog.Warn("workflows: failed to persist cleanup before start", "id", wf.ID, "error", err)
		}
		s.publish(wf)
	}

	// Kapitel 15 (docs/END-GOAL-FEATURES.md §15.3c): Workflow-Settings
	// wie das Programm-Format wandern als extraEnv in jeden lokalen
	// Rollen-Start (s. launcher.Launcher.Start-Doku zur Remote-
	// Einschränkung). Leer = nicht gesetzt, Node behält ihren eigenen
	// Default — kein OMP_WIDTH/OMP_HEIGHT/OMP_FRAMERATE_* für Workflows
	// ohne Settings. Nutzt seit 2026-09-11 dieselbe formatExtraEnv()
	// wie Role.Format (s. Settings.ProgramFormat-Doku in types.go) —
	// liefert damit erstmals auch die Framerate mit, nicht nur die
	// Auflösung.
	extraEnv := map[string]string{}
	for k, v := range formatExtraEnv(wf.Definition.Settings.ProgramFormat) {
		extraEnv[k] = v
	}

	// Nachtrag 99: Ausgangs-Belegung aus ALLEN ANDEREN Workflows (jetzt
	// laufend + Scheduler-Forecast) — einmal pro Start gebaut, dann
	// unten pro Rolle um die bereits IN DIESEM Start aufgelösten
	// Geschwister-Rollen ergänzt (s. Merge unten), damit z. B. zwei
	// Rollen mit derselben RedundancyGroup im selben Start sich
	// gegenseitig ausweichen, nicht nur bereits laufenden Workflows.
	occ := s.buildOccupancy(time.Now())

	fixedHosts := map[string]string{}
	for name, a := range ioAssignments {
		fixedHosts[name] = a.HostID
	}
	var placer *startPlacer
	if s.resources != nil {
		placer = s.newStartPlacer(wf.Definition, fixedHosts, occ)
	}

	pending := map[string]string{} // roleName -> instanceID, noch nicht in der Registry gesehen
	for _, role := range wf.Definition.Roles {
		s.opStep(wf.ID, "Rolle starten: "+role.Name)
		if aborted() {
			return
		}
		resolvedHostID := role.HostID
		var placementReason string
		var claimedPortID string
		if assignment, ok := ioAssignments[role.Name]; ok {
			// D13: der Host steht bereits per I/O-Port-Claim fest (harte
			// Bedingung) — SelectHost (weiche CPU/RAM-Heuristik) bekommt
			// hier bewusst kein Mitspracherecht, s. runStart-Doku.
			resolvedHostID = assignment.HostID
			claimedPortID = assignment.PortID
			if placer != nil {
				placer.record(role.Name, resolvedHostID)
			}
		} else if placer != nil {
			result := placer.place(role, occ)
			resolvedHostID = result.HostID
			placementReason = result.Reason
		}

		// Nutzerwunsch 2026-07-28: role.Format überschreibt (pro Rolle,
		// nicht workflow-weit) OMP_WIDTH/OMP_HEIGHT aus der Programm-
		// Auflösung oben plus neu OMP_FRAMERATE_NUM/OMP_FRAMERATE_DEN;
		// role.MixerLevels (Nutzerwunsch 2026-08-14) setzt zusätzlich
		// OMP_ME_LEVELS — s. roleExtraEnv-Doku zur Begründung der neuen
		// statt mutierten Map.
		roleEnv := roleExtraEnv(extraEnv, role)
		roleEnv = s.withRoleHooks(roleEnv, wf.Definition, role)
		roleEnv = s.withRoleDomain(roleEnv, domainDef(wf), domainRole(wf, role))
		roleEnv = withRoleSeed(roleEnv, wf.ID, role.Name)
		if id := tracing.TraceID(runCtx); id != "" {
			roleEnv[launcher.TraceEnvKey] = id // nimmt der Launcher wieder heraus und gibt es dem Host-Agent mit
		}
		// D13-Fix (2026-08-20, s. ioPortExtraEnv-Doku): der geclaimte
		// physische Port muss an die Instanz weitergereicht werden, sonst
		// startet sie immer mit ihrem eingebauten device-number-Default.
		if portEnv := IoPortExtraEnv(role.RequiredIOPort, claimedPortID); portEnv != nil {
			merged := make(map[string]string, len(roleEnv)+len(portEnv))
			for k, v := range roleEnv {
				merged[k] = v
			}
			for k, v := range portEnv {
				merged[k] = v
			}
			roleEnv = merged
		}

		inst, err := s.launcher.StartLabeled(role.NodeType, "", resolvedHostID, role.Name, roleEnv)
		if err != nil {
			s.fail(wf, fmt.Sprintf("role %s: start failed: %v", role.Name, err))
			return
		}
		if _, claimed := ioAssignments[role.Name]; claimed && s.ioPorts != nil {
			// Rein für Anzeigezwecke (s. IOPortClaimer.UpdateInstanceID-
			// Doku) — ein Fehler hier ist kein Startabbruch (der Claim
			// selbst besteht bereits, nur sein Instanz-ID-Anzeigefeld
			// bliebe leer).
			if err := s.ioPorts.UpdateInstanceID(wf.ID, role.Name, inst.ID); err != nil {
				slog.Warn("workflows: update io port claim instance id failed", "workflow", wf.ID, "role", role.Name, "error", err)
			}
		}
		wf.Runtime[role.Name] = RoleRuntime{InstanceID: inst.ID, HostID: resolvedHostID}
		pending[role.Name] = inst.ID
		for _, l := range splitMXLLinks(roleLinks(wf.Definition, s.catalogEntries()), hostsOfRuntime(wf)) {
			if l.A == role.Name || l.B == role.Name {
				slog.Warn("workflows: MXL-Verbindung über zwei Hosts geplant", "workflow", wf.ID, "from", l.A, "to", l.B)
			}
		}
		if placementReason != "" && resolvedHostID != role.HostID {
			slog.Info("workflows: role placed on a different host than preferred",
				"workflow", wf.ID, "role", role.Name, "preferredHostId", role.HostID,
				"resolvedHostId", resolvedHostID, "reason", placementReason)
		}
		// Geschwister-Rollen DESSELBEN Starts als Nachbarn sichtbar
		// machen, bevor die nächste Rolle aufgelöst wird (s. Doku oben).
		if role.AffinityGroup != "" {
			occ.AffinityGroupHosts[role.AffinityGroup] = append(occ.AffinityGroupHosts[role.AffinityGroup], resolvedHostID)
		}
		if role.RedundancyGroup != "" {
			occ.RedundancyGroupHosts[role.RedundancyGroup] = append(occ.RedundancyGroupHosts[role.RedundancyGroup], resolvedHostID)
		}

		// ARCHITECTURE.md §24.1, UMSETZUNG.md C16: Control-Plane-Rollen
		// (s. RegisterControlPlaneType) bekommen sofort eine Workflow-
		// gescopte VerbOperate-Bindung auf ihre eigene Instanz-ID —
		// best effort wie der Zwischenstand unten: ein Fehler hier
		// bricht den Workflow-Start nicht ab (die Instanz läuft bereits
		// und ist über den bisherigen Direktpfad weiter erreichbar,
		// s. docs/decisions.md Nachtrag 81/C16 zur Migration), sie kann
		// sich nur ohne Bindung kein Service-Token holen.
		if s.authz != nil && s.IsControlPlaneNodeType(role.NodeType) {
			if _, err := s.authz.Create(inst.ID, wf.ID, authz.AnyNode, authz.VerbOperate); err != nil {
				slog.Warn("workflows: failed to provision service-token role binding",
					"workflow", wf.ID, "role", role.Name, "instance", inst.ID, "error", err)
			}
		}
	}
	// Zwischenstand best effort persistieren (Runtime-Instanz-IDs sichtbar,
	// während awaitRegistration unten noch läuft) — der Endzustand wird in
	// jedem Fall weiter unten nochmal geschrieben, ein Fehler hier ist
	// daher nicht fatal.
	if err := s.saveStart(wf); err != nil {
		slog.Warn("workflows: failed to persist intermediate state", "id", wf.ID, "error", err)
	}

	s.opStep(wf.ID, "auf Anmeldung der Nodes warten")
	if err := s.awaitRegistration(ctx, wf, pending); err != nil {
		if !aborted() {
			s.fail(wf, err.Error())
		}
		return
	}

	s.opStep(wf.ID, "verbinden")
	s.restoreDynamicPorts(wf)
	for _, conn := range wf.Definition.Connections {
		fromNode, ok := s.nodeForRole(wf, conn.FromRole)
		if !ok {
			s.fail(wf, fmt.Sprintf("connection %s -> %s: role %s not registered", conn.FromRole, conn.ToRole, conn.FromRole))
			return
		}
		toNode, ok := s.nodeForRole(wf, conn.ToRole)
		if !ok {
			s.fail(wf, fmt.Sprintf("connection %s -> %s: role %s not registered", conn.FromRole, conn.ToRole, conn.ToRole))
			return
		}
		if err := s.applyConnection(ctx, conn, fromNode, toNode, roleNodeType(wf, conn.ToRole)); err != nil {
			s.fail(wf, err.Error())
			return
		}
	}

	s.refreshLiveStandbyInputs(wf, "") // Kapitel 109: Live-Standby bekommt dieselben Eingänge wie seine Primärrolle
	// D8 Teil 3 (ARCHITECTURE.md §15.1 Punkt 3): Plan erneut berechnen
	// (Start() hat ihn bereits als Preflight validiert, hier nur noch
	// angewendet) und per setOutputDelay auf die jetzt registrierten
	// Rollen anwenden — VOR dem ersten produzierten Frame, damit kein
	// Delay-loser Anfangsabschnitt entsteht.
	s.applyDelayPlan(ctx, wf)
	s.applySync(ctx, wf) // Kapitel 129: gemeinsame Vorhaltezeit vor dem ersten Bild

	if aborted() {
		return
	}
	wf.Status = StatusStarted
	wf.Error = ""
	wf.UpdatedAt = time.Now()
	if err := s.saveStart(wf); err != nil {
		slog.Warn("workflows: failed to persist started state", "id", wf.ID, "error", err)
	}
	s.publish(wf)

	// Bugfix 2026-07-26 (Nachtrag 91 Punkt 4): den beim letzten Stop/
	// Pause erfassten Bedienzustand (PGM/PST, DSK/PIP-Quelle o. Ä.)
	// wiederherstellen — sonst würde der Crosspoint erst durch das
	// nächste manuelle Umschalten wieder auf den vorherigen Stand
	// zurückkehren.
	s.opStep(wf.ID, "Zustand wiederherstellen")
	s.restoreRoleState(wf)
	// Kapitel 88: dauerhaft zugeordnete Workflow-Eingänge schalten (nach dem Rollenzustand, der die angehefteten
	// Quellen des Mischers sonst überschreiben würde).
	s.applyFeeds(ctx, wf)
}

// awaitRegistration pollt den Node-Bestand, bis für jede Rolle ein Node
// mit passender InstanceID erscheint, und trägt dessen Node-ID in
// wf.Runtime ein.
//
// **UI-Flackern behoben (Nutzerfund 2026-09-03):** "die einzelnen Nodes
// tauchen kurz im Flow-Editor im Host-Fenster selbst auf und werden dann
// erst in den Workflow-Node geschoben". Root Cause: bis hierhin trug
// diese Funktion jede aufgelöste `NodeID` nur im LOKALEN `wf`-Wert
// dieser Goroutine nach — sichtbar für Store/SSE-Abonnenten erst am
// Ende von `runStart` (nach der `for`-Schleife hier), also erst NACHDEM
// ALLE Rollen registriert sind. Der Flow-Editor bekommt aber pro
// gestarteter Instanz sofort ein eigenes `"node.added"`-SSE-Event (löst
// `#fetchAndRender()` aus, sobald die Instanz sich bei der NMOS-Registry
// anmeldet) — zu diesem frühen Zeitpunkt zeigt `GET /api/v1/workflows`
// für diese Rolle noch KEINE `NodeID`, `#allWorkflowMemberNodeIds()`
// (ui/graph/flow-canvas.ts) filtert den Node deshalb noch nicht aus der
// Root-Kachelliste heraus — er erscheint kurz einzeln, bis das
// EINE, abschließende `"workflow.updated"`-Event nach der kompletten
// Registrierung ALLER Rollen eintrifft. Bei mehreren Rollen (dem
// Normalfall) kann das mehrere Sekunden dauern, nicht nur einen
// Frame. Fix: JEDE einzeln aufgelöste Rollen-`NodeID` sofort persistieren
// UND publizieren (`s.store.UpdateRuntime`/`s.publish`, dieselben
// Aufrufe, die `runStart` selbst am Ende ohnehin schon macht — hier nur
// zusätzlich PRO Rolle statt nur einmal am Schluss) — der Flow-Editor
// bekommt die Bindung dadurch spätestens einen `registrationPollInterval`
// (300ms) nach dem `node.added`-Event derselben Instanz, statt erst nach
// der gesamten restlichen Rollen-Registrierung.
func (s *Service) awaitRegistration(ctx context.Context, wf Workflow, pending map[string]string) error {
	ticker := time.NewTicker(registrationPollInterval.Load())
	defer ticker.Stop()

	for {
		for role, instanceID := range pending {
			if node, ok := findByInstanceID(s.nodes.List(), instanceID); ok {
				rt := wf.Runtime[role]
				rt.NodeID = node.ID
				wf.Runtime[role] = rt
				delete(pending, role)
				if _, err := s.setRole(wf.ID, role, instanceID, rt); err != nil {
					slog.Warn("workflows: failed to persist incremental role registration", "id", wf.ID, "role", role, "error", err)
				}
				s.publish(wf)
			}
		}
		if len(pending) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			missing := make([]string, 0, len(pending))
			for role := range pending {
				missing = append(missing, role)
			}
			return fmt.Errorf("timed out waiting for registration of role(s): %v", missing)
		case <-ticker.C:
		}
	}
}

// awaitFreshRegistration wartet auf eine Registrierung von instanceID,
// deren Node-ID sich von excludeNodeID unterscheidet — anders als
// awaitRegistration (das für den Workflow-Start passt: dort existiert
// vorher garantiert keine Registrierung) für den Neustart-Fall
// (rewireAfterRestart), wo die alte Registrierung des per SIGKILL
// beendeten Prozesses noch bis zu ihrem Heartbeat-Timeout sichtbar sein
// kann, während der neu gestartete Prozess sich bereits unter einer
// neuen Node-ID anmeldet. excludeNodeID darf leer sein (Rolle hatte
// noch keine aufgelöste Node-ID) — dann zählt jede Registrierung.
func (s *Service) awaitFreshRegistration(ctx context.Context, instanceID, excludeNodeID string) (registry.NodeView, error) {
	ticker := time.NewTicker(registrationPollInterval.Load())
	defer ticker.Stop()

	for {
		// Bewusst nicht findByInstanceID (das liefert nur den *ersten*
		// Treffer zurück): solange die alte Registrierung noch nicht
		// abgelaufen ist, stünde die für immer an erster Stelle und
		// awaitFreshRegistration würde nie über sie hinauskommen — hier
		// muss über *alle* Knoten mit passender InstanceID gesucht
		// werden, bis einer mit einer anderen ID als excludeNodeID dabei
		// ist.
		for _, n := range s.nodes.List() {
			if n.InstanceID == instanceID && n.ID != excludeNodeID {
				return n, nil
			}
		}
		select {
		case <-ctx.Done():
			return registry.NodeView{}, fmt.Errorf("timed out waiting for fresh registration of instance %s", instanceID)
		case <-ticker.C:
		}
	}
}

// restartedSettle: so lange wird bei gleicher Node-ID ohne prüfbare Node-API
// gewartet, bevor die Registrierung als die des neuen Prozesses gilt (ein
// Registry-Poll dauert registry.PollInterval = 2 s).
const restartedSettle = 3 * time.Second

// awaitRestartedRegistration wartet nach einem automatischen Neustart von
// instanceID auf die Registrierung des NEUEN Prozesses. Zwei Fälle:
//
//   - Node-ID anders als previousNodeID (Start ohne Rollen-Seed): wie
//     awaitFreshRegistration.
//   - Node-ID gleich (Rollen-Seed, s. withRoleSeed): die Registry zeigt unter
//     derselben ID erst noch den Eintrag des toten Prozesses. Der neue Prozess
//     lauscht auf einem neuen Port — der Eintrag gilt als frisch, sobald seine
//     Node-API antwortet (der tote Prozess antwortet nicht mehr). Ohne
//     Node-API-Adresse wird restartedSettle abgewartet.
func (s *Service) awaitRestartedRegistration(ctx context.Context, instanceID, previousNodeID string) (registry.NodeView, error) {
	ticker := time.NewTicker(registrationPollInterval.Load())
	defer ticker.Stop()
	started := time.Now()

	for {
		for _, n := range s.nodes.List() {
			if n.InstanceID != instanceID {
				continue
			}
			if n.ID != previousNodeID {
				return n, nil
			}
			if n.APIBaseURL == "" {
				if time.Since(started) >= restartedSettle {
					return n, nil
				}
				continue
			}
			if s.nodeAPIAnswers(ctx, n.APIBaseURL) {
				return n, nil
			}
		}
		select {
		case <-ctx.Done():
			return registry.NodeView{}, fmt.Errorf("timed out waiting for registration of restarted instance %s", instanceID)
		case <-ticker.C:
		}
	}
}

// nodeAPIAnswers meldet, ob hinter base ein Prozess HTTP spricht (jede
// Antwort zählt, auch 401/404 — es geht nur um "lebt dort jemand").
func (s *Service) nodeAPIAnswers(ctx context.Context, base string) bool {
	client := s.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	pctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, base+"/descriptor.json", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()
	return true
}

// InstanceRestarted implementiert launcher.RestartObserver (K7-Teil-1,
// docs/END-GOAL-FEATURES.md §7.3a/§7.6): der Launcher ruft dies auf,
// sobald er eine abgestürzte Instanz automatisch in derselben Instanz-ID
// neu gestartet hat. Generalisiert den bisher nur an Start() gebundenen
// node.added-Glue (runStart oben) auf "eine erwartete Rolle eines
// laufenden Workflows ist nach einem Neustart wieder da": wartet erneut
// auf ihre Registrierung und wendet alle Connections neu an, die diese
// Rolle betreffen. Läuft im Hintergrund — der Launcher darf auf diesen
// Aufruf nicht warten müssen.
func (s *Service) InstanceRestarted(instanceID string) {
	safego.Go("workflows.rewireAfterRestart", func() { s.rewireAfterRestart(instanceID) })
}

func (s *Service) rewireAfterRestart(instanceID string) {
	wfs, err := s.store.List()
	if err != nil {
		slog.Warn("workflows: rewireAfterRestart: list failed", "error", err)
		return
	}
	var workflowID, role string
	for _, wf := range wfs {
		if wf.Status != StatusStarted {
			continue
		}
		for r, rt := range wf.Runtime {
			if rt.InstanceID == instanceID {
				workflowID, role = wf.ID, r
				break
			}
		}
		if workflowID != "" {
			break
		}
	}
	if workflowID == "" {
		// Instanz gehört zu keinem laufenden Workflow (z. B. ein direkt
		// über den Katalog gestarteter Node) — nichts zu verkabeln, der
		// Launcher-eigene Neustart genügt.
		return
	}

	// Frisch laden statt der List()-Kopie weiterzuverwenden: zwischen dem
	// Auffinden oben und hier könnte der Workflow bereits gestoppt worden
	// sein.
	wf, err := s.store.Get(workflowID)
	if err != nil || wf.Status != StatusStarted {
		return
	}

	// Der neu gestartete Node ist leer. Seinen zuletzt gesicherten Stand halten (statehold.go): die periodische
	// Sicherung darf ihn nicht mit dem leeren überschreiben; eingespielt wird er nur auf Bedienerentscheidung.
	if s.setStateHold(workflowID, role, true) {
		slog.Warn("workflows: role restarted after a crash, keeping its last saved state until restored or discarded", "workflow", workflowID, "role", role)
	}

	// Nicht awaitRegistration (das nimmt jede Registrierung mit
	// passender InstanceID, auch eine schon vor dem Absturz bestehende)
	// — ein per SIGKILL beendeter Prozess bekommt keine Chance, sich
	// selbst abzumelden, seine alte NMOS-Registrierung kann also noch
	// eine ganze Weile (Heartbeat-Timeout) neben der neuen sichtbar
	// bleiben. awaitFreshRegistration wartet gezielt auf eine Node-ID,
	// die sich von der zuletzt bekannten unterscheidet — live per
	// kill -9 verifiziert: ohne diese Unterscheidung blieb die
	// Verbindung auf den (kurz danach verschwindenden) toten Sender der
	// alten Registrierung stehen, statt auf den neuen umzuschwenken.
	//
	// Rollen mit Rollen-Seed (withRoleSeed, seit 2026-08-10 jede über runStart/
	// runRestartRole gestartete Rolle) melden sich nach dem Neustart aber unter
	// DERSELBEN Node-ID wieder an — eine reine "andere ID"-Prüfung liefe dort
	// immer in den Timeout und die Rolle bliebe unverkabelt. Deshalb
	// awaitRestartedRegistration: andere ID ODER gleiche ID, deren Node-API
	// (neuer Prozess, neuer Port) tatsächlich antwortet.
	previousNodeID := wf.Runtime[role].NodeID
	ctx, cancel := context.WithTimeout(context.Background(), registrationTimeout.Load())
	node, err := s.awaitRestartedRegistration(ctx, instanceID, previousNodeID)
	cancel()
	if err != nil {
		slog.Warn("workflows: rewireAfterRestart: registration timed out", "workflow", wf.ID, "role", role, "error", err)
		return
	}

	// Live gefunden (K7 Teil 4, Hot-Standby-Live-Test): awaitFreshRegistration
	// oben kann mehrere Sekunden dauern — in dieser Zeit kann ein NEUERES
	// Ereignis für dieselbe Rolle bereits gewonnen haben, z. B. eine
	// promoteStandby-Übernahme (failover.go) auf eine ANDERE Instanz.
	fresh, ok := s.stillBacks(workflowID, role, instanceID)
	if !ok {
		return
	}
	wf = fresh

	rt := wf.Runtime[role]
	rt.NodeID = node.ID
	wf.Runtime[role] = rt

	for _, conn := range wf.Definition.Connections {
		if conn.FromRole != role && conn.ToRole != role {
			continue
		}

		// Zweite, PRO VERBINDUNG wiederholte Prüfung — live gefunden
		// (Hot-Standby-Live-Test): die vorige applyConnection-Anwendung
		// dieser selben Schleife (z. B. waitForCrosspointInput) kann selbst
		// bis zu ~10-20s bis zu ihrem eigenen Timeout blockieren. Ein reiner
		// Check VOR der Schleife (oben) reicht deshalb NICHT — ohne diesen
		// zweiten Check würde eine WÄHREND der Schleife (nicht nur davor)
		// eintreffende Standby-Übernahme übersehen, und die NÄCHSTE
		// Connection dieser Schleife (hier: "active"->"view") würde trotzdem
		// real gepatcht — mit dem längst toten Sender der überholten
		// Primär-Instanz. Live reproduziert: `view`s Receiver wurde nach
		// einer bereits erfolgreichen Standby-Übernahme fälschlich wieder
		// auf den verschwundenen Sender der ursprünglichen (gecrashten)
		// Instanz zurückgepatcht, weil genau dieser Zwischen-Check fehlte.
		if _, ok := s.stillBacks(workflowID, role, instanceID); !ok {
			slog.Info("workflows: rewireAfterRestart: role superseded mid-reconnect, aborting remaining connections",
				"workflow", wf.ID, "role", role, "instance", instanceID)
			return
		}

		fromNode, ok := s.nodeForRole(wf, conn.FromRole)
		if !ok {
			slog.Warn("workflows: rewireAfterRestart: sender role not ready", "workflow", wf.ID, "connection", conn)
			continue
		}
		toNode, ok := s.nodeForRole(wf, conn.ToRole)
		if !ok {
			slog.Warn("workflows: rewireAfterRestart: receiver role not ready", "workflow", wf.ID, "connection", conn)
			continue
		}
		connectCtx, connectCancel := context.WithTimeout(context.Background(), registrationTimeout.Load())
		err := s.applyConnection(connectCtx, conn, fromNode, toNode, roleNodeType(wf, conn.ToRole))
		connectCancel()
		if err != nil {
			slog.Warn("workflows: rewireAfterRestart: reconnect failed", "workflow", wf.ID, "connection", conn, "error", err)
		}
	}

	// Maßgebliche, letzte Prüfung unmittelbar vor dem Persistieren — deckt
	// das letzte kurze Zeitfenster nach der letzten Connection ab (s.
	// stillBacks-Doku: dieselbe Frage wird an mehreren Stellen dieser
	// Funktion neu gestellt, da jede der potenziell langsamen I/O-Operation
	// dazwischen eine neuere Übernahme unsichtbar verpassen könnte).
	final, ok := s.stillBacks(workflowID, role, instanceID)
	if !ok {
		slog.Info("workflows: rewireAfterRestart: role superseded by a newer event, dropping stale rewiring",
			"workflow", wf.ID, "role", role, "instance", instanceID)
		return
	}
	wf = final
	if saved, err := s.setRole(wf.ID, role, instanceID, rt); err == nil {
		wf = saved
	} else {
		slog.Warn("workflows: rewireAfterRestart: persist failed", "workflow", wf.ID, "error", err)
	}
	s.publish(wf)
	s.refreshLiveStandbyInputs(wf, role)
	slog.Info("workflows: rewired role after automatic restart", "workflow", wf.ID, "role", role, "instance", instanceID)
	s.autoRestoreAfterCrash(wf.ID, role, roleNodeType(wf, role))
}

// stillBacks lädt den Workflow frisch nach und meldet, ob role dort
// weiterhin (Status "started" vorausgesetzt) GENAU von instanceID erfüllt
// wird — wiederverwendet an mehreren Stellen in rewireAfterRestart, die
// über potenziell langsames I/O hinweg (Registrierungs-Warten,
// Connection-Anwendung) wiederholt dieselbe Frage stellen müssen: "gilt
// das, was ich gerade tue, noch, oder hat mich eine neuere Übernahme
// (K7 Teil 4, promoteStandby) oder ein noch neuerer Restart bereits
// überholt?" (s. Live-Fund-Dokumentation dort).
func (s *Service) stillBacks(workflowID, role, instanceID string) (Workflow, bool) {
	wf, err := s.store.Get(workflowID)
	if err != nil || wf.Status != StatusStarted || wf.Runtime[role].InstanceID != instanceID {
		return Workflow{}, false
	}
	return wf, true
}

// RestartRole startet die Instanz EINER Rolle eines bereits laufenden
// Workflows neu, optional mit einem neuen `role.Format` und/oder neuer
// `role.MixerLevels` — Nutzerwunsch 2026-07-29 ("scaler hat immer noch
// keine Auswahl im Property-Editor für Format"): der Property-Editor
// eines laufenden Nodes (generisches Panel, `flow-canvas.ts`, für
// Node-Typen ohne eigenes UI-Bundle wie `omp-scaler`/`omp-source`) zeigte
// bisher nur readonly-Parameter — ein neues Zielformat ließ sich nur über
// den (nur bei gestopptem Workflow erreichbaren) grafischen
// Rollen-Designer setzen. Statt einer echten Live-Rekonfiguration der
// laufenden MXL-Ausgangs-Flow (deutlich riskanter, gleiche Bug-Kategorie
// wie die frühere `swap_input_resolution`-Baustelle, s. `UMSETZUNG.md`)
// startet dies nur die EINE betroffene Rolle neu — der Rest des
// Workflows läuft unterbrechungsfrei weiter, exakt der vom
// Projektinhaber gewählte Ansatz. Persistiert die Änderung(en) sofort
// synchron (sichtbar auch falls der Neustart selbst fehlschlägt); der
// eigentliche Stop/Start/Reconnect läuft danach asynchron im Hintergrund
// (`runRestartRole`), gleiches Muster wie `Start()`/`Stop()` — ein
// synchroner Handler würde sonst bis zu `registrationTimeout` blockieren.
//
// mixerLevels (Nutzerwunsch 2026-08-24, "im laufenden Betrieb im
// property panel, mit restart aber reconnect aller zuvor aufgelegten
// quellen"): dasselbe Restart+Reconnect-Muster wie Format, für
// `omp-video-mixer-me`s Ebenenzahl (role.MixerLevels, s.
// role-designer.ts/OMP_ME_LEVELS-Doku in main.rs). *int statt int, weil
// nil (Feld fehlt im Request) von 0 (explizit auf Node-Default
// zurücksetzen) unterscheidbar bleiben muss — das omp-video-mixer-me-
// eigene UI-Bundle setzt nur mixerLevels, die generische Format-Sektion
// im Property-Panel nur format; keiner der beiden Restart-Buttons darf
// das jeweils andere Feld des laufenden Workflows stillschweigend
// zurücksetzen.
func (s *Service) RestartRole(ctx context.Context, id, roleName, format string, mixerLevels *int) error {
	wf, err := s.store.Get(id)
	if err != nil {
		return err
	}
	if wf.Status != StatusStarted {
		return ErrNotRunning
	}
	roleIdx := -1
	for i, r := range wf.Definition.Roles {
		if r.Name == roleName {
			roleIdx = i
			break
		}
	}
	if roleIdx == -1 {
		return fmt.Errorf("%w: role %q not found", ErrValidation, roleName)
	}
	if format != "" {
		if _, ok := standardFormats[format]; !ok {
			return fmt.Errorf("%w: unknown format %q (not one of %v)", ErrValidation, format, StandardFormatNames())
		}
	}
	if mixerLevels != nil && (*mixerLevels < 0 || *mixerLevels > 8) {
		return fmt.Errorf("%w: mixerLevels must be between 0 (Node-Standard) and 8, got %d", ErrValidation, *mixerLevels)
	}

	op, err := s.opBegin(opRestart, id, "manual")
	if err != nil {
		return err
	}
	s.opStepID(op, "Rolle neu starten: "+roleName)
	wf, err = s.store.Mutate(id, func(w *Workflow) error {
		if w.Status != StatusStarted {
			return ErrNotRunning
		}
		w.Definition.Revision = w.Definition.revision() + 1
		for i := range w.Definition.Roles {
			if w.Definition.Roles[i].Name != roleName {
				continue
			}
			w.Definition.Roles[i].Format = format
			if mixerLevels != nil {
				w.Definition.Roles[i].MixerLevels = *mixerLevels
			}
		}
		return nil
	})
	if err != nil {
		s.opEndID(id, op, operations.Failed, err.Error())
		return err
	}
	s.publish(wf)

	runCtx, finish := s.trackRun(wf.ID)
	safego.Go("workflows.runRestartRole", func() {
		defer finish()
		s.runRestartRole(runCtx, wf, roleName)
		switch cur, err := s.store.Get(wf.ID); {
		case runCtx.Err() != nil:
			s.opEndID(wf.ID, op, operations.Interrupted, "abgebrochen")
		case err == nil && cur.Runtime[roleName].InstanceID != "" && cur.Runtime[roleName].InstanceID != wf.Runtime[roleName].InstanceID:
			s.opEndID(wf.ID, op, operations.Done, "")
		default:
			s.opEndID(wf.ID, op, operations.Failed, "Rolle "+roleName+" wurde nicht neu gestartet")
		}
	})
	return nil
}

// runRestartRole führt den eigentlichen Neustart aus RestartRole aus:
// alte Instanz stoppen, neue mit dem (bereits in wf.Definition
// persistierten) Format starten, auf ihre Registrierung warten und alle
// Connections neu anwenden, die diese Rolle betreffen — letzteres
// dieselbe Logik wie `rewireAfterRestart` nach einem Crash-Neustart,
// hier nur bewusst statt reaktiv ausgelöst. Best effort: Fehler landen
// im Log statt die Rolle über `fail()` in einen Workflow-weiten
// "failed"-Zustand zu versetzen — ein einzelner Rollen-Neustart, der
// nicht klappt, soll die übrigen, weiterlaufenden Rollen nicht als
// Kollateralschaden mit reißen.
func (s *Service) runRestartRole(runCtx context.Context, wf Workflow, roleName string) {
	role, ok := roleByName(wf, roleName)
	if !ok {
		return
	}

	// Node-eigenen Betriebszustand VOR dem Stop erfassen (Nutzerfund
	// 2026-08-24: ein RestartRole-Neustart — Format- oder Ebenenwechsel
	// im Property-Panel — verlor bislang jeden Node-internen Zustand
	// außerhalb der IS-05-Verkabelung, z. B. omp-video-mixer-mes
	// Crosspoint-Routing oder omp-multiviewer-customs Pip-Layout: der
	// Reconnect-Block unten stellt nur wieder her, WELCHE Quellen
	// verbunden sind, nicht den Node-internen Zustand). Identisches
	// Capture/Restore-Muster wie `executeMigration` (migration.go) und
	// `promoteStandby` (failover.go) — beide nutzen bereits denselben,
	// für genau diesen Zweck gebauten Mechanismus (state.go, Nachtrag 91:
	// GET/POST /state mit Sender-ID-Alias-Auflösung, Fallback auf
	// generische Parameter für Node-Typen ohne eigene /state-Route). Der
	// Crash-Neustart-Pfad (rewireAfterRestart) bleibt bewusst
	// unverändert außen vor — RestartRole ist ein gezielter, vom
	// Bedienenden ausgelöster Neustart, kein Reaktion auf einen
	// tatsächlichen Absturz (dort wäre der zuletzt erfasste Zustand ggf.
	// selbst schon der Grund des Absturzes).
	senderToAlias := s.buildSenderAliasIndex(wf)
	s.captureOneRoleState(wf, roleName, senderToAlias)
	s.markUnrestored(wf.ID, roleName)

	if oldRuntime, hadOld := wf.Runtime[roleName]; hadOld && oldRuntime.InstanceID != "" {
		if err := s.launcher.Stop(oldRuntime.InstanceID); err != nil {
			slog.Warn("workflows: RestartRole: stop old instance failed", "workflow", wf.ID, "role", roleName, "error", err)
		}
		// Root-Cause-Fix (Nutzerfund 2026-09-24, s. runStop-Doku): sonst
		// bleibt die Service-Token-Bindung der alten Instanz verwaist
		// liegen, bis irgendwann der ganze Workflow gelöscht wird.
		if s.authz != nil {
			if err := s.authz.DeleteInstanceBinding(oldRuntime.InstanceID, wf.ID); err != nil {
				slog.Warn("workflows: RestartRole: failed to clean up old instance role binding", "workflow", wf.ID, "role", roleName, "instance", oldRuntime.InstanceID, "error", err)
			}
		}
	}

	extraEnv := map[string]string{}
	for k, v := range formatExtraEnv(wf.Definition.Settings.ProgramFormat) {
		extraEnv[k] = v
	}
	// S. runStart-Aufrufstelle/roleExtraEnv-Doku: role.Format +
	// role.MixerLevels (Nutzerwunsch 2026-08-14) additiv gemergt.
	roleEnv := roleExtraEnv(extraEnv, role)
	roleEnv = s.withRoleHooks(roleEnv, wf.Definition, role)
	roleEnv = s.withRoleDomain(roleEnv, domainDef(wf), domainRole(wf, role))
	roleEnv = withRoleSeed(roleEnv, wf.ID, role.Name)

	resolvedHostID := role.HostID
	if s.resources != nil {
		occ := s.buildOccupancy(time.Now())
		peer, hasPeer := peerHost(wf, roleLinks(wf.Definition, s.catalogEntries()), roleName)
		old, hadOld := wf.Runtime[roleName]
		preferred, local := restartPlace(role.HostID, old, hadOld, peer, hasPeer)
		resolvedHostID = ""
		if !local {
			resolvedHostID = s.resources.SelectHost(placement.PlacementRequest{
				NodeType:        role.NodeType,
				PreferredHostID: preferred,
				AffinityGroup:   role.AffinityGroup,
				RedundancyGroup: role.RedundancyGroup,
			}, occ).HostID
		}
		if hasPeer && resolvedHostID != peer {
			slog.Warn("workflows: RestartRole: MXL-Gegenstelle liegt auf einem anderen Host als der neue Platz", "workflow", wf.ID, "role", roleName, "peerHost", peer, "newHost", resolvedHostID)
		}
	}

	// oldRuntime wurde oben bereits gestoppt (s. Aufruf von
	// s.launcher.Stop), bevor withRoleSeed denselben Seed für die neue
	// Instanz vergibt — anders als bei executeMigration (migration.go),
	// wo die alte Instanz während des Starts der neuen bewusst
	// weiterläuft und ein stabiler Seed daher zwei gleichzeitig lebende
	// NMOS-Nodes mit identischer ID erzeugen würde (deshalb dort bewusst
	// kein withRoleSeed).
	if runCtx.Err() != nil {
		return // inzwischen gestoppt: nichts Neues starten
	}
	// I/O-Karte: die neue Instanz muss auf den reservierten Port (und dessen Host) zeigen (Review 2026-12-23 F11).
	if role.RequiredIOPort != nil && s.ioPorts != nil {
		if hostID, portID, found, err := s.ioPorts.GetClaim(wf.ID, roleName); err != nil {
			slog.Warn("workflows: RestartRole: read io port claim failed", "workflow", wf.ID, "role", roleName, "error", err)
		} else if found {
			resolvedHostID = hostID
			merged := map[string]string{}
			for k, v := range roleEnv {
				merged[k] = v
			}
			for k, v := range IoPortExtraEnv(role.RequiredIOPort, portID) {
				merged[k] = v
			}
			roleEnv = merged
		}
	}
	inst, err := s.launcher.StartLabeled(role.NodeType, "", resolvedHostID, role.Name, roleEnv)
	if err != nil {
		slog.Warn("workflows: RestartRole: start failed", "workflow", wf.ID, "role", roleName, "error", err)
		return
	}
	previousID := wf.Runtime[roleName].InstanceID
	if fresh, err := s.store.Get(wf.ID); err == nil {
		previousID = fresh.Runtime[roleName].InstanceID
	}
	// Spiegelbildlich zu runStart: die neue Instanz braucht ihre eigene
	// Service-Token-Bindung, sonst verliert ein neugestarteter Control-
	// Plane-Node (s. RegisterControlPlaneType) nach RestartRole seinen Zugriff
	// auf den generischen Proxy (die alte Bindung wurde oben gerade gezielt
	// entfernt, sie zeigte auf die jetzt gestoppte Instanz-ID).
	if s.authz != nil && s.IsControlPlaneNodeType(role.NodeType) {
		if _, err := s.authz.Create(inst.ID, wf.ID, authz.AnyNode, authz.VerbOperate); err != nil {
			slog.Warn("workflows: RestartRole: failed to provision service-token role binding", "workflow", wf.ID, "role", roleName, "instance", inst.ID, "error", err)
		}
	}
	if saved, err := s.setRole(wf.ID, roleName, previousID, RoleRuntime{InstanceID: inst.ID, HostID: resolvedHostID}); err == nil {
		wf = saved
	} else {
		// Stop, Übernahme oder Umzug kam dazwischen: die neue Instanz gehört niemandem.
		if errors.Is(err, errSuperseded) {
			_ = s.launcher.Stop(inst.ID)
		}
		slog.Warn("workflows: RestartRole: persist intermediate state failed", "workflow", wf.ID, "role", roleName, "error", err)
		return
	}
	s.publish(wf)

	ctx, cancel := context.WithTimeout(runCtx, registrationTimeout.Load())
	defer cancel()
	if err := s.awaitRegistration(ctx, wf, map[string]string{roleName: inst.ID}); err != nil {
		slog.Warn("workflows: RestartRole: registration timed out", "workflow", wf.ID, "role", roleName, "error", err)
		return
	}

	// Erfassten Zustand auf die neue Instanz übertragen — nach der
	// Registrierung (restoreOneRoleState braucht die aufgelöste NodeID
	// über s.nodeForRole), vor dem Reconnect-Block unten, identische
	// Reihenfolge wie executeMigration (s. Doku oben).
	if saved, err := s.store.GetRoleState(wf.ID); err != nil {
		slog.Warn("workflows: RestartRole: load role state failed", "workflow", wf.ID, "role", roleName, "error", err)
	} else if raw, ok := saved[roleName]; ok {
		if err := s.restoreOneRoleState(wf, roleName, raw); err != nil {
			slog.Warn("workflows: RestartRole: state restore failed", "workflow", wf.ID, "role", roleName, "error", err)
		}
	}

	for _, conn := range wf.Definition.Connections {
		if conn.FromRole != roleName && conn.ToRole != roleName {
			continue
		}
		fromNode, ok := s.nodeForRole(wf, conn.FromRole)
		if !ok {
			slog.Warn("workflows: RestartRole: sender role not ready", "workflow", wf.ID, "connection", conn)
			continue
		}
		toNode, ok := s.nodeForRole(wf, conn.ToRole)
		if !ok {
			slog.Warn("workflows: RestartRole: receiver role not ready", "workflow", wf.ID, "connection", conn)
			continue
		}
		connectCtx, connectCancel := context.WithTimeout(context.Background(), registrationTimeout.Load())
		err := s.applyConnection(connectCtx, conn, fromNode, toNode, roleNodeType(wf, conn.ToRole))
		connectCancel()
		if err != nil {
			slog.Warn("workflows: RestartRole: reconnect failed", "workflow", wf.ID, "connection", conn, "error", err)
		}
	}

	if runCtx.Err() != nil {
		return // Stop läuft: nicht den alten Zustand zurückschreiben
	}
	if fresh, err := s.store.Get(wf.ID); err == nil {
		wf = fresh
	}
	s.publish(wf)
	s.refreshLiveStandbyInputs(wf, roleName)
	slog.Info("workflows: restarted role", "workflow", wf.ID, "role", roleName, "instance", inst.ID)
}

func roleByName(wf Workflow, roleName string) (Role, bool) {
	for _, r := range wf.Definition.Roles {
		if r.Name == roleName {
			return r, true
		}
	}
	return Role{}, false
}

// waitForCrosspointInput pollt param auf dem Zielnode, bis senderID
// unter dessen automatisch entdeckten Eingängen erscheint — s.
// crosspointMethod-Doku oben zum Grund. Gleiches Poll-Muster wie
// awaitRegistration (registrationPollInterval), gebunden an den vom
// Aufrufer übergebenen ctx (in runStart/rewireAfterRestart bereits mit
// registrationTimeout budgetiert).
func (s *Service) waitForCrosspointInput(ctx context.Context, baseURL, param, senderID string) error {
	ticker := time.NewTicker(registrationPollInterval.Load())
	defer ticker.Stop()

	for {
		if raw, err := s.methods.GetParam(ctx, baseURL, param); err == nil {
			var inputs []struct {
				SenderID string `json:"senderId"`
			}
			if json.Unmarshal(raw, &inputs) == nil {
				for _, in := range inputs {
					if in.SenderID == senderID {
						return nil
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for sender %s to appear in %s/params/%s", senderID, baseURL, param)
		case <-ticker.C:
		}
	}
}

// formatVideo/formatAudio sind die IS-04 flow.Format-Werte, wie sie
// registry.SenderView.Format/ReceiverView.Format direkt aus der Registry
// übernehmen (s. registry/client.go buildSnapshot) — hier nur benannt,
// um sie in findSenders format-bewusster Auswahl unten nicht als
// magische Strings zu wiederholen.
const (
	formatVideo = "urn:x-nmos:format:video"
	formatAudio = "urn:x-nmos:format:audio"
)

// applyConnection löst eine einzelne Workflow-Connection auf: ein echter
// IS-05 Connect, falls die Zielrolle einen IS-04-Receiver hat (Standard-
// fall, z. B. omp-viewer); sonst ein Crosspoint-Methodenaufruf, falls der
// Zielrollen-Node-Typ in crosspointByNodeType bekannt ist (s.
// Connection-Doku in types.go); sonst ein verständlicher Fehler statt
// eines stillen No-Op.
//
// **Live-Bug gefunden 2026-07-29 (Nutzerreport "Scaler erzeugt keinen
// Output-Stream"):** Der Sender wurde bisher VOR dem Receiver aufgelöst,
// ohne dessen Format zu kennen — der leere-Label-Fallback in findSender
// nahm deshalb blind `node.Senders[0]`. Für eine Rolle mit mehreren
// Sendern unterschiedlichen Formats (z. B. `omp-source`: Video- UND
// Audio-Sender seit dem Audio-Companion-Pattern, `[[project_c21_live_mxl_
// playlist_item_done]]`) landete eine unbeschriftete Connection
// registrierungsreihenfolge-abhängig auch mal auf dem Audio-Sender, selbst
// wenn die Zielrolle (hier `omp-scaler`) nur einen Video-Receiver hat.
// Live reproduziert: `omp-scaler` bekam per IS-05-PATCH die `flow_id`
// von `src`s Audio-Sender zugewiesen, `MxlVideoInput::new` scheiterte
// erwartungsgemäß an `flow_def: frame_width fehlt` (Audio-Flow-Def hat
// kein `frame_width`) — die Pipeline baute nie auf, kein Output-Stream.
// Fix: Receiver zuerst auflösen (sein Format steht direkt am Resource,
// s. registry/types.go), dann den Sender bevorzugt auf dasselbe Format
// filtern — nur bei explizitem `FromSender`-Label unverändert (Label
// schlägt Format-Präferenz). Der Crosspoint-Zweig bekommt dieselbe
// Behandlung mit fest `formatVideo` (`crosspointByNodeType` enthält
// heute ausschließlich Video-Crosspoints, s. Map oben).
func (s *Service) applyConnection(ctx context.Context, conn Connection, fromNode, toNode registry.NodeView, toRoleNodeType string) error {
	// Ein Node meldet sich zuerst an, seine IS-04-Receiver/-Sender tauchen in der Registry erst nach und nach auf
	// (besonders bei dynamisch erzeugten Quellen/Zielen): auf die verlangten Ports warten statt sofort zu scheitern.
	fromNode, toNode = s.awaitPorts(ctx, conn, fromNode, toNode, toRoleNodeType)
	// Ausgangs-Anker (Kapitel 39.6, z. B. omp-playout-buffer) haben je Medienart einen Receiver: eine
	// Rollen-Verbindung ohne Port-Angabe verbindet jedes Format, für das der Sender der Quellrolle etwas hat
	// (Bild UND Ton) — der Rollen-Designer kennt keine Ports und soll den Ton nicht vergessen können.
	if conn.ToReceiver == "" && conn.FromSender == "" && len(toNode.Receivers) > 1 && s.isAnchorType(toRoleNodeType) {
		connected := 0
		for _, receiver := range toNode.Receivers {
			sender, ok := findSender(fromNode, "", receiver.Format)
			if !ok || sender.Format != receiver.Format {
				continue // die Quelle hat dieses Format nicht (z. B. reine Bildquelle)
			}
			if err := s.graph.Connect(ctx, sender.ID, receiver.ID); err != nil {
				return err
			}
			connected++
		}
		if connected == 0 {
			return fmt.Errorf("connection %s -> %s: role %s has no sender matching any receiver of %s", conn.FromRole, conn.ToRole, conn.FromRole, conn.ToRole)
		}
		return nil
	}
	if len(toNode.Receivers) > 0 {
		receiver, ok := pickReceiver(toNode, fromNode, conn)
		if !ok {
			return fmt.Errorf("connection %s -> %s: role %s has no receiver%s", conn.FromRole, conn.ToRole, conn.ToRole, labelSuffix(conn.ToReceiver))
		}
		sender, ok := findSender(fromNode, conn.FromSender, receiver.Format)
		if !ok {
			return fmt.Errorf("connection %s -> %s: role %s has no sender%s", conn.FromRole, conn.ToRole, conn.FromRole, labelSuffix(conn.FromSender))
		}
		return s.graph.Connect(ctx, sender.ID, receiver.ID)
	}

	if cp, ok := crosspointByNodeType[toRoleNodeType]; ok {
		sender, ok := findSender(fromNode, conn.FromSender, formatVideo)
		if !ok {
			return fmt.Errorf("connection %s -> %s: role %s has no sender%s", conn.FromRole, conn.ToRole, conn.FromRole, labelSuffix(conn.FromSender))
		}
		if toNode.APIBaseURL == "" {
			return fmt.Errorf("connection %s -> %s: role %s has no reachable api endpoint", conn.FromRole, conn.ToRole, conn.ToRole)
		}
		if err := s.waitForCrosspointInput(ctx, toNode.APIBaseURL, cp.InputsParam, sender.ID); err != nil {
			return fmt.Errorf("connection %s -> %s: %w", conn.FromRole, conn.ToRole, err)
		}
		return s.methods.Invoke(ctx, toNode.APIBaseURL, cp.Method, map[string]any{cp.Arg: sender.ID})
	}

	return fmt.Errorf("connection %s -> %s: role %s (%s) has neither a receiver nor a known crosspoint method", conn.FromRole, conn.ToRole, conn.ToRole, toRoleNodeType)
}

// connectionPortsReady: ob die von der Connection verlangten Ports schon in der Registry stehen (Sender der Quelle,
// Receiver des Ziels; Letzterer entfällt bei Crosspoint-Typen ohne Receiver).
func connectionPortsReady(conn Connection, from, to registry.NodeView, toRoleNodeType string) bool {
	if _, ok := findSender(from, conn.FromSender, ""); !ok {
		return false
	}
	if _, crosspoint := crosspointByNodeType[toRoleNodeType]; crosspoint && len(to.Receivers) == 0 {
		return true
	}
	_, ok := findReceiver(to, conn.ToReceiver)
	return ok
}

// restoreDynamicPorts legt vor dem Verbinden die dynamisch erzeugten Ports (Viewer-Audiokanäle, Mischer-Kanäle/-Pods) wieder an:
// Der gespeicherte Rollenzustand erzeugt sie, wird sonst aber erst NACH den Verbindungen eingespielt — eine Kante auf einen
// solchen Port scheiterte dann mit "has no receiver". Pro Rolle ein einziger Versuch; der volle Restore (mit Wiederholungen)
// folgt am Ende von runStart und ist idempotent.
func (s *Service) restoreDynamicPorts(wf Workflow) {
	saved, err := s.store.GetRoleState(wf.ID)
	if err != nil || len(saved) == 0 {
		return
	}
	done := map[string]bool{}
	for _, conn := range wf.Definition.Connections {
		from, okFrom := s.nodeForRole(wf, conn.FromRole)
		to, okTo := s.nodeForRole(wf, conn.ToRole)
		if !okFrom || !okTo || connectionPortsReady(conn, from, to, roleNodeType(wf, conn.ToRole)) {
			continue
		}
		for _, role := range []string{conn.FromRole, conn.ToRole} {
			raw, has := saved[role]
			if !has || done[role] {
				continue
			}
			done[role] = true
			if err := s.restoreOneRoleStateTry(wf, role, raw, 1); err != nil {
				slog.Debug("workflows: early restore of dynamic ports failed", "workflow", wf.ID, "role", role, "error", err)
			}
		}
	}
}

// awaitPorts pollt (höchstens portWaitTimeout, oder bis ctx endet) die Registry, bis die von der Connection verlangten Ports
// existieren: Sender der Quellrolle (Label oder irgendeiner) und Receiver der Zielrolle (Label oder irgendeiner;
// entfällt bei Crosspoint-Typen). Liefert sonst den zuletzt gesehenen Stand zurück, der Fehler kommt dann aus applyConnection.
func (s *Service) awaitPorts(ctx context.Context, conn Connection, from, to registry.NodeView, toRoleNodeType string) (registry.NodeView, registry.NodeView) {
	ready := func(f, t registry.NodeView) bool { return connectionPortsReady(conn, f, t, toRoleNodeType) }
	if ready(from, to) {
		return from, to
	}
	deadline := time.After(portWaitTimeout.Load())
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return from, to
		case <-deadline:
			return from, to
		case <-ticker.C:
		}
		for _, n := range s.nodes.List() {
			switch n.ID {
			case from.ID:
				from = n
			case to.ID:
				to = n
			}
		}
		if ready(from, to) {
			return from, to
		}
	}
}

// isAnchorType: ob der Katalog den Node-Typ als Ausgangs-Anker (`anchor:true`) führt.
func (s *Service) isAnchorType(nodeType string) bool {
	if s.launcher == nil {
		return false
	}
	for _, e := range s.launcher.Catalog() {
		if e.Type == nodeType && e.Anchor {
			return true
		}
	}
	return false
}

// findSender wählt den Sender eines Nodes nach Label — leeres label
// bedeutet den bisherigen Kompatibilitäts-Fallback (erster Sender),
// jetzt zusätzlich format-bewusst: unter mehreren unbeschrifteten
// Sendern wird der erste GEWÄHLT, dessen Format zu preferFormat passt
// (leer = keine Präferenz, unverändertes Verhalten); passt keiner,
// bleibt der alte blinde Fallback (node.Senders[0]) — lieber eine
// zunächst falsch verkabelte, aber sichtbar fehlschlagende Connection
// als ein harter Fehler für Aufrufer, die (noch) kein Format kennen.
//
// Unter den format-passenden Sendern wird zusätzlich ein "Lowres"-
// Companion-Sender (`{label} Lowres`, einheitliche Namenskonvention in
// omp-source/omp-ograf/omp-player) übersprungen, solange ein
// gleich-formatiger Nicht-Lowres-Sender existiert: sonst würde eine
// unbeschriftete Connection lautlos auf dem 640×360-Vorschau-Companion
// statt dem Hauptsignal landen — kein Fehler, nur eine leise falsche
// Wahl, die schwerer auffällt als der ursprüngliche Bug (live gefunden,
// direkt im Anschluss an den Scaler-"kein Output"-Fix: unbeschriftetes
// src->scaler verband ohne dies auf `src Lowres` statt `src`).
func findSender(node registry.NodeView, label, preferFormat string) (registry.SenderView, bool) {
	if label == "" {
		if len(node.Senders) == 0 {
			return registry.SenderView{}, false
		}
		if preferFormat != "" {
			for _, sndr := range node.Senders {
				if sndr.Format == preferFormat && !isLowresCompanion(sndr.Label) {
					return sndr, true
				}
			}
			for _, sndr := range node.Senders {
				if sndr.Format == preferFormat {
					return sndr, true
				}
			}
		}
		return node.Senders[0], true
	}
	for _, sndr := range node.Senders {
		if sndr.Label == label {
			return sndr, true
		}
	}
	want := portName(label, node.Label)
	for _, sndr := range node.Senders {
		if portName(sndr.Label, node.Label) == want {
			return sndr, true
		}
	}
	return registry.SenderView{}, false
}

func isLowresCompanion(label string) bool {
	return strings.HasSuffix(label, "Lowres")
}

// findReceiver wählt den Receiver eines Nodes nach Label — analog
// findSender.
// pickReceiver wählt den Ziel-Receiver einer Verbindung. Mit ausdrücklicher Angabe gilt findReceiver. Ohne Angabe wird nicht
// blind der erste Receiver genommen (beim Viewer ist das der Zeitcode-Datenport — Bild und Ton landeten dort statt am
// Videoeingang, Lastfund 2026-11-12), sondern der erste, zu dem die Quelle einen Sender gleichen Formats hat; gibt es keinen,
// bleibt es beim bisherigen Verhalten (erster Receiver).
func pickReceiver(to, from registry.NodeView, conn Connection) (registry.ReceiverView, bool) {
	if conn.ToReceiver != "" || len(to.Receivers) == 0 {
		return findReceiver(to, conn.ToReceiver)
	}
	if conn.FromSender != "" {
		if snd, ok := findSender(from, conn.FromSender, ""); ok {
			for _, r := range to.Receivers {
				if r.Format == snd.Format {
					return r, true
				}
			}
		}
		return to.Receivers[0], true
	}
	for _, r := range to.Receivers {
		for _, snd := range from.Senders {
			if snd.Format == r.Format {
				return r, true
			}
		}
	}
	return to.Receivers[0], true
}

func findReceiver(node registry.NodeView, label string) (registry.ReceiverView, bool) {
	if label == "" {
		if len(node.Receivers) == 0 {
			return registry.ReceiverView{}, false
		}
		return node.Receivers[0], true
	}
	for _, r := range node.Receivers {
		if r.Label == label {
			return r, true
		}
	}
	want := portName(label, node.Label)
	for _, r := range node.Receivers {
		if portName(r.Label, node.Label) == want {
			return r, true
		}
	}
	return registry.ReceiverView{}, false
}

// instanceLabelPrefix: führender Node-Label-Teil mit Instanz-ID, z. B. "Viewer (7a38420d) " in "Viewer (7a38420d) Untertitel".
var instanceLabelPrefix = regexp.MustCompile(`^.*? \([0-9a-f]{6,}\) `)

// portName liefert den Port-Namen ohne das vorangestellte Node-Label. Port-Labels heißen "<Node-Label> <Port>", und das
// Node-Label trägt oft die Instanz-ID, die sich bei jedem Start ändert — ein gespeichertes Label einer früheren Instanz
// ("Viewer (7a38420d) Receiver 1") würde sonst nie mehr passen. Ohne erkennbares Präfix bleibt das Label unverändert.
func portName(label, nodeLabel string) string {
	if nodeLabel != "" && strings.HasPrefix(label, nodeLabel+" ") {
		return strings.TrimPrefix(label, nodeLabel+" ")
	}
	return instanceLabelPrefix.ReplaceAllString(label, "")
}

func labelSuffix(label string) string {
	if label == "" {
		return ""
	}
	return fmt.Sprintf(" labeled %q", label)
}

// roleNodeType liefert den Node-Typ einer Rolle aus der Workflow-
// Definition (statisch bekannt, unabhängig vom Laufzeitzustand).
func roleNodeType(wf Workflow, roleName string) string {
	for _, r := range wf.Definition.Roles {
		if r.Name == roleName {
			return r.NodeType
		}
	}
	return ""
}

func (s *Service) nodeForRole(wf Workflow, role string) (registry.NodeView, bool) {
	rt, ok := wf.Runtime[role]
	if !ok || rt.NodeID == "" {
		return registry.NodeView{}, false
	}
	for _, n := range s.nodes.List() {
		if n.ID == rt.NodeID {
			return n, true
		}
	}
	return registry.NodeView{}, false
}

// startRun ist ein laufender Start oder Rollen-Neustart.
type startRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// trackRun meldet einen Lauf an (vor dem Start der Goroutine aufrufen); `finish` meldet ihn ab.
func (s *Service) trackRun(workflowID string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	run := &startRun{cancel: cancel, done: make(chan struct{})}
	s.starts.Store(run, workflowID)
	return ctx, func() {
		s.starts.Delete(run)
		cancel()
		close(run.done)
	}
}

// abortRuns bricht die Läufe eines Workflows ab und wartet auf ihr Ende; true, wenn es welche gab.
func (s *Service) abortRuns(workflowID string) bool {
	var runs []*startRun
	s.starts.Range(func(k, v any) bool {
		if v.(string) == workflowID {
			runs = append(runs, k.(*startRun))
		}
		return true
	})
	for _, r := range runs {
		r.cancel()
		<-r.done
	}
	return len(runs) > 0
}

func (s *Service) fail(wf Workflow, reason string) {
	s.runClose(wf.ID, RunEndFailed)
	wf.Status = StatusFailed
	wf.Error = reason
	wf.UpdatedAt = time.Now()
	if err := s.saveStart(wf); err != nil {
		slog.Warn("workflows: failed to persist failed state", "id", wf.ID, "error", err)
	}
	slog.Warn("workflows: start failed", "id", wf.ID, "reason", reason)
	s.publish(wf)
}

// Stop beendet alle laufenden Rollen-Instanzen eines Workflows — auch
// aus dem Zustand "failed" heraus aufrufbar (ein teilgestarteter
// Workflow muss trotzdem gebündelt aufräumbar sein). Fehler beim Stoppen
// einzelner Rollen werden gesammelt, nicht abgebrochen (best effort,
// gleiches Muster wie beim Start).
//
// confirm ist die Stop-Sicherheitsabfrage (D7 Teil 2, ARCHITECTURE.md
// §6.2 Punkt 2): ist Definition.Settings.ConfirmStop gesetzt, verlangt
// Stop() confirm=true, sonst ErrConfirmationRequired (zweistufig — der
// Aufrufer/die UI zeigt dann eine Rückfrage und ruft mit confirm=true
// erneut auf). Ein zeitgesteuerter Stop (scheduler.go) ruft immer mit
// confirm=true auf — die Bestätigung ist beim Anlegen des Zeitplans
// bereits erfolgt.
func (s *Service) Stop(ctx context.Context, id string, confirm bool) error {
	return s.stopOrPause(ctx, id, confirm, StatusStopped)
}

// Pause beendet alle laufenden Rollen-Instanzen eines Workflows — exakt
// wie Stop() (Kapitel 12 Teil 3, §12.3c, wörtlich: "technisch stoppt
// pause dieselben Prozesse wie stop — der Unterschied ist Sichtbarkeit
// und Absicht"), landet aber in "paused" statt "stopped". Der Editor
// rendert einen pausierten Workflow weiterhin als benannten Rahmen mit
// Platzhalter-Kacheln (ui/graph/flow-canvas.ts), ein gestoppter
// verschwindet von der Canvas. confirm_stop gilt identisch (gleiche
// Ressourcen-Wirkung wie Stop, gleiche Rückfrage-Notwendigkeit).
func (s *Service) Pause(ctx context.Context, id string, confirm bool) error {
	return s.stopOrPause(ctx, id, confirm, StatusPaused)
}

func (s *Service) stopOrPause(ctx context.Context, id string, confirm bool, targetStatus string) error {
	wf, err := s.store.Get(id)
	if err != nil {
		return err
	}
	if wf.Status != StatusStarted && wf.Status != StatusFailed && wf.Status != StatusStarting {
		return ErrNotRunning
	}
	if wf.Definition.Settings.ConfirmStop && !confirm {
		return ErrConfirmationRequired
	}
	// Läuft der Start noch, erst abbrechen und abwarten: sonst startet er nach dem Stop (oder Löschen) weitere Rollen,
	// die dann niemandem mehr gehören.
	if s.abortRuns(id) {
		if wf, err = s.store.Get(id); err != nil {
			return err
		}
	}

	cause := RunEndManual
	if triggerOf(ctx) == RunSourceSchedule {
		cause = RunEndScheduled
	}
	s.stopCause.Store(wf.ID, cause)
	kind := opStop
	if targetStatus == StatusPaused {
		kind = opPause
	}
	if _, err := s.opBegin(kind, id, triggerOf(ctx)); err != nil {
		return err
	}
	wf, err = s.store.Mutate(id, func(w *Workflow) error {
		if w.Status != StatusStarted && w.Status != StatusFailed && w.Status != StatusStarting {
			return ErrNotRunning
		}
		w.Status = StatusStopping
		if targetStatus == StatusPaused {
			w.Status = StatusPausing
		}
		return nil
	})
	if err != nil {
		s.opEnd(id, operations.Failed, err.Error())
		return err
	}
	s.publish(wf)

	safego.Go("workflows.runStop", func() { s.runStop(wf, targetStatus) })
	return nil
}

func (s *Service) runStop(wf Workflow, targetStatus string) {
	if _, busy := s.stopping.LoadOrStore(wf.ID, struct{}{}); busy {
		return
	}
	defer s.stopping.Delete(wf.ID)
	kind := opStop
	if targetStatus == StatusPaused {
		kind = opPause
	}
	s.opResume(kind, wf.ID)
	defer func() {
		cur, err := s.store.Get(wf.ID)
		switch {
		case err == nil && cur.Status == targetStatus:
			s.opEnd(wf.ID, operations.Done, "")
		case err == nil && cur.Status == StatusFailed:
			s.opEnd(wf.ID, operations.Failed, cur.Error)
		default:
			s.opEnd(wf.ID, operations.Interrupted, "Stopp nicht abgeschlossen")
		}
	}()
	began := time.Now()
	defer func() {
		result := "failed"
		if cur, err := s.store.Get(wf.ID); err == nil && cur.Status == targetStatus {
			result = "ok"
		}
		opsmetrics.Operation("stop", result, began)
	}()
	// Bugfix 2026-07-26 (Nachtrag 91 Punkt 4): Bedienzustand jeder Rolle
	// erfassen, bevor ihr Prozess gestoppt wird — danach ist der Node
	// weg und hat nichts mehr zu befragen.
	s.opStep(wf.ID, "Zustand sichern")
	s.captureRoleState(wf)
	s.clearUnrestoredWorkflow(wf.ID)
	if err := s.stopJournaled(wf); err != nil {
		slog.Warn("workflows: stop: migration leftovers", "workflow", wf.ID, "error", err)
	}

	// D13 (ARCHITECTURE.md §6.1 Erweiterung 2026-07-10): I/O-Port-Claims
	// freigeben — über Definition.Roles statt nur wf.Runtime, damit auch
	// eine Rolle sauber aufgeräumt wird, deren Port bereits geclaimt,
	// deren Instanz-Start aber fehlgeschlagen war (s.
	// claimIOPortsForStart/runStart: ein solcher Workflow landet in
	// "failed", der Claim bliebe ohne diesen Schritt hier verwaist
	// liegen, bis Stop() ihn — wie jeden anderen teilgestarteten Workflow
	// auch — gebündelt aufräumt). Release() ist ein No-Op ohne Fehler,
	// wenn für eine Rolle nie ein Claim existierte.
	if s.ioPorts != nil {
		for _, role := range wf.Definition.Roles {
			if role.RequiredIOPort == nil {
				continue
			}
			if err := s.ioPorts.Release(wf.ID, role.Name); err != nil {
				slog.Warn("workflows: release io port claim failed", "workflow", wf.ID, "role", role.Name, "error", err)
			}
		}
	}

	// Root-Cause-Fix (Nutzerfund 2026-09-03, spiegelbildlich zu Nachtrag
	// 169s Start-Fund): `wf.Runtime` wurde bis hierhin erst NACH dieser
	// gesamten Schleife (`launcher.Stop` blockiert je Rolle, bis ihr
	// Prozess tatsächlich beendet ist, s. `launcher.stopLocal`) AUF
	// EINMAL für ALLE Rollen geleert und EIN abschließendes
	// `"workflow.updated"` publiziert. Eine früh in dieser Schleife
	// gestoppte Rolle war zu diesem Zeitpunkt schon Sekunden zuvor real
	// beendet und im Node-Graphen längst deregistriert — die zuletzt
	// gestoppte(n) Rolle(n) dagegen ggf. gerade erst, ihre Deregistrierung
	// (`registry.Poller`, eigener `"node.removed"`-Event) noch nicht
	// beim Flow-Editor angekommen. Räumte man ALLE Bindungen erst nach
	// der langsamsten Rolle gemeinsam weg, verlor eine bereits Sekunden
	// zuvor abgemeldete UND wieder frisch registrierte Rolle (Neustart
	// derselben Instanz o. Ä.) — unwahrscheinlich hier, aber der eigentlich
	// beobachtete Fall: die GERADE ERST gestoppten Rollen sind für den
	// kurzen Rest dieses Laufs weiterhin im Graphen sichtbar, aber schon
	// ungebunden, sobald IRGENDEINE andere Rolle (auch eine früher fertig
	// gewordene) den finalen Batch-Clear auslöst — exakt das gemeldete
	// Flackern. Fix: jede Rollen-Bindung sofort nach IHREM EIGENEN
	// `launcher.Stop()` entfernen+persistieren+publizieren, nicht erst am
	// Ende — dieselbe Inkremental-Logik wie beim Start (`awaitRegistration`).
	var errs []string
	for role, rt := range wf.Runtime {
		s.opStep(wf.ID, "Rolle stoppen: "+role)
		if rt.InstanceID != "" {
			// Eine Instanz, die es nicht mehr gibt (z. B. von Hand im laufenden Workflow gestoppt), ist beim Stoppen schon
			// erledigt — kein Grund, den ganzen Workflow auf „failed“ zu setzen (und damit löschen zu sperren).
			// Ebenso ein vorgemerkter Stop (Host nicht erreichbar): der Launcher holt ihn nach, sobald der Host
			// wieder da ist.
			if err := s.launcher.Stop(rt.InstanceID); errors.Is(err, launcher.ErrStopDeferred) {
				slog.Warn("workflows: stop deferred, host not reachable", "workflow", wf.ID, "role", role, "instance", rt.InstanceID)
			} else if err != nil && !errors.Is(err, launcher.ErrUnknownInstance) {
				errs = append(errs, fmt.Sprintf("role %s: %v", role, err))
			}
			// Root-Cause-Fix (Nutzerfund 2026-09-24): die Service-Token-
			// Bindung dieser Instanz (falls sie eine Control-Plane-Rolle
			// war, s. runStart) muss mit ihr sterben — sonst sammelt sich
			// bei jedem Start/Stop-Zyklus eine weitere verwaiste Bindung
			// an, die nur ein kompletter Workflow-Delete (DeleteByWorkflow)
			// je aufräumt. Best effort wie das Provisionieren in runStart.
			if s.authz != nil {
				if err := s.authz.DeleteInstanceBinding(rt.InstanceID, wf.ID); err != nil {
					slog.Warn("workflows: failed to clean up instance role binding", "workflow", wf.ID, "role", role, "instance", rt.InstanceID, "error", err)
				}
			}
			// Stößt den `registry.Store`-Snapshot (Node-Graph-Cache) sofort
			// statt erst nach bis zu `registry.PollInterval` (2s) an —
			// schließt den verbleibenden Rest der oben dokumentierten
			// Flacker-Lücke: `launcher.Stop()` wartet zwar, bis der Prozess
			// tatsächlich beendet ist, der interne Node-Snapshot hier
			// bräuchte ohne diesen Stoß trotzdem bis zu 2s, um die
			// (echte, beim Node-SDK-eigenen SIGTERM-Handler bereits
			// erfolgte) Abmeldung nachzuvollziehen. Best effort — ein
			// fehlender Poller (Tests) oder ein einzelner Poll-Fehlschlag
			// bricht den Stop selbst nicht ab, der reguläre Takt holt es
			// ohnehin nach.
			if s.registryPoller != nil {
				pollCtx, cancel := context.WithTimeout(context.Background(), registryPollNowTimeout)
				s.registryPoller.PollNow(pollCtx)
				cancel()
			}
		}
		delete(wf.Runtime, role)
		if _, err := s.store.Mutate(wf.ID, func(w *Workflow) error {
			if w.Runtime[role].InstanceID != rt.InstanceID {
				return errSuperseded
			}
			delete(w.Runtime, role)
			return nil
		}); err != nil {
			slog.Warn("workflows: failed to persist incremental role stop", "id", wf.ID, "role", role, "error", err)
		}
		s.publish(wf)
	}

	s.opStep(wf.ID, "aufräumen")
	s.cleanupOwnDomain(wf, false)

	if len(errs) > 0 {
		wf.Status = StatusFailed
		wf.Error = fmt.Sprintf("stop finished with errors: %v", errs)
	} else {
		wf.Status = targetStatus
		wf.Error = ""
	}
	wf.UpdatedAt = time.Now()
	if _, err := s.store.Mutate(wf.ID, func(w *Workflow) error {
		if w.Status != StatusStopping && w.Status != StatusPausing {
			return errSuperseded
		}
		w.Status, w.Error, w.Runtime = wf.Status, wf.Error, wf.Runtime
		return nil
	}); err != nil {
		slog.Warn("workflows: failed to persist stopped state", "id", wf.ID, "error", err)
	}
	reason := RunEndManual
	if c, ok := s.stopCause.LoadAndDelete(wf.ID); ok {
		reason = c.(string)
	}
	s.runClose(wf.ID, reason)
	s.publish(wf)
}

func (s *Service) publish(wf Workflow) {
	if s.events == nil {
		return
	}
	data, err := json.Marshal(wf)
	if err != nil {
		return
	}
	s.events.Broadcast(sse.Event{Type: "workflow.updated", Data: data})
}

func findByInstanceID(nodes []registry.NodeView, instanceID string) (registry.NodeView, bool) {
	for _, n := range nodes {
		if n.InstanceID == instanceID {
			return n, true
		}
	}
	return registry.NodeView{}, false
}

func validate(def Definition) error {
	if len(def.Roles) == 0 {
		return fmt.Errorf("%w: at least one role required", ErrValidation)
	}
	if def.Settings.ProgramFormat != "" {
		if _, ok := standardFormats[def.Settings.ProgramFormat]; !ok {
			return fmt.Errorf("%w: settings reference unknown format %q (not one of %v)", ErrValidation, def.Settings.ProgramFormat, StandardFormatNames())
		}
	}
	if err := validateHealing(def.Settings.Healing); err != nil {
		return err
	}
	if err := validateSync(def.Settings); err != nil {
		return err
	}
	if err := validateDomainNames(def); err != nil {
		return err
	}
	if err := validateRoleGroups(pruneRoleGroups(def)); err != nil {
		return err
	}
	nodeTypeByRole := map[string]string{}
	for _, r := range def.Roles {
		if r.Name == "" || r.NodeType == "" {
			return fmt.Errorf("%w: role name and nodeType required", ErrValidation)
		}
		if _, ok := nodeTypeByRole[r.Name]; ok {
			return fmt.Errorf("%w: duplicate role name %q", ErrValidation, r.Name)
		}
		if r.Format != "" {
			if _, ok := standardFormats[r.Format]; !ok {
				return fmt.Errorf("%w: role %q references unknown format %q (not one of %v)", ErrValidation, r.Name, r.Format, StandardFormatNames())
			}
		}
		if err := validateRoleEnv(r); err != nil {
			return fmt.Errorf("%w: %v", ErrValidation, err)
		}
		if r.RequiredIOPort != nil {
			if r.RequiredIOPort.CardType == "" {
				return fmt.Errorf("%w: role %q requiredIoPort needs a cardType", ErrValidation, r.Name)
			}
			if r.RequiredIOPort.Direction != "in" && r.RequiredIOPort.Direction != "out" && r.RequiredIOPort.Direction != "both" {
				return fmt.Errorf("%w: role %q requiredIoPort.direction must be \"in\", \"out\" or \"both\", got %q", ErrValidation, r.Name, r.RequiredIOPort.Direction)
			}
		}
		nodeTypeByRole[r.Name] = r.NodeType
	}
	// Crosspoint-Zielrollen (s. Connection-Doku in types.go) haben genau
	// einen aktiven Eingang — mehr als eine eingehende Connection wäre
	// eine unauflösbare Mehrdeutigkeit ("welcher Sender gewinnt beim
	// Start?"), anders als bei Receiver-Zielen, wo mehrere Connections
	// auf verschiedene Receiver-Labels durchaus gültig sind.
	crosspointTargets := map[string]bool{}
	for _, c := range def.Connections {
		if _, ok := nodeTypeByRole[c.FromRole]; !ok {
			return fmt.Errorf("%w: connection references unknown role %q", ErrValidation, c.FromRole)
		}
		if _, ok := nodeTypeByRole[c.ToRole]; !ok {
			return fmt.Errorf("%w: connection references unknown role %q", ErrValidation, c.ToRole)
		}
		if _, ok := crosspointByNodeType[nodeTypeByRole[c.ToRole]]; ok {
			if crosspointTargets[c.ToRole] {
				return fmt.Errorf("%w: role %q accepts at most one incoming connection (crosspoint target)", ErrValidation, c.ToRole)
			}
			crosspointTargets[c.ToRole] = true
		}
	}
	if err := validateInterface(def.Interface, nodeTypeByRole); err != nil {
		return err
	}
	// K7 Teil 4 (Hot-Standby, docs/END-GOAL-FEATURES.md §7.4): StandbyFor
	// muss eine andere, existierende Rolle desselben NodeTypes referenzieren
	// — keine Selbstreferenz, keine Ketten (eine Rolle ist entweder Primär-
	// oder Standby-Rolle, nie beides), höchstens ein Standby pro Primärrolle.
	roleByName := map[string]Role{}
	for _, r := range def.Roles {
		roleByName[r.Name] = r
	}
	standbyOfPrimary := map[string]string{} // primaryRole -> standbyRole (Eindeutigkeit)
	for _, r := range def.Roles {
		if r.StandbyLive && r.StandbyFor == "" {
			return fmt.Errorf("%w: role %q sets standbyLive but is not a standby role (standbyFor empty)", ErrValidation, r.Name)
		}
		if r.StandbyFor == "" {
			continue
		}
		if r.StandbyFor == r.Name {
			return fmt.Errorf("%w: role %q cannot be a standby for itself", ErrValidation, r.Name)
		}
		primary, ok := roleByName[r.StandbyFor]
		if !ok {
			return fmt.Errorf("%w: role %q references unknown standbyFor role %q", ErrValidation, r.Name, r.StandbyFor)
		}
		if primary.NodeType != r.NodeType {
			return fmt.Errorf("%w: standby role %q (%s) must match nodeType of %q (%s)", ErrValidation, r.Name, r.NodeType, r.StandbyFor, primary.NodeType)
		}
		if primary.StandbyFor != "" {
			return fmt.Errorf("%w: role %q is itself a standby role, cannot have a standby (no chains)", ErrValidation, r.StandbyFor)
		}
		if existing, ok := standbyOfPrimary[r.StandbyFor]; ok {
			return fmt.Errorf("%w: role %q already has a standby role %q, at most one standby per primary", ErrValidation, r.StandbyFor, existing)
		}
		standbyOfPrimary[r.StandbyFor] = r.Name
	}

	// D6 Teil 4 (ARCHITECTURE.md §6.1 Erweiterung 2026-07-13 Punkt 2):
	// nur die drei dokumentierten Eskalationsstufen sind gültig — leer
	// zählt als "advisory" (Default, s. Role.Placement-Doku), kein
	// eigener Sonderfall nötig.
	for _, r := range def.Roles {
		switch esc := r.PlacementEscalation(); esc {
		case EscalationAdvisory, EscalationAutoConfirmWindow, EscalationAuto, EscalationPinned:
		default:
			return fmt.Errorf("%w: role %q has unknown placement escalation %q", ErrValidation, r.Name, esc)
		}
		if r.Placement != nil {
			switch r.Placement.OnHostFailure {
			case "", HostFailureRelocate, HostFailureStay:
			default:
				return fmt.Errorf("%w: role %q has unknown onHostFailure %q", ErrValidation, r.Name, r.Placement.OnHostFailure)
			}
		}
	}

	for _, sched := range def.Schedules {
		if err := validateSchedule(sched); err != nil {
			return err
		}
	}
	return nil
}

// validateSchedule prüft einen einzelnen Zeitplan-Eintrag (D7 Teil 2) —
// je nach Kind sind unterschiedliche Felder Pflicht (s. Schedule-Doku in
// types.go).
func validateSchedule(sched Schedule) error {
	switch sched.Action {
	case ScheduleActionStart, ScheduleActionStop:
	default:
		return fmt.Errorf("%w: schedule action must be %q or %q", ErrValidation, ScheduleActionStart, ScheduleActionStop)
	}
	switch sched.Kind {
	case ScheduleOnce:
		if sched.At == nil {
			return fmt.Errorf("%w: schedule kind %q requires \"at\"", ErrValidation, ScheduleOnce)
		}
	case ScheduleDaily:
		if _, _, ok := parseTimeOfDay(sched.TimeOfDay); !ok {
			return fmt.Errorf("%w: schedule kind %q requires timeOfDay \"HH:MM\"", ErrValidation, ScheduleDaily)
		}
	case ScheduleWeekly:
		if _, _, ok := parseTimeOfDay(sched.TimeOfDay); !ok {
			return fmt.Errorf("%w: schedule kind %q requires timeOfDay \"HH:MM\"", ErrValidation, ScheduleWeekly)
		}
		if sched.Weekday == nil || *sched.Weekday < 0 || *sched.Weekday > 6 {
			return fmt.Errorf("%w: schedule kind %q requires weekday 0-6", ErrValidation, ScheduleWeekly)
		}
	default:
		return fmt.Errorf("%w: unknown schedule kind %q", ErrValidation, sched.Kind)
	}
	return nil
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// NameRef ist ein Workflow mit Anzeigenamen (Titel, sonst Name).
type NameRef struct{ ID, Name string }

func wfDisplayName(wf Workflow) string {
	if wf.Definition.Title != "" {
		return wf.Definition.Title
	}
	return wf.Name
}

// WorkflowOfSubject ordnet einen Alarm-Gegenstand (Node-ID oder Instanz-ID) dem Workflow zu,
// dessen Rolle er erfüllt (Alarm-Regeln je Workflow, Kap. 83). ok=false: gehört zu keinem Workflow.
func (s *Service) WorkflowOfSubject(subject string) (NameRef, bool) {
	if id, name, _, ok := s.FindRoleForNode(subject); ok {
		return NameRef{ID: id, Name: name}, true
	}
	if id, _, ok := s.FindRoleForInstance(subject); ok {
		if wf, err := s.store.Get(id); err == nil {
			return NameRef{ID: id, Name: wfDisplayName(wf)}, true
		}
	}
	return NameRef{}, false
}

// WorkflowsOnHost listet die laufenden Workflows, die mindestens eine Rolle auf hostID haben.
func (s *Service) WorkflowsOnHost(hostID string) []NameRef {
	all, err := s.store.List()
	if err != nil {
		return nil
	}
	var out []NameRef
	for _, wf := range all {
		if wf.Status != StatusStarted {
			continue
		}
		for _, rt := range wf.Runtime {
			if rt.InstanceID != "" && rt.HostID == hostID {
				out = append(out, NameRef{ID: wf.ID, Name: wfDisplayName(wf)})
				break
			}
		}
	}
	return out
}
