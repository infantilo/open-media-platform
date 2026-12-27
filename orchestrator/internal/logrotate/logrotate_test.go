package logrotate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotateKeepsAppendWriterAndLimitsArchives(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "orchestrator.log")
	w, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	r := &Rotator{Dir: dir, Limit: func() (int, int) { return 1, 2 }}
	big := strings.Repeat("x", 1<<20+1)
	for range 4 {
		if _, err := w.WriteString(big); err != nil {
			t.Fatal(err)
		}
		done, err := r.Rotate(false)
		if err != nil || len(done) != 1 {
			t.Fatalf("rotate: %v %v", done, err)
		}
	}
	_, _ = w.WriteString("neu\n")
	b, _ := os.ReadFile(p)
	if string(b) != "neu\n" {
		t.Fatalf("nach dem Kürzen: %d Bytes", len(b))
	}
	l, _ := r.List()
	if len(l) != 1 || l[0].Archives != 2 {
		t.Fatalf("Archive: %+v", l)
	}
}
