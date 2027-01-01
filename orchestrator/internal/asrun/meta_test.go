package asrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
)

func entries() []MetaEntry {
	fields := []asset.Field{
		{Category: "custom", Key: "regie", Label: "Regie", DataType: asset.FieldText},
		{Category: "custom", Key: "musik", Label: "Musik", DataType: asset.FieldTable, EnumValues: []string{"Titel", "Komponist"}},
	}
	m := asset.Metadata{Custom: map[string]any{"regie": "=Muster", "musik": []any{
		map[string]any{"Titel": "A", "Komponist": "X"}, map[string]any{"Titel": "B"}}}}
	return Snapshot([]string{"custom.regie", "custom.musik", "custom.fehlt", "kaputt"}, fields, m)
}

func TestSnapshotAndCSV(t *testing.T) {
	e := entries()
	if len(e) != 2 || e[0].Label != "Regie" || len(e[1].Columns) != 2 {
		t.Fatalf("%+v", e)
	}
	rec := Record{ChannelID: "c", Key: "p:1", Kind: KindPrimary, Detail: WithMetadata(json.RawMessage(`{"adClass":"x"}`), e)}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, []Record{rec}, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), ",Regie,Musik\n") || !strings.Contains(buf.String(), "'=Muster") || !strings.Contains(buf.String(), `Titel: A, Komponist: X | Titel: B`) {
		t.Fatalf("%s", buf.String())
	}
	buf.Reset()
	if err := WriteCSV(&buf, []Record{rec, {ChannelID: "c", Key: "p:2", Kind: KindPrimary}}, "custom.musik"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 4 || !strings.HasSuffix(lines[0], "Regie,Musik: Titel,Musik: Komponist") || !strings.HasSuffix(lines[1], "'=Muster,A,X") || !strings.HasSuffix(lines[2], "'=Muster,B,") {
		t.Fatalf("%q", lines)
	}
}

// Der beim Start festgehaltene Stand bleibt, auch wenn die Ende-Meldung andere oder keine Metadaten trägt; Löschen macht ältere
// Fortsetzungsmarken ungültig.
func TestFirstSnapshotStaysAndPrunedCursorExpires(t *testing.T) {
	database := dbtest.Open(t)
	if _, err := database.Exec(`DELETE FROM playout_asrun; DELETE FROM playout_asrun_pruned`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := NewStore(database, nil)
	put := func(key, status string, detail json.RawMessage) {
		t.Helper()
		if err := s.Upsert(ctx, "m1", []Record{{Key: key, Kind: KindPrimary, Status: status, Detail: detail}}); err != nil {
			t.Fatal(err)
		}
	}
	put("a", "RUNNING", WithMetadata(nil, entries()))
	put("a", "COMPLETED", WithMetadata(nil, []MetaEntry{{Key: "custom.regie", Label: "Regie", Value: "neu"}}))
	put("b", "RUNNING", nil)
	recs, err := s.List(ctx, Filter{ChannelID: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	var first int64
	for _, r := range recs {
		if r.Key == "a" {
			first = r.ChangeSeq
			if m := MetadataOf(r); len(m) != 2 || m[0].Value != "=Muster" || r.Status != "COMPLETED" {
				t.Fatalf("%+v %s", m, r.Status)
			}
		}
	}
	if _, err := s.Prune(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	old, zero := first-1, int64(0)
	if _, err := s.List(ctx, Filter{ChannelID: "m1", After: &old}); !errors.Is(err, ErrCursorExpired) {
		t.Fatalf("erwartet abgelaufen, war %v", err)
	}
	if _, err := s.List(ctx, Filter{ChannelID: "m1", After: &zero}); err != nil {
		t.Fatal(err)
	}
}
