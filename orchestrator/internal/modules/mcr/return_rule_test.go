package mcr

import (
	"testing"
	"time"
)

func TestChooseReturnFollowsWhoeverIsOnAir(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC)
	offer := func(id string, on bool) ReturnOffer { return ReturnOffer{WorkflowID: id, OnAir: on} }
	var st ReturnState
	p := ReturnPolicy{Fallback: "ruhe", HoldSec: 10}
	step := func(sec int, want, reason string, offers ...ReturnOffer) {
		t.Helper()
		c, n := ChooseReturn(p, offers, st, t0.Add(time.Duration(sec)*time.Second), true)
		st = n
		if c.Key != want || c.Reason != reason {
			t.Fatalf("t+%ds: %+v, will %s/%s", sec, c, want, reason)
		}
	}
	// Noch niemand: Ersatz. Dann sendet WF1, später zusätzlich WF2 (der erste bleibt), dann nur WF2.
	step(0, "line:ruhe", "fallback", offer("wf1", false), offer("wf2", false))
	step(1, "wf1", "onAir", offer("wf1", true), offer("wf2", false))
	step(2, "wf1", "onAir", offer("wf1", true), offer("wf2", true))
	step(3, "wf2", "onAir", offer("wf1", false), offer("wf2", true))
	// Kurzer Schnitt: halten; nach der Haltezeit Ersatz.
	step(4, "wf2", "hold", offer("wf1", false), offer("wf2", false))
	step(13, "wf2", "hold", offer("wf1", false), offer("wf2", false))
	step(15, "line:ruhe", "fallback", offer("wf1", false), offer("wf2", false))
	// Anbieter fällt weg: sofort der nächste.
	step(16, "wf1", "onAir", offer("wf1", true), offer("wf2", true))
	step(17, "wf2", "onAir", offer("wf2", true))
	// Neuester gewinnt.
	st = ReturnState{}
	p = ReturnPolicy{Policy: ReturnNewest}
	step(0, "wf1", "onAir", offer("wf1", true))
	step(5, "wf2", "onAir", offer("wf1", true), offer("wf2", true))
	// Rangfolge, auch ohne Sendestatus; Handschaltung vor allem.
	st = ReturnState{}
	p = ReturnPolicy{Policy: ReturnPriority, Order: []string{"wf2", "wf1"}}
	step(0, "wf2", "order", offer("wf1", false), offer("wf2", false))
	step(1, "wf2", "onAir", offer("wf1", true), offer("wf2", true))
	p.Pinned = "wf1"
	step(2, "wf1", "pinned", offer("wf1", false), offer("wf2", true))
	// Unbrauchbares Angebot (Mix-minus unbelegt) wird nie genommen — auch nicht angeheftet.
	step(3, "wf2", "onAir", ReturnOffer{WorkflowID: "wf1", OnAir: true, Problem: "enthält die Leitung"}, offer("wf2", true))
	p = ReturnPolicy{}
	step(4, "", "none", ReturnOffer{WorkflowID: "wf2", OnAir: false, Problem: "x"})
}

func TestChooseReturnKeepsEverythingWhileStatusUnknown(t *testing.T) {
	st := ReturnState{Current: "wf1"}
	c, n := ChooseReturn(ReturnPolicy{}, nil, st, time.Now(), false)
	if c.Key != "wf1" || c.Reason != "unknown" || n.Current != "wf1" {
		t.Fatal(c, n)
	}
}
