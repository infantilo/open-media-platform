package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	fd "github.com/infantilo/open-media-platform/functiondirectory"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/config"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/funcdir"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

type fakeFunctionDirectory struct {
	calls []string
	err   error
}

func (f *fakeFunctionDirectory) Snapshot() (funcdir.View, error) {
	f.calls = append(f.calls, "snapshot")
	return funcdir.View{Arch: "amd64"}, f.err
}
func (f *fakeFunctionDirectory) AddURL(_ context.Context, _, _, location string, internal bool) (funcdir.Source, error) {
	f.calls = append(f.calls, "url "+location)
	return funcdir.Source{ID: "s"}, f.err
}
func (f *fakeFunctionDirectory) AddFile(_, name string, data []byte, _ bool) (funcdir.Source, error) {
	f.calls = append(f.calls, "file "+name+" "+string(data))
	return funcdir.Source{ID: "s"}, f.err
}
func (f *fakeFunctionDirectory) Remove(_, id string) error {
	f.calls = append(f.calls, "remove "+id)
	return f.err
}
func (f *fakeFunctionDirectory) Refresh(_ context.Context, id string) error {
	f.calls = append(f.calls, "refresh "+id)
	return f.err
}
func (f *fakeFunctionDirectory) Import(_ string, r funcdir.ImportRequest) (funcdir.Job, error) {
	f.calls = append(f.calls, "import "+r.ID+" "+strings.Join(r.Permissions, ","))
	return funcdir.Job{ID: "j"}, f.err
}

func functionDirectoryHandler(t *testing.T, d FunctionDirectory, open bool, a fakeAuthSvc, z fakeAuthzSvc) http.Handler {
	return NewHandler(config.Config{UIDir: t.TempDir(), BootstrapOpen: open}, fakeNodeLister{}, fakeEventSubscriber{ch: make(chan sse.Event)}, &fakeGraphService{}, fakeLayoutStore{}, fakeSnapshotService{}, fakeLauncherService{}, fakeConsoleResolver{}, nil, a, z, &fakeAuditSvc{}, &fakeAuditSvc{}, fakeHostRegistry{}, fakeHostMetrics{}, fakeHostHistory{}, fakeWorkflowService{}, fakePlacementAdvisor{}, fakeProfileReader{}, placement.Thresholds{}, fakeNodeSettingsStore{}, fakeBackupSvc{}, fakeSupervisorClient{}, fakeClusterService{isLeader: true}, nil, nil, nil, nil, nil, nil, WithFunctionDirectory(d))
}

var functionDirectoryRoutes = [][3]string{
	{"GET", "/api/v1/function-directory", ""},
	{"POST", "/api/v1/function-directory/sources", `{"location":"https://x.example/index.json"}`},
	{"POST", "/api/v1/function-directory/sources", `{"name":"n","document":{"a":1}}`},
	{"DELETE", "/api/v1/function-directory/sources/s1", ""},
	{"POST", "/api/v1/function-directory/sources/s1/refresh", ""},
	{"POST", "/api/v1/function-directory/imports", `{"id":"fn","permissions":["mxl-write"]}`},
}

func call(h http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Auch die lesende Route ist nur für Administratoren.
func TestFunctionDirectoryIsAdminOnly(t *testing.T) {
	d := &fakeFunctionDirectory{}
	user := functionDirectoryHandler(t, d, false, fakeAuthSvc{userCount: 1, principal: auth.Principal{Username: "ole"}}, fakeAuthzSvc{allowed: false})
	anon := functionDirectoryHandler(t, d, false, fakeAuthSvc{userCount: 1, authenticateErr: errors.New("nein")}, fakeAuthzSvc{allowed: true})
	for _, r := range functionDirectoryRoutes {
		if rec := call(user, r[0], r[1], r[2], "x"); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s ohne Adminrecht: %d", r[0], r[1], rec.Code)
		}
		if rec := call(anon, r[0], r[1], r[2], ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s ohne Anmeldung: %d", r[0], r[1], rec.Code)
		}
	}
	if len(d.calls) != 0 {
		t.Errorf("Dienst wurde aufgerufen: %v", d.calls)
	}
}

func TestFunctionDirectoryRoutes(t *testing.T) {
	d := &fakeFunctionDirectory{}
	h := functionDirectoryHandler(t, d, true, fakeAuthSvc{}, fakeAuthzSvc{})
	for i, want := range []int{200, 201, 201, 200, 200, 202} {
		r := functionDirectoryRoutes[i]
		if rec := call(h, r[0], r[1], r[2], ""); rec.Code != want || !json.Valid(rec.Body.Bytes()) {
			t.Errorf("%s %s: %d %s", r[0], r[1], rec.Code, rec.Body)
		}
	}
	want := `snapshot|url https://x.example/index.json|file n {"a":1}|remove s1|refresh s1|import fn mxl-write`
	if got := strings.Join(d.calls, "|"); got != want {
		t.Errorf("Aufrufe %s", got)
	}
	d.calls = nil
	for _, body := range []string{"", "{}", `{"location":"x","document":{}}`, `{"document":"` + strings.Repeat("a", fd.MaxDocumentBytes+100<<10) + `"}`} {
		if rec := call(h, "POST", "/api/v1/function-directory/sources", body, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%.40q: %d", body, rec.Code)
		}
	}
	if len(d.calls) != 0 {
		t.Errorf("%v", d.calls)
	}
	for err, code := range map[error]int{
		funcdir.ErrUnknownSource: 404, funcdir.ErrUnknownEntry: 404, funcdir.ErrFixedSource: 409, funcdir.ErrChanged: 409,
		funcdir.ErrApproval: 409, funcdir.ErrBusy: 409, funcdir.ErrRefused: 422,
	} {
		d.err = err
		if rec := call(h, "POST", "/api/v1/function-directory/imports", `{}`, ""); rec.Code != code {
			t.Errorf("%v: %d, erwartet %d", err, rec.Code, code)
		}
	}
}

// Wer von Hand importiert, kann keine Herkunft aus dem Verzeichnis vortäuschen.
func TestPostCatalogIgnoresDirectoryOrigin(t *testing.T) {
	h := functionDirectoryHandler(t, &fakeFunctionDirectory{}, true, fakeAuthSvc{}, fakeAuthzSvc{})
	rec := call(h, "POST", "/api/v1/catalog", `{"type":"w","runner":"podman","image":"x","vendor":"A","softwareVersion":"1","license":"MIT","superseded":true,"directory":{"source":"gefälscht"}}`, "")
	var got launcher.CatalogEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("%d %v", rec.Code, err)
	}
	if got.Directory != nil || got.Superseded {
		t.Errorf("%+v", got)
	}
}
