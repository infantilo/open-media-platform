package workflows

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// RoleGroup fasst Rollen eines Workflows für die Darstellung im Flow-Editor zusammen; Gruppen lassen sich verschachteln
// (Parent). Ohne Wirkung auf Start, Verbindungen und Zustand.
type RoleGroup struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Parent string   `json:"parent,omitempty"`
	Roles  []string `json:"roles,omitempty"`
}

const (
	maxRoleGroups     = 200
	maxRoleGroupName  = 60
	maxRoleGroupDepth = 16
)

// pruneRoleGroups nimmt entfernte Rollen aus den Gruppen und löst leer gewordene Gruppen auf. Eine Definition ohne die Rolle
// (ältere Oberfläche, Reshape) wird so nicht abgelehnt.
func pruneRoleGroups(def Definition) Definition {
	if len(def.Groups) == 0 {
		def.Groups = nil
		return def
	}
	known := map[string]bool{}
	for _, r := range def.Roles {
		known[r.Name] = true
	}
	groups := make([]RoleGroup, 0, len(def.Groups))
	for _, g := range def.Groups {
		var roles []string
		for _, r := range g.Roles {
			if known[r] {
				roles = append(roles, r)
			}
		}
		g.Roles = roles
		groups = append(groups, g)
	}
	for {
		parents := map[string]bool{}
		for _, g := range groups {
			parents[g.Parent] = true
		}
		kept := groups[:0:0]
		for _, g := range groups {
			if len(g.Roles) > 0 || parents[g.ID] {
				kept = append(kept, g)
			}
		}
		if len(kept) == len(groups) {
			break
		}
		groups = kept
	}
	if len(groups) == 0 {
		groups = nil
	}
	def.Groups = groups
	return def
}

func validateRoleGroups(def Definition) error {
	if len(def.Groups) > maxRoleGroups {
		return fmt.Errorf("%w: höchstens %d Gruppen", ErrValidation, maxRoleGroups)
	}
	byID := map[string]RoleGroup{}
	for _, g := range def.Groups {
		if g.ID == "" {
			return fmt.Errorf("%w: Gruppe ohne ID", ErrValidation)
		}
		if _, dup := byID[g.ID]; dup {
			return fmt.Errorf("%w: Gruppen-ID %q doppelt", ErrValidation, g.ID)
		}
		if strings.TrimSpace(g.Name) == "" || utf8.RuneCountInString(g.Name) > maxRoleGroupName {
			return fmt.Errorf("%w: Gruppenname 1–%d Zeichen", ErrValidation, maxRoleGroupName)
		}
		byID[g.ID] = g
	}
	member := map[string]bool{}
	for _, g := range def.Groups {
		for _, r := range g.Roles {
			if member[r] {
				return fmt.Errorf("%w: Rolle %q steht in mehr als einer Gruppe", ErrValidation, r)
			}
			member[r] = true
		}
		depth := 0
		for p := g.Parent; p != ""; p = byID[p].Parent {
			if _, ok := byID[p]; !ok {
				return fmt.Errorf("%w: Gruppe %q verweist auf unbekannte Elterngruppe", ErrValidation, g.Name)
			}
			if depth++; depth > maxRoleGroupDepth {
				return fmt.Errorf("%w: Gruppen sind im Kreis oder tiefer als %d Ebenen verschachtelt", ErrValidation, maxRoleGroupDepth)
			}
		}
	}
	return nil
}
