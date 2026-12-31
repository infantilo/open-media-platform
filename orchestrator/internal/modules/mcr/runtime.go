package mcr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// WorkflowAPI ist die schmale Schnittstelle zum Workflow-Dienst (*workflows.Service).
type WorkflowAPI interface {
	Create(name string, def workflows.Definition, adopt map[string]workflows.RoleRuntime, ownerOrgID string) (workflows.Workflow, error)
	Update(id, name string, def workflows.Definition) (workflows.Workflow, error)
	// Reshape ändert Rollen und Verbindungen eines laufenden Workflows, ohne die übrigen Rollen zu unterbrechen.
	Reshape(ctx context.Context, id, name string, def workflows.Definition) error
	Get(id string) (workflows.Workflow, error)
	List() ([]workflows.Workflow, error)
	Start(ctx context.Context, id string) error
	Stop(ctx context.Context, id string, confirm bool) error
	Delete(id string) error
	// RestartRole startet eine einzelne Rolle eines laufenden Workflows mit ihrer aktuellen Definition neu.
	RestartRole(ctx context.Context, id, role, format string, mixerLevels *int) error
}

// NodeAPI erreicht die Nodes der Workflow-Rollen.
type NodeAPI interface {
	// BaseURL: Adresse des Node-API einer Instanz (online), sonst false.
	BaseURL(instanceID string) (string, bool)
	// Do ruft die Node-API auf (Methode, vollständige URL, JSON-Körper oder nil) und gibt Körper und Statuscode zurück.
	Do(ctx context.Context, method, url string, body any) ([]byte, int, error)
}

// Runtime verbindet Events mit Workflows und Nodes. Die Datenbank ist die Quelle der Wahrheit: nach jedem (Neu-)Start einer
// Rolleninstanz schreibt `Reconcile` ihre Einstellungen aus der Datenbank an den Node zurück.
type Runtime struct {
	Wf         WorkflowAPI
	Nodes      NodeAPI
	SecretsDir func() string
	// Intercom: Rückwege zu den Leitungen (106.12); nil = keine Verknüpfung.
	Intercom *Intercom
	// Sources verbindet vorhandene Nodes (`transport.existing`) mit dem Normalizer; nil = nicht verfügbar.
	Sources SourceLinker
	// Capacity: Hosts und Profile für die Vorprüfung; nil = keine Vorprüfung.
	Capacity CapacitySource
	// Resolve ordnet einen Node seiner Workflow-Rolle zu (Alarmzuordnung); nil = keine Alarmhistorie.
	Resolve NodeResolver
	// Recorder startet/beendet Aufnahmeaufträge im Ingest (Aufzeichnung je Leitung); nil = keine Aufzeichnung.
	Recorder   Recorder
	recStarted map[string]time.Time
	// Binder legt Workflow-Bindungen für Event-Mitglieder an (Rechte je Event); nil = keine Bindungen.
	Binder Binder
	// GPIO setzt einen Kontaktausgang (Reaktion `gpio`); nil = nicht verfügbar.
	GPIO GPIOSetter
	// Tally: Stand aller Tally-Geber; nil = unbekannt, die Prüfung bleibt dann immer aktiv.
	Tally *TallyBoard
	// NodeAlive meldet, ob ein Geber noch registriert ist; nil = alle gelten.
	NodeAlive func(nodeID string) bool
	// Monitor: Verbinden und Finden der Überwachungs-Instanzen (106.13); nil = keine Überwachung.
	Monitor MonitorFabric
	// Alerter meldet MCR-eigene Alarme (Datenspur) in den globalen Alarmweg; nil = nur Alarmliste.
	Alerter func(alertsink.Alert)
	// Sender findet eine Instanz über ihren Namen (Sendewege); nil = sendende Nodes werden nicht überwacht.
	Sender func(label string) (instanceID string, online, found bool)
	// Poll/Timeout: Wartezeit auf Workflow-Zustände (Tests setzen kleine Werte).
	Poll    time.Duration
	Timeout time.Duration

	mu          sync.Mutex
	applied     map[string]string                // "<eventID>/<Rolle>" → Instanz-ID, an die die Einstellungen zuletzt gingen
	monLinked   map[string]string                // "<eventID>/<Leitung>" → Normalizer-/Scope-Instanz der Verbindung
	alarmMu     sync.Mutex                       // Eintritt/Ende eines Alarms nacheinander
	alarmQuiet  map[string]time.Time             // Alarm-ID → ruht laut Messgerät seit
	kickCh      chan struct{}                    // sofort abgleichen
	AlarmGrace  time.Duration                    // 0 = alarmGrace
	monAlarms   map[string]map[string][]string   // eventID → Leitung → aktive Prüfungen
	monDiag     map[string]map[string]*Diagnosis // eventID → Leitung → Ursachenanalyse
	monLast     map[string]MVLayout              // eventID → zuletzt berechnete Kacheln (Ampel, UMD), unabhängig vom Multiviewer
	recErr      map[string]string                // "<Event>/<Leitung>" → letzter Fehler beim Starten der Aufzeichnung
	pip         map[string]PipState              // eventID → Zustand des Alarm-PiPs
	alarmPurged time.Time
	strikes     map[string]int       // "<Event>/<Leitung>/<Art>" → Sender-Befunde in Folge
	stationUsed time.Time            // letzte Nutzung der Abhör-/Messstation
	station     map[string]Occupancy // Belegung je Gerät der Station (Abhören, Messgerät)
	watch       map[string]time.Time // eventID → letzte Ansicht der Überwachung
	monSent     map[string]monSent   // eventID → zuletzt gesendeter Multiviewer-Zustand
	dataBad     map[string]int       // "<eventID>/<Leitung>" → aufeinanderfolgende Läufe ohne Datenspur
	linked      map[string]string    // "<eventID>/<Rolle>" → "<Normalizer-Instanz>|<Quelle>" der zuletzt verbundenen Quelle
	arm         map[string]armState  // eventID → Zustand der Aktivierung „nur wenn auf Sendung“
	links       map[string]*linkRun  // Event → Intercom-Verknüpfungen (114.2)
	returns     map[string]returnRun // "<Event>/<Leitung>" → dynamischer Rückweg
	pendingIC   map[string]Event     // Event → Intercom-Rückwege, deren Abbau noch aussteht
	inFlight    map[string]bool      // Events, deren Abgleich gerade läuft
	dirty       map[string]bool      // Events, deren Workflow-Definition noch nachzuziehen ist
	params      paramCache           // Parameter der Leitungs-Nodes für die Statusabfrage
}

