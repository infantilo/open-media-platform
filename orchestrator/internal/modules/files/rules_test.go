package files

import (
	"testing"
	"time"
)

func TestRuleMatches(t *testing.T) {
	now := time.Now()
	ago := func(days int) int64 { return now.Add(-time.Duration(days) * 24 * time.Hour).UnixMilli() }
	f := fileFacts{RootID: "r", Rel: "news/a.MXF", Name: "a.MXF", Size: 5 << 20, MTime: ago(400), Since: ago(10), LastPlayed: ago(3), HasCopy: true, AssetID: "x", AssetStatus: "approved", AssetType: "video"}
	base := RuleSpec{Roots: []string{"r"}, PlayMode: PlayAny, Assets: AssetsAny, Order: OrderOldest}
	cases := []struct {
		name string
		mod  func(*RuleSpec, *fileFacts)
		want bool
	}{
		{"ohne Kriterium", func(*RuleSpec, *fileFacts) {}, true},
		{"liegt erst 10 Tage", func(s *RuleSpec, _ *fileFacts) { s.OnDiskDays = 30 }, false},
		{"unverändert seit 400 Tagen", func(s *RuleSpec, _ *fileFacts) { s.ModifiedDays = 30 }, true},
		{"Anlagezeit unbekannt", func(s *RuleSpec, f *fileFacts) { s.OnDiskDays, f.Since = 1, 0 }, false},
		{"nie gespielt", func(s *RuleSpec, _ *fileFacts) { s.PlayMode = PlayNever }, false},
		{"seit 30 Tagen nicht", func(s *RuleSpec, _ *fileFacts) { s.PlayMode, s.PlayDays = PlayNotSince, 30 }, false},
		{"nie zählt bei notSince", func(s *RuleSpec, f *fileFacts) { s.PlayMode, s.PlayDays, f.LastPlayed = PlayNotSince, 30, 0 }, true},
		{"nie zählt nicht bei playedNotSince", func(s *RuleSpec, f *fileFacts) { s.PlayMode, s.PlayDays, f.LastPlayed = PlayPlayedNotSince, 1, 0 }, false},
		{"Typ video", func(s *RuleSpec, _ *fileFacts) { s.Types = []string{"video"} }, true},
		{"Endung zusätzlich", func(s *RuleSpec, _ *fileFacts) { s.Types, s.Extensions = []string{"audio"}, []string{"mxf"} }, true},
		{"Ausschluss", func(s *RuleSpec, _ *fileFacts) { s.Exclude = []string{"news/*"} }, false},
		{"Größe", func(s *RuleSpec, _ *fileFacts) { s.MinSizeMB = 10 }, false},
		{"Kopie", func(s *RuleSpec, _ *fileFacts) { s.Assets = AssetsCopy }, true},
		{"Fassung ist keine Kopie", func(s *RuleSpec, f *fileFacts) { s.Assets, f.IsRep = AssetsCopy, true }, false},
		{"ohne Asset", func(s *RuleSpec, _ *fileFacts) { s.Assets = AssetsNone }, false},
		{"Status", func(s *RuleSpec, _ *fileFacts) { s.AssetStatuses = []string{"archived"} }, false},
	}
	for _, c := range cases {
		s, ff := base, f
		c.mod(&s, &ff)
		if got := s.matches(ff, now); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestKeepNewestPerFolder(t *testing.T) {
	mk := func(rel string, since int64) fileFacts { return fileFacts{RootID: "r", Rel: rel, Since: since} }
	all := []fileFacts{mk("a/1", 1), mk("a/2", 2), mk("a/3", 3), mk("b/1", 1)}
	got := keepNewest(all, all, 1)
	if len(got) != 2 || got[0].Rel != "a/1" || got[1].Rel != "a/2" {
		t.Fatalf("%+v", got)
	}
}

func TestRuleValidateAndDue(t *testing.T) {
	r := Rule{Name: "x", Schedule: ScheduleDaily, At: "03:00", Enabled: true, Spec: RuleSpec{Roots: []string{"r"}, PlayMode: PlayAny, Assets: AssetsCopy, Order: OrderOldest}}
	if r.Validate() == nil {
		t.Fatal("Zeitplan ohne begrenzendes Kriterium muss abgelehnt werden")
	}
	r.Spec.OnDiskDays = 7
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.Local)
	if r.due(day.Add(2*time.Hour)) || !r.due(day.Add(3*time.Hour+time.Minute)) || r.due(day.Add(12*time.Hour)) {
		t.Fatal("Tageszeit falsch")
	}
	done := day.Add(3*time.Hour + 2*time.Minute)
	r.LastAuto = &done
	if r.due(day.Add(3*time.Hour + 30*time.Minute)) {
		t.Fatal("zweimal am selben Tag")
	}
	if (RuleSpec{PlayMode: PlayAny, Assets: AssetsAny, Order: OrderOldest}).Validate() == nil {
		t.Fatal("ohne Host und Ort muss abgelehnt werden")
	}
}
