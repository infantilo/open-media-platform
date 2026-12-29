package httpapi

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/leaderroute"
)

// Kap. 149: Anfragen laufen auf dem Leader. Den Ablauf mit echtem Raft prüft tools/cluster-drill.

type gwCluster struct {
	ClusterService
	mu     sync.Mutex
	leader bool
	addr   string
}

func (c *gwCluster) IsLeader() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.leader }
func (c *gwCluster) LeaderHTTPAddr() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.addr, c.addr != ""
}
func (c *gwCluster) set(leader bool, addr string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.leader, c.addr = leader, addr
}

type gwInstances struct {
	LauncherService
	local   map[string]bool
	foreign []launcher.Instance
}

func (i gwInstances) Get(id string) (launcher.Instance, bool) {
	return launcher.Instance{ID: id}, i.local[id]
}
func (i gwInstances) ForeignLocals() []launcher.Instance { return i.foreign }

// member startet ein Mitglied, dessen Antwort sagt, wer die Anfrage mit welcher Aufrufer-Adresse ausgeführt hat.
func member(t *testing.T, name, key string, c *gwCluster, insts LauncherService) (*httptest.Server, *leaderGateway) {
	gw := &leaderGateway{cluster: c, insts: insts, now: time.Now, watch: 5 * time.Millisecond}
	gw.next = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, name+" "+clientIP(r)+" "+r.Host+" "+string(body))
		if r.URL.Path == "/api/v1/events" {
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	})
	srv := httptest.NewServer(gw)
	gw.cfg = LeaderForwarding{Key: key, SelfURL: srv.URL}
	t.Cleanup(srv.Close)
	return srv, gw
}