var ErrConfirm = errors.New("mcr: Stoppen auf Sendung braucht Bestätigung")

// ErrStale: das Event wurde geändert, seit die Eingaben geladen wurden.
var ErrStale = errors.New("mcr: das Event wurde inzwischen geändert")

// ErrForbidden: die Person darf die Handlung an diesem Event nicht ausführen (106.14).
var ErrForbidden = errors.New("mcr: dafür fehlt die Berechtigung")

func (rt *Runtime) poll() time.Duration {
	if rt.Poll > 0 {
		return rt.Poll
	}
	return 500 * time.Millisecond
}

func (rt *Runtime) timeout() time.Duration {
	if rt.Timeout > 0 {
		return rt.Timeout
	}
	return 90 * time.Second
}

func (rt *Runtime) secrets() string {
	if rt.SecretsDir == nil {
		return ""
	}
	return rt.SecretsDir()
}

// definitionFor materialisiert das Event mit dem aktuellen globalen Hausformat.
func (rt *Runtime) definitionFor(s *Service, e Event) (workflows.Definition, map[string]LineRoles, error) {
	g, err := s.GlobalHouse()
	if err != nil {
		return workflows.Definition{}, nil, err
	}
	d, r, _, err := Materialize(e, g, rt.secrets(), s.ChainConfig().ForEvent(e))
	return d, r, err
}

// Prepare legt den Workflow zum Event an oder aktualisiert ihn (planned → testing). Gibt die Workflow-ID zurück.
func (rt *Runtime) Prepare(ctx context.Context, s *Service, e Event) (string, error) {
	def, _, err := rt.definitionFor(s, e)
	if err != nil {
		return "", err
	}
	name := WorkflowName(e)
	if e.WorkflowID != "" {
		if _, err := rt.Wf.Get(e.WorkflowID); err == nil {
			if _, err := rt.Wf.Update(e.WorkflowID, name, def); err != nil {
				return "", fmt.Errorf("Workflow aktualisieren: %w", err)
			}
			return e.WorkflowID, nil
		}
	}
	wf, err := rt.Wf.Create(name, def, nil, "")
	if err != nil {
		return "", fmt.Errorf("Workflow anlegen: %w", err)
	}
	return wf.ID, nil
}

// StartWorkflow startet den Workflow (kehrt nach dem Anstoßen zurück; die Einstellungen gehen danach über Reconcile an die Nodes).
func (rt *Runtime) StartWorkflow(ctx context.Context, id string) error {
	if err := rt.Wf.Start(ctx, id); err != nil {
		return fmt.Errorf("Workflow starten: %w", err)
	}
	return nil
}

// StopWorkflow stoppt den Workflow (bestätigt, wenn `confirm`). Ein nicht laufender Workflow ist kein Fehler.
func (rt *Runtime) StopWorkflow(ctx context.Context, id string, confirm bool) error {
	running, err := rt.beginStop(ctx, id, confirm)
	if err != nil || !running {
		return err
	}
	return rt.waitStatus(ctx, id, workflows.StatusStopped)
}

