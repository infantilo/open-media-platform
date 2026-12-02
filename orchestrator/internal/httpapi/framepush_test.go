package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

func TestFramePush(t *testing.T) {
	var seq atomic.Int64
	var node *httptest.Server
	node = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/params/previewUrl" {
			_, _ = w.Write([]byte(`{"value":"` + node.URL + `/preview"}`))
			return
		}
		time.Sleep(5 * time.Millisecond)
		n := strconv.FormatInt(seq.Add(1), 10)
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("X-Frame-Seq", n)
		_, _ = w.Write([]byte("frame" + n))
	}))
	defer node.Close()

	h := handleNodeFramePush(fakeNodeLister{nodes: []registry.NodeView{{ID: "n1", APIBaseURL: node.URL}}}, nil)
	mux := http.NewServeMux()
	// Mit Middleware-Wrappern davor: Hijack muss durch Unwrap hindurch gehen.
	mux.HandleFunc("GET /api/v1/nodes/{id}/stream/{name}/ws", func(w http.ResponseWriter, r *http.Request) {
		h(&statusRecorder{ResponseWriter: &l10nWriter{ResponseWriter: w}}, r)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/nodes/n1/stream/previewUrl/ws"

	if ws, err := websocket.Dial(url, "", "http://evil.example"); err == nil {
		ws.Close()
		t.Fatal("fremder Origin angenommen")
	}
	ws, err := websocket.Dial(url, "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	receive := func() (string, error) {
		_ = ws.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		var b []byte
		err := websocket.Message.Receive(ws, &b)
		return string(b), err
	}
	for i := 0; i < pushWindow; i++ {
		if m, err := receive(); err != nil || !strings.HasPrefix(m, "frame") {
			t.Fatalf("Bild %d: %q %v", i, m, err)
		}
	}
	if m, err := receive(); err == nil {
		t.Fatalf("ohne Quittung weiter gesendet: %q", m)
	}
	before := seq.Load()
	if err := websocket.Message.Send(ws, "1"); err != nil {
		t.Fatal(err)
	}
	m, err := receive()
	n, _ := strconv.ParseInt(strings.TrimPrefix(m, "frame"), 10, 64)
	if err != nil || n < before-1 {
		t.Fatalf("nach Quittung kein aktuelles Bild: %q (Stand %d) %v", m, before, err)
	}
}

func TestFramePushRate(t *testing.T) {
	pump := &framePump{changed: make(chan struct{})}
	srv := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) { servePush(ws, pump, 100*time.Millisecond) }))
	defer srv.Close()
	ws, err := websocket.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				pump.set([]byte(strconv.Itoa(i)))
			}
		}
	}()
	end := time.Now().Add(500 * time.Millisecond)
	n := 0
	for time.Now().Before(end) {
		var b []byte
		if err := websocket.Message.Receive(ws, &b); err != nil {
			t.Fatal(err)
		}
		n++
		_ = websocket.Message.Send(ws, "1")
	}
	if n < 4 || n > 7 {
		t.Fatalf("%d Bilder in 500 ms bei 10/s", n)
	}
}
