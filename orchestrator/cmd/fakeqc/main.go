// Command fakeqc ist eine Attrappe einer Dateiprüfung: ein kleines Testprogramm (kein Produkt), das den Diensttyp `qc` mit **eigenen**
// Namen und Pfaden erfüllt (docs/contracts/CONTRACT-QC.md §1). Es prüft nichts: je Auftrag meldet es zwei Zustandsabfragen lang „läuft“,
// danach ein Ergebnis — „fail“, wenn der Dateiname „fail“ enthält, sonst „pass“.
//
//	OMP_SERVICE_TOKEN=geheim go run ./cmd/fakeqc -addr 127.0.0.1:9462
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
)

const (
	serviceName = "fake-pruefdienst"
	basePath    = "/api/v7"
	tokenHeader = "X-OMP-Service-Token"
)

func manifest() map[string]any {
	use := serviceName + ".use"
	l := func(de, en string) map[string]string { return map[string]string{"de": de, "en": en} }
	route := func(method, path, role string) map[string]any {
		return map[string]any{"method": method, "path": path, "role": role, "features": []string{use}}
	}
	return map[string]any{
		"name": serviceName, "kind": "qc", "version": 1, "base": basePath,
		"features": []map[string]any{{"id": use, "label": l("Attrappe nutzen", "Use dummy"), "description": l("Prüfaufträge", "Check jobs")}},
		"routes": []map[string]any{
			route("POST", "/pruefungen", "qc.start"),
			route("GET", "/pruefungen/{id}", "qc.status"),
			route("DELETE", "/pruefungen/{id}", "qc.cancel"),
		},
	}
}

type job struct {
	file      string
	polls     int
	cancelled bool
}

func newHandler(token string) http.Handler {
	var mu sync.Mutex
	jobs := map[string]*job{}
	mux := http.NewServeMux()
	js := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if token == "" || r.Header.Get(tokenHeader) != token {
				js(w, http.StatusUnauthorized, map[string]any{"error": "Dienst-Token fehlt"})
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /service.json", func(w http.ResponseWriter, _ *http.Request) { js(w, 200, manifest()) })
	mux.HandleFunc("POST "+basePath+"/pruefungen", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			File string `json:"file"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil || in.File == "" {
			js(w, 400, map[string]any{"error": "file fehlt"})
			return
		}
		mu.Lock()
		id := fmt.Sprintf("p%d", len(jobs)+1)
		jobs[id] = &job{file: in.File}
		mu.Unlock()
		js(w, 202, map[string]any{"id": id})
	}))
	mux.HandleFunc("GET "+basePath+"/pruefungen/{id}", guard(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		j := jobs[r.PathValue("id")]
		if j == nil {
			js(w, 404, map[string]any{"error": "unbekannt"})
			return
		}
		if j.cancelled {
			js(w, 200, map[string]any{"state": "cancelled"})
			return
		}
		j.polls++
		if j.polls < 3 {
			js(w, 200, map[string]any{"state": "running", "phase": "analyse", "percent": j.polls * 40})
			return
		}
		overall, status, sev := "pass", "pass", "info"
		if strings.Contains(j.file, "fail") {
			overall, status, sev = "fail", "fail", "major"
		}
		js(w, 200, map[string]any{"state": "done", "result": map[string]any{
			"overall": overall, "tools": map[string]string{"fake": "1"},
			"findings": []map[string]any{{"checkId": "fake.check", "category": "content", "status": status, "severity": sev, "message": "Attrappe", "tool": "fake", "toolVersion": "1"}},
		}})
	}))
	mux.HandleFunc("DELETE "+basePath+"/pruefungen/{id}", guard(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if j := jobs[r.PathValue("id")]; j != nil {
			j.cancelled = true
		}
		js(w, 200, map[string]any{"ok": true})
	}))
	return mux
}

func main() {
	addr := flag.String("addr", "127.0.0.1:9462", "Adresse")
	flag.Parse()
	token := os.Getenv("OMP_SERVICE_TOKEN")
	if token == "" {
		log.Fatal("OMP_SERVICE_TOKEN fehlt")
	}
	log.Printf("fakeqc auf %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, newHandler(token)))
}
