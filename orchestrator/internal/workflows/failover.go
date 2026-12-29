// K7 Teil 4 — Hot-Standby (docs/END-GOAL-FEATURES.md §7.4/§7.7,
// UMSETZUNG.md §7): automatischer Cross-Host-Failover für Rollen mit einer
// warmen Standby-Rolle (Role.StandbyFor, s. types.go). Zwei Auslöser:
//
//  1. Crash-Loop erschöpft (launcher.FailoverObserver.InstanceGaveUp) —
//     der Launcher hat die bestehende Crash-Loop-Bremse gezogen
//     (maxCrashRestarts=5/crashRestartWindow=60s, launcher.go) und startet
//     die Instanz nicht mehr automatisch neu (§7.5 Punkt 2: dieselbe
//     Schwelle wird als Failover-Trigger wiederverwendet, keine neue
//     Konfiguration).
//  2. Host komplett offline (RunFailoverWatcher-Ticker) — die Host-
//     Telemetrie (hosts.Tracker) ist seit hostOfflineTimeout ausgeblieben,
//     ein reiner Prozess-Crash-Loop würde diesen Fall NIE melden (der
//     Host-Agent selbst ist ja weg, es gibt kein NATS-Exit-Event).
//
// Die eigentliche Übernahme (promoteStandby) ist strukturell dieselbe
// Operation wie rewireAfterRestart (service.go, K7-Teil-1-Rewiring) — eine
// Rolle bekommt eine neue Instanz/Node-ID, alle ihre Connections werden
// neu angewendet, Runtime persistiert, SSE publiziert. Der einzige
// Unterschied: die "neue" Instanz ist die bereits laufende, warme
// Standby-Instanz statt einer frisch neu gestarteten derselben Rolle, und
// zusätzlich wird der zuletzt erfasste Bedienzustand (state.go) auf sie
// übertragen — "warm-unabonniert" bedeutet, die Standby-Node hat selbst
// noch keinen eigenen Bedienzustand, s. §7.7 ("kein Command-Mirroring,
// importiert nur den Bedienzustand bei Übernahme").
package workflows

