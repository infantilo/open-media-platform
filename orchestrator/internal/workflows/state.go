package workflows

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"reflect"
	"sort"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
)

// Bugfix 2026-07-26 (docs/decisions.md Nachtrag 91 Punkt 4): "beim
// Workflow-Start fehlt gespeicherter Node-Zustand (PST/PGM, DSK/PIP-
// Quelle)". Nutzerentscheidung: automatisch letzter Stand vor Stop/
// Pause, kein separat gepflegter "Startzustand". Nutzt den bereits
// vorhandenen, node-eigenen `GET`/`POST /state`-Mechanismus
// (`nodes/omp-video-mixer-me`, `nodes/omp-audio-mixer` — heute nur für
// manuelle Presets aufgerufen) — der Orchestrator kennt den Inhalt
// nicht, reicht ihn nur zwischen Erfassung und Wiederherstellung durch
// (`Store.SetRoleState`/`GetRoleState`, Migration 0011). Node-Typen
// ohne `/state` (die meisten) liefern 404 — best effort, kein
// Fehlerfall, keine Sonderbehandlung nötig.
//
// **Live gefundenes, zunächst übersehenes Problem:** ein `/state`-Blob
// referenziert andere Nodes über deren Sender-IDs (z. B.
// `programSenderId`) — diese IDs sind aber pro Prozessstart neu
// (`crate::idgen::new_v4()`, `nodes/omp-node-sdk/src/node.rs`) und
// daher über einen Workflow-Neustart hinweg (der ALLE Rollen neu
// startet) grundsätzlich nicht wiederverwendbar. Ein reines
// Get-dann-Post des rohen Blobs "funktioniert" (200 OK), setzt aber
// eine Sender-ID, die nach dem Neustart gar nicht mehr existiert —
// beim `programInput` sichtbar geworden: blieb leer statt der
// erwarteten Quelle, obwohl `POST /state` erfolgreich war.
// Lösung: Sender-IDs, die beim Erfassen zu einer **eigenen Rolle
// desselben Workflows** gehörten, werden vor dem Speichern durch einen
// stabilen Platzhalter `role:<rollenName>:sender:<index>` ersetzt (s.
// senderAliasPrefix) — `index` ist die Position in der Sender-Liste
// des jeweiligen Node-**Typs**, die für einen gegebenen Typ bei jedem
// Start in derselben Reihenfolge neu registriert wird (fester
// `SenderSpec`-Vektor je Node, live an zwei aufeinanderfolgenden
// Läufen verifiziert, nicht angenommen). Beim Wiederherstellen wird
// der Platzhalter mit der **aktuellen** Sender-ID derselben Rolle/
// Position aufgelöst. Sender-IDs außerhalb des eigenen Workflows
// (fremde Quellen) bleiben unverändert und damit nach einem Neustart
// zwangsläufig stale — dokumentierte Grenze, kein Bug: der Orchestrator
// kennt nur die Sender seiner eigenen Workflow-Rollen.
const senderAliasPrefix = "@@omp-role-sender:"

// nodeAliasPrefix: gleiches Prinzip für Node-IDs (IS-04-Node-ID einer eigenen
// Workflow-Rolle). Nodes referenzieren einander über Node-IDs — der
// Audiomischer z. B. koppelt per `followTarget` einen Kanal an das Tally
// (`omp.tally.<node_id>`) der Videoquelle ("Audio folgt Video"). Die
// Node-ID ändert sich bei jedem Workflow-Start; ohne Alias zeigte die
// gespeicherte Kopplung nach einem Neustart ins Leere, und Audio folgte
// dem Video nicht mehr.
const nodeAliasPrefix = "@@omp-role-node:"

const roleStateTimeout = 3 * time.Second

// maxRoleStateBytes: meist sind es wenige KiB, Nodes mit großen Zuständen (Vorlagen, Plugin-Blobs) brauchen mehr. Darüber
// ist die Sicherung ein sichtbarer Fehler (errStateTooLarge), nie ein still abgeschnittener Stand.
const maxRoleStateBytes = 16 << 20

var errStateTooLarge = errors.New("workflows: /state größer als 16 MiB")

// roleSeedEnvKey ist der ExtraEnv-Schlüssel, über den eine Workflow-Rolle
// omp-node-sdk (node::start) einen über einen Stop/Start-Zyklus stabilen
// Seed für node_id/device_id mitgibt (Bug 2026-08-10: "UIDs ändern sich
// beim Neustart"). Muss zusätzlich zur launcher-eigenen Env-Allowlist
// auch in host-agent/internal/commands/commands.go (allowedExtraEnvKeys)
// eingetragen sein, sonst lehnt ein Remote-Host den Start komplett ab.
const roleSeedEnvKey = "OMP_ROLE_SEED"

// workflowIDEnvKey teilt einer Workflow-Rolle die ID ihres Workflows mit
// (2026-09-30): omp-node-sdk trägt sie als NMOS-Node-Tag
// `urn:x-omp:workflow` ein, damit z. B. der Automatic Multiviewer nur
// die Quellen SEINES Workflows zeigt statt aller im Netz. Muss wie
// OMP_ROLE_SEED in host-agent/internal/commands/commands.go
// (allowedExtraEnvKeys) stehen.
const workflowIDEnvKey = "OMP_WORKFLOW_ID"

// withRoleSeed setzt roleSeedEnvKey deterministisch aus (Workflow-ID,
// Rollenname) — dieselbe Rolle desselben Workflows bekommt bei jedem aus
// runStart/runRestartRole gestarteten Prozess denselben Seed und damit
// dieselbe NMOS-Node-/Device-ID. Nur an Aufrufstellen verwenden, an
// denen eine eventuell noch laufende alte Instanz derselben Rolle
// garantiert bereits gestoppt ist, bevor die neue startet (runStart:
// erst nach vollständigem Stop erreichbar; runRestartRole: stoppt die
// alte Instanz explizit vor diesem Aufruf) — sonst liefen kurzzeitig
// zwei NMOS-Nodes mit identischer ID parallel. executeMigration
// (migration.go) startet bewusst NICHT so: dort läuft die alte Instanz
// während des Starts der neuen weiter (Live-Migration), deshalb dort
// kein withRoleSeed.
func withRoleSeed(env map[string]string, workflowID, roleName string) map[string]string {
	out := make(map[string]string, len(env)+1)
	for k, v := range env {
		out[k] = v
	}
	sum := sha256.Sum256([]byte(workflowID + "|" + roleName))
	out[roleSeedEnvKey] = hex.EncodeToString(sum[:])
	out[workflowIDEnvKey] = workflowID
	out[launcher.StateKeyEnv] = roleStateKey(workflowID, roleName)
	return out
}