// beginStop stößt das Stoppen an, ohne zu warten; `running` = es gibt etwas abzuwarten.
func (rt *Runtime) beginStop(ctx context.Context, id string, confirm bool) (running bool, err error) {
	err = rt.Wf.Stop(ctx, id, confirm)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, workflows.ErrNotRunning):
		return false, nil
	case errors.Is(err, workflows.ErrConfirmationRequired):
		return false, ErrConfirm
	default:
		return false, fmt.Errorf("Workflow stoppen: %w", err)
	}
}

func (rt *Runtime) waitStatus(ctx context.Context, id, want string) error {
	deadline := time.Now().Add(rt.timeout())
	for {
		wf, err := rt.Wf.Get(id)
		if err != nil {
			return err
		}
		if wf.Status == want {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Workflow %s: Zustand %q nicht erreicht (aktuell %q)", id, want, wf.Status)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(rt.poll()):
		}
	}
}

// DeleteWorkflow gibt den Workflow frei (stoppt ihn vorher, falls nötig).
func (rt *Runtime) DeleteWorkflow(ctx context.Context, id string) error {
	if err := rt.StopWorkflow(ctx, id, true); err != nil {
		return err
	}
	if err := rt.Wf.Delete(id); err != nil && !errors.Is(err, workflows.ErrNotFound) {
		return fmt.Errorf("Workflow löschen: %w", err)
	}
	rt.forget(id)
	return nil
}

func (rt *Runtime) forget(string) {}

// SetConfirmStop schaltet die Stoppbestätigung des laufenden Workflows (ab `live`).
func (rt *Runtime) SetConfirmStop(ctx context.Context, s *Service, e Event) error {
	def, _, err := rt.definitionFor(s, e)
	if err != nil {
		return err
	}
	_, err = rt.Wf.Update(e.WorkflowID, WorkflowName(e), def)
	return err
}

// Refresh schreibt Änderungen eines laufenden Events in die Workflow-Definition (für den nächsten Start) und sofort an die Nodes.
func (rt *Runtime) Refresh(ctx context.Context, s *Service, e Event) error {
	if e.WorkflowID == "" {
		return nil
	}
	def, _, err := rt.definitionFor(s, e)
	if err != nil {
		return err
	}
	// Läuft der Workflow und ändern sich Rollen oder Verbindungen (Leitung zugefügt/entfernt, Kette geändert), formt `Reshape` ihn
	// um; sonst genügt `Update` (Einstellungen). So bekommt eine neue Leitung im laufenden Event ihre Bausteine ohne Neustart.
	cur, gerr := rt.Wf.Get(e.WorkflowID)
	running := gerr == nil && cur.Status == workflows.StatusStarted
	var restart []workflows.Role
	if running {
		restart = changedInputs(cur.Definition, def)
	}
	if running && topologyDiffers(cur.Definition, def) {
		if err := rt.Wf.Reshape(ctx, e.WorkflowID, WorkflowName(e), def); err != nil {
			return fmt.Errorf("Workflow umformen: %w", err)
		}
	} else if _, err := rt.Wf.Update(e.WorkflowID, WorkflowName(e), def); err != nil && !errors.Is(err, workflows.ErrNotStopped) {
		return fmt.Errorf("Workflow aktualisieren: %w", err)
	}
	for _, r := range restart {
		if err := rt.Wf.RestartRole(ctx, e.WorkflowID, r.Name, r.Format, nil); err != nil {
			return fmt.Errorf("Eingang %s neu starten: %w", r.Name, err)
		}
	}
	rt.ForceApply(e.ID)
	return nil
}

// changedInputs: extern konfigurierte Rollen (Ein-/Ausgänge der Leitungen), deren
// Startumgebung sich geändert hat, während Name und Typ gleich blieben. Nur ein Neustart bringt die Änderung an den Node.
func changedInputs(old, nw workflows.Definition) []workflows.Role {
	prev := map[string]workflows.Role{}
	for _, r := range old.Roles {
		prev[r.Name] = r
	}
	var out []workflows.Role
	for _, r := range nw.Roles {
		p, ok := prev[r.Name]
		// Ohne früheren Fingerabdruck (Workflow aus einem älteren Stand) ist keine Änderung feststellbar: kein Neustart.
		if ok && p.ConfigHash != "" && p.NodeType == r.NodeType && p.ConfigHash != r.ConfigHash {
			out = append(out, r)
		}
	}
	return out
}

