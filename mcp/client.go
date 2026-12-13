// omp-mcp verbindet einen KI-Client über das Model Context Protocol (Revision 2026-07-28, Transport stdio) mit der
// Orchestrator-API (ARCHITECTURE.md §41). Er hat keine eigenen Rechte, keine Datenbank und öffnet keinen Port: alles, was er
// darf, entscheidet der Orchestrator anhand des KI-Zugangs-Tokens.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	tokenPrefix  = "ompai_"
	callTimeout  = 15 * time.Second
	maxBodyBytes = 2 << 20
)

type config struct {
	base  *url.URL
	token string
	http  *http.Client
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// loadConfig liest die Konfiguration aus der Umgebung (MCP-Spezifikation: stdio bekommt Zugangsdaten aus der Umgebung).
func loadConfig(getenv func(string) string) (*config, error) {
	raw := strings.TrimSpace(getenv("OMP_MCP_URL"))
	if raw == "" {
		return nil, errors.New("OMP_MCP_URL fehlt")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return nil, errors.New("OMP_MCP_URL ist keine gültige Adresse (ohne Benutzer/Passwort)")
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && isLoopback(u.Hostname()):
	default:
		return nil, errors.New("OMP_MCP_URL muss https:// sein (http:// nur auf demselben Rechner)")
	}
	token := strings.TrimSpace(getenv("OMP_MCP_TOKEN"))
	if f := getenv("OMP_MCP_TOKEN_FILE"); f != "" {
		if token, err = readSecretFile(f); err != nil {
			return nil, err
		}
	}
	if !strings.HasPrefix(token, tokenPrefix) {
		return nil, errors.New("kein KI-Zugangs-Token (OMP_MCP_TOKEN_FILE oder OMP_MCP_TOKEN, beginnt mit " + tokenPrefix + ")")
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if ca := getenv("OMP_MCP_CA_FILE"); ca != "" {
		pem, err := os.ReadFile(ca)
		if err != nil {
			return nil, fmt.Errorf("OMP_MCP_CA_FILE: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("OMP_MCP_CA_FILE enthält kein Zertifikat")
		}
		tlsCfg.RootCAs = pool
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = tlsCfg
	return &config{base: u, token: token, http: &http.Client{
		Transport: tr, Timeout: callTimeout,
		// Keine Weiterleitungen: das Token darf nie an eine andere Adresse gehen.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

type apiError struct {
	status int
	msg    string
}

func (e apiError) Error() string { return fmt.Sprintf("OMP: %d %s", e.status, e.msg) }

// call ruft die Orchestrator-API. path ist bereits escaped.
func (c *config) call(ctx context.Context, method, path string, query url.Values, body any) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	target := strings.TrimRight(c.base.String(), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, errors.New("OMP: Anfrage ungültig")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
			return nil, errors.New("OMP: Zeitgrenze überschritten")
		}
		return nil, errors.New("OMP ist nicht erreichbar")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBodyBytes+1))
	if err != nil || len(raw) > maxBodyBytes {
		return nil, errors.New("OMP: Antwort zu groß oder unlesbar")
	}
	var out any
	jsonErr := json.Unmarshal(raw, &out)
	if res.StatusCode >= 300 {
		msg := http.StatusText(res.StatusCode)
		if m, ok := out.(map[string]any); ok {
			if s, ok := m["error"].(string); ok && len(s) < 300 {
				msg = s
			}
		}
		return nil, apiError{res.StatusCode, msg}
	}
	if jsonErr != nil && len(raw) > 0 {
		return nil, errors.New("OMP: Antwort ist kein JSON")
	}
	return out, nil
}

// readSecretFile liest ein Geheimnis aus einer Datei, die nur der Besitzer lesen darf.
func readSecretFile(f string) (string, error) {
	st, err := os.Stat(f)
	if err != nil {
		return "", fmt.Errorf("Token-Datei: %w", err)
	}
	if st.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("Token-Datei %s ist für andere lesbar (Rechte %o) — bitte chmod 600", f, st.Mode().Perm())
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return "", fmt.Errorf("Token-Datei: %w", err)
	}
	return strings.TrimSpace(string(b)), nil
}
