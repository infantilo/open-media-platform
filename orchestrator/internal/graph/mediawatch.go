package graph

import (
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
)

const (
	// alarmAfter: so lange muss eine Quelle stehen, bevor ein Alarm entsteht.
	alarmAfter = 15 * time.Second
	// flapWindow/flapMax: höchstens so viele Zeitleisten-Einträge je Leitung im Fenster; danach „wechselt ständig“.
	flapWindow = 10 * time.Minute
	flapMax    = 6
)

// MediaChange ist ein Zustandswechsel einer Leitung.
type MediaChange struct {
	Edge     Edge
	Source   string // Beschriftung „Node / Ausgang“ der Quelle
	Old, New string
	Reason   string
	// Flapping: letzter Eintrag, weil die Leitung ständig wechselt.
	Flapping bool
}

// SourceAlarm: eine Quelle steht oder läuft wieder (je Sender einer, egal wie viele Leitungen daran hängen).
type SourceAlarm struct {
	SenderID, Source, State string
	Raised                  bool
}

type mediaWatch struct {
	history map[string][]time.Time // je Leitung: Zeitpunkte der letzten Einträge
	downAt  map[string]time.Time   // je Sender
	alarmed map[string]string      // je Sender: Beschriftung
}

func isDown(state string) bool { return state == flowstate.Stalled || state == flowstate.NoWriter }

// observe wertet einen Durchlauf aus. Reine Buchführung ohne Seiteneffekte nach außen.
func (w *mediaWatch) observe(now time.Time, edges []Edge, old map[string]*flowstate.Media, source func(senderID string) string) (changes []MediaChange, alarms []SourceAlarm) {
	if w.history == nil {
		w.history, w.downAt, w.alarmed = map[string][]time.Time{}, map[string]time.Time{}, map[string]string{}
	}
	down := map[string]string{}
	seen := map[string]bool{}
	for _, e := range edges {
		m := e.Media
		seen[e.ID] = true
		if m == nil {
			continue
		}
		if isDown(m.State) {
			down[e.FromSender] = m.State
		}
		prev := old[e.ID]
		// Anfang (nichts → fließt) und Messlücken sind keine Ereignisse.
		if prev == nil || prev.State == flowstate.Unmeasured || m.State == flowstate.Unmeasured || prev.State == m.State {
			continue
		}
		h := w.history[e.ID]
		for len(h) > 0 && now.Sub(h[0]) > flapWindow {
			h = h[1:]
		}
		if len(h) <= flapMax {
			changes = append(changes, MediaChange{Edge: e, Source: source(e.FromSender), Old: prev.State, New: m.State, Reason: m.Reason, Flapping: len(h) == flapMax})
			h = append(h, now)
		}
		w.history[e.ID] = h
	}
	for id := range w.history {
		if !seen[id] {
			delete(w.history, id)
		}
	}
	for sender, state := range down {
		if w.downAt[sender].IsZero() {
			w.downAt[sender] = now
		}
		if _, ok := w.alarmed[sender]; !ok && now.Sub(w.downAt[sender]) >= alarmAfter {
			label := source(sender)
			w.alarmed[sender] = label
			alarms = append(alarms, SourceAlarm{SenderID: sender, Source: label, State: state, Raised: true})
		}
	}
	for sender := range w.downAt {
		if _, ok := down[sender]; ok {
			continue
		}
		delete(w.downAt, sender)
		if label, ok := w.alarmed[sender]; ok {
			delete(w.alarmed, sender)
			alarms = append(alarms, SourceAlarm{SenderID: sender, Source: label})
		}
	}
	return changes, alarms
}
