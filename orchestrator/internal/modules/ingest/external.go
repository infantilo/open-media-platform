package ingest

import (
	"context"
	"errors"
)

// Lesezugriff anderer Module auf Aufnahmeaufträge (News Cut: Schneiden während der Aufnahme, Kapitel 116).

func (m *Module) externalStore() (*Store, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.svc == nil {
		return nil, errors.New("ingest: Modul nicht aktiv")
	}
	return m.svc.St, nil
}

// ExternalRecordings: Aufträge, deren Datei gerade geschrieben wird.
func (m *Module) ExternalRecordings(ctx context.Context) ([]Job, error) {
	st, err := m.externalStore()
	if err != nil {
		return nil, err
	}
	return st.ListJobs(ctx, JobFilter{States: []string{StRecording}, Limit: 50})
}

// ExternalJob liest einen Auftrag.
func (m *Module) ExternalJob(ctx context.Context, id string) (Job, error) {
	st, err := m.externalStore()
	if err != nil {
		return Job{}, err
	}
	return st.GetJob(ctx, id)
}