// teardownIntercom baut die Rückwege eines Events ab. Ein nicht erreichbares Intercom hält den Abbau nicht auf: Es gibt eine
// Warnung am Event, und die Abgleichschleife holt den Abbau nach.
func (rt *Runtime) teardownIntercom(ctx context.Context, s *Service, e Event) {
	err := rt.Intercom.Teardown(ctx, e)
	rt.mu.Lock()
	if err == nil {
		delete(rt.pendingIC, e.ID)
	} else {
		if rt.pendingIC == nil {
			rt.pendingIC = map[string]Event{}
		}
		rt.pendingIC[e.ID] = e
	}
	rt.mu.Unlock()
	if err != nil {
		slog.Warn("mcr: Intercom-Rückwege noch nicht abgebaut", "event", e.ID, "error", err)
		_ = s.St.SetWarnings(ctx, e.ID, []string{msgIcTeardown})
	}
}

// retryIntercom holt ausstehende Abbauten nach; ein wieder gestartetes Event braucht seine Rückwege und fällt heraus.
func (rt *Runtime) retryIntercom(ctx context.Context, s *Service) {
	rt.mu.Lock()
	pending := slices.Collect(maps.Values(rt.pendingIC))
	rt.mu.Unlock()
	for _, p := range pending {
		unlock, ok := s.tryLockEvent(p.ID)
		if !ok {
			continue
		}
		cur, err := s.St.GetEvent(ctx, p.ID)
		switch {
		case err == nil && (cur.State == StateTesting || cur.State == StateLive):
			rt.mu.Lock()
			delete(rt.pendingIC, p.ID)
			rt.mu.Unlock()
		case err == nil || errors.Is(err, ErrNotFound):
			rt.teardownIntercom(ctx, s, p)
			rt.mu.Lock()
			_, still := rt.pendingIC[p.ID]
			rt.mu.Unlock()
			if !still && err == nil {
				_ = s.St.SetWarnings(ctx, p.ID, nil)
			}
		}
		unlock()
	}
}

// ForceApply: beim nächsten Abgleich alle Einstellungen des Events erneut senden.
func (rt *Runtime) ForceApply(eventID string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for k := range rt.applied {
		if len(k) > len(eventID) && k[:len(eventID)+1] == eventID+"/" {
			delete(rt.applied, k)
		}
	}
}

func (rt *Runtime) patch(ctx context.Context, base, name string, value any) error {
	b, code, err := rt.Nodes.Do(ctx, http.MethodPatch, base+"/params/"+name, map[string]any{"value": value})
	if err != nil {
		return err
	}
	if code >= 300 {
		return fmt.Errorf("PATCH %s: HTTP %d %s", name, code, bytes.TrimSpace(b))
	}
	return nil
}

// Reconcile gleicht ein laufendes Event ab: für jede Rolleninstanz, die der Datenbank noch nicht entspricht (neu gestartet), gehen
// Hausformat und Ausgleichs-Einstellungen aus der Datenbank an den Node. Gibt die Zahl der erfolgreich versorgten Leitungen zurück.
func (rt *Runtime) Reconcile(ctx context.Context, s *Service, e Event) (int, error) {
	if e.WorkflowID == "" || (e.State != StateTesting && e.State != StateLive) {
		return 0, nil
	}
	wf, err := rt.Wf.Get(e.WorkflowID)
	if err != nil || wf.Status != workflows.StatusStarted {
		return 0, err
	}
	_, roles, err := rt.definitionFor(s, e)
	if err != nil {
		return 0, err
	}
	g, _ := s.GlobalHouse()
	ev, _ := ParseHouse(e.HouseFormat)
	done := 0
	var firstErr error
	for _, l := range e.Lines {
		lr, ok := roles[l.ID]
		if !ok {
			continue
		}
		rr, ok := wf.Runtime[lr.Normalizer]
		if !ok || rr.InstanceID == "" {
			continue
		}
		key := e.ID + "/" + lr.Normalizer
		rt.mu.Lock()
		same := rt.applied[key] == rr.InstanceID
		rt.mu.Unlock()
		if same {
			done++
			continue
		}
		base, ok := rt.Nodes.BaseURL(rr.InstanceID)
		if !ok {
			continue // Node noch nicht in der Registry: nächster Abgleich
		}
		lh, _ := ParseHouse(l.HouseFormat)
		failed := false
		for _, p := range NodeParams(l, Effective(g, ev, lh), s.ChainConfig().ForEvent(e).ForLine(l).Slots) {
			if err := rt.patch(ctx, base, p.Name, p.Value); err != nil {
				failed = true
				if firstErr == nil {
					firstErr = fmt.Errorf("Leitung %q: %w", l.Name, err)
				}
				break
			}
		}
		if failed {
			continue
		}
		rt.mu.Lock()
		if rt.applied == nil {
			rt.applied = map[string]string{}
		}
		rt.applied[key] = rr.InstanceID
		rt.mu.Unlock()
		done++
	}
	rt.ReconcileBindings(ctx, s, e)
	rt.reconcileStages(ctx, e, wf, roles)
	{
		inst := map[string]string{}
		for role, rr := range wf.Runtime {
			inst[role] = rr.InstanceID
		}
		rt.checkData(ctx, s, e, inst, roles)
	}
	rt.reconcileRecordings(ctx, s, e, wf, roles)
	rt.reconcileIntercom(ctx, s, e, wf, roles)
	armed := rt.updateArming(e, wf, roles)
	if !armed {
		rt.closeScopeAlarms(ctx, s, e)
	}
	rt.reconcileMonitoring(ctx, s, e, wf, roles)
	if err := rt.reconcileSources(ctx, e, wf, roles); err != nil && firstErr == nil {
		firstErr = err
	}
	return done, firstErr
}