import (
	"context"
	"encoding/json"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/opsmetrics"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

// hostOfflineTimeout: 4× der Host-Agent-Telemetriefrequenz (5s,
// host-agent/main.go telemetryInterval, s. placement.EvaluateInterval-
// Doku) — toleriert bis zu drei aufeinanderfolgende verpasste
// Telemetrie-Sendungen, bevor ein Host als komplett ausgefallen gilt
// (analog der Begründung von orchestrator/main.go healthStaleAfter für
// Node-Health, dort mit anderer Quelle/anderem Schwellwert).
const hostOfflineTimeout = 20 * time.Second

// failoverCheckInterval ist der Takt des RunFailoverWatcher-Tickers —
// gleich placement.EvaluateInterval (5s), aus demselben Grund: selten
// genug, um nicht unnötig zu pollen, oft genug, um einen Host-Ausfall
// zeitnah (< hostOfflineTimeout + eine Taktlänge) zu erkennen.
const failoverCheckInterval = 5 * time.Second

// HostMetricsReader ist die von Service für die Host-Offline-Erkennung
// genutzte Teilmenge von *hosts.Tracker (gleiches Interface-Entkopplungs-
// Muster wie NodeLister/Launcher/EventPublisher/ResourcePrecheck) —
// implementiert vom bereits in main.go existierenden hostMetricsTracker.
type HostMetricsReader interface {
	Get(hostID string) (hosts.Metrics, bool)
}

// SetHostMetrics verdrahtet den Host-Telemetrie-Reader nach dem
// Konstruieren (main.go: hostMetricsTracker existiert unabhängig vom
// workflows.Service, gleiches Nachträglich-Verdrahtungsmuster wie
// launcher.SetRestartObserver/SetFailoverObserver). Nicht
// nebenläufigkeitsgeschützt — vor dem ersten RunFailoverWatcher-Tick
// verdrahten, wie die übrigen main.go-Service-Verkabelungen auch.
func (s *Service) SetHostMetrics(m HostMetricsReader) {
	s.hostMetrics = m
}

// failoverEvent ist der Payload des "workflow.failover"-SSE-Events.
type failoverEvent struct {
	WorkflowID     string    `json:"workflowId"`
	Role           string    `json:"role"`
	FromInstanceID string    `json:"fromInstanceId"`
	ToInstanceID   string    `json:"toInstanceId"`
	Trigger        string    `json:"trigger"` // "crash-loop" oder "host-offline"
	At             time.Time `json:"at"`
}

func (s *Service) publishFailover(ev failoverEvent) {
	if s.events == nil {
		return
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}
	s.events.Broadcast(sse.Event{Type: "workflow.failover", Data: data})
}

// InstanceGaveUp implementiert launcher.FailoverObserver (Trigger 1) — der
// Launcher hat instanceID endgültig aufgegeben (Crash-Loop-Bremse
// gezogen). Best effort/asynchron, gleiches Muster wie InstanceRestarted/
// rewireAfterRestart: kein Standby für die betroffene Rolle ist kein
// Fehlerfall, nur der bestehende K7-Teil-1-Zustand ("crashed, wartet auf
// Bediener") bleibt unverändert bestehen.
func (s *Service) InstanceGaveUp(instanceID string) {
	safego.Go("workflows.tryPromoteForInstance", func() { s.tryPromoteForInstance(instanceID, "crash-loop") })
}

// standbyFirstExitEnabled liest OMP_STANDBY_FIRST_EXIT: "off" stellt das frühere Verhalten wieder her (Übernahme erst
// nach erschöpfter Crash-Loop-Bremse). Standard: an.
func standbyFirstExitEnabled() bool {
	return strings.ToLower(strings.TrimSpace(os.Getenv("OMP_STANDBY_FIRST_EXIT"))) != "off"
}

// InstanceExited implementiert launcher.ExitObserver (Kapitel 109, Stufe A): schon das ERSTE unerwartete Prozessende
// einer Primärrolle mit Standby löst die Übernahme aus. Ein Neustart-Versuch am selben Ort dauert Sekunden und wäre
// ohnehin sichtbar; der warme Standby läuft bereits. Die Crash-Loop-Bremse bleibt für den Wiederanlauf der
// ausgefallenen Instanz zuständig, nicht für die Entscheidung zu übernehmen. Rollen ohne Standby sind nicht betroffen
// (tryPromoteForInstance kehrt dort sofort zurück).
func (s *Service) InstanceExited(instanceID string) {
	if !standbyFirstExitEnabled() {
		return
	}
	safego.Go("workflows.tryPromoteForInstance.firstExit", func() { s.tryPromoteForInstance(instanceID, "first-exit") })
}

func (s *Service) tryPromoteForInstance(instanceID, trigger string) {
	wf, role, ok := s.findStartedRoleForInstance(instanceID)
	if !ok {
		return
	}
	standbyRole := s.standbyRoleFor(wf, role)
	if standbyRole == "" {
		return
	}
	s.promoteStandby(wf, role, standbyRole, trigger)
}

// findStartedRoleForInstance sucht wie rewireAfterRestart (service.go) den
// laufenden Workflow+Rolle, deren aktuelle Runtime-InstanceID instanceID
// ist.
func (s *Service) findStartedRoleForInstance(instanceID string) (Workflow, string, bool) {
	wfs, err := s.store.List()
	if err != nil {
		slog.Warn("workflows: findStartedRoleForInstance: list failed", "error", err)
		return Workflow{}, "", false
	}
	for _, wf := range wfs {
		if wf.Status != StatusStarted {
			continue
		}
		for role, rt := range wf.Runtime {
			if rt.InstanceID == instanceID {
				return wf, role, true
			}
		}
	}
	return Workflow{}, "", false
}

// standbyRoleFor liefert den Namen der Rolle mit StandbyFor == primaryRole
// in wf, falls vorhanden (validate() in service.go garantiert höchstens
// eine).
func (s *Service) standbyRoleFor(wf Workflow, primaryRole string) string {
	for _, r := range wf.Definition.Roles {
		if r.StandbyFor == primaryRole {
			return r.Name
		}
	}
	return ""
}

// promoteStandby lässt die Standby-Rolle standbyRole die Rolle primaryRole
// übernehmen. Lädt den Workflow frisch aus dem Store (wie
// rewireAfterRestart — zwischen Trigger-Erkennung und hier könnte der
// Workflow bereits gestoppt oder die Übernahme bereits durch den jeweils
// anderen Trigger erfolgt sein, s. Idempotenz-Check unten).
func (s *Service) promoteStandby(wf Workflow, primaryRole, standbyRole, trigger string) {
	// Eine Übernahme je Rolle zur selben Zeit: der Host-Offline-Wächter feuert alle failoverCheckInterval erneut,
	// bis der frühe Commit unten sichtbar ist, und Crash-Loop- und Host-Offline-Auslöser können zusammenfallen.
	// Ohne diese Sperre konnten zwei Läufe gleichzeitig Zustand einspielen und Verbindungen anwenden.
	key := wf.ID + "|" + primaryRole
	if _, busy := s.promoting.LoadOrStore(key, struct{}{}); busy {
		return
	}
	defer s.promoting.Delete(key)
	defer func(began time.Time) {
		if cur, err := s.store.Get(wf.ID); err == nil && cur.Status == StatusStarted {
			result := "failed"
			if rt := cur.Runtime[primaryRole]; rt.InstanceID != "" && rt.InstanceID != wf.Runtime[primaryRole].InstanceID {
				result = "ok"
			}
			opsmetrics.Operation("failover", result, began)
		}
	}(time.Now())

	fresh, err := s.store.Get(wf.ID)
	if err != nil {
		slog.Warn("workflows: promoteStandby: reload failed", "workflow", wf.ID, "error", err)
		return
	}
	if fresh.Status != StatusStarted {
		return
	}
	wf = fresh

	standbyRuntime, ok := wf.Runtime[standbyRole]
	if !ok || standbyRuntime.InstanceID == "" {
		slog.Warn("workflows: promoteStandby: standby role not registered", "workflow", wf.ID, "role", standbyRole)
		return
	}
	primaryRuntime := wf.Runtime[primaryRole]
	if primaryRuntime.InstanceID == standbyRuntime.InstanceID {
		// Bereits übernommen — Idempotenz, falls Crash-Loop- und
		// Host-Offline-Trigger kurz hintereinander für dieselbe Rolle
		// feuern.
		return
	}
	if _, ok := s.nodeForRole(wf, standbyRole); !ok {
		slog.Warn("workflows: promoteStandby: standby node not resolved in registry", "workflow", wf.ID, "role", standbyRole)
		return
	}
	// Keine Übernahme auf einen Standby, der selbst nicht läuft (gleicher ausgefallener Host, oder vom Launcher als
	// abgestürzt geführt): die Rolle zeigte danach auf eine tote Instanz und die Oberfläche meldete eine
	// erfolgreiche Übernahme. Der Zustand bleibt stattdessen sichtbar "Primär ausgefallen".
	if s.hostOffline(standbyRuntime.HostID) {
		slog.Warn("workflows: promoteStandby: standby host is offline too, not promoting",
			"workflow", wf.ID, "role", primaryRole, "standbyRole", standbyRole, "host", standbyRuntime.HostID)
		return
	}
	if ll, ok := s.launcher.(interface{ List() []launcher.Instance }); ok {
		for _, in := range ll.List() {
			if in.ID == standbyRuntime.InstanceID && in.Crashed {
				slog.Warn("workflows: promoteStandby: standby instance has crashed, not promoting",
					"workflow", wf.ID, "role", primaryRole, "standbyRole", standbyRole, "instance", in.ID)
				return
			}
		}
	}

	fromInstanceID := primaryRuntime.InstanceID

	taken := RoleRuntime{
		InstanceID:    standbyRuntime.InstanceID,
		NodeID:        standbyRuntime.NodeID,
		HostID:        standbyRuntime.HostID,
		StandbyActive: true,
		SeedRole:      seedRoleName(wf, standbyRole),
	}

	// Übernahme SOFORT committen, bevor der langsame Teil (State-Restore,
	// Connections) beginnt — live gefunden (Hot-Standby-Live-Test): ohne
	// diesen frühen Zwischen-Persist gäbe es unten nichts, wogegen die
	// Freshness-Re-Checks (stillBacks) sinnvoll prüfen könnten — die DB
	// zeigte noch die ALTE (gecrashte) InstanceID, ein Check gegen
	// standbyRuntime.InstanceID schlug dadurch schon beim allerersten
	// Connection-Versuch fehl und brach die eigene, gerade erst begonnene
	// Übernahme sofort wieder ab. Dieser frühe Commit macht die neue
	// Zuordnung zur DB-Wahrheit, GENAU wie ein normaler Restart-Zyklus
	// (rewireAfterRestart) seine InstanceID von Anfang an unverändert
	// lässt — ab hier gilt für stillBacks dieselbe Grundannahme.
	s.markUnrestored(wf.ID, primaryRole)
	wf, err = s.setRole(wf.ID, primaryRole, fromInstanceID, taken)
	if err != nil {
		slog.Warn("workflows: promoteStandby: early commit failed", "workflow", wf.ID, "error", err)
		return
	}
	s.publish(wf)

	// Zuletzt erfassten Bedienzustand übertragen, BEVOR die Connections
	// neu angewendet werden — restoreOneRoleState (state.go) löst
	// role:<primaryRole>:sender:<index>-Aliase gegen die gerade oben
	// aktualisierte Runtime auf, muss also nach der Runtime-Mutation
	// laufen, um auf die STANDBY-Node statt der toten Primär-Node zu
	// zeigen. §7.7: "importiert nur den Bedienzustand" — kein Frame-Sync.
	// Live-Standby: Befehle wurden laufend mitgespiegelt (command_mirror.go) — der gesicherte Stand ist bis zu 5 s ÄLTER als der
	// des Standby und würde ihn zurückdrehen. Nur einspielen, wenn noch ein Nachziehen aussteht (ein Befehl kam nicht an).
	_, resyncDue := s.resyncPending.Load(wf.ID + "|" + primaryRole)
	if def, _ := roleByName(wf, standbyRole); def.StandbyLive && !resyncDue {
		slog.Info("workflows: promoteStandby: live standby, keeping its mirrored state", "workflow", wf.ID, "role", primaryRole)
	} else if saved, err := s.store.GetRoleState(wf.ID); err != nil {
		slog.Warn("workflows: promoteStandby: load role state failed", "workflow", wf.ID, "error", err)
	} else if raw, ok := saved[primaryRole]; ok {
		if err := s.restoreOneRoleState(wf, primaryRole, raw); err != nil {
			slog.Warn("workflows: promoteStandby: state restore failed", "workflow", wf.ID, "role", primaryRole, "error", err)
		}
	}

	// Alle Connections der Primärrolle neu anwenden — identisch zu
	// rewireAfterRestart, deckt sowohl IS-05-Connect als auch
	// Crosspoint-Methodenruf ab (beide Fälle laufen durch applyConnection).
	var failed []Connection
	for _, conn := range connectionsForTakeover(wf, primaryRole, standbyRole) {
		// Freshness-Re-Check pro Verbindung — gleicher Grund/gleiches
		// Live-Fund-Muster wie rewireAfterRestart.stillBacks (service.go,
		// dortige ausführliche Doku): die vorige applyConnection dieser
		// Schleife kann selbst mehrere Sekunden dauern, währenddessen
		// könnte eine noch neuere Übernahme (z. B. der jeweils andere
		// Trigger, Crash-Loop vs. Host-Offline, kurz hintereinander) diese
		// Rolle bereits erneut überholt haben.
		if _, ok := s.stillBacks(wf.ID, primaryRole, standbyRuntime.InstanceID); !ok {
			slog.Info("workflows: promoteStandby: role superseded mid-reconnect, aborting remaining connections",
				"workflow", wf.ID, "role", primaryRole, "instance", standbyRuntime.InstanceID)
			return
		}

		fromNode, ok := s.nodeForRole(wf, conn.FromRole)
		if !ok {
			failed = append(failed, conn)
			slog.Warn("workflows: promoteStandby: sender role not ready", "workflow", wf.ID, "connection", conn)
			continue
		}
		toNode, ok := s.nodeForRole(wf, conn.ToRole)
		if !ok {
			failed = append(failed, conn)
			slog.Warn("workflows: promoteStandby: receiver role not ready", "workflow", wf.ID, "connection", conn)
			continue
		}
		connectCtx, connectCancel := context.WithTimeout(context.Background(), registrationTimeout.Load())
		err := s.applyConnection(connectCtx, conn, fromNode, toNode, roleNodeType(wf, conn.ToRole))
		connectCancel()
		if err != nil {
			failed = append(failed, conn)
			slog.Warn("workflows: promoteStandby: reconnect failed", "workflow", wf.ID, "connection", conn, "error", err)
		}
	}

	if len(failed) > 0 {
		safego.Go("workflows.retryConnections", func() {
			s.retryConnections(wf.ID, primaryRole, standbyRuntime.InstanceID, failed)
		})
	}

	// Runtime ist bereits committet (s. früher Persist oben) — hier nur
	// noch das erklärende "workflow.failover"-Event, best effort
	// übersprungen, falls diese Übernahme inzwischen selbst schon wieder
	// überholt wurde (kein doppelt-irreführender Toast in der UI).
	if _, ok := s.stillBacks(wf.ID, primaryRole, standbyRuntime.InstanceID); !ok {
		return
	}
	s.publishFailover(failoverEvent{
		WorkflowID:     wf.ID,
		Role:           primaryRole,
		FromInstanceID: fromInstanceID,
		ToInstanceID:   standbyRuntime.InstanceID,
		Trigger:        trigger,
		At:             time.Now(),
	})
	slog.Info("workflows: standby promoted", "workflow", wf.ID, "role", primaryRole, "standbyRole", standbyRole, "trigger", trigger)

	// Abgrenzung: die alte Primärinstanz erfüllt keine Rolle mehr. Sie wird gestoppt bzw. — ist ihr Host nicht
	// erreichbar — ihr Stop vorgemerkt, damit sie nach dem Ende einer Netztrennung nicht weiter neben der
	// übernommenen Instanz sendet. Danach wird die Redundanz wiederhergestellt (neuer Standby auf einem anderen
	// Host), sofern der automatische Wiederanlauf nicht abgeschaltet ist.
	workflowID := wf.ID
	safego.Go("workflows.fenceAfterFailover", func() {
		s.fenceInstance(workflowID, fromInstanceID)
		if primaryDef, ok := roleByName(wf, primaryRole); ok && relocatesOnHostLoss(primaryDef) {
			s.rearmStandby(workflowID, primaryRole)
		}
	})
}

// RunFailoverWatcher läuft bis ctx endet, im failoverCheckInterval-Takt
// (main.go: eigene Goroutine, gleiches Muster wie placement.Engine.Run).
// Deckt pro Tick zwei Dinge ab, für jede Primärrolle MIT einer
// Standby-Rolle: (1) periodische Bedienzustands-Erfassung
// (captureOneRoleState, state.go) — ohne diese liefe promoteStandby beim
// Host-Offline-Trigger auf einen veralteten oder gar keinen Zustand,
// selbst wenn ein Stop nie erfolgte (captureRoleState lief bisher nur
// dort); (2) Host-Offline-Erkennung (Trigger 2). Beide Teile sind
// bewusst auf Rollen MIT Standby beschränkt — kein unnötiger /state-
// Overhead bzw. keine unnötige Telemetrie-Auswertung für redundanzlose
// Rollen (gleiche "kein Overhead ohne Bedarf"-Linie wie Kapitel 14s
// Profil-Sampling).
func (s *Service) RunFailoverWatcher(ctx context.Context) {
	led := time.Now() // läuft je Amtszeit einmal an (runWhileLeader)
	s.ledSince.Store(&led)
	ticker := time.NewTicker(failoverCheckInterval)
	defer ticker.Stop()
	fast := time.NewTicker(fastCheckInterval)
	defer fast.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.failoverTick()
		case <-fast.C:
			s.fastFailoverTick()
		}
	}
}