// roleStateKey ist der stabile Zustandsschlüssel einer Workflow-Rolle (`OMP_STATE_KEY`): gleich
// über Workflow-Stop/-Start, Rollen-Neustart und Migration, anders als die Instanz-ID. Nodes legen
// darunter dauerhaften Zustand ab (z. B. die Einladungen des Handy-Gateways). Nur [0-9a-f], damit
// er als Dateiname taugt.
func roleStateKey(workflowID, roleName string) string {
	sum := sha256.Sum256([]byte("state|" + workflowID + "|" + roleName))
	return hex.EncodeToString(sum[:16])
}

// withRoleStateKey setzt nur den Zustandsschlüssel (für die Migration, die bewusst keinen Rollen-
// Seed vergibt, s. withRoleSeed).
func withRoleStateKey(env map[string]string, workflowID, roleName string) map[string]string {
	out := make(map[string]string, len(env)+1)
	for k, v := range env {
		out[k] = v
	}
	out[launcher.StateKeyEnv] = roleStateKey(workflowID, roleName)
	return out
}

// captureRoleState fragt vor dem Stoppen jeder Rolle ihren aktuellen
// Zustand ab und persistiert ihn — best effort, jeder einzelne
// Rollen-Fehler (Node antwortet nicht mehr, kein /state, Timeout)
// wird nur geloggt, bricht den eigentlichen Stop-Vorgang nie ab.
func (s *Service) captureRoleState(wf Workflow) {
	senderToAlias := s.buildSenderAliasIndex(wf)
	var failed []string
	for role := range wf.Runtime {
		if err := s.captureRoleStateMode(wf, role, senderToAlias, captureAuto); err != nil {
			failed = append(failed, role+" ("+err.Error()+")")
		}
	}
	if len(failed) > 0 {
		sort.Strings(failed)
		// Laut statt still: der zuletzt gespeicherte Stand bleibt unverändert erhalten, wird aber NICHT aktualisiert.
		slog.Warn("workflows: Zustand beim Stop/Sichern nicht für alle Rollen gesichert (alter Stand bleibt)",
			"workflow", wf.ID, "roles", failed)
	}
}

// roleStateKindNode/roleStateKindParams unterscheiden, wie ein
// gespeicherter role_state-Eintrag wiederhergestellt werden muss — s.
// roleStateEnvelope.
const (
	roleStateKindNode   = "node-state"
	roleStateKindParams = "params"
)

// roleStateEnvelope ist die ab 2026-08-10 gespeicherte Hülle um einen
// role_state-Eintrag (Bug: "beim Stoppen/Neustarten eines Workflows
// verlieren viele Nodes ihre Einstellungen" — ursprünglich griff
// captureRoleState nur bei Nodes mit eigener `/state`-Route, s. Moduldoku
// oben; das sind bislang nur omp-video-mixer-me/omp-audio-mixer, alle
// anderen Node-Typen — z. B. omp-source mit seinem `pattern`-Parameter —
// lieferten 404 und wurden stillschweigend übersprungen). Kind
// "node-state": Blob ist die rohe `GET .../state`-Antwort (unverändertes
// Verhalten, Node hat Vorrang, s. captureOneRoleState). Kind "params":
// Params sind Name->Wert aller schreibbaren Parameter, generisch über
// descriptor.json + /params/<name> erfasst (dasselbe Muster wie das
// manuelle Szenen-Feature, `internal/snapshots`, dort aber nicht an den
// Workflow-Lifecycle gekoppelt) — Fallback für jeden Node-Typ ohne
// eigene `/state`-Route.
//
// Rückwärtskompatibel zu vor dieser Änderung gespeicherten Zeilen: eine
// alte Zeile ist direkt die `{"state": ...}`-GET-Antwort — hat also
// zufällig auch ein Top-Level-Feld "state", landet aber wegen des
// JSON-Tags "__blob" (nicht "state") NICHT in Blob, sondern lässt Kind
// und Blob leer. restoreOneRoleState behandelt Kind=="" als
// node-state-Fall und verwendet dann den kompletten (aliasaufgelösten)
// Rohwert statt Blob — exakt das alte Verhalten.
type roleStateEnvelope struct {
	Kind   string                     `json:"__kind,omitempty"`
	Blob   json.RawMessage            `json:"__blob,omitempty"`
	Params map[string]json.RawMessage `json:"__params,omitempty"`
	// Pinned: beim expliziten "Im Workflow speichern" eines laufenden
	// Workflows festgeschriebener Startzustand (Nutzerwunsch 2026-10-14:
	// "Quelle ändern, speichern, Quelle wieder ändern, stoppen — nach dem
	// Neustart soll der GESPEICHERTE Stand gelten"). Periodische Sicherung
	// und Stop überschreiben einen gepinnten Eintrag nicht; ein Workflow,
	// der nie gespeichert wurde, behält das Verhalten "letzter Stand vor
	// Stop". Update() eines gestoppten Workflows leert alles inkl. Pins.
	Pinned bool `json:"__pinned,omitempty"`
	// Unrestored: Merker "gespeicherter Zustand noch nicht im Node
	// angekommen" — überlebt Orchestrator-Neustarts (s. markUnrestored).
	Unrestored bool `json:"__unrestored,omitempty"`
}

// captureOneRoleState ist der pro-Rolle-Kern von captureRoleState,
// herausgelöst für K7 Teil 4 (failover.go): der Failover-Ticker ruft dies
// periodisch NUR für Primärrollen mit einer Standby-Rolle auf (kein
// unnötiger /state-Overhead für redundanzlose Rollen) — sonst gäbe es beim
// Host-Offline-Trigger keinen aktuellen Bedienzustand zum Übertragen, weil
// die tote Node dann nicht mehr befragbar ist. senderToAlias wird vom
// Aufrufer einmal pro Workflow gebaut (buildSenderAliasIndex braucht einen
// vollständigen Registry-Scan, nicht pro Rolle wiederholen).
func (s *Service) captureOneRoleState(wf Workflow, role string, senderToAlias map[string]string) {
	s.captureRoleStateMode(wf, role, senderToAlias, captureTransfer)
}

