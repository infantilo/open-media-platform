// Package series hält Messreihen im Speicher: 10-s-Werte für 2 Stunden, Minutenwerte (Mittel, Min, Max) für 24 Stunden.
// Lücken bleiben Lücken — nie interpolieren. Ein Neustart leert die Reihen.
package series

import (
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	Step = 10 * time.Second
	// FineFor: so weit zurück gibt es die 10-s-Werte.
	FineFor = 2 * time.Hour
	// Keep: so weit zurück gibt es Minutenwerte.
	Keep      = 24 * time.Hour
	maxSeries = 3000
)

type ID struct {
	Subject string `json:"subject"`
	Metric  string `json:"metric"`
}

// Info beschreibt eine Reihe.
type Info struct {
	ID
	Label string `json:"label"`
	Unit  string `json:"unit"`
}

type point struct {
	t             int64 // Unix-Sekunden
	avg, min, max float32
	n             uint16
}

type ring struct {
	label, unit  string
	fine, minute []point
}

type Store struct {
	mu  sync.RWMutex
	all map[ID]*ring
}

func NewStore() *Store { return &Store{all: map[ID]*ring{}} }

// Add speichert einen Wert.
func (s *Store) Add(subject, metric, label, unit string, v float64, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := ID{subject, metric}
	r := s.all[id]
	if r == nil {
		if len(s.all) >= maxSeries {
			return
		}
		r = &ring{unit: unit}
		s.all[id] = r
	}
	r.label = label
	f := float32(v)
	r.fine = trim(append(r.fine, point{at.Unix(), f, f, f, 1}), at.Add(-FineFor))
	m := at.Truncate(time.Minute).Unix()
	if n := len(r.minute); n > 0 && r.minute[n-1].t == m {
		p := &r.minute[n-1]
		p.n++
		p.avg += (f - p.avg) / float32(p.n)
		p.min, p.max = min(p.min, f), max(p.max, f)
	} else {
		r.minute = trim(append(r.minute, point{m, f, f, f, 1}), at.Add(-Keep))
	}
}

func trim(p []point, before time.Time) []point {
	i := 0
	for i < len(p) && p[i].t < before.Unix() {
		i++
	}
	return p[i:]
}

// Prune entfernt Reihen, die seit Keep nichts mehr bekamen.
func (s *Store) Prune(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, r := range s.all {
		if n := len(r.minute); n == 0 || r.minute[n-1].t < now.Add(-Keep).Unix() {
			delete(s.all, id)
		}
	}
}

// List liefert alle Reihen, stabil sortiert; subjects (leer = alle) filtert nach Anfang des Gegenstands.
func (s *Store) List(subjects ...string) []Info {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []Info{}
	for id, r := range s.all {
		if len(subjects) == 0 || slices.ContainsFunc(subjects, func(p string) bool { return strings.HasPrefix(id.Subject, p) }) {
			out = append(out, Info{id, r.label, r.unit})
		}
	}
	slices.SortFunc(out, func(a, b Info) int { return strings.Compare(a.Subject+"|"+a.Metric, b.Subject+"|"+b.Metric) })
	return out
}

// Data ist eine ausgelesene Reihe.
type Data struct {
	Info
	// Step in Sekunden.
	Step int `json:"step"`
	// Points: [Unix-Sekunden, Mittel, Min, Max].
	Points [][4]float64 `json:"points"`
	// Gaps: [von, bis] ohne Messwert.
	Gaps [][2]int64 `json:"gaps"`
}

// Query liefert die Reihe zwischen from und to: fein, solange der Zeitraum in den letzten 2 Stunden liegt, sonst je Minute.
func (s *Store) Query(id ID, from, to, now time.Time) (Data, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r := s.all[id]
	if r == nil {
		return Data{}, false
	}
	src, step := r.fine, Step
	if from.Before(now.Add(-FineFor)) {
		src, step = r.minute, time.Minute
	}
	d := Data{Info: Info{id, r.label, r.unit}, Step: int(step / time.Second), Points: [][4]float64{}, Gaps: [][2]int64{}}
	limit := int64(step/time.Second) * 5 / 2
	var last int64
	for _, p := range src {
		if p.t < from.Unix() || p.t > to.Unix() {
			continue
		}
		if last != 0 && p.t-last > limit {
			d.Gaps = append(d.Gaps, [2]int64{last, p.t})
		}
		last = p.t
		round := func(v float32) float64 { return float64(int64(float64(v)*100+0.5)) / 100 }
		d.Points = append(d.Points, [4]float64{float64(p.t), round(p.avg), round(p.min), round(p.max)})
	}
	return d, true
}
