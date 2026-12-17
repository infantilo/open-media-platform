// Command fakeintercom ist eine Attrappe eines Intercoms: ein kleines Testprogramm (kein Produkt), das den Diensttyp `intercom`
// mit **eigenen** Namen, Pfaden und Beschriftungen erfüllt. Es beweist, dass der Vertrag (docs/contracts/CONTRACT-INTERCOM.md) nicht
// an unsere Implementierung gebunden ist: `serviceconformance` muss gegen die Attrappe bestehen, und Plattform-Teile müssen sie
// über Typ und Rolle finden, nie über den Namen. Es macht keinen Ton.
//
//	OMP_SERVICE_TOKEN=geheim go run ./cmd/fakeintercom -addr 127.0.0.1:9461
package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
)

const (
	serviceName = "fake-sprechanlage"
	basePath    = "/api/v9"
	tokenHeader = "X-OMP-Service-Token"
)

// manifest: eigene Pfade (`/stationen`, `/zustand` …), eigene Rechte `fake-sprechanlage.*`.
func manifest() map[string]any {
	use, admin := serviceName+".use", serviceName+".admin"
	l := func(de, en string) map[string]string { return map[string]string{"de": de, "en": en} }
	route := func(method, path, role string, feats ...string) map[string]any {
		return map[string]any{"method": method, "path": path, "role": role, "features": feats}
	}
	return map[string]any{
		"name": serviceName, "kind": "intercom", "version": 1, "base": basePath,
		"features": []map[string]any{
			{"id": use, "label": l("Attrappe nutzen", "Use dummy"), "description": l("Attrappe bedienen", "Operate the dummy")},
			{"id": admin, "label": l("Attrappe verwalten", "Manage dummy"), "description": l("Attrappe einrichten", "Configure the dummy")},
		},
		"routes": []map[string]any{
			route("GET", "/stationen", "panels", use, admin),
			route("GET", "/zustand", "status", use, admin),
			route("GET", "/leitungen", "channels", use, admin),
			route("POST", "/rueckwege", "event.return.create", use, admin),
			route("DELETE", "/rueckwege/{id}", "event.return.delete", use, admin),
			route("POST", "/hinweise", "panel.notice", use, admin),
		},
		"tiles": []map[string]any{{"id": "dummy", "label": l("Attrappe", "Dummy"), "needs": []string{use}, "element": "omp-fake-sprechanlage-tile", "bundle": "ui.js"}},
	}
}

// newHandler baut den Dienst: ohne Dienst-Token (Header) antworten alle Dienst-Routen 401, nur /service.json ist offen.
func newHandler(token string) http.Handler {
	var mu sync.Mutex
	returns := map[string]int{} // key → ret_in
	next := 1
	mux := http.NewServeMux()
	js := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /service.json", func(w http.ResponseWriter, _ *http.Request) { js(w, 200, manifest()) })
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if token == "" || r.Header.Get(tokenHeader) != token {
				js(w, http.StatusUnauthorized, map[string]any{"error": "Dienst-Token fehlt"})
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET "+basePath+"/stationen", guard(func(w http.ResponseWriter, _ *http.Request) {
		js(w, 200, map[string]any{"panels": []map[string]any{{"party_id": 1, "name": "Station A", "url": "http://127.0.0.1/panel?token=x"}}})
	}))
	mux.HandleFunc("GET "+basePath+"/zustand", guard(func(w http.ResponseWriter, _ *http.Request) {
		js(w, 200, map[string]any{"parties": []map[string]any{{"id": 1, "name": "Station A", "online": true}}})
	}))
	mux.HandleFunc("GET "+basePath+"/leitungen", guard(func(w http.ResponseWriter, _ *http.Request) {
		js(w, 200, map[string]any{"channels": []map[string]any{{"id": 1, "name": "Regie", "kind": "party"}}})
	}))
	mux.HandleFunc("POST "+basePath+"/rueckwege", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key   string `json:"key"`
			Event string `json:"event"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in) != nil || in.Key == "" {
			js(w, 400, map[string]any{"error": "key fehlt"})
			return
		}
		mu.Lock()
		in1, ok := returns[in.Key]
		if !ok {
			in1 = next
			next++
			returns[in.Key] = in1
		}
		mu.Unlock()
		js(w, 201, map[string]any{"return": map[string]any{"key": in.Key, "event": in.Event, "ret_channel": 100 + in1, "ret_in": in1, "ret_out": in1}, "guest": nil})
	}))
	mux.HandleFunc("DELETE "+basePath+"/rueckwege/{id}", guard(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n := 0
		for k := range returns {
			if strings.HasPrefix(k, r.PathValue("id")+"/") {
				delete(returns, k)
				n++
			}
		}
		mu.Unlock()
		js(w, 200, map[string]any{"ok": true, "removed": n})
	}))
	mux.HandleFunc("POST "+basePath+"/hinweise", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in) != nil || strings.TrimSpace(in.Text) == "" || len(in.Text) > 200 {
			js(w, 400, map[string]any{"error": "Text 1–200 Zeichen"})
			return
		}
		js(w, 200, map[string]any{"ok": true, "delivered": 0})
	}))
	mux.HandleFunc("GET "+basePath+"/ui/ui.js", guard(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write([]byte("customElements.define('omp-fake-sprechanlage-tile', class extends HTMLElement {});\n"))
	}))
	// Alles andere (auch ohne Token): 404/401 wie vom Vertrag verlangt — unbekannte Routen sind 404, bekannte ohne Token 401.
	return mux
}

func main() {
	addr := flag.String("addr", "127.0.0.1:9461", "Adresse")
	flag.Parse()
	token := os.Getenv("OMP_SERVICE_TOKEN")
	if token == "" {
		log.Fatal("OMP_SERVICE_TOKEN fehlt")
	}
	log.Printf("fakeintercom auf %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, newHandler(token)))
}
