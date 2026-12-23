package funcdir

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	fd "github.com/infantilo/open-media-platform/functiondirectory"
)

const fetchTimeout = 30 * time.Second

// tlsConfig: Variable für Tests (nil = Zertifikate des Systems).
var tlsConfig *tls.Config

// Bereiche, die netip nicht selbst als nicht öffentlich kennt (IANA Special-Purpose Address Registries).
var specialRanges = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{"0.0.0.0/8", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"64:ff9b::/96", "64:ff9b:1::/48", "2001::/23", "2001:db8::/32", "2002::/16"} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// Gemeinsamer Adressraum (RFC 6598), von VPN-Diensten benutzt: gilt wie ein privates Netz.
var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

type addrClass int

const (
	addrForbidden addrClass = iota // dieser Rechner, Link-Local (Cloud-Metadaten), Multicast, Sonderbereiche
	addrInternal
	addrPublic
)

func classify(ip netip.Addr) addrClass {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return addrForbidden
	}
	for _, p := range specialRanges {
		if p.Contains(ip) {
			return addrForbidden
		}
	}
	if ip.IsPrivate() || sharedRange.Contains(ip) {
		return addrInternal
	}
	return addrPublic
}

// allowAddr entscheidet je Verbindung. Variable, damit Tests einen Server auf 127.0.0.1 benutzen können.
var allowAddr = func(ip netip.Addr, internal, plainHTTP bool) error {
	switch classify(ip) {
	case addrPublic:
		if plainHTTP {
			return errors.New("http:// is only accepted inside your own network; use https://")
		}
		return nil
	case addrInternal:
		if internal {
			return nil
		}
		return errors.New("the address is inside a private network; mark the source as internal to allow this")
	}
	return errors.New("the address points to this machine or a reserved network")
}

// checkSourceURL prüft die Schreibweise einer Quelladresse.
func checkSourceURL(raw string, internal bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || len(raw) > 500 {
		return nil, errors.New("not a valid address")
	}
	if u.User != nil {
		return nil, errors.New("the address must not contain a user name or password")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !internal) {
		return nil, errors.New("the address must start with https:// (http:// only for internal sources)")
	}
	return u, nil
}

// fetch lädt ein Dokument. Die Adresse wird bei JEDER Verbindung geprüft (auch nach Umleitungen und nach der Namensauflösung),
// ein umgebogener DNS-Name hilft also nicht. Bewusst ohne Proxy: hinter einem Proxy wäre diese Prüfung wirkungslos.
func fetch(ctx context.Context, raw string, internal bool) ([]byte, error) {
	if _, err := checkSourceURL(raw, internal); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	transport := func(plain bool) *http.Transport {
		d := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			return allowAddr(ap.Addr(), internal, plain)
		}}
		return &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, DisableKeepAlives: true, ForceAttemptHTTP2: true,
			TLSClientConfig: tlsConfig, MaxResponseHeaderBytes: 64 << 10}
	}
	client := &http.Client{
		Transport: schemeTransport{http: transport(true), https: transport(false)},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return errors.New("too many redirects")
			}
			if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
				return errors.New("redirect from https to http refused")
			}
			_, err := checkSourceURL(req.URL.String(), internal)
			return err
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "omp-function-directory")
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, fd.MaxDocumentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > fd.MaxDocumentBytes {
		return nil, fmt.Errorf("document is larger than %d MiB", fd.MaxDocumentBytes>>20)
	}
	return data, nil
}

type schemeTransport struct{ http, https http.RoundTripper }

func (t schemeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" {
		return t.https.RoundTrip(r)
	}
	return t.http.RoundTrip(r)
}

// checkImageHost verhindert, dass ein öffentlicher Eintrag Podman auf Adressen im eigenen Netz ansetzt. Podman löst den Namen
// danach selbst erneut auf; gegen einen gezielt wechselnden DNS-Namen schützt das nicht vollständig.
func checkImageHost(ctx context.Context, img fd.Image) error {
	host := img.RegistryHost()
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", strings.TrimSuffix(host, "."))
	if err != nil {
		return fmt.Errorf("image registry %s: %w", host, err)
	}
	for _, a := range addrs {
		if classify(a) != addrPublic {
			return fmt.Errorf("image registry %s points into a private or reserved network", host)
		}
	}
	return nil
}
