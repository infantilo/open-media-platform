package workflows

import (
	"errors"
	"reflect"
	"testing"
)

func TestPruneRoleGroupsDropsRemovedRolesAndEmptyGroups(t *testing.T) {
	def := pruneRoleGroups(Definition{
		Roles: []Role{{Name: "a"}},
		Groups: []RoleGroup{
			{ID: "1", Name: "außen"},
			{ID: "2", Name: "innen", Parent: "1", Roles: []string{"a", "weg"}},
			{ID: "3", Name: "leer", Roles: []string{"weg"}},
			{ID: "4", Name: "leer außen"},
			{ID: "5", Name: "leer innen", Parent: "4"},
		},
	})
	want := []RoleGroup{{ID: "1", Name: "außen"}, {ID: "2", Name: "innen", Parent: "1", Roles: []string{"a"}}}
	if !reflect.DeepEqual(def.Groups, want) {
		t.Fatalf("Groups = %+v", def.Groups)
	}
}

func TestValidateRoleGroups(t *testing.T) {
	g := func(id, parent string, roles ...string) RoleGroup {
		return RoleGroup{ID: id, Name: id, Parent: parent, Roles: roles}
	}
	ok := Definition{Groups: []RoleGroup{g("1", "", "a"), g("2", "1", "b"), g("3", "2", "c")}}
	if err := validateRoleGroups(ok); err != nil {
		t.Fatal(err)
	}
	for name, groups := range map[string][]RoleGroup{
		"Kreis":         {g("1", "2"), g("2", "1")},
		"Eltern fehlen": {g("1", "x")},
		"doppelte ID":   {g("1", ""), g("1", "")},
		"Rolle doppelt": {g("1", "", "a"), g("2", "", "a")},
		"ohne Namen":    {{ID: "1", Name: " "}},
	} {
		if err := validateRoleGroups(Definition{Groups: groups}); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestRenameRolesKeepsGroups(t *testing.T) {
	def := Definition{Roles: []Role{{Name: "a", NodeType: "x"}}, Groups: []RoleGroup{{ID: "1", Name: "g", Roles: []string{"a"}}}}
	out, err := RenameRolesInDefinition(def, map[string]string{"a": "b"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Groups[0].Roles, []string{"b"}) || def.Groups[0].Roles[0] != "a" {
		t.Fatalf("Groups = %+v / Original = %+v", out.Groups, def.Groups)
	}
}
