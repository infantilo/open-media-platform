package registry

// Abo statt Abfrage (IS-04 Query API, WebSocket-Subscriptions): die Registry schickt einmal den Bestand und danach nur
// Änderungen. Daraus entsteht ein lokales Abbild, aus dem getJSON die Sammellisten bedient. Bei 500 Nodes kostete jeder
// Vollabruf die Registry rund 1,5 s Rechenzeit (Messung 2026-12-10). Ist das Abbild einer Liste nicht verlässlich
// (Verbindung weg, Registry ohne Abos), wird sie wie bisher per HTTP geholt.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

var subscribedResources = []string{"nodes", "devices", "senders", "receivers", "flows", "sources"}

const (
	// resyncAfter: spätestens dann wird neu abonniert und damit der ganze Bestand frisch geholt (Netz gegen verlorene
	// Meldungen und unbemerkt tote Verbindungen).
	resyncAfter = 5 * time.Minute
	// settleAfter: kommt bis dahin nichts, wird per HTTP nachgesehen, ob die Liste leer ist (dann schickt die Registry nie etwas).
	settleAfter = 2 * time.Second
	maxBackoff  = 30 * time.Second
)

type mirror struct {
	mu      sync.Mutex
	lists   map[string]*mirrorList
	changed chan struct{}
}

type mirrorList struct {
	live      bool
	items     map[string]mirrorItem
	assembled []byte // nil = nach einer Änderung neu zusammensetzen
}

type mirrorItem struct {
	raw       json.RawMessage
	sec, nsec int64
}

func newMirrorItem(raw json.RawMessage) mirrorItem {
	var v struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(raw, &v)
	s, n, _ := strings.Cut(v.Version, ":")
	it := mirrorItem{raw: raw}
	it.sec, _ = strconv.ParseInt(s, 10, 64)
	it.nsec, _ = strconv.ParseInt(n, 10, 64)
	return it
}

type grainEvent struct {
	Path string          `json:"path"`
	Post json.RawMessage `json:"post"`
}

func (m *mirror) signal() {
	select {
	case m.changed <- struct{}{}:
	default:
	}
}

// apply übernimmt Meldungen. replace = erste Meldung eines Abos: sie ersetzt den alten Bestand.
func (m *mirror) apply(resource string, events []grainEvent, replace bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lists[resource]
	if replace || l.items == nil {
		l.items = make(map[string]mirrorItem, len(events))
	}
	for _, e := range events {
		id := e.Path[strings.LastIndex(e.Path, "/")+1:]
		if len(e.Post) == 0 || string(e.Post) == "null" {
			delete(l.items, id)
			continue
		}
		l.items[id] = newMirrorItem(e.Post)
	}
	l.live, l.assembled = true, nil
	m.signal()
}

func (m *mirror) drop(resource string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lists[resource]
	l.live, l.items, l.assembled = false, nil, nil
}

// list liefert die Sammelliste als JSON, wie die Query-API zuletzt Geändertes zuerst.
func (m *mirror) list(resource string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lists[resource]
	if l == nil || !l.live {
		return nil, false
	}
	if l.assembled == nil {
		ids := make([]string, 0, len(l.items))
		for id := range l.items {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool {
			a, b := l.items[ids[i]], l.items[ids[j]]
			if a.sec != b.sec {
				return a.sec > b.sec
			}
			if a.nsec != b.nsec {
				return a.nsec > b.nsec
			}
			return ids[i] < ids[j]
		})
		var buf bytes.Buffer
		buf.WriteByte('[')
		for i, id := range ids {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.Write(l.items[id].raw)
		}
		buf.WriteByte(']')
		l.assembled = buf.Bytes()
	}
	return l.assembled, true
}

// Subscribe hält bis zum Ende von ctx je Sammelliste ein Abo. Vor dem ersten FetchSnapshot nebenläufiger Aufrufer
// aufrufen (setzt das Abbild ohne Sperre).
func (c *Client) Subscribe(ctx context.Context) {
	m := &mirror{lists: map[string]*mirrorList{}, changed: make(chan struct{}, 1)}
	for _, r := range subscribedResources {
		m.lists[r] = &mirrorList{}
	}
	c.mirror = m
	for _, r := range subscribedResources {
		go c.follow(ctx, r)
	}
}

