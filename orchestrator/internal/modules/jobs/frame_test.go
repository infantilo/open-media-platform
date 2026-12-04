package jobs

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrameArgsRejects(t *testing.T) {
	ok := frameRequest{Inputs: []string{"/m/a.mp4"}, FilterComplex: "[0:v]hflip[s0]", Outputs: []string{"s0"}, Show: "s0"}
	if _, _, err := frameArgs(ok); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*frameRequest){
		"relativ":       func(r *frameRequest) { r.Inputs = []string{"a.mp4"} },
		"Adresse":       func(r *frameRequest) { r.Inputs = []string{"http://x/a.mp4"} },
		"Variable":      func(r *frameRequest) { r.Inputs = []string{"/m/${input.path}"} },
		"movie":         func(r *frameRequest) { r.FilterComplex = "movie=/etc/passwd[s0]" },
		"verkleidet":    func(r *frameRequest) { r.FilterComplex = "'mov'ie=x[s0]" },
		"amovie danach": func(r *frameRequest) { r.FilterComplex = "[0:v]hflip[a];amovie=x[s0]" },
		"Label":         func(r *frameRequest) { r.Show, r.Outputs = "s0];x", []string{"s0];x"} },
		"nicht Ausgang": func(r *frameRequest) { r.Show = "s9" },
	} {
		req := ok
		mutate(&req)
		if _, _, err := frameArgs(req); err == nil {
			t.Errorf("%s: nicht abgelehnt", name)
		}
	}
}

// Echte Befehle mit ffmpeg: mehrere Ausgänge, Ton, zweite Eingabe.
func TestFrameArgsRun(t *testing.T) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("kein ffmpeg")
	}
	file := filepath.Join(t.TempDir(), "a.mkv")
	if out, err := exec.Command(bin, "-v", "error", "-f", "lavfi", "-i", "testsrc=d=1:s=320x240:r=5", "-f", "lavfi", "-i", "sine=d=1", "-c:v", "ffv1", file).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	before, after, err := frameArgs(frameRequest{Inputs: []string{file, file}, At: 0.4,
		FilterComplex: "[0:v]split=2[a][b];[b][1:v]overlay[s1];[0:a]volume=0.5[s2]", Outputs: []string{"a", "s1"}, AudioOutputs: []string{"s2"}, Show: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{before, after} {
		cmd := exec.Command(bin, args...)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil || !strings.HasPrefix(string(out), "\x89PNG") {
			t.Fatalf("%v: %s %q", err, stderr.String(), args)
		}
	}
}
