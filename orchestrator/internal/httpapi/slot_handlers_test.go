package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
)

func TestHandleSlotsListetAllePlaetzeMitAnbietern(t *testing.T) {
	src := slots.Sources{
		Services: func() []slots.ServiceInfo {
			return []slots.ServiceInfo{{Name: "fremd", Kind: "intercom", Roles: []string{"panels", "status"}}}
		},
	}
	rec := httptest.NewRecorder()
	handleSlots(src)(rec, httptest.NewRequest(http.MethodGet, "/api/v1/slots", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("Status %d", rec.Code)
	}
	var out struct {
		Slots []struct {
			Type      string `json:"type"`
			Providers []struct {
				Name string `json:"name"`
			} `json:"providers"`
			Binding struct {
				Provider string `json:"provider"`
				Source   string `json:"source"`
			} `json:"binding"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Slots) != len(slots.Defs()) {
		t.Fatalf("Plätze: %d, erwartet %d", len(out.Slots), len(slots.Defs()))
	}
	for _, s := range out.Slots {
		if s.Type == "intercom" && (len(s.Providers) != 1 || s.Binding.Provider != "fremd" || s.Binding.Source != "derived") {
			t.Errorf("intercom: %+v", s)
		}
	}
}

func TestSupportZugangDarfSlotsLesen(t *testing.T) {
	if !supportExactPaths["/api/v1/slots"] {
		t.Error("/api/v1/slots fehlt in den lesenden Pfaden des Support-Zugangs")
	}
}
