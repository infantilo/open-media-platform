package mxlflows

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestReadReaders(t *testing.T) {
	domain, proc := t.TempDir(), t.TempDir()
	dir := filepath.Join(domain, ".omp-read")
	_ = os.MkdirAll(dir, 0o755)
	for _, pid := range []int{11, 12, 13} {
		if pid != 13 { // 13 läuft nicht mehr
			_ = os.MkdirAll(filepath.Join(proc, strconv.Itoa(pid)), 0o755)
		}
	}
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		_ = os.WriteFile(p, []byte(body), 0o644)
		return p
	}
	write("f1.11-0", `{"reserveMs":20,"late":0,"dropped":0}`)
	write("f1.12-0", `{"reserveMs":-8,"late":3,"dropped":1}`)
	write("f1.13-0", `{"reserveMs":1,"late":0,"dropped":0}`)
	old := write("f1.11-1", `{"reserveMs":-99,"late":9,"dropped":9}`)
	_ = os.Chtimes(old, time.Now().Add(-time.Minute), time.Now().Add(-time.Minute))
	write("f2.11-0", `{"reserveMs":5,"late":0,"dropped":0}`)
	got := readReaders(domain, "f1", proc)
	if len(got) != 2 || got[0].PID != 12 || got[0].ReserveMs != -8 || got[0].Late != 3 || got[1].PID != 11 {
		t.Fatalf("%+v", got)
	}
	// Leser im Container: PID 1 gibt es unter proc nicht bzw. gehört einem anderen Prozess.
	write("f3.1-0-aaa", `{"reserveMs":4,"late":0,"dropped":0,"instance":"aaa"}`)
	write("f3.1-0-bbb", `{"reserveMs":7,"late":0,"dropped":0,"instance":"bbb"}`)
	_ = os.MkdirAll(filepath.Join(proc, "1"), 0o755)
	_ = os.WriteFile(filepath.Join(proc, "1", "comm"), []byte("init\n"), 0o644)
	_ = os.WriteFile(filepath.Join(proc, "1", "environ"), []byte("PATH=/bin\x00"), 0o644)
	got = readReaders(domain, "f3", proc)
	if len(got) != 2 || got[0].Instance != "aaa" || got[0].Cmd != "" || got[1].Instance != "bbb" {
		t.Fatalf("container: %+v", got)
	}
}
