package netstat

import (
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

func TestObserveAndExpire(t *testing.T) {
	s := New()
	now := time.Unix(1000, 0)
	s.now = func() time.Time { return now }
	s.Observe(sse.Event{Type: "omp.health.n1", Data: []byte(`{"label":"GW","media_ready":true}`)})
	s.Observe(sse.Event{Type: "omp.alert.n1", Data: []byte(`{}`)})
	if got := s.Snapshot(); len(got) != 0 {
		t.Fatalf("ohne net: %+v", got)
	}
	s.Observe(sse.Event{Type: "omp.health.n1", Data: []byte(`{"label":"GW","net":{"redundancy":{
		"audio":{"state":"Protected","legA":{"up":true},"legB":{"up":true},"diffDelayUs":null},
		"video":{"state":"SingleA","diffDelayUs":-5,"legA":{"up":true,"packets":10,"lost":1},"legB":{"up":false}}}}}`)})
	got := s.Snapshot()
	if len(got) != 2 || got[0].Essence != "video" || got[0].NodeID != "n1" || got[0].Node != "GW" || got[0].State != "SingleA" ||
		got[0].LegA.Packets != 10 || got[0].LegB.Up || got[0].DiffDelayUs == nil || *got[0].DiffDelayUs != -5 || got[1].DiffDelayUs != nil {
		t.Fatalf("%+v", got)
	}
	now = now.Add(StaleAfter + time.Second)
	if got := s.Snapshot(); len(got) != 0 {
		t.Fatalf("veraltet: %+v", got)
	}
}
