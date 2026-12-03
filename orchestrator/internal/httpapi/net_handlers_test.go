package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/netstat"
)

type fakeNet []netstat.Essence

func (f fakeNet) Snapshot() []netstat.Essence { return f }

func TestNetMetricsAndEndpoint(t *testing.T) {
	d := int64(1500)
	f := fakeNet{{NodeID: "n1", Essence: "video", State: "SingleA", DiffDelayUs: &d, LegA: netstat.Leg{Up: true, Packets: 10, Lost: 2}}}
	var b strings.Builder
	netMetrics(f)(&b)
	for _, want := range []string{
		`omp_net_leg_up{node="n1",essence="video",leg="a"} 1`,
		`omp_net_leg_up{node="n1",essence="video",leg="b"} 0`,
		`omp_net_leg_packets_total{node="n1",essence="video",leg="a"} 10`,
		`omp_net_leg_lost_total{node="n1",essence="video",leg="a"} 2`,
		`omp_net_redundancy_state{node="n1",essence="video",state="SingleA"} 1`,
		`omp_net_leg_diff_delay_seconds{node="n1",essence="video",stat="mean"} 0.0015`,
	} {
		if !strings.Contains(b.String(), want+"\n") {
			t.Errorf("fehlt: %s\n%s", want, b.String())
		}
	}
	if strings.Contains(b.String(), `stat="min"`) {
		t.Error("nicht gemessene Werte dürfen nicht erscheinen")
	}
	w := httptest.NewRecorder()
	handleNetRedundancy(f)(w, httptest.NewRequest("GET", "/api/v1/net/redundancy", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"SingleA"`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
