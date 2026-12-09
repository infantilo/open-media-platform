package foreignstate

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStateMapsToConfigExportImport(t *testing.T) {
	var imported string
	fn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/config/export":
			_, _ = w.Write([]byte(`{"version":1,"channels":[{"gain":1.5}]}`))
		case "/api/v1/config/import":
			b, _ := io.ReadAll(r.Body)
			imported = string(b)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fn.Close()
	port := fn.Listener.Addr().(interface{ String() string }).String()
	port = port[strings.LastIndex(port, ":")+1:]
	var p int
	for _, c := range port {
		p = p*10 + int(c-'0')
	}
	s := &Service{Ports: func() []int { return []int{p} }, client: http.DefaultClient}
	front := httptest.NewServer(s)
	defer front.Close()

	resp, err := http.Get(front.URL + "/" + port + "/state")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(b) != `{"state":{"version":1,"channels":[{"gain":1.5}]}}` {
		t.Fatalf("GET: %d %s", resp.StatusCode, b)
	}
	resp, _ = http.Post(front.URL+"/"+port+"/state", "application/json", strings.NewReader(`{"state":{"version":1,"x":2}}`))
	if resp.StatusCode != 200 || imported != `{"version":1,"x":2}` {
		t.Fatalf("POST: %d %q", resp.StatusCode, imported)
	}
	// unbekannter Port, falscher Pfad, falsche Form: nie weiterleiten
	for _, u := range []string{"/1/state", "/" + port + "/other", "/abc/state"} {
		if r, _ := http.Get(front.URL + u); r.StatusCode != 404 {
			t.Errorf("%s: %d", u, r.StatusCode)
		}
	}
	if r, _ := http.Post(front.URL+"/"+port+"/state", "application/json", strings.NewReader(`{}`)); r.StatusCode != 400 {
		t.Errorf("leerer Zustand: %d", r.StatusCode)
	}
}

func TestStripRoutes(t *testing.T) {
	got := string(stripRoutes([]byte(`{"version":"1","routes":[{"sender_id":"x"}],"settings":{}}`)))
	if strings.Contains(got, "routes") || !strings.Contains(got, "settings") {
		t.Fatalf("got %s", got)
	}
	if in := `{"a":1}`; string(stripRoutes([]byte(in))) != in {
		t.Fatal("document without routes must stay unchanged")
	}
}
