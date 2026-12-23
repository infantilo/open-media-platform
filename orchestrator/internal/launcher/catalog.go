package launcher

import (
	"encoding/json"
	"fmt"
	"github.com/infantilo/openmediaplatform/podmanrun"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/version"
)

// runnerProcess startet den Katalog-Eintrag als lokalen Subprozess
// (os/exec) — das einzige bis Kapitel 17 Teil 4 unterstützte Verfahren.
// runnerPodman (docs/END-GOAL-FEATURES.md §17.3d/§17.4 Teil 4,
// Nutzerentscheidung 2026-07-20: Podman-Container statt eines weiteren
// lokal gebauten Binärpfads — "importieren" heißt damit ein echtes
// Container-Image, nicht dieselbe Build-Toolchain wie dieses Projekt)
// startet stattdessen ein Container-Image. Diese Runge liefert nur den
// Runner-Unterbau (Start/Stop/Supervise eines Containers, s. podman.go)
// — die Katalog-Schreib-API (Import über `POST /api/v1/catalog`) und
// die C9-Konformitätsprüfung als Aufnahme-Voraussetzung sind bewusst
// zurückgestellte Folgeschritte (§17.4 selbst: "größter Teil, eigene
// Sitzung(en)"), bis dahin werden `runner:"podman"`-Einträge nur über
// die statische Katalog-Datei erreicht (Live-Verifikation dieser
// Runge: ein Test-Eintrag in einer separaten Scratch-Katalog-Datei,
// nicht in `deploy/catalog.json`).
const (
	runnerProcess = "process"
	runnerPodman  = "podman"
)

// CatalogText sind die übersetzbaren Anzeigetexte eines Katalog-Eintrags.
type CatalogText struct {
	Label             string `json:"label,omitempty"`
	Description       string `json:"description,omitempty"`
	ExpectedResources string `json:"expectedResources,omitempty"`
}

// Localized liefert den Eintrag mit den Anzeigetexten der Sprache lang
// (leere Felder der Übersetzung lassen den Grundtext stehen).
func (e CatalogEntry) Localized(lang string) CatalogEntry {
	t, ok := e.I18n[lang]
	if !ok {
		return e
	}
	if t.Label != "" {
		e.Label = t.Label
	}
	if t.Description != "" {
		e.Description = t.Description
	}
	if t.ExpectedResources != "" {
		e.ExpectedResources = t.ExpectedResources
	}
	return e
}