// captureMode steuert, wie captureRoleStateMode mit gepinnten Einträgen
// umgeht (s. roleStateEnvelope.Pinned).
type captureMode int

const (
	// captureTransfer: aktuellen Stand erfassen und ungepinnt speichern
	// (Failover/Migration/Rollen-Neustart: der laufende Zustand muss auf
	// die neue Instanz übergehen).
	captureTransfer captureMode = iota
	// captureAuto: Stop/periodische Sicherung — gepinnte Rollen überspringen.
	captureAuto
	// capturePin: Speichern im Editor — erfassen und festschreiben.
	capturePin
)

// pinRoleState schreibt den aktuellen Stand aller Rollen als gepinnten
// Startzustand fest (Update() eines laufenden Workflows).
func (s *Service) pinRoleState(wf Workflow) {
	senderToAlias := s.buildSenderAliasIndex(wf)
	for role := range wf.Runtime {
		s.captureRoleStateMode(wf, role, senderToAlias, capturePin)
	}
}

// captureRoleStateMode liefert nil, wenn die Rolle gesichert wurde ODER bewusst nichts zu sichern war (gepinnt, noch nicht
// wiederhergestellt, Node ohne Zustand/nicht registriert); einen Fehler nur, wenn ein erreichbarer Node seinen Zustand
// trotz Wiederholungen nicht lieferte oder die Speicherung nicht nachweisbar ankam.
func (s *Service) captureRoleStateMode(wf Workflow, role string, senderToAlias map[string]string, mode captureMode) error {
	if noState(wf, role) {
		return nil
	}
	if mode == capturePin {
		s.clearUnrestored(wf.ID, role)
		s.setStateHold(wf.ID, role, false)
	} else {
		saved, _ := s.store.GetRoleState(wf.ID)
		// Die Rolle hat ihren gespeicherten Zustand noch nicht (erfolgreich)
		// zurückbekommen: ihr aktueller Stand ist leer/Standard. Ihn zu
		// speichern würde den guten Zustand überschreiben (Nutzerfund
		// 2026-10-16 und 2026-11-05: Quellen/Mischer verlieren nach Stop/
		// Start ihre Einstellungen). Der Merker steht auch im gespeicherten
		// Eintrag und überlebt so einen Orchestrator-Neustart.
		if s.isUnrestored(wf.ID, role) || hasUnrestoredMarker(saved[role]) {
			return nil
		}
		// Nach einem Absturz-Neustart ist der Node leer; sein gesicherter Stand bleibt stehen, bis jemand entscheidet
		// (einspielen oder verwerfen, s. statehold.go). Ein ausdrückliches Speichern (Pin) hebt das auf.
		if hasMarker(saved[role], heldMarkerKey) {
			return nil
		}
		if mode == captureAuto {
			var cur roleStateEnvelope
			if raw, ok := saved[role]; ok && json.Unmarshal(raw, &cur) == nil && cur.Pinned {
				return nil
			}
		}
	}
	node, ok := s.nodeForRole(wf, role)
	if !ok || node.APIBaseURL == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), roleStateTimeout)
	defer cancel()

	var env roleStateEnvelope
	blob, stateErr := s.getNodeStateRetry(ctx, node.APIBaseURL)
	if errors.Is(stateErr, errStateTooLarge) {
		// Kein Rückfall auf die Parametererfassung: sie würde den gespeicherten Stand durch einen Teilstand ersetzen.
		return stateErr
	}
	if stateErr == nil {
		env = roleStateEnvelope{Kind: roleStateKindNode, Blob: blob}
	} else {
		// Kein /state (häufigster Fall, die meisten Node-Typen) oder
		// Node bereits nicht mehr erreichbar — beides erwartbar, keine
		// Warnung wert. Fallback: generische schreibbare Parameter
		// (deckt z. B. omp-source::pattern ab, das nie /state
		// implementiert hat).
		params, perr := captureGenericParams(ctx, s.httpClient, node.APIBaseURL)
		if perr != nil || len(params) == 0 {
			if !isNoStateRoute(stateErr) {
				// /state ist da, antwortete aber nach Wiederholungen nicht: Sicherung gescheitert (nicht „kein Zustand“).
				return fmt.Errorf("GET /state: %v", stateErr)
			}
			return nil
		}
		env = roleStateEnvelope{Kind: roleStateKindParams, Params: params}
	}

	env.Pinned = mode == capturePin
	raw, err := json.Marshal(env)
	if err != nil {
		slog.Warn("workflows: failed to marshal role state envelope", "workflow", wf.ID, "role", role, "error", err)
		return err
	}
	state, err := aliasSenderIDs(raw, senderToAlias)
	if err != nil {
		slog.Warn("workflows: failed to alias role state", "workflow", wf.ID, "role", role, "error", err)
		return err
	}
	if old, ok := s.savedRoleState(wf.ID, role); ok && len(state) < len(old)/2 {
		slog.Warn("workflows: gesicherter Rollen-Zustand schrumpft stark (alter Stand bleibt in role_state_backup)",
			"workflow", wf.ID, "role", role, "oldBytes", len(old), "newBytes", len(state), "mode", int(mode))
	}
	// Schreiben und zurücklesen: der gespeicherte Eintrag muss nachweislich dem erfassten Stand entsprechen.
	var writeErr error
	for attempt := 1; attempt <= 2; attempt++ {
		if writeErr = s.store.SetRoleState(wf.ID, role, state); writeErr != nil {
			slog.Warn("workflows: failed to persist role state", "workflow", wf.ID, "role", role, "error", writeErr, "attempt", attempt)
			continue
		}
		back, ok := s.savedRoleState(wf.ID, role)
		if ok && stateMatches(back, state) {
			return nil
		}
		writeErr = fmt.Errorf("gespeicherter Stand weicht nach dem Schreiben ab")
	}
	return writeErr
}

