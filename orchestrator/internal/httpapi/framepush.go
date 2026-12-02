package httpapi

// Bild-Push an den Browser (`GET /api/v1/nodes/<id>/stream/<name>/ws`, docs/decisions.md 2026-12-02): statt dass jede Ansicht im
// Takt pollt (halbe Abfrageperiode plus Cache als Zusatzlatenz), holt der Orchestrator je Quelle GENAU EINMAL jedes neue Bild ab
// (`?after=<seq>`, der Node antwortet, sobald es fertig ist) und verteilt es an alle Betrachter. Nachricht binär = ein JPEG, Text
// "noframe" = zurzeit kein Bild. Der Browser quittiert jedes angezeigte Bild mit einer beliebigen Nachricht; ohne Quittung sind
// höchstens pushWindow Bilder unterwegs, danach wird übersprungen — ein langsamer Betrachter sieht weniger, aber nie alte Bilder.
// `?fps=<n>` begrenzt die Rate je Betrachter (kleine Kacheln brauchen nicht jedes Bild); gesendet wird dann stets das neueste.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeauth"
)

const (
	pushWindow = 2
	pushRetry  = 500 * time.Millisecond
	// Mindestabstand für Nodes ohne X-Frame-Seq (älterer Stand): sonst liefe der Abruf ungebremst.
	pushLegacyPause = 40 * time.Millisecond
	pushWriteLimit  = 5 * time.Second
)

// framePump: ein Abruf je Node+Stream, solange mindestens ein Betrachter verbunden ist.
type framePump struct {
	mu      sync.Mutex
	version uint64
	frame   []byte        // nil = kein Bild
	changed chan struct{} // wird bei jedem neuen Stand geschlossen und ersetzt
	viewers int
	cancel  context.CancelFunc
}

func (p *framePump) set(frame []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if frame == nil && p.frame == nil && p.version > 0 {
		return
	}
	p.version++
	p.frame = frame
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *framePump) get() (uint64, []byte, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.version, p.frame, p.changed
}

type framePumps struct {
	mu     sync.Mutex
	pumps  map[string]*framePump
	nodes  NodeLister
	client *http.Client
}

func (h *framePumps) join(nodeID, name string) (*framePump, func()) {
	key := nodeID + "\x00" + name
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.pumps[key]
	if p == nil {
		ctx, cancel := context.WithCancel(context.Background())
		p = &framePump{changed: make(chan struct{}), cancel: cancel}
		h.pumps[key] = p
		go h.run(ctx, p, nodeID, name)
	}
	p.viewers++
	return p, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		p.viewers--
		if p.viewers == 0 {
			p.cancel()
			delete(h.pumps, key)
		}
	}
}

