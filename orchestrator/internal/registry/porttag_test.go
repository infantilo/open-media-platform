package registry

import "testing"

func TestPortOf(t *testing.T) {
	cases := []struct {
		tags map[string][]string
		role string
		idx  int
	}{
		{nil, "", 0},
		{map[string][]string{PortTag: {"program-in"}}, "program-in", 0},
		{map[string][]string{PortTag: {"mix-out"}, PortIndexTag: {"12"}}, "mix-out", 12},
		{map[string][]string{PortTag: {"mix-out"}, PortIndexTag: {"x1"}}, "mix-out", 0},
	}
	for _, c := range cases {
		if r, i := portOf(c.tags); r != c.role || i != c.idx {
			t.Errorf("%v: %q %d", c.tags, r, i)
		}
	}
}

func TestSenderViewTraegtPortTags(t *testing.T) {
	v := newSenderView(is04Sender{ID: "s", Label: "beliebig", Tags: map[string][]string{PortTag: {"mix-out"}, PortIndexTag: {"2"}}}, "")
	if v.PortRole != "mix-out" || v.PortIndex != 2 {
		t.Errorf("%+v", v)
	}
}
