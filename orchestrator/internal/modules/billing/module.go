// Package billing ist die Abrechnung: Kostenstellen/Produktionsnummern, Zuordnung zu Events, Workflows, Prozessen und
// einzeln gestarteten Nodes, ein minütlich geschriebenes Verbrauchsbuch (Laufzeit, CPU-Zeit, Energie) und Allgemeinkosten.
//
// Die Zuordnung wird beim Erfassen ins Verbrauchsbuch geschrieben; eine spätere Umstellung ändert Vergangenes nur, wenn
// sie ausdrücklich ab einem Datum verlangt wird. Beträge entstehen erst in der Auswertung aus den Tarifen.
package billing

import (
	"context"
	"log/slog"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

// Module ist das Abrechnungs-Modul. Source setzt der Kern vor dem Start.
type Module struct {
	Source Source

	st       *Store
	settings module.NodeSettings
	audit    module.DomainAudit
	now      func() time.Time
}

// New legt das Modul an.
func New() *Module { return &Module{now: time.Now} }

// Name implementiert module.Module.
func (*Module) Name() string { return "billing" }

// UI implementiert module.UIProvider.
func (*Module) UI() []module.UITab {
	group := map[string]string{"de": "Abrechnung", "en": "Billing"}
	tab := func(id, de, en, element string) module.UITab {
		return module.UITab{ID: id, Placement: "admin:billing", Group: group, Label: map[string]string{"de": de, "en": en}, Element: element, Bundle: "/dist/modules/billing.js"}
	}
	return []module.UITab{
		tab("report", "Auswertung", "Report", "omp-billing-report"),
		tab("assign", "Zuordnung", "Assignment", "omp-billing-assign"),
		tab("master", "Kostenstellen & Tarife", "Cost centres & rates", "omp-billing-master"),
	}
}

// Mount implementiert module.Module.
func (m *Module) Mount(r module.Routes, d module.Deps) error {
	m.st = &Store{db: d.DB}
	m.settings, m.audit = d.Settings, d.Audit
	m.mount(r)
	return nil
}

// sampleEvery: Takt der Erfassung; maxGap: längere Lücken (Neustart, Führungswechsel) werden nicht nachberechnet.
const (
	sampleEvery = time.Minute
	maxGap      = 2 * time.Minute
)

// Start erfasst den Verbrauch, solange dieser Orchestrator führt.
func (m *Module) Start(ctx context.Context, _ module.Deps) error {
	if m.Source == nil {
		return nil
	}
	t := time.NewTicker(sampleEvery)
	defer t.Stop()
	last := m.now()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		now := m.now()
		dt := min(now.Sub(last), maxGap)
		last = now
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		if err := m.Record(c, now, dt); err != nil {
			slog.Warn("billing: Verbrauch nicht erfasst", "error", err)
		}
		cancel()
	}
}
