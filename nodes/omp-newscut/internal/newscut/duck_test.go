package newscut

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Unter einem Voice-over (A2, „vo:“) liegt der O-Ton 12 dB tiefer; davor und danach unverändert. Atmo auf A2 senkt nichts.
func TestVoiceOverDucksOriginalSound(t *testing.T) {
	tl := needFFmpeg(t)
	dir := t.TempDir()
	a, vo := filepath.Join(dir, "a.mxf"), filepath.Join(dir, "vo.wav")
	numbered(t, a, 100, 20, "-c:v", "mpeg2video", "-q:v", "2", "-c:a", "pcm_s16le")
	run(t, "ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono", "-t", "2", "-c:a", "pcm_s16le", vo)
	src := map[string]Source{}
	for ref, p := range map[string]string{"a": a, "vo:x": vo, "atmo": vo} {
		s, err := tl.probe(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		s.Ref, s.Frames = ref, 100
		src[ref] = s
	}
	level := func(d Doc, from, to float64) float64 {
		out := filepath.Join(dir, "out.mp4")
		args, err := buildRender(d, pal, 64, 36, renderProfiles["mp4"], src, out)
		if err != nil {
			t.Fatal(err)
		}
		if err := tl.run(context.Background(), "test", "", args); err != nil {
			t.Fatal(err)
		}
		raw := run(t, "ffmpeg", "-v", "error", "-i", out, "-map", "0:a:0", "-ac", "1", "-ar", "48000", "-f", "s16le", "-")
		var sum float64
		n := 0
		for i := int(from * 48000); i < int(to*48000) && 2*i+1 < len(raw); i++ {
			v := float64(int16(binary.LittleEndian.Uint16(raw[2*i:])))
			sum += v * v
			n++
		}
		return 10 * math.Log10(sum/float64(max(1, n)))
	}
	base := []Clip{{ID: "v", Track: TrackV, Ref: "a", In: 0, Out: 100}, {ID: "o", Track: TrackA1, Ref: "a", In: 0, Out: 100}}
	vod := Doc{Clips: append(base, Clip{ID: "vo", Track: TrackA2, Ref: "vo:x", In: 0, Out: 25, At: 40})} // 1,6 s … 2,6 s
	before, under, after := level(vod, 0.4, 1.2), level(vod, 1.95, 2.25), level(vod, 3.0, 3.8)
	if d := before - under; math.Abs(d-12) > 1 {
		t.Errorf("unter dem Voice-over %.1f dB tiefer, erwartet 12", d)
	}
	if math.Abs(before-after) > 0.5 {
		t.Errorf("nach dem Voice-over nicht zurück: %.1f / %.1f dB", before, after)
	}
	atmo := Doc{Clips: append(base, Clip{ID: "at", Track: TrackA2, Ref: "atmo", In: 0, Out: 25, At: 40})}
	if d := level(atmo, 0.4, 1.2) - level(atmo, 1.95, 2.25); math.Abs(d) > 0.5 {
		t.Errorf("Atmo auf A2 senkt den O-Ton um %.1f dB", d)
	}
}

// Eine leise Mikrofonaufnahme (−40 dBFS) wird beim Hochladen auf etwa −23 LUFS gebracht; die Länge bleibt.
func TestVoiceUploadIsLoudnessNormalised(t *testing.T) {
	tl := needFFmpeg(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "quiet.webm")
	run(t, "ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "sine=f=300:r=48000:d=4,volume=-40dB", "-c:a", "libopus", in)
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	v := &voiceStore{dir: filepath.Join(dir, "vo"), tools: tl}
	s, err := v.Add(context.Background(), f, pal)
	if err != nil {
		t.Fatal(err)
	}
	if s.Frames < 98 || s.Frames > 101 {
		t.Errorf("%d Bilder, erwartet ~100", s.Frames)
	}
	out := string(runAll(t, "ffmpeg", "-hide_banner", "-nostdin", "-i", s.Path, "-af", "ebur128", "-f", "null", "-"))
	i := strings.LastIndex(out, "I:")
	var lufs float64
	if _, err := fmt.Sscanf(strings.TrimSpace(out[i+2:]), "%f", &lufs); err != nil {
		t.Fatalf("ebur128: %v", err)
	}
	if lufs < -24.5 || lufs > -21.5 { // zweistufig: höchstens 1,5 LU daneben (einstufig waren es 3–5)
		t.Errorf("Lautheit %.1f LUFS, erwartet ≈ −23", lufs)
	}
}

// runAll: wie run, aber mit Standardfehler (ffmpeg schreibt Messwerte dorthin).
func runAll(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
	return out
}

// Ältere, nicht angeglichene Aufnahmen werden beim ersten Zugriff angeglichen; Länge und Vermerk stimmen danach.
func TestOldVoiceIsNormalisedOnResolve(t *testing.T) {
	tl := needFFmpeg(t)
	dir := t.TempDir()
	id := "abc123"
	run(t, "ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "sine=f=300:r=48000:d=4,volume=-40dB", "-ac", "1", "-c:a", "pcm_s16le", filepath.Join(dir, id+".wav"))
	// Stand 1 (einstufig angeglichen) gilt als veraltet und wird ebenfalls neu angeglichen
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(`{"frames":100,"rate":{"num":25,"den":1},"normalized":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	v := &voiceStore{dir: dir, tools: tl}
	before, _ := os.Stat(filepath.Join(dir, id+".wav"))
	s, err := v.Resolve("vo:" + id)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(s.Path)
	if before.Size() != after.Size() {
		t.Errorf("Länge geändert: %d → %d", before.Size(), after.Size())
	}
	out := string(runAll(t, "ffmpeg", "-hide_banner", "-nostdin", "-i", s.Path, "-af", "volumedetect", "-f", "null", "-"))
	if !strings.Contains(out, "max_volume: -") || strings.Contains(out, "max_volume: -4") || strings.Contains(out, "max_volume: -3") {
		t.Errorf("nicht angeglichen:\n%s", out[strings.Index(out, "max_volume"):])
	}
	b, _ := os.ReadFile(filepath.Join(dir, id+".json"))
	if !strings.Contains(string(b), `"norm":2`) {
		t.Errorf("Vermerk fehlt: %s", b)
	}
}

// Messblock: Zahlen werden übernommen, Stille („-inf“) und fremde Zeichen nicht (sie gelangen sonst in die Filterkette).
func TestParseLoudnorm(t *testing.T) {
	block := func(i string) []string {
		return []string{"[Parsed_loudnorm_0 @ 0x1]", "{", `	"input_i" : "` + i + `",`, `	"input_tp" : "-6.09",`, `	"input_lra" : "2.90",`,
			`	"input_thresh" : "-51.18",`, `	"target_offset" : "2.14"`, "}"}
	}
	m, ok := parseLoudnorm(block("-40.96"))
	if !ok || m["input_i"] != "-40.96" || m["target_offset"] != "2.14" {
		t.Errorf("%v %v", m, ok)
	}
	for _, bad := range []string{"-inf", "-1:af=x", ""} {
		if _, ok := parseLoudnorm(block(bad)); ok {
			t.Errorf("%q angenommen", bad)
		}
	}
}