// Changed meldet Änderungen im Abbild (nil ohne Subscribe).
func (c *Client) Changed() <-chan struct{} {
	if c.mirror == nil {
		return nil
	}
	return c.mirror.changed
}

// Subscribed: werden alle Listen gerade aus dem Abo bedient?
func (c *Client) Subscribed() bool {
	if c.mirror == nil {
		return false
	}
	c.mirror.mu.Lock()
	defer c.mirror.mu.Unlock()
	for _, l := range c.mirror.lists {
		if !l.live {
			return false
		}
	}
	return true
}

func (c *Client) follow(ctx context.Context, resource string) {
	backoff := time.Second
	logged := false
	for ctx.Err() == nil {
		started := time.Now()
		err := c.followOnce(ctx, resource)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errResync) {
			backoff, logged = time.Second, false
			continue // der alte Bestand gilt, bis der neue da ist
		}
		c.mirror.drop(resource)
		if time.Since(started) > time.Minute {
			backoff, logged = time.Second, false
		}
		if !logged {
			slog.Warn("Registry-Abo unterbrochen, frage bis zur Wiederverbindung per HTTP ab", "resource", resource, "error", err)
			logged = true
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, maxBackoff)
	}
}

var errResync = errors.New("Neuabgleich fällig")

func (c *Client) followOnce(ctx context.Context, resource string) error {
	ws, err := c.dialSubscription(ctx, resource)
	if err != nil {
		return err
	}
	defer ws.Close()
	if err := ws.SetReadDeadline(time.Now().Add(resyncAfter)); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()

	var mu sync.Mutex
	received := false
	settle := time.AfterFunc(settleAfter, func() {
		items, _, _, err := c.getPage(ctx, c.baseURL+"/x-nmos/query/v1.3/"+resource+"?paging.limit=1")
		mu.Lock()
		defer mu.Unlock()
		if err == nil && len(items) == 0 && !received {
			c.mirror.apply(resource, nil, true)
		}
	})
	defer settle.Stop()

	dec := json.NewDecoder(ws)
	first := true
	for {
		var msg struct {
			Grain struct {
				Data []grainEvent `json:"data"`
			} `json:"grain"`
		}
		if err := dec.Decode(&msg); err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				return errResync
			}
			return err
		}
		mu.Lock()
		// Kam die erste Meldung erst nach der Leer-Bestätigung, ist sie eine Änderung auf der leeren Liste.
		c.mirror.apply(resource, msg.Grain.Data, first)
		received, first = true, false
		mu.Unlock()
	}
}

func (c *Client) dialSubscription(ctx context.Context, resource string) (*websocket.Conn, error) {
	base, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{"max_update_rate_ms": 100, "persist": false,
		"secure": base.Scheme == "https", "resource_path": "/" + resource, "params": map[string]any{}})
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.baseURL+"/x-nmos/query/v1.3/subscriptions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("Abo anlegen: Status %d", resp.StatusCode)
	}
	var sub struct {
		Href string `json:"ws_href"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&sub); err != nil {
		return nil, err
	}
	href, err := url.Parse(sub.Href)
	if err != nil {
		return nil, err
	}
	// Die Registry nennt sich selbst oft mit einem Namen, den nur sie kennt (Container) — erreichbar ist sie unter
	// dem konfigurierten Namen, nur der WebSocket-Port kommt aus der Antwort.
	href.Host = net.JoinHostPort(base.Hostname(), href.Port())
	config, err := websocket.NewConfig(href.String(), c.baseURL)
	if err != nil {
		return nil, err
	}
	config.Dialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second}
	if t, ok := c.httpClient.Transport.(*http.Transport); ok && t.TLSClientConfig != nil {
		config.TlsConfig = t.TLSClientConfig.Clone()
	}
	return config.DialContext(ctx)
}
