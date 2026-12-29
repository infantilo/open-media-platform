package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/leaderroute"
)

// Anfragen auf dem Leader ausführen (Kap. 149). Steht vor der Anmeldung: Rechte und Audit prüft der ausführende
// Orchestrator. Eine weitergeleitete Anfrage wird höchstens einmal weitergereicht.

const (
	// hdrForward: "<Zeit>.<direct 0|1>.<HMAC>" — von einem anderen Mitglied weitergeleitet.
	hdrForward = "X-Omp-Forwarded"
	// hdrClient: Adresse des ursprünglichen Aufrufers (nur mit gültigem hdrForward gültig).
	hdrClient = "X-Omp-Client"
	// HeaderStale kennzeichnet eine ohne Leader beantwortete lesende Anfrage.
	HeaderStale = "X-Omp-Stale"

	forwardMaxSkew = 5 * time.Minute
)

// LeaderForwarding schaltet die Weiterleitung ein. Key ist allen Mitgliedern gemeinsam (aus dem JWT-Geheimnis
// abgeleitet); leer wird zwar weitergeleitet, der Aufrufer aber nicht übermittelt.
type LeaderForwarding struct {
	Key     string
	SelfURL string
	// Prepare lädt den Stand, den ein neuer Leader vor der ersten Anfrage braucht (etwa die Wartung). Läuft einmal je
	// Amtszeit; scheitert es, wird nichts geändert (503) und beim nächsten Aufruf erneut versucht.
	Prepare func() error
}

// WithLeaderForwarding führt Anfragen auf dem Leader aus.
func WithLeaderForwarding(f LeaderForwarding) HandlerOption {
	return func(o *handlerOptions) { o.forwarding = &f }
}

type forwardedKey struct{}

// wasForwarded: die Anfrage kam über ein anderes Mitglied (nie „vom eigenen Rechner“, s. bootstrapAllowed).
func wasForwarded(r *http.Request) bool {
	v, _ := r.Context().Value(forwardedKey{}).(bool)
	return v
}

// foreignLocals: optionale Fähigkeit des Launchers — auf dem Rechner eines anderen Mitglieds laufende Instanzen.
type foreignLocals interface{ ForeignLocals() []launcher.Instance }

type leaderGateway struct {
	cfg     LeaderForwarding
	cluster ClusterService
	nodes   NodeLister
	insts   LauncherService
	next    http.Handler
	now     func() time.Time
	// watch: Abstand, in dem ein offener Ereignisstrom auf einen Führungswechsel geprüft wird.
	watch time.Duration

	prepMu   sync.Mutex
	prepared uint64 // Amtszeit, für die Prepare gelungen ist
}

// prepare führt Prepare vor der ersten Anfrage einer Amtszeit aus.
func (g *leaderGateway) prepare() error {
	t, ok := g.cluster.(interface{ Term() uint64 })
	if g.cfg.Prepare == nil || !ok {
		return nil
	}
	g.prepMu.Lock()
	defer g.prepMu.Unlock()
	term := t.Term()
	if term == g.prepared {
		return nil
	}
	if err := g.cfg.Prepare(); err != nil {
		return err
	}
	g.prepared = term
	return nil
}

func leaderGate(cfg *LeaderForwarding, cluster ClusterService, nodes NodeLister, insts LauncherService, next http.Handler) http.Handler {
	if cfg == nil || cluster == nil {
		return next
	}
	return &leaderGateway{cfg: *cfg, cluster: cluster, nodes: nodes, insts: insts, next: next, now: time.Now, watch: time.Second}
}

func (g *leaderGateway) sign(ts, direct, client string, r *http.Request) string {
	m := hmac.New(sha256.New, []byte(g.cfg.Key))
	m.Write([]byte("forward\x00" + ts + "\x00" + direct + "\x00" + client + "\x00" + r.Method + "\x00" + r.URL.EscapedPath() + "?" + r.URL.RawQuery))
	return hex.EncodeToString(m.Sum(nil))
}

// incoming prüft die Kopfzeilen eines anderen Mitglieds. hop: die Anfrage wurde schon einmal weitergeleitet;
// direct: sie ist ausdrücklich für dieses Mitglied bestimmt. Bei gültiger Unterschrift gilt die Adresse des
// ursprünglichen Aufrufers (Anmeldesperre, Audit).
func (g *leaderGateway) incoming(r *http.Request) (req *http.Request, hop, direct bool) {
	h, client := r.Header.Get(hdrForward), r.Header.Get(hdrClient)
	r.Header.Del(HeaderStale)
	if h == "" {
		r.Header.Del(hdrClient)
		return r, false, false
	}
	parts := strings.Split(h, ".")
	if len(parts) != 3 || g.cfg.Key == "" {
		return r, true, false
	}
	ts, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || g.now().Sub(time.Unix(ts, 0)).Abs() > forwardMaxSkew ||
		!hmac.Equal([]byte(parts[2]), []byte(g.sign(parts[0], parts[1], client, r))) {
		slog.Warn("leader: ungültig unterschriebene Weiterleitung", "remote", r.RemoteAddr)
		return r, true, false
	}
	r = r.Clone(context.WithValue(r.Context(), forwardedKey{}, true))
	r.Header.Del(hdrForward)
	r.Header.Del(hdrClient)
	for _, h := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded"} {
		r.Header.Del(h)
	}
	if net.ParseIP(client) != nil {
		r.RemoteAddr = net.JoinHostPort(client, "0")
	}
	return r, true, parts[1] == "1"
}

