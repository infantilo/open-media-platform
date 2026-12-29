package httpapi

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/catalogdist"
	"log/slog"
	"net/http"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/instancemigrate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxldomains"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/support"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// newID erzeugt eine zufällige Hex-ID — gleiche kleine, paketlokale
// Dopplung wie workflows.newID/snapshots.newID (keine gemeinsame Util-
// Datei nur für diese eine Zeile), hier für die je-Claim-eindeutige
// "role" in handlePostInstance (s. dortige Doku).
func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// mergeInstanceMetrics reichert list um die zuletzt vom Host-Agent
// gemeldeten CPU%/RSS-Werte entfernter Instanzen an (Kapitel 14 Teil 2,
// docs/END-GOAL-FEATURES.md §14.3b) — lokale Instanzen tragen ihren
// Sample-Stand bereits über launcher.Launcher.List() (dortiges
// sampleLocalResources()), diese Funktion ergänzt nur, was dort noch
// fehlt (HostID gesetzt, CPUPercent noch nil). Launcher kennt das
// hosts-Paket bewusst nicht (s. Launcher.Run-Doku) — das Mischen der
// beiden Telemetrie-Quellen passiert deshalb hier, wo ohnehin beide
// Services verdrahtet sind.
func mergeInstanceMetrics(list []launcher.Instance, hostMetrics HostMetricsReader) {
	for i := range list {
		if list[i].ExecHost() == "" || list[i].CPUPercent != nil {
			continue
		}
		m, ok := hostMetrics.Get(list[i].ExecHost())
		if !ok {
			continue
		}
		for _, im := range m.Instances {
			if im.InstanceID != list[i].ID {
				continue
			}
			cpu, rss := im.CPUPercent, im.RSSBytes
			list[i].CPUPercent = &cpu
			list[i].RSSBytes = &rss
			list[i].GPUPercent = im.GpuPercent
			list[i].GPUMemBytes = im.GpuMemBytes
			list[i].Outdated = list[i].Outdated || im.Outdated // Kapitel 29: Options-Änderung bleibt erhalten
			break
		}
	}
}

// handleCatalog liefert GET /api/v1/catalog (UMSETZUNG.md C8).
func handleCatalog(svc LauncherService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cat := svc.Catalog()
		if lang := requestLang(r); lang != "" {
			loc := make([]launcher.CatalogEntry, len(cat))
			for i, e := range cat {
				loc[i] = e.Localized(lang)
			}
			cat = loc
		}
		writeJSON(w, http.StatusOK, cat)
	}
}

// requestLang liefert den Sprachcode aus Accept-Language ("en"), "" für die
// Grundsprache Deutsch. Die UI sendet den Header bei jedem API-Aufruf.
func requestLang(r *http.Request) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Accept-Language"))), "en") {
		return "en"
	}
	return ""
}

// handlePostCatalogEntry liefert POST /api/v1/catalog (§17 Teil 4,
// docs/END-GOAL-FEATURES.md §17.3d/§17.4, Nutzerentscheidung
// 2026-07-20: Podman-Container-Import mit C9-Mindestprüfung). Der
// eigentliche Admission-Check (Kandidat testweise als Wegwerf-Container
// starten, tools/contract-check/checker.Run laufen lassen) passiert
// vollständig innerhalb von svc.ImportCatalogEntry — dieser Handler
// reicht den Request-Body nur durch und übersetzt das Ergebnis in
// HTTP-Statuscodes. requireVerbGlobal(authz.VerbAdmin, ...) (server.go)
// bewusst so streng wie POST /api/v1/instances: ein Import startet
// mindestens kurzzeitig einen Fremd-Container.
func handlePostCatalogEntry(svc LauncherService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var entry launcher.CatalogEntry
		if err := json.NewDecoder(r.Body).Decode(&entry); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		// Herkunft aus dem Verzeichnis belegt nur der Import von dort (internal/funcdir), nicht eine mitgeschickte Angabe.
		entry.Directory, entry.Superseded = nil, false

		if err := svc.ImportCatalogEntry(entry); err != nil {
			writeCatalogImportError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, entry)
	}
}

