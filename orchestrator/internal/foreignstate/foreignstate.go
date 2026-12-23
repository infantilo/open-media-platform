// Package foreignstate bildet den Node-Zustandsweg (`GET`/`POST /state`) für Fremdfunktionen ab (Katalogfeld foreign, z. B. mxl-stack).
//
// Snapshots, Workflow-Stop/Start und Instanz-Umzug sichern und stellen den Zustand eines Nodes über `<API-Adresse>/state` wieder her. Fremdfunktionen
// haben diese Route nicht, bieten aber `GET /api/v1/config/export` und `POST /api/v1/config/import` an (Bedienzustand ohne Ports, Registry, Seed).
// Der kleine Dienst hier hört nur auf 127.0.0.1, übersetzt zwischen beiden und kennt nur Adressen laufender Fremdinstanzen (kein Weg zu anderen Adressen).
// Die Registry-Sicht setzt für Fremd-Nodes seine Adresse als API-Adresse (registry.Client.SetAPIBaseResolver).
package foreignstate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// maxState begrenzt den Zustand (Bibliotheken von Presets/Playlists sind klein; Medien gehören nicht dazu).
const maxState = 8 << 20

// Service übersetzt /state in config/export bzw. config/import.
type Service struct {
	// Targets liefert "host:port" der laufenden Fremdinstanzen (lokal 127.0.0.1).
	Targets func() []string
	client  *http.Client
	base    string
}

// New startet den Dienst auf 127.0.0.1 (freier Port) und liefert ihn samt Basisadresse.
func New(targets func() []string) (*Service, error) {
	s := &Service{Targets: targets, client: &http.Client{Timeout: 10 * time.Second}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("foreignstate: listen: %w", err)
	}
	s.base = "http://" + ln.Addr().String()
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return s, nil
}

// BaseURL für den Fremd-Node unter target ("host:port"; die Registry-Sicht hängt `/state` an).
func (s *Service) BaseURL(target string) string { return s.base + "/" + target }

func (s *Service) known(target string) bool {
	for _, t := range s.Targets() {
		if t == target {
			return true
		}
	}
	return false
}

// ServeHTTP: `/<host:port>/state`; GET → {"state": <Export>}, POST {"state": <Export>} → Import.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) != 2 || parts[1] != "state" {
		http.NotFound(w, r)
		return
	}
	if !s.known(parts[0]) {
		http.NotFound(w, r)
		return
	}
	target := "http://" + parts[0] + "/api/v1/config/"
	switch r.Method {
	case http.MethodGet:
		resp, err := s.client.Get(target + "export")
		if err != nil {
			http.Error(w, "function not reachable", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxState+1))
		if err != nil || len(body) > maxState || resp.StatusCode != http.StatusOK || !json.Valid(body) {
			http.Error(w, "function has no usable export", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"state":`))
		_, _ = w.Write(stripRoutes(body))
		_, _ = w.Write([]byte(`}`))
	case http.MethodPost:
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxState+1))
		var in struct {
			State json.RawMessage `json:"state"`
		}
		if err != nil || len(raw) > maxState || json.Unmarshal(raw, &in) != nil || len(in.State) == 0 {
			http.Error(w, `body must be {"state": …}`, http.StatusBadRequest)
			return
		}
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, target+"import", bytes.NewReader(stripRoutes(in.State)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.client.Do(req)
		if err != nil {
			http.Error(w, "function not reachable", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			http.Error(w, fmt.Sprintf("import refused (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg))), http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// stripRoutes entfernt "routes" (Verbindungen Empfänger↔Sender samt MXL-Flow-ID) aus dem Zustand: Verbindungen gehören dem
// Orchestrator (Graph/Workflow). Ein gespeicherter Stand würde nach einem Neustart die alte Flow-ID des Senders wieder
// einspielen und die frisch gesetzte Verbindung überschreiben (Kanal bliebe auf "waiting").
func stripRoutes(doc []byte) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(doc, &m) != nil {
		return doc
	}
	if _, ok := m["routes"]; !ok {
		return doc
	}
	delete(m, "routes")
	out, err := json.Marshal(m)
	if err != nil {
		return doc
	}
	return out
}
