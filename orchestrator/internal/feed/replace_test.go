package feed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	if _, err := s.Replace(ctx, "ch", block, repl(1, 61_000), "x", false, nil); !errors.As(err, &invalid) || invalid[0].Code != "length-mismatch" {
		t.Errorf("Länge: %v", err)
	}
	if _, err := s.Replace(ctx, "ch", Target{TargetBlock, "nope"}, repl(1, 60_000), "x", false, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("unbekannt: %v", err)
	}
	if _, err := s.Replace(ctx, "ch", Target{TargetEvent, "tail"}, repl(1, 10_000), "x", false, nil); !errors.Is(err, ErrNotReplaceable) {
		t.Errorf("nicht ersetzbar: %v", err)
	}
	res, err := s.Replace(ctx, "ch", block, repl(1, 60_400), "x", true, nil)
	if err != nil || !res.DryRun || res.LengthDeltaMs != 400 || keys() != base {
		t.Fatalf("dryRun: %+v %v", res, err)
	}
	res, err = s.Replace(ctx, "ch", block, repl(1, 60_000), "x", false, nil)
	if err != nil || res.Seq != 2 || !res.StartsAt.Equal(start.Add(time.Minute)) || !res.ReplaceableUntil.Equal(start.Add(40*time.Second)) {
		t.Fatalf("Tausch: %+v %v", res, err)
	}
	if got := keys(); got != "show[] R/1[W] tail[] single[ev:single] " {
		t.Fatal(got)
	}
	if res, err := s.Replace(ctx, "ch", block, repl(1, 60_000), "x", false, nil); err != nil || !res.Unchanged || res.Seq != 2 {
		t.Errorf("Wiederholung: %+v %v", res, err)
	}
	if _, err := s.Replace(ctx, "ch", block, repl(1, 59_900), "x", false, nil); !errors.Is(err, ErrRevision) {
		t.Errorf("alte Revision: %v", err)
	}
	if _, err := s.Replace(ctx, "ch", Target{TargetEvent, "single"}, repl(1, 10_000), "x", false, nil); err == nil {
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
	// Ein zu später Tausch (oder eine zu späte Rücknahme) ändert nichts am zugestellten Ersatz.
	if _, err := s.Replace(ctx, "ch", block, repl(3, 60_000), "x", false, nil); err != nil {
		t.Fatal(err)
	}
	st, err := s.State(ctx, "ch")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delivered(ctx, "ch", st.Seq); err != nil {
		t.Fatal(err)
	}
	for _, late := range []*Replacement{repl(4, 59_800), nil} {
		before, err := s.DeliveredReplacement(ctx, "ch", block)
		if err != nil || before == nil {
			t.Fatalf("zugestellt: %v %v", before, err)
		}
		if _, err := s.Replace(ctx, "ch", block, late, "x", false, nil); err != nil {
			t.Fatal(err)
		}
		if err := s.Restore(ctx, "ch", block, before); err != nil {
			t.Fatal(err)
		}
		var rev int64
		if err := database.QueryRow(`SELECT revision FROM feed_replacements WHERE channel_id='ch' AND target='W' AND state='active'`).Scan(&rev); err != nil || rev != 3 {
			t.Fatalf("Stand nach Spätversuch: Revision %d %v", rev, err)
		}
		st, _ = s.State(ctx, "ch")
		if err := s.Delivered(ctx, "ch", st.Seq); err != nil {
			t.Fatal(err)
		}
	}
	// Zurücknehmen und Frist: eine Millisekunde vorher geht, eine danach nicht.
	if _, err := s.Replace(ctx, "ch", block, repl(5, 60_000), "x", false, nil); err != nil {
		t.Fatal(err)
	}
	now = start.Add(40*time.Second + time.Millisecond)
	if _, err := s.Replace(ctx, "ch", block, nil, "x", false, nil); !errors.Is(err, ErrLocked) {
		t.Errorf("nach der Frist: %v", err)
	}
	now = start.Add(40*time.Second - time.Millisecond)
	if _, err := s.Replace(ctx, "ch", block, nil, "x", false, nil); err != nil || keys() != base {
		t.Errorf("zurücknehmen: %v %s", err, keys())
	}
	// Ein einzelnes Event ersetzen: die Kennung bleibt, sonst könnte die Automation Alt und Neu nebeneinander behalten.
	now = time.Now()
	one := &Replacement{ReplacementID: "R-2", Revision: 1, Events: []Event{{ExternalKey: "S/1", Type: "clip", MediaID: "T2", DurationMs: 10_000}}}
	if _, err := s.Replace(ctx, "ch", Target{TargetEvent, "single"}, one, "x", false, nil); err != nil {
		t.Fatal(err)
	}
	if got := keys(); got != "show[] W/1[W] W/2[W] tail[] S/1[ev:single] " {
		t.Error(got)
	}
	// Medienprüfung: ohne spielbares Medium wird nicht getauscht, auch nicht im Probelauf.
	missing := func(_ context.Context, l ForeignList) ([]Problem, error) {
		if len(l.Events) != 1 || l.Events[0].UID != "S/9" || l.Events[0].AssetID != "as-7" || l.Events[0].Meta["segment"] != "Markup feed 2" {
			t.Errorf("geprüft wurde: %+v", l.Events)
		}
		return []Problem{{Path: "S/9", Code: "media-missing", Message: "nicht am Player"}}, nil
	}
	two := &Replacement{ReplacementID: "R-3", Revision: 2, Events: []Event{{ExternalKey: "S/9", Type: "clip", MediaID: "T9", AssetID: "as-7", Segment: 2, DurationMs: 10_000}}}
	for _, dry := range []bool{true, false} {
		if _, err := s.Replace(ctx, "ch", Target{TargetEvent, "single"}, two, "x", dry, missing); !errors.As(err, &invalid) || invalid[0].Code != "media-missing" {
			t.Errorf("fehlendes Medium (dry=%v): %v", dry, err)
		}
	}
	down := func(context.Context, ForeignList) ([]Problem, error) { return nil, errors.New("weg") }
	if _, err := s.Replace(ctx, "ch", Target{TargetEvent, "single"}, two, "x", false, down); !errors.Is(err, ErrUnverified) {
		t.Errorf("ungeprüft angenommen: %v", err)
	}
}