func (s *Service) failoverTick() {
	wfs, err := s.store.List()
	if err != nil {
		slog.Warn("workflows: failoverTick: list failed", "error", err)
		return
	}
	s.recoverInterrupted(wfs)
	// Ohne Bus oder bei Verlust der Mehrheit der Hosts sagt fehlende Telemetrie nichts: keine Übernahme (Review F4).
	trustTelemetry := s.busReady() && !s.massHostLoss(wfs)
	for _, wf := range wfs {
		if wf.Status != StatusStarted {
			continue
		}
		var senderToAlias map[string]string
		for _, role := range wf.Definition.Roles {
			standbyRole := s.standbyRoleFor(wf, role.Name)
			if standbyRole == "" {
				continue
			}
			if senderToAlias == nil {
				senderToAlias = s.buildSenderAliasIndex(wf)
			}
			if _, due := s.resyncPending.LoadAndDelete(wf.ID + "|" + role.Name); due {
				s.resyncLiveStandby(wf, role.Name)
			}
			s.captureOneRoleState(wf, role.Name, senderToAlias)
			if trustTelemetry {
				s.checkHostOffline(wf, role.Name, standbyRole)
			}
		}
		s.reconcileMigrationJournal(wf)
	}
	s.checkLostHosts(wfs)
	s.checkHungNodes(wfs)
	s.reconcileMissing(wfs, time.Now())
}

