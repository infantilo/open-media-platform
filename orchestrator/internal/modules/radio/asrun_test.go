package radio

import (
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asrun"
)

func TestAirRecord(t *testing.T) {
	s, ok := airRecord(airEvent{Event: "scheduled", AtUnixMs: 1_000_000, ID: "a", VoiceID: "v1", Title: "Lied", DurationMs: 5000})
	if !ok || s.Kind != asrun.KindPrimary || s.Key != "s:v1" || s.Label != "Lied" || s.ActualStart == nil || *s.PlannedDurationMs != 5000 {
		t.Fatalf("scheduled: %+v", s)
	}
	b, _ := airRecord(airEvent{Event: "break", AtUnixMs: 1000, EndUnixMs: 3000, Label: "Verkehr"})
	if b.ActualEnd == nil || b.ActualEnd.UnixMilli() != 3000 {
		t.Fatalf("break: %+v", b)
	}
	if w, _ := airRecord(airEvent{Event: "skipped", AtUnixMs: 1, Text: "Datei fehlt"}); w.Kind != asrun.KindWarning || w.Reason != "Datei fehlt" {
		t.Fatalf("warning: %+v", w)
	}
	if _, ok := airRecord(airEvent{Event: "stop"}); ok {
		t.Fatal("ohne Zeitpunkt")
	}
}
