package funcdir

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	fd "github.com/infantilo/open-media-platform/functiondirectory"
)

func TestClassify(t *testing.T) {
	for ip, want := range map[string]addrClass{
		"127.0.0.1": addrForbidden, "::1": addrForbidden, "::ffff:127.0.0.1": addrForbidden, "0.0.0.0": addrForbidden, "169.254.169.254": addrForbidden,
		"fe80::1": addrForbidden, "224.0.0.1": addrForbidden, "64:ff9b::a9fe:a9fe": addrForbidden, "2002:7f00:1::": addrForbidden, "255.255.255.255": addrForbidden,
		"10.1.2.3": addrInternal, "::ffff:192.168.1.1": addrInternal, "172.16.0.1": addrInternal, "fd00::1": addrInternal, "100.100.1.1": addrInternal,
		"140.82.121.3": addrPublic, "2606:50c0:8000::153": addrPublic,
	} {
		if got := classify(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s: %d, erwartet %d", ip, got, want)
		}
	}
}

func TestSourceURL(t *testing.T) {
	for _, bad := range []string{"", "ftp://x.example/", "file:///etc/passwd", "http://x.example/i.json", "https://u:p@x.example/", "https://", "/etc/passwd"} {
		if _, err := checkSourceURL(bad, false); err == nil {
			t.Errorf("%q angenommen", bad)
		}
	}
	if _, err := checkSourceURL("http://mirror.intern/i.json", true); err != nil {
		t.Error(err)
	}
}

// Ohne Ausnahme erreicht der Abruf den eigenen Rechner nie, weder direkt noch über Namen oder als „interne“ Quelle.
func TestFetchRefusesThisMachine(t *testing.T) {
	hit := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":"):]
	for _, u := range []string{srv.URL, "https://localhost" + port, "https://[::1]" + port} {
		for _, internal := range []bool{false, true} {
			if _, err := fetch(context.Background(), u, internal); err == nil {
				t.Errorf("%s abgerufen", u)
			}
		}
	}
	if hit {
		t.Error("Verbindung kam zustande")
	}
}

func TestFetchLimitsAndRedirects(t *testing.T) {
	oldAllow, oldTLS := allowAddr, tlsConfig
	defer func() { allowAddr, tlsConfig = oldAllow, oldTLS }()
	seen := 0
	allowAddr = func(netip.Addr, bool, bool) error { seen++; return nil }
	tlsConfig = &tls.Config{InsecureSkipVerify: true} // nur Test
	mux := http.NewServeMux()
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("{}")) })
	mux.HandleFunc("/hop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok", http.StatusFound) })
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://x.example/", http.StatusFound)
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(make([]byte, fd.MaxDocumentBytes+1)) })
	if b, err := fetch(context.Background(), srv.URL+"/hop", false); err != nil || string(b) != "{}" {
		t.Fatalf("%v %q", err, b)
	}
	if seen != 2 {
		t.Errorf("Adresse %d-mal geprüft, erwartet bei jeder der 2 Verbindungen", seen)
	}
	for _, p := range []string{"/loop", "/down", "/big", "/fehlt"} {
		if _, err := fetch(context.Background(), srv.URL+p, true); err == nil {
			t.Errorf("%s angenommen", p)
		}
	}
}