// massHostLoss: ist die Mehrheit der Hosts mit Aufgaben zugleich ohne Telemetrie (massLoss)?
func (s *Service) massHostLoss(wfs []Workflow) bool {
	lost, busy := map[string]bool{}, map[string]bool{}
	for _, wf := range wfs {
		if wf.Status != StatusStarted {
			continue
		}
		for _, rt := range wf.Runtime {
			if rt.InstanceID != "" && rt.HostID != "" {
				busy[rt.HostID] = true
				if s.hostOffline(rt.HostID) {
					lost[rt.HostID] = true
				}
			}
		}
	}
	return massLoss(len(lost), len(busy))
}

// checkHostOffline implementiert Trigger 2. rt.HostID=="" (lokal beim
// Orchestrator gestartet) wird übersprungen — der Orchestrator misst sich
// selbst nicht, gleiche Scope-Grenze wie placement.Engine.SelectHost
// (dortige Doku: "lokale Host-eigene Last fließt NICHT ein"). Bereits
// übernommene Rollen (StandbyActive) werden ebenfalls übersprungen —
// sonst würde ein dauerhaft offline bleibender ursprünglicher Host bei
// jedem Tick erneut (erfolglos, da bereits derselbe Standby) zu
// promoteStandby führen.
func (s *Service) checkHostOffline(wf Workflow, primaryRole, standbyRole string) {
	if s.hostMetrics == nil {
		return
	}
	rt, ok := wf.Runtime[primaryRole]
	if !ok || rt.HostID == "" || rt.StandbyActive {
		return
	}
	if !s.hostOffline(rt.HostID) {
		return
	}
	slog.Warn("workflows: host offline, triggering failover",
		"workflow", wf.ID, "role", primaryRole, "host", rt.HostID)
	safego.Go("workflows.promoteStandby", func() { s.promoteStandby(wf, primaryRole, standbyRole, "host-offline") })
}