// CatalogEntry ist ein startbarer Node-Typ aus deploy/catalog.json
// (UMSETZUNG.md C8). Command zeigt auf ein vorgebautes Binary
// (`make nodes`) — der Launcher startet ausschließlich Katalog-
// Einträge, keine freien Kommandos (Sicherheitsgrenze, ARCHITECTURE.md
// §6.2). Image ist das Container-Image-Pendant für `runner:"podman"`
// (Kapitel 17 Teil 4) — genau eines von Command/Image ist je nach
// Runner Pflicht, s. LoadCatalog-Validierung.
type CatalogEntry struct {
	Type    string            `json:"type"`
	Label   string            `json:"label"`
	Runner  string            `json:"runner"`
	Command []string          `json:"command"`
	Image   string            `json:"image,omitempty"`
	Env     map[string]string `json:"env"`
	// Description ist ein kurzer, für den Katalog-Nutzer verständlicher
	// Fließtext, was dieser Node-Typ tut (docs/END-GOAL-FEATURES.md §17
	// Teil 1: "es fehlen noch Beschreibungen"). Optional — ein Eintrag
	// ohne Description bleibt gültig (Community-/Fremd-Microservices, die
	// das Feld nicht setzen, sollen den Katalog nicht kaputt machen).
	Description string `json:"description,omitempty"`
	// ExpectedResources ist ein grober, von Hand gepflegter Freitext-
	// Vorab-Schätzwert ("~5% CPU · ~40 MB RAM"), keine Messung — bis
	// Kapitel 14 (Host-/Microservice-Ressourcen-Historie, noch nicht
	// gebaut) echte Min/Ø/Max-Profile aus Laufzeitmessungen liefert, ist
	// das die einzige verfügbare Ressourcen-Auskunft vor dem ersten
	// Start eines Typs. Bewusst Freitext statt eines strukturierten
	// Schemas: sobald Kapitel 14 landet, ersetzt die dort ohnehin echte
	// Messwerte, keine handgepflegten Schätzungen — ein vorgezogenes
	// striktes Schema wäre Wegwerf-Aufwand.
	ExpectedResources string `json:"expectedResources,omitempty"`
	// I18n: optionale Übersetzungen der Anzeigetexte je Sprachcode ("en");
	// ohne Eintrag gelten die (deutschen) Grundtexte.
	I18n map[string]CatalogText `json:"i18n,omitempty"`
	// Provides: welche Plätze austauschbarer Fachfunktionen dieser Node-Typ füllen kann (Paket slots); optional, rein
	// beschreibend — der Launcher wertet es nicht aus.
	Provides []slots.Provision `json:"provides,omitempty"`
	// ShellHost: die Oberfläche des Node-Typs braucht die Shell (Stream Deck, eingebettete Panels, Rechte) und läuft deshalb auch bei
	// „alle isolieren“ nicht auf dem zweiten Ursprung.
	ShellHost bool `json:"shellHost,omitempty"`
	// Version identifiziert diese Variante eines importierten Typs
	// (§17 Teil 5, docs/END-GOAL-FEATURES.md §17.4) — leer für alle
	// statischen `deploy/catalog.json`-Einträge (das Projekt versioniert
	// seine eigenen Nodes nicht über dieses Feld) und für einfache,
	// einzeln importierte Typen ohne explizite Version (unverändertes
	// Verhalten seit §17 Teil 4: leer heißt "die eine Version"). Mehrere
	// importierte Einträge desselben Type mit unterschiedlicher Version
	// dürfen parallel im Katalog stehen — Identität ist das Paar
	// (Type, Version), s. Launcher.ImportCatalogEntry/findEntry.
	Version string `json:"version,omitempty"`
	// Herkunft (Pflicht bei jedem Import): wer die Funktion liefert, in welcher Version und unter welcher Lizenz. Bei den
	// mitgelieferten eigenen Nodes bleibt das leer und wird bei der Ausgabe ergänzt (withOrigin).
	Vendor          string `json:"vendor,omitempty"`
	SoftwareVersion string `json:"softwareVersion,omitempty"`
	License         string `json:"license,omitempty"`
	// Origin ("native" | "third-party") setzt immer der Orchestrator; ein mitgegebener Wert zählt nicht.
	Origin string `json:"origin,omitempty"`
	// Directory: Herkunft aus dem Funktionsverzeichnis (Kap. 111). Setzt nur internal/funcdir, nie der Aufrufer von POST /api/v1/catalog.
	Directory *DirectoryOrigin `json:"directory,omitempty"`
	// Superseded: durch eine andere Version desselben Typs abgelöst, aber noch in Benutzung. Starts ohne Versionsangabe (Workflows)
	// nehmen die nicht abgelöste Version.
	Superseded bool `json:"superseded,omitempty"`
	// HostBound: der Node-Typ braucht Hardware an seinem Host (z. B. DeckLink-Karte, USB-Gerät) und
	// darf nie automatisch umgezogen werden (Wartungsmodus, Überlast-Eskalation).
	HostBound bool `json:"hostBound,omitempty"`
	// Latency (D8 Teil 1/2, ARCHITECTURE.md §15.1 Punkt 1/2) spiegelt
	// omp_node_sdk::LatencyInfo (nodes/omp-node-sdk/src/descriptor.rs) —
	// von Hand gepflegt parallel zur Rust-Konstante im jeweiligen Node,
	// bewusst statisch statt eines gelernten Laufzeitprofils wie
	// profiles.Store (Nutzerentscheidung 2026-07-30, docs/decisions.md
	// Nachtrag 112): die Werte sind pro Node-Typ deterministisch (keine
	// Lastabhängigkeit wie CPU/RAM) und müssen VOR dem ersten Start
	// bekannt sein, wenn workflows.Service.Start() das Latenzbudget prüft
	// — ein gelerntes Profil hätte dafür ein Henne-Ei-Bootstrap-Problem
	// (unbekannt bis zum ersten Lauf). Gleiches Zwei-Quellen-Risiko wie
	// ExpectedResources oben, bewusst in Kauf genommen. Optional — ein
	// Node-Typ ohne dieses Feld bleibt gültig, der Latenz-Budget-Rechner
	// behandelt ihn dann als "Latenz unbekannt" (§15.2).
	Latency *CatalogLatency `json:"latency,omitempty"`
	// Anchor (Kapitel 39.6) markiert einen Ausgangs-Anker wie `omp-playout-buffer`: ein Node, der als
	// festes Ende eines Workflow-Graphen gedacht ist. Rollen dieses Typs lassen sich im Editor nicht
	// löschen; fehlt in einem Workflow jede Anker-Rolle, warnt die Start-Vorschau. Optional (Standard
	// false) — ohne Feld unverändertes Verhalten.
	Anchor bool `json:"anchor,omitempty"`
	// MediaKind (Kapitel 89, Radio): "audio" = reiner Ton-Typ (kein Bild), "any" = trägt Bild und Ton gleichermaßen
	// (Recorder, Gateways), leer = Bildtyp. Ein Workflow, der nur aus "audio"/"any"-Rollen besteht und mindestens eine
	// "audio"-Rolle hat, ist ein Ton-Workflow: dort entfällt die Warnung vor dem fehlenden Bild-Ausgangs-Anker.
	MediaKind string `json:"mediaKind,omitempty"`
	// Network deklariert, dass dieser Node-Typ Datenverkehr über die
	// Netzwerkkarte des Hosts erzeugt (Gateways; MXL zwischen Nodes auf
	// einem Host ist Shared Memory und belastet die NIC nicht). Grundlage
	// der Netz-Zeile im Scheduler (Nutzerwunsch 2026-10-01: Bandbreite der
	// Karte planen). Optional — ohne Feld gilt der Typ als netzneutral.
	Network *CatalogNetwork `json:"network,omitempty"`
	// MxlAccess (nur runner:"podman") mountet die lokale MXL-Shared-
	// Memory-Domain (OMP_MXL_DOMAIN, Default /dev/shm/omp-mxl) unverändert
	// in den Container — Default false. Bewusst kein globales Verhalten für
	// jeden Podman-Import: das ist eine echte Vertrauens-Erweiterung
	// gegenüber nur schwach per C9 geprüftem Fremdcode (derselbe Grund,
	// warum runPodmanEntry kein --network=host nutzt, s. podman.go), also
	// nur für Katalog-Einträge, die es explizit setzen (admin-only Import,
	// s. httpapi ImportCatalogEntry).
	MxlAccess bool `json:"mxlAccess,omitempty"`
	// MediaRead (nur runner:"podman") hängt die Medienverzeichnisse des Betreibers (Umgebung OMP_MEDIA_MOUNTS, absolute Pfade durch `:` getrennt)
	// schreibgeschützt und mit gleichem Pfad ein — für Nodes, die Dateien lesen müssen, die der Orchestrator ihnen als Pfad nennt (Datei-Untertitel).
	// Ohne gesetzte Umgebung wird nichts eingehängt. Vertrauens-Erweiterung wie MxlAccess: nur auf ausdrücklichen Eintrag.
	MediaRead bool `json:"mediaRead,omitempty"`
	// TemplateLibrary (nur runner:"podman") hängt die Grafik-Vorlagenbibliothek (OMP_OGRAF_TEMPLATES, absoluter Pfad) beschreibbar ein.
	// Ohne gesetzte Umgebung nutzt der Container wie bisher die Vorlagen in seinem Datenvolumen. Opt-in wie MediaRead.
	TemplateLibrary bool `json:"templateLibrary,omitempty"`
	// HostNetwork (nur runner:"podman") startet den Container im Netz des Hosts (`--network=host`) statt im Bridge-Netz — für Nodes,
	// die viele oder wechselnde UDP-Ports brauchen (WebRTC-Medienpfad der Intercom-Sprechstellen). Dann entfallen Port-Veröffentlichung
	// und Adress-Umschreibung. Vertrauens-Erweiterung wie MxlAccess: nur auf ausdrücklichen Eintrag (admin-only Import).
	HostNetwork bool `json:"hostNetwork,omitempty"`
	// DataDir (nur runner:"podman") ist ein Pfad im Container, der auf ein benanntes Volume `omp-data-<Typ>` zeigt: Einstellungen des
	// Nodes überleben Neustarts. Das Volume verschwindet, wenn die letzte Version des Typs aus dem Katalog entfernt wird.
	DataDir string `json:"dataDir,omitempty"`
	// ExtraPort (nur runner:"podman") veröffentlicht einen ZWEITEN,
	// vorab vom Launcher gewählten Port (`podman run -p`, s. podman.go)
	// und teilt ihn dem Container als OMP_EXTRA_PORT mit — für Nodes, die
	// neben dem regulären Node-Contract-Port (OMP_PORT, gepuffertes
	// extra_route/RawResponse) einen zweiten, echt streamenden Endpunkt
	// brauchen (Vorbild: omp-viewer/omp-multiviewers MJPEG-Vorschau,
	// omp-audio-mixers SSE-Metering — beides NATIVE Prozesse, deren
	// zweiter Port ohne jede Veröffentlichung schon erreichbar ist, weil
	// kein Container-Netzwerk-Namensraum dazwischenliegt). Ein Container
	// braucht dieselbe Fähigkeit explizit veröffentlicht, sonst bleibt
	// sein zweiter Port von außen unerreichbar (live gefunden:
	// PIPELINE-CONTROLLER-Microservice, `nodes/omp-pipeline-controller`s
	// `eventsUrl`-Parameter für echtes SSE-Streaming von `/events`, das
	// der gepufferte Haupt-Proxy prinzipbedingt nicht liefern kann).
	// Default false: wie MxlAccess ein bewusster Opt-in, kein globales
	// Verhalten für jeden Podman-Import.
	ExtraPort bool `json:"extraPort,omitempty"`
	// MxlMountPath (nur runner:"podman" mit mxlAccess): Pfad, unter dem die MXL-Domain im Container liegt (Standard: gleicher Pfad wie
	// auf dem Host). Für Fremd-Funktionen mit festem Pfad (z. B. /Volumes/mxl).
	MxlMountPath string `json:"mxlMountPath,omitempty"`
	// KeepID (nur runner:"podman"): `--userns=keep-id`, damit der Container in die Host-Domain schreiben darf (rootless Podman).
	KeepID bool `json:"keepId,omitempty"`
	// GPU (nur runner:"podman"): "nvidia" oder "dri", s. podmanrun.Entry.GPU.
	GPU string `json:"gpu,omitempty"`
	// Foreign (nur runner:"podman"): Fremdfunktion mit eigener NMOS-Node und eigener Oberfläche, die unseren Node-Contract
	// (descriptor.json, Parameter) nicht spricht. Der Import überspringt dann die Contract-Aufnahmeprüfung; geprüft wird nur,
	// dass das Image lokal vorhanden ist. Die Einstellungen nimmt die Funktion über ihre eigene Oberfläche entgegen.
	Foreign bool `json:"foreign,omitempty"`
	// ForeignState (nur mit foreign): Zustand dieser Funktion über config/export und config/import sichern und wiederherstellen (Snapshots,
	// Workflow-Stop/Start, Instanz-Umzug; internal/foreignstate). Nur einschalten, wo der Import geprüft ist — ein Import kann eine Funktion
	// zum Absturz bringen. Ohne Feld hat der Node keine /state-Route (wie bisher).
	ForeignState bool `json:"foreignState,omitempty"`
	// Realtime (Handbuch Kap. 10): CPU-Pinning/Priorität des Prozesses (nur runner:"process").
	Realtime *CatalogRealtime `json:"realtime,omitempty"`
}

