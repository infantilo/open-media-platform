package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/serviceaccess"
)

// Schranke gegen ALLE Routen der Golden-Datei: ein Dienstzugang erreicht nur die freigegebenen, und die nur auf seinem Kanal.
func TestServiceGateAllowsOnlyListedRoutes(t *testing.T) {
	database := dbtest.Open(t)
	if _, err := database.Exec(`DELETE FROM service_access`); err != nil {
		t.Fatal(err)
	}
	store := serviceaccess.NewStore(database)
	_, token, err := store.Create(context.Background(), "admin", "default", serviceaccess.Params{Name: "hub",
		Scopes: []string{serviceaccess.AsRunRead, serviceaccess.ScheduleRead, serviceaccess.ScheduleWrite, serviceaccess.MediaWrite, serviceaccess.AdsWrite}, Channels: []string{"ch1"}, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile("../../cmd/routetable/testdata/routes.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var routes []struct{ Method, Path string }
	if err := json.Unmarshal(raw, &routes); err != nil || len(routes) < 500 {
		t.Fatalf("Routentabelle unlesbar: %d %v", len(routes), err)
	}
	// Nachbau des Muxes: jede Route antwortet 200 und zeigt, ob der Dienstzugang im Kontext liegt.
	mux := http.NewServeMux()
	for _, rt := range routes {
		pattern := rt.Path
		if rt.Method != "ANY" {
			pattern = rt.Method + " " + rt.Path
		}
		func() {
			defer func() { _ = recover() }() // Muster, die nur in getrennten Muxen zusammenleben
			mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
				if _, ok := serviceAccessFrom(r.Context()); !ok {
					w.WriteHeader(http.StatusTeapot)
				}
			})
		}()
	}
	gate := serviceGate(&authGate{audit: &fakeAuditSvc{}}, store, mux, mux)
	do := func(method, path, tk string) int {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+tk)
		rec := httptest.NewRecorder()
		gate.ServeHTTP(rec, req)
		return rec.Code
	}
	placeholder := regexp.MustCompile(`\{[^}]+\}`)
	allowed := 0
	for _, rt := range routes {
		if rt.Method == "ANY" {
			continue
		}
		// Jede Anfrage aus frischem Begrenzer-Fenster ist nicht nötig: abgelehnte Routen verbrauchen nichts.
		path := placeholder.ReplaceAllString(rt.Path, "ch1")
		code := do(rt.Method, path, token)
		if !strings.HasPrefix(path, "/api/") {
			if code != http.StatusUnauthorized {
				t.Errorf("außerhalb von /api/ erreichbar: %s %s → %d", rt.Method, path, code)
			}
			continue
		}
		_, listed := serviceRoutes[rt.Method+" "+rt.Path]
		if listed {
			allowed++
			if code != http.StatusOK {
				t.Errorf("freigegeben, aber %d: %s %s", code, rt.Method, path)
			}
		} else if code != http.StatusForbidden && code != http.StatusNotFound && code != http.StatusOK {
			t.Errorf("%s %s → %d", rt.Method, path, code)
		} else if code == http.StatusOK && !strings.HasSuffix(rt.Path, "/as-run") {
			// 200 wäre nur möglich, wenn der Pfad unter ein freigegebenes Muster fällt (z. B. {id} = fester Name).
			if _, pattern := mux.Handler(httptest.NewRequest(rt.Method, path, nil)); serviceRoutes[pattern] == (serviceRoute{}) && !strings.HasSuffix(rt.Path, "/openapi.json") {
				t.Errorf("nicht freigegeben, aber erreichbar: %s %s", rt.Method, path)
			}
		}
	}
	if allowed != len(serviceRoutes) {
		t.Errorf("%d von %d freigegebenen Routen in der Routentabelle", allowed, len(serviceRoutes))
	}
	if code := do(http.MethodGet, "/api/v1/playout/channels/ch2/as-run", token); code != http.StatusForbidden {
		t.Errorf("fremder Kanal → %d", code)
	}
	if code := do(http.MethodGet, "/api/v1/playout/channels/ch1/as-run", token+"x"); code != http.StatusUnauthorized {
		t.Errorf("falscher Token → %d", code)
	}
}
