// Package workflows implementiert das „Workflow"-Objekt (ARCHITECTURE.md
// §6.2, UMSETZUNG.md D7 Teil 1): eine benannte Menge von Node-Rollen plus
// ein Rolle→Rolle-Verbindungs-Template, die als Bündel gestartet/gestoppt
// werden. Ein Workflow bestimmt, welche Prozesse überhaupt existieren und
// wo — anders als ein Snapshot (B7), der nur den Parameter-/Kantenzustand
// bereits laufender Nodes erfasst/wiederherstellt, aber nie einen Prozess
// startet. Rein additiv zum bestehenden Instanz-Launcher (C8/D6 Teil 2):
// Start eines Workflows ruft denselben Launcher pro Rolle auf.
//
// D7 Teil 2 (ARCHITECTURE.md §6.2-Erweiterung 2026-07-10) ergänzt die in
// D7 Teil 1 bewusst zurückgestellten drei Punkte: Zeitsteuerung
// (Schedule, s. u.), Stop-Sicherheitsabfrage (Settings.ConfirmStop) und
// Ressourcen-Vorprüfung als harte Start-Vorbedingung (s. service.go
// checkResources).
package workflows

import (
	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/operations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ref"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
)

// Status-Werte eines Workflows (Lifecycle, §6.2; paused/pausing:
// Kapitel 12 Teil 3, docs/END-GOAL-FEATURES.md §12.3c). "paused" hat
// dieselbe Ressourcen-Wirkung wie "stopped" (keine Prozesse) — der
// Unterschied ist ausschließlich Editor-Sichtbarkeit/Absicht ("kommt
// wieder"): der Flow-Editor rendert einen pausierten Workflow
// weiterhin als benannten Rahmen mit Platzhalter-Kacheln, ein
// gestoppter verschwindet von der Canvas. Resume = normaler Start()
// (kein eigener Zustandsübergang).
const (
	StatusStopped  = "stopped"
	StatusStarting = "starting"
	StatusStarted  = "started"
	StatusStopping = "stopping"
	StatusFailed   = "failed"
	StatusPaused   = "paused"
	StatusPausing  = "pausing"
)