func (h *framePumps) run(ctx context.Context, p *framePump, nodeID, name string) {
	var streamURL, apiBase, seq string
	for ctx.Err() == nil {
		node, ok := h.nodes.Get(nodeID)
		var err error
		if !ok || node.APIBaseURL == "" {
			err = errors.New("unknown node")
		} else if streamURL == "" || apiBase != node.APIBaseURL {
			apiBase, seq = node.APIBaseURL, ""
			streamURL, err = h.resolve(ctx, apiBase, name)
		}
		var frame []byte
		var next string
		if err == nil {
			frame, next, err = h.fetch(ctx, apiBase, streamURL, seq)
		}
		pause := time.Duration(0)
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, errNoFrame):
			p.set(nil)
			seq, pause = next, pushLegacyPause
			if next == "" {
				pause = pushRetry
			}
		case err != nil:
			p.set(nil)
			streamURL, pause = "", pushRetry
		case next == "":
			p.set(frame)
			pause = pushLegacyPause
		case next != seq:
			p.set(frame)
			seq = next
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

func (h *framePumps) resolve(ctx context.Context, apiBase, name string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/params/"+url.PathEscape(name), nil)
	if err != nil {
		return "", err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var parsed struct {
		Value string `json:"value"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&parsed) != nil || parsed.Value == "" {
		return "", errors.New("stream not available")
	}
	// Gleiche SSRF-Grenze wie beim Stream-Proxy (Audit 2026-10-23 H1).
	if !streamURLAllowed(apiBase, parsed.Value) {
		return "", errors.New("stream url not on the node's own host")
	}
	return parsed.Value, nil
}

var errNoFrame = errors.New("no frame")

func (h *framePumps) fetch(ctx context.Context, apiBase, streamURL, seq string) ([]byte, string, error) {
	u, err := url.Parse(streamURL)
	if err != nil {
		return nil, "", err
	}
	if seq != "" {
		u.RawQuery = "after=" + seq
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	nodeauth.Attach(req, apiBase)
	// Neue Verbindung je Bild: auf einer wiederverwendeten staut Nagle + verzögertes ACK beim Node (tiny_http) die Antwort.
	req.Close = true
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	next := resp.Header.Get("X-Frame-Seq")
	if _, err := strconv.ParseUint(next, 10, 64); err != nil {
		next = ""
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		return nil, next, errNoFrame
	}
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		return nil, "", errors.New("not an image stream")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, frameMaxBytes+1))
	if err != nil || len(body) > frameMaxBytes {
		return nil, "", errors.New("frame read failed")
	}
	return body, next, nil
}

// hijackable reicht Hijack durch die Middleware-Writer (Unwrap) an die Verbindung weiter.
type hijackable struct{ http.ResponseWriter }

func (h hijackable) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(h.ResponseWriter).Hijack()
}

// sameOrigin: ein WebSocket unterliegt nicht der Same-Origin-Policy, das Sitzungs-Cookie ginge von fremden Seiten gleicher Site mit.
// Ohne Origin-Header (kein Browser) zulässig, wie cookieRequestAllowed.
func sameOrigin(_ *websocket.Config, r *http.Request) error {
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return errors.New("foreign origin")
		}
	}
	return nil
}

func handleNodeFramePush(nodes NodeLister, client *http.Client) http.HandlerFunc {
	if client == nil {
		client = http.DefaultClient
	}
	hub := &framePumps{pumps: map[string]*framePump{}, nodes: nodes, client: client}
	return func(w http.ResponseWriter, r *http.Request) {
		id, name := r.PathValue("id"), r.PathValue("name")
		if _, ok := nodes.Get(id); !ok {
			http.Error(w, "unknown node", http.StatusNotFound)
			return
		}
		var gap time.Duration
		if fps, err := strconv.Atoi(r.URL.Query().Get("fps")); err == nil && fps > 0 && fps <= 100 {
			gap = time.Second / time.Duration(fps)
		}
		websocket.Server{Handshake: sameOrigin, Handler: func(ws *websocket.Conn) {
			pump, leave := hub.join(id, name)
			defer leave()
			servePush(ws, pump, gap)
		}}.ServeHTTP(hijackable{w}, r)
	}
}

func servePush(ws *websocket.Conn, pump *framePump, gap time.Duration) {
	ws.MaxPayloadBytes = 64
	// Der Server-Lesetimeout/Schreibtimeout gilt nach dem Hijack nicht mehr weiter.
	_ = ws.SetDeadline(time.Time{})
	acks := make(chan struct{}, pushWindow)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		var msg []byte
		for websocket.Message.Receive(ws, &msg) == nil {
			select {
			case acks <- struct{}{}:
			default:
			}
		}
	}()
	credit, sent := pushWindow, uint64(0)
	due := time.Now() // frühester Zeitpunkt des nächsten Bildes bei begrenzter Rate (nie die Nullzeit: time.Until liefe über)
	for {
		version, frame, changed := pump.get()
		// Etwas Nachsicht, sonst fällt bei Quellrate = Vielfaches der Höchstrate durch Jitter jedes zweite Mal ein Bild zu viel weg.
		wait := time.Until(due) - gap/8
		if version != sent && (frame == nil || (credit > 0 && wait <= 0)) {
			_ = ws.SetWriteDeadline(time.Now().Add(pushWriteLimit))
			var err error
			if frame == nil {
				err = websocket.Message.Send(ws, "noframe")
			} else {
				err = websocket.Message.Send(ws, frame)
				credit--
				if now := time.Now(); due.Add(gap).After(now) {
					due = due.Add(gap)
				} else {
					due = now.Add(gap)
				}
			}
			if err != nil {
				return
			}
			sent = version
			continue
		}
		var later <-chan time.Time
		if version != sent && credit > 0 && wait > 0 {
			later = time.After(wait)
		}
		select {
		case <-later:
		case <-changed:
		case <-acks:
			credit = min(credit+1, pushWindow)
		case <-gone:
			return
		}
	}
}
