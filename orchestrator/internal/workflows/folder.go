package workflows

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// maxFolderName begrenzt den Ordnernamen (passt noch auf eine Kachel und in die Brotkrumenleiste).
const maxFolderName = 60

// SetFolders ordnet Workflows Ordnern zu (ID → Ordnername, "" = kein Ordner). Ein Ordner existiert, solange ihm ein Workflow
// angehört. Erlaubt in jedem Zustand: an Definition und Lauf ändert sich nichts. Entweder werden alle Zuordnungen geschrieben
// oder keine.
func (s *Service) SetFolders(assignments map[string]string) error {
	clean := make(map[string]string, len(assignments))
	for id, name := range assignments {
		name = strings.TrimSpace(name)
		if utf8.RuneCountInString(name) > maxFolderName || strings.ContainsAny(name, "\n\r\t") {
			return fmt.Errorf("%w: Ordnername höchstens %d Zeichen, ohne Zeilenumbruch", ErrValidation, maxFolderName)
		}
		clean[id] = name
	}
	if err := s.store.SetFolders(clean); err != nil {
		return err
	}
	for id := range clean {
		if wf, err := s.store.Get(id); err == nil {
			s.publish(wf)
		}
	}
	return nil
}
