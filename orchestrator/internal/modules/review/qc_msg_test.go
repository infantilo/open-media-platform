package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
)

// Jeder Befund-Baustein des Servers hat in der Oberfläche einen Eintrag rv.qcm.<key> mit gleicher deutscher Fassung
// und einer englischen — sonst zeigt die englische Oberfläche wieder deutsche Meldungen.
func TestQCMessagesMatchUI(t *testing.T) {
	b, err := os.ReadFile("../../../../ui/modules/review/messages.ts")
	if err != nil {
		t.Skip("ui/modules/review/messages.ts nicht gefunden:", err)
	}
	re := regexp.MustCompile(`"rv\.qcm\.([^"]+)": \[\s*("(?:[^"\\]|\\.)*"),\s*("(?:[^"\\]|\\.)*")\s*\]`)
	ui := map[string][2]string{}
	for _, m := range re.FindAllStringSubmatch(string(b), -1) {
		var de, en string
		_ = json.Unmarshal([]byte(m[2]), &de)
		_ = json.Unmarshal([]byte(m[3]), &en)
		ui[m[1]] = [2]string{de, en}
	}
	for k, de := range qcMsgDE {
		got, ok := ui[k]
		switch {
		case !ok:
			t.Errorf("rv.qcm.%s fehlt in messages.ts", k)
		case got[0] != de:
			t.Errorf("rv.qcm.%s: deutsch %q ≠ Server %q", k, got[0], de)
		case got[1] == "":
			t.Errorf("rv.qcm.%s: englisch leer", k)
		}
	}
	for k := range ui {
		if _, ok := qcMsgDE[k]; !ok {
			t.Errorf("rv.qcm.%s in messages.ts, aber nicht im Server-Katalog", k)
		}
	}
}

func TestRenderDE(t *testing.T) {
	got := renderDE(intervalMsg("silence", 2, 1.5, "10:00:00:00", "10:00:01:12", true))
	if want := "Spur 2: Stille 1.50 s (10:00:00:00 – 10:00:01:12) – bis Dateiende"; got != want {
		t.Fatalf("renderDE = %q, want %q", got, want)
	}
}

func TestErrParts(t *testing.T) {
	ee := &ExecError{Phase: "tools", Msg: "Filterliste nicht lesbar", Parts: M("job.tools.filters")}
	if got := renderDE(errParts(fmt.Errorf("x: %w", ee))); got != ee.Error() {
		t.Fatalf("ExecError: %q ≠ %q", got, ee.Error())
	}
	raw := &ExecError{Phase: "video", Msg: "exit status 1"}
	if p := errParts(raw); len(p) != 2 || p[1].Key != "raw" || renderDE(p) != raw.Error() {
		t.Fatalf("ExecError ohne Bausteine: %+v", p)
	}
	_, err := LocalPath(asset.Representation{Storage: asset.StorageLocation{Provider: "s3", URI: "s3://b/x.mxf"}})
	if p := errParts(err); len(p) != 1 || p[0].Key != "src.notlocal" || renderDE(p) != err.Error() {
		t.Fatalf("LocalPath: %+v / %v", p, err)
	}
	if p := errParts(errors.New("anders")); renderDE(p) != "anders" {
		t.Fatalf("fremder Fehler: %+v", p)
	}
}
