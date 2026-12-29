package sse

// Tap ist der Empfang für Verarbeiter im Orchestrator selbst (Alarmweg), getrennt von den Browser-Clients (Kap. 148):
// nur die gewünschten Ereignisse, mit großem Puffer. Läuft er trotzdem über, folgt wie bei Clients „lost-events“.
type tap struct {
	match   func(eventType string) bool
	dropped bool
}

// TapBuffer: Puffer eines Taps (gefilterte Ereignisse, Störungsspitze).
const TapBuffer = 16384

// Tap abonniert die Ereignisse, für die match wahr ist. cancel schließt den Kanal.
func (h *Hub) Tap(match func(eventType string) bool) (<-chan Event, func()) {
	ch := make(chan Event, TapBuffer)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.taps == nil {
		h.taps = map[chan Event]*tap{}
	}
	h.taps[ch] = &tap{match: match}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.taps[ch]; ok {
			delete(h.taps, ch)
			close(ch)
		}
	}
}

// broadcastTaps verteilt an die Taps; Aufrufer hält h.mu.
func (h *Hub) broadcastTaps(e Event) {
	for ch, t := range h.taps {
		if !t.match(e.Type) {
			continue
		}
		if t.dropped {
			select {
			case ch <- lostEventsEvent:
				t.dropped = false
			default:
				h.totalDrops++
				continue
			}
		}
		select {
		case ch <- e:
		default:
			t.dropped = true
			h.totalDrops++
		}
	}
}
