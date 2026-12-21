package newscut

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakePlatform spielt die Plattform-API nach: Material lesen, Ergebniskarte holen, Ergebnis anmelden. Jeder Aufruf muss eine Vollmacht tragen;
// das Anmelden gilt nur mit der Karte (nicht mit der Vollmacht) — wie bei der echten Plattform.
type fakePlatform struct {
	mu        sync.Mutex
	file      string
	resultDir string
	results   []ResultBody
	tickets   int
}

func (f *fakePlatform) handler() http.Handler {
	mux := http.NewServeMux()
	need := func(h http.HandlerFunc, want string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+want {
				http.Error(w, `{"error":"keine Vollmacht"}`, http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /api/v1/material/sources/{ref}", need(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("ref") != "asset:q" {
			http.Error(w, `{"error":"unbekannt"}`, http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"source": map[string]any{"ref": "asset:q", "title": "Q", "frames": 100, "rate": map[string]int{"num": 25, "den": 1}, "hasVideo": true, "audioStreams": 1, "width": 64, "height": 36},
			"access": map[string]any{"path": f.file, "growing": false, "rev": "r1", "assetId": "q"},
		})
	}, "deleg"))
	mux.HandleFunc("POST /api/v1/material/result-tickets", need(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.tickets++
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"ticket": "karte", "resultDir": f.resultDir})
	}, "deleg"))
	mux.HandleFunc("POST /api/v1/material/results", need(func(w http.ResponseWriter, r *http.Request) {
		var b ResultBody
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		f.results = append(f.results, b)
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"assetId":"A1"}`))
	}, "karte"))
	return mux
}

// Projekt anlegen, speichern (mit Revisionsschutz), rendern, Ergebnis über die Plattform-API anmelden.
func TestProjectToRenderedAsset(t *testing.T) {
	needFFmpeg(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "q.mp4")
	numbered(t, file, 100, 20, "-c:v", "libx264", "-c:a", "aac")
	fp := &fakePlatform{file: file, resultDir: filepath.Join(dir, "out")}
	ts := httptest.NewServer(fp.handler())
	defer ts.Close()
	svc := New(Config{DataDir: filepath.Join(dir, "data"), PlatformURL: ts.URL})
	rt := &MuxRoutes{Mux: http.NewServeMux()}
	if err := Mount(rt, svc); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	call := func(method, path, body string, want int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set(HUser, "anna")
		req.Header.Set(HDelegation, "deleg")
		w := httptest.NewRecorder()
		rt.Mux.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	id := call("POST", "/projects", `{"title":"Beitrag","rate":{"num":25,"den":1},"width":320,"height":180}`, 201)["id"].(string)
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
	// Der Auftrag läuft später ohne Vollmacht (die gilt nur zwei Minuten): er trägt Quellen und Ergebniskarte selbst
	if ran, err := svc.runNextRender(ctx); !ran || err != nil {
		t.Fatal(ran, err)
	}
	r, err := svc.st.getRender(ctx, rid)
	if err != nil || r.State != "done" || r.AssetID != "A1" {
		t.Fatalf("%+v %v", r, err)
	}
	if filepath.Dir(r.Path) != fp.resultDir {
		t.Errorf("Ergebnis liegt in %s, erwartet das Ausgabeverzeichnis %s", r.Path, fp.resultDir)
	}
	if len(fp.results) != 1 || fp.results[0].Title != "Beitrag" || len(fp.results[0].Sources) != 2 || fp.results[0].Sources[0].Ref != "asset:q" || fp.tickets != 1 {
		t.Fatalf("angemeldet: %+v, Karten %d", fp.results, fp.tickets)
	}
	if got := lumas(t, r.Path); len(got) != 25 || !near(got[0], 40) {
		t.Fatalf("%d Bilder, erstes %v", len(got), got[:1])
	}
	if rec, err := svc.st.getRender(ctx, rid); err != nil || rec.Ticket != "" {
		t.Errorf("die Karte muss nach dem Anmelden vergessen werden: %+v %v", rec, err)
	}
	// ohne Vollmacht kann der Dienst nichts anfordern
	req := httptest.NewRequest("POST", "/projects/"+id+"/render/mp4", nil)
	w := httptest.NewRecorder()
	rt.Mux.ServeHTTP(w, req)
	if w.Code == http.StatusAccepted {
		t.Errorf("Render ohne Vollmacht angenommen")
	}

	voice := filepath.Join(dir, "v.webm")
	run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=2", "-c:a", "libopus", voice)
	src, err := svc.voice.Add(ctx, mustOpen(t, voice), pal)
	if err != nil || src.Frames < 49 || src.Frames > 51 {
		t.Fatalf("%+v %v", src, err)
	}
	if _, err := svc.voice.Add(ctx, strings.NewReader("#EXTM3U\nfile:///etc/hostname\n"), pal); err == nil {
		t.Fatal("Wiedergabeliste als Aufnahme muss abgelehnt werden")
	}
	call("DELETE", "/projects/"+id, "", 204)
	call("GET", "/projects/"+id, "", 404)
}

func TestRoutesCarryFeaturesAndBodyLimits(t *testing.T) {
	svc := New(Config{DataDir: t.TempDir(), PlatformURL: "http://127.0.0.1:1"})
	rt := &MuxRoutes{Mux: http.NewServeMux()}
	if err := Mount(rt, svc); err != nil {
		t.Fatal(err)
	}
	by := map[string]RouteInfo{}
	for _, r := range rt.Routes {
		if len(r.Features) == 0 {
			t.Errorf("%s %s ohne Funktionsrecht", r.Method, r.Path)
		}
		for _, f := range r.Features {
			if !strings.HasPrefix(f, "newscut.") {
				t.Errorf("%s %s: Recht %q gehört nicht zu newscut", r.Method, r.Path, f)
			}
		}
		by[r.Method+" "+r.Path] = r
	}
	if by["POST /projects/{id}/voice"].MaxBody != maxVoiceBytes+1 || by["GET /media/{key}/{n}"].MaxBody != -1 {
		t.Errorf("Körpergrenzen: %+v %+v", by["POST /projects/{id}/voice"], by["GET /media/{key}/{n}"])
	}
	if by["POST /projects/{id}/render/{profile}"].Features[0] != "newscut.render" || by["PUT /projects/{id}"].Features[0] != "newscut.edit" {
		t.Error("Rechte der Routen vertauscht")
	}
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