// Role ist eine benötigte Node-Rolle innerhalb eines Workflows — „Rolle"
// im Sinn von §6.2, nicht die Rollenbindung aus §12 (Namenskollision im
// Konzeptpapier, hier bewusst als NodeType/Label statt "role" betitelt,
// um Verwechslung mit authz.Verb-Rollen zu vermeiden).
//
// HostID (Nachtrag 99, 2026-07-27 — Bedeutung geändert): war bis dahin
// ein Zwang (leer = lokal, gesetzt = genau dieser Host oder Start-
// Fehlschlag). Ist jetzt nur noch eine PRÄFERENZ — reicht der Host nicht
// (fehlt/überlastet/durch eine Redundanz-Gruppe blockiert), platziert
// `placement.Engine.SelectHost` automatisch anderswo, der Start selbst
// schlägt dafür nie mehr fehl (s. service.go runStart). Der tatsächlich
// gewählte Host landet in `RoleRuntime.HostID` (s. u.), nicht hier.
//
// AffinityGroup/RedundancyGroup (Nachtrag 99): freie Tags, GLOBAL
// (nicht workflow-scoped) — ein Redundanzpaar besteht typischerweise aus
// zwei Rollen in zwei VERSCHIEDENEN Workflows (§21.3 "(c)": parallele,
// identisch bediente Standby-Instanz), Affinität kann ebenso
// workflow-übergreifend gemeint sein (z. B. zwei Rollen mit derselben
// DMA-/MXL-lokalen Kopplung). Rollen mit demselben AffinityGroup-Tag
// werden von SelectHost bevorzugt auf denselben Host gezogen, Rollen mit
// demselben RedundancyGroup-Tag bevorzugt AUSEINANDER gehalten (aber nie
// so strikt, dass ein Start deswegen scheitert).
type Role struct {
	Name     string `json:"name"`
	NodeType string `json:"nodeType"`
	HostID   string `json:"hostId,omitempty"`
	// Domain überschreibt Settings.Domain für diese Rolle (Kap. 103); leer = die des Workflows.
	Domain string `json:"domain,omitempty"`
	// TargetDomain: nur für Rollen vom Typ omp-mxl-bridge — Domain der geschriebenen Flows (Ausgang); Domain = Eingang.
	TargetDomain    string `json:"targetDomain,omitempty"`
	AffinityGroup   string `json:"affinityGroup,omitempty"`
	RedundancyGroup string `json:"redundancyGroup,omitempty"`
	// Format (Nutzerwunsch 2026-07-28): benanntes Standard-Auflösung+
	// Framerate-Preset für diese Rolle (s. formats.go,
	// StandardFormatNames) — leer = Node-eigener Default (unverändertes
	// Verhalten). Bewusst pro Rolle statt workflow-weit wie Settings.
	// ProgramFormat (Kapitel 15): verschiedene Quellen im selben
	// Scaler-/Framerate-Converter-Node gleicht Unterschiede bei Bedarf
	// aus. Wirkt nur beim Start (kein Live-Wechsel — ein Auflösungs-
	// wechsel braucht einen MXL-Flow-Neuaufbau, gleiche Einschränkung
	// wie die bestehende Programm-Auflösung).
	Format string `json:"format,omitempty"`
	// MixerLevels (Nutzerwunsch 2026-08-14: "dynamische Anzahl an
	// Mischerebenen... jede mit eigenem Output") — nur für
	// nodeType=="omp-video-mixer-me" relevant (setzt OMP_ME_LEVELS in
	// runStart/rewireAfterRestart, s. dortige formatExtraEnv-
	// Aufrufstellen), aber bewusst generisch benannt/kein Sonderfall im
	// Scheduler: jeder andere Node-Typ ignoriert das Env einfach. 0/leer
	// = Node-eigener Default (1 Ebene, unverändertes Verhalten). Wie
	// Format nur beim Start wirksam (fester Ebenen-Satz für die gesamte
	// Prozess-Laufzeit, kein Live-Hinzufügen — s. `nodes/
	// omp-video-mixer-me/src/main.rs` OMP_ME_LEVELS-Doku).
	MixerLevels int `json:"mixerLevels,omitempty"`
	// Env: zusätzliche Start-Umgebung dieser Rolle für ausgewählte, bekannte Schlüssel
	// (`allowedRoleEnv`, z. B. OMP_DEINTERLACE_METHOD=linear am Kanal-Player). Bewusst eine feste
	// Allowlist statt freier Variablen: ein Workflow-Autor darf Nodes konfigurieren, aber keine
	// beliebige Umgebung (LD_PRELOAD u. Ä.) in Prozesse auf Hosts einschleusen.
	Env map[string]string `json:"env,omitempty"`
	// ConfigHash: gesetzt, wenn die Rolle allein von außen konfiguriert wird (Startumgebung per Hook, Quelle der Wahrheit z. B.
	// das MCR-Event); der Wert ist ein Fingerabdruck dieser Konfiguration und zeigt Änderungen an. Der Node-Zustand solcher
	// Rollen wird weder gesichert noch zurückgespielt — sonst überschriebe der alte Stand eine inzwischen geänderte Adresse.
	ConfigHash string `json:"configHash,omitempty"`
	// StandbyFor (K7 Teil 4, docs/END-GOAL-FEATURES.md §7.4/§7.7): Name
	// einer anderen Rolle DESSELBEN Workflows, für die diese Rolle als
	// warmer Standby dient. Leer = normale Rolle (unverändertes
	// Verhalten). Eine Standby-Rolle wird beim Start wie jede andere
	// Rolle provisioniert/registriert (NMOS-discoverable, "warm"), bleibt
	// aber automatisch unverbunden — `Definition.Connections` referenziert
	// nur die Primärrolle, nie die Standby-Rolle selbst, s. runStart.
	// Übernimmt die Primärrolle erst bei einer echten Übernahme
	// (failover.go: Crash-Loop erschöpft ODER Host komplett offline).
	// Validierung (validate() in service.go): referenzierte Rolle muss
	// existieren, denselben NodeType haben, keine Selbstreferenz, keine
	// Ketten (eine Rolle ist entweder Primär- oder Standby-Rolle, nicht
	// beides), höchstens ein Standby pro Primärrolle (kein `replicas`
	// diese Runde — YAGNI, s. Plan).
	StandbyFor string `json:"standbyFor,omitempty"`
	// StandbyLive (Kapitel 109, Stufe A): nur an einer Standby-Rolle. Der Standby bekommt dieselben EINGÄNGE wie die
	// Primärrolle (Verbindungen mit ToRole == Primärrolle werden zusätzlich auf ihn angewendet) und rendert dauernd mit —
	// bei der Übernahme müssen nur noch die Ausgänge umgesteckt werden. Kostet die volle CPU-Last einer zweiten Instanz,
	// deshalb je Rolle abschaltbar (false = kalter, unverbundener Standby wie bisher).
	StandbyLive bool `json:"standbyLive,omitempty"`
	// Placement (D6 Teil 4, ARCHITECTURE.md §6.1 Erweiterung
	// 2026-07-13 Punkt 2): pro-Rolle konfigurierbare Eskalationsstufe
	// für die Placement-Engine (placement.Engine.evaluateOnce-Alarm bei
	// Überlast). nil verhält sich exakt wie vor D6 Teil 4 — reines
	// Advisory, keine automatische Aktion. Bewusst ein Pointer (nicht
	// ein Wert-Struct): Gos `encoding/json` behandelt `omitempty` bei
	// Struct-**Werten** nie als "leer" (nur bei Slices/Maps/Strings/
	// Zahlen/Pointern) — ein Wert-Struct hätte für JEDE Rolle
	// dauerhaft ein sichtbares, aber bedeutungsloses `"placement":{}`
	// in jede Workflow-Definition geschrieben (live per echtem
	// `POST /api/v1/workflows`-Roundtrip gefunden, nicht vermutet).
	Placement *RolePlacementPolicy `json:"placement,omitempty"`
	// RequiredIOPort (ARCHITECTURE.md §6.1 Erweiterung 2026-07-10,
	// UMSETZUNG.md D13): deklariert, dass diese Rolle für ihre gesamte
	// Laufzeit einen exklusiven physischen Host-I/O-Port braucht (z. B.
	// eine DeckLink-SDI-Eingangs-Karte) — anders als CPU/RAM (§6.1
	// Punkt 1, kontinuierlich, weich über SelectHost) ist das eine
	// diskrete, exklusive Ressource: entweder ein passender freier Port
	// existiert, oder der Start wird ehrlich abgelehnt, kein stiller
	// Ausweich-Host wie bei CPU-Überlast. nil (Default) = unverändertes
	// Verhalten, keine Port-Anforderung.
	RequiredIOPort *IOPortRequirement `json:"requiredIoPort,omitempty"`
}

