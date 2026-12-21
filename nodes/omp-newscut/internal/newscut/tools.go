package newscut

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// Aufrufer-Schlüssel (Anzeige und Protokoll)
const (
	callerRender = "newscut"       // Rendern (Vorschau, MXF, MP4) und Voice-over-Aufbereitung
	callerProxy  = "newscut-proxy" // Schnitt-Proxys
)

type tools struct {
	ffmpeg, ffprobe string
}

func newTools(ffmpeg, ffprobe string) *tools {
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	if ffprobe == "" {
		ffprobe = "ffprobe"
	}
	return &tools{ffmpeg: ffmpeg, ffprobe: ffprobe}
}

// job beschreibt einen ffmpeg-Lauf des Dienstes.
type job struct {
	caller string
	class  string // "batch" | "interactive" (nur zur Anzeige; ffmpeg läuft immer mit nice 10)
	label  string
	args   []string
	stdin  io.Reader         // Eingabe über stdin (Mitlesen wachsender Dateien)
	onLine func(line string) // Zeilen der Standardfehlerausgabe
}

// exec führt ffmpeg lokal aus.
func (t *tools) exec(ctx context.Context, j job) error {
	return t.local(ctx, j, nil)
}

// local startet ffmpeg auf diesem Rechner (nice 10, wie lokale Dispatcher-Jobs).
func (t *tools) local(ctx context.Context, j job, pgid *atomic.Int64) error {
	name, args := t.ffmpeg, j.args
	if n, err := exec.LookPath("nice"); err == nil {
		name, args = n, append([]string{"-n", "10", t.ffmpeg}, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = j.stdin
	// Eigene Prozessgruppe, damit der Sendeschutz alle Fäden drosseln kann.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}
	if pgid != nil {
		pgid.Store(int64(cmd.Process.Pid))
		defer pgid.Store(0)
	}
	var tail []string
	sc := bufio.NewScanner(stderr)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		l := sc.Text()
		if j.onLine != nil {
			j.onLine(l)
		}
		if tail = append(tail, l); len(tail) > 40 {
			tail = tail[1:]
		}
	}
	_, _ = io.Copy(io.Discard, stderr)
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg: %w: %s", err, errTail(tail))
	}
	return nil
}

// errTail: Fehlertext aus den letzten Zeilen, ohne Fortschrittszeilen (`schlüssel=wert`), höchstens 600 Zeichen.
func errTail(lines []string) string {
	var keep []string
	for _, l := range lines {
		k, v, ok := strings.Cut(l, "=")
		if l == "" || (ok && !strings.ContainsAny(k, " \t") && !strings.Contains(v, " ")) {
			continue
		}
		keep = append(keep, l)
	}
	msg := strings.TrimSpace(strings.Join(keep, "\n"))
	if len(msg) > 600 {
		msg = msg[len(msg)-600:]
	}
	return msg
}

// probe liest die Streams einer Datei (auch einer noch wachsenden).
func (t *tools) probe(ctx context.Context, path string) (Source, error) {
	return ProbeFile(ctx, t.ffprobe, path)
}

func (t *tools) run(ctx context.Context, caller, label string, args []string) error {
	return t.exec(ctx, job{caller: caller, class: "interactive", label: label, args: args})
}

// runProgress startet ffmpeg mit `-progress pipe:2` (Fortschritt auf der Standardfehlerausgabe: geht auch über den
// Dispatcher) und meldet 0–99 %, gedrosselt auf ≥1 s Abstand, anhand von out_time gegen die Ausgabedauer totalS.
func (t *tools) runProgress(ctx context.Context, j job, totalS float64, onPct func(int)) error {
	if onPct != nil && totalS > 0 {
		j.args = append([]string{"-progress", "pipe:2", "-nostats"}, j.args...)
		last, lastPct := time.Time{}, -1
		j.onLine = func(l string) {
			if pct, ok := progressPct(l, totalS); ok && pct != lastPct && time.Since(last) >= time.Second {
				last, lastPct = time.Now(), pct
				onPct(pct)
			}
		}
	}
	return t.exec(ctx, j)
}

// stereoSource liefert den Filteranfang, der aus Eingang n ein Stereosignal (48 kHz) mit Beginn bei 0 macht.
// Genommen werden die ersten beiden Monospuren, sonst die erste Tonspur.
func stereoSource(n int, s Source) string {
	const tail = "aresample=48000:async=1:first_pts=0,aformat=sample_fmts=fltp:channel_layouts=stereo"
	if s.MonoPair {
		return fmt.Sprintf("[%d:a:0][%d:a:1]amerge=inputs=2,%s", n, n, tail)
	}
	return fmt.Sprintf("[%d:a:0]%s", n, tail)
}

// progressPct liest eine Zeile der ffmpeg-Fortschrittsausgabe (`out_time_us=…`; `out_time_ms` ist trotz Namens ebenfalls µs).
func progressPct(line string, totalS float64) (int, bool) {
	k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
	if !ok || (k != "out_time_us" && k != "out_time_ms") {
		return 0, false
	}
	us, err := strconv.ParseInt(v, 10, 64)
	if err != nil || us < 0 {
		return 0, false
	}
	return min(99, int(float64(us)/1e6/totalS*100)), true
}
