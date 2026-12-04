package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
)

// Prüfung einer Filterkette durch ffmpeg selbst, ohne echte Dateien: jede Eingabedatei wird durch kurze Testsignale
// ersetzt (so viele Bild- und Tonspuren, wie die Kette anspricht). Geprüft werden Syntax, Optionen, Anschlüsse und
// Medientypen — nicht, ob die echten Dateien diese Spuren, Formate oder Größen haben.

type checkRequest struct {
	FilterComplex string   `json:"filterComplex"`
	Outputs       []string `json:"outputs"` // alle zugeordneten Labels (ohne Klammern); leer = ffmpeg ordnet selbst zu
}

// inputRefRe findet Datei-Spuren wie [0:v], [1:a:2] oder [2].
var inputRefRe = regexp.MustCompile(`\[\s*(\d+)(?::([vVasd])(?::(\d+))?)?\s*\]`)

const (
	maxCheckInputs = 8
	maxCheckTracks = 32
)

// checkArgs baut den Prüfaufruf.
func checkArgs(req checkRequest) ([]string, error) {
	fc := req.FilterComplex
	if fc == "" || len(fc) > 8000 || movieRe.MatchString(unquote.Replace(fc)) {
		return nil, errors.New("Filterkette fehlt, ist zu lang oder enthält movie/amovie")
	}
	if len(req.Outputs) > 16 {
		return nil, errors.New("zu viele Ausgänge")
	}
	refs := inputRefRe.FindAllStringSubmatch(fc, -1)
	for _, l := range req.Outputs {
		if !labelRe.MatchString(l) {
			return nil, fmt.Errorf("ungültiges Label %q", l)
		}
		if m := inputRefRe.FindStringSubmatch("[" + l + "]"); m != nil {
			refs = append(refs, m)
		}
	}
	type tracks struct{ v, a int }
	var in []tracks
	for _, m := range refs {
		file, _ := strconv.Atoi(m[1])
		track, _ := strconv.Atoi(m[3])
		if file >= maxCheckInputs || track >= maxCheckTracks {
			return nil, fmt.Errorf("Eingang %s liegt außerhalb des prüfbaren Bereichs", strings.Trim(m[0], "[]"))
		}
		for len(in) <= file {
			in = append(in, tracks{1, 1})
		}
		switch m[2] {
		case "a":
			in[file].a = max(in[file].a, track+1)
		case "v", "V":
			in[file].v = max(in[file].v, track+1)
		}
	}
	if len(in) == 0 {
		in = []tracks{{1, 1}}
	}
	args := []string{"-nostdin", "-hide_banner", "-v", "error"}
	for _, t := range in {
		var graph []string
		for i := 0; i < t.v; i++ {
			graph = append(graph, fmt.Sprintf("color=c=gray:s=1920x1080:r=25:d=0.2,format=yuv420p[out%d]", len(graph)))
		}
		for i := 0; i < t.a; i++ {
			graph = append(graph, fmt.Sprintf("anullsrc=r=48000:cl=stereo,atrim=duration=0.2[out%d]", len(graph)))
		}
		args = append(args, "-f", "lavfi", "-i", strings.Join(graph, ";"))
	}
	args = append(args, "-filter_complex", fc)
	if len(req.Outputs) == 0 {
		return append(args, "-t", "0.2", "-f", "null", "-"), nil
	}
	for _, l := range req.Outputs {
		ref := "[" + l + "]"
		if inputRefRe.MatchString(ref) {
			ref = l // direkt durchgereichte Datei-Spur wird ohne Klammern zugeordnet
		}
		args = append(args, "-map", ref, "-t", "0.2", "-f", "null", "-")
	}
	return args, nil
}

func (m *Module) filterCheck(w http.ResponseWriter, r *http.Request) {
	var req checkRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeErr(w, 400, "ungültiger Body: "+err.Error())
		return
	}
	args, err := checkArgs(req)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res := m.disp.Run(ctx, jobrun.Spec{Caller: "preview", Tool: "ffmpeg", Args: args, Target: "local", Class: jobrun.ClassInteractive,
		Label: "filter check", TimeoutS: 20})
	switch {
	case res.Err != nil || ctx.Err() != nil:
		writeErr(w, 503, "Prüfung nicht ausgeführt: Server ausgelastet oder ffmpeg nicht verfügbar")
	case res.ExitCode != 0:
		writeJSON(w, 200, map[string]any{"ok": false, "error": strings.Join(res.Tail, "\n")})
	default:
		writeJSON(w, 200, map[string]any{"ok": true})
	}
}
