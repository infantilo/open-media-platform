package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
)

func TestRedactInstancesHidesSecretsAndKeepsOriginal(t *testing.T) {
	env := map[string]string{
		"FOO_PASSWORD":            "geheim-1",
		"OMP_SRT_GATEWAY_SRT_URI": "srt://host:7000?mode=caller&passphrase=geheim-2",
		"OMP_WIDTH":               "1920",
		"SOURCE":                  "rtsp://anna:geheim-3@kamera/1",
	}
	list := []launcher.Instance{{ID: "a", ExtraEnv: env, CrashMessage: "exit 1: connect rtsp://anna:geheim-4@kamera/1 failed"}}

	out, err := json.Marshal(redactInstances(list))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "geheim") {
		t.Fatalf("secret in response: %s", out)
	}
	for _, want := range []string{`"OMP_WIDTH":"1920"`, "mode=caller", "kamera/1"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if env["FOO_PASSWORD"] != "geheim-1" || !strings.Contains(list[0].CrashMessage, "geheim-4") {
		t.Fatal("original was modified")
	}
}
