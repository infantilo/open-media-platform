package extsvc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

type signerTokens struct {
	s   *auth.Signer
	now func() time.Time
}

func (t signerTokens) IssueScoped(kind string, p any, ttl time.Duration) (string, error) {
	return t.s.IssueScoped(kind, p, ttl, t.now())
}
func (t signerTokens) VerifyScoped(kind, tok string, out any) error {
	return t.s.VerifyScoped(kind, tok, out, t.now())
}

func mediaManifest() Manifest {
	return Manifest{
		Name: "cutter", Version: 1, Base: "/service",
		Features: []module.FeatureDef{{ID: "cutter.view"}, {ID: "cutter.edit"}},
		Routes: []RouteDef{
			{Method: "GET", Path: "/media/{key}/{n}", Features: []string{"cutter.view"}},
			{Method: "POST", Path: "/voice", Features: []string{"cutter.edit"}, MaxBody: 100 << 20},
			{Method: "POST", Path: "/small", Features: []string{"cutter.edit"}},
		},
	}
}

type mediaRig struct {
	gw      *httptest.Server
	now     *atomic.Int64
	node    *httptest.Server
	gotUser atomic.Value
	upload  atomic.Int64
	acc     fakeAccess
}

func newMediaRig(t *testing.T, features ...string) *mediaRig {
	t.Helper()
	r := &mediaRig{now: &atomic.Int64{}}
	r.now.Store(time.Now().Unix())
	content := bytes.Repeat([]byte("0123456789"), 1000)
	mux := http.NewServeMux()
	mux.HandleFunc("/service.json", func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(mediaManifest()) })
	mux.HandleFunc("/service/media/", func(w http.ResponseWriter, q *http.Request) {
		if q.Header.Get(HToken) != "geheim" {
			http.Error(w, "kein Geheimnis", 401)
			return
		}
		r.gotUser.Store(q.Header.Get(HUser) + "|" + q.Header.Get(HFeatures))
		http.ServeContent(w, q, "x.mp4", time.Unix(1_700_000_000, 0), bytes.NewReader(content))
	})
	mux.HandleFunc("/service/voice", func(w http.ResponseWriter, q *http.Request) {
		n, _ := io.Copy(io.Discard, q.Body)
		r.upload.Store(n)
		fmt.Fprintf(w, `{"bytes":%d,"chunked":%v}`, n, q.ContentLength < 0)
	})
	mux.HandleFunc("/service/small", func(w http.ResponseWriter, q *http.Request) {
		n, _ := io.Copy(io.Discard, q.Body)
		fmt.Fprintf(w, `{"bytes":%d}`, n)
	})
	r.node = httptest.NewServer(mux)
	t.Cleanup(r.node.Close)
	nodes := fakeNodes{{ID: "n1", Online: true, APIBaseURL: r.node.URL, InstanceID: "i1"}}
	clock := func() time.Time { return time.Unix(r.now.Load(), 0) }
	mod := New(Services{Nodes: nodes, Secrets: fakeSecrets{"i1": "geheim"}, Now: clock,
		Tokens: signerTokens{s: auth.NewSigner([]byte("k")), now: clock}})
	fm := map[string]bool{}
	for _, f := range features {
		fm[f] = true
	}
	r.acc = fakeAccess{features: fm, user: "anna", groups: []string{"cut"}}
	m2 := http.NewServeMux()
	if err := mod.Mount(muxRoutes{m2}, module.Deps{Settings: &fakeSettings{}, Audit: &fakeAudit{}, Access: r.acc}); err != nil {
		t.Fatal(err)
	}
	mod.bg.Wait()
	mod.refresh(context.Background())
	// Anonyme Routen (/_m/, /_ui/) bekommen keinen Nutzer; die übrigen schon — wie die Authentifizierung des Kerns
	r.gw = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.Contains(q.URL.Path, "/_m/") {
			m2.ServeHTTP(w, q)
			return
		}
		withUser(m2, "anna").ServeHTTP(w, q)
	}))
	t.Cleanup(r.gw.Close)
	return r
}

