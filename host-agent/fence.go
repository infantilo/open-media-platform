package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultFenceAfter = 30 * time.Second
	// fenceWitnessGrace: so lange nach der letzten Meldung „Bus selbst ausgefallen“ wird noch gewartet, damit der Agent
	// sich neu verbinden kann. Muss unter der Beruhigungszeit des Orchestrators nach Wiederkehr des Busses (20 s) liegen.
	fenceWitnessGrace = 10 * time.Second
)

// fencer entscheidet, wann sich der Host abgrenzt (seine Instanzen beendet).
type fencer struct {
	after     time.Duration // 0 = aus
	busDown   func() bool   // meldet der erreichbare Orchestrator, dass sein eigener Bus weg ist?
	lostSince time.Time
	witnessed time.Time // letzte Meldung „Bus selbst ausgefallen“
}

func (f *fencer) check(now time.Time, connected bool) bool {
	if f.after <= 0 {
		return false
	}
	if connected {
		f.lostSince, f.witnessed = time.Time{}, time.Time{}
		return false
	}
	if f.lostSince.IsZero() {
		f.lostSince = now
	}
	// Schon kurz vor Ablauf fragen, damit die Antwort beim Ablauf vorliegt.
	if now.Sub(f.lostSince) < f.after-fenceWitnessGrace {
		return false
	}
	if f.busDown != nil && f.busDown() {
		// Der Bus selbst ist ausgefallen: dann verlegt der Orchestrator nichts, eine Doppelsendung droht nicht.
		f.witnessed = now
		return false
	}
	return now.Sub(f.lostSince) >= f.after && (f.witnessed.IsZero() || now.Sub(f.witnessed) >= fenceWitnessGrace)
}

// orchestratorReportsBusDown fragt /healthz des Orchestrators. Nur ein ausdrückliches "bus":"down" zählt — ist der
// Orchestrator nicht erreichbar, kann dieser Host abgeschnitten sein und grenzt sich ab.
func orchestratorReportsBusDown(orchestratorURL string) func() bool {
	client := &http.Client{Timeout: 2 * time.Second}
	url := strings.TrimRight(orchestratorURL, "/") + "/healthz"
	return func() bool {
		resp, err := client.Get(url)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		var body struct {
			Bus string `json:"bus"`
		}
		return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body) == nil && body.Bus == "down"
	}
}
