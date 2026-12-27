package files

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/jobwire"
)

// schemaV5: Aufräumregeln, ihre Läufe und die zuletzt erfasste Ausspielung je Datei bzw. Asset.
const schemaV5 = `
CREATE TABLE IF NOT EXISTS cleanup_rules (
    id           TEXT PRIMARY KEY,
    data         JSONB NOT NULL,
    last_auto_at TIMESTAMPTZ,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS cleanup_runs (
    id        BIGSERIAL PRIMARY KEY,
    rule_id   TEXT NOT NULL,
    rule_name TEXT NOT NULL,
    actor     TEXT NOT NULL,
    at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted   INT NOT NULL,
    kept      INT NOT NULL,
    bytes     BIGINT NOT NULL,
    error     TEXT NOT NULL DEFAULT '',
    items     JSONB NOT NULL DEFAULT '[]'
);
CREATE TABLE IF NOT EXISTS media_usage (
    key            TEXT PRIMARY KEY,
    last_aired_ms  BIGINT NOT NULL
);
`

// usageSince: Schlüssel, der festhält, seit wann Ausspielungen erfasst werden.
const usageSince = "meta:since"

// RecordUsage übernimmt die letzte Ausspielung je Datei und Asset aus dem As-Run-Protokoll, bevor dieses gekürzt wird.
// Erfasst wird nur, was die Playout-Automation sendet.
func (m *Module) RecordUsage(ctx context.Context) {
	db := m.db()
	if db == nil {
		return
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO media_usage (key, last_aired_ms)
		SELECT k, (extract(epoch FROM max(t)) * 1000)::bigint FROM (
			SELECT 'path:' || source AS k, actual_start AS t FROM playout_asrun WHERE kind = 'primary' AND actual_start IS NOT NULL AND source <> ''
			UNION ALL
			SELECT 'asset:' || asset, actual_start FROM playout_asrun WHERE kind = 'primary' AND actual_start IS NOT NULL AND asset <> ''
			UNION ALL
			SELECT $1, COALESCE(min(recorded_at), now()) FROM playout_asrun
		) x WHERE t IS NOT NULL GROUP BY k
		ON CONFLICT (key) DO UPDATE SET last_aired_ms = CASE WHEN media_usage.key = $1
			THEN LEAST(media_usage.last_aired_ms, EXCLUDED.last_aired_ms) ELSE GREATEST(media_usage.last_aired_ms, EXCLUDED.last_aired_ms) END`, usageSince)
	if err != nil && !missingTable(err) {
		slog.Warn("files: letzte Ausspielung nicht gesichert", "error", err)
	}
}

type usageIndex struct {
	since  int64
	exact  map[string]int64    // Pfad bzw. asset:<id>
	byBase map[string][]string // Dateiname → relative Pfade (wie die Playliste sie nennt)
}

func loadUsage(ctx context.Context, db *sql.DB) (usageIndex, error) {
	u := usageIndex{exact: map[string]int64{}, byBase: map[string][]string{}}
	rows, err := db.QueryContext(ctx, `SELECT key, last_aired_ms FROM media_usage`)
	if err != nil {
		return u, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var v int64
		if err := rows.Scan(&k, &v); err != nil {
			return u, err
		}
		if k == usageSince {
			u.since = v
			continue
		}
		if p, ok := strings.CutPrefix(k, "path:"); ok {
			u.exact[p] = v
			if !filepath.IsAbs(p) {
				u.byBase[path.Base(p)] = append(u.byBase[path.Base(p)], p)
			}
			continue
		}
		u.exact[k] = v
	}
	return u, rows.Err()
}

func (u usageIndex) last(abs string, assets []string) int64 {
	v := u.exact[abs]
	for _, p := range u.byBase[filepath.Base(abs)] {
		if pathMatches(p, abs) {
			v = max(v, u.exact["path:"+p], u.exact[p])
		}
	}
	for _, a := range assets {
		v = max(v, u.exact["asset:"+a])
	}
	return v
}

type cleanRep struct {
	assetID, assetType, status, uri string
	size                            int64
}

func loadReps(ctx context.Context, db *sql.DB) (map[string][]cleanRep, error) {
	rows, err := db.QueryContext(ctx, `SELECT a.id, a.type, a.status, r.uri, COALESCE(r.size_bytes, 0) FROM representations r
		JOIN asset_versions v ON v.id = r.asset_version_id JOIN assets a ON a.id = v.asset_id WHERE a.status <> 'deleted'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]cleanRep{}
	for rows.Next() {
		var r cleanRep
		if err := rows.Scan(&r.assetID, &r.assetType, &r.status, &r.uri, &r.size); err != nil {
			return nil, err
		}
		out[path.Base(r.uri)] = append(out[path.Base(r.uri)], r)
	}
	return out, rows.Err()
}