// IOPortRequirement benennt die Art des benötigten Ports — CardType/
// Direction müssen exakt einen von ioports.Store.ListInventory
// gemeldeten Port matchen (z. B. CardType="decklink", Direction="in").
// Bewusst kein konkreter Host hier (das ist role.HostID, unverändert) —
// Placement wählt bei leerem HostID selbst einen Host mit freiem
// passendem Port, s. Service.claimIOPortsForStart.
type IOPortRequirement struct {
	CardType  string `json:"cardType"`
	Direction string `json:"direction"` // "in" | "out" | "both" (Eingang und Ausgang desselben Geräts, Duplex)
	// Ports: ausdrücklich gewählte Anschlüsse (`<Hersteller>-<N>-in|out`) einer Karten-Instanz (Start-Assistent, Kap. 76).
	// Gesetzt → Direction wird ignoriert und genau diese Ports werden belegt.
	Ports []string `json:"ports,omitempty"`
}

// PlacementEscalation liefert die Eskalationsstufe dieser Rolle,
// nil-sicher (Placement=="" gilt als EscalationAdvisory) — einzige
// Stelle, die r.Placement dereferenziert, alle anderen Aufrufer (service.go
// validate, migration.go considerMigration) nutzen dies statt selbst
// nil zu prüfen.
func (r Role) PlacementEscalation() string {
	if r.Placement == nil || r.Placement.Escalation == "" {
		return EscalationAdvisory
	}
	return r.Placement.Escalation
}

// PlacementConfirmWindowSeconds liefert das konfigurierte
// Bestätigungsfenster dieser Rolle, nil-sicher (0 = Backend-Default,
// s. DefaultConfirmWindowSeconds).
func (r Role) PlacementConfirmWindowSeconds() int {
	if r.Placement == nil {
		return 0
	}
	return r.Placement.ConfirmWindowSeconds
}

// Eskalationsstufen-Werte für RolePlacementPolicy.Escalation.
const (
	EscalationAdvisory          = "advisory"
	EscalationAutoConfirmWindow = "auto-confirm-window"
	EscalationAuto              = "auto"
	// EscalationPinned: an Host/Hardware gebunden (z. B. DeckLink-Karte, USB-Gerät) — die Rolle wird nie
	// automatisch umgezogen (weder Überlast-Eskalation noch Wartungsmodus); nur der Alarm bleibt.
	EscalationPinned = "pinned"
)

// roleHostBound: Rolle darf nicht automatisch umziehen — ausdrücklich gesetzt (Escalation "pinned"),
// durch einen exklusiven I/O-Port (RequiredIOPort) oder weil der Katalog den Node-Typ als
// hostgebunden führt (CatalogEntry.HostBound, z. B. omp-capture-card).
func (s *Service) roleHostBound(r Role) bool {
	if r.PlacementEscalation() == EscalationPinned || r.RequiredIOPort != nil {
		return true
	}
	for _, e := range s.launcher.Catalog() {
		if e.Type == r.NodeType && e.HostBound {
			return true
		}
	}
	return false
}

// DefaultConfirmWindowSeconds gilt, wenn Escalation=="auto-confirm-window"
// und ConfirmWindowSeconds==0 — 30s, wie in §6.1 als Beispielwert
// genannt ("z. B. 30 s").
const DefaultConfirmWindowSeconds = 30

// RolePlacementPolicy steuert, was passiert, wenn die Placement-Engine
// den Host dieser Rolle als überlastet meldet und einen gesunden
// Ausweichhost gefunden hat (placement.Advice.SuggestedHostID):
//
//   - "" / "advisory" (Default): nur der bestehende UI-Alarm+Vorschlag,
//     keine automatische Aktion — unverändertes Vor-D6-Teil-4-Verhalten.
//   - "auto-confirm-window": ein Timer (ConfirmWindowSeconds, Default
//     DefaultConfirmWindowSeconds) läuft an; ohne manuellen Eingriff
//     (POST .../confirm oder .../cancel) führt der Ablauf des Timers
//     dieselbe Migration aus wie "auto".
//   - "auto": die Migration (migration.go: executeMigration, echtes
//     Make-before-break — neue Instanz zuerst, alte erst nach
//     erfolgreicher Umschaltung gestoppt) läuft sofort, sobald die
//     Engine den Alarm meldet.
//
// Bewusst pro Rolle statt global (wie Role.StandbyFor/§17.1s
// Erkennungsgeschwindigkeit): nicht jede Rolle soll gleich vertrauens-
// voll automatisch umgezogen werden.
type RolePlacementPolicy struct {
	Escalation           string `json:"escalation,omitempty"`
	ConfirmWindowSeconds int    `json:"confirmWindowSeconds,omitempty"`
	// OnHostFailure (Kapitel 100 Punkt 2): was geschieht, wenn der Host dieser Rolle ausfällt und sie keinen
	// Standby hat. "" = Systemvorgabe (OMP_HOST_FAILURE_RELOCATE, Standard: umziehen), "relocate" = auf einem
	// anderen Host neu starten (Zustand aus der letzten Sicherung), "stay" = nichts tun, nur Alarm.
	OnHostFailure string `json:"onHostFailure,omitempty"`
}