// getNodeStateRetry liest GET /state mit bis zu 3 Versuchen (300 ms Abstand) bei vorübergehenden Fehlern; ein 404 (Node
// hat keine /state-Route) wird nicht wiederholt.
func (s *Service) getNodeStateRetry(ctx context.Context, apiBaseURL string) (json.RawMessage, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, lastErr
			case <-time.After(300 * time.Millisecond):
			}
		}
		blob, err := getNodeState(ctx, s.httpClient, apiBaseURL)
		if err == nil {
			return blob, nil
		}
		lastErr = err
		if isNoStateRoute(err) || errors.Is(err, errStateTooLarge) {
			return nil, err
		}
	}
	return nil, lastErr
}

// captureGenericParams fragt den Descriptor eines Nodes nach seinen
// schreibbaren Parametern und liest jeden davon einzeln — dasselbe
// Muster wie snapshots.Service.Create für Nodes ohne eigene /state-Route
// (internal/snapshots/nodeclient.go), hier bewusst dupliziert statt
// importiert (gleicher Stil wie getNodeState/postNodeState oben: dieses
// Paket kennt den generischen HTTP-Node-Client aus internal/snapshots
// nicht, beide Pakete sprechen unabhängig denselben Standard-Node-
// Contract). Best effort: ein einzelner Parameter, der nicht gelesen
// werden kann, wird übersprungen statt den ganzen Capture-Versuch
// abzubrechen.
func captureGenericParams(ctx context.Context, client *http.Client, apiBaseURL string) (map[string]json.RawMessage, error) {
	names, err := getWritableParamNames(ctx, client, apiBaseURL)
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(names))
	for _, name := range names {
		value, err := getParamValue(ctx, client, apiBaseURL, name)
		if err != nil {
			slog.Warn("workflows: failed to capture param", "node", apiBaseURL, "param", name, "error", err)
			continue
		}
		out[name] = value
	}
	return out, nil
}

func noState(wf Workflow, role string) bool {
	r, ok := roleByName(wf, role)
	return ok && r.ConfigHash != ""
}

// restoreStateRetries/restoreStateRetryDelay (live gefunden, s. u.):
// `POST /state` antwortet immer mit 200, auch wenn der Node intern eine
// enthaltene Sender-ID nicht anwenden konnte — `omp-video-mixer-me`s
// `restore_state` ruft für `programSenderId` `pipeline.take()` auf,
// das nur einen Befehl über einen Kanal an den separaten Pipeline-
// Thread schickt (fire-and-forget) und dort den Sender selbst noch
// einmal über dieselbe Registry auflöst (`MxlVideoInput::new`) — trifft
// dabei denselben, bereits an anderer Stelle dokumentierten Registry-
// Verzögerungs-Bug (Projekt-Memory "NMOS mock-registry bulk /senders
// list sometimes omits a resource"): unmittelbar nach
// `awaitRegistration` ist der frisch registrierte Sender für den
// *Orchestrator* schon sichtbar (sonst gäbe es keinen Alias dafür),
// aber nicht zwangsläufig schon für jede andere Node, die dieselbe
// Registry unabhängig selbst abfragt.
//
// Live reproduziert, zwei unabhängige Funde: (1) derselbe `POST
// /state`-Body, manuell Sekunden später wiederholt, setzte
// `programSenderId` korrekt — der erste Versuch direkt nach dem Start
// ließ es auf `null`, obwohl die HTTP-Antwort beide Male 200 war. (2)
// Eine reine "kommt die aufgelöste ID irgendwo im Rück-`GET` vor"-
// Prüfung reicht NICHT als Erfolgskriterium: `pinnedSenderIds` wird
// synchron (ohne Registry-Abhängigkeit) gesetzt und enthält die ID
// bereits beim ersten Versuch, obwohl `programSenderId` (asynchron,
// abhängig vom `take()`-Erfolg) noch `null` ist — ein Verifikations-
// Check muss den kompletten zurückgegebenen Zustand mit dem gerade
// gesendeten vergleichen (`stateMatches`), nicht nur nach irgendeinem
// Teiltreffer suchen, sonst wird nach dem ersten, unvollständigen
// Versuch fälschlich "erledigt" gemeldet.
// Live gefundene dritte, tiefere Ursache derselben Symptomklasse (per
// `omp-video-mixer-me`s eigenem Log-Fund, nicht nur vermutet): selbst
// nach erfolgreicher NMOS-Sender→Flow-ID-Auflösung kann
// `MxlVideoInput::new`s `get_flow_def()` noch mit "Flow not found"
// scheitern — das ist eine dritte, von der NMOS-Registry unabhängige
// Verzögerung auf MXL-Shared-Memory-Ebene (`/dev/shm/omp-mxl`): die
// Quelle registriert ihren NMOS-Sender, bevor ihr eigener
// `MxlVideoOutput` den zugehörigen Flow im Shared-Memory-Domain-
// Verzeichnis tatsächlich anlegt. Großzügigeres Zeitbudget als
// ursprünglich angenommen nötig.
const restoreStateRetries = 8
const restoreStateRetryDelay = 2 * time.Second

// restoreRoleState wird nach erfolgreicher Verkabelung eines frisch
// gestarteten Workflows aufgerufen (nach den `applyConnection`-Aufrufen
// in runStart, s. Nachtrag 91 Punkt 3). Best effort, wie
// captureRoleState.
func (s *Service) restoreRoleState(wf Workflow) {
	saved, err := s.store.GetRoleState(wf.ID)
	if err != nil {
		slog.Warn("workflows: failed to load role state", "workflow", wf.ID, "error", err)
		return
	}
	if len(saved) == 0 {
		return
	}

	// Parallel je Rolle: eine nicht erreichbare Rolle (bis zu 16 s Wiederholung)
	// darf die Wiederherstellung der übrigen nicht aufhalten.
	var wg sync.WaitGroup
	for role, raw := range saved {
		wg.Add(1)
		go func(role string, raw json.RawMessage) {
			defer wg.Done()
			if err := s.restoreOneRoleState(wf, role, raw); err != nil {
				slog.Warn("workflows: failed to restore role state", "workflow", wf.ID, "role", role, "error", err)
			}
		}(role, raw)
	}
	wg.Wait()
}