// SourceLinker verbindet die Sender eines vorhandenen Nodes mit den Empfängern einer Normalizer-Instanz (Bild und Ton).
type SourceLinker interface {
	// Link verbindet Bild mit der Instanz `videoInst` und Ton mit `audioInst` (erste Glieder der Kette, oft derselbe Normalizer).
	Link(ctx context.Context, src Existing, videoInst, audioInst string) error
}

// reconcileSources verbindet vorhandene Quell-Nodes; je Normalizer-Instanz und Quelle nur einmal (nach einem Neustart erneut).
func (rt *Runtime) reconcileSources(ctx context.Context, e Event, wf workflows.Workflow, roles map[string]LineRoles) error {
	if rt.Sources == nil {
		return nil
	}
	var firstErr error
	// Weitere Quellen (Kap. 113.2) werden wie die Hauptquelle verbunden, an ihren eigenen Normalizer.
	lines := e.Lines
	extra := map[string]LineRoles{}
	for _, l := range e.Lines {
		p, _ := patchOf(l)
		for _, src := range p.Sources {
			if sr, ok := roles[l.ID].Sources[src.ID]; ok && len(src.Transport) > 0 {
				v := sourceLine(l, src)
				extra[v.ID] = LineRoles{Normalizer: sr.Normalizer}
				lines = append(slices.Clip(lines), v)
			}
		}
	}
	for _, l := range lines {
		ex := ExistingSourceOf(l)
		lr, ok := roles[l.ID]
		if !ok {
			lr, ok = extra[l.ID]
		}
		if ex == nil || !ok {
			continue
		}
		vInst, aInst := instanceOf(wf, lr.VideoIn()), instanceOf(wf, lr.AudioIn())
		if vInst == "" || aInst == "" {
			continue
		}
		key := e.ID + "/" + lr.Normalizer
		sig := vInst + "|" + aInst + "|" + ex.Signature()
		rt.mu.Lock()
		same := rt.linked[key] == sig
		rt.mu.Unlock()
		if same {
			continue
		}
		if err := rt.Sources.Link(ctx, *ex, vInst, aInst); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("Leitung %q: Quelle verbinden: %w", l.Name, err)
			}
			continue
		}
		rt.mu.Lock()
		if rt.linked == nil {
			rt.linked = map[string]string{}
		}
		rt.linked[key] = sig
		rt.mu.Unlock()
	}
	return firstErr
}

// ReconcileLoop gleicht alle laufenden Events regelmäßig ab (läuft nur auf dem Raft-Leader, siehe Module.Start).
func (rt *Runtime) ReconcileLoop(ctx context.Context, s *Service, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	slots := make(chan struct{}, reconcileParallel)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-rt.kicked():
		}
		rt.sweepOrphans(ctx, s)
		rt.purgeAlarms(ctx, s)
		rt.sweepStation(ctx)
		rt.retryIntercom(ctx, s)
		for _, st := range []string{StateTesting, StateLive} {
			evs, err := s.St.ListEvents(ctx, st)
			if err != nil {
				slog.Warn("mcr: Abgleich: Events nicht lesbar", "error", err)
				continue
			}
			for _, e := range evs {
				rt.reconcileAsync(ctx, s, e.ID, slots)
			}
		}
	}
}

const (
	reconcileParallel = 4                // so viele Events gleichen gleichzeitig ab
	reconcileTimeout  = 2 * time.Minute  // ein hängender Lauf endet; das Entfernen einer Überwachung kann 90 s dauern
	reconcileSlow     = 15 * time.Second // ab hier wird die Dauer gemeldet
)

