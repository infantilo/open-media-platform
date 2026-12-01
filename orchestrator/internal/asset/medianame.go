package asset

import (
	"fmt"
	"path"
	"strings"
)

// MediaNameOf: Dateiname einer URI ohne Verzeichnis und Endung.
func MediaNameOf(uri string) string {
	if i := strings.IndexAny(uri, "?#"); i >= 0 {
		uri = uri[:i]
	}
	base := path.Base(uri)
	return strings.TrimSuffix(base, path.Ext(base))
}

// FindByMediaName sucht das Asset zu einer Medienkennung eines Fremdsystems (Kapitel 112.4): zuerst über den Dateinamen
// einer Representation (ohne Endung), sonst über den Titel. Mehrdeutiges wird nicht geraten.
func (s *Store) FindByMediaName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "/\\") {
		return "", fmt.Errorf("%w: ungültige Medienkennung", ErrNotFound)
	}
	like := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(name)
	rows, err := s.db.Query(`SELECT a.id, r.uri FROM representations r
		JOIN asset_versions v ON v.id = r.asset_version_id JOIN assets a ON a.id = v.asset_id
		WHERE a.status <> $1 AND (r.uri LIKE '%/' || $2 || '.%' OR r.uri LIKE '%/' || $2)`, StatusDeleted, like)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	found := map[string]bool{}
	for rows.Next() {
		var id, uri string
		if err := rows.Scan(&id, &uri); err != nil {
			return "", err
		}
		if MediaNameOf(uri) == name || path.Base(uri) == name {
			found[id] = true
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(found) == 0 {
		titles, err := s.db.Query(`SELECT id FROM assets WHERE status <> $1 AND title = $2 LIMIT 2`, StatusDeleted, name)
		if err != nil {
			return "", err
		}
		defer titles.Close()
		for titles.Next() {
			var id string
			if err := titles.Scan(&id); err != nil {
				return "", err
			}
			found[id] = true
		}
		if err := titles.Err(); err != nil {
			return "", err
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("%w: kein Asset zur Medienkennung „%s“", ErrNotFound, name)
	case 1:
		for id := range found {
			return id, nil
		}
	}
	return "", fmt.Errorf("%w: Medienkennung „%s“ passt zu mehreren Assets", ErrNotFound, name)
}
