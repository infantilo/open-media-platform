package newscut

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

// Die eingebettete Laufzeit muss der Datei entsprechen, die Editor, Monitor und Vorlagen der Sendung benutzen.
func TestGfxRuntimeKopieAktuell(t *testing.T) {
	src, err := os.ReadFile("../../../../ui/modules/ograf-editor/runtime.js")
	if err != nil {
		t.Skip("Quelle nicht vorhanden")
	}
	if string(src) != gfxRuntime {
		t.Fatal("gfx_runtime.js weicht von ui/modules/ograf-editor/runtime.js ab — Datei neu kopieren")
	}
}

func TestGfxPlanung(t *testing.T) {
	r := review.Rate{Num: 25, Den: 1}
	s := gfxSchedule(Gfx{Len: 100, Steps: []int64{50}}, r, 400)
	if len(s) != 3 || s[0].Timestamp != 0 || s[1].Timestamp != 2000 || s[2].Timestamp != 3600 || s[2].Action["type"] != "stopAction" {
		t.Fatalf("Zeitplan: %+v", s)
	}
	need := changingFrames(s, 100, r, 600, 400)
	n := 0
	for _, b := range need {
		if b {
			n++
		}
	}
	if !need[0] || !need[99] || n >= 60 || n < 25 {
		t.Fatalf("aufzunehmende Bilder: %d von 100", n)
	}
	if in, out := animSpan([]byte(`{"elements":[{"anim":{"in":{"ms":600,"delay":100},"out":{"ms":300}}},{}]}`)); in != 700 || out != 300 {
		t.Errorf("animSpan %v %v", in, out)
	}
}