// DirectoryOrigin hält fest, woher ein Eintrag stammt und was der Administrator bestätigt hat.
type DirectoryOrigin struct {
	SourceID    string    `json:"sourceId"`
	Source      string    `json:"source"`
	ImageRef    string    `json:"imageRef"` // repository@sha256:… aus dem Verzeichnis
	ImageID     string    `json:"imageId"`
	Permissions []string  `json:"permissions"`
	ImportedBy  string    `json:"importedBy,omitempty"`
	ImportedAt  time.Time `json:"importedAt"`
}

// CatalogNetwork beschreibt den NIC-Bedarf eines Node-Typs. Direction ist
// aus Sicht des Hosts: "in" = Empfang (Rx), "out" = Senden (Tx), "both" =
// beides in gleicher Höhe (Gateways, die einen Strom durchreichen).
//
// Kind "video" rechnet Breite × Höhe × Framerate × BitsPerPixel ×
// Overhead (Standard 1,05 für RTP/UDP/IP). Sind Width/Height/Fps gesetzt,
// ist das Format des Node-Typs fest verdrahtet und gilt unverändert; sonst
// folgt es der Rolle (Format, Workflow-Programmformat oder verbundene
// Rolle). Estimated markiert Werte, die auf einer Annahme beruhen (z. B.
// ausgehandeltes Pixelformat). Kind "fixed" nimmt den Nennwert Mbps
// (WebRTC, immer ein Schätzwert); Kind "audio" rechnet L24-Audio aus
// Kanälen und Abtastrate samt Paket-Headern.
type CatalogNetwork struct {
	Direction    string  `json:"direction"`
	Kind         string  `json:"kind"`
	BitsPerPixel float64 `json:"bitsPerPixel,omitempty"`
	Overhead     float64 `json:"overhead,omitempty"`
	Width        uint32  `json:"width,omitempty"`
	Height       uint32  `json:"height,omitempty"`
	Fps          float64 `json:"fps,omitempty"`
	Estimated    bool    `json:"estimated,omitempty"`
	Mbps         float64 `json:"mbps,omitempty"`
	// Kind "audio": AES67/L24, Paketzeit 1 ms (AES67-Standard, `a=ptime:1`).
	Channels   int `json:"channels,omitempty"`
	SampleRate int `json:"sampleRate,omitempty"`
}

