package launcher

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/infantilo/openmediaplatform/jobwire"
)

func TestSealedSecretsOnlyFromSecretDirs(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	write := func(dir, name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("sehr-geheime-passphrase"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	l := &Launcher{}
	l.SetSecretFiles(func() []string { return []string{root} }, func(string) (string, error) { return "host-schluessel", nil })
	sealed := l.sealedSecrets("h", "i1", map[string]string{"OMP_CONTRIB_PASSPHRASE_FILE": write(root, "a")})
	plain, err := jobwire.Open("host-schluessel", SecretContext("i1", "OMP_CONTRIB_PASSPHRASE_FILE"), sealed["OMP_CONTRIB_PASSPHRASE_FILE"])
	if err != nil || string(plain) != "sehr-geheime-passphrase" {
		t.Fatalf("%q %v", plain, err)
	}
	if _, err := jobwire.Open("host-schluessel", SecretContext("i2", "OMP_CONTRIB_PASSPHRASE_FILE"), sealed["OMP_CONTRIB_PASSPHRASE_FILE"]); err == nil {
		t.Fatal("für andere Instanz lesbar")
	}
	if _, err := jobwire.Open("falsch", SecretContext("i1", "OMP_CONTRIB_PASSPHRASE_FILE"), sealed["OMP_CONTRIB_PASSPHRASE_FILE"]); err == nil {
		t.Fatal("mit falschem Schlüssel lesbar")
	}
	link := filepath.Join(root, "verweis")
	if err := os.Symlink(write(outside, "b"), link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{write(outside, "c"), link, root + "/../" + filepath.Base(outside) + "/c", "", root} {
		if got := l.sealedSecrets("h", "i1", map[string]string{"OMP_CONTRIB_PASSPHRASE_FILE": p}); got != nil {
			t.Errorf("%q wurde mitgeschickt", p)
		}
	}
}