// restoreOneRoleState löst Alias→aktuelle-Sender-ID auf, postet und
// bestätigt per Rück-`GET`, dass jede tatsächlich aufgelöste Sender-ID
// im Node angekommen ist — wiederholt bis zu restoreStateRetries mal
// (s. restoreStateRetries-Doku oben), Alias-Tabelle **und** Verifikation
// beide pro Versuch neu, nicht nur der POST: derselbe Registry-
// Verzögerungs-Bug kann schon den Aufbau der Alias-Tabelle selbst
// treffen (ein Sender-Index, der beim ersten Versuch im Orchestrator-
// Cache noch fehlt, bleibt sonst dauerhaft unauflösbar, obwohl ein
// späterer Versuch ihn gefunden hätte). Ein leeres resolvedIDs (kein
// Alias im Blob enthalten, z. B. reine DVE-Box-/Enabled-Flags ohne
// Sender-Bezug) verifiziert nicht extra — ein einzelner POST reicht.
func (s *Service) restoreOneRoleState(wf Workflow, role string, raw json.RawMessage) error {
	return s.restoreOneRoleStateN(wf, role, raw, restoreStateRetries)
}

func (s *Service) restoreOneRoleStateN(wf Workflow, role string, raw json.RawMessage, retries int) error {
	var err error
	if !noState(wf, role) { // früher gesicherter Stand einer solchen Rolle bleibt liegen, wird aber nicht mehr eingespielt
		err = s.restoreOneRoleStateTry(wf, role, raw, retries)
	}
	if err == nil {
		s.clearUnrestored(wf.ID, role)
		s.setStateHold(wf.ID, role, false) // der gesicherte Stand ist im Node: die Sicherung darf wieder laufen
	}
	return err
}

func (s *Service) restoreOneRoleStateTry(wf Workflow, role string, raw json.RawMessage, retries int) error {
	raw = stripMarker(stripUnrestoredMarker(raw), heldMarkerKey)
	// Schon in einem früheren Durchlauf eingespielt: nur noch prüfen, nie erneut schreiben.
	verifyOnly := s.wasPosted(wf.ID, role)
	var lastErr error
	for attempt := 1; attempt <= retries; attempt++ {
		if attempt > 1 {
			time.Sleep(restoreStateRetryDelay)
		}

		node, ok := s.nodeForRole(wf, role)
		if !ok || node.APIBaseURL == "" {
			lastErr = fmt.Errorf("role not registered")
			continue
		}
		aliasToSender := s.buildAliasSenderIndex(wf)
		resolved, resolvedIDs, err := resolveSenderAliases(raw, aliasToSender)
		if err != nil {
			return err // Parsing-Fehler, kein Retry-würdiger Zustand
		}

		var env roleStateEnvelope
		if err := json.Unmarshal(resolved, &env); err != nil {
			return err // Parsing-Fehler, kein Retry-würdiger Zustand
		}

		if env.Kind == roleStateKindParams {
			ctx, cancel := context.WithTimeout(context.Background(), roleStateTimeout)
			err := restoreGenericParams(ctx, s.httpClient, node.APIBaseURL, env.Params)
			cancel()
			if err != nil {
				lastErr = err
				continue
			}
			return nil
		}

		// Kind == roleStateKindNode oder leer (Rückwärtskompatibilität
		// zu vor dieser Änderung gespeicherten Zeilen, s. roleStateEnvelope-
		// Doku): Blob ist dann leer, resolved selbst IST bereits der
		// vollständige, alte GET-/state-Rohwert.
		state := env.Blob
		if env.Kind == "" && len(state) == 0 {
			state = resolved
		}

		if !verifyOnly {
			ctx, cancel := context.WithTimeout(context.Background(), roleStateTimeout)
			postErr := postNodeState(ctx, s.httpClient, node.APIBaseURL, state)
			cancel()
			if postErr != nil {
				lastErr = postErr
				continue
			}
			s.markPosted(wf.ID, role)
		}
		if len(resolvedIDs) == 0 || verifyOnly {
			// verifyOnly: der Stand wurde in einem früheren Durchlauf zugestellt; weicht der Node heute ab, haben
			// Bediener/Automation ihn inzwischen geändert (oder der Node hält die Quelle als „ausstehend“, bis ihr
			// Flow existiert). Das ist kein Verlust — als wiederhergestellt gelten lassen, sonst bliebe die Rolle
			// „unrestored“ und Stop/Sicherung erfassten die Live-Änderungen nie.
			return nil
		}

		// `take()` selbst ist fire-and-forget (s. Moduldoku) — dem
		// Pipeline-Thread etwas Zeit geben, den Befehl tatsächlich zu
		// verarbeiten, bevor direkt danach zurückgelesen wird.
		time.Sleep(200 * time.Millisecond)

		vctx, vcancel := context.WithTimeout(context.Background(), roleStateTimeout)
		after, err := getNodeState(vctx, s.httpClient, node.APIBaseURL)
		vcancel()
		switch {
		case err != nil:
			lastErr = err
		case stateCarriesIDs(after, state, resolvedIDs):
			return nil
		default:
			lastErr = fmt.Errorf("restored state did not stick (registry propagation lag)")
		}
	}
	return lastErr
}

// restoreGenericParams ist die Kehrseite von captureGenericParams: setzt
// jeden erfassten Parameter einzeln per PATCH /params/<name>. Anders als
// der node-state-Pfad oben keine Rück-GET-Verifikation nötig — ein Node
// setzt einen einfachen Parameterwert synchron (kein fire-and-forget wie
// `take()` bei Sender-IDs, s. restoreStateRetries-Doku), ein 200-OK auf
// den PATCH ist daher bereits der Beweis, dass er angekommen ist. Ein
// einzelner fehlgeschlagener Parameter bricht die übrigen nicht ab
// (bestmögliche Wiederherstellung statt Alles-oder-nichts), wird aber
// als Fehler zurückgegeben, damit der äußere Retry-Loop es erneut
// versucht (z. B. wenn der Node unmittelbar nach dem Start kurzzeitig
// noch nicht antwortet).
func restoreGenericParams(ctx context.Context, client *http.Client, apiBaseURL string, params map[string]json.RawMessage) error {
	var lastErr error
	for name, value := range params {
		pctx, cancel := context.WithTimeout(ctx, roleStateTimeout)
		err := patchParamValue(pctx, client, apiBaseURL, name, value)
		cancel()
		if err != nil {
			lastErr = err
			slog.Warn("workflows: failed to restore param", "node", apiBaseURL, "param", name, "error", err)
		}
	}
	return lastErr
}

