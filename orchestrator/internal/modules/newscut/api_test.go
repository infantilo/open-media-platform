package newscut

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

type muxRoutes struct{ mux *http.ServeMux }

func (r muxRoutes) Handle(p string, _ module.Auth, h http.HandlerFunc) { r.mux.HandleFunc(p, h) }

// Projekt anlegen, speichern (mit Revisionsschutz), rendern, als Asset registrieren.
func TestProjectToRenderedAsset(t *testing.T) {
	tl := needFFmpeg(t)
	db := dbtest.Open(t)
	reg := module.NewRegistry()
	if err := reg.Register(&Module{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := reg.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "q.mp4")
	numbered(t, file, 100, 20, "-c:v", "libx264", "-c:a", "aac")
	assets := asset.NewStore(db)
	m := &Module{DataDir: filepath.Join(dir, "data"), Assets: assets, Media: &fakeMedia{path: file, t: tl, frames: 100}}
	mux := http.NewServeMux()
	if err := m.Mount(muxRoutes{mux}, module.Deps{DB: db}); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, want int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/newscut"+path, strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	id := call("POST", "/projects", `{"title":"Beitrag","rate":{"num":25,"den":1},"width":320,"height":180}`, 201)["id"].(string)
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM newscut_projects WHERE id=$1`, id) })
	call("POST", "/projects", `{"title":"","rate":{"num":25,"den":1},"width":320,"height":180}`, 422)
	doc := `{"clips":[{"id":"v","track":"v","ref":"asset:q","in":10,"out":35,"at":0},{"id":"a","track":"a1","ref":"asset:q","in":10,"out":35,"at":0}]}`
	call("PUT", "/projects/"+id, `{"title":"Beitrag","revision":1,"doc":`+doc+`}`, 200)
	call("PUT", "/projects/"+id, `{"title":"Beitrag","revision":1,"doc":`+doc+`}`, 409) // veraltet
	call("PUT", "/projects/"+id, `{"title":"Beitrag","revision":2,"doc":{"clips":[{"id":"v","track":"v","ref":"asset:q","in":0,"out":101,"at":0}]}}`, 422)

	if ev := call("GET", "/projects/"+id+"/playout", "", 200)["events"].([]any); len(ev) != 1 {
		t.Fatal(ev)
	}
	call("GET", "/projects/"+id+"/otio", "", 200)
	call("POST", "/projects/"+id+"/render/unsinn", "", 422)
	rid := call("POST", "/projects/"+id+"/render/mp4", "", 202)["id"].(string)
	if ran, err := m.svc.runNextRender(ctx); !ran || err != nil {
		t.Fatal(ran, err)
	}
	r, err := m.svc.st.getRender(ctx, rid)
	if err != nil || r.State != "done" || r.AssetID == "" {
		t.Fatalf("%+v %v", r, err)
	}
	a, err := assets.GetAsset(r.AssetID)
	if err != nil || a.Status != asset.StatusRegistered || a.CurrentVersionID == "" || a.Metadata.System["newscutProject"] != id {
		t.Fatalf("%+v %v", a, err)
	}
	if got := lumas(t, r.Path); len(got) != 25 || !near(got[0], 40) {
		t.Fatalf("%d Bilder, erstes %v", len(got), got[:1])
	}

	voice := filepath.Join(dir, "v.webm")
	run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=2", "-c:a", "libopus", voice)
	src, err := m.svc.voice.Add(ctx, mustOpen(t, voice), pal)
	if err != nil || src.Frames < 49 || src.Frames > 51 {
		t.Fatalf("%+v %v", src, err)
	}
	if _, err := m.svc.voice.Add(ctx, strings.NewReader("#EXTM3U\nfile:///etc/hostname\n"), pal); err == nil {
		t.Fatal("Wiedergabeliste als Aufnahme muss abgelehnt werden")
	}
	call("DELETE", "/projects/"+id, "", 204)
}

func mustOpen(t *testing.T, p string) *os.File {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}