// Werte für RolePlacementPolicy.OnHostFailure.
const (
	HostFailureRelocate = "relocate"
	HostFailureStay     = "stay"
)

// Connection ist ein Eintrag im Verbindungs-Template: Rolle→Rolle, nicht
// Port→Port (ARCHITECTURE.md §6.2 wörtlich: "Rolle→Rolle, wird beim
// Erscheinen konkreter Node-IDs zu echten IS-05-Connections aufgelöst").
// FromSender/ToReceiver sind optionale IS-04-Port-**Labels** (Kapitel 12
// Teil 1, docs/END-GOAL-FEATURES.md §12.3a) — leer = Kompatibilitäts-
// Fallback auf den jeweils ersten Sender/Receiver der Rolle (bisheriges
// Verhalten, kein Bruch bestehender Workflows). Node-IDs scheiden als
// Referenz aus (pro Prozessstart neu), Labels sind pro Node-Typ stabil
// (z. B. omp-source: unbenannt=Video/Audio-Index, omp-ograf: "Fill"/
// "Key").
//
// **Crosspoint-Ziele (docs/decisions.md 2026-07-18):** die meisten
// Node-Typen mit Eingängen (omp-switcher, omp-video-mixer-me, …)
// registrieren gar keinen IS-04-Receiver — sie entdecken alle
// MXL-Sender im Netz automatisch (discovery_loop) und wählen den
// aktiven Eingang über eine eigene Crosspoint-Methode statt IS-05
// Connect. Zeigt ToRole auf einen solchen Node-Typ (s.
// crosspointByNodeType), wird die Connection stattdessen als "setze
// diesen Sender beim Start als aktiven Eingang" aufgelöst (Methodenruf,
// kein Connect) — der Operator kann danach frei umschalten, das ist nur
// der Start-Default. Pro Crosspoint-Zielrolle ist daher höchstens eine
// eingehende Connection sinnvoll (validate() erzwingt das).
type Connection struct {
	FromRole   string `json:"fromRole"`
	FromSender string `json:"fromSender,omitempty"`
	ToRole     string `json:"toRole"`
	ToReceiver string `json:"toReceiver,omitempty"`
}

// Settings sind pro Workflow konfigurierbare, aber node-übergreifende
// Werte (Kapitel 15, docs/END-GOAL-FEATURES.md §15.3c, 2026-07-17
// Nutzerfeedback "generell müssen wir pro Workflow Settings haben,
// welche Auflösung dieser haben soll") — additiv, kein Node-Contract-
// Thema. Leer/0 = Node-eigener Default (heute 640×480 in den meisten
// Katalog-Nodes fest verdrahtet, s. runStart) statt eines erzwungenen
// Werts, damit ein Workflow ohne Settings sich exakt wie vor diesem
// Feld verhält.
type Settings struct {
	// ProgramFormat (Nutzerwunsch 2026-09-11: "elegantere Lösung mit
	// einer global definierbaren Dropdown statt Breite/Höhe, Framerate
	// fehlt auch" — vormals zwei getrennte Rohwerte ProgramWidth/
	// ProgramHeight ohne jeden Framerate-Bezug). Benanntes Standard-
	// Auflösung+Framerate-Preset wie Role.Format (s. formats.go,
	// StandardFormatNames, dieselbe einzige Quelle der Wahrheit) — leer
	// = Node-eigener Default (unverändertes Verhalten). runStart/
	// migration.go übersetzen es über formatExtraEnv() in
	// OMP_WIDTH/OMP_HEIGHT/OMP_FRAMERATE_NUM/OMP_FRAMERATE_DEN — Nodes
	// bekommen die Framerate der Workflow-weiten Einstellung damit zum
	// ersten Mal überhaupt mit, nicht nur die Auflösung.
	ProgramFormat string `json:"programFormat,omitempty"`
	// Domain: getrennte MXL-Domain für alle Rollen des Workflows (Kap. 103, s. domain.go); leer = Standarddomain.
	Domain string `json:"domain,omitempty"`
	// Isolated (Kap. 103 Teil 6): eigene, abgeschottete MXL-Domain nur für diesen Workflow; der Orchestrator legt sie beim
	// Start an (Name aus der Workflow-ID). Rollen mit eigener Domain behalten diese. Schließt Domain aus.
	Isolated bool `json:"isolated,omitempty"`
	// DomainLimitMB: weiche Größengrenze der eigenen Domain (nur mit Isolated); Überschreitung gibt einen Alarm, 0 = keine.
	DomainLimitMB uint32 `json:"domainLimitMB,omitempty"`
	// ConfirmStop (D7 Teil 2, ARCHITECTURE.md §6.2 Punkt 2): wenn gesetzt,
	// verlangt Stop() ein explizites confirm=true (zweistufig — ein Stop
	// ohne Bestätigung wird mit ErrConfirmationRequired abgelehnt, die UI
	// zeigt dann einen Bestätigungsdialog). Ein zeitgesteuerter Stop
	// (Schedule, s. u.) überspringt diese Abfrage bewusst — die
	// Bestätigung ist beim Anlegen des Zeitplans bereits erfolgt, nicht
	// erst um 03:00 nachts (ARCHITECTURE.md §6.2 Punkt 2, wörtlich).
	ConfirmStop bool `json:"confirmStop,omitempty"`
	// Healing (Kap. 156): fehlende Rollen nach der Schonfrist selbst neu starten: "" oder "off" (nie, nur Alarm),
	// "offair" (nur wenn nachweislich kein Node des Workflows auf Sendung ist), "always".
	Healing string `json:"healing,omitempty"`
	// TargetLatencyFrames (D8 Teil 2, ARCHITECTURE.md §15.1 Punkt 2): pro
	// Workflow konfigurierbares Latenzbudget in Video-Frames — Start()
	// verweigert den Start, wenn kein Pfad im Verbindungs-Template dieses
	// Budget mit der Summe der deklarierten minLatencyFrames unterschreiten
	// kann (ehrliche Ablehnung statt stillem Kürzer-Start, dieselbe
	// Haltung wie beim I/O-Karten-Fall §6.1). 0 = nicht gesetzt (kein
	// Check, unverändertes Verhalten) — gleiche Konvention wie
	// ProgramFormat oben. Bewusst nur Video-Frames in dieser
	// Scheibe: Audio-/Daten-Pfade sind laut Plan D8 Teil 4 (§15.1 Punkt 5:
	// "kein Kopieren des Video-Frame-Budgets").
	TargetLatencyFrames uint32 `json:"targetLatencyFrames,omitempty"`
	// SyncDelayMs (Kap. 129): gemeinsame Latenz D für den Bild/Ton-Gleichlauf in ms, 0 = aus (s. syncdelay.go).
	SyncDelayMs uint32 `json:"syncDelayMs,omitempty"`
	// SyncDelayFixed: D gilt fest — ein zu später Eingang verschiebt nicht alles, sondern wird gemeldet.
	SyncDelayFixed bool `json:"syncDelayFixed,omitempty"`
	// SyncOutputMs: feste Untergrenze der Latenz an den Ausgängen (Ende der Kette), 0 = nur Bild/Ton gleich lang.
	SyncOutputMs uint32 `json:"syncOutputMs,omitempty"`
}

