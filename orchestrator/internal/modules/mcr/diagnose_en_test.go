package mcr

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

var germanLeft = regexp.MustCompile(`[äöüÄÖÜß]|\b(der|die|das|nicht|und|ist|prüfen|Leitung|Bild|Ton|Absender)\b`)

// Jeder Befund, den die Regeln erzeugen können, hat eine vollständige englische Fassung.
func TestDiagnosisEnglishComplete(t *testing.T) {
	alarm := func(k string) Alarm { return Alarm{Kind: k, StartedAt: time.Now()} }
	good := func() LineFacts {
		return LineFacts{HasInput: true, InputRunning: true, NormRunning: true, Input: map[string]any{"contrib.state": "playing"}, Norm: map[string]any{}}
	}
	var cases []LineFacts
	add := func(change func(*LineFacts)) {
		f := good()
		change(&f)
		cases = append(cases, f)
	}
	add(func(f *LineFacts) { f.InputRunning = false })
	add(func(f *LineFacts) { f.Input["contrib.state"] = "error" })
	add(func(f *LineFacts) { f.Input["contrib.state"] = "waiting" })
	add(func(f *LineFacts) { f.Input["contrib.bitrateKbps"] = 0.0 })
	add(func(f *LineFacts) { f.Input["contrib.lossPermille"], f.Input["contrib.rttMs"] = 40.0, 20.0 })
	add(func(f *LineFacts) { f.NormRunning = false })
	for _, s := range []string{"error", "blocked", "waiting"} {
		add(func(f *LineFacts) { f.Norm["normalize.videoState"], f.Norm["normalize.audioState"] = s, s })
		add(func(f *LineFacts) { f.Norm["normalize.audioState"] = s })
	}
	for _, k := range []string{"signalLoss", "black", "black,silence", "freeze,black", "freeze", "silence", "dataLoss", "clipping", "loudness,phase", "gamut", "monoDropout", "formatMismatch"} {
		add(func(f *LineFacts) {
			for _, c := range strings.Split(k, ",") {
				f.Alarms = append(f.Alarms, alarm("signal-"+c))
			}
		})
	}
	for i, f := range cases {
		de := Diagnose("L1", f)
		if de == nil {
			t.Fatalf("Fall %d ohne Befund", i)
		}
		before := de.Headline
		en := de.English()
		for _, s := range append(append(append([]string{en.Headline, en.Cause}, en.Evidence...), en.Steps...), en.Also...) {
			if germanLeft.MatchString(s) {
				t.Errorf("Fall %d (%s) nicht übersetzt: %q", i, de.Rule, s)
			}
		}
		if de.Headline != before {
			t.Fatal("Original verändert")
		}
	}
}
