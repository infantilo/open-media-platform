package hosts

import (
	"fmt"
	"slices"
)

// Kap. 157: der Host-Agent auf dem Orchestrator-Rechner, benannt per Host-ID oder Bezeichnung.

type lister interface {
	ListHosts() ([]Host, error)
}

// LocalAgentID löst name auf. Keiner oder mehrere mit dieser Bezeichnung sind ein Fehler.
func LocalAgentID(l lister, name string) (string, error) {
	all, err := l.ListHosts()
	if err != nil {
		return "", err
	}
	var found []string
	for _, h := range all {
		if h.ID == name {
			return h.ID, nil
		}
		if h.Label == name {
			found = append(found, h.ID)
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf("hosts: local agent %q: %d registered hosts match", name, len(found))
	}
	return found[0], nil
}

// Without liefert die Hosts ohne den lokalen Agenten: er ist derselbe Rechner wie der Orchestrator und darf in der
// Platzierung nicht als zweiter zählen.
func Without(l lister, name string) lister { return without{l, name} }

type without struct {
	lister
	name string
}

func (w without) ListHosts() ([]Host, error) {
	all, err := w.lister.ListHosts()
	if err != nil {
		return nil, err
	}
	id, err := LocalAgentID(w.lister, w.name)
	if err != nil {
		return all, nil
	}
	return slices.DeleteFunc(all, func(h Host) bool { return h.ID == id }), nil
}
