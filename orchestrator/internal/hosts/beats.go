package hosts

import (
	"sync"
	"time"
)

// Beats merkt sich die Sekunden-Lebenszeichen der Host-Agents ("omp.host.<id>.beat"). Ältere Agents senden keine;
// für sie bleibt es bei der Erkennung über die Telemetrie.
type Beats struct {
	mu   sync.Mutex
	seen map[string]time.Time
	now  func() time.Time
}

func NewBeats() *Beats { return &Beats{seen: map[string]time.Time{}, now: time.Now} }

func (b *Beats) Touch(hostID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seen[hostID] = b.now()
}

// Age: Alter des letzten Lebenszeichens; ok=false, wenn von diesem Host noch nie eines kam.
func (b *Beats) Age(hostID string) (age time.Duration, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	at, ok := b.seen[hostID]
	if !ok {
		return 0, false
	}
	return b.now().Sub(at), true
}