// ScheduleKind unterscheidet einmalige von wiederkehrenden Zeitplänen
// (D7 Teil 2, ARCHITECTURE.md §6.2 Punkt 1).
type ScheduleKind string

const (
	ScheduleOnce   ScheduleKind = "once"
	ScheduleDaily  ScheduleKind = "daily"
	ScheduleWeekly ScheduleKind = "weekly"
)

// ScheduleAction ist die vom Zeitplan ausgelöste Lifecycle-Aktion.
type ScheduleAction string

const (
	ScheduleActionStart ScheduleAction = "start"
	ScheduleActionStop  ScheduleAction = "stop"
)

// Schedule ist ein einzelner Zeitplan-Eintrag eines Workflows (D7 Teil 2)
// — ein Workflow kann mehrere haben (z. B. "täglich 08:00 starten,
// 22:00 stoppen"). Zeitbasis ist die Systemzeit des Orchestrators (NTP),
// bewusst nicht PTP (ARCHITECTURE.md §6.2-Erweiterung: "Kontroll-
// Zeitbasis, hier bewusst nicht mit der Media-Zeitbasis vermengt").
//
// Nachhol-Regel bei verpassten Zeitpunkten (Orchestrator war zum
// geplanten Zeitpunkt down): **verfallen lassen**, nicht nachholen —
// Entscheidung dieser Sitzung (ARCHITECTURE.md nennt die Wahl explizit
// offen, "Detail in D7"). Begründung: ein verspätet nachgeholter Start/
// Stop Stunden nach dem geplanten Zeitpunkt kann mit zwischenzeitlicher
// manueller Bedienung kollidieren — für einen Sendebetrieb ist ein
// stiller Ausfall des Zeitplans (sichtbar im Audit-Log/Alarm-View)
// sicherer als eine überraschende verspätete Aktion. Implementiert über
// LastFiredAt: Scheduler.tick() feuert nur, wenn der berechnete
// Ist-Zeitpunkt innerhalb eines kurzen, aktuellen Zeitfensters liegt
// (scheduler.go fireWindow) UND von LastFiredAt abweicht — ein länger
// zurückliegender, verpasster Zeitpunkt fällt aus diesem Fenster heraus
// und feuert nie nachträglich.
type Schedule struct {
	ID     string         `json:"id"`
	Kind   ScheduleKind   `json:"kind"`
	Action ScheduleAction `json:"action"`
	// At (nur "once"): fester Zeitpunkt, RFC3339.
	At *time.Time `json:"at,omitempty"`
	// TimeOfDay (nur "daily"/"weekly"): "HH:MM" in der Orchestrator-
	// Ortszeit.
	TimeOfDay string `json:"timeOfDay,omitempty"`
	// Weekday (nur "weekly"): 0=Sonntag..6=Samstag (time.Weekday-
	// kompatibel).
	Weekday *int `json:"weekday,omitempty"`
	// LastFiredAt wird ausschließlich vom Scheduler geschrieben (s. o.)
	// — ein Client, der einen Workflow per PUT aktualisiert, sollte den
	// zuletzt per GET gelesenen Wert unverändert zurückschicken, sonst
	// kann ein bereits gefeuertes "once"-Schedule erneut feuern.
	LastFiredAt *time.Time `json:"lastFiredAt,omitempty"`
	// CostCenterID (nur am Start-Eintrag): Kostenstelle/Produktionsnummer, auf die der so gestartete Lauf gebucht wird;
	// leer = Zuordnung des Workflows (Abrechnung).
	CostCenterID string `json:"costCenterId,omitempty"`
}

