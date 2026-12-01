package files

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/jobwire"
)

// Aufräumen nach Playlist-Bedarf (Kapitel 112.9): in ausdrücklich genannten Orten (Medienverzeichnisse der Player) wandern
// **Kopien** in den Papierkorb, die keine Playlist mehr braucht. Gelöscht wird nur, was sich wieder bereitstellen lässt:
// ein Asset führt dieselbe Datei (Name und Größe) an anderer Stelle. Originale und Unbekanntes bleiben immer liegen.

// sourceCopy ist eine andere Fundstelle derselben Datei.
type sourceCopy struct {
	AssetID, URI string
	Size         int64
}

// cleanable ist die reine Entscheidung. days ≥ 1.
func cleanable(abs string, e jobwire.FileEntry, sources []sourceCopy, plans []planItem, now time.Time, days int) bool {
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	if e.IsDir || e.Link || strings.HasPrefix(e.Name, ".") || e.Size <= 0 || e.MTime <= 0 || e.MTime > cutoff {
		return false
	}
	assets := map[string]bool{}
	elsewhere := false
	for _, s := range sources {
		assets[s.AssetID] = true
		if filepath.Clean(s.URI) == filepath.Clean(abs) {
			return false // dies ist selbst eine Representation, keine Arbeitskopie
		}
		if path.Base(s.URI) == e.Name && s.Size == e.Size {
			elsewhere = true
		}
	}
	if !elsewhere {
		return false
	}
	for _, p := range plans {
		if !pathMatches(p.Path, abs) && !(p.AssetID != "" && assets[p.AssetID]) {
			continue
		}
		// Noch nicht gesendet, gerade auf Sendung, Cart, Zeit unbekannt oder erst kürzlich gesendet.
		if !p.Aired || p.OnAir || p.Cart || p.EndMs <= 0 || p.EndMs > cutoff {
			return false
		}
	}
	return true
}

// strictPlans liest alle Playlist-Stände; anders als bei der Anzeige ist ein Lesefehler hier ein Abbruchgrund.
func strictPlans(ctx context.Context, db *sql.DB) ([]planItem, error) {
	rows, err := db.QueryContext(ctx, `SELECT c.name, s.state, s.updated_at FROM playout_state s JOIN playout_channels c ON c.id = s.channel_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []planItem
	for rows.Next() {
		var name string
		var raw []byte
		var at time.Time
		if err := rows.Scan(&name, &raw, &at); err != nil {
			return nil, err
		}
		if !json.Valid(raw) {
			return nil, errBadPlan
		}
		out = append(out, extractPlans(name, raw, at.UnixMilli())...)
	}
	return out, rows.Err()
}

func sourcesByName(ctx context.Context, db *sql.DB, name string) ([]sourceCopy, error) {
	like := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(name)
	rows, err := db.QueryContext(ctx, `SELECT a.id, r.uri, COALESCE(r.size_bytes, 0) FROM representations r
		JOIN asset_versions v ON v.id = r.asset_version_id JOIN assets a ON a.id = v.asset_id
		WHERE a.status <> 'deleted' AND r.uri LIKE '%/' || $1`, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sourceCopy
	for rows.Next() {
		var s sourceCopy
		if err := rows.Scan(&s.AssetID, &s.URI, &s.Size); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// autoCleanMax begrenzt die Dateien je Lauf und Ort.
const autoCleanMax = 100

// AutoClean führt einen Lauf aus (aus, solange keine Orte oder keine Frist eingestellt sind).
func (m *Module) AutoClean(ctx context.Context, cfg Config) {
	if cfg.AutoCleanDays < 1 || len(cfg.AutoCleanRoots) == 0 {
		return
	}
	db := m.db()
	if db == nil {
		return
	}
	roots, err := ListRoots(ctx, db)
	if err != nil {
		slog.Warn("files: Aufräumen: Orte nicht lesbar", "error", err)
		return
	}
	wanted := map[string]bool{}
	for _, id := range cfg.AutoCleanRoots {
		wanted[id] = true
	}
	for _, root := range roots {
		// Ohne Papierkorb-Frist wäre das Löschen endgültig — dann nicht selbsttätig.
		if !wanted[root.ID] && !wanted[root.Name] || root.ReadOnly || cfg.TrashRetention(root) == 0 || ctx.Err() != nil {
			continue
		}
		plans, err := strictPlans(ctx, db)
		if err != nil {
			slog.Warn("files: Aufräumen abgebrochen: Playlisten nicht lesbar", "error", err)
			return
		}
		var doomed []string
		cursor := ""
		for len(doomed) < autoCleanMax {
			raw, err := m.rootOp(root, jobwire.FileOp{Op: jobwire.FileOpList, Cursor: cursor, Limit: 500})
			if err != nil {
				slog.Debug("files: Aufräumen: Ort nicht lesbar", "root", root.Name, "error", err)
				break
			}
			var lr jobwire.FileListResult
			if json.Unmarshal(raw, &lr) != nil {
				break
			}
			for _, e := range lr.Entries {
				if e.IsDir || len(doomed) >= autoCleanMax {
					continue
				}
				src, err := sourcesByName(ctx, db, e.Name)
				if err != nil {
					slog.Warn("files: Aufräumen abgebrochen", "error", err)
					return
				}
				if cleanable(root.Abs(e.Name), e, src, plans, time.Now(), cfg.AutoCleanDays) {
					doomed = append(doomed, e.Name)
				}
			}
			if lr.Next == "" {
				break
			}
			cursor = lr.Next
		}
		for _, rel := range doomed {
			// Ohne Bestätigen/Erzwingen: jede Sperre oder Warnung der Verwendungsprüfung hält die Datei fest.
			if _, err := m.ExecDelete(ctx, DeleteRequest{RootID: root.ID, Paths: []string{rel}, Reason: "Aufräumen nach Playlist-Bedarf"}, "system", false); err != nil {
				slog.Debug("files: Aufräumen: Datei behalten", "root", root.Name, "file", rel, "error", err)
			}
		}
	}
}