// hostOffline meldet, ob hostID seit hostOfflineTimeout keine Telemetrie mehr geliefert hat. Ein Host, von dem
// dieser Prozess noch NIE Telemetrie gesehen hat (Orchestrator-Neustart oder Führungswechsel, während der Host
// bereits ausgefallen war), gilt nach derselben Frist ab der ersten Beobachtung als ausgefallen — vorher blieb
// dieser Fall für immer unerkannt, weil es keinen "zuletzt gesehen"-Zeitpunkt gab. hostID "" (lokal) ist nie offline.
func (s *Service) hostOffline(hostID string) bool {
	if s.hostMetrics == nil || hostID == "" {
		return false
	}
	m, ok := s.hostMetrics.Get(hostID)
	s.hostUnseenMu.Lock()
	defer s.hostUnseenMu.Unlock()
	if ok {
		delete(s.hostUnseen, hostID)
		return time.Since(m.ReceivedAt) >= hostOfflineTimeout
	}
	if s.hostUnseen == nil {
		s.hostUnseen = map[string]time.Time{}
	}
	first, seen := s.hostUnseen[hostID]
	if !seen {
		s.hostUnseen[hostID] = time.Now()
		return false
	}
	return time.Since(first) >= hostOfflineTimeout
}

// connectionsForTakeover liefert die bei der Übernahme neu anzuwendenden Verbindungen der Primärrolle. Bei einem
// Live-Standby (Role.StandbyLive) stehen die Eingänge schon: nur die Ausgänge (FromRole == Primärrolle) werden umgesteckt.
// Ohne Live-Standby bleibt es bei allen Verbindungen in der Reihenfolge der Definition.
func connectionsForTakeover(wf Workflow, primaryRole, standbyRole string) []Connection {
	var out, in []Connection
	for _, conn := range wf.Definition.Connections {
		switch {
		case conn.FromRole == primaryRole:
			out = append(out, conn)
		case conn.ToRole == primaryRole:
			in = append(in, conn)
		}
	}
	if def, ok := roleByName(wf, standbyRole); ok && def.StandbyLive {
		// Live-Standby: die Eingänge stehen schon (gespiegelt) und seine Programm-/Preset-Wahl folgt den gespiegelten Befehlen. Sie
		// jetzt noch einmal anzuwenden hieße bei Mischern: `crosspoint.take` der Ursprungsquelle — das würde die Bedienung der letzten
		// Sekunden zurückdrehen (Live-Fund im Browser-Test, Kapitel 109). Fehlt etwas, holt resyncLiveStandby den Zustand nach.
		return out
	}
	// Reihenfolge der Definition unverändert.
	var all []Connection
	for _, conn := range wf.Definition.Connections {
		if conn.FromRole == primaryRole || conn.ToRole == primaryRole {
			all = append(all, conn)
		}
	}
	return all
}

