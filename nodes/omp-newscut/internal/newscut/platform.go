package newscut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Media löst Quellverweise auf — über die Materialschnittstelle der Plattform (Vertrag docs/contracts/CONTRACT-NEWSCUT.md §4).
type Media interface {
	// List: wählbare Quellen (ohne Streams-Angaben; die kommen erst mit Resolve).
	List(ctx context.Context, query string) ([]Source, error)
	Resolve(ctx context.Context, ref string) (Source, error)
}

type delegKey struct{}

// WithDelegation legt die Vollmacht der Person (Kopfzeile `X-OMP-Delegation` des Gateways) für Aufrufe an die Plattform ab.
func WithDelegation(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, delegKey{}, token)
}

func delegationOf(ctx context.Context) string {
	s, _ := ctx.Value(delegKey{}).(string)
	return s
}

// Platform ruft die Plattform-API auf — immer im Namen der Person, nie mit eigenem Recht des Dienstes.
type Platform struct {
	BaseURL string
	HTTP    *http.Client
	tools   *tools
}

// ErrNoDelegation: ohne Vollmacht kann der Dienst nichts bei der Plattform tun (Anfrage ohne Person, abgelaufene Vollmacht).
var ErrNoDelegation = errors.New("Vollmacht der Person fehlt oder ist abgelaufen")

func (p *Platform) do(ctx context.Context, token, method, path string, body any, out any) (int, error) {
	if token == "" {
		return 0, ErrNoDelegation
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(p.BaseURL, "/")+path, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c := p.HTTP
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := e.Error
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return resp.StatusCode, fmt.Errorf("Plattform %s %s: %d %s", method, path, resp.StatusCode, truncate(msg, 200))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (p *Platform) List(ctx context.Context, query string) ([]Source, error) {
	var out struct {
		Sources []Source `json:"sources"`
	}
	path := "/api/v1/material/sources"
	if query != "" {
		path += "?q=" + url.QueryEscape(query)
	}
	if _, err := p.do(ctx, delegationOf(ctx), "GET", path, nil, &out); err != nil {
		return nil, err
	}
	for i := range out.Sources {
		out.Sources[i].Path = ""
	}
	return out.Sources, nil
}

func (p *Platform) Resolve(ctx context.Context, ref string) (Source, error) {
	var d struct {
		Source Source `json:"source"`
		Access struct {
			Path     string `json:"path"`
			Growing  bool   `json:"growing"`
			Rev      string `json:"rev"`
			MonoPair bool   `json:"monoPair"`
			AssetID  string `json:"assetId"`
		} `json:"access"`
	}
	code, err := p.do(ctx, delegationOf(ctx), "GET", "/api/v1/material/sources/"+url.PathEscape(ref), nil, &d)
	switch {
	case code == http.StatusConflict:
		return Source{}, ErrNotReady
	case code == http.StatusUnprocessableEntity:
		return Source{}, fmt.Errorf("%w: %v", ErrValidation, err)
	case code == http.StatusNotFound:
		return Source{}, ErrNotFound
	case err != nil:
		return Source{}, err
	}
	s := d.Source
	s.Path, s.Rev, s.MonoPair, s.Growing, s.AssetID = d.Access.Path, d.Access.Rev, d.Access.MonoPair, d.Access.Growing, d.Access.AssetID
	if s.Ref == "" {
		s.Ref = ref
	}
	return s, nil
}

// ResultTicket holt eine Ergebniskarte (12 h, nur „Ergebnis anmelden“) und das Ausgabeverzeichnis der Plattform.
func (p *Platform) ResultTicket(ctx context.Context) (ticket, resultDir string, err error) {
	var out struct {
		Ticket    string `json:"ticket"`
		ResultDir string `json:"resultDir"`
	}
	if _, err = p.do(ctx, delegationOf(ctx), "POST", "/api/v1/material/result-tickets", struct{}{}, &out); err != nil {
		return "", "", err
	}
	return out.Ticket, out.ResultDir, nil
}

// ResultSource und Ergebnis wie in `POST /api/v1/material/results`.
type ResultSource struct {
	Ref   string `json:"ref"`
	Title string `json:"title,omitempty"`
	Track string `json:"track,omitempty"`
	In    int64  `json:"in"`
	Out   int64  `json:"out"`
	At    int64  `json:"at"`
}

type ResultBody struct {
	Title       string         `json:"title"`
	Path        string         `json:"path"`
	Rate        Rate           `json:"rate"`
	Sources     []ResultSource `json:"sources"`
	ExternalRef string         `json:"externalRef,omitempty"`
}

// RegisterResult meldet ein fertiges Ergebnis an (mit Ergebniskarte oder Vollmacht als `token`); liefert die Asset-Kennung.
func (p *Platform) RegisterResult(ctx context.Context, token string, b ResultBody) (string, error) {
	var out struct {
		AssetID string `json:"assetId"`
	}
	if _, err := p.do(ctx, token, "POST", "/api/v1/material/results", b, &out); err != nil {
		return "", err
	}
	return out.AssetID, nil
}