// LatencyRange ist ein Latenzbereich in Frames (Video) bzw. Samples
// (Audio, Grain-Rate des betroffenen Flows) — identisches Shape zu
// omp_node_sdk::LatencyRange.
type LatencyRange struct {
	MinLatencyFrames uint32 `json:"minLatencyFrames"`
	MaxLatencyFrames uint32 `json:"maxLatencyFrames"`
}

// CatalogLatency spiegelt omp_node_sdk::LatencyInfo — getrennt nach
// Medienart (§15.1 Punkt 5), da ein Video-Frame-Budget kein
// automatisches Audio-/Daten-Budget ist.
type CatalogLatency struct {
	Video *LatencyRange `json:"video,omitempty"`
	Audio *LatencyRange `json:"audio,omitempty"`
	Data  *LatencyRange `json:"data,omitempty"`
	// SupportsDelayCompensation (D8 Teil 3, ARCHITECTURE.md §15.1 Punkt
	// 3) spiegelt omp_node_sdk::LatencyInfo.supports_delay_compensation
	// — true, wenn der Node zusätzlich `POST /methods/setOutputDelay
	// {"frames": N}` unterstützt. Node-Ebene, nicht pro Medienart (wie
	// Video/Audio/Data oben), da ein Node entweder die Fähigkeit hat
	// oder nicht.
	SupportsDelayCompensation bool `json:"supportsDelayCompensation,omitempty"`
	// DelaysAudio: `setOutputDelay` hält auch den Ton zurück (nicht nur das Bild).
	DelaysAudio bool `json:"delaysAudio,omitempty"`
}

