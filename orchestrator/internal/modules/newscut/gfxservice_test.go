package newscut

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

func TestGfxAusMarke(t *testing.T) {
	ok := Gfx{ID: "a", Ref: "x", Len: 100, Steps: []int64{30}, Out: 80}
	if p := validateGraphics([]Gfx{ok}); len(p) != 0 {
		t.Fatalf("gültige Aus-Marke abgelehnt: %v", p)
	}
	for _, out := range []int64{-1, 30, 20, 100, 120} {
		g := ok
		g.Out = out
		if p := validateGraphics([]Gfx{g}); len(p) == 0 {
			t.Errorf("Aus-Marke %d angenommen", out)
		}
	}
	// eingebauter Anbieter: Ausblendung beginnt an der Marke
	s := gfxSchedule(Gfx{Len: 100, Out: 60}, review.Rate{Num: 25, Den: 1}, 400)
	if s[len(s)-1].Timestamp != 2400 {
		t.Fatalf("Zeitplan mit Aus-Marke: %+v", s)
	}
	// Renderdienst: Zeitplan mit Marken, ohne Marken „auto“
	if extSchedule(Gfx{Len: 100}) != "auto" {
		t.Error("ohne Marken nicht auto")
	}
	b, _ := json.Marshal(extSchedule(Gfx{Len: 100, Steps: []int64{30}, Out: 80}))
	if string(b) != `{"outFrame":80,"steps":[30]}` {
		t.Errorf("Zeitplan %s", b)
	}
}

func TestExtFormat(t *testing.T) {
	for _, c := range []struct {
		num, w, h int
		want      string
	}{{25, 1920, 1080, "1080p25"}, {50, 1280, 720, "1080p50"}, {25, 3840, 2160, "2160p25"}, {50, 1080, 1920, "1080x1920p50"}, {25, 1080, 1080, "1080x1080p25"}} {
		got, err := extFormat(review.Rate{Num: int64(c.num), Den: 1}, c.w, c.h)
		if err != nil || got != c.want {
			t.Errorf("%d %dx%d: %q %v", c.num, c.w, c.h, got, err)
		}
	}
	if _, err := extFormat(review.Rate{Num: 30000, Den: 1001}, 1920, 1080); !errors.Is(err, ErrValidation) {
		t.Error("29,97 angenommen")
	}
	if _, err := extFormat(review.Rate{Num: 25, Den: 1}, 1440, 1080); !errors.Is(err, ErrValidation) {
		t.Error("4:3 angenommen")
	}
}

func TestWithDefaults(t *testing.T) {
	schema := json.RawMessage(`{"properties":{"name":{"default":"N"},"title":{"default":"T"},"style":{"type":"object","properties":{"color":{"default":"#fff"},"size":{"default":2}}}}}`)
	out := withDefaults(schema, map[string]json.RawMessage{"name": json.RawMessage(`"Anna"`), "style": json.RawMessage(`{"size":5}`)})
	b, _ := json.Marshal(out)
	if string(b) != `{"name":"Anna","style":{"color":"#fff","size":5},"title":"T"}` {
		t.Fatalf("%s", b)
	}
}

