package ingest

import (
	"log/slog"
	"sync"
	"time"
)

// bookingTTL: so alt dürfen die Buchungen für den Sendeschutz sein.
const bookingTTL = 10 * time.Second

// bookingCache: BusyOn wird je Host und wartendem Job unter der Sperre der Job-Verteilung gefragt. Nur der erste Abruf
// liest dort aus der Datenbank; danach wird im Hintergrund erneuert und solange der alte Stand geliefert.
type bookingCache struct {
	mu         sync.Mutex
	at         time.Time
	list       []Booked
	refreshing bool
}

func (c *bookingCache) get(load func() ([]Booked, error)) []Booked {
	c.mu.Lock()
	if time.Since(c.at) < bookingTTL || c.refreshing {
		defer c.mu.Unlock()
		return c.list
	}
	first := c.at.IsZero()
	c.refreshing = true
	c.mu.Unlock()
	refresh := func() {
		list, err := load()
		c.mu.Lock()
		defer c.mu.Unlock()
		c.refreshing = false
		if err != nil {
			slog.Warn("ingest: could not read bookings", "error", err)
			return
		}
		c.list, c.at = list, time.Now()
	}
	if first {
		refresh()
	} else {
		go refresh()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.list
}
