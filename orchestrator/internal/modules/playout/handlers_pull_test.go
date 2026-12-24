package playout

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/playout"
)

func TestPullListRangeAndCSV(t *testing.T) {
	soon, later := time.Now().Add(time.Hour).UnixMilli(), time.Now().Add(30*time.Hour).UnixMilli()
	doc := fmt.Sprintf(`{"updatedMs":1,"events":9,"entries":[
		{"kind":"media","name":"A1","title":"=Titel","state":"MISSING","firstStartMs":%d,"count":2,"urgency":"soon"},
		{"kind":"media","name":"B2","title":"B","state":"REMOTE_ONLY","firstStartMs":%d,"count":1},
		{"kind":"media","name":"C3","title":"C","state":"MISSING","firstStartMs":null,"count":1}]}`, soon, later)
	svc := &fakePlayout{ch: playout.Channel{ID: "ch1"}}
	var fail error
	h := handleGetPullList(func(context.Context, playout.Channel, string) (json.RawMessage, error) {
		return json.RawMessage(doc), fail
	}, svc)
	get := func(q string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h(w, playoutReq("GET", "/x"+q, "", ""))
		return w
	}
	var out pullDoc
	if err := json.Unmarshal(get("?hours=24").Body.Bytes(), &out); err != nil || len(out.Entries) != 2 {
		t.Fatalf("24 h: %v %+v", err, out.Entries)
	}
	if out.Entries[1].Name != "C3" {
		t.Error("ein Eintrag ohne Sendezeit darf nicht wegfallen")
	}
	csv := get("?format=csv").Body.String()
	if strings.Count(csv, "\n") != 4 || !strings.Contains(csv, "'=Titel") {
		t.Errorf("CSV: %s", csv)
	}
	if c := get("?hours=-1").Code; c != http.StatusBadRequest {
		t.Errorf("hours=-1: %d", c)
	}
	fail = ErrNoInstance
	if c := get("").Code; c != http.StatusConflict {
		t.Errorf("ohne Instanz: %d", c)
	}
}