// liveStandbyOf liefert die Live-Standby-Rolle zu primaryRole (Role.StandbyLive), sonst "".
func liveStandbyOf(wf Workflow, primaryRole string) string {
	for _, r := range wf.Definition.Roles {
		if r.StandbyFor == primaryRole && r.StandbyLive {
			return r.Name
		}
	}
	return ""
}

// mirrorStandbyInbound (Name aus Stufe A) verdrahtet den Live-Standby: Eingangs-Verbindungen der Primärrolle (ToRole == primaryRole) zusätzlich auf die
// Live-Standby-Rolle an — gleicher Sender, Empfänger des Standby. Best effort: Fehler werden nur protokolliert, der
// Standby bleibt dann kalt (die Übernahme wendet die Eingänge ohnehin noch einmal an). Ohne Live-Standby oder bei
// bereits übernommener Rolle passiert nichts.
func (s *Service) mirrorStandbyInbound(wf Workflow, primaryRole string) {
	standbyRole := liveStandbyOf(wf, primaryRole)
	if standbyRole == "" || wf.Runtime[primaryRole].StandbyActive {
		return
	}
	standbyNode, ok := s.nodeForRole(wf, standbyRole)
	if !ok {
		return
	}
	for _, conn := range wf.Definition.Connections {
		var from, to registry.NodeView
		var okFrom, okTo bool
		switch {
		case conn.ToRole == primaryRole:
			// Eingang der Primärrolle: derselbe Sender, Empfänger ist der Standby
			from, okFrom = s.nodeForRole(wf, conn.FromRole)
			to, okTo = standbyNode, true
			conn.ToRole = standbyRole
		case conn.FromRole == standbyRole:
			// ausdrücklich modellierter Ausgang des Standby (z. B. zum Redundanz-Umschalter, Kapitel 109 Stufe B)
			from, okFrom = standbyNode, true
			to, okTo = s.nodeForRole(wf, conn.ToRole)
		default:
			continue
		}
		if !okFrom || !okTo {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), registrationTimeout.Load())
		err := s.applyConnection(ctx, conn, from, to, roleNodeType(wf, conn.ToRole))
		cancel()
		if err != nil {
			slog.Warn("workflows: live standby: wiring failed", "workflow", wf.ID, "role", primaryRole, "standbyRole", standbyRole, "connection", conn, "error", err)
		}
	}
}