func (r *mediaRig) signURL(t *testing.T, path string) (int, string) {
	t.Helper()
	resp, err := http.Post(r.gw.URL+"/api/v1/ext/cutter/_media-url", "application/json", strings.NewReader(fmt.Sprintf(`{"path":%q}`, path)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct{ URL string }
	b, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(b, &out)
	return resp.StatusCode, out.URL
}

func (r *mediaRig) get(t *testing.T, url string, hdr map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", r.gw.URL+url, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func TestRangeRequestsPassThroughTheGateway(t *testing.T) {
	r := newMediaRig(t, "cutter.view")
	resp, b := r.get(t, "/api/v1/ext/cutter/media/abc/1", map[string]string{"Range": "bytes=10-19"})
	if resp.StatusCode != http.StatusPartialContent || string(b) != "0123456789" || resp.Header.Get("Content-Range") != "bytes 10-19/10000" || resp.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("range: %d %q %v", resp.StatusCode, b, resp.Header)
	}
	resp, b = r.get(t, "/api/v1/ext/cutter/media/abc/1", nil)
	if resp.StatusCode != 200 || len(b) != 10000 || resp.Header.Get("Content-Length") != "10000" {
		t.Fatalf("full: %d len %d", resp.StatusCode, len(b))
	}
}

func TestLargeUploadIsStreamedAndLimited(t *testing.T) {
	r := newMediaRig(t, "cutter.edit")
	big := bytes.NewReader(make([]byte, 5<<20)) // 5 MiB > 1 MiB Standard
	resp, err := http.Post(r.gw.URL+"/api/v1/ext/cutter/voice", "audio/webm", big)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"bytes":5242880`) || r.upload.Load() != 5<<20 {
		t.Fatalf("upload: %d %s", resp.StatusCode, b)
	}
	// Route ohne maxBody bleibt bei 1 MiB
	resp, _ = http.Post(r.gw.URL+"/api/v1/ext/cutter/small", "application/json", bytes.NewReader(make([]byte, 2<<20)))
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("small route with 2 MiB = %d, want 413", resp.StatusCode)
	}
	// über der Grenze der Route
	req, _ := http.NewRequest("POST", r.gw.URL+"/api/v1/ext/cutter/voice", bytes.NewReader(make([]byte, 101<<20)))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("101 MiB on a 100 MiB route = %d, want 413", resp.StatusCode)
	}
}

func TestSignedMediaURL(t *testing.T) {
	r := newMediaRig(t, "cutter.view")
	code, url := r.signURL(t, "/media/abc/1")
	if code != 200 || !strings.Contains(url, "/_m/") || !strings.HasSuffix(url, "/1") {
		t.Fatalf("sign: %d %q", code, url)
	}
	// ohne Anmeldung, mit Teilabruf
	resp, b := r.get(t, url, map[string]string{"Range": "bytes=0-4"})
	if resp.StatusCode != http.StatusPartialContent || string(b) != "01234" {
		t.Fatalf("signed fetch: %d %q", resp.StatusCode, b)
	}
	if got := r.gotUser.Load(); got != "anna|cutter.view" {
		t.Errorf("service saw %v, want the signer's identity and features", got)
	}
	// manipulierte Adresse
	if resp, _ := r.get(t, strings.Replace(url, "/_m/", "/_m/x", 1), nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("tampered = %d, want 403", resp.StatusCode)
	}
	// abgelaufen
	r.now.Add(int64(defaultMediaTTL/time.Second) + 5)
	if resp, _ := r.get(t, url, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("expired = %d, want 403", resp.StatusCode)
	}
}

func TestSignedURLNeedsTheRoutesRight(t *testing.T) {
	r := newMediaRig(t, "cutter.edit") // ohne cutter.view
	if code, _ := r.signURL(t, "/media/abc/1"); code != http.StatusForbidden {
		t.Errorf("sign without the right = %d, want 403", code)
	}
	if code, _ := r.signURL(t, "/voice"); code != http.StatusNotFound {
		t.Errorf("sign for a POST route = %d, want 404 (only GET routes)", code)
	}
	if code, _ := r.signURL(t, "/media/../x"); code != http.StatusBadRequest {
		t.Errorf("sign with .. = %d, want 400", code)
	}
}

func TestSignedURLIsBoundToItsService(t *testing.T) {
	r := newMediaRig(t, "cutter.view")
	_, url := r.signURL(t, "/media/abc/1")
	other := strings.Replace(url, "/ext/cutter/", "/ext/andere/", 1)
	if resp, _ := r.get(t, other, nil); resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Errorf("token used for another service = %d, want 403/404", resp.StatusCode)
	}
	// ein Anmeldetoken-ähnliches Gebilde ist keine Adresse
	if resp, _ := r.get(t, "/api/v1/ext/cutter/_m/aaa.bbb.ccc/1", nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("garbage token = %d, want 403", resp.StatusCode)
	}
}

func TestManifestMaxBodyValidation(t *testing.T) {
	m := mediaManifest()
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	m.Routes[1].MaxBody = MaxStreamBody + 1
	if m.Validate() == nil {
		t.Error("maxBody above the cap accepted")
	}
	m = mediaManifest()
	m.Routes[0].MaxBody = 5 << 20 // GET mit positivem maxBody
	if m.Validate() == nil {
		t.Error("positive maxBody on GET accepted")
	}
	_ = registry.NodeView{}
}

// Adresse mit Pfadanfang (Prefix): ein Token öffnet alle GET-Routen darunter — jede mit ihrem Funktionsrecht, nie darüber hinaus.
func TestMediaPrefixURLOpensRoutesUnderThePrefixOnly(t *testing.T) {
	r := newMediaRig(t, "cutter.view")
	issue := func(body string) (int, string) {
		resp, err := http.Post(r.gw.URL+"/api/v1/ext/cutter/_media-url", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct{ URL string }
		b, _ := io.ReadAll(resp.Body)
		_ = json.Unmarshal(b, &out)
		return resp.StatusCode, out.URL
	}
	if c, _ := issue(`{"path":"/media","prefix":true}`); c != http.StatusBadRequest {
		t.Errorf("prefix without trailing slash: %d, want 400", c)
	}
	if c, _ := issue(`{"path":"/nichts/","prefix":true}`); c != http.StatusNotFound {
		t.Errorf("prefix without any GET route below: %d, want 404", c)
	}
	code, url := issue(`{"path":"/media/","prefix":true}`)
	if code != http.StatusOK || !strings.HasSuffix(url, "/") {
		t.Fatalf("%d %q", code, url)
	}
	if resp, b := r.get(t, url+"abc/1", map[string]string{"Range": "bytes=0-4"}); resp.StatusCode != http.StatusPartialContent || string(b) != "01234" {
		t.Errorf("under the prefix: %d %q", resp.StatusCode, b)
	}
	for _, bad := range []string{"a/../b", "abc"} { // letzteres: nur ein Segment — keine Route
		if resp, _ := r.get(t, url+bad, nil); resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
			t.Errorf("%q must not pass (%d)", bad, resp.StatusCode)
		}
	}
	if resp, _ := r.get(t, strings.Replace(url, "/_m/", "/_m/x", 1)+"abc/1", nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("forged token: %d, want 403", resp.StatusCode)
	}
	// ein Dienst-Recht fehlt: ohne `cutter.view` gibt es keine Adresse
	r2 := newMediaRig(t)
	resp, _ := http.Post(r2.gw.URL+"/api/v1/ext/cutter/_media-url", "application/json", strings.NewReader(`{"path":"/media/","prefix":true}`))
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("without the route's right: %d, want 403", resp.StatusCode)
	}
}
