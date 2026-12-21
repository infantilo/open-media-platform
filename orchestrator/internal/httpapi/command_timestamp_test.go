package httpapi

import (
	"encoding/json"
	"testing"
	"time"
)

func TestIsTimedMethod(t *testing.T) {
	for p, want := range map[string]bool{
		"/methods/crosspoint.cut":           true,
		"/methods/crosspoint.take":          true,
		"/methods/me2.crosspoint.autoTrans": true,
		"/methods/crosspoint.select":        false,
		"/methods/keyer.setEnabled":         false,
		"/params/crosspoint.cut":            false,
	} {
		if got := isTimedMethod(p); got != want {
			t.Errorf("isTimedMethod(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestStampTakeAt(t *testing.T) {
	const period = 40_000_000
	now := uint64(1_000_000_000_123)
	out, ok := stampTakeAt([]byte(`{"senderId":"x"}`), now, 250*time.Millisecond, period)
	if !ok {
		t.Fatal("not stamped")
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	at := uint64(m["takeAt"].(float64))
	if m["senderId"] != "x" {
		t.Error("argument lost")
	}
	if at < now+250_000_000 || at > now+250_000_000+period+500_000 {
		t.Errorf("takeAt %d not within one frame after lead", at)
	}
	if (at-500_000)%period != 0 {
		t.Errorf("takeAt %d not on the frame raster", at)
	}
	if _, ok := stampTakeAt([]byte(`{"takeAt":5}`), now, 250*time.Millisecond, period); ok {
		t.Error("caller's takeAt must stay")
	}
	if _, ok := stampTakeAt([]byte(`{}`), now, 0, period); ok {
		t.Error("lead 0 = off")
	}
	if out, ok := stampTakeAt(nil, now, 250*time.Millisecond, period); !ok || len(out) == 0 {
		t.Error("empty body must become an object with takeAt")
	}
	if _, ok := stampTakeAt([]byte(`[1]`), now, 250*time.Millisecond, period); ok {
		t.Error("non-object body must stay untouched")
	}
}
