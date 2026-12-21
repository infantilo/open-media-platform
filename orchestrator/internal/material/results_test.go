package material

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

type fakeAssets struct {
	calls   []string
	meta    asset.Metadata
	title   string
	creator string
	rep     asset.Representation
	status  string
	reason  string
}

func (f *fakeAssets) CreateAsset(t, title, desc, by, org string) (asset.Asset, error) {
	f.calls, f.title, f.creator, f.reason = append(f.calls, "asset"), title, by, desc
	return asset.Asset{ID: "A1", RowVersion: 1}, nil
}
func (f *fakeAssets) CreateVersion(id, parent, reason, by string) (asset.AssetVersion, error) {
	f.calls = append(f.calls, "version")
	return asset.AssetVersion{ID: "V1"}, nil
}
func (f *fakeAssets) CreateRepresentation(r asset.Representation) (asset.Representation, error) {
	f.calls, f.rep = append(f.calls, "rep"), r
	return r, nil
}
func (f *fakeAssets) GetAsset(string) (asset.Asset, error) {
	return asset.Asset{ID: "A1", RowVersion: 2}, nil
}
func (f *fakeAssets) UpdateAssetMetadata(_ string, _ int, m asset.Metadata, _ string) (asset.Asset, error) {
	f.calls, f.meta = append(f.calls, "meta"), m
	return asset.Asset{}, nil
}
func (f *fakeAssets) PublishVersion(string) (asset.AssetVersion, error) {
	f.calls = append(f.calls, "publish")
	return asset.AssetVersion{}, nil
}
func (f *fakeAssets) UpdateAssetStatus(_ string, _ int, s, _ string) (asset.Asset, error) {
	f.calls, f.status = append(f.calls, "status"), s
	return asset.Asset{}, nil
}

func TestRegisterResultKeepsTheProvenance(t *testing.T) {
	f := &fakeAssets{}
	id, err := RegisterResult(f, ResultInput{Title: "Beitrag", Producer: "cutter", Actor: "anna", Path: "/x/a.mp4", Rate: review.Rate{Num: 25, Den: 1},
		Sources: []ResultSource{{Ref: "asset:7", Title: "Rohmaterial", Track: "V1", In: 10, Out: 60, At: 0}}, Extra: map[string]any{"producerRef": "p-1", "sources": "böse"}})
	if err != nil || id != "A1" {
		t.Fatalf("%q %v", id, err)
	}
	if got := strings.Join(f.calls, ","); got != "asset,version,rep,meta,publish,status" {
		t.Errorf("order = %s", got)
	}
	if f.status != asset.StatusRegistered || f.creator != "anna" || f.reason != "cutter" || f.rep.Container != "mp4" {
		t.Errorf("status %q creator %q reason %q container %q", f.status, f.creator, f.reason, f.rep.Container)
	}
	src, _ := f.meta.System["sources"].([]map[string]any)
	if len(src) != 1 || src[0]["ref"] != "asset:7" || src[0]["out"] != int64(60) {
		t.Errorf("provenance = %#v (a caller-supplied Extra key must not override it)", f.meta.System["sources"])
	}
	if f.meta.System["producer"] != "cutter" || f.meta.System["producerRef"] != "p-1" {
		t.Errorf("system metadata = %#v", f.meta.System)
	}
}

type viaRoutes struct {
	mux *http.ServeMux
}

func (r viaRoutes) Handle(p string, _ module.Auth, h http.HandlerFunc) { r.mux.HandleFunc(p, h) }

func resultRig(t *testing.T) (*http.ServeMux, *fakeAssets, string) {
	t.Helper()
	dir := t.TempDir()
	f := &fakeAssets{}
	mux := http.NewServeMux()
	if err := (&Module{Media: fakeMedia{}, Assets: f, ResultDir: dir}).Mount(viaRoutes{mux}, module.Deps{}); err != nil {
		t.Fatal(err)
	}
	return mux, f, dir
}

func post(mux *http.ServeMux, user, via, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/v1/material/results", strings.NewReader(body))
	ctx := module.WithUser(context.Background(), user)
	if via != "" {
		ctx = module.WithVia(ctx, via)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r.WithContext(ctx))
	return w
}

