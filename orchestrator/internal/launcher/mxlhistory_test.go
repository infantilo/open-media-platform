package launcher

import (
	"testing"

	"github.com/infantilo/openmediaplatform/podmanrun"
)

// Jeder Start bekommt den aktuellen Puffer je MXL-Fluss; ein gespeicherter älterer Wert wird ersetzt, die Eingabe bleibt unverändert.
func TestWithMxlHistory(t *testing.T) {
	l := &Launcher{}
	in := map[string]string{"A": "1", podmanrun.HistoryKey: "500"}
	if got := l.withMxlHistory(in); got[podmanrun.HistoryKey] != "500" {
		t.Errorf("ohne Quelle unverändert erwartet: %v", got)
	}
	l.MxlHistoryMs = func() int { return 120 }
	got := l.withMxlHistory(in)
	if got[podmanrun.HistoryKey] != "120" || got["A"] != "1" || in[podmanrun.HistoryKey] != "500" {
		t.Errorf("%v / Eingabe %v", got, in)
	}
	l.MxlHistoryMs = func() int { return 0 }
	if got := l.withMxlHistory(map[string]string{}); len(got) != 0 {
		t.Errorf("0 = MXL-Standard, nichts setzen: %v", got)
	}
}
