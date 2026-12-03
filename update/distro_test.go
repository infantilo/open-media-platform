package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDistroCheck(t *testing.T) {
	defer func(f func() string) { hostDistro = f }(hostDistro)
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.WriteFile(bin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	read := func(notes, host string) error {
		pkg := filepath.Join(dir, "p.tar.gz")
		files := []BuildFile{{ID: "o", Source: bin, Path: "bin/omp-orchestrator", Target: "bin/omp-orchestrator"}}
		if err := Build(pkg, Manifest{Version: "1.0", Arch: "linux/amd64", Notes: notes}, nil, files); err != nil {
			t.Fatal(err)
		}
		hostDistro = func() string { return host }
		_, err := ReadPackage(pkg, Options{AllowUnsigned: true, Arch: "linux/amd64"})
		return err
	}
	for _, c := range []struct {
		notes, host string
		ok          bool
	}{
		{"distro:debian12", "debian12", true},
		{"distro:rocky10 Hinweis", "el10", true},
		{"distro:debian12", "el10", false},
		{"distro:rocky10", "debian12", false},
		{"ohne Angabe", "el10", true},
		{"distro:debian12", "", true}, // Rechner unbekannt: keine Prüfung
	} {
		if err := read(c.notes, c.host); (err == nil) != c.ok {
			t.Errorf("%q auf %q: %v", c.notes, c.host, err)
		}
	}
}
