package mcr

import "testing"

func TestCaptionLanguage(t *testing.T) {
	norm := map[string]any{"normalize.state": "convert"}
	d := &Diagnosis{Headline: "Fehler: Schwarzbild"}
	if got := caption("de", "Fehler", norm, d); got != "Fehler · gewandelt · ⚠ Schwarzbild" {
		t.Fatal(got)
	}
	// Eine Leitung namens „Fehler“ behält ihren Namen.
	if got := caption("en", "Fehler", norm, d); got != "Fehler · converted · ⚠ Black picture" {
		t.Fatal(got)
	}
	if got := caption("en", "A", nil, nil); got != "A" {
		t.Fatal(got)
	}
}
