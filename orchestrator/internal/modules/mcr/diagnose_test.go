package mcr

import (
	"strings"
	"testing"
	"time"
)

func TestDiagnoseFollowsTheSignalPath(t *testing.T) {
	alarm := func(kind string, ago time.Duration) Alarm { return Alarm{Kind: kind, StartedAt: time.Now().Add(-ago)} }
	good := func() LineFacts {
		return LineFacts{HasInput: true, InputRunning: true, NormRunning: true,
			Input: map[string]any{"contrib.state": "playing", "contrib.bitrateKbps": 8000.0, "contrib.lossPermille": 0.2},
			Norm:  map[string]any{"normalize.state": "copy", "normalize.videoState": "copy", "normalize.audioState": "copy"}}
	}
	if d := Diagnose("L1", good()); d != nil {
		t.Fatalf("gesunde Leitung: %+v", d)
	}
	check := func(name string, f LineFacts, rule, confidence string) *Diagnosis {
		t.Helper()
		d := Diagnose("L1", f)
		if d == nil || d.Rule != rule || d.Confidence != confidence || len(d.Steps) == 0 || !strings.HasPrefix(d.Headline, "L1: ") || d.Cause == "" {
			t.Fatalf("%s: %+v", name, d)
		}
		return d
	}
	f := good()
	f.InputRunning = false
	f.Alarms = []Alarm{alarm("signal-black", time.Minute), alarm("signal-silence", time.Second)}
	d := check("Eingang weg erklärt die Folgen", f, "input-down", ConfidenceConfirmed)
	if len(d.Also) != 2 || d.Since == nil || time.Since(*d.Since) < 50*time.Second {
		t.Fatalf("%+v", d)
	}
	f = good()
	f.Input = map[string]any{"contrib.state": "reconnecting", "contrib.lastError": "Verbindung abgelehnt"}
	if d := check("nicht verbunden", f, "input-disconnected", ConfidenceConfirmed); !strings.Contains(strings.Join(d.Evidence, " "), "abgelehnt") {
		t.Fatal(d.Evidence)
	}
	f = good()
	f.Input["contrib.lossPermille"] = 35.0
	f.Checks = []string{"freeze"}
	check("Verlust erklärt Standbild", f, "input-loss", ConfidenceConfirmed)
	f = good()
	f.Input["contrib.lossPermille"] = 8.0
	if Diagnose("L1", f) != nil {
		t.Fatal("kleiner Verlust ohne Störung ist kein Befund")
	}
	f = good()
	f.Input["contrib.bitrateKbps"] = 0.0
	check("keine Daten", f, "input-no-data", ConfidenceConfirmed)
	f = good()
	f.NormRunning = false
	check("Normalizer weg", f, "normalizer-down", ConfidenceConfirmed)
	f = good()
	f.Norm["normalize.videoState"], f.Norm["normalize.state"] = "blocked", "blocked"
	if d := check("gesperrt", f, "format-blocked", ConfidenceConfirmed); !strings.Contains(d.Headline, "Bild") {
		t.Fatal(d.Headline)
	}
	f = good()
	f.HasInput, f.Input = false, nil
	f.Norm["normalize.audioState"] = "waiting"
	check("kein Signal", f, "no-signal", ConfidenceProbable)
	for kinds, rule := range map[string]string{"signal-black": "content-black", "signal-black,signal-silence": "content-black-silent", "signal-freeze": "content-freeze",
		"signal-silence": "content-silence", KindDataLoss: "data-loss", "signal-clipping": "content-quality",
		"signal-signalLoss": "signal-loss", "signal-signalLoss,signal-black": "signal-loss"} {
		f = good()
		for _, k := range strings.Split(kinds, ",") {
			f.Alarms = append(f.Alarms, alarm(k, time.Second))
		}
		check(kinds, f, rule, ConfidenceProbable)
	}
	f = good()
	f.Alarms = []Alarm{alarm("signal-neu", time.Second)}
	check("unbekannt", f, "unknown", ConfidenceUnknown)

	d = check("Hausanweisung", f, "unknown", ConfidenceUnknown)
	ApplyRunbook(d, map[string][]string{"unknown": {"alt"}}, map[string][]string{"unknown": {"Leitungstechnik 123 anrufen"}})
	if d.Steps[0] != "Leitungstechnik 123 anrufen" || len(d.Steps) != 3 {
		t.Fatal(d.Steps)
	}
}