// Ganzer Weg: Szene → Chromium → Bildfolge mit Alpha → ffmpeg-overlay. Ohne Chromium/ffmpeg übersprungen.
func TestGrafikInAusgabe(t *testing.T) {
	tl := needFFmpeg(t)
	if _, err := exec.LookPath("chromium"); err != nil && os.Getenv("OMP_CHROMIUM") == "" {
		t.Skip("Chromium fehlt")
	}
	dir := t.TempDir()
	tpl := filepath.Join(dir, "tpl", "rot")
	_ = os.MkdirAll(tpl, 0o755)
	_ = os.WriteFile(filepath.Join(tpl, "rot.ograf.json"), []byte(`{"name":"Rot"}`), 0o644)
	_ = os.WriteFile(filepath.Join(tpl, "scene.json"), []byte(`{"format":"omp-ograf-scene/1","width":1920,"height":1080,"elements":[`+
		`{"id":"r","kind":"rect","x":0,"y":0,"w":960,"h":1080,"rotation":0,"opacity":1,"fill":"#ff0000","anim":{"in":{"type":"fade","ms":200,"delay":0,"ease":"linear"}}}]}`), 0o644)
	t.Setenv("OMP_CHROMIUM_NO_SANDBOX", "1") // Prüfumgebungen (CI) erlauben Chromium oft keine Benutzer-Sandbox
	t.Setenv("OMP_OGRAF_TEMPLATES", filepath.Join(dir, "tpl"))

	a := filepath.Join(dir, "a.mp4")
	numbered(t, a, 100, 20, "-c:v", "libx264", "-crf", "1", "-c:a", "aac")
	s, err := tl.probe(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	s.Ref, s.Frames = "a", 100
	d := Doc{Clips: []Clip{{ID: "1", Track: TrackV, Ref: "a", In: 0, Out: 30, At: 0}},
		Graphics: []Gfx{{ID: "g", Ref: "rot", Label: "Rot", At: 10, Len: 10}}}
	// relativer Arbeitsordner wie im Betrieb (data/newscut/…): Chromium und ffmpeg brauchen absolute Pfade
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(wd) }()
	layers, err := renderGraphics(context.Background(), d, pal, 64, 36, "gfx")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	args, err := buildRender(d, pal, 64, 36, renderProfiles["mp4"], map[string]Source{"a": s}, out, layers...)
	if err != nil {
		t.Fatal(err)
	}
	if err := tl.run(context.Background(), "test", "", args); err != nil {
		t.Fatal(err)
	}
	px := func(frame, x int) []byte {
		return []byte(run(t, "ffmpeg", "-v", "error", "-i", out, "-vf", "select=eq(n\\,"+itoa(frame)+"),crop=2:2:"+itoa(x)+":18,format=rgb24", "-frames:v", "1", "-f", "rawvideo", "-"))
	}
	red := func(p []byte) bool { return len(p) >= 3 && int(p[0]) > int(p[1])+60 && int(p[0]) > int(p[2])+60 }
	if red(px(5, 5)) || red(px(25, 5)) {
		t.Error("Grafik außerhalb ihres Bereichs sichtbar")
	}
	if !red(px(16, 5)) {
		t.Errorf("Bild 16 links nicht rot: %v", px(16, 5))
	}
	if red(px(16, 50)) {
		t.Error("rechte Bildhälfte darf nicht rot sein (Alpha)")
	}
	if strings.Contains(strings.Join(args, " "), "gl0") == false {
		t.Error("Overlay fehlt im Filtergraph")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// Vorlage mit eigenem Code (Webkomponente, Echtzeit, Web-Animation): Werte kommen an, Animation wird auf die Zeitleiste gestellt.
func TestGrafikMitCode(t *testing.T) {
	tl := needFFmpeg(t)
	if _, err := exec.LookPath("chromium"); err != nil && os.Getenv("OMP_CHROMIUM") == "" {
		t.Skip("Chromium fehlt")
	}
	dir := t.TempDir()
	tpl := filepath.Join(dir, "tpl", "gruen")
	_ = os.MkdirAll(tpl, 0o755)
	_ = os.WriteFile(filepath.Join(tpl, "gruen.ograf.json"), []byte(`{"name":"Grün","main":"g.js","supportsNonRealTime":false}`), 0o644)
	_ = os.WriteFile(filepath.Join(tpl, "g.js"), []byte(`
export default class G extends HTMLElement {
  constructor() { super(); const r = this.attachShadow({mode:"open"}); this.box = document.createElement("div");
    this.box.style.cssText = "position:fixed;left:0;top:0;width:960px;height:1080px;opacity:0"; r.append(this.box); }
  async load(p) { if (p.renderType !== "realtime") return {statusCode:400}; this.box.style.background = p.data.c || "#f00"; return {statusCode:200}; }
  async playAction() { this.a = this.box.animate([{opacity:0},{opacity:1}], {duration:400, fill:"forwards"}); await this.a.finished; return {statusCode:200}; }
  async stopAction() { this.a = this.box.animate([{opacity:1},{opacity:0}], {duration:400, fill:"forwards"}); await this.a.finished; return {statusCode:200}; }
  async dispose() { return {statusCode:200}; }
}`), 0o644)
	t.Setenv("OMP_CHROMIUM_NO_SANDBOX", "1") // Prüfumgebungen (CI) erlauben Chromium oft keine Benutzer-Sandbox
	t.Setenv("OMP_OGRAF_TEMPLATES", filepath.Join(dir, "tpl"))
	a := filepath.Join(dir, "a.mp4")
	numbered(t, a, 100, 20, "-c:v", "libx264", "-crf", "1", "-c:a", "aac")
	s, err := tl.probe(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	s.Ref, s.Frames = "a", 100
	d := Doc{Clips: []Clip{{ID: "1", Track: TrackV, Ref: "a", In: 0, Out: 70, At: 0}},
		Graphics: []Gfx{{ID: "g", Ref: "gruen", Label: "Grün", At: 10, Len: 50, Data: json.RawMessage(`{"c":"#00ff00"}`)}}}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(wd) }()
	layers, err := renderGraphics(context.Background(), d, pal, 64, 36, "gfx")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	args, err := buildRender(d, pal, 64, 36, renderProfiles["mp4"], map[string]Source{"a": s}, out, layers...)
	if err != nil {
		t.Fatal(err)
	}
	if err := tl.run(context.Background(), "test", "", args); err != nil {
		t.Fatal(err)
	}
	px := func(frame, x int) []byte {
		return []byte(run(t, "ffmpeg", "-v", "error", "-i", out, "-vf", "select=eq(n\\,"+itoa(frame)+"),crop=2:2:"+itoa(x)+":18,format=rgb24", "-frames:v", "1", "-f", "rawvideo", "-"))
	}
	green := func(p []byte) bool { return len(p) >= 3 && int(p[1]) > int(p[0])+60 && int(p[1]) > int(p[2])+60 }
	if green(px(8, 5)) {
		t.Error("Grafik vor ihrem Beginn sichtbar")
	}
	if green(px(10, 5)) { // Bild 10 = Beginn der Animation: noch (fast) durchsichtig
		t.Errorf("Animation beginnt nicht bei Null: %v %v %v", px(10, 5), px(11, 5), px(14, 5))
	}
	if !green(px(24, 5)) {
		t.Errorf("Bild 24 links nicht grün (Wert aus den Daten fehlt?): %v", px(24, 5))
	}
	if green(px(24, 50)) {
		t.Error("rechte Bildhälfte darf nicht grün sein")
	}
	if green(px(50, 5)) {
		t.Error("nach dem Ausblenden noch sichtbar")
	}
}
