package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthzReportsBusOnlyOnLeader(t *testing.T) {
	for _, c := range []struct {
		up, leader bool
		want       string
	}{{true, true, `"bus":"up"`}, {false, true, `"bus":"down"`}, {false, false, ""}} {
		rec := httptest.NewRecorder()
		healthzHandler(func() (bool, bool) { return c.up, c.leader })(rec, httptest.NewRequest("GET", "/healthz", nil))
		body := rec.Body.String()
		if c.want == "" && strings.Contains(body, "bus") || !strings.Contains(body, c.want) {
			t.Errorf("up=%v leader=%v: %s", c.up, c.leader, body)
		}
	}
}
