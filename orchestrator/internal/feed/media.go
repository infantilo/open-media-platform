package feed

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"unicode/utf8"
)

// Media sind Vorgaben zu einer Medienkennung; Angaben am Event gehen vor. Timecode-Marken gelten in der Bildrate des
// Abschnitts, in dem das Medium läuft.
type Media struct {
	Title      string          `json:"title,omitempty"`
	AssetID    string          `json:"assetId,omitempty"`
	DurationMs int64           `json:"durationMs,omitempty"`
	Marks      *Marks          `json:"marks,omitempty"`
	Audio      string          `json:"audio,omitempty"`
	Aspect     string          `json:"aspect,omitempty"`
	Metadata   json.RawMessage `json:"metadata,omitempty"`
}

// Check prüft die Angaben.
func (m Media) Check() []Problem {
	var out []Problem
	add := func(path, code, message string, allowed ...string) {
		out = append(out, Problem{Path: path, Code: code, Message: message, Allowed: allowed})
	}
	if utf8.RuneCountInString(m.Title) > 200 {
		add("title", "range", "at most 200 characters")
	}
	if m.DurationMs < 0 || m.DurationMs > MaxDurationMs {
		add("durationMs", "range", "0 to 24 h")
	}
	if m.Marks != nil {
		// 60 Bilder als weiteste Grenze; die genaue Prüfung geschieht mit der Bildrate des Abschnitts.
		som, eom, ok := m.Marks.MarksMs(Fps{60, 1})
		switch {
		case !ok:
			add("marks", "format", "reference \"timecode\" with som/eom as HH:MM:SS:FF, or \"file\" with somMs/eomMs")
		case som < 0 || eom < 0 || som > MaxDurationMs || eom > MaxDurationMs || (eom != 0 && eom <= som):
			add("marks", "range", "eom must be after som, both within 24 h")
		}
	}
	if m.AssetID != "" && !assetRule.MatchString(m.AssetID) {
		add("assetId", "format", "1 to 100 characters: A-Z, a-z, 0-9, . _ : -")
	}
	if m.Audio != "" && !slices.Contains(Audio, m.Audio) {
		add("audio", "not-allowed", "unknown audio layout", Audio...)
	}
	if m.Aspect != "" && !slices.Contains(Aspect, m.Aspect) {
		add("aspect", "not-allowed", "unknown aspect mode", Aspect...)
	}
	if len(m.Metadata) > maxMetadata {
		add("metadata", "range", "at most 4 KiB")
	}
	return out
}

// WithDefaults ergänzt Clip-Events um die Vorgaben ihres Mediums; das Original bleibt unverändert.
func (d Document) WithDefaults(media map[string]Media) Document {
	d.Events = slices.Clone(d.Events)
	for i := range d.Events {
		e := &d.Events[i]
		m, ok := media[e.MediaID]
		if !ok || e.Type != "clip" {
			continue
		}
		if e.AssetID == "" {
			e.AssetID = m.AssetID
		}
		if e.Title == "" {
			e.Title = m.Title
		}
		if e.Marks == nil {
			e.Marks = m.Marks
		}
		// Die Dauer des Mediums nur, wenn weder Event noch Marken eine ergeben.
		if e.DurationMs == 0 {
			if e.Marks == nil {
				e.DurationMs = m.DurationMs
			} else if _, eom, _ := e.Marks.MarksMs(d.fps()); eom == 0 {
				e.DurationMs = m.DurationMs
			}
		}
		if e.Audio == "" {
			e.Audio = m.Audio
		}
		if e.Aspect == "" {
			e.Aspect = m.Aspect
		}
	}
	return d
}

func mediaMap(ctx context.Context, q queryer) (map[string]Media, error) {
	rows, err := q.QueryContext(ctx, `SELECT media_id, data FROM external_media`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Media{}
	for rows.Next() {
		var id string
		var raw []byte
		var m Media
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		out[id] = m
	}
	return out, rows.Err()
}

// Media: alle Vorgaben.
func (s *Store) Media(ctx context.Context) (map[string]Media, error) { return mediaMap(ctx, s.db) }

// OneMedia: Vorgaben einer Kennung.
func (s *Store) OneMedia(ctx context.Context, id string) (Media, error) {
	var raw []byte
	var m Media
	err := s.db.QueryRowContext(ctx, `SELECT data FROM external_media WHERE media_id=$1`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(raw, &m)
}

// PutMedia speichert Vorgaben und zählt die Kanäle weiter, in deren Listen das Medium vorkommt (sie werden neu zugestellt).
func (s *Store) PutMedia(ctx context.Context, id string, m Media, by string) (channels []string, unchanged bool, err error) {
	if !mediaRule.MatchString(id) {
		return nil, false, Invalid{{Path: "mediaId", Code: "format", Message: "a name of 1 to 200 characters, not a path"}}
	}
	if p := m.Check(); len(p) > 0 {
		return nil, false, Invalid(p)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback() //nolint:errcheck
	res, err := tx.ExecContext(ctx, `INSERT INTO external_media (media_id, data, updated_by, updated_at) VALUES ($1,$2,$3,$4)
		ON CONFLICT (media_id) DO UPDATE SET data=$2, updated_by=$3, updated_at=$4 WHERE external_media.data IS DISTINCT FROM $2::jsonb`, id, raw, by, s.now().UTC())
	if err != nil {
		return nil, false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return []string{}, true, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT channel_id FROM feed_parts p WHERE EXISTS
		(SELECT 1 FROM jsonb_array_elements(p.document->'events') e WHERE e->>'mediaId'=$1) ORDER BY channel_id`, id)
	if err != nil {
		return nil, false, err
	}
	channels = []string{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return nil, false, err
		}
		channels = append(channels, c)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	for _, c := range channels {
		if err := lock(ctx, tx, c); err != nil {
			return nil, false, err
		}
		if _, err := bump(ctx, tx, c); err != nil {
			return nil, false, err
		}
	}
	return channels, false, tx.Commit()
}