// facts ergänzt Asset-Bezug und letzte Ausspielung.
func facts(f fileFacts, abs string, reps map[string][]cleanRep, usage usageIndex) fileFacts {
	var ids []string
	for _, r := range reps[f.Name] {
		own := filepath.Clean(r.uri) == filepath.Clean(abs)
		copyElsewhere := !own && r.size == f.Size
		if !own && !copyElsewhere {
			continue
		}
		ids = append(ids, r.assetID)
		if own {
			f.IsRep, f.AssetID, f.AssetType, f.AssetStatus = true, r.assetID, r.assetType, r.status
		} else {
			f.HasCopy = true
			if !f.IsRep {
				f.AssetID, f.AssetType, f.AssetStatus = r.assetID, r.assetType, r.status
			}
		}
	}
	f.LastPlayed = usage.last(abs, ids)
	return f
}

// Candidate ist eine Zeile der Vorschau.
type Candidate struct {
	RootID      string `json:"rootId"`
	RootName    string `json:"rootName"`
	Host        string `json:"host"`
	Rel         string `json:"rel"`
	Size        int64  `json:"size"`
	Type        string `json:"type"`
	Since       int64  `json:"sinceMs,omitempty"`
	MTime       int64  `json:"mtimeMs"`
	LastPlayed  int64  `json:"lastPlayedMs,omitempty"`
	AssetID     string `json:"assetId,omitempty"`
	AssetStatus string `json:"assetStatus,omitempty"`
	// Status: ok (wird gelöscht) | protected (bleibt: Grund in Why) | deleted | error
	Status string `json:"status"`
	Why    string `json:"why,omitempty"`
}

// Preview ist das Ergebnis einer Prüfung bzw. eines Laufs.
type Preview struct {
	Items        []Candidate `json:"items"`
	Scanned      int         `json:"scanned"`
	Matched      int         `json:"matched"` // vor den Grenzen je Lauf
	DeleteCount  int         `json:"deleteCount"`
	DeleteBytes  int64       `json:"deleteBytes"`
	Protected    int         `json:"protected"`
	Truncated    bool        `json:"truncated,omitempty"` // Suche abgebrochen (zu viele Dateien)
	Notes        []string    `json:"notes,omitempty"`
	UsageSinceMs int64       `json:"usageSinceMs,omitempty"`
}

const (
	maxScan        = 200000
	maxFolderDepth = 24
)