// buildSenderAliasIndex sammelt, für jede aktuell laufende Rolle dieses
// Workflows, die Sender-IDs ihres Nodes -> stabiler Alias (Rollenname +
// Position in dessen Sender-Liste). Läuft vor dem Erfassen, während
// alle Rollen noch leben.
func (s *Service) buildSenderAliasIndex(wf Workflow) map[string]string {
	out := map[string]string{}
	for role := range wf.Runtime {
		node, ok := s.nodeForRole(wf, role)
		if !ok {
			continue
		}
		for i, sender := range node.Senders {
			out[sender.ID] = fmt.Sprintf("%s%s:%d", senderAliasPrefix, role, i)
		}
		out[node.ID] = nodeAliasPrefix + role
	}
	return out
}

// buildAliasSenderIndex ist die Umkehrung, gegen den frisch gestarteten
// Node-Bestand (neue Sender-IDs) statt des Stands zum Erfassungs-
// Zeitpunkt.
func (s *Service) buildAliasSenderIndex(wf Workflow) map[string]string {
	out := map[string]string{}
	for role := range wf.Runtime {
		node, ok := s.nodeForRole(wf, role)
		if !ok {
			continue
		}
		for i, sender := range node.Senders {
			out[fmt.Sprintf("%s%s:%d", senderAliasPrefix, role, i)] = sender.ID
		}
		out[nodeAliasPrefix+role] = node.ID
	}
	return out
}

// aliasSenderIDs/resolveSenderAliases wandern rekursiv durch den
// JSON-Baum eines /state-Blobs und ersetzen jeden String-Wert, der im
// jeweiligen lookup vorkommt — schemafrei (kein Wissen über einzelne
// Feldnamen nötig), funktioniert für jeden Node-Typ, der /state
// implementiert, auch künftige. resolveSenderAliases liefert zusätzlich
// die Liste der tatsächlich eingesetzten Ersatzwerte (für
// postAndVerifyState — nur diese müssen nach dem `POST` im Node
// nachweisbar sein, nicht der ganze Blob).
func aliasSenderIDs(raw json.RawMessage, senderToAlias map[string]string) (json.RawMessage, error) {
	out, _, err := mapJSONStrings(raw, senderToAlias)
	return out, err
}

func resolveSenderAliases(raw json.RawMessage, aliasToSender map[string]string) (json.RawMessage, []string, error) {
	return mapJSONStrings(raw, aliasToSender)
}

func mapJSONStrings(raw json.RawMessage, lookup map[string]string) (json.RawMessage, []string, error) {
	if len(lookup) == 0 {
		return raw, nil, nil
	}
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, nil, err
	}
	var used []string
	result := substituteStrings(v, lookup, &used)
	out, err := json.Marshal(result)
	if err != nil {
		return nil, nil, err
	}
	return out, used, nil
}

func substituteStrings(v interface{}, lookup map[string]string, used *[]string) interface{} {
	switch val := v.(type) {
	case string:
		if repl, ok := lookup[val]; ok {
			*used = append(*used, repl)
			return repl
		}
		return val
	case []interface{}:
		out := make([]interface{}, len(val))
		for i, e := range val {
			out[i] = substituteStrings(e, lookup, used)
		}
		return out
	case map[string]interface{}:
		out := make(map[string]interface{}, len(val))
		for k, e := range val {
			out[k] = substituteStrings(e, lookup, used)
		}
		return out
	default:
		return val
	}
}

// stateMatches vergleicht zwei /state-JSON-Dokumente auf semantische
// Gleichheit (Feld-Reihenfolge egal) — Grundlage für
// restoreOneRoleState: ein reiner "kommt die ID irgendwo vor"-Test
// reicht nicht (s. dortige Doku, `pinnedSenderIds` wird synchron/immer
// gesetzt, `programSenderId` nur bei tatsächlich erfolgreichem,
// asynchronem `take()`) — nur ein vollständiger Abgleich des
// zurückgelesenen gegen den gerade gesendeten Zustand zeigt zuverlässig,
// ob wirklich alles angekommen ist.
func stateMatches(after, want json.RawMessage) bool {
	var a, w interface{}
	if err := json.Unmarshal(after, &a); err != nil {
		return false
	}
	if err := json.Unmarshal(want, &w); err != nil {
		return false
	}
	return reflect.DeepEqual(a, w)
}

// stateStatusError: unerwarteter HTTP-Status von GET /state. 404 heißt „dieser Node-Typ hat keine /state-Route“
// (kein Fehler, dann greift die generische Parametererfassung); alles andere ist ein vorübergehender Ausfall.
type stateStatusError struct {
	Code int
	Msg  string
}

func (e *stateStatusError) Error() string { return e.Msg }

func isNoStateRoute(err error) bool {
	var se *stateStatusError
	return errors.As(err, &se) && se.Code == http.StatusNotFound
}

func getNodeState(ctx context.Context, client *http.Client, apiBaseURL string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBaseURL+"/state", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &stateStatusError{Code: resp.StatusCode, Msg: fmt.Sprintf("workflows: unexpected status %d from GET %s/state", resp.StatusCode, apiBaseURL)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRoleStateBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxRoleStateBytes {
		return nil, errStateTooLarge
	}
	if !json.Valid(body) {
		return nil, fmt.Errorf("workflows: GET %s/state did not return valid JSON", apiBaseURL)
	}
	return json.RawMessage(body), nil
}

func postNodeState(ctx context.Context, client *http.Client, apiBaseURL string, state json.RawMessage) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBaseURL+"/state", bytes.NewReader(state))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("workflows: unexpected status %d from POST %s/state", resp.StatusCode, apiBaseURL)
	}
	return nil
}

// descriptorParam/descriptorResponse sind die für die generische
// Parametererfassung relevante Teilmenge eines Descriptors
// (docs/descriptor-v0.schema.json) — dieselbe Struktur wie
// internal/snapshots/nodeclient.go, hier unabhängig dupliziert (s.
// captureGenericParams-Doku).
type descriptorParam struct {
	Name     string `json:"name"`
	ReadOnly bool   `json:"readonly"`
}

type descriptorResponse struct {
	Parameters []descriptorParam `json:"parameters"`
}

