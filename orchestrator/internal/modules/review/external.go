package review

import (
	"context"
	"errors"
)

// Zugriffe anderer Module auf den Eingang (News Cut, Kapitel 116). Nur lesend bis auf Register.

// SourceMedia ist die Originaldatei eines Eingangs-Eintrags samt Zeitachse.
type SourceMedia struct {
	Item Item
	Path string
}

var errNotMounted = errors.New("review: Modul nicht aktiv")

func (m *Module) mounted() (*Service, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.svc == nil {
		return nil, errNotMounted
	}
	return m.svc, nil
}

// ExternalItems listet Eingangs-Einträge (ohne archivierte).
func (m *Module) ExternalItems(ctx context.Context, query string, limit int) ([]Item, error) {
	s, err := m.mounted()
	if err != nil {
		return nil, err
	}
	return s.St.ListItems(ctx, ListFilter{Query: query, Limit: limit})
}

// ExternalSource liefert Eintrag und lokal lesbaren Pfad der Originaldatei.
func (m *Module) ExternalSource(ctx context.Context, assetID string) (SourceMedia, error) {
	s, err := m.mounted()
	if err != nil {
		return SourceMedia{}, err
	}
	it, err := s.St.GetItem(ctx, assetID)
	if err != nil {
		return SourceMedia{}, err
	}
	p, err := s.sourcePath(it)
	return SourceMedia{Item: it, Path: p}, err
}
