package newscut

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

// jobRunner: der Job-Dispatcher (internal/jobrun) — Hostwahl, Sperren je Aufrufer, Anzeige unter „ffmpeg-Jobs“.
type jobRunner interface {
	Active() bool
	Run(ctx context.Context, spec jobrun.Spec) jobrun.Result
	Track(spec jobrun.Spec, cancel func()) (func(error), error)
}

// Aufrufer-Schlüssel für Standardziel und Sperren (jobrun.Config.Defaults, HostOpts.Deny).
const (
	callerRender = "newscut"       // Rendern (Vorschau, MXF, MP4) und Voice-over-Aufbereitung
	callerProxy  = "newscut-proxy" // Schnitt-Proxys
)

type tools struct {
	ffmpeg, ffprobe string
	jobs            jobRunner // nil: direkt ausführen (Tests, Modul ohne Dispatcher)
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

// job beschreibt einen ffmpeg-Lauf des Moduls.
type job struct {
	caller string
	class  jobrun.Class
	label  string
	args   []string
	stdin  io.Reader         // nur lokal möglich (der Dispatcher reicht keine Eingabe weiter)
	onLine func(line string) // Zeilen der Standardfehlerausgabe
}

// exec führt ffmpeg aus: über den Dispatcher, wenn er plant (Leader) und keine Eingabe über stdin nötig ist; sonst lokal mit
// nice, beim Dispatcher als laufender Prozess gemeldet (sichtbar, abbrechbar, Sperre des Aufrufers gilt).
func (t *tools) exec(ctx context.Context, j job) error {
	if t.jobs != nil && t.jobs.Active() && j.stdin == nil {
		in, out := jobrun.InferPaths("ffmpeg", j.args)
		res := t.jobs.Run(ctx, jobrun.Spec{Caller: j.caller, Tool: "ffmpeg", Args: j.args, Class: j.class, Label: j.label,
			Inputs: in, Outputs: out, OnStderr: j.onLine})
		if res.Err != nil {
			return fmt.Errorf("ffmpeg: %w", res.Err)
		}
		if res.ExitCode != 0 {
			return fmt.Errorf("ffmpeg: Exit-Code %d: %s", res.ExitCode, errTail(res.Tail))
		}
		return nil
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	finish := func(error) {}
	var pgid atomic.Int64
	if t.jobs != nil {
		renice := func(n int) error {
			if p := pgid.Load(); p > 0 {
				return syscall.Setpriority(syscall.PRIO_PGRP, int(p), n)
			}
			return errors.New("ffmpeg läuft noch nicht")
		}
		f, err := t.jobs.Track(jobrun.Spec{Caller: j.caller, Tool: "ffmpeg", Args: j.args, Class: j.class, Label: j.label, Renice: renice}, cancel)
		if err != nil {
			return fmt.Errorf("ffmpeg: %w", err)
		}
		finish = f
	}
	err := t.local(cctx, j, &pgid)
	finish(err)
	return err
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
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, t.ffprobe, "-v", "error", "-show_streams", "-of", "json", "file:"+path).Output()
	if err != nil {
		return Source{}, fmt.Errorf("Datei nicht lesbar: %w", err)
	}
	var pr struct {
		Streams []struct {
			Type       string `json:"codec_type"`
			Rate       string `json:"r_frame_rate"`
			Width      int    `json:"width"`
			Height     int    `json:"height"`
			FieldOrder string `json:"field_order"`
			Channels   int    `json:"channels"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &pr); err != nil {
		return Source{}, err
	}
	s := Source{Path: path}
	mono := 0
	for _, st := range pr.Streams {
		switch st.Type {
		case "video":
			if s.HasVideo {
				continue
			}
			s.HasVideo, s.Width, s.Height = true, st.Width, st.Height
			s.Rate = parseRate(st.Rate)
			switch st.FieldOrder {
			case "tt", "tb", "bb", "bt":
				s.Interlaced = true
			}
		case "audio":
			if s.AudioStreams < 2 && st.Channels == 1 {
				mono++
			}
			s.AudioStreams++
		}
	}
	s.MonoPair = mono == 2
	if s.HasVideo && s.Rate.Num <= 0 {
		return Source{}, fmt.Errorf("Bildrate unbekannt")
	}
	return s, nil
}

func parseRate(v string) review.Rate {
	n, d, ok := strings.Cut(v, "/")
	if !ok {
		d = "1"
	}
	num, e1 := strconv.ParseInt(n, 10, 64)
	den, e2 := strconv.ParseInt(d, 10, 64)
	if e1 != nil || e2 != nil || num <= 0 || den <= 0 {
		return review.Rate{}
	}
	return review.Rate{Num: num, Den: den}
}

func (t *tools) run(ctx context.Context, caller, label string, args []string) error {
	return t.exec(ctx, job{caller: caller, class: jobrun.ClassInteractive, label: label, args: args})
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
