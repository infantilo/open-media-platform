package newscut

// Schnitt-Proxy in Stücken (Kapitel 116.4): H.264 nur Intra-Bilder mit Ton, je Stück eine feste Bildzahl (≈ 2 s).
// Fertige Dateien werden direkt gelesen; eine wachsende Datei wird fortlaufend von vorn mitgelesen und über stdin an
// ffmpeg gereicht (in der offenen MXF-Datei kann nicht gesprungen werden, ARCHITECTURE §40.2). Ein Stück ist ab dem
// Eintrag in list.csv vollständig und damit schneidbar.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	proxyHeight     = 360
	maxProxyWorkers = 2
	proxyKeep       = 7 * 24 * time.Hour
)

// ProxyStatus ist der Stand des Schnitt-Proxys einer Quelle.
type ProxyStatus struct {
	Key       string `json:"key"`
	State     string `json:"state"` // queued | running | done | error
	Frames    int64  `json:"frames"`
	SegFrames int64  `json:"segFrames"`
	// Verified: Bildzahl stimmt mit der Zeitachse der fertigen Originaldatei überein.
	Verified bool   `json:"verified"`
	Error    string `json:"error,omitempty"`
}

type proxyMeta struct {
	Rev       string `json:"rev"`
	Done      bool   `json:"done"`
	Frames    int64  `json:"frames"`
	SegFrames int64  `json:"segFrames"`
	Error     string `json:"error,omitempty"`
}

type proxies struct {
	dir   string
	tools *tools
	media Media
	ctx   context.Context
	poll  time.Duration
	quiet time.Duration // 0 = growQuiet

	mu      sync.Mutex
	running map[string]bool
	wg      sync.WaitGroup
}

func newProxies(ctx context.Context, dir string, t *tools, m Media) *proxies {
	return &proxies{ctx: ctx, dir: dir, tools: t, media: m, poll: time.Second, running: map[string]bool{}}
}

func proxyKey(ref string) string {
	// "|a2": Tonformat-Version (FLAC-Blockgröße 20 ms, Stücke tragen genau 2,000 s Ton); ältere Proxys werden dadurch neu erzeugt.
	h := sha256.Sum256([]byte(ref + "|a2"))
	return hex.EncodeToString(h[:12])
}

func segFramesFor(s Source) int64 { return max(1, (2*s.Rate.Num+s.Rate.Den/2)/s.Rate.Den) }

func (p *proxies) readMeta(key string) (proxyMeta, bool) {
	var m proxyMeta
	b, err := os.ReadFile(filepath.Join(p.dir, key, "meta.json"))
	if err != nil || json.Unmarshal(b, &m) != nil {
		return proxyMeta{}, false
	}
	return m, true
}

func (p *proxies) writeMeta(key string, m proxyMeta) error {
	b, _ := json.Marshal(m)
	tmp := filepath.Join(p.dir, key, "meta.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(p.dir, key, "meta.json"))
}

// segments zählt die fertigen Stücke laut list.csv (nur vollständige Zeilen).
func (p *proxies) segments(key string) int64 {
	b, err := os.ReadFile(filepath.Join(p.dir, key, "list.csv"))
	if err != nil {
		return 0
	}
	return int64(bytes.Count(b, []byte("\n")))
}

// Ensure startet bei Bedarf den Mitleser und liefert den Stand.
func (p *proxies) Ensure(ctx context.Context, ref string) (ProxyStatus, error) {
	s, err := p.media.Resolve(ctx, ref)
	if err != nil {
		return ProxyStatus{}, err
	}
	if !s.HasVideo {
		return ProxyStatus{}, fmt.Errorf("%w: Quelle ohne Bild", ErrValidation)
	}
	key := proxyKey(ref)
	st := ProxyStatus{Key: key, SegFrames: segFramesFor(s)}
	p.mu.Lock()
	defer p.mu.Unlock()
	m, ok := p.readMeta(key)
	if p.running[key] {
		st.State, st.Frames = "running", p.segments(key)*st.SegFrames
		return st, nil
	}
	if ok && m.Done {
		// Während der Aufnahme gebaut: jetzt gegen die Zeitachse der fertigen Datei prüfen.
		fresh := m.Rev == s.Rev || (m.Rev == "growing" && (s.Growing || m.Frames == s.Frames))
		if fresh {
			st.State, st.Frames, st.SegFrames = "done", m.Frames, m.SegFrames
			st.Verified = !s.Growing && m.Frames == s.Frames
			_ = os.Chtimes(filepath.Join(p.dir, key), time.Now(), time.Now())
			return st, nil
		}
	}
	if ok && m.Error != "" && m.Rev == s.Rev {
		st.State, st.Error = "error", m.Error
		return st, nil
	}
	if len(p.running) >= maxProxyWorkers {
		st.State = "queued"
		return st, nil
	}
	p.running[key] = true
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		err := p.build(p.ctx, key, s)
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.running, key)
		if err != nil && p.ctx.Err() == nil {
			slog.Warn("newscut: Schnitt-Proxy fehlgeschlagen", "ref", s.Ref, "error", err)
			_ = p.writeMeta(key, proxyMeta{Rev: s.Rev, Error: err.Error()})
		}
	}()
	st.State = "running"
	return st, nil
}

