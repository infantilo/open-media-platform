// Schutz der automatischen Umzüge bei Host-Ausfall: „kein Lebenszeichen“ heißt nicht immer „Host ausgefallen“. Hängt der
// Orchestrator selbst nicht am Bus, fehlt die Telemetrie ALLER Hosts — ohne diese Prüfungen zögen sämtliche Rollen auf den
// Orchestrator-Rechner um, obwohl sie auf ihren Hosts fehlerfrei weiterlaufen.
package workflows

import (
	"log/slog"
	"os"
	"strings"
	"time"
)

// busSettleAfter: so lange muss die Bus-Verbindung wieder stehen, bevor Telemetrie-Lücken als Ausfall zählen (die Agents
// melden alle 5 s).
const busSettleAfter = 20 * time.Second

// Schwellen für das Ausweichen auf den Orchestrator-Rechner, gleich den Standardschwellen des Placements.
const localFallbackMaxPercent = 85.0

// SetBusCheck verdrahtet die Prüfung, ob der Orchestrator selbst mit dem Nachrichtenbus verbunden ist (nil = immer).
func (s *Service) SetBusCheck(connected func() bool) { s.busConnected = connected }

// SetLocalLoad verdrahtet die Lastmessung des Orchestrator-Rechners (ok=false: noch kein Messwert).
func (s *Service) SetLocalLoad(load func() (cpuPercent, memPercent float64, ok bool)) {
	s.localLoad = load
}

// busReady meldet, ob die Bus-Verbindung lange genug steht, um aus fehlender Telemetrie auf einen Host-Ausfall zu schließen.
func (s *Service) busReady() bool {
	if s.busConnected == nil {
		return true
	}
	s.busMu.Lock()
	defer s.busMu.Unlock()
	if !s.busConnected() {
		s.busDownSeen, s.busUpSince = true, time.Time{}
		return false
	}
	if !s.busDownSeen {
		return true
	}
	if s.busUpSince.IsZero() {
		s.busUpSince = time.Now()
	}
	if time.Since(s.busUpSince) < busSettleAfter {
		return false
	}
	s.busDownSeen = false
	return true
}

// massLoss: gleichzeitig die Mehrheit von mindestens zwei Hosts mit Aufgaben verloren — wahrscheinlicher ein Fehler der
// Überwachung (Netz, Bus) als mehrere echte Ausfälle; gleiche Haltung wie die Hang-Erkennung (hang.go).
func massLoss(lost, busy int) bool { return lost >= 2 && lost*2 > busy }

// autoLocalAllowed: darf eine AUTOMATISCHE Entscheidung auf den Orchestrator-Rechner ausweichen?
// OMP_PLACEMENT_LOCAL_FALLBACK = "off" nie, "on" immer, sonst nur, wenn dessen Messung Reserve zeigt (ohne Messung: ja).
func (s *Service) autoLocalAllowed() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("OMP_PLACEMENT_LOCAL_FALLBACK"))) {
	case "off":
		return false
	case "on":
		return true
	}
	if s.localLoad == nil {
		return true
	}
	cpu, mem, ok := s.localLoad()
	if !ok {
		return true
	}
	if cpu >= localFallbackMaxPercent || mem >= localFallbackMaxPercent {
		slog.Warn("workflows: orchestrator host has no headroom, not used as automatic fallback", "cpu", cpu, "mem", mem)
		return false
	}
	return true
}