// LoadCatalog liest und validiert die Katalog-Datei unter path. Ein
// fehlender/leerer "runner" wird als "process" behandelt (Default aus
// ARCHITECTURE.md §6.2).
//
// Relative Pfad-Kommandos (z. B. "../nodes/target/debug/omp-source") sind
// in `deploy/catalog.json` bewusst relativ zum Katalog-**Verzeichnis**
// geschrieben (`deploy/`), nicht relativ zum cwd des Orchestrator-
// Prozesses — der Prozess hat mit den absoluten `OMP_UI_DIR`/
// `OMP_DATA_DIR`-Pfaden aus `deploy/dev/start-omp.sh` gar keine
// verlässliche Cwd-Konvention mehr (Kommentar dort: "so kann der Prozess
// ohne umschließende cd-Subshell gestartet werden"). Ohne diese Auflösung
// bricht `POST /api/v1/instances` (C8) je nach Startverzeichnis mit
// "no such file or directory" — hier gefunden und behoben beim
// C10-Verifikationslauf (`UMSETZUNG.md`), kein C10-spezifisches Verhalten.
// Bare-Kommandos ohne Pfadtrenner (z. B. "true", zukünftig "podman") sind
// PATH-Lookups und bleiben unverändert.
func LoadCatalog(path string) ([]CatalogEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("launcher: read catalog %s: %w", path, err)
	}

	var entries []CatalogEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("launcher: parse catalog %s: %w", path, err)
	}

	catalogDir := filepath.Dir(path)
	for i := range entries {
		if entries[i].Runner == "" {
			entries[i].Runner = runnerProcess
		}
		if entries[i].Type == "" {
			return nil, fmt.Errorf("launcher: catalog entry %d has no type", i)
		}
		switch entries[i].Runner {
		case runnerPodman:
			if !podmanrun.ValidGPU(entries[i].GPU) {
				return nil, fmt.Errorf("launcher: catalog entry %q: gpu must be \"nvidia\" or \"dri\"", entries[i].Type)
			}
			if entries[i].Image == "" {
				return nil, fmt.Errorf("launcher: catalog entry %q (runner podman) has no image", entries[i].Type)
			}
		default:
			if len(entries[i].Command) == 0 {
				return nil, fmt.Errorf("launcher: catalog entry %q has an empty command", entries[i].Type)
			}
			cmdPath := entries[i].Command[0]
			if strings.ContainsRune(cmdPath, '/') && !filepath.IsAbs(cmdPath) {
				entries[i].Command[0] = filepath.Join(catalogDir, cmdPath)
			}
		}
	}

	return entries, nil
}

