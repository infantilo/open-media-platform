package jobs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
)

// Probebild des Filter-Editors: ein Einzelbild vor und nach der Filterkette. Läuft als gewöhnlicher ffmpeg-Job auf dem
// Orchestrator-Rechner (gleiches Recht jobs.run, gleiche Pfadprüfung); der Befehl wird hier gebaut, nicht vom Aufrufer.

type frameRequest struct {
	Inputs        []string `json:"inputs"`
	FilterComplex string   `json:"filterComplex"`
	Outputs       []string `json:"outputs"` // Labels der Filterkette (ohne Klammern)
	AudioOutputs  []string `json:"audioOutputs"`
	Show          string   `json:"show"` // welches Label gezeigt wird
	At            float64  `json:"at"`   // Sekunde in der ersten Datei
}

var (
	labelRe = regexp.MustCompile(`^[A-Za-z0-9_:]{1,64}$`)
	// movie/amovie öffnen Dateien oder Adressen an den Prüfungen der Eingaben vorbei.
	movieRe = regexp.MustCompile(`(^|[;,\]])\s*a?movie\s*(=|@|\[|,|;|$)`)
)

// ffmpeg liest Filternamen mit Anführungszeichen und \ ('mov'ie): für die Prüfung entfernen.
var unquote = strings.NewReplacer("\\", "", "'", "")

const previewScale = "scale=w='min(640,iw)':h=-2"

func inputArgs(req frameRequest) []string {
	var args []string
	for i, p := range req.Inputs {
		args = append(args, "-protocol_whitelist", "file,pipe")
		if i == 0 && req.At > 0 { // weitere Eingaben (Logo-Bilder) nicht spulen
			args = append(args, "-ss", strconv.FormatFloat(req.At, 'f', 3, 64))
		}
		args = append(args, "-i", p)
	}
	return args
}

var imageOut = []string{"-frames:v", "1", "-c:v", "png", "-f", "image2pipe", "pipe:1"}

// frameArgs prüft die Anfrage und liefert die Argumente für Vorher- und Nachher-Bild.
func frameArgs(req frameRequest) (before, after []string, err error) {
	if len(req.Inputs) == 0 || len(req.Inputs) > 8 {
		return nil, nil, errors.New("1 bis 8 Eingabedateien nötig")
	}
	for _, p := range req.Inputs {
		if !filepath.IsAbs(p) || strings.Contains(p, "${") {
			return nil, nil, fmt.Errorf("%q ist kein absoluter Dateipfad", p)
		}
	}
	if len(req.FilterComplex) == 0 || len(req.FilterComplex) > 8000 || movieRe.MatchString(unquote.Replace(req.FilterComplex)) {
		return nil, nil, errors.New("Filterkette fehlt, ist zu lang oder enthält movie/amovie")
	}
	if req.At < 0 || req.At > 24*3600 {
		return nil, nil, errors.New("ungültiger Zeitpunkt")
	}
	shown := false
	for _, l := range append(append([]string{}, req.Outputs...), req.AudioOutputs...) {
		if !labelRe.MatchString(l) {
			return nil, nil, fmt.Errorf("ungültiges Label %q", l)
		}
	}
	for _, l := range req.Outputs {
		shown = shown || l == req.Show
	}
	if !shown || len(req.Outputs)+len(req.AudioOutputs) > 16 {
		return nil, nil, errors.New("gewählter Ausgang ist kein Bild-Ausgang der Filterkette")
	}
	head := []string{"-nostdin", "-hide_banner", "-v", "error"}
	before = append(append(append(append([]string{}, head...), inputArgs(req)...), "-map", "0:v:0", "-vf", previewScale), imageOut...)

	// Eine direkt durchgereichte Datei-Spur ("0:v") wird ohne Klammern zugeordnet.
	ref := func(l string) string {
		if strings.Contains(l, ":") {
			return l
		}
		return "[" + l + "]"
	}
	show := req.Show
	chain := req.FilterComplex + ";[" + show + "]" + previewScale + "[ompprev]"
	after = append(append(append([]string{}, head...), inputArgs(req)...), "-filter_complex", chain, "-map", "[ompprev]")
	after = append(after, imageOut...)
	// Alle übrigen Ausgänge müssen zugeordnet sein, sonst bricht ffmpeg ab.
	for _, l := range req.Outputs {
		if l != show {
			after = append(after, "-map", ref(l), "-frames:v", "1", "-f", "null", "-")
		}
	}
	for _, l := range req.AudioOutputs {
		after = append(after, "-map", ref(l), "-t", "0.1", "-f", "null", "-")
	}
	return before, after, nil
}

func (m *Module) frame(w http.ResponseWriter, r *http.Request) {
	var req frameRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeErr(w, 400, "ungültiger Body: "+err.Error())
		return
	}
	before, after, err := frameArgs(req)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// Sonst wartet der Job in der Schlange darauf, dass die Datei auftaucht.
	for _, p := range req.Inputs {
		if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
			writeErr(w, 422, fmt.Sprintf("Datei nicht gefunden oder nicht lesbar: %s", p))
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	out := map[string]string{}
	for _, step := range []struct {
		name string
		args []string
	}{{"before", before}, {"after", after}} {
		res := m.disp.Run(ctx, jobrun.Spec{Caller: "preview", Tool: "ffmpeg", Args: step.args, Target: "local", Class: jobrun.ClassInteractive,
			Label: "filter preview", Inputs: req.Inputs, TimeoutS: 30})
		switch {
		case errors.Is(res.Err, context.DeadlineExceeded) || ctx.Err() != nil:
			writeErr(w, 422, "Kein Bild innerhalb von 40 Sekunden: Server ausgelastet oder Filter zu langsam")
			return
		case res.Err != nil:
			writeErr(w, 422, res.Err.Error())
			return
		case res.ExitCode != 0 || len(res.Stdout) == 0:
			msg := strings.Join(res.Tail, "\n")
			if msg == "" {
				msg = "ffmpeg lieferte kein Bild (Zeitpunkt hinter dem Ende?)"
			}
			writeErr(w, 422, msg)
			return
		}
		out[step.name] = base64.StdEncoding.EncodeToString(res.Stdout)
	}
	if a := m.deps().Audit; a != nil {
		a.Log(m.deps().Actor(r), "job", "preview", "frame", map[string]any{"inputs": req.Inputs})
	}
	writeJSON(w, 200, out)
}