// Definition ist der vom Nutzer festgelegte, unveränderliche Teil eines
// Workflows (im Gegensatz zu Status/Runtime, die sich beim Start/Stop
// ändern).
type Definition struct {
	// Revision zählt Änderungen der Definition (Kap. 146). Wer speichert, schickt die gelesene Zahl mit.
	Revision    int          `json:"revision,omitempty"`
	Roles       []Role       `json:"roles"`
	Connections []Connection `json:"connections"`
	Settings    Settings     `json:"settings,omitempty"`
	Schedules   []Schedule   `json:"schedules,omitempty"`
	// Interface (Kapitel 88): die nach außen sichtbare Schnittstelle des Workflows — benannte Ausgänge und
	// Eingänge, hinter denen Sender/Empfänger einzelner Rollen stehen. nil = keine (Verhalten wie vor Kap. 88).
	Interface *Interface `json:"interface,omitempty"`
	// Groups: Gruppen von Rollen im Flow-Editor, verschachtelbar (s. groups.go).
	Groups []RoleGroup `json:"groups,omitempty"`
	// Title/Description/Tags/Category (Kapitel 12 Teil 6,
	// docs/END-GOAL-FEATURES.md §12.3g, ARCHITECTURE.md §22.3 Punkte
	// 4+7): additive, rein darstellungsbezogene Felder für den
	// Workflow-Katalog (Kachel-Grid) — bewusst Teil der Definition statt
	// eines eigenen Objekts/einer eigenen Create/Update-Signatur: wie
	// Roles/Connections sind sie nutzerseitig gesetzt und nur per
	// Update() (§22.3 Punkt 2) änderbar, und wandern damit automatisch
	// mit durch Export/Import (Kapitel 12 Teil 3) statt eines separaten
	// Wire-Format-Felds. Title leer = Name als Anzeige-Titel-Fallback in
	// der UI (kein Bruch bestehender Workflows ohne Metadaten).
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	// Tags: Freitext-Schlagworte für die künftige Volltextsuche
	// (§22.3 Punkt 8, noch nicht Teil dieser Sitzung).
	Tags []string `json:"tags,omitempty"`
	// Category erweitert den §13.5-Node-Kategorien-Enum
	// (input/output/audio/video/graphics/data/control) um "regieplatz"
	// (§22.3 Punkt 7: "ein Workflow 'ist' typischerweise ein
	// Regieplatz") — nicht serverseitig validiert (§13.5: "fehlt
	// category, erscheint in einer 'Sonstige'-Gruppe statt einen Fehler
	// zu werfen", dieselbe Robustheit gilt hier: freies Textfeld, die UI
	// zeigt einen generischen Platzhalter für unbekannte/leere Werte).
	Category string `json:"category,omitempty"`
}

// Interface (Kapitel 88) ist die „Außenseite“ eines Workflows: Ein Regieplatz oder Prozess zeigt dem Bediener
// nicht alle Sender seiner Rollen, sondern benannte Ausgänge (z. B. „PGM“) und Eingänge (z. B. „Zuspiel“).
// Die Zuordnung steht in der Definition, die echten Sender-/Empfänger-IDs entstehen beim Start und werden
// erst bei der Abfrage aufgelöst (ResolveInterface).
type Interface struct {
	Outputs []InterfacePort `json:"outputs,omitempty"`
	Inputs  []InterfacePort `json:"inputs,omitempty"`
}

// InterfacePort ist ein benannter Ausgang oder Eingang. Mehrere Mitglieder bündeln z. B. Bild und Ton zu einem
// Ausgang; beim Eingang werden alle Mitglieder gemeinsam bedient.
type InterfacePort struct {
	// Name: eindeutiger Schlüssel je Seite (Ausgänge/Eingänge getrennt).
	Name string `json:"name"`
	// Label: Anzeigename; leer = Name.
	Label   string            `json:"label,omitempty"`
	Members []InterfaceMember `json:"members"`
	// Feed (nur Eingänge): dauerhafte Zuordnung „dieser Eingang wird von jenem Workflow-Ausgang gespeist“. Wird beim
	// Start beider Seiten aufgelöst; Sender-IDs wechseln, der Verweis auf Workflow + Ausgang nicht.
	Feed *InterfaceFeed `json:"feed,omitempty"`
	// Return (nur Ausgänge, Kap. 113.6): dieser Ausgang taugt als Rückweg zu einer Leitung, die der Workflow sendet.
	Return *ReturnSpec `json:"return,omitempty"`
}

