package feed

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
)

func sample(t *testing.T) Document {
	t.Helper()
	var d Document
	raw := `{"schema":"omp-feed/1","source":"hub","revision":1,"startAt":"2027-01-05T05:00:00Z",
	 "events":[
	  {"externalKey":"E-1","type":"clip","title":"Magazin","mediaId":"MAG-1","start":{"mode":"fixed","at":"2027-01-05T05:00:00Z"},
	   "marks":{"reference":"timecode","som":"10:00:00:00","eom":"10:00:30:12"},"audio":"stereo","aspect":"fit"},
	  {"externalKey":"W/1","type":"clip","mediaId":"SPOT-1","durationMs":30000,"blockKey":"W"},
	  {"externalKey":"W/2","type":"clip","mediaId":"SPOT-2","durationMs":30000,"blockKey":"W"}],
	 "blocks":[{"blockKey":"W","kind":"commercial","replaceable":true,"lockMs":10000}]}`
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func codes(p []Problem) string {
	var out []string
	for _, x := range p {
		out = append(out, x.Path+":"+x.Code)
	}
	return strings.Join(out, " ")
}

func TestCheck(t *testing.T) {
	if p := sample(t).Check(); len(p) != 0 {
		t.Fatalf("gültiges Dokument abgelehnt: %s", codes(p))
	}
	for name, c := range map[string]struct {
		change func(*Document)
		want   string
	}{
		"Schema":      {func(d *Document) { d.Schema = "x" }, "schema:not-allowed"},
		"Schlüssel":   {func(d *Document) { d.Events[2].ExternalKey = "W/1" }, "events[2].externalKey:duplicate"},
		"Pfad":        {func(d *Document) { d.Events[0].MediaID = "../etc/passwd" }, "events[0].mediaId:missing"},
		"Frames":      {func(d *Document) { d.Events[0].Marks.Som = "10:00:00:25" }, "events[0].marks:format"},
		"EOM vor SOM": {func(d *Document) { d.Events[0].Marks.Eom = "09:00:00:00" }, "events[0].marks:range"},
		"Audio":       {func(d *Document) { d.Events[0].Audio = "7.1" }, "events[0].audio:not-allowed"},
		"Block":       {func(d *Document) { d.Events[1].BlockKey = "" }, ""},
		"Lücke": {func(d *Document) {
			d.Events = append(d.Events, Event{ExternalKey: "x", Type: "hold"}, Event{ExternalKey: "W/3", Type: "hold", BlockKey: "W"})
		}, "events[4].blockKey:not-contiguous"},
		"Sperre": {func(d *Document) { d.Blocks[0].LockMs = 100 }, "blocks[0].lockMs:range"},
	} {
		d := sample(t)
		c.change(&d)
		if got := codes(d.Check()); got != c.want {
			t.Errorf("%s: %q, erwartet %q", name, got, c.want)
		}
	}
}

var update = os.Getenv("OMP_UPDATE_FIXTURES") != ""

// Die zusammengesetzte Liste ist die Schnittstelle zum Playout-Node; die Datei wird auch dort gelesen.
func TestComposeFixture(t *testing.T) {
	early := sample(t)
	late := Document{Schema: Schema, Source: "hub", Revision: 1, StartAt: early.StartAt.Add(time.Hour), Events: []Event{{ExternalKey: "L-1", Type: "live", LiveSource: "Studio 1", DurationMs: 1000}}}
	list := Compose("ch1", map[string]Document{"b": late, "a": early})
	got, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	const file = "../../../nodes/omp-playout-automation/src/foreign/fixtures/feed-composed.json"
	if update {
		if err := os.WriteFile(file, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil || string(want) != string(got)+"\n" {
		t.Fatalf("fixture veraltet (OMP_UPDATE_FIXTURES=1): %v", err)
	}
	first := list.Events[0]
	if *first.SomMs != 36_000_000 || *first.EomMs != 36_030_480 || *first.DurationMs != 30_480 || first.StartMode != "Fixed" {
		t.Errorf("Marken/Dauer falsch: %d %d %d %s", *first.SomMs, *first.EomMs, *first.DurationMs, first.StartMode)
	}
	if list.Events[1].AdClass != "commercial" || list.Events[3].UID != "L-1" || list.Events[3].StartMs == nil {
		t.Errorf("Block/Reihenfolge falsch: %+v", list.Events)
	}
}

func TestStore(t *testing.T) {
	database := dbtest.Open(t)
	for _, q := range []string{`DELETE FROM feed_parts`, `DELETE FROM feed_delivery`} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	s := NewStore(database)
	d := sample(t)

	if r, err := s.Put(ctx, "ch1", "mo", d, "x", true); err != nil || r.Seq != 0 {
		t.Fatalf("dryRun: %+v %v", r, err)
	}
	r, err := s.Put(ctx, "ch1", "mo", d, "x", false)
	if err != nil || r.Seq != 1 {
		t.Fatalf("put: %+v %v", r, err)
	}
	if r, err := s.Put(ctx, "ch1", "mo", d, "x", false); err != nil || !r.Unchanged || r.Seq != 1 {
		t.Errorf("Wiederholung: %+v %v", r, err)
	}
	other := sample(t)
	other.Events[0].Title = "anders"
	if _, err := s.Put(ctx, "ch1", "mo", other, "x", false); !errors.Is(err, ErrRevision) {
		t.Errorf("gleiche Revision, anderer Inhalt: %v", err)
	}
	var bad Invalid
	if _, err := s.Put(ctx, "ch1", "di", d, "x", false); !errors.As(err, &bad) {
		t.Errorf("doppelte Schlüssel über Abschnitte: %v", err)
	}
	other.Revision = 2
	if r, err := s.Put(ctx, "ch1", "mo", other, "x", false); err != nil || r.Seq != 2 {
		t.Errorf("neue Revision: %+v %v", r, err)
	}
	parts, err := s.Parts(ctx, "ch1")
	if err != nil || len(parts) != 1 || parts[0].Events != 3 || parts[0].Source != "hub" {
		t.Fatalf("parts: %+v %v", parts, err)
	}
	if st, err := s.Delete(ctx, "ch1", "mo"); err != nil || st.Seq != 3 {
		t.Errorf("delete: %+v %v", st, err)
	}
	if _, err := s.Delete(ctx, "ch1", "mo"); !errors.Is(err, ErrNotFound) {
		t.Errorf("zweites delete: %v", err)
	}
}

// Medien-Vorgaben: Angaben am Event gehen vor; eine Änderung zählt nur betroffene Kanäle weiter.
func TestMediaDefaults(t *testing.T) {
	database := dbtest.Open(t)
	for _, q := range []string{`DELETE FROM feed_parts`, `DELETE FROM feed_delivery`, `DELETE FROM external_media`} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	s := NewStore(database)
	som, eom := int64(1000), int64(9000)
	meta := Media{Title: "Aus dem Archiv", Audio: "stereo", Aspect: "zoom", Marks: &Marks{Reference: "file", SomMs: &som, EomMs: &eom}}
	if ch, _, err := s.PutMedia(ctx, "MAG-9", meta, "x"); err != nil || len(ch) != 0 {
		t.Fatalf("ohne Liste: %v %v", ch, err)
	}
	var bad Invalid
	if _, _, err := s.PutMedia(ctx, "MAG-9", Media{Audio: "7.1"}, "x"); !errors.As(err, &bad) {
		t.Errorf("ungültig angenommen: %v", err)
	}
	d := Document{Schema: Schema, Source: "hub", Revision: 1, StartAt: time.Now(), Events: []Event{
		{ExternalKey: "a", Type: "clip", MediaID: "MAG-9"}, // Dauer und Titel kommen aus den Vorgaben
		{ExternalKey: "b", Type: "clip", MediaID: "MAG-9", Title: "eigener", Aspect: "fit", DurationMs: 500},
	}}
	if _, err := s.Put(ctx, "ch1", "p", d, "x", false); err != nil {
		t.Fatal(err)
	}
	media, err := s.Media(ctx)
	if err != nil {
		t.Fatal(err)
	}
	l := Compose("ch1", map[string]Document{"p": d.WithDefaults(media)})
	a, b := l.Events[0], l.Events[1]
	if a.Title != "Aus dem Archiv" || *a.DurationMs != 8000 || *a.SomMs != 1000 || a.Features["AFD"] != "zoom" || a.Features["AudioShuffle"] != "stereo" {
		t.Errorf("Vorgaben fehlen: %+v", a)
	}
	if b.Title != "eigener" || b.Features["AFD"] != "fit" || *b.DurationMs != 500 {
		t.Errorf("Event-Angaben überschrieben: %+v", b)
	}
	if d.Events[0].Title != "" {
		t.Error("Original verändert")
	}
	if ch, same, err := s.PutMedia(ctx, "MAG-9", meta, "y"); err != nil || !same || len(ch) != 0 {
		t.Errorf("unverändert: %v %v %v", ch, same, err)
	}
	meta.Title = "Neu"
	if ch, _, err := s.PutMedia(ctx, "MAG-9", meta, "y"); err != nil || len(ch) != 1 || ch[0] != "ch1" {
		t.Errorf("betroffene Kanäle: %v %v", ch, err)
	}
	if st, _ := s.State(ctx, "ch1"); st.Seq != 2 {
		t.Errorf("seq = %d", st.Seq)
	}
}
