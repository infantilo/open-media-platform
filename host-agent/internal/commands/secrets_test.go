package commands

import (
	"os"
	"testing"

	"github.com/infantilo/openmediaplatform/jobwire"
)

func TestSecretFileFromStartCommand(t *testing.T) {
	e := &Executor{}
	sealed, _ := jobwire.Seal("k", "i1|OMP_CONTRIB_PASSPHRASE_FILE", []byte("passphrase-1234567890"))
	in := map[string]string{"OMP_CONTRIB_PASSPHRASE_FILE": sealed}
	if e.writeSecrets("i1", in, map[string]string{}) == nil {
		t.Fatal("ohne Einrichtung angenommen")
	}
	e.SetSecrets(t.TempDir(), func() string { return "k" })
	extra := map[string]string{"OMP_CONTRIB_PASSPHRASE_FILE": "/vom/orchestrator"}
	if err := e.writeSecrets("i1", in, extra); err != nil {
		t.Fatal(err)
	}
	path := extra["OMP_CONTRIB_PASSPHRASE_FILE"]
	data, err := os.ReadFile(path)
	info, _ := os.Stat(path)
	if err != nil || string(data) != "passphrase-1234567890" || info.Mode().Perm() != 0o600 {
		t.Fatalf("%q %v %v", data, err, info.Mode())
	}
	if e.writeSecrets("i2", in, extra) == nil {
		t.Fatal("Geheimnis einer anderen Instanz angenommen")
	}
	if e.writeSecrets("i1", map[string]string{"LD_PRELOAD": sealed}, extra) == nil {
		t.Fatal("fremde Variable angenommen")
	}
	e.removeSecrets("i1")
	if _, err := os.Stat(path); err == nil {
		t.Fatal("Datei blieb liegen")
	}
}
