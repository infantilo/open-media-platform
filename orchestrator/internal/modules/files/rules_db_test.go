package files

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Vorschau und Lauf gegen echtes Dateisystem und Schema: nur das Gewählte wandert in den Papierkorb, zuletzt
// Ausgespieltes und Fassungen eines Assets bleiben.
func TestCleanupRuleRun(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	db := e.m.db()
	for _, q := range []string{`DELETE FROM media_usage`, `DELETE FROM cleanup_runs`, `DELETE FROM cleanup_rules`, `DELETE FROM playout_asrun WHERE channel_id = 'cl'`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel string) {
		p := filepath.Join(e.dir, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("alt.mp4")
	write("sub/tief.mp4")
	write("gesendet.mp4")
	write("notiz.txt")
	if _, err := db.Exec(`INSERT INTO playout_asrun (channel_id, rec_key, kind, source, actual_start) VALUES ('cl', 'k', 'primary', $1, now())`, filepath.Join(e.dir, "gesendet.mp4")); err != nil {
		t.Fatal(err)
	}
	spec := RuleSpec{Roots: []string{e.root.ID}, Recursive: true, Types: []string{"video"}, Assets: AssetsNone, PlayMode: PlayNever}
	p, err := e.m.Evaluate(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if p.DeleteCount != 2 {
		t.Fatalf("Vorschau: %+v", p)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "alt.mp4")); err != nil {
		t.Fatal("Vorschau darf nichts löschen")
	}
	res, err := e.m.Execute(ctx, Rule{ID: "r1", Name: "Test", Spec: spec}, []FileRef{{e.root.ID, "alt.mp4"}}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if res.DeleteCount != 1 {
		t.Fatalf("Lauf: %+v", res)
	}
	for rel, want := range map[string]bool{"alt.mp4": false, "sub/tief.mp4": true, "gesendet.mp4": true, "notiz.txt": true} {
		_, err := os.Stat(filepath.Join(e.dir, rel))
		if (err == nil) != want {
			t.Errorf("%s vorhanden=%v, erwartet %v", rel, err == nil, want)
		}
	}
}
