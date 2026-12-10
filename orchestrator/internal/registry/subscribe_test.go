package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

// Abo gegen eine nachgebildete Registry: Bestand, danach eine Löschung; leere Listen (die Registry schickt dann nichts)
// werden per HTTP bestätigt. Bei unterbrochenem Abo gilt das Abbild nicht mehr.
func TestSubscribeMirror(t *testing.T) {
	next := make(chan string)
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("POST /x-nmos/query/v1.3/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Path string `json:"resource_path"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusCreated)
		// Fremder Hostname wie bei einer Registry im Container; nur der Port zählt.
		_, port, _ := strings.Cut(strings.TrimPrefix(srv.URL, "http://"), ":")
		fmt.Fprintf(w, `{"ws_href":"ws://registry-intern:%s/ws%s"}`, port, body.Path)
	})
	mux.Handle("/ws/", websocket.Server{Handler: func(ws *websocket.Conn) {
		if ws.Request().URL.Path == "/ws/nodes" {
			_, _ = ws.Write([]byte(`{"grain":{"data":[{"path":"a","pre":{},"post":{"id":"a","version":"1:0"}},{"path":"b","pre":{},"post":{"id":"b","version":"2:0"}}]}}`))
			for msg := range next {
				if msg == "close" {
					return
				}
				_, _ = ws.Write([]byte(msg))
			}
			return
		}
		<-ws.Request().Context().Done()
	}})
	mux.HandleFunc("GET /x-nmos/query/v1.3/", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[]`) })
	srv = httptest.NewServer(mux)
	defer srv.Close()
	defer close(next)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := NewClient(srv.URL, nil)
	c.Subscribe(ctx)
	wait := func(what string, ok func() bool) {
		for end := time.Now().Add(6 * time.Second); !ok(); {
			if time.Now().After(end) {
				t.Fatalf("nicht erreicht: %s", what)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	ids := func() string {
		raw, ok := c.mirror.list("nodes")
		if !ok {
			return "-"
		}
		var l []struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(raw, &l)
		out := ""
		for _, n := range l {
			out += n.ID
		}
		return out
	}
	wait("alle Listen aus dem Abo", c.Subscribed)
	if got := ids(); got != "ba" {
		t.Fatalf("Bestand (neueste zuerst): %q", got)
	}
	next <- `{"grain":{"data":[{"path":"b","pre":{"id":"b"}}]}}`
	wait("Löschung", func() bool { return ids() == "a" })
	next <- "close"
	wait("Abbild nach Abbruch verworfen", func() bool { return ids() != "a" })
}
