package mcr

import (
	"fmt"
	"testing"
)

func TestClassifyRecognisesEveryWarning(t *testing.T) {
	for _, tpl := range warnTemplates {
		args := []any{}
		for _, m := range verbRE.FindAllString(tpl.format, -1) {
			switch m[len(m)-1] {
			case 'd':
				args = append(args, 7)
			case 'f':
				args = append(args, 2.5)
			case 'q', 's', 'v':
				args = append(args, "Kamera 1")
			}
		}
		text := fmt.Sprintf(tpl.format, args...)
		got := Classify(text)
		if got.Key != tpl.key || len(got.Params) != len(tpl.params) {
			t.Errorf("%s: %q erkannt als %q mit %v", tpl.key, text, got.Key, got.Params)
		}
	}
	if m := Classify(linkWarnPrefix + fmt.Sprintf(msgLinkReturnTaken, "L1")); m.Key != "link.returnTaken" || m.Params["line"] != "L1" {
		t.Fatalf("Vorsatz der Sprechwege: %+v", m)
	}
	if m := Classify("etwas anderes"); m.Key != "" || m.Text != "etwas anderes" {
		t.Fatalf("Unbekanntes: %+v", m)
	}
}
