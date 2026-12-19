package newscut

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

// Grafiken der Grafikspur zu Bildfolgen mit Alpha rendern (Platz „graphics“, Anbieter Nr. 0, Entwurf CONTRACT-GRAPHICS.md §3–§6).
// Ein headless Chromium (Steuerung über das Debug-Protokoll auf Pipes, keine Netzwerkports) zeichnet die Szene der Vorlage mit
// derselben Laufzeit wie Sendung und Monitor (`gfx_runtime.js` = `ui/modules/ograf-editor/runtime.js`) und stellt sie je Bild
// mit `seekTo` (OGraf `setActionsSchedule` + `goToTime`) auf die Zeit der Zeitleiste. Nur Bilder, in denen sich etwas bewegt, werden
// aufgenommen; ruhende Strecken zeigen das letzte Bild entsprechend länger.

//go:embed gfx_runtime.js
var gfxRuntime string

// gfxLayer ist eine gerenderte Grafik: Liste (ffmpeg concat) der Einzelbilder mit Dauer.
type gfxLayer struct {
	List string // Pfad der concat-Liste
	At   int64  // Beginn in Projekt-Bildern
}

type gfxScene struct {
	Elements []struct {
		Anim struct {
			In  *struct{ Ms, Delay float64 } `json:"in"`
			Out *struct{ Ms, Delay float64 } `json:"out"`
		} `json:"anim"`
	} `json:"elements"`
}

// animSpan: längste Ein-/Ausblendung der Szene (ms inkl. Verzögerung) — so lange nach einer Aktion kann sich das Bild ändern.
func animSpan(scene []byte) (inMs, outMs float64) {
	var s gfxScene
	if json.Unmarshal(scene, &s) != nil {
		return 1000, 1000
	}
	for _, e := range s.Elements {
		if e.Anim.In != nil {
			inMs = max(inMs, e.Anim.In.Delay+max(e.Anim.In.Ms, 0))
		}
		if e.Anim.Out != nil {
			outMs = max(outMs, e.Anim.Out.Delay+max(e.Anim.Out.Ms, 0))
		}
	}
	return
}

type gfxAction struct {
	Timestamp int64          `json:"timestamp"`
	Action    map[string]any `json:"action"`
}

// gfxSchedule: Einblenden bei 0, je Marke einen Schritt weiter, Ausblenden an der Aus-Marke oder so, dass es am letzten Bild
// endet (wie gfx-logic.ts).
func gfxSchedule(g Gfx, rate review.Rate, outMs float64) []gfxAction {
	ms := func(f int64) int64 { return (f*1000*rate.Den + rate.Num/2) / rate.Num }
	play := map[string]any{"type": "playAction", "params": map[string]any{}}
	out := []gfxAction{{0, play}}
	var last int64
	for _, s := range g.Steps {
		if s > 0 && s < g.Len {
			out = append(out, gfxAction{ms(s), play})
			last = ms(s)
		}
	}
	stop := ms(g.Len) - int64(outMs)
	if g.Out > 0 && g.Out < g.Len {
		stop = ms(g.Out)
	}
	if stop < last {
		stop = last
	}
	return append(out, gfxAction{stop, map[string]any{"type": "stopAction", "params": map[string]any{}}})
}

// changingFrames: Bilder (0…len−1 der Grafik), die einzeln aufgenommen werden müssen: von jeder Aktion bis Ende ihrer Animation.
func changingFrames(sched []gfxAction, length int64, rate review.Rate, inMs, outMs float64) []bool {
	need := make([]bool, length)
	frameMs := func(f int64) float64 { return float64(f*1000*rate.Den) / float64(rate.Num) }
	for _, a := range sched {
		span := inMs
		if a.Action["type"] == "stopAction" {
			span = outMs
		}
		for f := int64(0); f < length; f++ {
			t := frameMs(f)
			if t >= float64(a.Timestamp)-frameMs(1) && t <= float64(a.Timestamp)+span+frameMs(1) {
				need[f] = true
			}
		}
	}
	if length > 0 {
		need[0] = true
		need[length-1] = true
	}
	return need
}

// cdp spricht das Chromium-Debug-Protokoll über Pipes (fd 3 = Befehle, fd 4 = Antworten; Nachrichten mit NUL beendet).
type cdp struct {
	w    *os.File
	r    *bufio.Reader
	id   int
	sess string
}

func (c *cdp) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.id++
	id := c.id
	msg := map[string]any{"id": id, "method": method, "params": params}
	if c.sess != "" {
		msg["sessionId"] = c.sess
	}
	b, _ := json.Marshal(msg)
	if _, err := c.w.Write(append(b, 0)); err != nil {
		return nil, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line, err := c.r.ReadBytes(0)
		if err != nil {
			return nil, fmt.Errorf("Chromium beendet: %w", err)
		}
		var resp struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(bytes.TrimRight(line, "\x00"), &resp) != nil || resp.ID != id {
			continue // Ereignis oder Antwort auf etwas anderes
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, resp.Error.Message)
		}
		return resp.Result, nil
	}
}

