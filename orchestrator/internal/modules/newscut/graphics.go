package newscut

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Grafik-Vorlagen für die Grafikspur (Platz „graphics“, Entwurf docs/contracts/CONTRACT-GRAPHICS.md, Anbieter Nr. 0):
// Der Orchestrator liest die Vorlagenbibliothek des Grafik-Nodes direkt aus dem Verzeichnis (`OMP_OGRAF_TEMPLATES`, Standard
// `data/ograf-templates`) — die Oberfläche braucht so keinen laufenden Grafik-Node. Es gibt nur eine Bibliothek; hier wird nur gelesen.

var templateID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

// Template ist eine Vorlage der Bibliothek.
type Template struct {
	ID        string          `json:"id"`
	Label     string          `json:"label"`
	Version   string          `json:"version,omitempty"`
	StepCount int             `json:"stepCount"`
	Schema    json.RawMessage `json:"schema,omitempty"`
	HasScene  bool            `json:"hasScene"` // Designer-Vorlage: Szene lässt sich in der Oberfläche zeigen
}

func templatesDir() string {
	if d := os.Getenv("OMP_OGRAF_TEMPLATES"); d != "" {
		return d
	}
	return filepath.Join("data", "ograf-templates")
}

func listTemplates(root string) []Template {
	out := []Template{}
	ents, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	for _, e := range ents {
		if !e.IsDir() || !templateID.MatchString(e.Name()) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		files, _ := filepath.Glob(filepath.Join(dir, "*.ograf.json"))
		if len(files) == 0 {
			continue
		}
		sort.Strings(files)
		raw, err := os.ReadFile(files[0])
		if err != nil {
			continue
		}
		var m struct {
			Name      string          `json:"name"`
			Version   string          `json:"version"`
			StepCount int             `json:"stepCount"`
			Schema    json.RawMessage `json:"schema"`
		}
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		t := Template{ID: e.Name(), Label: m.Name, Version: m.Version, StepCount: max(1, m.StepCount), Schema: m.Schema}
		if t.Label == "" {
			t.Label = e.Name()
		}
		if st, err := os.Stat(filepath.Join(dir, "scene.json")); err == nil && !st.IsDir() {
			t.HasScene = true
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Label) < strings.ToLower(out[j].Label) })
	return out
}

// readScene liefert scene.json einer Vorlage; ok=false bei unbekannter Vorlage oder ohne Szene.
func readScene(root, id string) ([]byte, bool) {
	if !templateID.MatchString(id) || strings.Contains(id, "..") {
		return nil, false
	}
	b, err := os.ReadFile(filepath.Join(root, id, "scene.json"))
	if err != nil || len(b) > 2<<20 || !json.Valid(b) {
		return nil, false
	}
	return b, true
}
