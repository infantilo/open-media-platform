package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/podmanrun"
)

type domainLauncher struct{ LauncherService }

func (domainLauncher) Get(id string) (launcher.Instance, bool) {
	env := map[string]map[string]string{
		"iso":    {podmanrun.DomainNameKey: "wf-1"},
		"bridge": {podmanrun.TargetDomainNameKey: "wf-1"},
	}
	e, ok := env[id]
	return launcher.Instance{ID: id, ExtraEnv: e}, ok
}

func TestWithPortDomain(t *testing.T) {
	list := func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, []map[string]string{{"instanceId": "iso"}, {"instanceId": "bridge"}, {}})
	}
	for output, want := range map[bool]int{true: 2, false: 1} { // Brücke zählt nur mit ihrem Ausgang zur Zieldomain
		rec := httptest.NewRecorder()
		withPortDomain(domainLauncher{}, output, list)(rec, httptest.NewRequest("GET", "/", nil))
		if got := strings.Count(rec.Body.String(), `"domain":"wf-1"`); got != want || rec.Code != 200 {
			t.Fatalf("output=%v: %d %s", output, rec.Code, rec.Body)
		}
	}
}
