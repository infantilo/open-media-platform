package instancemigrate

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

func TestMergeRefsKeepsWhatHappenedMeanwhile(t *testing.T) {
	parse := func(s string) (v interface{}) {
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	old := map[string]string{"alt": aliasSenderPrefix + "0"}
	alias := map[string]string{aliasSenderPrefix + "0": "neu"}
	captured := parse(`{"program":"` + aliasSenderPrefix + `0","preset":"b","ch":[{"src":"` + aliasSenderPrefix + `0","gain":0}],"x":1}`)
	for _, c := range []struct{ name, current, want string }{
		{"noch alt", `{"program":"alt","preset":"b","ch":[{"src":"alt","gain":-3}],"x":2}`, `{"program":"neu","preset":"b","ch":[{"src":"neu","gain":-3}],"x":2}`},
		{"fallen gelassen", `{"program":"","preset":"b","ch":[{"src":null,"gain":0}],"x":1}`, `{"program":"neu","preset":"b","ch":[{"src":"neu","gain":0}],"x":1}`},
		{"inzwischen geschnitten", `{"program":"b","preset":"alt","ch":[{"src":"c","gain":0}],"x":1}`, `{"program":"b","preset":"neu","ch":[{"src":"c","gain":0}],"x":1}`},
		{"Kanal dazu", `{"program":"b","preset":"b","ch":[{"src":"c"},{"src":"alt"}],"x":1}`, `{"program":"b","preset":"b","ch":[{"src":"c"},{"src":"neu"}],"x":1}`},
	} {
		if got := mergeRefs(captured, parse(c.current), old, alias); !reflect.DeepEqual(got, parse(c.want)) {
			t.Errorf("%s: %v, erwartet %s", c.name, got, c.want)
		}
	}
}

// Ein Sender, den die neue Instanz (noch) nicht meldet, darf nicht still als erledigt gelten.
func TestUnresolvedRefsAreAnError(t *testing.T) {
	var captured, current interface{}
	_ = json.Unmarshal([]byte(`{"ch":[{"src":"`+aliasSenderPrefix+`0"},{"src":"`+aliasSenderPrefix+`1"}]}`), &captured)
	old := map[string]string{"alt0": aliasSenderPrefix + "0", "alt1": aliasSenderPrefix + "1"}
	alias := map[string]string{aliasSenderPrefix + "0": "neu0"}
	for state, wantErr := range map[string]bool{
		`{"ch":[{"src":"neu0"},{"src":"alt1"}]}`: true,
		`{"ch":[{"src":"neu0"},{"src":""}]}`:     true,
		`{"ch":[{"src":"neu0"},{"src":"c"}]}`:    false,
	} {
		_ = json.Unmarshal([]byte(state), &current)
		if err := unresolvedRefs(captured, current, old, alias); (err != nil) != wantErr {
			t.Errorf("%s: %v", state, err)
		}
	}
}

func TestSuccessorsFollowLabelsNotListOrder(t *testing.T) {
	c := carried{
		oldIDs:     map[string]string{"v": aliasSenderPrefix + "0", "pt": aliasSenderPrefix + "1", "ad": aliasSenderPrefix + "2"},
		oldSenders: []registry.SenderView{{ID: "v", Label: "S1", Format: "video"}, {ID: "pt", Label: "S2", Format: "audio"}, {ID: "ad", Label: "S3", Format: "audio"}},
	}
	got := c.successors(registry.NodeView{ID: "n", Senders: []registry.SenderView{{ID: "ad2", Label: "S3", Format: "audio"}, {ID: "pt2", Label: "S2", Format: "audio"}, {ID: "v2", Label: "S1", Format: "video"}}})
	want := map[string]string{aliasNodePrefix: "n", aliasSenderPrefix + "0": "v2", aliasSenderPrefix + "1": "pt2", aliasSenderPrefix + "2": "ad2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}