// ReturnSpec belegt, warum sich die Gegenstelle in diesem Rückweg nicht selbst hört.
type ReturnSpec struct {
	// Stations: Sprechstellen (Intercom-Teilnehmer-IDs), die zu diesem Workflow gehören — ein MCR-Event holt sie in seine
	// Sprechwege, solange der Workflow die Leitung sendet (Kap. 114.5).
	Stations []ref.Ref `json:"stations,omitempty"`
	// Clean: der Ausgang enthält die Leitung nicht (z. B. internationaler Ton).
	Clean bool `json:"clean,omitempty"`
	// Sonst N-1-Bus am Audiomischer: Rolle, Aux-Bus und der Kanal, der herausgenommen wird.
	MixerRole      string `json:"mixerRole,omitempty"`
	AuxID          string `json:"auxId,omitempty"`
	CommentChannel string `json:"commentChannel,omitempty"`
}

// InterfaceFeed verweist auf den Ausgang eines anderen Workflows.
type InterfaceFeed struct {
	WorkflowID string `json:"workflowId"`
	Output     string `json:"output"`
}

// InterfaceMember verweist auf einen Sender (Ausgang) bzw. Empfänger (Eingang) einer Rolle — über das
// Port-Label, nie über die ID (IDs ändern sich mit jedem Start). Leeres Port = erster/passender Port der
// Rolle, wie bei Connection.
type InterfaceMember struct {
	Role string `json:"role"`
	Port string `json:"port,omitempty"`
}

// RoleRuntime hält fest, welche konkrete Instanz/Node gerade eine Rolle
// erfüllt — leer, solange der Workflow gestoppt ist. HostID (Nachtrag
// 99) ist der von `placement.Engine.SelectHost` beim Start TATSÄCHLICH
// gewählte Host — kann von `Role.HostID` (nur noch eine Präferenz)
// abweichen, wenn dieser nicht erreichbar/überlastet war oder eine
// Redundanz-Gruppe ausgewichen ist.
type RoleRuntime struct {
	InstanceID string `json:"instanceId"`
	NodeID     string `json:"nodeId,omitempty"`
	HostID     string `json:"hostId,omitempty"`
	// StandbyActive (K7 Teil 4): gesetzt, sobald eine Übernahme
	// stattgefunden hat — diese Rolle wird gerade von der Instanz ihrer
	// (vormaligen) Standby-Rolle erfüllt statt von ihrer ursprünglichen
	// Primärinstanz. Rein informativ (UI-Badge/Alarm-Sichtbarkeit,
	// §7.2-Referenz "sichtbarer Status im UI"), beeinflusst kein
	// Orchestrator-Verhalten selbst.
	StandbyActive bool `json:"standbyActive,omitempty"`
	// SeedRole: Name der Rolle, mit deren Rollen-Seed diese Instanz gestartet wurde, falls er vom Namen der Rolle
	// abweicht, die sie gerade erfüllt (nach einer Standby-Übernahme bzw. einem neu aufgebauten Standby). Damit
	// bekommt ein neu gestarteter Standby nie die NMOS-IDs der noch laufenden übernommenen Instanz.
	SeedRole string `json:"seedRole,omitempty"`
	// Umzugs-Journal (Kapitel 100 Punkt 7): MigratingTo ist die auf dem Zielhost gestartete, noch nicht
	// umgeschaltete Instanz; MigratedFrom die nach dem Umschalten noch nicht gestoppte alte Instanz. Bricht der
	// Orchestrator mitten im Umzug ab (Neustart, Führungswechsel), räumt reconcileMigrationJournal damit auf,
	// statt eine der beiden unreferenziert weiterlaufen zu lassen. MigrationBy/-Nonce/-At: wer den Umzug führt.
	MigratingTo    string      `json:"migratingTo,omitempty"`
	MigratedFrom   *RuntimeRef `json:"migratedFrom,omitempty"`
	MigrationBy    string      `json:"migrationBy,omitempty"`
	MigrationNonce string      `json:"migrationNonce,omitempty"`
	MigrationAt    *time.Time  `json:"migrationAt,omitempty"`
}

// RuntimeRef benennt eine Instanz samt Node und Host (Umzugs-Journal, s. RoleRuntime.MigratedFrom).
type RuntimeRef struct {
	InstanceID string `json:"instanceId"`
	NodeID     string `json:"nodeId,omitempty"`
	HostID     string `json:"hostId,omitempty"`
}

// ExportedWorkflow ist das Datei-Format für Kapitel 12 Teil 3
// (docs/END-GOAL-FEATURES.md §12.3d: "ein Regieplatz wandert als Datei
// zwischen Systemen, ohne Nutzerdaten mitzuschleppen" — bewusst
// getrennt vom K11-Systemexport). Bewusst nur die Definition —
// `layoutFragment`/`parameterSnapshot` aus der vollen Spezifikation
// sind hier nicht Teil (docs/decisions.md 2026-07-18): reine Positions-
// /Parameter-Mitnahme ist UI-/Snapshot-Komfort, nicht Teil der
// Kernverifikation "Export → Delete → Import → Start → identisches
// Verhalten" — dokumentierte Folgearbeit.
type ExportedWorkflow struct {
	Version    int        `json:"version"`
	Name       string     `json:"name"`
	Definition Definition `json:"definition"`
	// Meta: womit die Datei erzeugt wurde (Version des Orchestrators); der Import vergleicht sie.
	Meta ExportMeta `json:"meta,omitempty"`
	// Bindings (Nutzerwunsch 2026-07-28) — bewusst NICHT Teil des
	// Standard-Exports (leer/omitted, es sei denn `includeBindings=true`
	// wird explizit angefragt, s. Service.Export): der obige Grundsatz
	// "ohne Nutzerdaten mitzuschleppen" gilt für den portablen
	// Standardfall (ein Regieplatz wandert zwischen Systemen mit
	// potenziell anderen Nutzerkonten) unverändert. Dieses Feld deckt
	// den engeren, selben-System-Fall ab: ein endgültig gelöschter
	// Workflow (Service.Delete räumt seine Bindungen weg) lässt sich per
	// Export→Delete→Import auch mit denselben Berechtigungen
	// wiederherstellen, wenn der Exportierende das ausdrücklich anfordert.
	Bindings []ExportedBinding `json:"bindings,omitempty"`
	// AlertRules sind die E-Mail-Alarmregeln, die auf diesen Workflow begrenzt sind (Kap. 83); wie Bindings nur mit
	// includeBindings=true (enthalten Empfängeradressen, also Nutzerdaten des Systems). Beim Import entstehen sie neu,
	// begrenzt auf den neuen Workflow.
	AlertRules []alertsink.Route `json:"alertRules,omitempty"`
}

