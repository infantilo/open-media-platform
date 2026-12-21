package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/material"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/extsvc"
)

// perPersonFeatures: nur anna hat `material.write`.
type perPersonFeatures struct {
	featureAuthz
	allowed map[string]bool
}

func (p *perPersonFeatures) HasFeature(user, feature string) (bool, error) {
	return p.allowed[user+"|"+feature], nil
}

type recordingAssets struct {
	mu                sync.Mutex
	creator, producer string
	sources           int
}

func (r *recordingAssets) CreateAsset(_, _, reason, by, _ string) (asset.Asset, error) {
	r.mu.Lock()
	r.creator, r.producer = by, reason
	r.mu.Unlock()
	return asset.Asset{ID: "A1", RowVersion: 1}, nil
}
func (r *recordingAssets) CreateVersion(string, string, string, string) (asset.AssetVersion, error) {
	return asset.AssetVersion{ID: "V1"}, nil
}
func (r *recordingAssets) CreateRepresentation(x asset.Representation) (asset.Representation, error) {
	return x, nil
}
func (r *recordingAssets) GetAsset(string) (asset.Asset, error) {
	return asset.Asset{ID: "A1", RowVersion: 2}, nil
}
func (r *recordingAssets) UpdateAssetMetadata(_ string, _ int, m asset.Metadata, _ string) (asset.Asset, error) {
	r.mu.Lock()
	r.sources = len(m.System["sources"].([]map[string]any))
	r.mu.Unlock()
	return asset.Asset{}, nil
}
func (r *recordingAssets) PublishVersion(string) (asset.AssetVersion, error) {
	return asset.AssetVersion{}, nil
}
func (r *recordingAssets) UpdateAssetStatus(string, int, string, string) (asset.Asset, error) {
	return asset.Asset{}, nil
}

// Ablauf wie im Betrieb: Person → Gateway → Testdienst („Schnitt“) → Plattform-API mit der Vollmacht → Ergebnis als Asset mit Herkunft.
func TestServiceRendersInThePersonsNameAndTheResultLandsAsAnAsset(t *testing.T) {
	resultDir := t.TempDir()
	file := filepath.Join(resultDir, "beitrag.mp4")
	if err := os.WriteFile(file, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	signer := auth.NewSigner([]byte("k"))
	tokens := delegTokens{signer}

	// --- der Testdienst
	var platformURL string
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/service.json":
			_ = json.NewEncoder(w).Encode(extsvc.Manifest{
				Name: "cutter", Version: 1, Base: "/service",
				Features: []module.FeatureDef{{ID: "cutter.render", Label: map[string]string{"de": "x"}}},
				Routes:   []extsvc.RouteDef{{Method: "POST", Path: "/render", Features: []string{"cutter.render"}}},
				Delegate: []extsvc.DelegateRule{{Method: "POST", Path: "/api/v1/material/results"}},
			})
		case "/service/render":
			body, _ := json.Marshal(map[string]any{"title": "Beitrag", "path": file, "rate": map[string]int{"num": 25, "den": 1},
				"sources": []map[string]any{{"ref": "asset:1", "in": 0, "out": 100, "at": 0}}, "externalRef": "proj-1"})
			req, _ := http.NewRequest("POST", platformURL+"/api/v1/material/results", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+r.Header.Get(extsvc.HDelegation)) // die Vollmacht aus dem Gateway
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			defer resp.Body.Close()
			w.WriteHeader(resp.StatusCode)
			_, _ = io.Copy(w, resp.Body)
		}
	}))
	defer service.Close()

	// --- Gateway
	gw := extsvc.New(extsvc.Services{Nodes: extNodes{{ID: "n1", Online: true, APIBaseURL: service.URL, InstanceID: "i1"}}, Secrets: extSecrets{}, Tokens: tokens, Now: time.Now})
	gwMux := http.NewServeMux()
	if err := gw.Mount(plainRoutes{gwMux}, module.Deps{Access: extAccess{can: true}}); err != nil {
		t.Fatal(err)
	}
	gw.RefreshForTest(context.Background())

	// --- Plattform: Anmeldung des Kerns mit Vollmacht, Material-Modul
	assets := &recordingAssets{}
	az := &perPersonFeatures{allowed: map[string]bool{"anna|material.write": true}}
	gate := &authGate{auth: delegAuth{fakeAuthSvc{userCount: 1}}, authz: az, audit: &auditSpy{}, nodes: fakeNodeLister{}, delegation: gw}
	platformMux := http.NewServeMux()
	if err := (&material.Module{Assets: assets, ResultDir: resultDir, Media: nil}).Mount(moduleRoutes{mux: platformMux, g: gate}, module.Deps{}); err != nil {
		t.Fatal(err)
	}
	platform := httptest.NewServer(platformMux)
	defer platform.Close()
	platformURL = platform.URL

	render := func(user string) (int, string) {
		req := httptest.NewRequest("POST", "/api/v1/ext/cutter/render", nil)
		w := httptest.NewRecorder()
		gwMux.ServeHTTP(w, req.WithContext(module.WithUser(req.Context(), user)))
		return w.Code, w.Body.String()
	}

	code, body := render("anna")
	if code != http.StatusCreated || !strings.Contains(body, `"assetId":"A1"`) {
		t.Fatalf("anna: %d %s", code, body)
	}
	assets.mu.Lock()
	creator, producer, sources := assets.creator, assets.producer, assets.sources
	assets.mu.Unlock()
	if creator != "anna" || producer != "cutter" || sources != 1 {
		t.Errorf("asset made by %q via %q with %d sources — want anna via cutter with 1 source", creator, producer, sources)
	}

	// bob darf nicht anlegen: der Dienst kann es in seinem Namen auch nicht
	if code, _ := render("bob"); code != http.StatusForbidden {
		t.Errorf("bob via the service: %d, want 403", code)
	}
}

// plainRoutes hängt Routen ohne Anmeldung ein (die Person steht schon im Kontext) — die Anmeldung des Kerns ist hier nicht der Prüfling.
type plainRoutes struct{ mux *http.ServeMux }

func (p plainRoutes) Handle(pattern string, _ module.Auth, h http.HandlerFunc) {
	p.mux.HandleFunc(pattern, h)
}