func gwCall(t *testing.T, method, url, body string, header ...string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func TestLeaderGateForwardsToLeaderWithCallerAddress(t *testing.T) {
	lc, fc := &gwCluster{leader: true}, &gwCluster{}
	leader, _ := member(t, "leader", "k", lc, nil)
	follower, _ := member(t, "follower", "k", fc, nil)
	fc.set(false, leader.URL)

	_, got, _ := gwCall(t, "POST", follower.URL+"/api/v1/workflows/w/start", "x")
	want := "leader 127.0.0.1 " + strings.TrimPrefix(follower.URL, "http://") + " x"
	if got != want {
		t.Errorf("forwarded = %q, want %q", got, want)
	}
	if _, got, _ := gwCall(t, "GET", follower.URL+"/api/v1/version", ""); !strings.HasPrefix(got, "follower ") {
		t.Errorf("member route answered by %q", got)
	}
}

func TestLeaderGateWithoutLeader(t *testing.T) {
	follower, _ := member(t, "follower", "k", &gwCluster{}, nil)
	code, _, h := gwCall(t, "POST", follower.URL+"/api/v1/workflows/w/start", "")
	if code != http.StatusServiceUnavailable || h.Get("Retry-After") == "" {
		t.Errorf("write without leader = %d, Retry-After %q", code, h.Get("Retry-After"))
	}
	if code, got, h := gwCall(t, "GET", follower.URL+"/api/v1/workflows", ""); code != 200 || h.Get(HeaderStale) != "1" || !strings.HasPrefix(got, "follower") {
		t.Errorf("read without leader = %d %q stale=%q", code, got, h.Get(HeaderStale))
	}
	if code, _, _ := gwCall(t, "POST", follower.URL+"/api/v1/auth/login", ""); code != 200 {
		t.Errorf("login without leader = %d, want 200", code)
	}
}

func TestLeaderGateForwardsOnlyOnceAndIgnoresForgedHeaders(t *testing.T) {
	a, b := &gwCluster{}, &gwCluster{}
	first, _ := member(t, "a", "k", a, nil)
	second, _ := member(t, "b", "k", b, nil)
	a.set(false, second.URL)
	b.set(false, first.URL) // Führung gerade im Wechsel: beide zeigen aufeinander
	if code, _, _ := gwCall(t, "POST", first.URL+"/api/v1/workflows/w/start", ""); code != http.StatusServiceUnavailable {
		t.Errorf("loop = %d, want 503", code)
	}
	// Gefälschte Kopfzeile: weder lokale Ausführung eines Schreibens noch eine fremde Aufrufer-Adresse.
	forged := "9999999999.1.abc"
	if code, _, _ := gwCall(t, "POST", first.URL+"/api/v1/workflows/w/start", "", hdrForward, forged); code != http.StatusServiceUnavailable {
		t.Errorf("forged direct header = %d, want 503", code)
	}
	l := &gwCluster{leader: true}
	leader, _ := member(t, "leader", "k", l, nil)
	if _, got, _ := gwCall(t, "POST", leader.URL+"/api/v1/x", "", hdrForward, forged, hdrClient, "10.9.9.9"); !strings.HasPrefix(got, "leader 127.0.0.1 ") {
		t.Errorf("forged client address accepted: %q", got)
	}
}

func TestLeaderGateSendsForeignLocalInstanceToItsMember(t *testing.T) {
	oc := &gwCluster{}
	owner, _ := member(t, "owner", "k", oc, gwInstances{local: map[string]bool{"i1": true}})
	lc := &gwCluster{leader: true}
	leader, _ := member(t, "leader", "k", lc, gwInstances{foreign: []launcher.Instance{{ID: "i1", Origin: owner.URL}}})
	oc.set(false, leader.URL)

	for _, url := range []string{leader.URL, owner.URL} {
		if _, got, _ := gwCall(t, "DELETE", url+"/api/v1/instances/i1", ""); !strings.HasPrefix(got, "owner ") {
			t.Errorf("DELETE via %s answered by %q, want owner", url, got)
		}
	}
}

func TestLeaderGateEndsEventStreamOnLeaderChange(t *testing.T) {
	lc, fc := &gwCluster{leader: true}, &gwCluster{}
	leader, _ := member(t, "leader", "k", lc, nil)
	follower, _ := member(t, "follower", "k", fc, nil)
	fc.set(false, leader.URL)

	done := make(chan string)
	go func() {
		res, err := http.Get(follower.URL + "/api/v1/events")
		if err != nil {
			done <- err.Error()
			return
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		done <- string(b)
	}()
	select {
	case got := <-done:
		t.Fatalf("stream ended early: %q", got)
	case <-time.After(100 * time.Millisecond):
	}
	fc.set(false, "http://127.0.0.1:1") // neuer Leader
	select {
	case got := <-done:
		if !strings.HasPrefix(got, "leader ") {
			t.Errorf("stream content = %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stream stayed open after leader change")
	}
}

type termCluster struct {
	gwCluster
	term uint64
}

func (c *termCluster) Term() uint64 { return c.term }

func TestLeaderGatePreparesOncePerTermBeforeChanging(t *testing.T) {
	c := &termCluster{gwCluster: gwCluster{leader: true}, term: 1}
	var runs int
	fail := true
	gw := &leaderGateway{cluster: c, now: time.Now, watch: time.Second, next: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		cfg: LeaderForwarding{Prepare: func() error {
			runs++
			if fail {
				return errors.New("db")
			}
			return nil
		}}}
	srv := httptest.NewServer(gw)
	defer srv.Close()
	if code, _, _ := gwCall(t, "POST", srv.URL+"/api/v1/x", ""); code != http.StatusServiceUnavailable {
		t.Errorf("unprepared write = %d, want 503", code)
	}
	fail = false
	for range 2 {
		gwCall(t, "POST", srv.URL+"/api/v1/x", "")
	}
	c.term = 2
	gwCall(t, "POST", srv.URL+"/api/v1/x", "")
	if runs != 3 {
		t.Errorf("Prepare ran %d times, want 3", runs)
	}
}

func TestRouteClasses(t *testing.T) {
	for path, want := range map[string]string{
		"/healthz": leaderroute.Member, "/": leaderroute.Member, "/api/v1/nodes/n/ui-grant": leaderroute.Member,
		"/api/v1/workflows": leaderroute.Leader, "/api/v1/events": leaderroute.Leader, "/api/v1/auth/login": leaderroute.LeaderOrLocal,
		"/api/v1/internal/cluster-update/apply": leaderroute.Member,
	} {
		if got := leaderroute.Class("GET", path); got != want {
			t.Errorf("Class(%s) = %s, want %s", path, got, want)
		}
	}
}
