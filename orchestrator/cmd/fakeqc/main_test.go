package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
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

type secret string

func (s secret) Secret(string) string { return string(s) }

type memSet map[string][]byte

func (m memSet) Get(k string) ([]byte, error) {
	if v, ok := m[k]; ok {
		return v, nil
	}
	return nil, module.ErrNotFound
}
func (m memSet) Put(k string, v []byte) error { m[k] = v; return nil }

// Der Eingang prüft über die Attrappe: pass und fail kommen als Bericht an, ohne dass ein Pfad der Attrappe im Eingang steht.
func TestEingangPruftUeberAttrappe(t *testing.T) {
	srv := httptest.NewServer(newHandler("tok"))
	defer srv.Close()
	var m extsvc.Manifest
	raw, _ := json.Marshal(manifest())
	_ = json.Unmarshal(raw, &m)
	// Das echte Gateway ruft die Rollen auf (Pfad aus dem Manifest, Dienst-Token), die Wahl kommt aus den Einstellungen.
	gw := extsvc.NewWithService(m, registry.NodeView{APIBaseURL: srv.URL, InstanceID: "i1"}, secret("tok"), memSet{})
	if err := gw.SetBinding("qc", serviceName); err != nil {
		t.Fatal(err)
	}
	svc := &review.Service{Remote: gw, Tools: &review.Tools{}}
	for file, want := range map[string]string{"/m/gut.mxf": review.OverallPass, "/m/fail.mxf": review.OverallFail} {
		out, err := svc.QCEngineForTest().RunQC(context.Background(), file, review.QCProfile{ID: "standard", Version: 1}, nil)
		if err != nil || out.Overall != want || len(out.Findings) != 1 {
			t.Fatalf("%s: %v %+v", file, err, out)
		}
	}
}
