// Package module ist die Erweiterungsschnittstelle des Orchestrators (ARCHITECTURE.md §28, UMSETZUNG.md Kapitel 36):
// Domänenfunktionen (Playout, Audio-Ausgabe, Cloud, …) sind Module, die sich bei einer Registry im Kern anmelden,
// statt von `httpapi/server.go` und `main.go` einzeln gekannt zu werden. Stufe 1: gleiche Prozess- und DB-Grenze.
//
// Ein Modul braucht nur [Module] (Name + Mount); alles Weitere sind optionale Schnittstellen ([Migrator], [Starter],
// [UIProvider], [MetricsProvider]) — ein Modul implementiert, was es braucht.
package module

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
)

// Module ist die Mindestschnittstelle.
type Module interface {
	// Name ist eindeutig und stabil (Konfiguration `OMP_MODULES_DISABLE`, `module_migrations`, UI-Manifest).
	Name() string
	// Mount meldet die Routen des Moduls an. Ein Fehler markiert nur dieses Modul als fehlgeschlagen.
	Mount(r Routes, d Deps) error
}

// Migration ist ein SQL-Schritt eines Moduls. Versionen sind je Modul lückenlos ab 1 aufsteigend; ein angewendeter
// Schritt wird nie geändert (wie die Kernmigrationen).
type Migration struct {
	Version int
	Name    string
	SQL     string
}

// Migrator: das Modul hat eigene Tabellen. Die Registry wendet die Schritte einmalig an (Tabelle `module_migrations`).
type Migrator interface {
	Migrations() []Migration
}

// Starter: das Modul hat Hintergrundjobs. `Start` wird vom Kern **nur auf dem Raft-Leader** gerufen und mit dem
// Verlust der Führung abgebrochen (Kontext), wie `runWhileLeader`; es blockiert, bis der Kontext endet.
type Starter interface {
	Start(ctx context.Context, d Deps) error
}

// DefaultOffer: das Modul lädt nur, wenn sein Name in `OMP_MODULES_ENABLE` steht (Kap. 119.2).
type DefaultOffer interface {
	DefaultOff() bool
}

// UITab beschreibt einen Eintrag der Shell, den das Modul beisteuert (Kapitel 36.3). Die Shell kennt das Modul nicht:
// sie liest die Tabs aus `GET /api/v1/modules`, lädt das ESM-Bundle und legt beim Aktivieren des Tabs das Custom Element an.
type UITab struct {
	// ID ist im Modul eindeutig.
	ID string `json:"id"`
	// Placement: "main" (Hauptleiste) oder "admin:<gruppe>" (Admin-Untertab, ab 36.7).
	Placement string `json:"placement"`
	// After: ID eines vorhandenen Tabs, hinter den der neue gehört (leer = ans Ende, vor „Administration“).
	After string `json:"after,omitempty"`
	// Label: Beschriftung je Sprache ("de", "en"); fehlt die aktuelle Sprache, gilt "de", dann die ID.
	Label map[string]string `json:"label"`
	// Group: Beschriftung der Admin-Gruppe (nur bei Placement "admin:<gruppe>"); Module derselben Gruppe dürfen sie wiederholen.
	Group map[string]string `json:"group,omitempty"`
	// Cluster: Untergruppe innerhalb der Admin-Gruppe "platform": "access" (Zugang & Rechte), "operations" (Betrieb) oder
	// "maintenance" (Wartung); leer = eigener Block.
	Cluster string `json:"cluster,omitempty"`
	// Element: Name des Custom Elements, das das Bundle registriert. Bundle: URL des ESM-Bundles.
	Element string `json:"element"`
	Bundle  string `json:"bundle"`
}

// UIProvider: das Modul bringt Oberfläche mit.
type UIProvider interface {
	UI() []UITab
}

// MetricsProvider: das Modul liefert Zeilen für `GET /metrics` (Prometheus-Textformat).
type MetricsProvider interface {
	WriteMetrics(w io.Writer)
}

// AuthKind ist die Rechtepflicht einer Route.
type AuthKind int

const (
	// AuthAnonymous: ohne Anmeldung erreichbar (nur für bewusst offene Endpunkte).
	AuthAnonymous AuthKind = iota
	// AuthAuthenticated: jede angemeldete Person.
	AuthAuthenticated
	// AuthVerbGlobal: mindestens das Recht `Verb` global.
	AuthVerbGlobal
	// AuthVerbOnNode: mindestens `Verb` auf der Node, die in der Route steht (`{id}`).
	AuthVerbOnNode
	// AuthFeature: eines der Funktionsrechte in `Features` (Kapitel 44); globales `configure` deckt jedes ab.
	AuthFeature
)

// Auth beschreibt die Rechtepflicht einer Route. Die Konstruktoren sind die einzige Schreibweise (auch das
// Routentabellen-Werkzeug erkennt sie daran).
type Auth struct {
	Kind AuthKind
	Verb authz.Verb
	// Features: bei AuthFeature die Funktionsrechte, von denen **eines** genügt.
	Features []string
}

func Anonymous() Auth              { return Auth{Kind: AuthAnonymous} }
func Authenticated() Auth          { return Auth{Kind: AuthAuthenticated} }
func Verb(v authz.Verb) Auth       { return Auth{Kind: AuthVerbGlobal, Verb: v} }
func VerbOnNode(v authz.Verb) Auth { return Auth{Kind: AuthVerbOnNode, Verb: v} }

// Feature verlangt das Funktionsrecht `id` (s. FeatureProvider); bei mehreren genügt eines davon.
func Feature(ids ...string) Auth { return Auth{Kind: AuthFeature, Features: ids} }