func getWritableParamNames(ctx context.Context, client *http.Client, apiBaseURL string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBaseURL+"/descriptor.json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("workflows: unexpected status %d from GET %s/descriptor.json", resp.StatusCode, apiBaseURL)
	}
	var out descriptorResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(out.Parameters))
	for _, p := range out.Parameters {
		if !p.ReadOnly {
			names = append(names, p.Name)
		}
	}
	return names, nil
}

func getParamValue(ctx context.Context, client *http.Client, apiBaseURL, name string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBaseURL+"/params/"+name, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("workflows: unexpected status %d from GET %s/params/%s", resp.StatusCode, apiBaseURL, name)
	}
	var body struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Value, nil
}

func patchParamValue(ctx context.Context, client *http.Client, apiBaseURL, name string, value json.RawMessage) error {
	payload, err := json.Marshal(struct {
		Value json.RawMessage `json:"value"`
	}{Value: value})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, apiBaseURL+"/params/"+name, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("workflows: unexpected status %d from PATCH %s/params/%s", resp.StatusCode, apiBaseURL, name)
	}
	return nil
}

// Unrestored-Schutz (Nutzerfund 2026-10-16: "immer wieder verliert der
// Bildmischer/Audiomischer/die Quelle nach Start/Stop/Host-Umzug ihre
// Einstellungen"). Ursache: zwischen dem Start einer Rolle und der
// (erfolgreichen) Wiederherstellung ihres Zustands ist der Node leer. Die
// periodische Sicherung, ein Stop oder eine Migration in diesem Fenster —
// oder nach einer endgültig gescheiterten Wiederherstellung ("did not
// stick", Rolle nicht registriert) — speicherte den leeren Stand über den
// guten. Solange eine Rolle als "unrestored" markiert ist, erfassen
// Stop/Backup/Transfer sie nicht; nur ein ausdrückliches Speichern (Pin)
// hebt die Markierung auf. Die Backup-Runde versucht die Wiederherstellung
// erneut und gibt nach maxUnrestoredRetries Runden auf.
const maxUnrestoredRetries = 3

func unrestoredKey(wfID, role string) string { return wfID + "\x00" + role }

func (s *Service) markUnrestored(wfID string, roles ...string) {
	s.unrestoredMu.Lock()
	if s.unrestored == nil {
		s.unrestored = map[string]int{}
	}
	for _, r := range roles {
		s.unrestored[unrestoredKey(wfID, r)] = 0
		delete(s.posted, unrestoredKey(wfID, r))
	}
	s.unrestoredMu.Unlock()
	// Zusätzlich im gespeicherten Eintrag vermerken: ein Orchestrator-Neustart
	// mitten in der Wiederherstellung ließ den Node sonst leer laufen, und die
	// nächste Sicherung hielt den leeren Stand für den echten.
	s.setPersistedMarker(wfID, true, roles...)
}

func (s *Service) setPersistedMarker(wfID string, on bool, roles ...string) {
	saved, err := s.store.GetRoleState(wfID)
	if err != nil {
		return
	}
	for _, r := range roles {
		raw, ok := saved[r]
		if !ok || hasUnrestoredMarker(raw) == on {
			continue
		}
		var updated json.RawMessage
		if on {
			updated = withUnrestoredMarker(raw)
		} else {
			updated = stripUnrestoredMarker(raw)
		}
		if err := s.store.SetRoleState(wfID, r, updated); err != nil {
			slog.Warn("workflows: failed to persist restore marker", "workflow", wfID, "role", r, "error", err)
		}
	}
}

// markPosted / wasPosted: der gespeicherte Zustand wurde in diesem Start schon in den Node eingespielt.
// Spätere Wiederholungen (retryUnrestored, jede Minute) prüfen dann nur noch und spielen NIE erneut ein:
// sonst überschrieben sie, was Bediener oder Automation inzwischen live geändert haben (z. B. den Take der
// Playout-Automation auf Player B durch das alte Programm „Player A“; Nutzerfund 2026-11-10).
func (s *Service) markPosted(wfID, role string) {
	s.unrestoredMu.Lock()
	if s.posted == nil {
		s.posted = map[string]bool{}
	}
	s.posted[unrestoredKey(wfID, role)] = true
	s.unrestoredMu.Unlock()
}

func (s *Service) wasPosted(wfID, role string) bool {
	s.unrestoredMu.Lock()
	defer s.unrestoredMu.Unlock()
	return s.posted[unrestoredKey(wfID, role)]
}

func (s *Service) isUnrestored(wfID, role string) bool {
	s.unrestoredMu.Lock()
	defer s.unrestoredMu.Unlock()
	_, ok := s.unrestored[unrestoredKey(wfID, role)]
	return ok
}

func (s *Service) clearUnrestored(wfID, role string) {
	s.unrestoredMu.Lock()
	delete(s.unrestored, unrestoredKey(wfID, role))
	s.unrestoredMu.Unlock()
	s.setPersistedMarker(wfID, false, role)
}

// clearUnrestoredWorkflow verwirft nur die Laufzeit-Merker (Stop/Update). Der
// gespeicherte Merker bleibt: die Wiederherstellung steht ja weiterhin aus.
func (s *Service) clearUnrestoredWorkflow(wfID string) {
	s.unrestoredMu.Lock()
	defer s.unrestoredMu.Unlock()
	prefix := wfID + "\x00"
	for k := range s.unrestored {
		if len(k) > len(prefix) && k[:len(prefix)] == prefix {
			delete(s.unrestored, k)
		}
	}
}

const unrestoredMarkerKey = "__unrestored"

func hasUnrestoredMarker(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	v, ok := m[unrestoredMarkerKey]
	return ok && string(v) == "true"
}

