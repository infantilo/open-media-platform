package workflows

import (
	"errors"
	"strings"
	"testing"
)

// Ein Lauf-Schreibzugriff mit altem Stand (Start/Stop im Hintergrund) darf die Ordner-Zuordnung nicht verwerfen.
func TestStoreFolderSurvivesRuntimeWrites(t *testing.T) {
	s := NewStore(testDB(t))
	wf := Workflow{ID: "wf1", Name: "A", Status: StatusStopped}
	if err := s.Put(wf); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFolders(map[string]string{"wf1": "Studio 1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateRuntime(wf); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(wf); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get("wf1")
	if err != nil || got.Folder != "Studio 1" {
		t.Fatalf("Folder = %q, %v", got.Folder, err)
	}
	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].Folder != "Studio 1" {
		t.Fatalf("List() = %+v, %v", list, err)
	}
}

func TestStoreSetFoldersIsAllOrNothing(t *testing.T) {
	s := NewStore(testDB(t))
	if err := s.Put(Workflow{ID: "wf1", Name: "A", Status: StatusStopped}); err != nil {
		t.Fatal(err)
	}
	err := s.SetFolders(map[string]string{"wf1": "X", "gibt-es-nicht": "X"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := s.Get("wf1"); got.Folder != "" {
		t.Fatalf("Folder = %q, want leer", got.Folder)
	}
}

func TestServiceSetFoldersRejectsBadNames(t *testing.T) {
	s := &Service{}
	for _, name := range []string{strings.Repeat("x", maxFolderName+1), "a\nb"} {
		if err := s.SetFolders(map[string]string{"wf1": name}); !errors.Is(err, ErrValidation) {
			t.Errorf("%q: err = %v", name, err)
		}
	}
}

// Umbenennen und Löschen einer Kategorie ziehen die Workflows mit; ein Lauf-Schreibzugriff mit altem Stand ändert sie nicht.
func TestChangeCategoriesRenamesAndSurvivesRuntimeWrites(t *testing.T) {
	store := NewStore(testDB(t))
	before, err := store.Categories()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.SaveCategories(before, nil) })
	for _, id := range []string{"a", "b", "fremd"} {
		if err := store.Put(Workflow{ID: id, Name: id, Status: StatusStopped, Definition: Definition{Category: "Alt"}}); err != nil {
			t.Fatal(err)
		}
	}
	stale, err := store.Get("a")
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: store}
	err = svc.ChangeCategories(CategoryChange{Categories: []string{"Neu"}, Renames: map[string]string{"Alt": "Neu"}, Assignments: map[string]string{"b": ""}}, []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateRuntime(stale); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"a": "Neu", "b": "", "fremd": "Alt"} {
		got, err := store.Get(id)
		if err != nil || got.Definition.Category != want {
			t.Errorf("%s: Category = %q, want %q (%v)", id, got.Definition.Category, want, err)
		}
	}
	if list, _ := store.Categories(); len(list) != 1 || list[0] != "Neu" {
		t.Errorf("Categories() = %v", list)
	}
	if err := svc.ChangeCategories(CategoryChange{Categories: []string{"x", "x"}}, nil); !errors.Is(err, ErrValidation) {
		t.Errorf("doppelte Kategorie: %v", err)
	}
}