// reconcileAsync gleicht ein Event nebenläufig ab: ein klemmendes Event hält die anderen nicht auf. Läuft für dasselbe Event schon
// ein Abgleich, wird es ausgelassen.
func (rt *Runtime) reconcileAsync(ctx context.Context, s *Service, id string, slots chan struct{}) {
	rt.mu.Lock()
	if rt.inFlight[id] {
		rt.mu.Unlock()
		return
	}
	if rt.inFlight == nil {
		rt.inFlight = map[string]bool{}
	}
	rt.inFlight[id] = true
	rt.mu.Unlock()
	go func() {
		defer func() {
			rt.mu.Lock()
			delete(rt.inFlight, id)
			rt.mu.Unlock()
		}()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			return
		}
		run, cancel := context.WithTimeout(ctx, reconcileTimeout)
		defer cancel()
		start := time.Now()
		rt.reconcileOne(run, s, id)
		if d := time.Since(start); d > reconcileSlow {
			slog.Warn("mcr: Abgleich dauert lange", "event", id, "seconds", int(d.Seconds()))
		}
	}()
}

// markDirty: die Definition des Workflows ist beim nächsten Abgleich nachzuziehen.
func (rt *Runtime) markDirty(id string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.dirty == nil {
		rt.dirty = map[string]bool{}
	}
	rt.dirty[id] = true
}

// reconcileOne gleicht ein Event unter seiner Sperre ab. Läuft gerade ein Zustandswechsel oder ein Speichern, wird es in
// diesem Takt ausgelassen; der Stand wird erst unter der Sperre gelesen.
func (rt *Runtime) reconcileOne(ctx context.Context, s *Service, id string) {
	unlock, ok := s.tryLockEvent(id)
	if !ok {
		return
	}
	defer unlock()
	e, err := s.St.GetEvent(ctx, id)
	if err != nil {
		return
	}
	rt.mu.Lock()
	dirty := rt.dirty[id]
	rt.mu.Unlock()
	if dirty {
		if err := rt.Refresh(ctx, s, e); err != nil {
			slog.Warn("mcr: Änderung noch nicht angewendet", "event", id, "error", err)
		} else {
			rt.mu.Lock()
			delete(rt.dirty, id)
			rt.mu.Unlock()
		}
	}
	if _, err := rt.Reconcile(ctx, s, e); err != nil {
		slog.Warn("mcr: Abgleich", "event", id, "error", err)
	}
	rt.watchSenders(ctx, s, e)
}

// ---- Zustand je Leitung (ein Aufruf statt vieler Einzelabfragen) ----

// LineStatus ist der Zustand einer Leitung, gelesen aus den Node-Parametern.
type LineStatus struct {
	LineID   string         `json:"lineId"`
	Name     string         `json:"name"`
	Input    map[string]any `json:"input,omitempty"`
	Normaliz map[string]any `json:"normalizer,omitempty"`
	Error    string         `json:"error,omitempty"`
	// Sender: Zustand des sendenden Nodes (nur Sendewege).
	Sender *SenderState `json:"sender,omitempty"`
}

var inputParams = []string{"contrib.state", "contrib.inputFormat", "contrib.bitrateKbps", "contrib.rttMs", "contrib.lossPermille", "contrib.audioChannels", "contrib.lastError", "ingest.labelSource", "ingest.labelClock", "state", "lastError"}
var normParams = []string{"normalize.state", "normalize.videoState", "normalize.audioState", "normalize.inputFormat", "normalize.stages", "normalize.warnings", "normalize.lastError",
	"avsync.mode", "avsync.manualMs", "avsync.heldMs", "avsync.measuredMs", "avsync.confidence", "avsync.method", "avsync.appliedMs", "avsync.videoDelayFrames", "avsync.running"}

// delayParams: was Status vom getrennten A/V-Delay-Node liest.
var delayParams = []string{ParamDelayVideoFrames, ParamDelayAudioMs, "delay.offsetMs"}

func (rt *Runtime) readParams(ctx context.Context, instanceID string, names []string) (map[string]any, error) {
	return rt.params.get(instanceID+"|"+strings.Join(names, ","), func() (map[string]any, error) { return rt.fetchParams(ctx, instanceID, names) })
}

func (rt *Runtime) fetchParams(ctx context.Context, instanceID string, names []string) (map[string]any, error) {
	base, ok := rt.Nodes.BaseURL(instanceID)
	if !ok {
		return nil, fmt.Errorf("Node der Instanz %s nicht erreichbar", instanceID)
	}
	out := map[string]any{}
	for _, n := range names {
		b, code, err := rt.Nodes.Do(ctx, http.MethodGet, base+"/params/"+n, nil)
		if err != nil || code != 200 {
			continue // Parameter gibt es an diesem Node-Typ nicht
		}
		var v struct {
			Value any `json:"value"`
		}
		if json.Unmarshal(b, &v) == nil {
			out[n] = v.Value
		}
	}
	return out, nil
}

