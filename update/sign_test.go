package update

import (
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSignPackage(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.WriteFile(bin, []byte("programm"), 0o755); err != nil {
		t.Fatal(err)
	}
	unsigned, signed := filepath.Join(dir, "u.tar.gz"), filepath.Join(dir, "s.tar.gz")
	files := []BuildFile{{ID: "orchestrator", Source: bin, Path: "bin/omp-orchestrator", Target: "bin/omp-orchestrator"}}
	if err := Build(unsigned, Manifest{Version: "2026.12.1", GitCommit: "abc", Arch: "linux/amd64"}, nil, files); err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	m, err := SignPackage(unsigned, signed, priv)
	if err != nil || m.GitCommit != "abc" {
		t.Fatal(m, err)
	}
	if _, err := ReadPackage(unsigned, Options{Trusted: []ed25519.PublicKey{pub}}); !errors.Is(err, ErrUnsigned) {
		t.Fatal("Original verändert:", err)
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if _, err := ReadPackage(signed, Options{Trusted: []ed25519.PublicKey{other}}); !errors.Is(err, ErrBadSignature) {
		t.Fatal("fremder Schlüssel akzeptiert:", err)
	}
	if _, err := SignPackage(signed, filepath.Join(dir, "x.tar.gz"), priv); err == nil {
		t.Fatal("bereits signiertes Paket erneut signiert")
	}
}
