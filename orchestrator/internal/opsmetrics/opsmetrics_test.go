package opsmetrics

import (
	"strings"
	"testing"
	"time"
)

func TestWriteCountersAndCollectors(t *testing.T) {
	Operation("start", "ok", time.Now().Add(-time.Second))
	Operation("start", "ok", time.Now())
	Collect(func(w Writer) {
		w.Labeled("omp_hosts", "Hosts.", "gauge", "state", map[string]float64{"online": 2, "offline": 1})
	})
	var b strings.Builder
	Write(&b)
	got := b.String()
	for _, want := range []string{
		"# TYPE omp_operations_total counter\n",
		`omp_operations_total{operation="start",result="ok"} 2` + "\n",
		`omp_hosts{state="offline"} 1` + "\n" + `omp_hosts{state="online"} 2`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Count(got, "# TYPE omp_operations_total") != 1 {
		t.Error("TYPE line repeated")
	}
}
