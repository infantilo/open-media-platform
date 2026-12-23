package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fd "github.com/infantilo/open-media-platform/functiondirectory"
)

// folder legt ein Verzeichnis mit der ausgefüllten Vorlage an.
func folder(t *testing.T, change func(*fd.Entry)) string {
	t.Helper()
	data, err := os.ReadFile("template.json")
	if err != nil {
		t.Fatal(err)
	}
	var e fd.Entry
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	e.Versions[0].Image.Digest = "sha256:" + strings.Repeat("a", 64)
	if change != nil {
		change(&e)
	}
	dir := t.TempDir()
	out, _ := json.Marshal(e)
	if err := os.MkdirAll(filepath.Join(dir, "functions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "functions", e.ID+".json"), out, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCheckAgainstEarlierState(t *testing.T) {
	base := folder(t, nil)
	newer := folder(t, func(e *fd.Entry) {
		v := e.Versions[0]
		v.Version, v.Image.Digest = "2.0.0", "sha256:"+strings.Repeat("b", 64)
		e.Versions = append([]fd.Version{v}, e.Versions...)
	})
	changed := folder(t, func(e *fd.Entry) { e.Versions[0].Image.Digest = "sha256:" + strings.Repeat("c", 64) })
	recalled := folder(t, func(e *fd.Entry) { e.Versions[0].Withdrawn = fd.Text{"en": "security problem"} })
	other := folder(t, func(e *fd.Entry) { e.ID = "other" })
	for name, c := range map[string]struct {
		dir string
		ok  bool
	}{"neue Version": {newer, true}, "zurückgezogen": {recalled, true}, "Image ausgetauscht": {changed, false}, "Eintrag entfernt": {other, false}} {
		var out bytes.Buffer
		if err := run([]string{"check", "-base", base, c.dir}, &out); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBuildEscapesUntrustedText(t *testing.T) {
	dir, out := folder(t, func(e *fd.Entry) { e.Name = "<script>alert(1)</script>" }), t.TempDir()
	if err := run([]string{"build", "-o", out, dir}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if strings.Contains(string(page), "<script") {
		t.Error("Text aus einem Eintrag steht ungeschützt in der Seite")
	}
	if err := run([]string{"check", filepath.Join(out, "index.json")}, &bytes.Buffer{}); err != nil {
		t.Error(err)
	}
}
