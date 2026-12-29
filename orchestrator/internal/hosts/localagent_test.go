package hosts

import "testing"

type fixed []Host

func (f fixed) ListHosts() ([]Host, error) { return append([]Host(nil), f...), nil }

func TestLocalAgent(t *testing.T) {
	l := fixed{{ID: "1", Label: "regie"}, {ID: "2", Label: "doppelt"}, {ID: "3", Label: "doppelt"}}
	if id, err := LocalAgentID(l, "regie"); err != nil || id != "1" {
		t.Fatal(id, err)
	}
	if _, err := LocalAgentID(l, "doppelt"); err == nil {
		t.Fatal("ambiguous label accepted")
	}
	if rest, _ := Without(l, "regie").ListHosts(); len(rest) != 2 {
		t.Fatal(rest)
	}
	if rest, _ := Without(l, "fehlt").ListHosts(); len(rest) != 3 {
		t.Fatal(rest)
	}
}
