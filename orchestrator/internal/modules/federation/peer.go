package federation

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

// Der Partner-Zugang ist ein eigener Port ohne Oberfläche und ohne /api/v1/. Er läuft nur auf dem Leader; ein Partner nennt
// deshalb die Adressen aller Rechner (oder die gemeinsame Adresse) und probiert sie durch.

const (
	tallyTick   = 300 * time.Millisecond
	tallyStale  = 25 * time.Second
	codePrefix  = "omp-fed1."
	maxBody     = 64 << 10
	maxDoc      = 256 << 10 // Zustandsdokument
	inviteTTL   = 30 * time.Minute
	contactTick = 10 * time.Second
)

// Config kommt aus der Umgebung; ohne Listen gibt es keinen Partner-Port.
type Config struct {
	Listen       string   // OMP_FEDERATION_LISTEN, z. B. ":8443"
	URLs         []string // OMP_FEDERATION_URLS: Adressen, unter denen Partner diese Anlage erreichen
	CertFile     string
	KeyFile      string
	NextCertFile string // während eines Zertifikatswechsels
	NextKeyFile  string
}

func ConfigFromEnv() Config {
	env := func(k, d string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return d
	}
	c := Config{
		Listen: os.Getenv("OMP_FEDERATION_LISTEN"), CertFile: env("OMP_FEDERATION_CERT_FILE", ".run/federation/partner.crt"),
		KeyFile:      env("OMP_FEDERATION_KEY_FILE", ".run/federation/partner.key"),
		NextCertFile: os.Getenv("OMP_FEDERATION_NEXT_CERT_FILE"), NextKeyFile: os.Getenv("OMP_FEDERATION_NEXT_KEY_FILE"),
	}
	for _, u := range strings.Split(os.Getenv("OMP_FEDERATION_URLS"), ",") {
		if u = strings.TrimSpace(u); u != "" {
			c.URLs = append(c.URLs, u)
		}
	}
	return c
}

// Hello ist die Selbstauskunft beim Kontakt.
type Hello struct {
	SiteID          string   `json:"siteId"`
	Name            string   `json:"name"`
	Contract        Version  `json:"contract"`
	Confirmed       bool     `json:"confirmed"`
	URLs            []string `json:"urls,omitempty"`
	NextFingerprint string   `json:"nextFingerprint,omitempty"`
}

type pairRequest struct {
	Token string `json:"token"`
	Hello Hello  `json:"hello"`
}

type invite struct {
	URLs        []string `json:"u"`
	Fingerprint string   `json:"f"`
	Token       string   `json:"t"`
}

// Peering hält, was zum Reden mit Partnern nötig ist.
type Peering struct {
	cfg  Config
	st   *Store
	cert tls.Certificate
	fp   string
	next string
	now  func() time.Time
	// outputs löst die angebotenen Workflow-Ausgänge auf (nil = keine Angebote).
	outputs  Outputs
	audit    module.DomainAudit
	wf       Links // nil = keine Strecken
	alert    Alerter
	raised   map[string]string // gemeldete Störungen (nur die Run-Schleife)
	onAir    func(ctx context.Context, workflowID string) bool
	material MaterialConfig
	lamps    Lamps
	serving  sync.Map // Partner → eine laufende Auslieferung
	fetching sync.Map
	links    LinkConfig
	kick     chan struct{}
}

// NewPeering lädt (oder erzeugt) das Zertifikat.
func NewPeering(ctx context.Context, cfg Config, st *Store) (*Peering, error) {
	cert, fp, err := LoadOrCreateCert(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, err
	}
	p := &Peering{cfg: cfg, st: st, cert: cert, fp: fp, now: time.Now, kick: make(chan struct{}, 1)}
	if cfg.NextCertFile != "" {
		if _, p.next, err = loadCert(cfg.NextCertFile, cfg.NextKeyFile); err != nil {
			return nil, err
		}
	}
	return p, st.ownCert(ctx, p.fp, p.next)
}

