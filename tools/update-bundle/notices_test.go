package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderNotices(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, d := range []string{a, b} {
		_ = os.WriteFile(filepath.Join(d, "LICENSE-MIT"), []byte("gleicher Text\r\n"), 0o644)
	}
	_ = os.WriteFile(filepath.Join(a, "main.rs"), []byte("kein Lizenztext"), 0o644)
	text, missing := renderNotices([]notice{{name: "b", dirs: []string{b}}, {name: "a", dirs: []string{a}}, {name: "c"}})
	if strings.Count(text, "gleicher Text") != 1 || strings.Contains(text, "kein Lizenztext") || len(missing) != 1 || missing[0] != "c" {
		t.Fatalf("%v\n%s", missing, text)
	}
}