func withUnrestoredMarker(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	m[unrestoredMarkerKey] = json.RawMessage("true")
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

func stripUnrestoredMarker(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	if _, ok := m[unrestoredMarkerKey]; !ok {
		return raw
	}
	delete(m, unrestoredMarkerKey)
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

// stateCarriesIDs prüft nach dem Wiederherstellen nur die Felder, in denen
// aufgelöste Sender-/Node-IDs stehen: jedes Blatt von want, das eine dieser IDs
// ist, muss unter demselben Pfad in after stehen. Ein Vergleich des ganzen
// Dokuments scheiterte, sobald der Node Felder normalisiert oder ergänzt
// (Bildmischer: "did not stick" bei jedem Start, Nutzerfund 2026-11-05).
func stateCarriesIDs(after, want json.RawMessage, ids []string) bool {
	var a, w interface{}
	if json.Unmarshal(after, &a) != nil || json.Unmarshal(want, &w) != nil {
		return false
	}
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return carriesIDs(a, w, set)
}

func carriesIDs(a, w interface{}, ids map[string]bool) bool {
	switch wv := w.(type) {
	case string:
		if ids[wv] {
			as, _ := a.(string)
			return as == wv
		}
	case map[string]interface{}:
		am, _ := a.(map[string]interface{})
		for k, v := range wv {
			if !carriesIDs(am[k], v, ids) {
				return false
			}
		}
	case []interface{}:
		aa, _ := a.([]interface{})
		for i, v := range wv {
			var av interface{}
			if i < len(aa) {
				av = aa[i]
			}
			if !carriesIDs(av, v, ids) {
				return false
			}
		}
	}
	return true
}

// markSavedRolesUnrestored markiert alle Rollen, für die ein gespeicherter
// Zustand existiert, als noch nicht wiederhergestellt.
func (s *Service) markSavedRolesUnrestored(wfID string) {
	saved, err := s.store.GetRoleState(wfID)
	if err != nil {
		return
	}
	for role := range saved {
		s.markUnrestored(wfID, role)
	}
}

// retryUnrestored versucht für laufende Rollen mit ausstehender
// Wiederherstellung (Laufzeit-Merker oder gespeicherter Merker, z. B. nach einem
// Orchestrator-Neustart) einen weiteren Durchlauf. Nach maxUnrestoredRetries
// erfolglosen Runden wird NICHT aufgegeben: der Merker bleibt, damit der leere
// Ist-Stand den gespeicherten nie überschreibt (Nutzerfund 2026-11-05); es gibt
// dann nur noch je Runde einen einzelnen Versuch. Aufgehoben wird er durch eine
// erfolgreiche Wiederherstellung oder ein ausdrückliches Speichern (Pin).
func (s *Service) retryUnrestored(wf Workflow) {
	saved, err := s.store.GetRoleState(wf.ID)
	if err != nil {
		return
	}
	for role := range wf.Runtime {
		raw, ok := saved[role]
		if !s.isUnrestored(wf.ID, role) && !hasUnrestoredMarker(raw) {
			continue
		}
		if !ok {
			s.clearUnrestored(wf.ID, role)
			continue
		}
		s.unrestoredMu.Lock()
		if s.unrestored == nil {
			s.unrestored = map[string]int{}
		}
		k := unrestoredKey(wf.ID, role)
		n := s.unrestored[k]
		s.unrestored[k] = n
		s.unrestoredMu.Unlock()

		retries := restoreStateRetries
		if n >= maxUnrestoredRetries {
			retries = 1
		}
		if err := s.restoreOneRoleStateN(wf, role, raw, retries); err == nil {
			continue
		} else if n+1 == maxUnrestoredRetries {
			slog.Warn("workflows: role state could not be restored, keeping saved state untouched until it succeeds or is saved explicitly", "workflow", wf.ID, "role", role, "error", err)
		} else {
			slog.Warn("workflows: role state restore retry failed", "workflow", wf.ID, "role", role, "error", err)
		}
		s.unrestoredMu.Lock()
		if n+1 <= maxUnrestoredRetries {
			s.unrestored[k] = n + 1
		}
		s.unrestoredMu.Unlock()
	}
}

// defaultRoleStateBackupInterval: Takt der periodischen Sicherung laufender
// Workflows (Nutzerwunsch 2026-10-14: Bedienzustand, z. B. das Testbild einer
// Quelle, soll auch ohne sauberen Stop — Absturz, `make stop` — erhalten
// bleiben). OMP_ROLE_STATE_BACKUP_INTERVAL überschreibt (Go-Duration, "0" =
// aus).
const defaultRoleStateBackupInterval = 60 * time.Second

func roleStateBackupInterval() time.Duration {
	v := os.Getenv("OMP_ROLE_STATE_BACKUP_INTERVAL")
	if v == "" {
		return defaultRoleStateBackupInterval
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		slog.Warn("workflows: invalid OMP_ROLE_STATE_BACKUP_INTERVAL, using default", "value", v)
		return defaultRoleStateBackupInterval
	}
	return d
}

// RunRoleStateBackup sichert bis ctx endet periodisch den Bedienzustand aller
// Rollen jedes Workflows im Status "started" (captureRoleState, best effort).
func (s *Service) RunRoleStateBackup(ctx context.Context) {
	interval := roleStateBackupInterval()
	if interval == 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			wfs, err := s.store.List()
			if err != nil {
				slog.Warn("workflows: role state backup: list failed", "error", err)
				continue
			}
			for _, wf := range wfs {
				if wf.Status == StatusStarted {
					s.retryUnrestored(wf)
					s.captureRoleState(wf)
				}
			}
		}
	}
}

// MarkRespawned markiert für laufende Workflows alle Rollen, deren Instanz nach einem Neustart/Reboot frisch
// (leer) gestartet wurde, als noch nicht wiederhergestellt. Die Backup-Runde (RunRoleStateBackup) stellt den
// gespeicherten Zustand dann wieder her und erfasst die Rolle bis dahin nicht (sonst überschriebe der leere
// Ist-Stand den guten: Mischer ohne DSK, Grafik ohne gesendete Seite). Nur frisch gestartete Instanzen —
// überlebende Nodes behalten ihren Live-Zustand.
func (s *Service) MarkRespawned(instanceIDs []string) {
	if len(instanceIDs) == 0 {
		return
	}
	fresh := make(map[string]bool, len(instanceIDs))
	for _, id := range instanceIDs {
		fresh[id] = true
	}
	wfs, err := s.store.List()
	if err != nil {
		return
	}
	for _, wf := range wfs {
		if wf.Status != StatusStarted {
			continue
		}
		saved, err := s.store.GetRoleState(wf.ID)
		if err != nil {
			continue
		}
		for role, rt := range wf.Runtime {
			if _, ok := saved[role]; ok && fresh[rt.InstanceID] {
				s.markUnrestored(wf.ID, role)
			}
		}
	}
}

func (s *Service) savedRoleState(id, role string) (json.RawMessage, bool) {
	saved, err := s.store.GetRoleState(id)
	if err != nil {
		return nil, false
	}
	raw, ok := saved[role]
	return raw, ok
}
