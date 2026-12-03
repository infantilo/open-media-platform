package alertsink

import (
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

func TestFromEventNetKinds(t *testing.T) {
	ev := func(kind, state string) sse.Event {
		return sse.Event{Type: "omp.alert.n1", Data: []byte(`{"message":"m","severity":"warning","kind":"` + kind + `","state":"` + state + `"}`)}
	}
	for _, c := range []struct{ kind, state, wantKind, wantSev string }{
		{"net-redundancy-lost", "raised", "net-redundancy-lost", SevWarning},
		{"net-redundancy-lost", "cleared", "net-redundancy-lost", SevInfo},
		{"net-diffdelay-high", "raised", "net-diffdelay-high", SevWarning},
		{"ptp-unlocked", "cleared", "ptp-unlocked", SevInfo},
		{"net-xyz", "raised", "node-alert", "warning"},
	} {
		a, ok := FromEvent(ev(c.kind, c.state))
		if !ok || a.Kind != c.wantKind || a.Severity != c.wantSev || a.Subject != "n1" {
			t.Errorf("%v: %+v", c, a)
		}
	}
}