// Status liest den Zustand aller Leitungen eines laufenden Events.
func (rt *Runtime) Status(ctx context.Context, s *Service, e Event) (map[string]any, error) {
	res := map[string]any{"eventId": e.ID, "state": e.State, "workflowId": e.WorkflowID}
	if e.WorkflowID == "" {
		res["lines"] = []LineStatus{}
		return res, nil
	}
	wf, err := rt.Wf.Get(e.WorkflowID)
	if err != nil {
		return res, err
	}
	res["workflowStatus"] = wf.Status
	if wf.Error != "" {
		res["workflowError"] = wf.Error
	}
	if e.State == StateLive || e.State == StateTesting {
		res["recording"] = rt.RecordingStatus(ctx, s, e)
	}
	_, roles, err := rt.definitionFor(s, e)
	if err != nil {
		return res, err
	}
	lines := []LineStatus{}
	for _, l := range e.Lines {
		ls := LineStatus{LineID: l.ID, Name: l.Name}
		lr := roles[l.ID]
		if rr, ok := wf.Runtime[lr.Input]; ok && lr.Input != "" && rr.InstanceID != "" {
			if m, err := rt.readParams(ctx, rr.InstanceID, inputParams); err == nil {
				ls.Input = m
			}
		}
		if rr, ok := wf.Runtime[lr.Normalizer]; ok && rr.InstanceID != "" {
			m, err := rt.readParams(ctx, rr.InstanceID, normParams)
			if err != nil {
				ls.Error = err.Error()
			}
			ls.Normaliz = m
		}
		// Getrennter A/V-Delay (Slot „avdelay“): der wirksame Ausgleich steht an diesem Node, nicht am Normalizer.
		for _, sr := range lr.Post {
			if sr.Stage.ID != "avdelay" {
				continue
			}
			rr, ok := wf.Runtime[sr.Role]
			if !ok || rr.InstanceID == "" {
				continue
			}
			if d, err := rt.readParams(ctx, rr.InstanceID, delayParams); err == nil && len(d) > 0 {
				if ls.Normaliz == nil {
					ls.Normaliz = map[string]any{}
				}
				ls.Normaliz["avsync.external"] = true
				if v, ok := d["delay.offsetMs"]; ok {
					ls.Normaliz["avsync.appliedMs"] = v
				}
				if v, ok := d[ParamDelayVideoFrames]; ok {
					ls.Normaliz["avsync.videoDelayFrames"] = v
				}
				if v, ok := d[ParamDelayAudioMs]; ok {
					ls.Normaliz["delay.audioMs"] = v
				}
			}
		}
		if h, err := ParseHandover(l.Handover); err == nil && h.Sender != "" && rt.Sender != nil && e.Direction == DirDistribution {
			st := rt.senderState(ctx, h.Sender)
			ls.Sender = &st
		}
		lines = append(lines, ls)
	}
	res["lines"] = lines
	if rt.Monitor != nil {
		res["monitoring"] = rt.MonitoringStatus(e.ID)
	}
	if rt.Recorder != nil {
		res["recording"] = rt.RecordingStatus(ctx, s, e)
	}
	return res, nil
}

// NormalizerInstance liefert die Instanz-ID des Normalizers einer Leitung (leer = läuft nicht).
func (rt *Runtime) NormalizerInstance(s *Service, e Event, lineID string) (string, error) {
	if e.WorkflowID == "" {
		return "", ErrState
	}
	wf, err := rt.Wf.Get(e.WorkflowID)
	if err != nil {
		return "", err
	}
	_, roles, err := rt.definitionFor(s, e)
	if err != nil {
		return "", err
	}
	lr, ok := roles[lineID]
	if !ok {
		return "", ErrNotFound
	}
	rr, ok := wf.Runtime[lr.Normalizer]
	if !ok || rr.InstanceID == "" || wf.Status != workflows.StatusStarted {
		return "", ErrState
	}
	return rr.InstanceID, nil
}

// LineOutputs liefert die Instanzen am Ende der Kette einer Leitung (Bild, Ton); leer = läuft nicht.
func (rt *Runtime) LineOutputs(s *Service, e Event, lineID string) (video, audio string, err error) {
	if e.WorkflowID == "" {
		return "", "", ErrState
	}
	wf, err := rt.Wf.Get(e.WorkflowID)
	if err != nil {
		return "", "", err
	}
	_, roles, err := rt.definitionFor(s, e)
	if err != nil {
		return "", "", err
	}
	lr, ok := roles[lineID]
	if !ok {
		return "", "", ErrNotFound
	}
	return instanceOf(wf, lr.VideoOut()), instanceOf(wf, lr.AudioOut()), nil
}

