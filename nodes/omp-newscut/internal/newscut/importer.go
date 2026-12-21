package newscut

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Datenübernahme (Fachdienste N6): Projekte, fertige Ausgaben und Voice-over des früheren, in den Orchestrator eingebauten News Cut kommen
// als tar-Datei (`orchestrator/cmd/newscutexport`) in den Dienst. Bereits vorhandene Einträge bleiben unberührt (wiederholbar, nie
// überschreibend); der Rest der Altdaten bleibt dort liegen (Rückfall möglich). Proxys werden nicht übernommen, sie entstehen bei Bedarf neu.

// ImportResult zählt, was übernommen und was übersprungen wurde.
type ImportResult struct {
	Projects  int      `json:"projects"`
	Renders   int      `json:"renders"`
	Voice     int      `json:"voice"`
	Providers bool     `json:"providers"`
	Skipped   int      `json:"skipped"`
	Problems  []string `json:"problems,omitempty"`
}

const maxImportMember = 256 << 20 // größtes einzelnes Stück (eine Sprecheraufnahme hat höchstens 64 MB als WAV deutlich weniger)

// importTar liest das Austauschformat. Pfade im Archiv werden nie als Pfade benutzt: nur feste Ordner und geprüfte Kennungen.
func (s *service) importTar(r io.Reader) (ImportResult, error) {
	var res ImportResult
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return res, fmt.Errorf("%w: Archiv nicht lesbar: %v", ErrValidation, err)
		}
		if h.Typeflag != tar.TypeReg || h.Size > maxImportMember {
			continue
		}
		dir, name := path.Split(path.Clean(h.Name))
		dir = strings.TrimSuffix(dir, "/")
		id, ext, _ := strings.Cut(name, ".")
		switch {
		case dir == "projects" && ext == "json" && okID(id):
			if s.importProject(id, io.LimitReader(tr, 16<<20)) {
				res.Projects++
			} else {
				res.Skipped++
			}
		case dir == "renders" && ext == "json" && okID(id):
			if s.importRender(id, io.LimitReader(tr, 16<<20)) {
				res.Renders++
			} else {
				res.Skipped++
			}
		case dir == "voice" && (ext == "wav" || ext == "json") && validVoiceID(id):
			if s.importFile(filepath.Join(s.voice.dir, name), tr) {
				if ext == "wav" {
					res.Voice++
				}
			} else if ext == "wav" {
				res.Skipped++
			}
		case dir == "" && name == "graphics-providers.json":
			if _, err := os.Stat(s.providers.path); err != nil && s.importFile(s.providers.path, io.LimitReader(tr, 1<<20)) {
				res.Providers = true
			}
		default:
			res.Problems = append(res.Problems, "unbekanntes Stück: "+h.Name)
		}
	}
	return res, nil
}

func (s *service) importProject(id string, r io.Reader) bool {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	if _, err := os.Stat(s.st.path("projects", id)); err == nil {
		return false
	}
	var p Project
	if err := json.NewDecoder(r).Decode(&p); err != nil || p.ID != id || p.Title == "" || !p.Rate.Valid() {
		return false
	}
	fixDoc(&p)
	return s.st.write("projects", id, p) == nil
}

func (s *service) importRender(id string, r io.Reader) bool {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	if _, err := os.Stat(s.st.path("renders", id)); err == nil {
		return false
	}
	var rec renderRec
	if err := json.NewDecoder(r).Decode(&rec); err != nil || rec.ID != id || !okID(rec.ProjectID) {
		return false
	}
	// nur abgeschlossene Aufträge: laufende der Altinstanz hätten weder Quellenstand noch Ergebniskarte
	if rec.State != "done" && rec.State != "failed" {
		return false
	}
	rec.TicketD = ""
	return s.st.write("renders", id, rec) == nil
}

// importFile schreibt eine Datei atomar, wenn es sie noch nicht gibt.
func (s *service) importFile(dst string, r io.Reader) bool {
	if _, err := os.Stat(dst); err == nil {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false
	}
	tmp := dst + ".import"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return false
	}
	_, err = io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return false
	}
	return os.Rename(tmp, dst) == nil
}