// handleDeleteCatalogEntry liefert DELETE /api/v1/catalog/<type> (§17
// Teil 4/5) — entfernt einen zuvor importierten Eintrag; statische
// Einträge aus deploy/catalog.json sind darüber nie löschbar (s.
// launcher.ErrCatalogTypeNotImported). Optionaler `?version=`-Query-
// Parameter (§17 Teil 5: mehrere Versionen desselben Typs) — fehlt er,
// wird "" angenommen (unverändertes Verhalten für unversionierte
// Importe aus §17 Teil 4).
func handleDeleteCatalogEntry(svc LauncherService, dist CatalogDistributor) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := svc.RemoveCatalogEntry(r.PathValue("type"), r.URL.Query().Get("version")); err != nil {
			writeCatalogImportError(w, err)
			return
		}
		// Kap. 85: auch von den Hosts aufräumen, auf die der Typ verteilt wurde (Soll-Zustand „entfernt“).
		if dist != nil {
			if err := dist.Withdraw(r.PathValue("type"), r.URL.Query().Get("version"), nil); err != nil {
				slog.Warn("catalog: Entfernen von den Hosts nicht vorgemerkt", "type", r.PathValue("type"), "error", err)
			}
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// writeCatalogImportError übersetzt die launcher-Fehler rund um Import/
// Entfernen eines Katalog-Eintrags in passende HTTP-Statuscodes —
// eigene Funktion statt writeLauncherError-Erweiterung, da diese
// Fehlerfamilie (inkl. *ErrAdmissionCheckFailed mit vollem
// Contract-Check-Report) komplett anders aussieht als die
// Start/Stop-Fehler dort.
func writeCatalogImportError(w http.ResponseWriter, err error) {
	var admissionErr *launcher.ErrAdmissionCheckFailed
	switch {
	case errors.As(err, &admissionErr):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":   "admission check failed",
			"results": admissionErr.Results,
		})
	case errors.Is(err, launcher.ErrCatalogInvalidEntry), errors.Is(err, launcher.ErrCatalogMissingOrigin):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, launcher.ErrCatalogImageMissing):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	case errors.Is(err, launcher.ErrCatalogTypeExists):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, launcher.ErrCatalogTypeNotImported):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, launcher.ErrCatalogTypeInUse):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, launcher.ErrCatalogImportUnavailable):
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// handleListInstances liefert GET /api/v1/instances. Seit Kapitel 14
// Teil 2 mit CPU%/RSS pro Instanz: lokal von svc.List() selbst
// mitgeliefert, für entfernte (HostID gesetzt) Instanzen hier per
// mergeInstanceMetrics aus der zuletzt empfangenen Host-Agent-Telemetrie
// nachgetragen.
func handleListInstances(svc LauncherService, hostMetrics HostMetricsReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list := instancesWithOutdated(svc)
		mergeInstanceMetrics(list, hostMetrics)
		// Kap. 149: der Leader zeigt auch, was auf den Rechnern der anderen Mitglieder läuft.
		if fl, ok := svc.(foreignLocals); ok {
			list = append(list, fl.ForeignLocals()...)
		}
		writeJSON(w, http.StatusOK, redactInstances(list))
	}
}

// redactInstances schwärzt Start-Umgebung und Absturzmeldung (stderr-Ende) für die API-Antwort (Kap. 119.1):
// beide sieht jeder Angemeldete. Gibt eine Kopie zurück — der Stand im Launcher wird für Neustarts gebraucht.
func redactInstances(list []launcher.Instance) []launcher.Instance {
	out := make([]launcher.Instance, len(list))
	for i, in := range list {
		in.ExtraEnv = support.RedactEnv(in.ExtraEnv)
		in.CrashMessage = support.RedactText(in.CrashMessage)
		out[i] = in
	}
	return out
}