// Routes nimmt die Routen eines Moduls entgegen; die Umsetzung (httpapi) hängt die Rechteprüfung des Kerns davor.
// `pattern` hat die Form von `http.ServeMux` ("GET /api/v1/cloud/hosts").
type Routes interface {
	Handle(pattern string, auth Auth, h http.HandlerFunc)
}

// DomainAudit schreibt einen Eintrag ins Domänen-Audit-Log.
type DomainAudit interface {
	Log(actor, objectType, objectID, action string, details map[string]any)
}

type userKey struct{}

// WithUser legt den Nutzernamen des angemeldeten Aufrufers im Kontext ab (setzt der Kern in seiner Rechteprüfung).
func WithUser(ctx context.Context, username string) context.Context {
	return context.WithValue(ctx, userKey{}, username)
}

// User liefert den angemeldeten Nutzer einer Anfrage; ok=false im Bootstrap-Modus (noch kein Nutzer angelegt) — Handler
// behandeln das wie „kein spezifischer Nutzer“, nicht wie einen Fehler.
func User(r *http.Request) (string, bool) {
	u, ok := r.Context().Value(userKey{}).(string)
	return u, ok
}

type viaKey struct{}

// WithVia legt den Dienst im Kontext ab, der im Namen der Person handelt (Vollmacht, setzt der Kern).
func WithVia(ctx context.Context, service string) context.Context {
	return context.WithValue(ctx, viaKey{}, service)
}

// Via: der Dienst, der diese Anfrage im Namen der Person stellt; leer bei einer Anfrage der Person selbst.
func Via(r *http.Request) string {
	s, _ := r.Context().Value(viaKey{}).(string)
	return s
}

// Actor ist der Nutzername für Audit-Einträge ("" ohne angemeldeten Nutzer).
func Actor(r *http.Request) string {
	u, _ := User(r)
	return u
}

// ErrNotFound: für den Schlüssel wurde nie etwas gespeichert (`NodeSettings.Get`).
var ErrNotFound = errors.New("module: setting not found")

// NodeSettings ist der generische Schlüssel/Wert-Speicher der Plattform.
type NodeSettings interface {
	Get(key string) ([]byte, error)
	Put(key string, data []byte) error
}

// Hosts ist die Host-Verwaltung des Kerns (registrierte Host-Agents, Bootstrap-Token für neue Hosts).
type Hosts interface {
	ListHosts() ([]hosts.Host, error)
	CreateBootstrapToken(createdBy string, ttl time.Duration) (string, time.Time, error)
}

// HostMetrics liefert die zuletzt empfangene Telemetrie eines Hosts.
type HostMetrics interface {
	Get(hostID string) (hosts.Metrics, bool)
}

// Instances ist die Sicht auf die laufenden Instanzen.
type Instances interface {
	// CountOnHost zählt die Instanzen auf einem Host-Agent (hostID = Host-Agent-ID).
	CountOnHost(hostID string) int
	// LocalLoad: Auslastung des Orchestrator-Rechners selbst (ok=false: unbekannt).
	LocalLoad() (cpuPercent, memPercent float64, ok bool)
	// Describe: Node-Typ und Anzeigename einer gestarteten Instanz (ok=false: unbekannt).
	Describe(instanceID string) (nodeType, label string, ok bool)
}

// Placement steuert, wohin Last gelegt wird.
type Placement interface {
	// SetDraining sperrt/entsperrt einen Host für neue Platzierungen (laufende Instanzen bleiben).
	SetDraining(hostID string, on bool)
	// IsDraining: Host ist für neue Platzierungen gesperrt (Abbau oder Wartung).
	IsDraining(hostID string) bool
}

// ScheduledRun ist ein geplanter Lauf eines Workflows (Stop leer = kein Stop geplant).
type ScheduledRun struct {
	WorkflowID string
	Name       string
	Start      time.Time
	Stop       time.Time
}

// Access ist die Rechte-Sicht des Kerns für Module (Kapitel 44): Funktionsrechte und Gruppenmitgliedschaft der anfragenden Person.
type Access interface {
	// Can: hat die Person der Anfrage das Funktionsrecht? Im Bootstrap-Modus (noch kein Nutzer) immer ja.
	Can(r *http.Request, feature string) bool
	// Identity: die Person der Anfrage samt Gruppen und Rechteprüfung (für Aufgaben und Zuständigkeit).
	Identity(r *http.Request) Identity
}

// Deps ist, was ein Modul vom Kern bekommt — bewusst klein; weitere Abhängigkeiten kommen mit dem jeweiligen Umzug
// als eigene schmale Schnittstellen, nie als Durchreichen des ganzen Kerns.
type Deps struct {
	DB       *sql.DB
	Audit    DomainAudit
	Settings NodeSettings
	// Actor liefert den Nutzernamen des angemeldeten Aufrufers einer Anfrage ("" im Bootstrap-Modus).
	Actor       func(*http.Request) string
	Hosts       Hosts
	HostMetrics HostMetrics
	Instances   Instances
	Placement   Placement
	// HostJobs zählt die laufenden Jobs (ffmpeg, QC, Ingest …) auf einem Host-Agent; nil = keine Job-Ausführung.
	HostJobs func(hostID string) int
	// ScheduledRuns: laut Workflow-Zeitplänen anstehende Läufe in [from, to); nil = keine Zeitpläne.
	ScheduledRuns func(from, to time.Time) ([]ScheduledRun, error)
	// Hooks sind Beobachtungspunkte im Kern (z. B. erfolgreiche Methodenaufrufe an Nodes).
	Hooks *Hooks
	// Access: Funktionsrechte und Gruppen der anfragenden Person (nil in Tests ohne Rechte-Speicher).
	Access Access
}