// Retry verwirft einen fehlgeschlagenen Stand.
func (p *proxies) Retry(ref string) {
	key := proxyKey(ref)
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.running[key] {
		_ = os.RemoveAll(filepath.Join(p.dir, key))
	}
}

func (p *proxies) build(ctx context.Context, key string, s Source) error {
	dir := filepath.Join(p.dir, key)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	seg := segFramesFor(s)
	fps := fmt.Sprintf("%d/%d", s.Rate.Num, s.Rate.Den)
	vf := "setpts=PTS-STARTPTS,"
	if s.Interlaced {
		vf += "yadif=mode=0,"
	}
	vf += fmt.Sprintf("fps=%s,scale=-2:%d,format=yuv420p", fps, proxyHeight)
	input := "file:" + s.Path
	if s.Growing {
		input = "pipe:0"
	}
	graph := "[0:v:0]" + vf + "[v]"
	if s.AudioStreams > 0 {
		graph += ";" + stereoSource(0, s) + "[a]"
	}
	args := []string{"-nostdin", "-v", "error", "-y", "-i", input, "-filter_complex", graph, "-map", "[v]"}
	if s.Growing {
		// stdin ist die Quelle (ohne -nostdin); kurze Analyse, sonst entsteht das erste Stück erst nach vielen Sekunden.
		args = append([]string{"-probesize", "1M", "-analyzeduration", "1M"}, args[1:]...)
	}
	if s.AudioStreams > 0 {
		// FLAC statt AAC: ohne Vorlauf beginnt jedes Stück mit Bild 0 bei Zeit 0, der Player kann bildgenau anfahren.
		args = append(args, "-map", "[a]", "-c:a", "flac", "-frame_size", "960", "-ar", "48000", "-strict", "-2")
	}
	frameSec := float64(s.Rate.Den) / float64(s.Rate.Num)
	args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-tune", "zerolatency", "-crf", "28", "-g", "1", "-bf", "0",
		"-f", "segment", "-segment_time", strconv.FormatFloat(float64(seg)*frameSec, 'f', 6, 64),
		// Kleine Toleranz gegen Rundung. Mit einer halben Bilddauer würde schon das letzte Bild eines Stücks (bei
		// verschobenen Bildzeiten) das nächste beginnen.
		"-segment_time_delta", "0.002", "-segment_format", "mp4",
		"-segment_format_options", "movflags=+faststart:strict=-2", "-segment_list", filepath.Join(dir, "list.csv"),
		"-segment_list_type", "csv", "-reset_timestamps", "1", filepath.Join(dir, "%05d.mp4"))
	if s.Growing {
		// Läuft ohne Zulassung auf dem Orchestrator-Rechner (stdin): höchstens zwei Encoder-Fäden vor dem Ausgabepfad.
		args = append(args[:len(args)-1:len(args)-1], "-threads", "2", args[len(args)-1])
	}
	j := job{caller: callerProxy, class: "interactive", label: "News Cut Proxy: " + s.Title, args: args}
	var followErr error
	if s.Growing {
		// Wachsende Datei: Mitlesen über stdin, das geht nur lokal (der Dispatcher zeigt den Prozess trotzdem an).
		pr, pw := io.Pipe()
		j.stdin = pr
		done := make(chan struct{})
		go func() {
			defer close(done)
			followErr = p.follow(ctx, s, pw)
			_ = pw.Close()
		}()
		err := p.tools.exec(ctx, j)
		_ = pr.CloseWithError(io.ErrClosedPipe) // Mitleser beenden, falls ffmpeg vorher aufhört
		<-done
		if err != nil {
			return err
		}
	} else if err := p.tools.exec(ctx, j); err != nil {
		return err
	}
	if followErr != nil && !errors.Is(followErr, io.ErrClosedPipe) {
		return followErr
	}
	n := p.segments(key)
	if n == 0 {
		return errors.New("keine Bilder gelesen")
	}
	last, err := p.countFrames(ctx, filepath.Join(dir, fmt.Sprintf("%05d.mp4", n-1)))
	if err != nil {
		return err
	}
	return p.writeMeta(key, proxyMeta{Rev: s.Rev, Done: true, Frames: (n-1)*seg + last, SegFrames: seg})
}