// InstancesWithMetrics liefert die Instanzen samt CPU/RAM (lokal vom Launcher, entfernt aus der Host-Telemetrie) — für Flugschreiber und
// Momentaufnahmen außerhalb dieses Pakets.
func InstancesWithMetrics(svc LauncherService, hostMetrics HostMetricsReader) []launcher.Instance {
	list := instancesWithOutdated(svc)
	mergeInstanceMetrics(list, hostMetrics)
	return list
}

// handlePostInstance liefert POST /api/v1/instances: {"type":
// "<catalogType>"} startet eine neue Instanz lokal; ein zusätzliches
// {"hostId": "<hostId>"} (ARCHITECTURE.md §18.5, UMSETZUNG.md D6 Teil
// 2) startet sie stattdessen auf dem entsprechend registrierten
// Remote-Host. Fehlt hostId, unverändertes Verhalten seit C8. Ein
// optionales {"version": "..."} (§17 Teil 5) wählt zwischen mehreren
// importierten Versionen desselben Typs — fehlt es und ist der Typ
// eindeutig (statisch oder nur einmal importiert), unverändertes
// Verhalten; ist er mehrdeutig, liefert svc.Start
// ErrCatalogVersionAmbiguous (HTTP 409, s. writeLauncherError). Ein
// optionales {"label": "..."} (Nutzerwunsch 2026-07-28) ersetzt das
// automatisch generierte "<Typ> (<Kurz-ID>)"-Label — landet u. a. als
// NMOS-Sender-Label und macht die Quelle dadurch in Kreuzschienen-
// Dropdowns (Bild-/Audiomischer) sinnvoll benennbar.
//
// Live gefundener Bug (2026-08-07): ein per Katalog manuell gestarteter
// Control-Plane-Node (Service.IsControlPlaneNodeType, z. B.
// `omp-playout-automation`) bekam bislang GAR KEINE Rollenbindung —
// diese entsteht bisher nur in workflows.Service.runStart, workflow-
// gescopt auf `wf.ID`. Ohne Workflow-Kontext blieb sein Service-Token
// (POST /api/v1/instances/<id>/service-token, dasselbe Secret-Verfahren)
// zwar ausstellbar, aber auf jedem Ziel-Node wirkungslos: sowohl
// authz.Store.Check (nur workflow_id = "") als auch CheckWorkflow
// (verlangt eine Workflow-Rolle des Ziel-Nodes, s. dortige Doku "z. B.
// eine manuell über den Katalog gestartete Instanz") schlagen fehl ->
// `requireVerbOnNode` liefert 403 auf jeden proxierten params-/methods-
// Aufruf, z. B. omp-playout-automations `append()` gegen einen ebenso
// manuell gestarteten Player. Fix: dieselbe Bindung wie beim Workflow-
// Start, aber mit leerem workflowId (= globaler/Node-gescopter Scope,
// "unverändertes Vor-Kapitel-12-Teil-4-Verhalten", s. authz.Store.Create-
// Doku) statt eines Workflow-Scopes, den es hier gar nicht gibt — best
// effort wie beim Workflow-Pfad, ein Fehler hier bricht den Start nicht ab.
// Nutzerfund 2026-08-20 ("deklink node crasht immer noch beim start"):
// ein per Node-Katalog/Instanzen-Tab DIREKT gestarteter `omp-capture-card`
// (kein Workflow-Kontext) durchlief NIE workflows.Service.Start()s
// claimIOPortsForStart — selbst nach dessen Fix (D13-Portweitergabe,
// s. workflows/ioports.go) startete diese Instanz weiterhin mit dem
// eingebauten Default (device-number=0, ingest) und lief auf jedem Host
// ohne echte Karte an genau diesem Index in denselben Crash-Loop. Fix:
// derselbe Claim-Mechanismus, jetzt auch am direkten Start-Pfad — ein
// optionales `{"requiredIoPort":{"cardType":"decklink","direction":
// "in"|"out"}}` im Body claimt VOR dem Start atomar einen passenden
// freien Port (bevorzugt auf `hostId`, falls gesetzt — "kein stiller
// Fallback auf einen anderen Host", dieselbe Linie wie
// workflows.Service.claimIOPortsForStart), übersetzt ihn über
// `workflows.IoPortExtraEnv` in die vom Node gelesenen Umgebungs-
// variablen und trägt bei Erfolg die tatsächliche Instanz-ID auf dem
// Claim nach (rein für die Anzeige in `GET /api/v1/hosts`, best effort).
// `ioPortStore` darf nil sein (kein I/O-Port-Inventar konfiguriert) —
// dann wird eine Anfrage MIT requiredIoPort ehrlich abgelehnt statt
// still zu ignorieren (gleiche Regel wie am Workflow-Pfad).
func handlePostInstance(svc LauncherService, authzStore AuthzChecker, ioPortStore IOPortInventoryStore, isControlPlane func(string) bool, domains MXLDomainStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Type           string                       `json:"type"`
			Version        string                       `json:"version"`
			HostID         string                       `json:"hostId"`
			Label          string                       `json:"label"`
			RequiredIOPort *workflows.IOPortRequirement `json:"requiredIoPort,omitempty"`
			// Options: Instanz-Optionswerte aus dem Startdialog (Schlüssel wie im Optionsschema des Node-Typs).
			Options map[string]string `json:"options,omitempty"`
			// Domain: Name einer getrennten MXL-Domain (Kap. 103); leer/"default" = Standarddomain.
			Domain string `json:"domain,omitempty"`
			// TargetDomain: nur für omp-mxl-bridge — Domain der geschriebenen Flows (Ausgang).
			TargetDomain string `json:"targetDomain,omitempty"`
			// WorkflowID: Start aus einem geöffneten Workflow heraus. Der Node trägt dann dessen Tag, sonst blendet ihn z. B.
			// der Multiviewer desselben Workflows aus (die Zugehörigkeit selbst entsteht über runtime-roles).
			WorkflowID string `json:"workflowId,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		if body.Type == "omp-mxl-bridge" && (body.TargetDomain == "" || body.TargetDomain == body.Domain) {
			http.Error(w, "omp-mxl-bridge needs a targetDomain different from its own domain", http.StatusBadRequest)
			return
		}
		if body.Type != "omp-mxl-bridge" && body.TargetDomain != "" {
			http.Error(w, "targetDomain is only valid for omp-mxl-bridge", http.StatusBadRequest)
			return
		}
		domainEnv, derr := domainStartEnv(domains, body.Domain, body.TargetDomain)
		if derr != nil {
			status := http.StatusBadRequest
			if errors.Is(derr, mxldomains.ErrNotFound) {
				status = http.StatusNotFound
			}
			http.Error(w, derr.Error(), status)
			return
		}
		// Direkter Katalog-Start hat keinen Workflow-Kontext, also
		// normalerweise kein extraEnv (Kapitel 15, s. launcher.Launcher.
		// Start-Doku) — Nodes laufen mit ihren Katalog-/Programm-Defaults,
		// AUSSER die Anfrage deklariert requiredIoPort (s. Funktionsdoku).
		hostID := body.HostID
		var extraEnv map[string]string
		var claimedHostID, claimedPortID string
		var claimRole string
		if body.RequiredIOPort != nil {
			if body.RequiredIOPort.CardType == "" {
				http.Error(w, "requiredIoPort.cardType must not be empty", http.StatusBadRequest)
				return
			}
			explicit := len(body.RequiredIOPort.Ports) > 0
			if !explicit && body.RequiredIOPort.Direction != "in" && body.RequiredIOPort.Direction != "out" && body.RequiredIOPort.Direction != "both" {
				http.Error(w, `requiredIoPort.direction must be "in", "out" or "both"`, http.StatusBadRequest)
				return
			}
			if ioPortStore == nil {
				http.Error(w, "instance needs an I/O port but no I/O port inventory is configured on this orchestrator", http.StatusBadRequest)
				return
			}
			// Eindeutiger (workflowId="", role)-Schlüssel je Claim-Versuch
			// (s. Funktionsdoku) — Store.Release/UpdateInstanceID schlagen
			// beide auf (workflow_id, role) nach; ein wiederverwendeter
			// fester role-Wert über mehrere gleichzeitige Direkt-Starts
			// hinweg würde deren Claims live gefunden nicht mehr
			// unterscheidbar machen.
			id, err := newID()
			if err != nil {
				http.Error(w, "failed to generate claim id", http.StatusInternalServerError)
				return
			}
			claimRole = "direct:" + body.Type + ":" + id
			var ok bool
			if explicit {
				// Start-Assistent (Kap. 76): genau diese Anschlüsse der Karte belegen, alles oder nichts.
				if hostID == "" {
					http.Error(w, "requiredIoPort.ports needs hostId", http.StatusBadRequest)
					return
				}
				env, perr := workflows.CardPortsEnv(body.RequiredIOPort.CardType, body.RequiredIOPort.Ports, "")
				if perr != nil {
					http.Error(w, perr.Error(), http.StatusBadRequest)
					return
				}
				okAll, conflict, cerr := ioPortStore.ClaimPorts(hostID, body.RequiredIOPort.Ports, "", claimRole, "")
				if cerr != nil {
					http.Error(w, "claim io ports: "+cerr.Error(), http.StatusInternalServerError)
					return
				}
				if !okAll {
					http.Error(w, fmt.Sprintf("port %q on host %q does not exist or is already in use", conflict, hostID), http.StatusConflict)
					return
				}
				claimedHostID, claimedPortID, extraEnv = hostID, "", env
			} else {
				claimedHostID, claimedPortID, ok, err = ioPortStore.Claim(body.RequiredIOPort.CardType, body.RequiredIOPort.Direction, hostID, "", claimRole, "")
				if err != nil {
					http.Error(w, "claim io port: "+err.Error(), http.StatusInternalServerError)
					return
				}
				if !ok {
					if hostID != "" {
						http.Error(w, fmt.Sprintf("needs a free %s/%s port on host %q, none available (no silent fallback to another host)", body.RequiredIOPort.CardType, body.RequiredIOPort.Direction, hostID), http.StatusBadRequest)
					} else {
						http.Error(w, fmt.Sprintf("needs a free %s/%s port, none available on any host", body.RequiredIOPort.CardType, body.RequiredIOPort.Direction), http.StatusBadRequest)
					}
					return
				}
				hostID = claimedHostID
				extraEnv = workflows.IoPortExtraEnv(body.RequiredIOPort, claimedPortID)
			}
		}

		if domainEnv != nil {
			if extraEnv == nil {
				extraEnv = map[string]string{}
			}
			for k, v := range domainEnv {
				extraEnv[k] = v
			}
		}

		if body.WorkflowID != "" {
			if extraEnv == nil {
				extraEnv = map[string]string{}
			}
			extraEnv["OMP_WORKFLOW_ID"] = body.WorkflowID
		}

		var inst launcher.Instance
		var err error
		if len(body.Options) > 0 {
			ws, ok := svc.(interface {
				StartWithOptions(nodeType, version, hostID, customLabel string, extraEnv, options map[string]string) (launcher.Instance, error)
			})
			if !ok {
				http.Error(w, "start options not supported", http.StatusNotImplemented)
				return
			}
			inst, err = ws.StartWithOptions(body.Type, body.Version, hostID, body.Label, extraEnv, body.Options)
		} else {
			inst, err = svc.StartLabeled(body.Type, body.Version, hostID, body.Label, extraEnv)
		}
		if err != nil {
			if claimRole != "" {
				var relErr error
				if claimedPortID == "" {
					for _, pid := range body.RequiredIOPort.Ports {
						if e := ioPortStore.ReleasePort(claimedHostID, pid); e != nil {
							relErr = e
						}
					}
				} else {
					relErr = ioPortStore.ReleasePort(claimedHostID, claimedPortID)
				}
				if relErr != nil {
					slog.Warn("launcher: rollback: release io port claim after failed start failed", "type", body.Type, "error", relErr)
				}
			}
			writeLauncherError(w, err)
			return
		}

		if claimRole != "" {
			if err := ioPortStore.UpdateInstanceID("", claimRole, inst.ID); err != nil {
				slog.Warn("launcher: update io port claim instance id failed", "instance", inst.ID, "error", err)
			}
		}

		if isControlPlane(body.Type) {
			if _, err := authzStore.Create(inst.ID, "", authz.AnyNode, authz.VerbOperate); err != nil {
				slog.Warn("launcher: failed to provision service-token role binding for manually started instance",
					"instance", inst.ID, "type", body.Type, "error", err)
			}
		}

		writeJSON(w, http.StatusOK, inst)
	}
}

// instanceDiscarder ist der optionale Teil des Launchers für „Eintrag entfernen“ (launcher.Launcher.Discard).
type instanceDiscarder interface{ Discard(id string) error }

// handleDeleteInstance liefert DELETE /api/v1/instances/<id>. Gibt einen
// per handlePostInstance geclaimten I/O-Port wieder frei (Nutzerfund
// 2026-08-20, s. dortige Doku) — best effort wie UpdateInstanceID, ein
// Fehler hier verhindert nicht den eigentlichen Stop; `ReleasePort`
// selbst ist ein No-Op, wenn diese Instanz nie einen Port geclaimt hatte
// (kein passender Claim-Datensatz gefunden).
func handleDeleteInstance(svc LauncherService, ioPortStore IOPortInventoryStore, bridges BridgeCleaner) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		// ?forget=true: Eintrag mit vorgemerktem Stop ohne Bestätigung des Hosts entfernen (Host dauerhaft weg).
		stop := svc.Stop
		if r.URL.Query().Get("forget") == "true" {
			d, ok := svc.(instanceDiscarder)
			if !ok {
				http.Error(w, "discarding instances is not supported", http.StatusNotImplemented)
				return
			}
			// erst entfernen: bei Ablehnung bleiben Brücken und Port-Belegung unangetastet
			if err := d.Discard(id); err != nil {
				writeLauncherError(w, err)
				return
			}
			stop = func(string) error { return nil }
		}
		if bridges != nil {
			if n := bridges.RemoveBridgesOf(r.Context(), id); n > 0 {
				slog.Info("launcher: Host-Brücken der Instanz entfernt", "instance", id, "members", n)
			}
		}
		if err := stop(id); errors.Is(err, launcher.ErrStopDeferred) {
			// Host nicht erreichbar: der Stop ist vorgemerkt und wird nachgeholt (Instance.stopPending). Der I/O-Port
			// bleibt bis dahin belegt — die Instanz kann dort noch laufen.
			writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true, "deferred": true})
			return
		} else if err != nil {
			writeLauncherError(w, err)
			return
		}
		if ioPortStore != nil {
			if err := ioPortStore.ReleaseClaimedByInstance(id); err != nil {
				slog.Warn("launcher: release io port claim on instance stop failed", "instance", id, "error", err)
			}
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// handlePatchInstance liefert PATCH /api/v1/instances/<id>: {"label": "..."}
// benennt eine laufende Instanz um (Nutzerwunsch 2026-10-09). Die Instanz-ID
// bleibt unverändert. Das Label wird im Launcher persistiert (gilt auch für
// Neustarts) und — falls die Instanz bereits als Node registriert ist — per
// POST /label an den Node gereicht, der seine NMOS-Ressourcen (Node, Device,
// Sender, Receiver) umbenennt und neu registriert. Ist der Node (noch) nicht
// erreichbar, bleibt das neue Label für den nächsten Start gespeichert und die
// Antwort enthält "applied": false.
func handlePatchInstance(svc LauncherService, nodes NodeLister, client *http.Client) http.HandlerFunc {
	if client == nil {
		client = http.DefaultClient
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Label string `json:"label"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		label := strings.TrimSpace(body.Label)
		if label == "" {
			http.Error(w, "label must not be empty", http.StatusBadRequest)
			return
		}
		id := r.PathValue("id")
		if err := svc.Rename(id, label); err != nil {
			writeLauncherError(w, err)
			return
		}
		applied := false
		for _, n := range nodes.List() {
			if n.InstanceID != id || n.APIBaseURL == "" {
				continue
			}
			payload, _ := json.Marshal(map[string]string{"label": label})
			req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, n.APIBaseURL+"/label", bytes.NewReader(payload))
			if err != nil {
				break
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := client.Do(req)
			if err != nil {
				slog.Warn("launcher: rename: node unreachable", "instance", id, "error", err)
				break
			}
			resp.Body.Close()
			applied = resp.StatusCode/100 == 2
			if !applied {
				slog.Warn("launcher: rename: node rejected label (älterer Node ohne /label?)", "instance", id, "status", resp.StatusCode)
			}
			break
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "label": label, "applied": applied})
	}
}

