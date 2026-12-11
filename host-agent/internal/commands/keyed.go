package commands

import "sync"

// KeyedQueue führt Aufgaben je Schlüssel nacheinander in Eingangsreihenfolge aus, verschiedene Schlüssel nebeneinander.
// So hält ein langsamer Start die Kommandos anderer Instanzen nicht auf, während Stop nie den Start derselben Instanz
// überholt.
type KeyedQueue struct {
	mu      sync.Mutex
	waiting map[string][]func()
}

// Go reiht fn unter key ein und kehrt sofort zurück.
func (q *KeyedQueue) Go(key string, fn func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.waiting == nil {
		q.waiting = map[string][]func(){}
	}
	pending, running := q.waiting[key]
	q.waiting[key] = append(pending, fn)
	if !running {
		go q.run(key)
	}
}

func (q *KeyedQueue) run(key string) {
	for {
		q.mu.Lock()
		pending := q.waiting[key]
		if len(pending) == 0 {
			delete(q.waiting, key)
			q.mu.Unlock()
			return
		}
		fn := pending[0]
		q.waiting[key] = pending[1:]
		q.mu.Unlock()
		fn()
	}
}