// ExportedBinding ist eine Workflow-gescopte Rollenbindung (authz.Binding
// ohne ID/WorkflowID, die sich beim Import ohnehin ändern) — Nutzername,
// Rollenname (oder authz.AnyNode für "der ganze Workflow") und Verb.
type ExportedBinding struct {
	// Subject: Nutzername (SubjectType "user") bzw. Gruppen-ID (SubjectType "group"). Die ID einer Gruppe gilt nur auf dem
	// System, auf dem sie angelegt wurde — deshalb steht der lesbare Name daneben.
	Subject string `json:"subject"`
	// SubjectType: "user" (leer = "user", ältere Dateien) oder "group". Früher fehlte das Feld, ein Gruppenrecht wurde beim
	// Import zu einem Nutzerrecht mit der Gruppen-ID als Nutzername und wirkte nie.
	SubjectType string `json:"subjectType,omitempty"`
	// SubjectName: Anzeigename — bei Gruppen der Gruppenname, bei Nutzern der Nutzername. Beim Import löst der Name eine Gruppe
	// auf einem anderen System auf.
	SubjectName string     `json:"subjectName,omitempty"`
	Role        string     `json:"role"`
	Verb        authz.Verb `json:"verb"`
}

// Workflow ist der Body von GET /api/v1/workflows (Liste/Einzelabruf)
// bzw. das Ergebnis von POST /api/v1/workflows.
type Workflow struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Definition Definition `json:"definition"`
	Status     string     `json:"status"`
	Error      string     `json:"error,omitempty"`
	// RunCostCenterID: Kostenstelle des laufenden Laufs aus dem Zeitplan, der ihn gestartet hat (leer = keine eigene).
	RunCostCenterID string                 `json:"runCostCenterId,omitempty"`
	Runtime         map[string]RoleRuntime `json:"runtime,omitempty"`
	CreatedAt       time.Time              `json:"createdAt"`
	UpdatedAt       time.Time              `json:"updatedAt"`
	// OwnerOrgID (Kapitel 21 B14, Nachtrag 283) — s.
	// process.ProcessDefinition.OwnerOrgID für die volle Doku desselben
	// Musters. Bewusst Teil des JSON-Blobs UND einer echten Spalte
	// (owner_org_id, s. store.go Put/Get/List) — gleicher Grund wie
	// bei Status/UpdatedAt (Migration 0004: Spalten existieren, wo
	// gefiltert/sortiert wird).
	OwnerOrgID string `json:"ownerOrgId,omitempty"`
	// Folder: Ordner, unter dem der Workflow in der Oberfläche steht ("" = keiner). Eigene Spalte, nur SetFolders schreibt sie.
	Folder string `json:"folder,omitempty"`
	// ImportNotes: Hinweise des Imports (z. B. nicht übernommene Alarmregeln); nur in der Antwort, nicht gespeichert.
	ImportNotes []string `json:"importNotes,omitempty"`
	// MissingRoles: Rollen eines gestarteten Workflows ohne laufende Instanz (gelöscht oder abgestürzt) — die Oberfläche
	// zeigt ihn dann als gestört. Beim Abruf berechnet, nicht gespeichert; es wird nichts selbsttätig geändert.
	MissingRoles []string `json:"missingRoles,omitempty"`
	// OwnDomain: Name der eigenen MXL-Domain (nur abgeschottet), beim Lesen berechnet, für die Domain-Ansicht.
	OwnDomain string `json:"ownDomain,omitempty"`
	// SyncWarnings: Warnungen des Latenzausgleichs (Kap. 129), beim Abruf ergänzt, nicht gespeichert.
	SyncWarnings []string `json:"syncWarnings,omitempty"`
	// Operation: jüngster Vorgang (Kap. 156), beim Abruf ergänzt, nicht gespeichert.
	Operation *operations.Operation `json:"operation,omitempty"`
}

// revision liefert den Stand der Definition; vor Kap. 146 gespeicherte zählen als 1.
func (d Definition) revision() int { return max(d.Revision, 1) }

// fillDerived setzt die beim Lesen berechneten Felder.
func (w *Workflow) fillDerived() {
	w.Definition.Revision = w.Definition.revision()
	w.OwnDomain = ""
	if w.Definition.Settings.Isolated {
		w.OwnDomain = OwnDomainName(w.ID)
	}
}