func (p *Peering) hello(ctx context.Context, confirmed bool) (Hello, error) {
	i, err := p.st.Identity(ctx)
	if err != nil {
		return Hello{}, err
	}
	return Hello{SiteID: i.ID, Name: i.Name, Contract: Version{ContractMajor, ContractMinor}, Confirmed: confirmed, URLs: p.cfg.URLs, NextFingerprint: p.next}, nil
}

// checkURLs lässt nur https-Adressen ohne Pfad, Zugangsdaten oder Parameter zu.
func checkURLs(in []string) []string {
	out := []string{}
	for _, raw := range in {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || (u.Path != "" && u.Path != "/") || len(raw) > 200 {
			continue
		}
		if out = append(out, "https://"+u.Host); len(out) == 4 {
			break
		}
	}
	return out
}

// Invite erzeugt den einmaligen Einladungscode: Adresse, eigener Fingerabdruck und Zufallswert.
func (p *Peering) Invite(ctx context.Context, by string) (code string, expires time.Time, err error) {
	urls := checkURLs(p.cfg.URLs)
	if len(urls) == 0 {
		return "", expires, fmt.Errorf("%w: OMP_FEDERATION_URLS nennt keine https-Adresse", ErrInput)
	}
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", expires, err
	}
	token := base64.RawURLEncoding.EncodeToString(b[:])
	if err := p.st.CreateInvite(ctx, token, by, inviteTTL); err != nil {
		return "", expires, err
	}
	raw, _ := json.Marshal(invite{URLs: urls, Fingerprint: p.fp, Token: token})
	return codePrefix + base64.RawURLEncoding.EncodeToString(raw), p.now().Add(inviteTTL), nil
}

// post probiert die Adressen der Reihe nach. `used` ist das geprüfte Zertifikat der Gegenseite.
func (p *Peering) post(ctx context.Context, urls, pins []string, path string, in, out any) (used string, err error) {
	body, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	tr := &http.Transport{TLSClientConfig: clientTLS(p.cert, pins...), DisableKeepAlives: true}
	client := &http.Client{Transport: tr, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	err = errors.New("keine Adresse bekannt")
	for _, base := range checkURLs(urls) {
		req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(body))
		if rerr != nil {
			return "", rerr
		}
		req.Header.Set("Content-Type", "application/json")
		res, rerr := client.Do(req)
		if rerr != nil {
			err = rerr
			continue
		}
		data, rerr := io.ReadAll(io.LimitReader(res.Body, maxDoc+1))
		res.Body.Close()
		if res.StatusCode != http.StatusOK || rerr != nil || len(data) > maxDoc {
			err = fmt.Errorf("Partner antwortet %d", res.StatusCode)
			continue
		}
		if err := json.Unmarshal(data, out); err != nil {
			return "", fmt.Errorf("Antwort unlesbar: %w", err)
		}
		return Fingerprint(res.TLS.PeerCertificates[0].Raw), nil
	}
	return "", err
}

// Accept löst den Code einer anderen Anlage ein.
func (p *Peering) Accept(ctx context.Context, code string) (Partner, error) {
	var inv invite
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(strings.TrimSpace(code), codePrefix))
	if err != nil || json.Unmarshal(raw, &inv) != nil || len(inv.Fingerprint) != 64 || inv.Token == "" {
		return Partner{}, fmt.Errorf("%w: Einladungscode unlesbar", ErrInput)
	}
	if inv.Fingerprint == p.fp {
		return Partner{}, fmt.Errorf("%w: das ist die eigene Einladung", ErrInput)
	}
	me, err := p.hello(ctx, false)
	if err != nil {
		return Partner{}, err
	}
	var theirs Hello
	if _, err := p.post(ctx, inv.URLs, []string{inv.Fingerprint}, "/federation/v1/pair", pairRequest{Token: inv.Token, Hello: me}, &theirs); err != nil {
		return Partner{}, fmt.Errorf("%w: Gegenstelle: %s", ErrInput, err)
	}
	if theirs.SiteID == me.SiteID {
		return Partner{}, fmt.Errorf("%w: die Gegenstelle trägt unsere Kennung (geklonte Anlage)", ErrInput)
	}
	if theirs.SiteID == "" || len(theirs.SiteID) > 64 || theirs.Contract.Major != ContractMajor {
		return Partner{}, fmt.Errorf("%w: unverträgliche Gegenstelle", ErrInput)
	}
	return p.st.AddPartner(ctx, Partner{SiteID: theirs.SiteID, Name: theirs.Name, Fingerprint: inv.Fingerprint, URLs: checkURLs(inv.URLs)})
}