func chromiumBinary() (string, error) {
	if b := os.Getenv("OMP_CHROMIUM"); b != "" {
		return b, nil
	}
	for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable"} {
		if p, err := exec.LookPath(n); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("%w: Chromium fehlt (für Grafiken in Vorschau/Ausgabe; Pfad in OMP_CHROMIUM)", ErrValidation)
}

const gfxPage = `<!doctype html><html><head><meta charset="utf-8"><style>html,body{margin:0;background:transparent;overflow:hidden}</style></head><body>
<script type="module">
%s
let handle = null;
window.__load = async (scene, data, base) => {
  if (handle) handle.destroy();
  handle = renderScene(document.body, scene, data, { scale: () => window.innerWidth / scene.width, resolveAsset: (f) => base + f });
  await handle.ready;
  return true;
};
window.__loadCode = async (url, data, nonRT) => {
  if (handle) handle.destroy();
  handle = renderCode(document.body, data, { moduleUrl: url, nonRealTime: nonRT, scale: () => window.innerWidth / 1920 });
  await handle.ready;
  return true;
};
window.__at = (schedule, t, data) => handle.seekTo(schedule, t, data).then(() => true);
window.__ready = true;
</script></body></html>`

// renderGraphics rendert alle Grafiken des Dokuments nach dir; Rückgabe je Grafik die concat-Liste.
func renderGraphics(ctx context.Context, d Doc, rate review.Rate, width, height int, dir string) ([]gfxLayer, error) {
	if len(d.Graphics) == 0 {
		return nil, nil
	}
	root, err := filepath.Abs(templatesDir())
	if err != nil {
		return nil, err
	}
	scenes := make([][]byte, len(d.Graphics))
	type codeRef struct {
		url   string
		nonRT bool
	}
	codes := make([]*codeRef, len(d.Graphics))
	for i, g := range d.Graphics {
		if b, ok := readScene(root, g.Ref); ok {
			scenes[i] = b
		} else if main, nonRT, ok := codeTemplate(root, g.Ref); ok {
			codes[i] = &codeRef{url: "file://" + filepath.Join(root, g.Ref, filepath.FromSlash(main)), nonRT: nonRT}
		} else {
			return nil, fmt.Errorf("%w: Grafik „%s“: Vorlage %q ist unbekannt oder hat weder Szene noch Modul", ErrValidation, g.Label, g.Ref)
		}
	}
	bin, err := chromiumBinary()
	if err != nil {
		return nil, err
	}
	dir, err = filepath.Abs(dir) // Chromium und ffmpeg laufen mit eigenem Arbeitsverzeichnis
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	page := filepath.Join(dir, "gfx.html")
	if err := os.WriteFile(page, []byte(fmt.Sprintf(gfxPage, gfxRuntime)), 0o644); err != nil {
		return nil, err
	}

	cmdR, cmdW, _ := os.Pipe() // Browser liest Befehle (fd 3)
	resR, resW, _ := os.Pipe() // Browser schreibt Antworten (fd 4)
	args := []string{"--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run", "--disable-extensions", "--disable-dev-shm-usage",
		"--allow-file-access-from-files", "--remote-debugging-pipe", "--user-data-dir=" + filepath.Join(dir, "profile"), "about:blank"}
	if os.Geteuid() == 0 || os.Getenv("OMP_CHROMIUM_NO_SANDBOX") == "1" {
		args = append(args, "--no-sandbox")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	var stderr tailBuf
	cmd.Stderr = &stderr
	cmd.ExtraFiles = []*os.File{cmdR, resW}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("Chromium startet nicht: %w", err)
	}
	cmdR.Close()
	resW.Close()
	defer func() {
		cancel()
		_ = cmd.Wait()
		cmdW.Close()
		resR.Close()
	}()
	c := &cdp{w: cmdW, r: bufio.NewReaderSize(resR, 1<<20)}

	res, err := c.call(ctx, "Target.createTarget", map[string]any{"url": "about:blank"})
	if err != nil {
		return nil, fmt.Errorf("%w %s (ohne Benutzer-Sandbox: OMP_CHROMIUM_NO_SANDBOX=1)", err, stderr.String())
	}
	var tgt struct {
		TargetID string `json:"targetId"`
	}
	_ = json.Unmarshal(res, &tgt)
	res, err = c.call(ctx, "Target.attachToTarget", map[string]any{"targetId": tgt.TargetID, "flatten": true})
	if err != nil {
		return nil, err
	}
	var att struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(res, &att)
	c.sess = att.SessionID
	for _, step := range []struct {
		m string
		p any
	}{
		{"Page.enable", map[string]any{}},
		{"Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false}},
		{"Emulation.setDefaultBackgroundColorOverride", map[string]any{"color": map[string]any{"r": 0, "g": 0, "b": 0, "a": 0}}},
		{"Page.navigate", map[string]any{"url": "file://" + page}},
	} {
		if _, err := c.call(ctx, step.m, step.p); err != nil {
			return nil, err
		}
	}
	eval := func(expr string) (json.RawMessage, error) {
		r, err := c.call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "awaitPromise": true, "returnByValue": true})
		if err != nil {
			return nil, err
		}
		var out struct {
			Result struct {
				Value json.RawMessage `json:"value"`
			} `json:"result"`
			Exception *struct {
				Text string `json:"text"`
			} `json:"exceptionDetails"`
		}
		_ = json.Unmarshal(r, &out)
		if out.Exception != nil {
			return nil, fmt.Errorf("Seite: %s", out.Exception.Text)
		}
		return out.Result.Value, nil
	}
	// Seite geladen? Bei hoher Last (Chromium-Start, laufende Ausgaben) dauert das; erst nach 60 s aufgeben.
	var lastErr error
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(150 * time.Millisecond) {
		v, err := eval("window.__ready === true")
		if err == nil && string(v) == "true" {
			break
		}
		lastErr = err
		if time.Now().After(deadline) || ctx.Err() != nil {
			return nil, fmt.Errorf("Grafikseite lädt nicht (%v) %s", lastErr, stderr.String())
		}
	}

	var layers []gfxLayer
	for gi, g := range d.Graphics {
		gdir := filepath.Join(dir, fmt.Sprintf("g%d", gi))
		if err := os.MkdirAll(gdir, 0o755); err != nil {
			return nil, err
		}
		inMs, outMs := 2000.0, 1000.0 // Vorlagen mit Code: Dauer der Animationen unbekannt, großzügig annehmen
		if codes[gi] == nil {
			inMs, outMs = animSpan(scenes[gi])
		}
		sched := gfxSchedule(g, rate, outMs)
		schedJSON, _ := json.Marshal(sched)
		data := g.Data
		if len(data) == 0 {
			data = json.RawMessage(`{}`)
		}
		base := "file://" + filepath.Join(root, g.Ref) + "/"
		load := fmt.Sprintf("window.__load(%s,%s,%q)", scenes[gi], data, base)
		if c := codes[gi]; c != nil {
			load = fmt.Sprintf("window.__loadCode(%q,%s,%t)", c.url, data, c.nonRT)
		}
		if _, err := eval(load); err != nil {
			return nil, err
		}
		need := changingFrames(sched, g.Len, rate, inMs, outMs)
		var list strings.Builder
		frameSec := float64(rate.Den) / float64(rate.Num)
		lastFile, run := "", int64(0)
		flush := func() {
			if lastFile != "" && run > 0 {
				fmt.Fprintf(&list, "file '%s'\nduration %.6f\n", lastFile, float64(run)*frameSec)
			}
		}
		for f := int64(0); f < g.Len; f++ {
			if !need[f] && lastFile != "" {
				run++ // ruhende Strecke: letztes Bild bleibt stehen
				continue
			}
			tms := (f * 1000 * rate.Den) / rate.Num
			if _, err := eval(fmt.Sprintf("window.__at(%s,%d,%s)", schedJSON, tms, data)); err != nil {
				return nil, err
			}
			shot, err := c.call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"})
			if err != nil {
				return nil, err
			}
			var sr struct {
				Data string `json:"data"`
			}
			_ = json.Unmarshal(shot, &sr)
			png, err := base64.StdEncoding.DecodeString(sr.Data)
			if err != nil || len(png) == 0 {
				return nil, fmt.Errorf("Bildaufnahme fehlgeschlagen")
			}
			flush()
			lastFile = filepath.Join(gdir, fmt.Sprintf("%06d.png", f))
			run = 1
			if err := os.WriteFile(lastFile, png, 0o644); err != nil {
				return nil, err
			}
		}
		flush()
		if lastFile != "" { // concat-Demuxer: letztes Bild noch einmal nennen, sonst fehlt seine Dauer
			fmt.Fprintf(&list, "file '%s'\n", lastFile)
		}
		lp := filepath.Join(gdir, "list.txt")
		if err := os.WriteFile(lp, []byte(list.String()), 0o644); err != nil {
			return nil, err
		}
		layers = append(layers, gfxLayer{List: lp, At: g.At})
	}
	return layers, nil
}

// tailBuf behält die letzten Bytes der Chromium-Meldungen für Fehlertexte.
type tailBuf struct{ b []byte }

func (t *tailBuf) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 600 {
		t.b = t.b[len(t.b)-600:]
	}
	return len(p), nil
}

func (t *tailBuf) String() string { return strings.TrimSpace(string(t.b)) }
