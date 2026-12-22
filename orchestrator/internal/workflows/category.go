package workflows

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const maxCategories = 100

// CategoryChange: Änderung an der Kategorienliste und an Zuordnungen, in einem Schritt gespeichert.
type CategoryChange struct {
	// Categories: neue vollständige Liste in Anzeigereihenfolge; nil = unverändert.
	Categories []string `json:"categories,omitempty"`
	// Renames: alt → neu ("" = gelöscht); wirkt auf alle Workflows in Scope mit der alten Kategorie.
	Renames map[string]string `json:"renames,omitempty"`
	// Assignments: Workflow-ID → Kategorie ("" = keine).
	Assignments map[string]string `json:"assignments,omitempty"`
}

func cleanCategory(name string) (string, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxFolderName || strings.ContainsAny(name, "\n\r\t") {
		return "", fmt.Errorf("%w: Kategorie höchstens %d Zeichen, ohne Zeilenumbruch", ErrValidation, maxFolderName)
	}
	return name, nil
}

// Categories liefert die gepflegte Kategorienliste.
func (s *Service) Categories() ([]string, error) {
	return s.store.Categories()
}

// ChangeCategories speichert Liste, Umbenennungen und Zuordnungen. `scope` sind die Workflows, die der Aufrufer ändern darf.
// Erlaubt in jedem Zustand: die Kategorie ordnet nur die Darstellung.
func (s *Service) ChangeCategories(ch CategoryChange, scope []string) error {
	var list []string
	if ch.Categories != nil {
		list = []string{}
		seen := map[string]bool{}
		for _, c := range ch.Categories {
			c, err := cleanCategory(c)
			if err != nil {
				return err
			}
			if c == "" || seen[c] {
				return fmt.Errorf("%w: leere oder doppelte Kategorie %q", ErrValidation, c)
			}
			seen[c] = true
			list = append(list, c)
		}
		if len(list) > maxCategories {
			return fmt.Errorf("%w: höchstens %d Kategorien", ErrValidation, maxCategories)
		}
	}
	perWorkflow := map[string]string{}
	if len(ch.Renames) > 0 {
		inScope := map[string]bool{}
		for _, id := range scope {
			inScope[id] = true
		}
		all, err := s.store.List()
		if err != nil {
			return err
		}
		for _, wf := range all {
			neu, ok := ch.Renames[wf.Definition.Category]
			if !ok || wf.Definition.Category == "" || !inScope[wf.ID] {
				continue
			}
			if neu, err = cleanCategory(neu); err != nil {
				return err
			}
			perWorkflow[wf.ID] = neu
		}
	}
	for id, c := range ch.Assignments {
		c, err := cleanCategory(c)
		if err != nil {
			return err
		}
		perWorkflow[id] = c
	}
	if err := s.store.SaveCategories(list, perWorkflow); err != nil {
		return err
	}
	for id := range perWorkflow {
		if wf, err := s.store.Get(id); err == nil {
			s.publish(wf)
		}
	}
	return nil
}
