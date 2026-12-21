package material

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

type fakeMedia struct{}

func (fakeMedia) List(_ context.Context, q string) ([]Source, error) {
	if q == "none" {
		return nil, nil
	}
	return []Source{{Ref: "asset:1", Title: "Beitrag", Frames: 250, Rate: review.Rate{Num: 25, Den: 1}, HasVideo: true, AudioStreams: 2}}, nil
}

func (fakeMedia) Resolve(_ context.Context, ref string) (Source, error) {
	switch ref {
	case "asset:1":
		return Source{Ref: ref, Title: "Beitrag", Frames: 250, Rate: review.Rate{Num: 25, Den: 1}, HasVideo: true, AudioStreams: 2, Path: "/media/a.mxf"}, nil
	case "rec:1":
		return Source{}, ErrNotReady
	}
	return Source{}, ErrInvalid
}

type routes struct {
	mux  *http.ServeMux
	auth map[string]module.Auth
}

func (r *routes) Handle(p string, a module.Auth, h http.HandlerFunc) {
	r.mux.HandleFunc(p, h)
	r.auth[p] = a
}

func setup(t *testing.T) *routes {
	t.Helper()
	r := &routes{mux: http.NewServeMux(), auth: map[string]module.Auth{}}
	if err := (&Module{Media: fakeMedia{}}).Mount(r, module.Deps{}); err != nil {
		t.Fatal(err)
	}
	return r
}

func get(r *routes, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func TestRoutesNeedTheReadFeature(t *testing.T) {
	r := setup(t)
	for _, p := range []string{"GET /api/v1/material/sources", "GET /api/v1/material/sources/{ref}"} {
		a, ok := r.auth[p]
		if !ok || a.Kind != module.AuthFeature || len(a.Features) != 1 || a.Features[0] != FeatureRead {
			t.Errorf("%s: auth = %+v, want feature %s", p, a, FeatureRead)
		}
	}
}

func TestSourcesListAndDetail(t *testing.T) {
	r := setup(t)
	w := get(r, "/api/v1/material/sources")
	var list struct{ Sources []Source }
	if json.Unmarshal(w.Body.Bytes(), &list) != nil || w.Code != 200 || len(list.Sources) != 1 || list.Sources[0].Frames != 250 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if w := get(r, "/api/v1/material/sources?q=none"); w.Body.String() == "" || !json.Valid(w.Body.Bytes()) || !contains(w.Body.String(), `"sources":[]`) {
		t.Errorf("empty list must be [] not null: %s", w.Body)
	}
	w = get(r, "/api/v1/material/sources/asset:1")
	var d Detail
	if json.Unmarshal(w.Body.Bytes(), &d) != nil || d.Access.Path != "/media/a.mxf" || d.Source.AudioStreams != 2 || d.Access.Growing {
		t.Fatalf("detail: %d %s", w.Code, w.Body)
	}
	if contains(w.Body.String(), `"Path"`) {
		t.Error("path only inside access")
	}
}

func TestErrorMapping(t *testing.T) {
	r := setup(t)
	if w := get(r, "/api/v1/material/sources/rec:1"); w.Code != http.StatusConflict {
		t.Errorf("not ready = %d, want 409", w.Code)
	}
	if w := get(r, "/api/v1/material/sources/bogus"); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("invalid ref = %d, want 422", w.Code)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