const (
	originNative     = "native"
	originThirdParty = "third-party"

	nativeVendor  = "OpenMediaPlatform"
	nativeLicense = "Apache-2.0"
)

// ownPackage: eigener Node, als lokal gebautes Container-Image importiert (Intercom-, OGraf-, Untertitel-Paket).
func (e CatalogEntry) ownPackage() bool {
	return !e.Foreign && strings.HasPrefix(e.Type, "omp-") && strings.HasPrefix(e.Image, "localhost/omp-") &&
		(e.Vendor == "" || e.Vendor == nativeVendor)
}

// withOrigin ergänzt die Herkunft für die Ausgabe. Nativ ist nur ein mitgelieferter eigener Node (statischer Katalog, `omp-`-Typ,
// weder Fremdfunktion noch mit abweichendem Anbieter) oder ein eigenes Container-Paket; alles andere gilt als Drittanbieter, fehlende Angaben bleiben leer.
func (e CatalogEntry) withOrigin(imported bool) CatalogEntry {
	own := !imported && !e.Foreign && e.Vendor == "" && strings.HasPrefix(e.Type, "omp-")
	if imported {
		own = e.ownPackage()
	}
	if !own {
		e.Origin = originThirdParty
		return e
	}
	e.Origin, e.Vendor, e.License = originNative, nativeVendor, nativeLicense
	if imported && e.SoftwareVersion == "" {
		e.SoftwareVersion = e.Version // Paketversion = Stand, aus dem das Image gebaut wurde
	}
	if e.SoftwareVersion == "" {
		e.SoftwareVersion = version.Release
	}
	if e.SoftwareVersion == "" {
		e.SoftwareVersion = version.Version
	}
	return e
}
