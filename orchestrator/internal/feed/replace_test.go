package feed

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
)

// Tausch: ersetzbar, Frist, Revision, Länge; die Grundliste bleibt und kommt beim Zurücknehmen wieder.
func TestReplace(t *testing.T) {
	database := dbtest.Open(t)
	for _, q := range []string{`DELETE FROM feed_parts`, `DELETE FROM feed_delivery`, `DELETE FROM feed_replacements`, `DELETE FROM external_media`} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	s := NewStore(database)
	start := time.Now().Add(time.Hour).Truncate(time.Second).UTC()
	now := time.Now()
	s.now = func() time.Time { return now }
	d := Document{Schema: Schema, Source: "hub", Revision: 1, StartAt: start, Events: []Event{
		{ExternalKey: "show", Type: "clip", MediaID: "M", DurationMs: 60_000},
		{ExternalKey: "W/1", Type: "clip", MediaID: "S1", DurationMs: 30_000, BlockKey: "W"},
		{ExternalKey: "W/2", Type: "clip", MediaID: "S2", DurationMs: 30_000, BlockKey: "W"},
		{ExternalKey: "tail", Type: "clip", MediaID: "M", DurationMs: 10_000},
		{ExternalKey: "single", Type: "clip", MediaID: "T", DurationMs: 10_000, Replaceable: true},
	}, Blocks: []Block{{BlockKey: "W", Kind: "commercial", Replaceable: true, LockMs: 20_000}}}
	if _, err := s.Put(ctx, "ch", "p", d, "x", false); err != nil {
		t.Fatal(err)
	}
	block := Target{TargetBlock, "W"}
	repl := func(rev int64, ms int64) *Replacement {
		return &Replacement{ReplacementID: "R-1", Revision: rev, Events: []Event{{ExternalKey: "R/1", Type: "clip", MediaID: "S9", DurationMs: ms}}, Decision: json.RawMessage(`{"why":"x"}`)}
	}
	keys := func() string {
		l, err := s.List(ctx, "ch")
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, e := range l.Events {
			out += e.UID + "[" + e.BlockKey + "] "
		}
		return out
	}
	base := "show[] W/1[W] W/2[W] tail[] single[ev:single] "
	if got := keys(); got != base {
		t.Fatal(got)
	}
	var invalid Invalid
	if _, err := s.Replace(ctx, "ch", block, repl(1, 61_000), "x", false); !errors.As(err, &invalid) || invalid[0].Code != "length-mismatch" {
		t.Errorf("Länge: %v", err)
	}
	if _, err := s.Replace(ctx, "ch", Target{TargetBlock, "nope"}, repl(1, 60_000), "x", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("unbekannt: %v", err)
	}
	if _, err := s.Replace(ctx, "ch", Target{TargetEvent, "tail"}, repl(1, 10_000), "x", false); !errors.Is(err, ErrNotReplaceable) {
		t.Errorf("nicht ersetzbar: %v", err)
	}
	res, err := s.Replace(ctx, "ch", block, repl(1, 60_400), "x", true)
	if err != nil || !res.DryRun || res.LengthDeltaMs != 400 || keys() != base {
		t.Fatalf("dryRun: %+v %v", res, err)
	}
	res, err = s.Replace(ctx, "ch", block, repl(1, 60_000), "x", false)
	if err != nil || res.Seq != 2 || !res.StartsAt.Equal(start.Add(time.Minute)) || !res.ReplaceableUntil.Equal(start.Add(40*time.Second)) {
		t.Fatalf("Tausch: %+v %v", res, err)
	}
	if got := keys(); got != "show[] R/1[W] tail[] single[ev:single] " {
		t.Fatal(got)
	}
	if res, err := s.Replace(ctx, "ch", block, repl(1, 60_000), "x", false); err != nil || !res.Unchanged || res.Seq != 2 {
		t.Errorf("Wiederholung: %+v %v", res, err)
	}
	if _, err := s.Replace(ctx, "ch", block, repl(1, 59_900), "x", false); !errors.Is(err, ErrRevision) {
		t.Errorf("alte Revision: %v", err)
	}
	if _, err := s.Replace(ctx, "ch", Target{TargetEvent, "single"}, repl(1, 10_000), "x", false); err == nil {
		t.Error("doppelter Schlüssel R/1 angenommen")
	}
	blocks, err := s.Blocks(ctx, "ch", time.Time{}, time.Time{})
	if err != nil || len(blocks) != 2 || blocks[0].State != "accepted" || blocks[0].ReplacementID != "R-1" || blocks[1].ExternalKey != "single" || blocks[1].State != "default" {
		t.Fatalf("Blöcke: %+v %v", blocks, err)
	}
	// Die Automation meldet den Block als gesperrt, bevor der Ersatz je angekommen war.
	if expired, err := s.Expire(ctx, "ch", []string{"W"}, 1); err != nil || len(expired) != 1 {
		t.Fatalf("Expire: %v %v", expired, err)
	}
	if keys() != base || !s.Expired(ctx, "ch", block) {
		t.Error("nach Sperre nicht die Grundliste")
	}
	// Zurücknehmen und Frist: eine Millisekunde vorher geht, eine danach nicht.
	if _, err := s.Replace(ctx, "ch", block, repl(2, 60_000), "x", false); err != nil {
		t.Fatal(err)
	}
	now = start.Add(40*time.Second + time.Millisecond)
	if _, err := s.Replace(ctx, "ch", block, nil, "x", false); !errors.Is(err, ErrLocked) {
		t.Errorf("nach der Frist: %v", err)
	}
	now = start.Add(40*time.Second - time.Millisecond)
	if _, err := s.Replace(ctx, "ch", block, nil, "x", false); err != nil || keys() != base {
		t.Errorf("zurücknehmen: %v %s", err, keys())
	}
	// Ein einzelnes Event ersetzen: die Kennung bleibt, sonst könnte die Automation Alt und Neu nebeneinander behalten.
	now = time.Now()
	one := &Replacement{ReplacementID: "R-2", Revision: 1, Events: []Event{{ExternalKey: "S/1", Type: "clip", MediaID: "T2", DurationMs: 10_000}}}
	if _, err := s.Replace(ctx, "ch", Target{TargetEvent, "single"}, one, "x", false); err != nil {
		t.Fatal(err)
	}
	if got := keys(); got != "show[] W/1[W] W/2[W] tail[] S/1[ev:single] " {
		t.Error(got)
	}
}
