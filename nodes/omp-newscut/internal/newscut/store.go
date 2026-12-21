package newscut

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotFound = errors.New("nicht gefunden")
	ErrConflict = errors.New("zwischenzeitlich geändert")
)

// newID: 128 Bit zufällig, hexadezimal.
func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Project ist ein Schnittprojekt.
type Project struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Rate      Rate      `json:"rate"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	Doc       Doc       `json:"doc"`
	Revision  int64     `json:"revision"`
	CreatedBy string    `json:"createdBy"`
	UpdatedBy string    `json:"updatedBy"`
	UpdatedAt time.Time `json:"updatedAt"`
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

	// Nur im Dienst (nie zum Browser): die beim Anfordern aufgelösten Quellen (Pfade, Bildrate …), die Ergebniskarte der Person und das
	// Ausgabeverzeichnis der Plattform. Ein Render läuft Minuten nach der Anfrage; die Vollmacht der Person gilt dann nicht mehr.
	Sources   map[string]Source `json:"-"`
	Ticket    string            `json:"-"`
	ResultDir string            `json:"-"`
	Title     string            `json:"-"` // Titel des Projekts zur Zeit der Anfrage (Titel des Assets)
}

// renderRec ist die Form auf der Platte (alle Felder).
type renderRec struct {
	Render
	PathD      string            `json:"path"`
	DocD       Doc               `json:"doc"`
	SourcesD   map[string]stored `json:"sources"`
	TicketD    string            `json:"ticket"`
	ResultDirD string            `json:"resultDir"`
	TitleD     string            `json:"title"`
	FinishedAt *time.Time        `json:"finishedAt,omitempty"`
}

func (r renderRec) render() Render {
	out := r.Render
	out.Path, out.Doc, out.Sources, out.Ticket, out.ResultDir, out.Title = r.PathD, r.DocD, loadSources(r.SourcesD), r.TicketD, r.ResultDirD, r.TitleD
	return out
}

func recOf(r Render) renderRec {
	return renderRec{Render: r, PathD: r.Path, DocD: r.Doc, SourcesD: storeSources(r.Sources), TicketD: r.Ticket, ResultDirD: r.ResultDir, TitleD: r.Title}
}

// store hält Projekte und Aufträge als Dateien (`projects/<id>.json`, `renders/<id>.json`, atomar geschrieben). Der Dienst ist der einzige
// Schreiber; eine Datenbank der Plattform braucht er nicht.
type store struct {
	dir      string
	mu       sync.Mutex
	progress map[string]int // Fortschritt laufender Aufträge nur im Speicher (jede Sekunde ein Schreiben wäre Verschwendung)
}

func newStore(dir string) *store {
	return &store{dir: dir, progress: map[string]int{}}
}

func (s *store) path(kind, id string) string { return filepath.Join(s.dir, kind, id+".json") }

func okID(id string) bool {
	return len(id) > 0 && len(id) <= 64 && strings.Trim(id, "0123456789abcdefABCDEF-") == ""
}

func (s *store) write(kind, id string, v any) error {
	if err := os.MkdirAll(filepath.Join(s.dir, kind), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := s.path(kind, id) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path(kind, id))
}

func (s *store) read(kind, id string, v any) error {
	if !okID(id) {
		return ErrNotFound
	}
	b, err := os.ReadFile(s.path(kind, id))
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (s *store) ids(kind string) []string {
	ents, _ := os.ReadDir(filepath.Join(s.dir, kind))
	var out []string
	for _, e := range ents {
		if id, ok := strings.CutSuffix(e.Name(), ".json"); ok && okID(id) {
			out = append(out, id)
		}
	}
	return out
}

func fixDoc(p *Project) {
	if p.Doc.Clips == nil {
		p.Doc.Clips = []Clip{}
	}
}

func (s *store) list(_ context.Context) ([]Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Project{}
	for _, id := range s.ids("projects") {
		var p Project
		if s.read("projects", id, &p) == nil {
			fixDoc(&p)
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	if len(out) > 200 {
		out = out[:200]
	}
	return out, nil
}

func (s *store) get(_ context.Context, id string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getLocked(id)
}

func (s *store) getLocked(id string) (Project, error) {
	var p Project
	if err := s.read("projects", id, &p); err != nil {
		return Project{}, err
	}
	fixDoc(&p)
	return p, nil
}

func (s *store) create(_ context.Context, p Project, actor string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.ID, p.Revision, p.CreatedBy, p.UpdatedBy, p.UpdatedAt = newID(), 1, actor, actor, time.Now().UTC()
	p.Doc = Doc{Clips: []Clip{}}
	return p, s.write("projects", p.ID, p)
}

// save schreibt Titel und Inhalt, wenn die Revision noch stimmt.
func (s *store) save(_ context.Context, id, title string, doc Doc, revision int64, actor string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.getLocked(id)
	if err != nil {
		return Project{}, err
	}
	if p.Revision != revision {
		return p, ErrConflict
	}
	p.Title, p.Doc, p.Revision, p.UpdatedBy, p.UpdatedAt = title, doc, p.Revision+1, actor, time.Now().UTC()
	return p, s.write("projects", id, p)
}

func (s *store) delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.getLocked(id); err != nil {
		return err
	}
	for _, rid := range s.ids("renders") {
		var r renderRec
		if s.read("renders", rid, &r) == nil && r.ProjectID == id {
			_ = os.Remove(s.path("renders", rid))
		}
	}
	return os.Remove(s.path("projects", id))
}

func (s *store) withProgress(r Render) Render {
	if r.State == "running" {
		r.Progress = s.progress[r.ID]
	}
	return r
}

// addRender legt einen Auftrag für den gespeicherten Stand an. `src`: die jetzt aufgelösten Quellen; `ticket`/`resultDir`: siehe Render.
func (s *store) addRender(_ context.Context, p Project, profile, actor string, src map[string]Source, ticket, resultDir string) (Render, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := Render{ID: newID(), ProjectID: p.ID, Revision: p.Revision, Profile: profile, State: "queued", Doc: p.Doc, CreatedBy: actor,
		CreatedAt: time.Now().UTC(), Sources: src, Ticket: ticket, ResultDir: resultDir, Title: p.Title}
	return r, s.write("renders", r.ID, recOf(r))
}

func (s *store) getRender(_ context.Context, id string) (Render, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var r renderRec
	if err := s.read("renders", id, &r); err != nil {
		return Render{}, err
	}
	return s.withProgress(r.render()), nil
}

func (s *store) renders(_ context.Context, projectID string) ([]Render, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Render{}
	for _, id := range s.ids("renders") {
		var r renderRec
		if s.read("renders", id, &r) == nil && r.ProjectID == projectID {
			out = append(out, s.withProgress(r.render()))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > 20 {
		out = out[:20]
	}
	return out, nil
}

// nextRender nimmt den ältesten wartenden Auftrag („running“); ErrNotFound = keiner.
func (s *store) nextRender(_ context.Context) (Render, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *renderRec
	for _, id := range s.ids("renders") {
		var r renderRec
		if s.read("renders", id, &r) == nil && r.State == "queued" && (best == nil || r.CreatedAt.Before(best.CreatedAt)) {
			c := r
			best = &c
		}
	}
	if best == nil {
		return Render{}, ErrNotFound
	}
	best.State, best.Progress = "running", 0
	s.progress[best.ID] = 0
	return best.render(), s.write("renders", best.ID, *best)
}

// renderProgress vermerkt den Fortschritt eines laufenden Auftrags (Prozent) — nur im Speicher.
func (s *store) renderProgress(_ context.Context, id string, pct int) {
	s.mu.Lock()
	s.progress[id] = pct
	s.mu.Unlock()
}

func (s *store) finishRender(_ context.Context, id, state, path, assetID, errText string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var r renderRec
	if err := s.read("renders", id, &r); err != nil {
		return err
	}
	now := time.Now().UTC()
	r.State, r.PathD, r.AssetID, r.Error, r.FinishedAt = state, path, assetID, errText, &now
	r.TicketD = "" // die Karte wird nicht länger gebraucht
	delete(s.progress, id)
	return s.write("renders", id, r)
}

// requeue: Aufträge, die ein beendeter Prozess liegen ließ.
func (s *store) requeue(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.ids("renders") {
		var r renderRec
		if s.read("renders", id, &r) == nil && r.State == "running" {
			r.State = "queued"
			if err := s.write("renders", id, r); err != nil {
				return err
			}
		}
	}
	return nil
}
