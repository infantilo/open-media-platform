package funcdir

import (
	"database/sql"
	"errors"
	"time"
)

// Arten von Quellen.
const (
	KindURL  = "url"  // Adresse einer index.json oder einer einzelnen Funktion
	KindDir  = "dir"  // Ordner auf dem Orchestrator-Rechner, nur aus der Umgebung
	KindFile = "file" // über den Browser geladene Datei
)

// Source ist eine Quelle des Verzeichnisses.
type Source struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Name      string     `json:"name"`
	Location  string     `json:"location,omitempty"`
	Internal  bool       `json:"internal"`
	Fixed     bool       `json:"fixed"`
	FetchedAt *time.Time `json:"fetchedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
	document  string
}

// Store hält die Quellen samt zuletzt geladenem Stand (Tabelle function_directory_sources).
type Store struct{ db *sql.DB }

// NewStore liegt auf der migrierten Datenbankverbindung.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

const sourceColumns = `id, kind, name, location, internal, fixed, document, fetched_at, last_error`

func scanSource(row interface{ Scan(...any) error }) (Source, error) {
	var s Source
	err := row.Scan(&s.ID, &s.Kind, &s.Name, &s.Location, &s.Internal, &s.Fixed, &s.document, &s.FetchedAt, &s.Error)
	return s, err
}

// List liefert alle Quellen, feste zuerst.
func (s *Store) List() ([]Source, error) {
	rows, err := s.db.Query(`SELECT ` + sourceColumns + ` FROM function_directory_sources ORDER BY fixed DESC, created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Source{}
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

// Get liefert eine Quelle.
func (s *Store) Get(id string) (Source, error) {
	src, err := scanSource(s.db.QueryRow(`SELECT `+sourceColumns+` FROM function_directory_sources WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return src, ErrUnknownSource
	}
	return src, err
}

// Put legt eine Quelle an oder ändert ihre Angaben; der geladene Stand bleibt.
func (s *Store) Put(src Source) error {
	_, err := s.db.Exec(`INSERT INTO function_directory_sources (id, kind, name, location, internal, fixed) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (id) DO UPDATE SET kind = $2, name = $3, location = $4, internal = $5, fixed = $6`,
		src.ID, src.Kind, src.Name, src.Location, src.Internal, src.Fixed)
	return err
}

// SetDocument speichert einen erfolgreich gelesenen Stand.
func (s *Store) SetDocument(id, document string) error {
	_, err := s.db.Exec(`UPDATE function_directory_sources SET document = $2, fetched_at = now(), last_error = '' WHERE id = $1`, id, document)
	return err
}

// SetError vermerkt einen Fehlschlag; der letzte gute Stand bleibt.
func (s *Store) SetError(id, msg string) error {
	_, err := s.db.Exec(`UPDATE function_directory_sources SET last_error = $2 WHERE id = $1`, id, msg)
	return err
}

// Delete entfernt eine Quelle.
func (s *Store) Delete(id string) error {
	_, err := s.db.Exec(`DELETE FROM function_directory_sources WHERE id = $1`, id)
	return err
}
