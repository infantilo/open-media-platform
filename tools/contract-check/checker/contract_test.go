package checker

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Kap. 155: ein Test-Node je Stufe; eine zugesicherte, aber fehlende Fähigkeit fällt durch.
func TestCheckContractLevels(t *testing.T) {
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/state" {
			_, _ = w.Write([]byte(`{"state":{}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer node.Close()
	bare := httptest.NewServer(http.NotFoundHandler())
	defer bare.Close()

	for _, tc := range []struct {
		url, descriptor, detail string
		status                  Status
	}{
		{bare.URL, `{}`, "Basis", StatusPass},
		{bare.URL, `{"contractVersion":"1.0","capabilities":["params","readiness"]}`, "Gesteuert", StatusPass},
		{node.URL, `{"contractVersion":"1.0","capabilities":["params","readiness","state"]}`, "Zustandsübernahme", StatusPass},
		{bare.URL, `{"contractVersion":"2.0","capabilities":["state"]}`, "Basis", StatusPass},
		{bare.URL, `{"contractVersion":"1.0","capabilities":["state"]}`, "GET /state", StatusFail},
	} {
		c := &Checker{http: http.DefaultClient, nodeURL: tc.url}
		got := c.CheckContract([]byte(tc.descriptor))
		if got.Status != tc.status || !strings.Contains(got.Detail, tc.detail) {
			t.Errorf("%s: %s %q", tc.descriptor, got.Status, got.Detail)
		}
	}
}
