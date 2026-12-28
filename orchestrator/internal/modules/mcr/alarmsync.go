package mcr

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

// Die Flanken vom Bus allein reichen nicht: geht eine Meldung verloren (voller Puffer, Neustart, Netz), stimmte die Alarmliste dauerhaft
// nicht. Deshalb gleicht jeder Takt die offenen Alarme mit dem Zustand ab, den das Messgerät selbst meldet (`qc.status`).

// alarmGrace: so lange muss eine Prüfung laut Messgerät ruhen, bevor ein offener Alarm ohne Entwarnung beendet wird. Ein neu
// gestartetes Messgerät meldet erst nach seiner Haltezeit wieder „aktiv“.
const alarmGrace = 15 * time.Second

// scopeCheck ist ein Eintrag aus `qc.status`.
type scopeCheck struct {
	Check   string `json:"check"`
	Active  bool   `json:"active"`
	Enabled bool   `json:"enabled"`
}

func activeChecks(st []scopeCheck) []string {
	var out []string
	for _, c := range st {
		if c.Active && c.Enabled {
			out = append(out, c.Check)
		}
	}
	return out
}

// syncAlarms trägt fehlende Alarme einer Leitung nach und beendet solche, die das Messgerät nicht (mehr) kennt. Normalizer-Alarme
// bleiben unberührt (nur Meldungen eines Überwachungs-Messgeräts).
func (rt *Runtime) syncAlarms(ctx context.Context, s *Service, e Event, l Line, scopeInst string, st []scopeCheck) {
	if rt.Monitor == nil {
		return
	}
	nodeID, ok := rt.Monitor.NodeID(scopeInst)
	if !ok {
		return
	}
	all, err := s.St.EventAlarms(ctx, e.ID, true)
	if err != nil {
		slog.Warn("mcr: Alarmabgleich", "event", e.ID, "error", err)
		return
	}
	open := map[string]Alarm{}
	for _, a := range all {
		if a.LineID == l.ID {
			open[a.Kind] = a
		}
	}
	for _, c := range st {
		kind := "signal-" + c.Check
		a, isOpen := open[kind]
		switch {
		case c.Active && c.Enabled:
			if isOpen {
				rt.quietSince(a.ID, false)
				continue
			}
			in := AlarmIn{NodeID: nodeID, Kind: kind, State: "raised", Severity: rt.checkSeverity(ctx, scopeInst, c.Check), Line: l.Name,
				Message: l.Name + ": " + c.Check + " (beim Abgleich nachgetragen)"}
			if err := rt.IngestAlarm(ctx, s, in); err != nil {
				slog.Warn("mcr: Alarm nachtragen", "event", e.ID, "kind", kind, "error", err)
			}
		case isOpen && rt.fromScope(a.NodeID):
			quiet := time.Since(rt.quietSince(a.ID, true))
			if quiet < rt.alarmGrace() || quiet < rt.checkHold(ctx, scopeInst, c.Check) {
				continue
			}
			// Mit der Node-Kennung des Alarms wäre ein ersetztes Messgerät nicht mehr auffindbar, deshalb die aktuelle.
			if err := rt.IngestAlarm(ctx, s, AlarmIn{NodeID: nodeID, Kind: kind, State: "cleared"}); err != nil {
				slog.Warn("mcr: Alarm beenden", "event", e.ID, "kind", kind, "error", err)
				continue
			}
			rt.quietSince(a.ID, false)
		}
	}
}

// quietSince merkt, seit wann ein offener Alarm laut Messgerät ruht; `quiet=false` vergisst den Stand.
func (rt *Runtime) quietSince(alarmID string, quiet bool) time.Time {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !quiet {
		delete(rt.alarmQuiet, alarmID)
		return time.Time{}
	}
	if rt.alarmQuiet == nil {
		rt.alarmQuiet = map[string]time.Time{}
	}
	t, ok := rt.alarmQuiet[alarmID]
	if !ok {
		t = time.Now()
		rt.alarmQuiet[alarmID] = t
	}
	return t
}

func (rt *Runtime) alarmGrace() time.Duration {
	if rt.AlarmGrace > 0 {
		return rt.AlarmGrace
	}
	return alarmGrace
}

func (rt *Runtime) checkSeverity(ctx context.Context, scopeInst, check string) string {
	name := "qc." + check + ".severity"
	p, err := rt.readParams(ctx, scopeInst, []string{name})
	if err == nil {
		if v, ok := p[name].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return "warning"
}

// lineSeverity: höchster Schweregrad der offenen Alarme einer Leitung (leer = keiner bekannt).
func (rt *Runtime) lineSeverity(ctx context.Context, s *Service, eventID, lineID string, active int) string {
	if active == 0 {
		return ""
	}
	open, err := s.St.EventAlarms(ctx, eventID, true)
	if err != nil {
		return ""
	}
	out := ""
	for _, a := range open {
		if a.LineID == lineID && (out == "" || sevRank(a.Severity) > sevRank(out)) {
			out = a.Severity
		}
	}
	return out
}

// checkHold: Haltezeit der Prüfung zuzüglich Reserve; so lange braucht ein neu gestartetes Messgerät, bis es wieder „aktiv“ meldet.
func (rt *Runtime) checkHold(ctx context.Context, scopeInst, check string) time.Duration {
	name := "qc." + check + ".holdSeconds"
	p, err := rt.readParams(ctx, scopeInst, []string{name})
	if err == nil {
		if v, ok := p[name].(float64); ok && v > 0 {
			return time.Duration((v + 5) * float64(time.Second))
		}
	}
	return 0
}

// kicked: Signal, sofort abzugleichen (verlorene Ereignisse).
func (rt *Runtime) kicked() chan struct{} {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.kickCh == nil {
		rt.kickCh = make(chan struct{}, 1)
	}
	return rt.kickCh
}

func (rt *Runtime) kick() {
	select {
	case rt.kicked() <- struct{}{}:
	default:
	}
}