// CallNormalizer ruft eine Methode am Normalizer einer Leitung auf.
func (rt *Runtime) CallNormalizer(ctx context.Context, instanceID, method string, args map[string]any) error {
	base, ok := rt.Nodes.BaseURL(instanceID)
	if !ok {
		return fmt.Errorf("Node der Instanz %s nicht erreichbar", instanceID)
	}
	if args == nil {
		args = map[string]any{}
	}
	b, code, err := rt.Nodes.Do(ctx, http.MethodPost, base+"/methods/"+method, args)
	if err != nil {
		return err
	}
	if code >= 300 {
		return fmt.Errorf("%s: HTTP %d %s", method, code, bytes.TrimSpace(b))
	}
	return nil
}

// ReadParam liest einen Parameter einer Instanz.
func (rt *Runtime) ReadParam(ctx context.Context, instanceID, name string) (any, error) {
	m, err := rt.readParams(ctx, instanceID, []string{name})
	if err != nil {
		return nil, err
	}
	return m[name], nil
}

// CallMethod ruft eine Methode an einer Rolleninstanz auf (z. B. `aux.1.setN1` am Audiomischer).
func (rt *Runtime) CallMethod(ctx context.Context, instanceID, method string, args map[string]any) error {
	return rt.CallNormalizer(ctx, instanceID, method, args)
}

// instanceOf liefert die Instanz einer Rolle im laufenden Workflow ("" = läuft nicht).
// listWorkflows liefert alle Workflows zum NUR LESEN, aus dem gemeinsamen Cache, wenn der Dienst einen hat.
func (rt *Runtime) listWorkflows() ([]workflows.Workflow, error) {
	if shared, ok := rt.Wf.(interface {
		ListShared() ([]workflows.Workflow, error)
	}); ok {
		return shared.ListShared()
	}
	return rt.Wf.List()
}

func instanceOf(wf workflows.Workflow, role string) string {
	if wf.Status != workflows.StatusStarted {
		return ""
	}
	return wf.Runtime[role].InstanceID
}

// reconcileIntercom legt die Rückwege an und schreibt die Warnungen ans Event.
func (rt *Runtime) reconcileIntercom(ctx context.Context, s *Service, e Event, wf workflows.Workflow, roles map[string]LineRoles) {
	if rt.Intercom == nil || rt.Intercom.Svc == nil || rt.Intercom.Fabric == nil {
		return
	}
	warns := rt.Intercom.Ensure(ctx, rt, s, e, func(role string) string { return instanceOf(wf, role) }, roles)
	warns = append(warns, rt.linkWarnings(e.ID)...)
	if err := s.St.SetWarnings(ctx, e.ID, warns); err != nil {
		slog.Warn("mcr: Warnungen nicht gespeichert", "event", e.ID, "error", err)
	}
}

// reconcileStages sendet die Parameter der Verarbeitungsstufen (Quelle der Wahrheit = Datenbank) an ihre Instanzen; je Instanz einmal.
func (rt *Runtime) reconcileStages(ctx context.Context, e Event, wf workflows.Workflow, roles map[string]LineRoles) {
	for _, l := range e.Lines {
		for _, sr := range roles[l.ID].ChainRoles() {
			inst := instanceOf(wf, sr.Role)
			if inst == "" || len(sr.Stage.Params) == 0 {
				continue
			}
			key := e.ID + "/" + sr.Role
			rt.mu.Lock()
			same := rt.applied[key] == inst
			rt.mu.Unlock()
			if same {
				continue
			}
			base, ok := rt.Nodes.BaseURL(inst)
			if !ok {
				continue
			}
			names := make([]string, 0, len(sr.Stage.Params))
			for k := range sr.Stage.Params {
				names = append(names, k)
			}
			sort.Strings(names)
			failed := false
			for _, k := range names {
				if err := rt.patch(ctx, base, k, sr.Stage.Params[k]); err != nil {
					slog.Warn("mcr: Stufe: Parameter", "event", e.ID, "role", sr.Role, "param", k, "error", err)
					failed = true
					break
				}
			}
			if failed {
				continue
			}
			rt.mu.Lock()
			if rt.applied == nil {
				rt.applied = map[string]string{}
			}
			rt.applied[key] = inst
			rt.mu.Unlock()
		}
	}
}

// topologyDiffers: unterscheiden sich Rollen (Name, Typ) oder Verbindungen zweier Definitionen?
func topologyDiffers(a, b workflows.Definition) bool {
	keys := func(d workflows.Definition) map[string]bool {
		m := map[string]bool{}
		for _, r := range d.Roles {
			m["R\x00"+r.Name+"\x00"+r.NodeType] = true
		}
		for _, c := range d.Connections {
			m["C\x00"+c.FromRole+"\x00"+c.FromSender+"\x00"+c.ToRole+"\x00"+c.ToReceiver] = true
		}
		return m
	}
	ka, kb := keys(a), keys(b)
	if len(ka) != len(kb) {
		return true
	}
	for k := range ka {
		if !kb[k] {
			return true
		}
	}
	return false
}
