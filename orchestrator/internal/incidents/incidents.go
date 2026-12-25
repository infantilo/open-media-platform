// Package incidents fasst Störungen zu Fällen zusammen: ein Fall je Ursache (Regel + Stelle aus `why`), alles, was davon
// betroffen ist, hängt darunter. Öffnen erst, wenn die Störung 15 s anhält; schließen 2 Minuten nach ihrem Ende; kommt sie
// binnen 10 Minuten wieder, ist es derselbe Fall.
package incidents

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/why"
)

const (
	Open       = "open"
	Recovering = "recovering"
	HandedOver = "handed-over"
	Closed     = "closed"

	closedByAuto = "auto"

	openAfter    = 15 * time.Second
	closeAfter   = 2 * time.Minute
	reopenWithin = 10 * time.Minute
	// saveEvery: so oft wird ein unveränderter Fall fortgeschrieben.
	saveEvery = 30 * time.Second
	// TickEvery ist der Abstand der Prüfungen.
	TickEvery = 5 * time.Second
)

// Keine Störung im Sinne eines Falls (sonst wäre jede unbenutzte Kachel einer).
var ignored = map[string]bool{"healthy": true, "idle-no-reader": true, "not-connected": true, "unmeasured": true, "node-gone": true}

type Incident struct {
	ID          int64     `json:"id"`
	Rule        string    `json:"rule"`
	Root        string    `json:"root"`
	RootLabel   string    `json:"rootLabel"`
	Severity    string    `json:"severity"`
	State       string    `json:"state"`
	OpenedAt    time.Time `json:"openedAt"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
	ClosedAt    time.Time `json:"closedAt,omitzero"`
	ClosedBy    string    `json:"closedBy,omitempty"`
	Occurrences int       `json:"occurrences"`
	// Affected: weitere betroffene Stellen (Beschriftungen).
	Affected []string `json:"affected"`
	// Result: die Antwort je Sprache.
	Result map[string]why.Result `json:"result"`
}

// Finding ist eine gerade bestehende Störung.
type Finding struct {
	Rule, Root, RootLabel, Severity string
	Affected                        []string
	Result                          map[string]why.Result
}

// Collect fragt für jeden Node „Warum?“ und fasst gleiche Ursachen zusammen.
func Collect(f why.Facts) []Finding {
	labels := map[string]string{}
	for _, n := range f.Nodes {
		labels[n.ID] = n.Label
	}
	byKey := map[string]*Finding{}
	var order []string
	for _, n := range f.Nodes {
		r := why.Explain(f, n.ID, "de")
		if r.Severity == "ok" || ignored[r.Rule] {
			continue
		}
		key := r.Rule + "|" + r.Root
		x := byKey[key]
		if x == nil {
			x = &Finding{Rule: r.Rule, Root: r.Root, RootLabel: labels[r.Root], Severity: r.Severity, Affected: []string{},
				Result: map[string]why.Result{"de": why.Explain(f, n.ID, "de"), "en": why.Explain(f, n.ID, "en")}}
			byKey[key], order = x, append(order, key)
		}
		if n.ID != r.Root {
			x.Affected = append(x.Affected, n.Label)
		}
	}
	out := make([]Finding, 0, len(order))
	for _, k := range order {
		slices.Sort(byKey[k].Affected)
		out = append(out, *byKey[k])
	}
	return out
}

// Tracker merkt sich, seit wann eine noch nicht eröffnete Störung besteht.
type Tracker struct{ pending map[string]time.Time }

// Step liefert die Fälle, die neu anzulegen (ID 0) oder zu speichern sind. current: alle nicht geschlossenen Fälle und die
// in den letzten 10 Minuten gesehenen geschlossenen.
func (t *Tracker) Step(now time.Time, current []Incident, findings []Finding) []Incident {
	if t.pending == nil {
		t.pending = map[string]time.Time{}
	}
	// Je Ursache zählt der jüngste Fall.
	latest := map[string]Incident{}
	for _, c := range current {
		k := c.Rule + "|" + c.Root
		if p, ok := latest[k]; !ok || c.LastSeenAt.After(p.LastSeenAt) {
			latest[k] = c
		}
	}
	var save []Incident
	present := map[string]bool{}
	for _, f := range findings {
		k := f.Rule + "|" + f.Root
		present[k] = true
		c, ok := latest[k]
		if ok && c.State != Closed {
			changed := !slices.Equal(c.Affected, f.Affected) || c.State == Recovering || now.Sub(c.LastSeenAt) >= saveEvery
			if c.State == Recovering {
				c.State = Open
			}
			c.LastSeenAt, c.Affected, c.Result = now, f.Affected, f.Result
			if changed {
				save = append(save, c)
			}
			continue
		}
		// Von Hand geschlossen und nie weg gewesen: bleibt geschlossen.
		if ok && c.ClosedBy != closedByAuto && now.Sub(c.LastSeenAt) < saveEvery*2 {
			if now.Sub(c.LastSeenAt) >= saveEvery {
				c.LastSeenAt = now
				save = append(save, c)
			}
			continue
		}
		since, waiting := t.pending[k]
		if !waiting {
			t.pending[k] = now
			continue
		}
		wait := openAfter
		// Ein einmaliger Verlust gilt 15 s als laufend: erst anhaltender Verlust ist ein Fall.
		if f.Rule == "loss-in-node" {
			wait = 2 * openAfter
		}
		if now.Sub(since) < wait {
			continue
		}
		delete(t.pending, k)
		if ok && now.Sub(c.LastSeenAt) <= reopenWithin {
			c.State, c.ClosedAt, c.ClosedBy = Open, time.Time{}, ""
			c.Occurrences++
		} else {
			c = Incident{Rule: f.Rule, Root: f.Root, State: Open, OpenedAt: since, Occurrences: 1}
		}
		c.RootLabel, c.Severity, c.LastSeenAt, c.Affected, c.Result = f.RootLabel, f.Severity, now, f.Affected, f.Result
		save = append(save, c)
	}
	for k := range t.pending {
		if !present[k] {
			delete(t.pending, k)
		}
	}
	for k, c := range latest {
		if present[k] || c.State == Closed {
			continue
		}
		if now.Sub(c.LastSeenAt) >= closeAfter {
			c.State, c.ClosedAt, c.ClosedBy = Closed, now, closedByAuto
		} else if c.State == Open {
			c.State = Recovering
		} else {
			continue
		}
		save = append(save, c)
	}
	slices.SortFunc(save, func(a, b Incident) int { return int(a.ID - b.ID) })
	return save
}

// Active ist die Ablage, die der Lauf braucht.
type Active interface {
	Active(ctx context.Context, since time.Time) ([]Incident, error)
	Save(ctx context.Context, i Incident) (int64, error)
}

// Run prüft regelmäßig, bis ctx endet (nur auf dem führenden Orchestrator). onChange meldet Änderungen an die Oberflächen.
func Run(ctx context.Context, store Active, facts func(context.Context) why.Facts, onChange func([]Incident), onError func(error)) {
	var t Tracker
	tick := time.NewTicker(TickEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		current, err := store.Active(ctx, now.Add(-reopenWithin))
		if err != nil {
			onError(err)
			continue
		}
		save := t.Step(now, current, Collect(facts(ctx)))
		for n, i := range save {
			id, err := store.Save(ctx, i)
			if err != nil {
				onError(err)
				continue
			}
			save[n].ID = id
		}
		if len(save) > 0 {
			onChange(save)
		}
	}
}

// Key ist die Kurzbezeichnung eines Falls („Fall 12“).
func Key(id int64) string { return strconv.FormatInt(id, 10) }