func TestAnbieterErkennung(t *testing.T) {
	root := t.TempDir()
	mk := func(id, manifest string, files map[string]string) {
		d := filepath.Join(root, id)
		_ = os.MkdirAll(d, 0o755)
		_ = os.WriteFile(filepath.Join(d, id+".ograf.json"), []byte(manifest), 0o644)
		for n, c := range files {
			_ = os.MkdirAll(filepath.Dir(filepath.Join(d, n)), 0o755)
			_ = os.WriteFile(filepath.Join(d, n), []byte(c), 0o644)
		}
	}
	mk("szene", `{"name":"Szene"}`, map[string]string{"scene.json": `{}`})
	mk("code", `{"name":"Code","main":"g.js"}`, map[string]string{"g.js": `export default class extends HTMLElement {}`})
	mk("iframe", `{"name":"Iframe","main":"g.js"}`, map[string]string{"g.js": `x`, "resources/index.html": `<html>`})
	mk("eval", `{"name":"Eval","main":"g.js"}`, map[string]string{"g.js": `x`, "lib/lottie.js": `var f = eval("1")`})

	byID := func(l []Template) map[string]Template {
		m := map[string]Template{}
		for _, x := range l {
			m[x.ID] = x
		}
		return m
	}
	m := byID(annotate(root, listTemplates(root), nil, true, "builtin"))
	for id, want := range map[string]string{"szene": "builtin", "code": "builtin", "iframe": "renderer", "eval": "renderer"} {
		if m[id].Provider != want || m[id].ProviderAuto != want || m[id].NeedsRenderer {
			t.Errorf("%s: %+v", id, m[id])
		}
	}
	if m := byID(annotate(root, listTemplates(root), nil, true, "renderer")); m["code"].Provider != "renderer" || m["szene"].Provider != "builtin" {
		t.Errorf("Vorgabe der Installation: %+v", m["code"])
	}

	// Festlegung schlägt Erkennung; ohne Dienst zeichnet builtin, Bedarf ist markiert
	ps := &providerStore{path: filepath.Join(t.TempDir(), "p.json")}
	if err := ps.set("code", "renderer"); err != nil {
		t.Fatal(err)
	}
	if err := ps.set("szene", "anders"); !errors.Is(err, ErrValidation) {
		t.Error("unbekannter Anbieter angenommen")
	}
	m = byID(annotate(root, listTemplates(root), ps.load(), true, "builtin"))
	if m["code"].Provider != "renderer" || m["code"].ProviderSet != "renderer" || m["code"].ProviderAuto != "builtin" {
		t.Errorf("Festlegung: %+v", m["code"])
	}
	m = byID(annotate(root, listTemplates(root), ps.load(), false, "builtin"))
	if m["iframe"].Provider != "builtin" || !m["iframe"].NeedsRenderer || m["szene"].NeedsRenderer {
		t.Errorf("ohne Dienst: %+v %+v", m["iframe"], m["szene"])
	}
	_ = ps.set("code", "")
	if len(ps.load()) != 0 {
		t.Error("Festlegung nicht entfernt")
	}
}

// fakeRenderer: Renderdienst für Tests (Vorlagen, Vorschau, Aufträge, frames.tar).
func fakeRenderer(t *testing.T, frames int, renders *atomic.Int32, last *atomic.Value) *httptest.Server {
	png := []byte("\x89PNG\r\n\x1a\nxxxx")
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer geheim" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/graphics":
			_, _ = w.Write([]byte(`[{"ref":"lt","name":"Bauchbinde","formats":["1080p25"],"schema":{"properties":{"color":{"default":"red"}}}}]`))
		case r.Method == "POST" && r.URL.Path == "/api/preview":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			last.Store(b)
			if b["frame"].(float64) < 0 {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":"frame"}`))
				return
			}
			_, _ = w.Write(png)
		case r.Method == "POST" && r.URL.Path == "/api/renders":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			last.Store(b)
			renders.Add(1)
			_, _ = w.Write([]byte(`{"id":"job-1"}`))
		case r.Method == "GET" && r.URL.Path == "/api/renders/job-1":
			_, _ = w.Write([]byte(`{"state":"done"}`))
		case r.Method == "GET" && r.URL.Path == "/api/renders/job-1/frames.tar":
			tw := tar.NewWriter(w)
			add := func(name string) {
				_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(png)), Typeflag: tar.TypeReg})
				_, _ = tw.Write(png)
			}
			add("render/job.json")
			add("../../böse.png")
			for i := 0; i < frames; i++ {
				add(fmt.Sprintf("frames/%06d.png", i))
			}
			_ = tw.Close()
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestRenderdienst(t *testing.T) {
	var renders atomic.Int32
	var last atomic.Value
	srv := fakeRenderer(t, 10, &renders, &last)
	defer srv.Close()
	cache := t.TempDir()
	g := newGfxService(srv.URL+"/", "geheim", cache)
	g.poll = 10 * time.Millisecond
	ctx := context.Background()
	r25 := review.Rate{Num: 25, Den: 1}
	gx := Gfx{ID: "a", Ref: "lt", At: 50, Len: 10, Out: 7, Data: json.RawMessage(`{"name":"Anna"}`)}

	png, err := g.preview(ctx, gx, "1080p25", r25, 4)
	if err != nil || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatalf("Vorschau: %v", err)
	}
	b := last.Load().(map[string]any)
	data, _ := json.Marshal(b["data"])
	sched, _ := json.Marshal(b["schedule"])
	if b["frame"].(float64) != 4 || b["at"].(float64) != 160 || b["durationFrames"].(float64) != 10 ||
		string(data) != `{"color":"red","name":"Anna"}` || string(sched) != `{"outFrame":7}` {
		t.Fatalf("Vorschau-Auftrag: %v", b)
	}
	if _, err := g.preview(ctx, Gfx{ID: "a", Ref: "lt", Len: 10}, "2160p25", r25, 0); !errors.Is(err, ErrValidation) {
		t.Errorf("fremdes Format: %v", err)
	}
	if _, err := g.preview(ctx, Gfx{ID: "a", Ref: "gibtsnicht", Len: 10}, "1080p25", r25, 0); !errors.Is(err, ErrValidation) {
		t.Errorf("unbekannte Vorlage: %v", err)
	}

	l, err := g.layer(ctx, gx, "1080p25", r25)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := os.ReadFile(l.List)
	if l.At != 50 || strings.Count(string(list), "file '") != 11 || strings.Contains(string(list), "böse") {
		t.Fatalf("Liste: %s", list)
	}
	if _, err := os.Stat(filepath.Join(cache, "böse.png")); err == nil {
		t.Fatal("Datei außerhalb von frames/ geschrieben")
	}
	if _, err := g.layer(ctx, gx, "1080p25", r25); err != nil || renders.Load() != 1 {
		t.Fatalf("Zwischenspeicher: %d Aufträge, %v", renders.Load(), err)
	}
	gx.Out = 6
	if _, err := g.layer(ctx, gx, "1080p25", r25); err != nil || renders.Load() != 2 {
		t.Fatalf("geänderte Marke rendert nicht neu: %d, %v", renders.Load(), err)
	}

	// falsches Token / nicht eingerichtet
	bad := newGfxService(srv.URL, "falsch", t.TempDir())
	if _, err := bad.extTemplates(ctx); err == nil {
		t.Error("falsches Token angenommen")
	}
	off := newGfxService("", "", t.TempDir())
	if off.enabled() {
		t.Error("ohne Adresse eingeschaltet")
	}
	if _, err := off.preview(ctx, gx, "1080p25", r25, 0); !errors.Is(err, ErrValidation) {
		t.Errorf("ohne Dienst: %v", err)
	}
}