// Contact tauscht mit jedem Partner die Selbstauskunft aus.
func (p *Peering) Contact(ctx context.Context) {
	list, err := p.st.Partners(ctx)
	if err != nil {
		slog.Warn("federation: Partner nicht lesbar", "error", err)
		return
	}
	for _, pa := range list {
		if pa.RevokedAt != nil || len(pa.URLs) == 0 {
			continue
		}
		me, err := p.hello(ctx, pa.LocalConfirmed)
		if err != nil {
			return
		}
		var theirs Hello
		used, err := p.post(ctx, pa.URLs, []string{pa.Fingerprint, pa.NextFingerprint}, "/federation/v1/hello", me, &theirs)
		if err == nil && theirs.SiteID != pa.SiteID {
			err = errors.New("die Gegenstelle meldet eine andere Kennung")
		}
		if err != nil {
			_ = p.st.Failed(ctx, pa.ID, err.Error())
			continue
		}
		if err := p.st.Seen(ctx, pa.ID, used, theirs); err != nil {
			continue
		}
		if pa.LocalConfirmed && theirs.Confirmed {
			if err := p.sync(ctx, pa); err != nil {
				_ = p.st.Failed(ctx, pa.ID, err.Error())
			}
		}
	}
}

// Handler ist alles, was am Partner-Port erreichbar ist.
func (p *Peering) Handler() http.Handler {
	mux := http.NewServeMux()
	deny := func(w http.ResponseWriter) { http.Error(w, "forbidden", http.StatusForbidden) }
	read := func(w http.ResponseWriter, r *http.Request, v any) bool {
		return json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v) == nil
	}
	mux.HandleFunc("POST /federation/v1/pair", func(w http.ResponseWriter, r *http.Request) {
		fp, err := peerFingerprint(r.TLS.PeerCertificates, p.now())
		var in pairRequest
		if err != nil || !read(w, r, &in) {
			deny(w)
			return
		}
		me, err := p.hello(r.Context(), false)
		if err != nil || in.Hello.SiteID == "" || len(in.Hello.SiteID) > 64 || in.Hello.SiteID == me.SiteID || in.Hello.Contract.Major != ContractMajor || fp == p.fp {
			deny(w)
			return
		}
		pa, err := p.st.Redeem(r.Context(), in.Token, Partner{SiteID: in.Hello.SiteID, Name: in.Hello.Name, Fingerprint: fp, URLs: checkURLs(in.Hello.URLs)})
		if err != nil {
			slog.Warn("federation: Kopplung abgelehnt", "error", err)
			deny(w)
			return
		}
		slog.Info("federation: Einladung eingelöst, Bestätigung offen", "partner", pa.ID)
		reply(w, http.StatusOK, me)
	})
	mux.HandleFunc("POST /federation/v1/hello", func(w http.ResponseWriter, r *http.Request) {
		fp, err := peerFingerprint(r.TLS.PeerCertificates, p.now())
		if err != nil {
			deny(w)
			return
		}
		pa, err := p.st.ByFingerprint(r.Context(), fp)
		var in Hello
		if err != nil || !read(w, r, &in) || in.SiteID != pa.SiteID {
			deny(w)
			return
		}
		if err := p.st.Seen(r.Context(), pa.ID, fp, in); err != nil {
			fail(w, err)
			return
		}
		me, err := p.hello(r.Context(), pa.LocalConfirmed)
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, http.StatusOK, me)
	})
	mux.HandleFunc("POST /federation/v1/sync", func(w http.ResponseWriter, r *http.Request) {
		fp, err := peerFingerprint(r.TLS.PeerCertificates, p.now())
		if err != nil {
			deny(w)
			return
		}
		pa, err := p.st.ByFingerprint(r.Context(), fp)
		var in Document
		if err != nil || !pa.Active() || json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDoc)).Decode(&in) != nil {
			deny(w)
			return
		}
		if err := p.receive(r.Context(), pa, in); err != nil {
			fail(w, err)
			return
		}
		out, err := p.document(r.Context(), pa)
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, http.StatusOK, out)
	})
	mux.HandleFunc("GET /federation/v1/material/{id}", func(w http.ResponseWriter, r *http.Request) {
		fp, err := peerFingerprint(r.TLS.PeerCertificates, p.now())
		if err != nil {
			deny(w)
			return
		}
		pa, err := p.st.ByFingerprint(r.Context(), fp)
		if err != nil || !pa.Active() {
			deny(w)
			return
		}
		p.serveMaterial(w, r, pa)
	})
	mux.HandleFunc("POST /federation/v1/media", func(w http.ResponseWriter, r *http.Request) {
		fp, err := peerFingerprint(r.TLS.PeerCertificates, p.now())
		if err != nil {
			deny(w)
			return
		}
		pa, err := p.st.ByFingerprint(r.Context(), fp)
		var in media
		if err != nil || !pa.Active() || !read(w, r, &in) {
			deny(w)
			return
		}
		out := media{BookingID: in.BookingID}
		if in.URI != "" {
			// Der Partner wartet und nennt seine Adresse: wir sind der Sender.
			if err := p.acceptMedia(r.Context(), pa, in); err != nil {
				deny(w)
				return
			}
			p.Kick()
		} else if m, ok := p.ourMedia(r.Context(), pa.ID, in.BookingID); ok {
			out = m
		}
		reply(w, http.StatusOK, out)
	})
	return mux
}

