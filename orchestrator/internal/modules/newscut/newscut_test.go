package newscut

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

var pal = review.Rate{Num: 25, Den: 1}

func needFFmpeg(t *testing.T) *tools {
	t.Helper()
	for _, n := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(n); err != nil {
			t.Skip(n + " fehlt")
		}
	}
	return newTools("", "")
}

func run(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		msg := ""
		if e, ok := err.(*exec.ExitError); ok {
			msg = string(e.Stderr)
		}
		t.Fatalf("%s %v: %v %s", name, args, err, msg)
	}
	return out
}

// numbered erzeugt eine Datei, deren Bild n die Helligkeit 20+n*step hat — so lässt sich jedes Bild wiedererkennen.
func numbered(t *testing.T, path string, frames, base int, extra ...string) {
	t.Helper()
	args := []string{"-v", "error", "-y", "-f", "lavfi", "-i", "color=c=black:s=64x36:r=25,format=yuv420p,geq=lum='" + strconv.Itoa(base) + "+N*2':cb=128:cr=128",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=" + strconv.FormatFloat(float64(frames)/25, 'f', 3, 64), "-frames:v", strconv.Itoa(frames)}
	args = append(args, extra...)
	run(t, "ffmpeg", append(args, path)...)
}

// lumas liest die mittlere Helligkeit jedes Bildes.
func lumas(t *testing.T, path string) []int {
	t.Helper()
	// out_range=tv: JPEG-Vorschaubilder sind Vollbereich; ffmpeg 8 reicht die Werte sonst unverändert durch.
	raw := run(t, "ffmpeg", "-v", "error", "-i", path, "-map", "0:v:0", "-vf", "scale=1:1:flags=area:out_range=tv", "-pix_fmt", "yuv420p", "-f", "rawvideo", "-fps_mode", "passthrough", "-")
	// 1x1 in 4:2:0 belegt je Bild 3 Byte (Y, U, V)
	var out []int
	for i := 0; i+2 < len(raw); i += 3 {
		out = append(out, int(raw[i]))
	}
	return out
}

func near(a, b int) bool { return a-b <= 2 && b-a <= 2 }

func TestValidate(t *testing.T) {
	src := map[string]Source{
		"a": {Ref: "a", Frames: 100, Rate: pal, HasVideo: true, AudioStreams: 1},
		"b": {Ref: "b", Frames: 100, Rate: review.Rate{Num: 30000, Den: 1001}, HasVideo: true},
	}
	clip := func(id, track, ref string, in, out, at int64) Clip {
		return Clip{ID: id, Track: track, Ref: ref, In: in, Out: out, At: at}
	}
	if p := Validate(Doc{Clips: []Clip{clip("1", TrackV, "a", 0, 50, 0), clip("2", TrackV, "a", 50, 100, 50), clip("3", TrackA1, "a", 0, 100, 0)}}, pal, src); len(p) != 0 {
		t.Fatalf("gültig erwartet: %v", p)
	}
	for name, d := range map[string]Doc{
		"Überlappung": {Clips: []Clip{clip("1", TrackV, "a", 0, 50, 0), clip("2", TrackV, "a", 0, 50, 49)}},
		"hinter Ende": {Clips: []Clip{clip("1", TrackV, "a", 0, 101, 0)}},
		"Bildrate":    {Clips: []Clip{clip("1", TrackV, "b", 0, 10, 0)}},
		"ohne Ton":    {Clips: []Clip{clip("1", TrackA1, "b", 0, 10, 0)}},
		"fehlt":       {Clips: []Clip{clip("1", TrackV, "x", 0, 10, 0)}},
		"leer":        {Clips: []Clip{clip("1", TrackV, "a", 10, 10, 0)}},
		"Blende":      {Clips: []Clip{{ID: "1", Track: TrackA1, Ref: "a", Out: 10, FadeIn: 6, FadeOut: 5}}},
		"Kennung":     {Clips: []Clip{clip("1", TrackV, "a", 0, 10, 0), clip("1", TrackV, "a", 0, 10, 20)}},
	} {
		if p := Validate(d, pal, src); len(p) == 0 {
			t.Errorf("%s: Problem erwartet", name)
		}
	}
}

func TestDirectPlayoutAndOTIO(t *testing.T) {
	src := map[string]Source{"a": {Ref: "a", Title: "A", Path: "/m/a b.mxf", Frames: 500, Rate: pal, StartFrames: 90000, HasVideo: true, AudioStreams: 1}}
	d := Doc{Clips: []Clip{
		{ID: "1", Track: TrackV, Ref: "a", In: 25, Out: 75, At: 0}, {ID: "2", Track: TrackA1, Ref: "a", In: 25, Out: 75, At: 0},
		{ID: "3", Track: TrackV, Ref: "a", In: 100, Out: 150, At: 50}, {ID: "4", Track: TrackA1, Ref: "a", In: 100, Out: 150, At: 50},
	}}
	ev, why := directPlayout(d, pal, src)
	if len(why) != 0 || len(ev) != 2 || ev[0].SomMs != 1000 || ev[0].EomMs != 3000 {
		t.Fatalf("%v %v", ev, why)
	}
	d.Clips[1].FadeIn = 5
	if _, why := directPlayout(d, pal, src); len(why) == 0 {
		t.Fatal("Blende darf nicht direkt sendbar sein")
	}
	d.Clips = d.Clips[:2]
	d.Clips[0].At, d.Clips[1].At = 10, 10
	b, _ := json.Marshal(buildOTIO("T", d, pal, src))
	for _, want := range []string{`"OTIO_SCHEMA":"Timeline.1"`, `"Gap.1"`, `"Clip.2"`, `"value":90025`, `file:///m/a%20b.mxf`, `"kind":"Video"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s fehlt in %s", want, b)
		}
	}
}

// Gerenderte Ausgabe: jedes Bild muss das Quellbild an der Sollposition sein, Lücken schwarz.
func TestRenderIsFrameAccurate(t *testing.T) {
	tl := needFFmpeg(t)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.mxf"), filepath.Join(dir, "b.mp4")
	numbered(t, a, 100, 20, "-c:v", "mpeg2video", "-q:v", "2", "-g", "12", "-c:a", "pcm_s16le")
	numbered(t, b, 50, 100, "-c:v", "libx264", "-crf", "1", "-c:a", "aac")
	src := map[string]Source{}
	for ref, p := range map[string]string{"a": a, "b": b} {
		s, err := tl.probe(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		s.Ref, s.Frames = ref, 100
		src[ref] = s
	}
	d := Doc{Clips: []Clip{
		{ID: "1", Track: TrackV, Ref: "a", In: 30, Out: 40, At: 0},
		{ID: "2", Track: TrackV, Ref: "b", In: 7, Out: 17, At: 15},
		{ID: "3", Track: TrackA1, Ref: "a", In: 30, Out: 40, At: 0, FadeOut: 3},
		{ID: "4", Track: TrackA2, Ref: "b", In: 0, Out: 20, At: 10, GainDB: -6},
	}}
	for _, prof := range []string{"mp4", "mxf"} {
		w, h := 64, 36
		if prof == "mxf" { // 50 Mbit/s konstant lassen sich bei Briefmarkengröße nicht auffüllen
			w, h = 1280, 720
		}
		out := filepath.Join(dir, "out."+prof)
		args, err := buildRender(d, pal, w, h, renderProfiles[prof], src, out)
		if err != nil {
			t.Fatal(err)
		}
		if err := tl.run(context.Background(), "test", "", args); err != nil {
			t.Fatal(prof, err)
		}
		got := lumas(t, out)
		if len(got) != 30 { // Ton auf A2 endet bei Bild 30
			t.Fatalf("%s: %d Bilder", prof, len(got))
		}
		for i, v := range got {
			want := 16 // schwarz
			switch {
			case i < 10:
				want = 20 + (30+i)*2
			case i >= 15 && i < 25:
				want = 100 + (7+i-15)*2
			}
			if !near(v, want) {
				t.Errorf("%s Bild %d: Helligkeit %d, erwartet %d", prof, i, v, want)
			}
		}
		if prof == "mxf" { // zwei Mono-Spuren, sonst lädt der Channel Player die Datei nicht
			ch := strings.Fields(string(run(t, "ffprobe", "-v", "error", "-select_streams", "a", "-show_entries", "stream=channels", "-of", "csv=p=0", out)))
			if strings.Join(ch, ",") != "1,1" {
				t.Errorf("mxf: Tonspuren %v, erwartet zwei Mono-Spuren", ch)
			}
		}
		smp := run(t, "ffmpeg", "-v", "error", "-i", out, "-map", "0:a:0", "-f", "s16le", "-ac", "1", "-")
		if n := len(smp) / 2; n < 30*1920 || n > 30*1920+4096 {
			t.Errorf("%s: %d Abtastwerte", prof, n)
		}
	}
}

// Die Ausgabe hat die Bildrate des Projekts: nach concat kennt ffmpeg 7 sie nicht mehr und nimmt ohne -r für MXF 25 B/s an (ffmpeg 8 nicht betroffen).
func TestRenderKeepsProjectRate(t *testing.T) {
	tl := needFFmpeg(t)
	dir := t.TempDir()
	for _, rate := range []review.Rate{{Num: 50, Den: 1}, {Num: 30000, Den: 1001}} {
		r := strconv.FormatInt(int64(rate.Num), 10) + "/" + strconv.FormatInt(int64(rate.Den), 10)
		a := filepath.Join(dir, "a.mp4")
		run(t, "ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=c=black:s=64x36:r="+r+",format=yuv420p,geq=lum='20+N*4':cb=128:cr=128",
			"-frames:v", "50", "-c:v", "libx264", "-crf", "1", a)
		s, err := tl.probe(context.Background(), a)
		if err != nil {
			t.Fatal(err)
		}
		s.Ref, s.Frames = "a", 50
		d := Doc{Clips: []Clip{{ID: "1", Track: TrackV, Ref: "a", In: 5, Out: 45, At: 0}}}
		for _, prof := range []string{"preview", "mp4", "mxf"} {
			out := filepath.Join(dir, prof+"."+renderProfiles[prof].Ext)
			args, err := buildRender(d, rate, 1280, 720, renderProfiles[prof], map[string]Source{"a": s}, out)
			if err != nil {
				t.Fatal(err)
			}
			if err := tl.run(context.Background(), "test", "", args); err != nil {
				t.Fatal(r, prof, err)
			}
			if got := strings.Trim(strings.TrimSpace(string(run(t, "ffprobe", "-v", "error", "-select_streams", "v", "-show_entries", "stream=r_frame_rate", "-of", "csv=p=0", out))), ","); got != r {
				t.Errorf("%s %s: Bildrate %s", r, prof, got)
			}
			got := lumas(t, out)
			if len(got) != 40 {
				t.Errorf("%s %s: %d Bilder, erwartet 40", r, prof, len(got))
				continue
			}
			for i, v := range got {
				if want := 20 + (5+i)*4; !near(v, want) {
					t.Errorf("%s %s Bild %d: Helligkeit %d, erwartet %d", r, prof, i, v, want)
				}
			}
		}
	}
}

type fakeMedia struct {
	mu      sync.Mutex
	path    string
	growing bool
	t       *tools
	frames  int64
}

func (f *fakeMedia) List(context.Context, string) ([]Source, error) { return nil, nil }
func (f *fakeMedia) Resolve(ctx context.Context, ref string) (Source, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, err := f.t.probe(ctx, f.path)
	if err != nil {
		return Source{}, errNotReady
	}
	s.Ref, s.Growing, s.Rev = ref, f.growing, "r1"
	if f.growing {
		s.Rev = "growing"
	} else {
		s.Frames = f.frames
	}
	return s, nil
}

// Wachsende Datei: Stücke entstehen während des Schreibens, am Ende stimmen Bildzahl und Bildinhalt.
func TestProxyFollowsGrowingFile(t *testing.T) {
	tl := needFFmpeg(t)
	for _, ext := range []string{"mxf", "mkv"} {
		t.Run(ext, func(t *testing.T) {
			dir := t.TempDir()
			full, grow := filepath.Join(dir, "full."+ext), filepath.Join(dir, "grow."+ext)
			codec := []string{"-c:v", "mpeg2video", "-q:v", "2", "-g", "12", "-c:a", "pcm_s16le"}
			if ext == "mkv" {
				codec = []string{"-c:v", "libx264", "-crf", "1", "-c:a", "aac"}
			}
			numbered(t, full, 150, 20, codec...)
			data, err := os.ReadFile(full)
			if err != nil {
				t.Fatal(err)
			}
			cut := len(data) * 2 / 3
			if err := os.WriteFile(grow, data[:cut], 0o644); err != nil {
				t.Fatal(err)
			}
			total := int64(len(lumas(t, full)))
			media := &fakeMedia{path: grow, growing: true, t: tl, frames: total}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			p := newProxies(ctx, filepath.Join(dir, "p"), tl, media)
			p.poll = 50 * time.Millisecond
			wait := func(what string, ok func(ProxyStatus) bool) ProxyStatus {
				for {
					st, err := p.Ensure(ctx, "rec:1")
					if err != nil {
						t.Fatal(err)
					}
					if ok(st) {
						return st
					}
					if st.State == "error" || ctx.Err() != nil {
						t.Fatalf("%s: %+v", what, st)
					}
					time.Sleep(50 * time.Millisecond)
				}
			}
			early := wait("Stück während des Schreibens", func(s ProxyStatus) bool { return s.Frames >= 50 })
			if early.State != "running" {
				t.Fatalf("erwartet laufend: %+v", early)
			}
			f, err := os.OpenFile(grow, os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.Copy(f, strings.NewReader(string(data[cut:]))); err != nil {
				t.Fatal(err)
			}
			f.Close()
			media.mu.Lock()
			media.growing = false
			media.mu.Unlock()
			done := wait("fertig", func(s ProxyStatus) bool { return s.State == "done" })
			p.wg.Wait()
			if done.Frames != total || done.SegFrames != 50 || !done.Verified {
				t.Fatalf("%+v", done)
			}
			var all []int
			for n := int64(0); n < 3; n++ {
				path, ok := p.SegmentFile(done.Key, n)
				if !ok {
					t.Fatal("Stück fehlt", n)
				}
				part := lumas(t, path)
				if st := strings.TrimSpace(string(run(t, "ffprobe", "-v", "error", "-select_streams", "v", "-show_entries", "stream=start_time", "-of", "csv=p=0", path))); st != "0.000000" {
					t.Fatalf("Stück %d beginnt bei %s s", n, st)
				}
				if n < 2 && len(part) != 50 {
					t.Fatalf("Stück %d hat %d statt 50 Bilder", n, len(part))
				}
				all = append(all, part...)
			}
			want := lumas(t, full)
			if len(all) != len(want) {
				t.Fatalf("%d statt %d Bilder", len(all), len(want))
			}
			for i := range all {
				if !near(all[i], want[i]) {
					t.Fatalf("Proxy-Bild %d: %d, Quelle %d", i, all[i], want[i])
				}
			}
			// Vorschaubild der Zeitleiste: Bild 75 (Stück 1, Bild 25) zeigt genau dieses Quellbild; zweiter Abruf aus dem Ablageordner.
			for try := 0; try < 2; try++ {
				thumb, err := p.Thumb(ctx, done.Key, 75)
				if err != nil {
					t.Fatal(err)
				}
				if got := lumas(t, thumb); len(got) != 1 || !near(got[0], want[75]) {
					t.Fatalf("Vorschaubild 75: %v, Quelle %d", got, want[75])
				}
			}
			if _, err := p.Thumb(ctx, done.Key, total+10); err == nil {
				t.Fatal("Vorschaubild jenseits des Endes")
			}
		})
	}
}

// Ohne Kachel sieht ein Operator das Modul trotz Funktionsrechten nicht auf seiner Startseite.
func TestOperatorTile(t *testing.T) {
	var p module.TileProvider = &Module{}
	if tiles := p.Tiles(); len(tiles) != 1 || tiles[0].Element != "omp-newscut-view" || tiles[0].Needs[0] != "newscut.*" {
		t.Fatalf("%+v", tiles)
	}
}

// Das Dokument ist dasselbe, das omp-playout-automation im eigenen Test einliest (gemeinsame Datei).
func TestPlaylistDocumentFixture(t *testing.T) {
	ev := []PlayoutEvent{{Title: "A", Ref: "asset:x", File: "/m/a.mxf", SomMs: 1000, EomMs: 3000}}
	got, why := playlistDocument(ev, map[string]Source{"asset:x": {AssetID: "x"}})
	want, err := os.ReadFile("testdata/playlist.json")
	if err != nil || len(why) != 0 || got != strings.TrimSpace(string(want)) {
		t.Fatalf("%v %v\n%s", err, why, got)
	}
	if _, why := playlistDocument(ev, map[string]Source{}); len(why) == 0 {
		t.Fatal("ohne Asset darf nichts geladen werden")
	}
}

func TestGrafikspurValidierung(t *testing.T) {
	ok := Gfx{ID: "g1", Ref: "omp-lower-third", At: 10, Len: 100, Data: []byte(`{"name":"A"}`), Steps: []int64{40, 80}}
	if p := validateGraphics([]Gfx{ok}); len(p) != 0 {
		t.Fatalf("gültige Grafik abgelehnt: %v", p)
	}
	bad := []Gfx{
		{ID: "", Ref: "x", At: 0, Len: 5},                           // Kennung
		{ID: "a", Ref: strings.Repeat("x", 201), At: 0, Len: 5},     // Vorlage zu lang
		{ID: "b", Ref: "x", At: 0, Len: 0},                          // Länge
		{ID: "c", Ref: "x", At: 0, Len: 50, Data: []byte(`[1]`)},    // kein Objekt
		{ID: "d", Ref: "x", At: 0, Len: 50, Steps: []int64{30, 20}}, // Reihenfolge
		{ID: "e", Ref: "x", At: 0, Len: 50, Steps: []int64{50}},     // außerhalb
		{ID: "e", Ref: "x", At: 0, Len: 5},                          // doppelte Kennung
	}
	for i, g := range bad {
		if p := validateGraphics([]Gfx{g, {ID: "zz", Ref: "x", At: 0, Len: 1}}); len(p) == 0 && i != 6 {
			t.Errorf("Fall %d nicht abgelehnt", i)
		}
	}
	if p := validateGraphics([]Gfx{bad[5], bad[6]}); len(p) == 0 {
		t.Error("doppelte Kennung nicht erkannt")
	}
	// Platzhalter (noch keine Vorlage): speicherbar; beim Rendern übergangen, Reihenfolge der übrigen bleibt
	ph := []Gfx{{ID: "p", At: 0, Len: 50}, ok, {ID: "q", At: 5, Len: 50}, {ID: "r", Ref: "x", At: 5, Len: 50}}
	if p := validateGraphics(ph); len(p) != 0 {
		t.Errorf("Platzhalter beim Speichern abgelehnt: %v", p)
	}
	if r := withTemplate(ph); len(r) != 2 || r[0].ID != "g1" || r[1].ID != "r" {
		t.Errorf("Platzhalter nicht übergangen: %+v", r)
	}
}

func TestOTIOGrafikspur(t *testing.T) {
	d := Doc{Clips: []Clip{}, Graphics: []Gfx{{ID: "g", Ref: "omp-lower-third", Version: "1.0.0", At: 25, Len: 50, Data: []byte(`{"name":"A"}`)}}}
	o := buildOTIO("t", d, review.Rate{Num: 25, Den: 1}, nil)
	b, _ := json.Marshal(o)
	for _, want := range []string{`"name":"G1"`, `"graphic"`, `"omp-lower-third"`, `MissingReference.1`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("OTIO ohne %s: %s", want, b)
		}
	}
}

func TestGrafikVorlagenLesen(t *testing.T) {
	root := t.TempDir()
	mk := func(id, manifest string, scene bool) {
		_ = os.MkdirAll(filepath.Join(root, id), 0o755)
		_ = os.WriteFile(filepath.Join(root, id, id+".ograf.json"), []byte(manifest), 0o644)
		if scene {
			_ = os.WriteFile(filepath.Join(root, id, "scene.json"), []byte(`{"width":1920}`), 0o644)
		}
	}
	mk("lt", `{"name":"Bauchbinde","version":"1.1.0","stepCount":2,"schema":{"type":"object"}}`, true)
	mk("code", `{"name":"Eigener Code"}`, false)
	mk("kaputt", `{nicht json`, false)
	_ = os.MkdirAll(filepath.Join(root, "leer"), 0o755)
	got := listTemplates(root)
	if len(got) != 2 || got[0].ID != "lt" || !got[0].HasScene || got[0].StepCount != 2 || got[1].HasScene || got[1].StepCount != 1 {
		t.Fatalf("Liste: %+v", got)
	}
	if _, ok := readScene(root, "lt"); !ok {
		t.Error("Szene nicht gelesen")
	}
	for _, id := range []string{"code", "../x", "..", "a/b", "nope"} {
		if _, ok := readScene(root, id); ok {
			t.Errorf("Szene %q sollte nicht lesbar sein", id)
		}
	}
	if len(listTemplates(filepath.Join(root, "gibtsnicht"))) != 0 {
		t.Error("fehlendes Verzeichnis: leere Liste erwartet")
	}
}
