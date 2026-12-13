package main

// Netzzugang (Streamable HTTP, UMSETZUNG.md Kap. 119.15) — standardmäßig aus, lokal (stdio) bleibt der Normalfall.
//
// Kein Token wird durchgereicht: der Client meldet sich mit einem eigenen Geheimnis dieses Servers an, das OMP nie sieht und
// nie annimmt; gegenüber OMP benutzt omp-mcp ausschließlich sein eigenes KI-Zugangs-Token. Die OAuth-Autorisierung der
// MCP-Spezifikation (Protected Resource Metadata, Autorisierungsserver) ist damit NICHT umgesetzt — OMP hat keinen
// Autorisierungsserver; Clients, die sie verlangen, verbinden sich nicht.

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	minClientToken = 32
	maxRequestBody = 1 << 20
	httpPath       = "/mcp"
)

type httpConfig struct {
	listen            string
	clientHash        [32]byte
	origins           []string
	certFile, keyFile string
}

// loadHTTPConfig liefert nil, wenn der Netzzugang nicht eingeschaltet ist.
func loadHTTPConfig(getenv func(string) string, apiToken string) (*httpConfig, error) {
	listen := strings.TrimSpace(getenv("OMP_MCP_HTTP_LISTEN"))
	if listen == "" {
		return nil, nil
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return nil, errors.New("OMP_MCP_HTTP_LISTEN: erwartet host:port, z. B. 127.0.0.1:8095")
	}
	h := &httpConfig{listen: listen, certFile: getenv("OMP_MCP_HTTP_TLS_CERT"), keyFile: getenv("OMP_MCP_HTTP_TLS_KEY")}
	if (h.certFile == "") != (h.keyFile == "") {
		return nil, errors.New("OMP_MCP_HTTP_TLS_CERT und OMP_MCP_HTTP_TLS_KEY gehören zusammen")
	}
	if !isLoopback(host) && h.certFile == "" {
		return nil, errors.New("außerhalb des eigenen Rechners nur mit TLS (OMP_MCP_HTTP_TLS_CERT/_KEY)")
	}
	f := getenv("OMP_MCP_HTTP_CLIENT_TOKEN_FILE")
	if f == "" {
		return nil, errors.New("OMP_MCP_HTTP_CLIENT_TOKEN_FILE fehlt (eigenes Geheimnis für die Clients, Rechte 600)")
	}
	token, err := readSecretFile(f)
	if err != nil {
		return nil, err
	}
	if len(token) < minClientToken || strings.HasPrefix(token, tokenPrefix) || token == apiToken {
		return nil, fmt.Errorf("Client-Geheimnis: mindestens %d Zeichen und nicht das OMP-Token", minClientToken)
	}
	h.clientHash = sha256.Sum256([]byte(token))
	for _, o := range strings.Split(getenv("OMP_MCP_HTTP_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" && o != "*" && o != "null" {
			h.origins = append(h.origins, o)
		}
	}
	return h, nil
}

// handler: erst Herkunft, dann Anmeldung, dann das Protokoll (zustandslos; GET und DELETE → 405).
func (h *httpConfig) handler(server *mcp.Server) http.Handler {
	streamable := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	mux := http.NewServeMux()
	mux.Handle(httpPath, streamable)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		// Ein Browser setzt Origin: nur ausdrücklich erlaubte Herkunft (Schutz vor DNS-Rebinding).
		if o := r.Header.Get("Origin"); o != "" && !slices.Contains(h.origins, o) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		sum := sha256.Sum256([]byte(token))
		if !ok || subtle.ConstantTimeCompare(sum[:], h.clientHash[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="omp-mcp"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		// Das Geheimnis endet hier.
		r.Header.Del("Authorization")
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		mux.ServeHTTP(w, r)
	})
}

func (h *httpConfig) serve(ctx context.Context, server *mcp.Server) error {
	srv := &http.Server{
		Addr: h.listen, Handler: h.handler(server), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 16 << 10,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	scheme := "http"
	var err error
	if h.certFile != "" {
		scheme = "https"
		fmt.Fprintln(os.Stderr, "omp-mcp lauscht auf", scheme+"://"+h.listen+httpPath)
		err = srv.ListenAndServeTLS(h.certFile, h.keyFile)
	} else {
		fmt.Fprintln(os.Stderr, "omp-mcp lauscht auf", scheme+"://"+h.listen+httpPath)
		err = srv.ListenAndServe()
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
