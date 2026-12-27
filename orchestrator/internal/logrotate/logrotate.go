// Package logrotate begrenzt die Logdateien in .run: Orchestrator und lokal gestartete Nodes schreiben mit O_APPEND direkt
// hinein, deshalb wird kopiert (gzip) und gekürzt statt umbenannt — kein Prozess muss seine Datei neu öffnen.
package logrotate

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// FileInfo: eine Logdatei mit ihren Archiven.
type FileInfo struct {
	Name         string    `json:"name"`
	Bytes        int64     `json:"bytes"`
	Archives     int       `json:"archives"`
	ArchiveBytes int64     `json:"archiveBytes"`
	Modified     time.Time `json:"modified"`
}

// Rotator pflegt alle *.log-Dateien in Dir. Limit liefert Obergrenze je Datei (MB, 0 = aus) und Zahl der Archive.
type Rotator struct {
	Dir   string
	Limit func() (maxMB, keep int)
}

func (r *Rotator) logs() ([]string, error) {
	return filepath.Glob(filepath.Join(r.Dir, "*.log"))
}

// List beschreibt die Logdateien, größte zuerst.
func (r *Rotator) List() ([]FileInfo, error) {
	files, err := r.logs()
	if err != nil {
		return nil, err
	}
	out := []FileInfo{}
	for _, f := range files {
		st, err := os.Lstat(f)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		i := FileInfo{Name: filepath.Base(f), Bytes: st.Size(), Modified: st.ModTime()}
		arch, _ := filepath.Glob(f + ".*.gz")
		for _, a := range arch {
			if s, err := os.Stat(a); err == nil {
				i.Archives++
				i.ArchiveBytes += s.Size()
			}
		}
		out = append(out, i)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Bytes > out[b].Bytes })
	return out, nil
}

// Rotate kürzt alle Dateien über der Grenze; force rotiert jede nicht leere Datei. Liefert die rotierten Namen.
func (r *Rotator) Rotate(force bool) ([]string, error) {
	maxMB, keep := r.Limit()
	if maxMB <= 0 && !force {
		return nil, nil
	}
	files, err := r.logs()
	if err != nil {
		return nil, err
	}
	done := []string{}
	var first error
	for _, f := range files {
		st, err := os.Lstat(f)
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			continue
		}
		if !force && st.Size() < int64(maxMB)<<20 {
			continue
		}
		if err := rotateFile(f, keep); err != nil {
			if first == nil {
				first = fmt.Errorf("%s: %w", filepath.Base(f), err)
			}
			continue
		}
		done = append(done, filepath.Base(f))
	}
	return done, first
}

// rotateFile: f.1.gz ist das jüngste Archiv. keep <= 0: nur kürzen.
func rotateFile(f string, keep int) error {
	if keep > 0 {
		tmp := f + ".rotating"
		if err := compress(f, tmp); err != nil {
			_ = os.Remove(tmp) // Original bleibt unangetastet (z. B. Datenträger voll)
			return err
		}
		for i := keep - 1; i >= 1; i-- {
			_ = os.Rename(fmt.Sprintf("%s.%d.gz", f, i), fmt.Sprintf("%s.%d.gz", f, i+1))
		}
		if err := os.Rename(tmp, f+".1.gz"); err != nil {
			return err
		}
	}
	// Archive über der Grenze (auch nach einer Verringerung) entfernen.
	arch, _ := filepath.Glob(f + ".*.gz")
	for _, a := range arch {
		var n int
		if _, err := fmt.Sscanf(strings.TrimPrefix(a, f+"."), "%d.gz", &n); err == nil && n > keep {
			_ = os.Remove(a)
		}
	}
	return os.Truncate(f, 0)
}

func compress(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(out)
	_, err = io.Copy(z, in)
	if e := z.Close(); err == nil {
		err = e
	}
	if e := out.Close(); err == nil {
		err = e
	}
	return err
}

// Run prüft jede Minute.
func (r *Rotator) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if done, err := r.Rotate(false); err != nil {
			slog.Warn("logrotate", "error", err)
		} else if len(done) > 0 {
			slog.Info("logrotate: rotiert", "files", done)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