// handleMigrateInstance liefert POST /api/v1/instances/<id>/migrate
// (Kapitel 13 Teil 3) — s. instancemigrate.Service.MigrateInstance-Doku.
// Body: {"targetHostId": "..."} ("" oder fehlend = lokal, gleiche
// Konvention wie überall sonst). Asynchron wie Restart/Migrate bei
// Workflow-Rollen: liefert sofort zurück, der eigentliche Umzug läuft
// im Hintergrund weiter (per SSE/Poll auf /api/v1/instances bzw.
// /api/v1/graph beobachtbar).
func handleMigrateInstance(svc InstanceMigrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			TargetHostID string `json:"targetHostId"`
		}
		if r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
				return
			}
		}
		if err := svc.MigrateInstance(r.Context(), r.PathValue("id"), body.TargetHostID); err != nil {
			writeInstanceMigrateError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// handleMigratePreview liefert GET /api/v1/instances/<id>/migrate-preview?targetHostId=… (Kap. 108): was der Umzug
// täte (Brücken über Hostgrenzen mit Transport), ohne etwas zu verändern. Fehler wie beim Umzug selbst (409 mit Grund).
func handleMigratePreview(svc InstanceMigrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := svc.PreviewMigration(r.Context(), r.PathValue("id"), r.URL.Query().Get("targetHostId"))
		if err != nil {
			writeInstanceMigrateError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, p)
	}
}

func writeInstanceMigrateError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, instancemigrate.ErrUnknownInstance):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, instancemigrate.ErrSameHost), errors.Is(err, instancemigrate.ErrNotRegistered),
		errors.Is(err, instancemigrate.ErrWorkflowRole), errors.Is(err, instancemigrate.ErrMXLPeer):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func writeLauncherError(w http.ResponseWriter, err error) {
	var versionErr *launcher.ErrCatalogVersionAmbiguous
	switch {
	case errors.Is(err, launcher.ErrUnknownType), errors.Is(err, launcher.ErrUnknownInstance):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, launcher.ErrNotStopPending):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, launcher.ErrUnsupportedRunner), errors.Is(err, launcher.ErrInvalidStartOption):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, launcher.ErrRemoteUnavailable):
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	case errors.Is(err, catalogdist.ErrNotInstalled):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.As(err, &versionErr):
		// §17 Teil 5: Typ existiert, aber mehrdeutig ohne Version — 409
		// (wie ErrCatalogTypeExists/ErrCatalogTypeInUse: ein Konflikt mit
		// dem aktuellen Katalog-Zustand, kein "nicht gefunden").
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":    versionErr.Error(),
			"type":     versionErr.Type,
			"versions": versionErr.Versions,
		})
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
