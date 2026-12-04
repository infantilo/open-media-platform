package jobs

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCheckArgsAgainstFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg fehlt")
	}
	cases := []struct {
		name string
		req  checkRequest
		ok   bool
	}{
		{"zwei Dateien", checkRequest{FilterComplex: "[0:v][1:v]overlay=10:10[o]", Outputs: []string{"o"}}, true},
		{"dritte Datei, zweite Tonspur", checkRequest{FilterComplex: "[0:a][2:a:1]amix=inputs=2[o]", Outputs: []string{"o"}}, true},
		{"durchgereichte Spur", checkRequest{FilterComplex: "[1:a]volume=0.5[o]", Outputs: []string{"o", "0:v"}}, true},
		{"unbekannte Option", checkRequest{FilterComplex: "[0:v]scale=quatsch=1[o]", Outputs: []string{"o"}}, false},
		{"Ton in Bildfilter", checkRequest{FilterComplex: "[0:a]scale=100:100[o]", Outputs: []string{"o"}}, false},
		{"zu wenige Anschlüsse", checkRequest{FilterComplex: "[0:v]overlay[o]", Outputs: []string{"o"}}, false},
		{"unbekanntes Label", checkRequest{FilterComplex: "[0:v]null[o]", Outputs: []string{"x"}}, false},
	}
	for _, c := range cases {
		args, err := checkArgs(c.req)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		out, err := exec.Command("ffmpeg", args...).CombinedOutput()
		if (err == nil) != c.ok {
			t.Errorf("%s: ok=%v erwartet, ffmpeg: %v %s", c.name, c.ok, err, out)
		}
	}
	for _, bad := range []string{"", "movie=/etc/passwd[o]", "[9:v]null[o]", strings.Repeat("x", 9000)} {
		if _, err := checkArgs(checkRequest{FilterComplex: bad}); err == nil {
			t.Errorf("%.20q hätte abgelehnt werden müssen", bad)
		}
	}
}