// Ausstrahlung laut Sendeprotokoll: vollständig, läuft, nur teilweise.
func TestAiredStates(t *testing.T) {
	database := dbtest.Open(t)
	for _, q := range []string{`DELETE FROM feed_parts`, `DELETE FROM feed_delivery`, `DELETE FROM feed_replacements`, `DELETE FROM external_media`, `DELETE FROM playout_asrun`} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	s := NewStore(database)
	start := time.Now().Add(-time.Hour).Truncate(time.Second).UTC()
	d := Document{Schema: Schema, Source: "hub", Revision: 1, StartAt: start, Events: []Event{
		{ExternalKey: "W/1", Type: "clip", MediaID: "A", DurationMs: 30_000, BlockKey: "W"},
		{ExternalKey: "W/2", Type: "clip", MediaID: "B", DurationMs: 30_000, BlockKey: "W"},
	}, Blocks: []Block{{BlockKey: "W", Kind: "commercial", Replaceable: true}}}
	if _, err := s.Put(ctx, "ch", "p", d, "x", false); err != nil {
		t.Fatal(err)
	}
	ran := func(key, status string, ms int) {
		t.Helper()
		_, err := database.Exec(`INSERT INTO playout_asrun (channel_id, rec_key, kind, recorded_at, event_id, child_id, label, asset, source, actual_start, planned_duration_ms, actual_end, status, reason, mode, operator, action, correlation_id, detail)
			VALUES ('ch', $1, 'primary', now(), '', '', '', '', '', now() - ($3 * interval '1 millisecond'), 30000, now(), $2, '', '', '', '', '', jsonb_build_object('externalKey', $1::text))
			ON CONFLICT (channel_id, rec_key) DO UPDATE SET status=$2, actual_start=EXCLUDED.actual_start`, key, status, ms)
		if err != nil {
			t.Fatal(err)
		}
	}
	state := func() string {
		b, err := s.Blocks(ctx, "ch", time.Time{}, time.Time{})
		if err != nil || len(b) != 1 {
			t.Fatal(b, err)
		}
		return fmt.Sprintf("%s %d/%d", b[0].State, b[0].AiredEvents, b[0].TotalEvents)
	}
	if got := state(); got != "locked 0/0" {
		t.Error(got)
	}
	ran("W/1", "COMPLETED", 30_000)
	if got := state(); got != "partial 1/2" {
		t.Error("zweiter Spot fehlt: " + got)
	}
	ran("W/2", "RUNNING", 1000)
	if got := state(); got != "onair 1/2" {
		t.Error(got)
	}
	ran("W/2", "COMPLETED", 5_000) // abgebrochen
	if got := state(); got != "partial 1/2" {
		t.Error("gekürzt gilt als vollständig: " + got)
	}
	ran("W/2", "COMPLETED", 29_500)
	if got := state(); got != "aired 2/2" {
		t.Error(got)
	}
}