func TestCreateResultRegistersAnAssetForTheServiceAndPerson(t *testing.T) {
	mux, f, dir := resultRig(t)
	file := filepath.Join(dir, "out.mp4")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := post(mux, "anna", "cutter", `{"title":"Beitrag","path":"`+file+`","rate":{"num":25,"den":1},"sources":[{"ref":"asset:1","in":0,"out":50,"at":0}],"externalRef":"p9"}`)
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"assetId":"A1"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if f.creator != "anna" || f.reason != "cutter" || f.meta.System["producer"] != "cutter" {
		t.Errorf("creator %q producer %v", f.creator, f.meta.System["producer"])
	}
	// ohne Vollmacht: Erzeuger „api“
	post(mux, "anna", "", `{"title":"B","path":"`+file+`"}`)
	if f.reason != "api" {
		t.Errorf("producer without delegation = %q", f.reason)
	}
}

func TestCreateResultRejectsFilesOutsideTheResultDir(t *testing.T) {
	mux, f, dir := resultRig(t)
	outside := filepath.Join(t.TempDir(), "geheim.mp4")
	_ = os.WriteFile(outside, []byte("s"), 0o600)
	link := filepath.Join(dir, "link.mp4")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]string{"outside": outside, "symlink out": link, "relative": "out.mp4", "dotdot": dir + "/../x.mp4", "dir itself": dir, "missing": dir + "/gibtsnicht.mp4", "passwd": "/etc/passwd"} {
		w := post(mux, "anna", "cutter", `{"title":"B","path":"`+p+`"}`)
		if w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d, want 422", name, w.Code)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("nothing may be registered, got %v", f.calls)
	}
	if w := post(mux, "anna", "cutter", `{"path":"`+outside+`"}`); w.Code != http.StatusBadRequest {
		t.Errorf("without title: %d, want 400", w.Code)
	}
}

func TestResultRouteNeedsTheWriteFeature(t *testing.T) {
	r := setup(t)
	a := r.auth["POST /api/v1/material/results"]
	if a.Kind != module.AuthFeature || a.Features[0] != FeatureWrite {
		t.Errorf("auth = %+v", a)
	}
}

type fakeTickets struct{ svc, user string }

func (f *fakeTickets) IssueResultTicket(svc, user string) (string, error) {
	f.svc, f.user = svc, user
	return "s1.deleg.karte", nil
}

func TestResultTicketOnlyForAServiceOnBehalfOfAPerson(t *testing.T) {
	ft := &fakeTickets{}
	mux := http.NewServeMux()
	if err := (&Module{Media: fakeMedia{}, Assets: &fakeAssets{}, ResultDir: t.TempDir(), Tickets: ft}).Mount(viaRoutes{mux}, module.Deps{}); err != nil {
		t.Fatal(err)
	}
	do := func(user, via string) int {
		r := httptest.NewRequest("POST", "/api/v1/material/result-tickets", nil)
		ctx := module.WithUser(context.Background(), user)
		if via != "" {
			ctx = module.WithVia(ctx, via)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		return w.Code
	}
	if c := do("anna", ""); c != http.StatusNotImplemented {
		t.Errorf("a person without a service: %d, want 501", c)
	}
	if c := do("anna", "cutter"); c != http.StatusOK || ft.svc != "cutter" || ft.user != "anna" {
		t.Errorf("%d svc=%q user=%q", c, ft.svc, ft.user)
	}
}

// Der Standard-Ausgabeordner ist relativ (data/material-out); die Prüfung muss auch dann gegen absolute Pfade der Dienste greifen.
func TestCheckResultPathWithRelativeRoot(t *testing.T) {
	wd, _ := os.Getwd()
	base := t.TempDir()
	if err := os.Chdir(base); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	_ = os.MkdirAll("out", 0o755)
	f := filepath.Join(base, "out", "a.mp4")
	_ = os.WriteFile(f, []byte("x"), 0o600)
	if _, err := CheckResultPath("out", f); err != nil {
		t.Errorf("Datei im relativen Ausgabeordner abgelehnt: %v", err)
	}
	other := filepath.Join(base, "andere.mp4")
	_ = os.WriteFile(other, []byte("x"), 0o600)
	if _, err := CheckResultPath("out", other); err == nil {
		t.Error("Datei außerhalb angenommen")
	}
}
