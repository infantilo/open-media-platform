package registry

import (
	"context"
	"log/slog"
	"reflect"
	"sync"
	"time"
)

// PollInterval ist der Abstand zwischen zwei Abfragen der Query-API
// (UMSETZUNG.md A5); mit Abo (subscribe.go) wird zusätzlich bei jeder Änderung sofort ausgewertet.
const PollInterval = 2 * time.Second

// ChangeFunc wird für jede erkannte Node-Inventar-Änderung aufgerufen.
// eventType ist eines von "node.added", "node.updated", "node.removed"
// (UMSETZUNG.md A6); node ist der neue Stand (bzw. der letzte bekannte
// Stand bei "node.removed").
type ChangeFunc func(eventType string, node NodeView)

// healthChecker ist die von Poller genutzte Teilmenge von
// *health.Tracker — als Interface gehalten, um einen Import-Zyklus
// registry↔health zu vermeiden und Poller-Tests ohne echten Tracker zu
// erlauben.
type healthChecker interface {
	IsStale(nodeID string, threshold time.Duration) bool
}

// Poller fragt periodisch die Query-API ab, schreibt das Ergebnis in den
// Store und meldet Änderungen gegenüber dem vorherigen Snapshot an
// OnChange (falls gesetzt).
type Poller struct {
	client   *Client
	store    *Store
	prevByID map[string]NodeView
	// pollMu serialisiert `pollOnce`-Läufe (Root-Cause-Fix 2026-09-03,
	// s. `PollNow`-Doku): `Run()`s eigener Ticker UND ein per `PollNow`
	// außer der Reihe angestoßener Lauf dürften sich sonst über
	// `prevByID` (unsynchronisierte Map, nur für EINEN gleichzeitigen
	// Aufrufer gedacht) in die Quere kommen — ein klassischer Data Race,
	// nicht nur theoretisch, da `PollNow` aus einer FREMDEN Goroutine
	// (`workflows.Service.runStop`) kommt.
	pollMu sync.Mutex

	// OnChange wird bei jedem Poll für jeden hinzugekommenen, entfernten
	// oder veränderten Node aufgerufen. Optional — nil bedeutet "kein
	// Interesse an Änderungsereignissen" (z. B. in Tests).
	OnChange ChangeFunc

	// HealthTracker und HealthStaleAfter erlauben eine schnellere
	// Offline-Erkennung als die IS-04-Registry-Expiry (12s, siehe
	// deploy/nmos/registry.json): Nodes, deren letztes NATS-Health-Event
	// (omp.health.<id>) länger als HealthStaleAfter zurückliegt, werden
	// als offline markiert, auch wenn sie im Registry-Snapshot noch
	// existieren (UMSETZUNG.md B4). Optional — HealthTracker == nil
	// deaktiviert die Prüfung (Registry-Präsenz bleibt einzige
	// Online-Quelle, wie in A5).
	HealthTracker    healthChecker
	HealthStaleAfter time.Duration
}

// NewPoller verbindet einen Client mit einem Store.
func NewPoller(client *Client, store *Store) *Poller {
	return &Poller{client: client, store: store, prevByID: map[string]NodeView{}}
}

// Run pollt bis ctx beendet wird. Ein einzelner fehlgeschlagener Poll wird
// geloggt, der Store behält den letzten guten Stand.
func (p *Poller) Run(ctx context.Context) {
	p.pollOnce(ctx)
	last := time.Now()

	// Mit Abo löst eine Änderung sofort aus; der Takt bleibt für die Offline-Erkennung (HealthStaleAfter) und kostet
	// dann keine Anfragen. Ohne Abo ist er die einzige Quelle.
	timer := time.NewTimer(p.interval())
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-p.client.Changed():
			// Änderungen kurz sammeln; bei dauerndem Wechsel höchstens ein Drittel eines Kerns.
			gap := max(changeSettle, 2*p.store.PollDuration())
			select {
			case <-ctx.Done():
				return
			case <-time.After(max(changeSettle, gap-time.Since(last))):
			}
		}
		p.pollOnce(ctx)
		last = time.Now()
		timer.Reset(p.interval())
	}
}

// changeSettle: eine Anmeldung trifft als mehrere Meldungen ein (Node, Device, Sender …).
const changeSettle = 100 * time.Millisecond

// interval: beim Abfragen wächst der Abstand mit der Dauer eines Abrufs (500 Nodes ~0,65 s → ~4 s), weil jeder Abruf
// die Registry etwa doppelt so lange beschäftigt (Messung 2026-12-10). Aus dem Abo kostet ein Lauf die Registry nichts.
func (p *Poller) interval() time.Duration {
	d := p.store.PollDuration()
	if p.client.Subscribed() {
		return max(PollInterval, 2*d)
	}
	return min(max(PollInterval, 6*d), maxPollInterval)
}

const maxPollInterval = 15 * time.Second

// PollNow stößt außerhalb des regulären `PollInterval`-Takts sofort
// einen einzelnen Poll-Zyklus an (Nutzerfund 2026-09-03, `workflows.
// Service.runStop`): ein per SIGTERM beendeter, sich selbst
// abmeldender Node ist bei der ECHTEN NMOS-Registry oft sofort weg,
// der interne `Store`-Snapshot hier bleibt aber bis zu `PollInterval`
// (2s) stehen — genug Zeit, dass ein Workflow-Stop, der seine eigenen
// Runtime-Bindungen (s. `workflows.Service.runStop`) schneller als das
// aufräumt, den bereits ungebundenen, aber im Graphen noch nicht
// verschwundenen Node kurz einzeln im Flow-Editor aufblitzen lässt.
func (p *Poller) PollNow(ctx context.Context) {
	if p.client.Subscribed() {
		select { // die Abmeldung kommt als Meldung; ihr kurz Zeit geben
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
		}
	}
	p.pollOnce(ctx)
}

func (p *Poller) pollOnce(ctx context.Context) {
	p.pollMu.Lock()
	defer p.pollMu.Unlock()

	start := time.Now()
	nodes, err := p.client.FetchSnapshot(ctx)
	p.store.SetPollDuration(time.Since(start))
	if err != nil {
		slog.Warn("registry poll failed", "error", err)
		return
	}
	p.applyHealthStaleness(nodes)
	if p.OnChange != nil {
		p.notifyChanges(nodes)
	}
	p.store.Set(nodes)
}

// applyHealthStaleness markiert Nodes als offline, deren letztes
// NATS-Health-Event länger als HealthStaleAfter zurückliegt.
func (p *Poller) applyHealthStaleness(nodes []NodeView) {
	if p.HealthTracker == nil || p.HealthStaleAfter <= 0 {
		return
	}
	for i := range nodes {
		if nodes[i].Online && p.HealthTracker.IsStale(nodes[i].ID, p.HealthStaleAfter) {
			nodes[i].Online = false
		}
	}
}

// notifyChanges vergleicht nodes mit dem zuletzt gesehenen Stand und ruft
// OnChange für jede Änderung auf.
func (p *Poller) notifyChanges(nodes []NodeView) {
	newByID := make(map[string]NodeView, len(nodes))
	for _, n := range nodes {
		newByID[n.ID] = n
	}

	for id, n := range newByID {
		old, existed := p.prevByID[id]
		switch {
		case !existed:
			p.OnChange("node.added", n)
		case !reflect.DeepEqual(old, n):
			p.OnChange("node.updated", n)
		}
	}
	for id, old := range p.prevByID {
		if _, stillPresent := newByID[id]; !stillPresent {
			p.OnChange("node.removed", old)
		}
	}

	p.prevByID = newByID
}
