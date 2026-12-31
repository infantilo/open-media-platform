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
	// Parents: übergeordnete Träger in Rangfolge (für die Anzeige „geerbt von“), z. B. Sammlungen eines Assets.
	Parents func(ctx context.Context, subjectType, id string) []string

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

// Check: die Nummer gibt es und sie ist aktiv. Fehler sonst.
func (m *Module) Check(ctx context.Context, costCenter string) error {
	if m.st == nil {
		return errNotFound // Modul abgeschaltet
	}
	var ok bool
	if err := m.st.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_cost_centers WHERE id=$1 AND active)`, costCenter).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return errNotFound
	}
	return nil
}

// Assign setzt die Nummer eines Trägers (beim Start gewählt, beim Import, nach einer Aufnahme).
func (m *Module) Assign(ctx context.Context, subjectType, id, costCenter string) error {
	if err := m.Check(ctx, costCenter); err != nil {
		return err
	}
	return m.st.Assign(ctx, subjectType, id, costCenter, nil)
}

// Inherit überträgt Zuordnung und eigene Preise auf die neue ID eines Nodes.
func (m *Module) Inherit(ctx context.Context, subjectType, oldID, newID string) error {
	if m.st == nil {
		return nil
	}
	return m.st.CopyAssignment(ctx, subjectType, oldID, newID)
}
