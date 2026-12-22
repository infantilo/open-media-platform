// Verbindet den Prozess-Schritt „Dateiübertragung“ mit dem Datei-Modul (Kap. 124).
package main

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	filesmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/files"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
)

const (
	maxPatternFiles = 500 // Obergrenze je Lauf (wie bei einer Übertragung von Hand); der Rest folgt beim nächsten Lauf
	maxStepPaths    = 100
	omittedPrefix   = "ausgelassen: "
)

type fileTransferSteps struct{ files *filesmod.Module }

func (s fileTransferSteps) Abort(keyPrefix string) {
	s.files.CancelByRefPrefix(context.Background(), keyPrefix, "process")
}

func (s fileTransferSteps) Step(ctx context.Context, key, actor string, cfg process.FileTransferConfig) (process.FileTransferResult, bool, error) {
	var none process.FileTransferResult
	if !s.files.Ready() {
		return none, false, nil // Modul wird gerade eingehängt (Neustart)
	}
	t, found, err := s.files.TransferByRef(ctx, key)
	if err != nil {
		return none, false, err
	}
	if found {
		return s.result(ctx, t)
	}

	req := filesmod.TransferRequest{Mode: cfg.Mode, SrcRootID: cfg.SrcRoot, Paths: cfg.Paths, DstRootID: cfg.DstRoot, DstDir: cfg.DstDir, Conflict: cfg.Conflict, RefKey: key}
	if cfg.Pattern != "" {
		if req.Paths, err = s.matching(ctx, cfg); err != nil {
			return none, false, err
		}
		if len(req.Paths) == 0 {
			return none, true, nil // nichts zu tun ist bei einer Ordnerüberwachung kein Fehler
		}
	}

	if cfg.Pattern != "" {
		// Eine einzelne gesperrte oder gerade benutzte Datei soll nicht den ganzen Lauf verhindern: sie bleibt liegen und wird genannt.
		plan, err := s.files.PlanTransfer(ctx, req)
		if err != nil {
			return none, false, err
		}
		var omitted []string
		for _, it := range plan.Items {
			if it.Top == "" || (it.Status != "blocked" && it.Status != "locked" && it.Status != "confirm") || !slices.Contains(req.Paths, it.Top) {
				continue
			}
			omitted = append(omitted, it.Rel+": "+it.Error)
			req.Omitted = append(req.Omitted, filesmod.TransferItem{Rel: it.Rel, Status: "skipped", Error: omittedPrefix + it.Error})
			req.Paths = slices.DeleteFunc(req.Paths, func(p string) bool { return p == it.Top })
		}
		if len(req.Paths) == 0 {
			return process.FileTransferResult{Omitted: omitted}, true, nil
		}
	}
	// canForce=false: ein Prozess umgeht nie eine Sperre.
	_, plan, err := s.files.ExecTransfer(ctx, req, actor, false)
	if err != nil {
		if plan.NoSpace {
			return none, false, fmt.Errorf("nicht genug Platz am Ziel (%d Byte nötig, %d frei)", plan.TotalBytes, plan.DstFree)
		}
		return none, false, err
	}
	return none, false, nil
}

// matching liefert die Dateien der Quellordner, die zum Muster passen und alt genug sind — älteste zuerst.
func (s fileTransferSteps) matching(ctx context.Context, cfg process.FileTransferConfig) ([]string, error) {
	var patterns []string
	for _, p := range strings.Split(cfg.Pattern, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			if _, err := path.Match(p, ""); err != nil {
				return nil, fmt.Errorf("ungültiges Namensmuster %q", p)
			}
			patterns = append(patterns, p)
		}
	}
	type file struct {
		rel   string
		mtime int64
	}
	var hits []file
	newest := time.Now().Add(-time.Duration(cfg.MinAgeSeconds) * time.Second).UnixMilli()
	for _, dir := range cfg.Paths {
		entries, err := s.files.ListFolder(ctx, cfg.SrcRoot, dir)
		if err != nil {
			return nil, fmt.Errorf("Quellordner %q: %w", dir, err)
		}
		for _, e := range entries {
			name := strings.ToLower(e.Name)
			if strings.HasPrefix(name, ".") || e.MTime > newest {
				continue
			}
			if slices.ContainsFunc(patterns, func(p string) bool { ok, _ := path.Match(p, name); return ok }) {
				hits = append(hits, file{rel: path.Join(dir, e.Name), mtime: e.MTime})
			}
		}
	}
	slices.SortFunc(hits, func(a, b file) int { return int(a.mtime - b.mtime) })
	out := []string{}
	for _, h := range hits[:min(len(hits), maxPatternFiles)] {
		out = append(out, h.rel)
	}
	return out, nil
}

func (s fileTransferSteps) result(ctx context.Context, t filesmod.Transfer) (process.FileTransferResult, bool, error) {
	var none process.FileTransferResult
	switch t.Status {
	case filesmod.TrQueued, filesmod.TrRunning:
		return none, false, nil
	case filesmod.TrDone:
	default:
		return none, false, fmt.Errorf("Übertragung %s: %s", t.Status, t.Error)
	}
	res := process.FileTransferResult{TransferID: t.ID, Files: t.FilesDone, Skipped: t.FilesSkipped, Bytes: t.DoneBytes, Paths: []string{}}
	for _, it := range t.Items {
		if it.Status == "skipped" && strings.HasPrefix(it.Error, omittedPrefix) {
			res.Omitted = append(res.Omitted, it.Rel+": "+strings.TrimPrefix(it.Error, omittedPrefix))
		}
		if it.IsDir || it.Status != "done" || len(res.Paths) >= maxStepPaths {
			continue
		}
		res.Paths = append(res.Paths, it.DstRel)
	}
	if len(res.Paths) > 0 {
		if abs, err := s.files.AbsPath(ctx, t.DstRootID, res.Paths[0]); err == nil {
			res.FirstPath = abs
		}
	}
	return res, true, nil
}