// refreshLiveStandbyInputs spiegelt die Eingänge aller Primärrollen neu, die von einem Ereignis an role (Start,
// Neustart, Umzug) betroffen sein können: die Rolle selbst als Primär oder Standby, oder als Quelle einer
// Eingangs-Verbindung. Keine Last ohne Live-Standby.
func (s *Service) refreshLiveStandbyInputs(wf Workflow, role string) {
	for _, r := range wf.Definition.Roles {
		if !r.StandbyLive || r.StandbyFor == "" {
			continue
		}
		primary := r.StandbyFor
		affected := role == "" || role == primary || role == r.Name
		if !affected {
			for _, conn := range wf.Definition.Connections {
				if conn.ToRole == primary && conn.FromRole == role {
					affected = true
					break
				}
			}
		}
		if affected {
			s.mirrorStandbyInbound(wf, primary)
			// Das Spiegeln der Eingänge wendet bei Mischern `crosspoint.take` auf den Standby an und überschreibt dessen Wahl:
			// danach den Bedienzustand der Primärrolle beim nächsten Takt nachziehen.
			s.resyncPending.Store(wf.ID+"|"+primary, struct{}{})
		}
	}
}

// withStandbyRedundancy sorgt dafür, dass eine Primärrolle und ihr Standby nie ohne Not auf demselben Host landen (Live-Fund
// Kapitel 109: ein ausdrücklich verdrahteter Standby wurde mit seiner Primärrolle zu einem Verbund und teilte deren Host — ein
// Host-Ausfall hätte beide getroffen). Fehlt beiden ein RedundancyGroup-Tag, bekommen sie ein gemeinsames („standby:<Primär>“);
// hat eine Seite schon eines, übernimmt die andere es. Zwei verschiedene gesetzte Tags bleiben unverändert (Nutzerwahl).
// Liefert eine Kopie der Rollenliste.
func withStandbyRedundancy(def Definition) Definition {
	roles := append([]Role(nil), def.Roles...)
	idx := map[string]int{}
	for i, r := range roles {
		idx[r.Name] = i
	}
	for i, r := range roles {
		if r.StandbyFor == "" {
			continue
		}
		pi, ok := idx[r.StandbyFor]
		if !ok {
			continue
		}
		switch {
		case roles[i].RedundancyGroup == "" && roles[pi].RedundancyGroup == "":
			roles[i].RedundancyGroup = "standby:" + r.StandbyFor
			roles[pi].RedundancyGroup = roles[i].RedundancyGroup
		case roles[i].RedundancyGroup == "":
			roles[i].RedundancyGroup = roles[pi].RedundancyGroup
		case roles[pi].RedundancyGroup == "":
			roles[pi].RedundancyGroup = roles[i].RedundancyGroup
		}
	}
	def.Roles = roles
	return def
}
