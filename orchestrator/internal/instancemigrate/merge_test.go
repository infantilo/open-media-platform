package instancemigrate

import (
	"encoding/json"
	"reflect"
	"testing"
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