func TestRenderdienstZuWenigBilder(t *testing.T) {
	var renders atomic.Int32
	var last atomic.Value
	srv := fakeRenderer(t, 8, &renders, &last)
	defer srv.Close()
	cache := t.TempDir()
	g := newGfxService(srv.URL, "geheim", cache)
	g.poll = 10 * time.Millisecond
	if _, err := g.layer(context.Background(), Gfx{ID: "a", Ref: "lt", Len: 10}, "1080p25", review.Rate{Num: 25, Den: 1}); err == nil {
		t.Fatal("unvollständige Bildfolge angenommen")
	}
	if ents, _ := os.ReadDir(cache); len(ents) != 0 {
		t.Fatal("halber Stand bleibt liegen")
	}
}

func TestGfxEinrichtungAusPlatz(t *testing.T) {
	read := func(v map[string]any, sec map[string]string, err error) func(string) (map[string]any, map[string]string, error) {
		return func(kind string) (map[string]any, map[string]string, error) {
			if kind != "graphics" {
				t.Fatal(kind)
			}
			return v, sec, err
		}
	}
	if c := slotGfxConf(nil)(); c.base != "" || c.def != providerBuiltin {
		t.Fatalf("%+v", c)
	}
	c := slotGfxConf(read(map[string]any{"renderer_url": " http://r:8090/ ", "default_provider": "renderer"}, map[string]string{"renderer_token": "t\n"}, nil))()
	if c.base != "http://r:8090" || c.token != "t" || c.def != providerRenderer {
		t.Fatalf("%+v", c)
	}
	for _, bad := range []string{"ftp://r", "http://u:p@r", "r:8090", ""} {
		if c := slotGfxConf(read(map[string]any{"renderer_url": bad}, map[string]string{"renderer_token": "t"}, nil))(); c.base != "" || c.token != "" {
			t.Errorf("%q: %+v", bad, c)
		}
	}
	// Geheimnis nicht lesbar: Dienst bleibt an, ohne Token (der Dienst lehnt sichtbar ab).
	if c := slotGfxConf(read(map[string]any{"renderer_url": "http://r"}, map[string]string{}, errors.New("kein Schlüssel")))(); c.base != "http://r" || c.token != "" {
		t.Fatalf("%+v", c)
	}
	// Wechsel wirkt ohne Neustart; die Vorlagenliste des alten Dienstes gilt nicht mehr.
	base := "http://a"
	g := newGfxServiceFrom(func() gfxConf { return gfxConf{base: base, def: providerBuiltin} }, t.TempDir())
	g.list, g.listAt = []extTemplate{{Ref: "x"}}, time.Now()
	_ = g.current()
	base = "http://b"
	g.curAt = time.Now().Add(-time.Minute)
	if g.current().base != "http://b" || g.list != nil {
		t.Fatal("Wechsel nicht übernommen")
	}
}
