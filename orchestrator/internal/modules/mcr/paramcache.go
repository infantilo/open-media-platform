package mcr

import (
	"sync"
	"time"
)

// Mehrere offene Browser sollen dieselben Node-Parameter nicht je einzeln abfragen (MCR-Durchsicht P1): gleiche Anfragen innerhalb
// von `paramTTL` teilen sich eine Abfrage.
const paramTTL = time.Second

type paramEntry struct {
	done chan struct{}
	at   time.Time
	val  map[string]any
	err  error
}

type paramCache struct {
	mu sync.Mutex
	m  map[string]*paramEntry
}

func (c *paramCache) get(key string, load func() (map[string]any, error)) (map[string]any, error) {
	c.mu.Lock()
	if e := c.m[key]; e != nil {
		select {
		case <-e.done:
			if e.err == nil && time.Since(e.at) < paramTTL {
				c.mu.Unlock()
				return e.val, nil
			}
		default: // läuft gerade: mitwarten
			c.mu.Unlock()
			<-e.done
			return e.val, e.err
		}
	}
	if c.m == nil {
		c.m = map[string]*paramEntry{}
	}
	for k, old := range c.m { // abgelaufene Einträge beendeter Instanzen entfernen
		select {
		case <-old.done:
			if time.Since(old.at) > time.Minute {
				delete(c.m, k)
			}
		default:
		}
	}
	e := &paramEntry{done: make(chan struct{})}
	c.m[key] = e
	c.mu.Unlock()
	e.val, e.err = load()
	e.at = time.Now()
	close(e.done)
	return e.val, e.err
}
