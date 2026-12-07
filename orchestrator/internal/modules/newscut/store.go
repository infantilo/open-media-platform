package newscut

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/tracing"
)

var (
	ErrNotFound = errors.New("nicht gefunden")
	ErrConflict = errors.New("zwischenzeitlich geändert")
)

const schemaV1 = `
CREATE TABLE IF NOT EXISTS newscut_projects (
    id         TEXT PRIMARY KEY,
    title      TEXT NOT NULL,
    rate_num   BIGINT NOT NULL,
    rate_den   BIGINT NOT NULL,
    width      INT NOT NULL,
    height     INT NOT NULL,
    doc        JSONB NOT NULL DEFAULT '{"clips":[]}',
    revision   BIGINT NOT NULL DEFAULT 1,
    created_by TEXT NOT NULL DEFAULT '',
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS newscut_renders (
    id          TEXT PRIMARY KEY,
    project_id  TEXT NOT NULL REFERENCES newscut_projects(id) ON DELETE CASCADE,
    revision    BIGINT NOT NULL,
    profile     TEXT NOT NULL,
    state       TEXT NOT NULL,
    error       TEXT NOT NULL DEFAULT '',
    path        TEXT NOT NULL DEFAULT '',
    asset_id    TEXT NOT NULL DEFAULT '',
    doc         JSONB NOT NULL,
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS newscut_renders_project_idx ON newscut_renders (project_id, created_at DESC);
`

// Migrations: Tabellen des Moduls. Nie nachträglich ändern — neue Version anhängen.
func (*Module) Migrations() []module.Migration {
	return []module.Migration{{Version: 1, Name: "newscut", SQL: schemaV1},
		{Version: 2, Name: "newscut-render-progress", SQL: `ALTER TABLE newscut_renders ADD COLUMN IF NOT EXISTS progress INT NOT NULL DEFAULT 0;`}}
}

// Project ist ein Schnittprojekt.
type Project struct {
	ID        string      `json:"id"`
	Title     string      `json:"title"`
	Rate      review.Rate `json:"rate"`
	Width     int         `json:"width"`
	Height    int         `json:"height"`
	Doc       Doc         `json:"doc"`
	Revision  int64       `json:"revision"`
	CreatedBy string      `json:"createdBy"`
	UpdatedBy string      `json:"updatedBy"`
	UpdatedAt time.Time   `json:"updatedAt"`
}

// Render ist ein Ausgabeauftrag (auch die Vorschau).
type Render struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Revision  int64     `json:"revision"`
	Profile   string    `json:"profile"`
	State     string    `json:"state"`    // queued | running | done | failed
	Progress  int       `json:"progress"` // 0–100 während „running“ (aus ffmpeg -progress)
	Error     string    `json:"error,omitempty"`
	Path      string    `json:"-"`
	AssetID   string    `json:"assetId,omitempty"`
	Doc       Doc       `json:"-"`
	CreatedBy string    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

type store struct{ db *sql.DB }

const projectCols = `id, title, rate_num, rate_den, width, height, doc, revision, created_by, updated_by, updated_at`

type scanner interface{ Scan(...any) error }

func scanProject(s scanner) (Project, error) {
	var p Project
	var doc []byte
	err := s.Scan(&p.ID, &p.Title, &p.Rate.Num, &p.Rate.Den, &p.Width, &p.Height, &doc, &p.Revision, &p.CreatedBy, &p.UpdatedBy, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(doc, &p.Doc)
	if p.Doc.Clips == nil {
		p.Doc.Clips = []Clip{}
	}
	return p, err
}

func (s *store) list(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+projectCols+` FROM newscut_projects ORDER BY updated_at DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *store) get(ctx context.Context, id string) (Project, error) {
	return scanProject(s.db.QueryRowContext(ctx, `SELECT `+projectCols+` FROM newscut_projects WHERE id=$1`, id))
}

func (s *store) create(ctx context.Context, p Project, actor string) (Project, error) {
	return scanProject(s.db.QueryRowContext(ctx, `INSERT INTO newscut_projects (id, title, rate_num, rate_den, width, height, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$7) RETURNING `+projectCols, tracing.NewID(), p.Title, p.Rate.Num, p.Rate.Den, p.Width, p.Height, actor))
}

// save schreibt Titel und Inhalt, wenn die Revision noch stimmt.
func (s *store) save(ctx context.Context, id, title string, doc Doc, revision int64, actor string) (Project, error) {
	b, err := json.Marshal(doc)
	if err != nil {
		return Project{}, err
	}
	p, err := scanProject(s.db.QueryRowContext(ctx, `UPDATE newscut_projects SET title=$2, doc=$3, revision=revision+1, updated_by=$4, updated_at=now()
		WHERE id=$1 AND revision=$5 RETURNING `+projectCols, id, title, b, actor, revision))
	if errors.Is(err, ErrNotFound) {
		if cur, e := s.get(ctx, id); e == nil {
			return cur, ErrConflict
		}
	}
	return p, err
}

func (s *store) delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM newscut_projects WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const renderCols = `id, project_id, revision, profile, state, progress, error, path, asset_id, doc, created_by, created_at`

func scanRender(s scanner) (Render, error) {
	var r Render
	var doc []byte
	err := s.Scan(&r.ID, &r.ProjectID, &r.Revision, &r.Profile, &r.State, &r.Progress, &r.Error, &r.Path, &r.AssetID, &doc, &r.CreatedBy, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(doc, &r.Doc)
}

// addRender legt einen Auftrag für den gespeicherten Stand an.
func (s *store) addRender(ctx context.Context, p Project, profile, actor string) (Render, error) {
	b, err := json.Marshal(p.Doc)
	if err != nil {
		return Render{}, err
	}
	return scanRender(s.db.QueryRowContext(ctx, `INSERT INTO newscut_renders (id, project_id, revision, profile, state, doc, created_by)
		VALUES ($1,$2,$3,$4,'queued',$5,$6) RETURNING `+renderCols, tracing.NewID(), p.ID, p.Revision, profile, b, actor))
}

func (s *store) getRender(ctx context.Context, id string) (Render, error) {
	return scanRender(s.db.QueryRowContext(ctx, `SELECT `+renderCols+` FROM newscut_renders WHERE id=$1`, id))
}

func (s *store) renders(ctx context.Context, projectID string) ([]Render, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+renderCols+` FROM newscut_renders WHERE project_id=$1 ORDER BY created_at DESC LIMIT 20`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Render{}
	for rows.Next() {
		r, err := scanRender(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *store) nextRender(ctx context.Context) (Render, error) {
	return scanRender(s.db.QueryRowContext(ctx, `UPDATE newscut_renders SET state='running', progress=0 WHERE id =
		(SELECT id FROM newscut_renders WHERE state='queued' ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING `+renderCols))
}

// renderProgress vermerkt den Fortschritt eines laufenden Auftrags (Prozent).
func (s *store) renderProgress(ctx context.Context, id string, pct int) {
	_, _ = s.db.ExecContext(ctx, `UPDATE newscut_renders SET progress=$2 WHERE id=$1 AND state='running'`, id, pct)
}

func (s *store) finishRender(ctx context.Context, id, state, path, assetID, errText string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE newscut_renders SET state=$2, path=$3, asset_id=$4, error=$5, finished_at=now() WHERE id=$1`, id, state, path, assetID, errText)
	return err
}

// requeue: Aufträge, die ein beendeter Prozess liegen ließ.
func (s *store) requeue(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE newscut_renders SET state='queued' WHERE state='running'`)
	return err
}
