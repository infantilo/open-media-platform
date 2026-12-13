package agentaccess

import (
	"math"
	"sync"
	"time"
)

// Limiter begrenzt Rate (Token-Bucket) und Gleichzeitigkeit je Zugang.
type Limiter struct {
	mu   sync.Mutex
	now  func() time.Time
	byID map[string]*bucket
}

type bucket struct {
	tokens   float64
	at       time.Time
	inflight int
}

// NewLimiter legt den Begrenzer an.
func NewLimiter() *Limiter { return &Limiter{now: time.Now, byID: map[string]*bucket{}} }

// Acquire reserviert eine Anfrage. ok=false: Grenze erreicht, retryAfter in Sekunden. release ist nach der Anfrage aufzurufen.
func (l *Limiter) Acquire(id string, s Settings) (release func(), retryAfter int, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.byID[id]
	if b == nil {
		if len(l.byID) > 1000 {
			l.byID = map[string]*bucket{}
		}
		b = &bucket{tokens: float64(s.Burst), at: now}
		l.byID[id] = b
	}
	b.tokens = math.Min(float64(s.Burst), b.tokens+now.Sub(b.at).Seconds()*float64(s.RatePerSecond))
	b.at = now
	if b.inflight >= s.Concurrent {
		return nil, 1, false
	}
	if b.tokens < 1 {
		return nil, int(math.Ceil((1 - b.tokens) / float64(s.RatePerSecond))), false
	}
	b.tokens--
	b.inflight++
	return func() {
		l.mu.Lock()
		b.inflight--
		l.mu.Unlock()
	}, 0, true
}