func (g *leaderGateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r, hop, direct := g.incoming(r)
	class := leaderroute.Class(r.Method, r.URL.Path)
	if class == leaderroute.Member || direct {
		g.next.ServeHTTP(w, r)
		return
	}
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	if g.cluster.IsLeader() {
		if err := g.prepare(); err != nil && !read {
			slog.Warn("leader: Stand noch nicht geladen", "error", err)
			w.Header().Set("Retry-After", "2")
			http.Error(w, "the new cluster leader has not loaded its state yet, nothing was changed; retry shortly", http.StatusServiceUnavailable)
			return
		}
		if origin, ok := g.foreignOrigin(r.URL.Path); ok {
			g.proxy(w, r, origin, true, nil)
			return
		}
		g.serveStream(w, r, func(w http.ResponseWriter, r *http.Request) { g.next.ServeHTTP(w, r) })
		return
	}
	local := func() {
		w.Header().Set(HeaderStale, "1")
		g.next.ServeHTTP(w, r)
	}
	fallback := read || class == leaderroute.LeaderOrLocal
	unavailable := func() {
		w.Header().Set("Retry-After", "2")
		http.Error(w, "no cluster leader right now, nothing was changed; retry shortly", http.StatusServiceUnavailable)
	}
	addr, ok := g.cluster.LeaderHTTPAddr()
	if !ok || hop {
		if fallback {
			local()
		} else {
			unavailable()
		}
		return
	}
	g.serveStream(w, r, func(w http.ResponseWriter, r *http.Request) {
		g.proxy(w, r, addr, false, func() {
			// Leader nicht erreichbar. Nur lesende Aufrufe lokal: der Rumpf einer ändernden ist schon verbraucht.
			if read {
				local()
			} else {
				unavailable()
			}
		})
	})
}

// serveStream beendet den Ereignisstrom bei einem Führungswechsel: der Browser verbindet neu (beim neuen Leader) und
// lädt den Stand neu.
func (g *leaderGateway) serveStream(w http.ResponseWriter, r *http.Request, h http.HandlerFunc) {
	if r.URL.Path != "/api/v1/events" {
		h(w, r)
		return
	}
	leader := func() string {
		if g.cluster.IsLeader() {
			return "self"
		}
		addr, _ := g.cluster.LeaderHTTPAddr()
		return addr
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	start := leader()
	go func() {
		t := time.NewTicker(g.watch)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if leader() != start {
					cancel()
					return
				}
			}
		}
	}()
	h(w, r.WithContext(ctx))
}

// proxy reicht die Anfrage an target weiter. direct: das Ziel führt sie selbst aus. onError nil: 502.
func (g *leaderGateway) proxy(w http.ResponseWriter, r *http.Request, target string, direct bool, onError func()) {
	if !strings.Contains(target, "://") {
		target = "http://" + target
	}
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		http.Error(w, "cluster member address is malformed", http.StatusServiceUnavailable)
		return
	}
	client := clientIP(r)
	flag := "0"
	if direct {
		flag = "1"
	}
	ts := strconv.FormatInt(g.now().Unix(), 10)
	p := &httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(u)
			pr.Out.Host = pr.In.Host // Herkunftsprüfung (CSRF) vergleicht Origin mit Host
			// Die Kopfzeilen eines vorgelagerten Proxys bleiben erhalten; ReverseProxy.Rewrite entfernt sie sonst.
			for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
				if v := pr.In.Header.Values(h); len(v) > 0 {
					pr.Out.Header[h] = v
				}
			}
			pr.SetXForwarded()
			pr.Out.Header.Set(hdrClient, client)
			sig := "-"
			if g.cfg.Key != "" {
				sig = g.sign(ts, flag, client, pr.In)
			}
			pr.Out.Header.Set(hdrForward, ts+"."+flag+"."+sig)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return
			}
			slog.Warn("leader: Weiterleitung gescheitert", "ziel", u.Host, "error", err)
			if onError != nil {
				onError()
				return
			}
			http.Error(w, "cluster member not reachable", http.StatusBadGateway)
		},
	}
	p.ServeHTTP(w, r)
}

// foreignOrigin: Aktionen an einer lokalen Instanz eines anderen Mitglieds (auch über ihren Node) führt dieses aus —
// nur dort läuft der Prozess.
func (g *leaderGateway) foreignOrigin(path string) (string, bool) {
	fl, ok := g.insts.(foreignLocals)
	if !ok {
		return "", false
	}
	var instanceID string
	if rest, ok := strings.CutPrefix(path, "/api/v1/instances/"); ok {
		instanceID, _, _ = strings.Cut(rest, "/")
	} else if rest, ok := strings.CutPrefix(path, "/api/v1/nodes/"); ok && g.nodes != nil {
		nodeID, _, _ := strings.Cut(rest, "/")
		for _, n := range g.nodes.List() {
			if n.ID == nodeID {
				instanceID = n.InstanceID
				break
			}
		}
	}
	if instanceID == "" {
		return "", false
	}
	if _, known := g.insts.Get(instanceID); known {
		return "", false
	}
	for _, in := range fl.ForeignLocals() {
		if in.ID == instanceID && in.Origin != g.cfg.SelfURL {
			return in.Origin, true
		}
	}
	return "", false
}