// Server: TLS 1.3, Client-Zertifikat Pflicht (geprüft wird der Fingerabdruck je Anfrage), enge Grenzen.
func (p *Peering) Server() *http.Server {
	return &http.Server{
		Handler:           p.Handler(),
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{p.cert}, ClientAuth: tls.RequireAnyClientCert},
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 8 << 10,
	}
}

// Run öffnet den Partner-Port und hält Kontakt, bis der Kontext endet.
func (p *Peering) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", p.cfg.Listen)
	if err != nil {
		return fmt.Errorf("federation: Partner-Port: %w", err)
	}
	srv := p.Server()
	go func() {
		if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("federation: Partner-Port", "error", err)
		}
	}()
	defer srv.Close()
	slog.Info("federation: Partner-Port offen", "listen", p.cfg.Listen, "fingerprint", p.fp)
	t := time.NewTicker(contactTick)
	defer t.Stop()
	tally := time.NewTicker(tallyTick)
	defer tally.Stop()
	for {
		p.Contact(ctx)
		p.Reconcile(ctx)
		p.Watch(ctx)
		p.ResumeFetches(ctx)
		p.switchLamps(ctx)
	wait:
		for ticks := 1; ; ticks++ {
			select {
			case <-ctx.Done():
				if p.lamps != nil {
					p.lamps(context.WithoutCancel(ctx), nil) // abgegebene Leitung: keine Leuchte bleibt stehen
				}
				return nil
			case <-t.C:
				break wait
			case <-p.kick:
				break wait
			case <-tally.C:
				// Ein Tally-Wechsel geht sofort hinaus, nicht erst mit der nächsten Runde.
				p.switchLamps(ctx)
				if ticks%returnEvery == 0 && p.checkReturns(ctx) {
					break wait
				}
				if p.CheckTally(ctx) {
					break wait
				}
			}
		}
	}
}
