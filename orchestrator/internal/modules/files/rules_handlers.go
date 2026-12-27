package files

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

var errNothingChosen = errors.New("keine Datei ausgewählt")

func (m *Module) hRules(w http.ResponseWriter, r *http.Request) {
	rules, err := listRules(r.Context(), m.db())
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, rules)
}

func (m *Module) hSaveRule(w http.ResponseWriter, r *http.Request) {
	var rule Rule
	if !readBody(w, r, &rule) {
		return
	}
	rule.Spec.normalize()
	rule.LastAuto = nil
	if err := rule.Validate(); err != nil {
		writeErr(w, 400, err)
		return
	}
	id, code := r.PathValue("id"), 200
	if id == "" {
		id, code = newID(), 201
	}
	rule.ID = id
	raw, _ := json.Marshal(rule)
	query := `UPDATE cleanup_rules SET data = $2, updated_at = now() WHERE id = $1`
	if code == 201 {
		query = `INSERT INTO cleanup_rules (id, data) VALUES ($1, $2)`
	}
	res, err := m.db().ExecContext(r.Context(), query, id, raw)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, 404, ErrNotFound)
		return
	}
	m.audit(actorOf(r), "cleanup-rule", id, "file.cleanup.rule.save", map[string]any{"rule": rule})
	writeJSON(w, code, rule)
}

func (m *Module) hDeleteRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := m.db().ExecContext(r.Context(), `DELETE FROM cleanup_rules WHERE id = $1`, id); err != nil {
		writeErr(w, 500, err)
		return
	}
	m.audit(actorOf(r), "cleanup-rule", id, "file.cleanup.rule.remove", nil)
	w.WriteHeader(http.StatusNoContent)
}

// hPreview prüft Kriterien aus dem Editor (auch ungespeichert). Löscht nichts.
func (m *Module) hPreview(w http.ResponseWriter, r *http.Request) {
	var spec RuleSpec
	if !readBody(w, r, &spec) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	p, err := m.Evaluate(ctx, spec)
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, p)
}

// hRunRule führt eine gespeicherte Regel für die in der Vorschau gewählten Dateien aus.
func (m *Module) hRunRule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Items []FileRef `json:"items"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if len(body.Items) == 0 {
		writeErr(w, 400, errNothingChosen)
		return
	}
	rules, err := listRules(r.Context(), m.db())
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	for _, rule := range rules {
		if rule.ID != r.PathValue("id") {
			continue
		}
		// Der Lauf wird zu Ende geführt, auch wenn der Browser die Verbindung schließt.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Minute)
		defer cancel()
		p, err := m.Execute(ctx, rule, body.Items, actorOf(r))
		if err != nil && len(p.Items) == 0 {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, p)
		return
	}
	writeErr(w, 404, ErrNotFound)
}

type cleanupRun struct {
	ID       int64           `json:"id"`
	RuleID   string          `json:"ruleId"`
	RuleName string          `json:"ruleName"`
	Actor    string          `json:"actor"`
	At       time.Time       `json:"at"`
	Deleted  int             `json:"deleted"`
	Kept     int             `json:"kept"`
	Bytes    int64           `json:"bytes"`
	Error    string          `json:"error,omitempty"`
	Items    json.RawMessage `json:"items"`
}

func (m *Module) hRuns(w http.ResponseWriter, r *http.Request) {
	rows, err := m.db().QueryContext(r.Context(), `SELECT id, rule_id, rule_name, actor, at, deleted, kept, bytes, error, items FROM cleanup_runs ORDER BY id DESC LIMIT 50`)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	defer rows.Close()
	out := []cleanupRun{}
	for rows.Next() {
		var x cleanupRun
		var items []byte
		if err := rows.Scan(&x.ID, &x.RuleID, &x.RuleName, &x.Actor, &x.At, &x.Deleted, &x.Kept, &x.Bytes, &x.Error, &items); err != nil {
			writeErr(w, 500, err)
			return
		}
		x.Items = items
		out = append(out, x)
	}
	writeJSON(w, 200, out)
}

// hMeta liefert die Auswahllisten des Regel-Editors.
func (m *Module) hMeta(w http.ResponseWriter, r *http.Request) {
	db := m.db()
	roots, err := ListRoots(r.Context(), db)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	distinct := func(col string) []string {
		out := []string{}
		rows, err := db.QueryContext(r.Context(), `SELECT DISTINCT `+col+` FROM assets WHERE status <> 'deleted' ORDER BY 1`)
		if err != nil {
			return out
		}
		defer rows.Close()
		for rows.Next() {
			var v string
			if rows.Scan(&v) == nil {
				out = append(out, v)
			}
		}
		return out
	}
	m.RecordUsage(r.Context())
	usage, _ := loadUsage(r.Context(), db)
	writeJSON(w, 200, map[string]any{"roots": roots, "fileTypes": fileTypes, "assetTypes": distinct("type"), "assetStatuses": distinct("status"), "usageSinceMs": usage.since, "trashDays": m.Config().TrashDays})
}
