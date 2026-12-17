package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

// Die Attrappe erfüllt den Vertrag `qc` mit eigenen Pfaden und Namen.
func TestFakeQCErfuelltVertrag(t *testing.T) {
	srv := httptest.NewServer(newHandler("tok"))
	defer srv.Close()
	resp, err := srv.Client().Get(srv.URL + "/service.json")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	var m extsvc.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckContract(); err != nil {
		t.Fatalf("Vertrag: %v", err)
	}
	// ohne Token gesperrt
	r2, _ := srv.Client().Post(srv.URL+"/api/v7/pruefungen", "application/json", strings.NewReader(`{"file":"/x"}`))
	if r2.StatusCode != 401 {
		t.Fatalf("ohne Token: %d", r2.StatusCode)
	}
}

// roleCaller ruft die Rollen anhand des Manifests auf, wie es das Gateway tut (Pfad aus der Rolle, nie fest verdrahtet).
type roleCaller struct {
	base, token string
	m           extsvc.Manifest
}

func (c roleCaller) Bindings() map[string]string { return map[string]string{"qc": serviceName} }
func (c roleCaller) CallRole(ctx context.Context, kind, role string, params []string, body any, _ string) (int, []byte, error) {
	for _, r := range c.m.Routes {
		if r.Role != role {
			continue
		}
		path := r.Path
		for _, p := range params {
			i, j := strings.Index(path, "{"), strings.Index(path, "}")
			path = path[:i] + p + path[j+1:]
		}
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequestWithContext(ctx, r.Method, c.base+c.m.Base+path, rd)
		req.Header.Set(tokenHeader, c.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b, nil
	}
	return 0, nil, fmt.Errorf("Rolle %q fehlt", role)
}

// Der Eingang prüft über die Attrappe: pass und fail kommen als Bericht an, ohne dass ein Pfad der Attrappe im Eingang steht.
func TestEingangPruftUeberAttrappe(t *testing.T) {
	srv := httptest.NewServer(newHandler("tok"))
	defer srv.Close()
	var m extsvc.Manifest
	raw, _ := json.Marshal(manifest())
	_ = json.Unmarshal(raw, &m)
	svc := &review.Service{Remote: roleCaller{base: srv.URL, token: "tok", m: m}, Tools: &review.Tools{}}
	for file, want := range map[string]string{"/m/gut.mxf": review.OverallPass, "/m/fail.mxf": review.OverallFail} {
		out, err := svc.QCEngineForTest().RunQC(context.Background(), file, review.QCProfile{ID: "standard", Version: 1}, nil)
		if err != nil || out.Overall != want || len(out.Findings) != 1 {
			t.Fatalf("%s: %v %+v", file, err, out)
		}
	}
}