// growQuiet: so lange darf eine wachsende Datei unverändert bleiben, bis die Aufnahme als beendet gilt. Der Dienst hat beim Mitlesen keine
// Vollmacht einer Person mehr (Stunden nach der Anfrage) und kann die Plattform nicht fragen; er erkennt das Ende an der Datei selbst.
const growQuiet = 20 * time.Second

// follow reicht die wachsende Datei an ffmpeg, bis die Aufnahme beendet und alles gelesen ist.
func (p *proxies) follow(ctx context.Context, s Source, w io.Writer) error {
	f, err := os.Open(s.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	quiet := p.quiet
	if quiet <= 0 {
		quiet = growQuiet
	}
	finished := false
	lastSize, lastChange := int64(-1), time.Now()
	for {
		if _, err := io.Copy(w, r); err != nil {
			return fmt.Errorf("Mitlesen: %w", err)
		}
		if finished {
			return nil
		}
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if st.Size() != lastSize {
			lastSize, lastChange = st.Size(), time.Now()
		} else if time.Since(lastChange) >= quiet {
			finished = true // ein letzter Durchlauf liest den Rest
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(p.poll):
		}
	}
}

func (p *proxies) countFrames(ctx context.Context, file string) (int64, error) {
	out, err := exec.CommandContext(ctx, p.tools.ffprobe, "-v", "error", "-count_packets", "-select_streams", "v:0",
		"-show_entries", "stream=nb_read_packets", "-of", "csv=p=0", "file:"+file).Output()
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.Trim(strings.TrimSpace(string(out)), ","), 10, 64)
}

// SegmentFile liefert den Pfad eines fertigen Stücks.
func (p *proxies) SegmentFile(key string, n int64) (string, bool) {
	if len(key) != 24 || strings.Trim(key, "0123456789abcdef") != "" || n < 0 || n >= p.segments(key) {
		return "", false
	}
	path := filepath.Join(p.dir, key, fmt.Sprintf("%05d.mp4", n))
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	return path, true
}

// Cleanup entfernt lange ungenutzte Proxys.
func (p *proxies) Cleanup() {
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && !p.running[e.Name()] && time.Since(info.ModTime()) > proxyKeep {
			_ = os.RemoveAll(filepath.Join(p.dir, e.Name()))
		}
	}
}

// thumbSlots begrenzt gleichzeitige Bild-Auszüge (Zeitleisten-Vorschaubilder sollen die CPU nicht belasten).
var thumbSlots = make(chan struct{}, 2)

// Thumb liefert ein kleines JPEG (60 px hoch) des Proxy-Bildes frame; einmal erzeugt, liegt es im Proxy-Ordner
// (thumbs/<frame>.jpg) und verschwindet mit ihm (Cleanup).
func (p *proxies) Thumb(ctx context.Context, key string, frame int64) (string, error) {
	m, ok := p.readMeta(key)
	if !ok || m.SegFrames <= 0 || frame < 0 {
		return "", fs.ErrNotExist
	}
	seg, ok := p.SegmentFile(key, frame/m.SegFrames)
	if !ok {
		return "", fs.ErrNotExist
	}
	dir := filepath.Join(p.dir, key, "thumbs")
	out := filepath.Join(dir, strconv.FormatInt(frame, 10)+".jpg")
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	select {
	case thumbSlots <- struct{}{}:
		defer func() { <-thumbSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp := out + ".tmp.jpg"
	local := frame % m.SegFrames
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, p.tools.ffmpeg, "-nostdin", "-v", "error", "-y", "-i", "file:"+seg,
		"-vf", fmt.Sprintf(`select=eq(n\,%d),scale=-2:60`, local), "-frames:v", "1", "-q:v", "5", "file:"+tmp)
	if b, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(b)))
	}
	if st, err := os.Stat(tmp); err != nil || st.Size() == 0 {
		_ = os.Remove(tmp)
		return "", fs.ErrNotExist // Bild jenseits des Stücks (letztes Stück kürzer)
	}
	return out, os.Rename(tmp, out)
}
