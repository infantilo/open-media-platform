package feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/feed"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/playout"
)

type oneChannel struct{}

func (oneChannel) GetChannel(id string) (playout.Channel, error) {
	return playout.Channel{ID: id, Name: "Eins"}, nil
}

// Zustellung: nachholen nach Ausfall, Alarm nach 60 s, nach Verlust des Node-Stands erneut liefern.
func TestDelivery(t *testing.T) {
	database := dbtest.Open(t)
	for _, q := range []string{`DELETE FROM feed_parts`, `DELETE FROM feed_delivery`} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	store := feed.NewStore(database)
	doc := feed.Document{Schema: feed.Schema, Source: "hub", Revision: 1, StartAt: time.Now().Add(time.Hour), Events: []feed.Event{{ExternalKey: "a", Type: "clip", MediaID: "M", DurationMs: 1000}}}
	if _, err := store.Put(ctx, "ch1", "p", doc, "x", false); err != nil {
		t.Fatal(err)
	}

	var down bool
	var nodeSeq int64
	posts, alerts := 0, 0
	now := time.Now()
	dl := &deliverer{store: store, channels: oneChannel{}, now: func() time.Time { return now }, state: map[string]*channelState{}, svc: &Services{
		Alert: func(string, string) { alerts++ },
		NodeCall: func(_ context.Context, _ playout.Channel, method, path string, body []byte) ([]byte, int, error) {
			if down {
				return nil, 0, errors.New("connection refused")
			}
			if method == http.MethodGet {
				raw, _ := json.Marshal(map[string]any{"seq": nodeSeq, "accepting": true})
				return raw, 200, nil
			}
			var in struct {
				Seq  int64            `json:"seq"`
				List feed.ForeignList `json:"list"`
			}
			if err := json.Unmarshal(body, &in); err != nil || path != "/feed/apply" {
				t.Fatal(path, err)
			}
			if in.Seq < nodeSeq {
				raw, _ := json.Marshal(map[string]any{"code": "feed.stale", "error": "older", "seq": nodeSeq})
				return raw, 409, nil
			}
			posts++
			nodeSeq = in.Seq
			return []byte(`{}`), 200, nil
		},
	}}
	round := func(after time.Duration) feed.State {
		now = now.Add(after)
		if err := dl.round(ctx); err != nil {
			t.Fatal(err)
		}
		st, err := store.State(ctx, "ch1")
		if err != nil {
			t.Fatal(err)
		}
		return st
	}

	down = true
	for range 8 {
		if st := round(31 * time.Second); st.DeliveredSeq != 0 || st.LastError == "" {
			t.Fatalf("trotz Ausfall: %+v", st)
		}
	}
	if alerts != 1 {
		t.Errorf("Alarme: %d, erwartet genau einer", alerts)
	}
	down = false
	if st := round(31 * time.Second); st.DeliveredSeq != 1 || st.LastError != "" {
		t.Fatalf("nicht nachgeholt: %+v", st)
	}
	round(time.Second)
	if posts != 1 {
		t.Errorf("unverändert erneut geliefert: %d", posts)
	}
	nodeSeq = 0 // Node ohne gespeicherten Stand neu gestartet
	round(verify)
	if posts != 2 || nodeSeq != 1 {
		t.Errorf("nach Neustart nicht erneut geliefert: %d %d", posts, nodeSeq)
	}
	// Node hat einen höheren Stand als die Datenbank (ältere Sicherung eingespielt): Zähler überholt ihn.
	nodeSeq = 9
	doc.Revision = 2
	if _, err := store.Put(ctx, "ch1", "p", doc, "x", false); err != nil {
		t.Fatal(err)
	}
	round(time.Second)
	if st := round(time.Second); st.DeliveredSeq != 10 || nodeSeq != 10 {
		t.Errorf("Zähler nicht nachgezogen: %+v %d", st, nodeSeq)
	}
}