// ruleRoots: die Orte, auf die die Regel wirkt.
func ruleRoots(roots []Root, s RuleSpec) []Root {
	var out []Root
	for _, r := range roots {
		if r.ReadOnly || len(s.Roots) > 0 && !slices.Contains(s.Roots, r.ID) {
			continue
		}
		// Proxys verwaltet die Eingangskontrolle: nur, wenn ausdrücklich gewählt.
		if r.Role == RoleProxy && !slices.Contains(s.Roots, r.ID) {
			continue
		}
		if len(s.Hosts) > 0 && !slices.Contains(s.Hosts, r.HostID) && !(r.Shared && slices.ContainsFunc(r.Hosts, func(h string) bool { return slices.Contains(s.Hosts, h) })) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (m *Module) walk(ctx context.Context, root Root, s RuleSpec, budget *int, visit func(rel string, e jobwire.FileEntry)) (truncated bool, err error) {
	type dir struct {
		rel   string
		depth int
	}
	queue := []dir{{s.Folder, 0}}
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		cursor := ""
		for {
			if ctx.Err() != nil {
				return true, ctx.Err()
			}
			raw, err := m.rootOp(root, jobwire.FileOp{Op: jobwire.FileOpList, Rel: d.rel, Cursor: cursor, Limit: 2000})
			if err != nil {
				if d.depth == 0 {
					return false, err
				}
				truncated = true // ein Unterordner ist nicht lesbar
				break
			}
			var lr jobwire.FileListResult
			if err := json.Unmarshal(raw, &lr); err != nil {
				return truncated, err
			}
			for _, e := range lr.Entries {
				if strings.HasPrefix(e.Name, ".") || e.Link {
					continue
				}
				rel := path.Join(d.rel, e.Name)
				if e.IsDir {
					if s.Recursive && d.depth < maxFolderDepth {
						queue = append(queue, dir{rel, d.depth + 1})
					}
					continue
				}
				if *budget <= 0 {
					return true, nil
				}
				*budget--
				visit(rel, e)
			}
			if lr.Next == "" {
				break
			}
			cursor = lr.Next
		}
	}
	return truncated, nil
}

// Evaluate ermittelt, was die Kriterien treffen würden, samt Verwendungsprüfung. Löscht nichts.
func (m *Module) Evaluate(ctx context.Context, s RuleSpec) (Preview, error) {
	s.normalize()
	p := Preview{Items: []Candidate{}}
	if err := s.Validate(); err != nil {
		return p, err
	}
	db := m.db()
	all, err := ListRoots(ctx, db)
	if err != nil {
		return p, err
	}
	roots := ruleRoots(all, s)
	if len(roots) == 0 {
		p.Notes = append(p.Notes, "Kein beschreibbarer Ort passt zur Auswahl.")
		return p, nil
	}
	m.RecordUsage(ctx)
	usage, err := loadUsage(ctx, db)
	if err != nil {
		return p, fmt.Errorf("Ausspielungen nicht lesbar: %w", err)
	}
	p.UsageSinceMs = usage.since
	reps, err := loadReps(ctx, db)
	if err != nil {
		return p, fmt.Errorf("Assets nicht lesbar: %w", err)
	}
	// Ohne lesbare Playlisten keine Löschung: die Sperren wären sonst unvollständig.
	if _, err := strictPlans(ctx, db); err != nil && !missingTable(err) {
		return p, fmt.Errorf("Playlisten nicht lesbar: %w", err)
	}
	limit := s.MaxFiles
	if limit == 0 {
		limit = defaultRunFiles
	}
	budget := maxScan
	now := time.Now()
	var bytesLeft int64 = 1<<62 - 1
	if s.MaxGB > 0 {
		bytesLeft = int64(s.MaxGB * (1 << 30))
	}
	for _, root := range roots {
		var need int64
		if s.FreeBelowPct > 0 || s.FreeBelowGB > 0 {
			df, err := m.rootDF(root)
			if err != nil || df.Total <= 0 {
				p.Notes = append(p.Notes, fmt.Sprintf("%s: freier Platz nicht feststellbar, übersprungen.", root.Name))
				continue
			}
			want := max(int64(s.FreeBelowGB*(1<<30)), int64(float64(df.Total)*s.FreeBelowPct/100))
			if df.Free >= want {
				p.Notes = append(p.Notes, fmt.Sprintf("%s: genug frei (%s), nichts zu tun.", root.Name, humanBytes(df.Free)))
				continue
			}
			need = want - df.Free
		}
		var base, cands []fileFacts
		trunc, err := m.walk(ctx, root, s, &budget, func(rel string, e jobwire.FileEntry) {
			p.Scanned++
			f := fileFacts{RootID: root.ID, Rel: rel, Name: e.Name, Size: e.Size, MTime: e.MTime, Since: e.Since}
			if !s.selects(f) {
				return
			}
			f = facts(f, root.Abs(rel), reps, usage)
			base = append(base, f)
			if s.matches(f, now) {
				cands = append(cands, f)
			}
		})
		if err != nil {
			p.Notes = append(p.Notes, fmt.Sprintf("%s: nicht lesbar (%v).", root.Name, err))
			continue
		}
		if trunc {
			p.Truncated = true
			if s.KeepNewest > 0 {
				p.Notes = append(p.Notes, fmt.Sprintf("%s: nicht vollständig gelesen — „neueste behalten“ wäre unsicher, übersprungen.", root.Name))
				continue
			}
		}
		cands = keepNewest(base, cands, s.KeepNewest)
		orderFiles(cands, s.Order)
		p.Matched += len(cands)
		var freed int64
		for i := 0; i < len(cands) && p.DeleteCount < limit; {
			// In Stapeln prüfen: geschützte Dateien zählen nicht gegen die Grenzen.
			batch := cands[i:min(i+200, len(cands))]
			i += len(batch)
			rels := make([]string, len(batch))
			for k, f := range batch {
				rels[k] = f.Rel
			}
			plan, err := m.PlanDelete(ctx, DeleteRequest{RootID: root.ID, Paths: rels})
			if err != nil {
				return p, err
			}
			state := map[string]DeleteItem{}
			for _, it := range plan.Items {
				state[it.Rel] = it
			}
			for _, f := range batch {
				c := Candidate{RootID: root.ID, RootName: root.Name, Host: root.HostID, Rel: f.Rel, Size: f.Size, Type: typeOf(f.Name),
					Since: f.Since, MTime: f.MTime, LastPlayed: f.LastPlayed, AssetID: f.AssetID, AssetStatus: f.AssetStatus, Status: "ok"}
				if it, ok := state[f.Rel]; !ok || it.Status != "ok" {
					c.Status, c.Why = "protected", it.Error
					p.Protected++
					if len(p.Items) < maxRunFiles {
						p.Items = append(p.Items, c)
					}
					continue
				}
				if p.DeleteCount >= limit || need > 0 && freed >= need {
					continue
				}
				if f.Size > bytesLeft {
					continue
				}
				bytesLeft -= f.Size
				freed += f.Size
				p.DeleteCount++
				p.DeleteBytes += f.Size
				p.Items = append(p.Items, c)
			}
			if need > 0 && freed >= need {
				break
			}
		}
		if need > 0 && !s.Permanent && freed > 0 {
			p.Notes = append(p.Notes, fmt.Sprintf("%s: der Platz wird erst frei, wenn der Papierkorb geleert wird.", root.Name))
		}
	}
	return p, nil
}

// FileRef benennt eine Datei der Vorschau.
type FileRef struct {
	RootID string `json:"rootId"`
	Rel    string `json:"rel"`
}

// Execute prüft die Regel erneut und löscht, was sie jetzt trifft. only (nicht nil) begrenzt auf die in der Vorschau
// gesehenen und gewählten Dateien.
func (m *Module) Execute(ctx context.Context, r Rule, only []FileRef, actor string) (Preview, error) {
	m.cleanMu.Lock()
	defer m.cleanMu.Unlock()
	p, err := m.Evaluate(ctx, r.Spec)
	if err != nil {
		m.recordRun(ctx, r, actor, p, 0, 0, err)
		return p, err
	}
	var chosen map[FileRef]bool
	if only != nil {
		chosen = map[FileRef]bool{}
		for _, f := range only {
			chosen[f] = true
		}
	}
	db := m.db()
	roots, err := ListRoots(ctx, db)
	if err != nil {
		return p, err
	}
	cfg := m.Config()
	permanent := map[string]bool{}
	for _, root := range roots {
		permanent[root.ID] = r.Spec.Permanent
		// Ohne Papierkorb-Frist wäre jedes Löschen endgültig — das muss die Regel ausdrücklich verlangen.
		if cfg.TrashRetention(root) == 0 && !r.Spec.Permanent {
			for i := range p.Items {
				if p.Items[i].RootID == root.ID && p.Items[i].Status == "ok" {
					p.Items[i].Status, p.Items[i].Why = "protected", "Ort ohne Papierkorb: nur mit „endgültig löschen“"
				}
			}
		}
	}
	deleted, kept := 0, 0
	var bytes int64
	var errs []error
	for i := range p.Items {
		c := &p.Items[i]
		if c.Status != "ok" || chosen != nil && !chosen[FileRef{c.RootID, c.Rel}] {
			if c.Status == "ok" {
				c.Status, c.Why = "protected", "nicht ausgewählt"
			}
			kept++
			continue
		}
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		// Ohne Bestätigen/Erzwingen: jede Sperre oder Warnung der Verwendungsprüfung hält die Datei fest.
		plan, err := m.ExecDelete(ctx, DeleteRequest{RootID: c.RootID, Paths: []string{c.Rel}, Reason: "Aufräumregel " + r.Name}, actor, false)
		if err != nil {
			c.Status, c.Why = "protected", err.Error()
			kept++
			continue
		}
		if len(plan.Items) != 1 || plan.Items[0].Status != "deleted" {
			c.Status = "error"
			if len(plan.Items) > 0 {
				c.Why = plan.Items[0].Error
			}
			errs = append(errs, fmt.Errorf("%s: %s", c.Rel, c.Why))
			continue
		}
		c.Status = "deleted"
		deleted++
		bytes += c.Size
		if permanent[c.RootID] && cfg.TrashRetention(plan.Items[0].root) > 0 {
			if _, err := m.purgeOp(plan.Items[0].root, jobwire.FileOp{IDs: []string{plan.Items[0].TrashID}}); err != nil {
				errs = append(errs, fmt.Errorf("%s bleibt im Papierkorb: %w", c.Rel, err))
			}
		}
	}
	p.DeleteCount, p.DeleteBytes = deleted, bytes
	err = errors.Join(errs...)
	m.recordRun(ctx, r, actor, p, deleted, kept, err)
	return p, err
}

func (m *Module) recordRun(ctx context.Context, r Rule, actor string, p Preview, deleted, kept int, runErr error) {
	items := []Candidate{}
	for _, c := range p.Items {
		if (c.Status == "deleted" || c.Status == "error") && len(items) < 500 {
			items = append(items, c)
		}
	}
	raw, _ := json.Marshal(items)
	msg := ""
	if runErr != nil {
		msg = runErr.Error()
		if len(msg) > 2000 {
			msg = msg[:2000]
		}
	}
	var bytes int64
	for _, c := range items {
		if c.Status == "deleted" {
			bytes += c.Size
		}
	}
	if _, err := m.db().ExecContext(ctx, `INSERT INTO cleanup_runs (rule_id, rule_name, actor, deleted, kept, bytes, error, items) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		r.ID, r.Name, actor, deleted, kept, max(bytes, p.DeleteBytes), strings.ToValidUTF8(msg, ""), raw); err != nil {
		slog.Warn("files: Aufräumlauf nicht protokolliert", "error", err)
	}
	if _, err := m.db().ExecContext(ctx, `DELETE FROM cleanup_runs WHERE at < now() - interval '90 days'`); err != nil {
		slog.Debug("files: alte Aufräumläufe", "error", err)
	}
	m.audit(actor, "cleanup-rule", r.ID, "file.cleanup.run", map[string]any{"name": r.Name, "deleted": deleted, "kept": kept, "error": msg})
}

// ---- Regeln speichern und nach Zeitplan ausführen ------------------------------------------------------------------

func listRules(ctx context.Context, db *sql.DB) ([]Rule, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, data, last_auto_at FROM cleanup_rules ORDER BY lower(data->>'name')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		var id string
		var raw []byte
		var last sql.NullTime
		if err := rows.Scan(&id, &raw, &last); err != nil {
			return nil, err
		}
		var r Rule
		if err := json.Unmarshal(raw, &r); err != nil {
			slog.Warn("files: Aufräumregel unlesbar", "id", id, "error", err)
			continue
		}
		r.ID = id
		if last.Valid {
			r.LastAuto = &last.Time
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (m *Module) runDueRules(ctx context.Context, now time.Time) {
	db := m.db()
	rules, err := listRules(ctx, db)
	if err != nil {
		slog.Warn("files: Aufräumregeln nicht lesbar", "error", err)
		return
	}
	for _, r := range rules {
		if !r.due(now) {
			continue
		}
		// Erst vormerken: ein abgebrochener Lauf darf nicht in jeder Runde neu beginnen.
		if _, err := db.ExecContext(ctx, `UPDATE cleanup_rules SET last_auto_at = $2 WHERE id = $1`, r.ID, now); err != nil {
			slog.Warn("files: Aufräumregel nicht vorgemerkt", "error", err)
			continue
		}
		p, err := m.Execute(ctx, r, nil, "system")
		if err != nil {
			slog.Warn("files: Aufräumregel mit Fehlern", "rule", r.Name, "error", err)
			m.alert("file-cleanup", "warning", r.ID, r.Name, "Aufräumregel „"+r.Name+"“: "+err.Error())
		} else if p.DeleteCount > 0 {
			slog.Info("files: Aufräumregel ausgeführt", "rule", r.Name, "deleted", p.DeleteCount, "bytes", p.DeleteBytes)
		}
	}
}
