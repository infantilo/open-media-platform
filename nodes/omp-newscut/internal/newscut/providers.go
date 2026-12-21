package newscut

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Anbieter je Vorlage (Platz „graphics“, Entwurf CONTRACT-GRAPHICS.md): „builtin“ (Nr. 0, Chromium im Orchestrator, Vorschau im
// Monitor) oder „renderer“ (Nr. 1, externer Renderdienst, gfxservice.go). Ohne Festlegung gilt die Erkennung:
//   - Szenen des Leinwand-Editors → builtin
//   - Vorlagen mit Code, die in der Shell nicht laufen (HTML-Seite für ein iframe, eval/new Function) → renderer
//   - übrige Vorlagen mit Code → Vorgabe der Installation (Platz `graphics`, Feld default_provider; Standard builtin)
// Ohne eingerichteten Renderdienst zeichnet immer builtin; Vorlagen, die ihn bräuchten, sind markiert (needsRenderer).

const (
	providerBuiltin  = "builtin"
	providerRenderer = "renderer"
)

type providerStore struct {
	path string
	mu   sync.Mutex
}

func (p *providerStore) load() map[string]string {
	out := map[string]string{}
	if p == nil || p.path == "" {
		return out
	}
	b, err := os.ReadFile(p.path)
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// set legt den Anbieter einer Vorlage fest; leer = wieder automatisch.
func (p *providerStore) set(id, provider string) error {
	if !templateID.MatchString(id) || strings.Contains(id, "..") {
		return fmt.Errorf("%w: unbekannte Vorlage", ErrValidation)
	}
	if provider != "" && provider != providerBuiltin && provider != providerRenderer {
		return fmt.Errorf("%w: Anbieter muss „builtin“ oder „renderer“ sein", ErrValidation)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	m := p.load()
	if provider == "" {
		delete(m, id)
	} else {
		m[id] = provider
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p.path+".part", b, 0o644); err != nil {
		return err
	}
	return os.Rename(p.path+".part", p.path)
}

// Die Erkennung liest die Vorlagendateien; beim Scrubben fragt jedes Vorschaubild die Anbieter ab, deshalb kurz zwischengespeichert.
const shellCheckMaxAge = 30 * time.Second

type shellCheck struct {
	at     time.Time
	result bool
}

var shellChecks sync.Map // Vorlagenverzeichnis -> shellCheck

func shellIncompatibleCached(dir string) bool {
	if v, ok := shellChecks.Load(dir); ok {
		if c := v.(shellCheck); time.Since(c.at) < shellCheckMaxAge {
			return c.result
		}
	}
	r := shellIncompatible(dir)
	shellChecks.Store(dir, shellCheck{time.Now(), r})
	return r
}

// shellIncompatible: Vorlage mit Code, die in der Shell nicht laufen kann (HTML-Seite im iframe, eval). Sucht höchstens
// 2 MiB je Datei und 200 Dateien ab.
func shellIncompatible(dir string) bool {
	found, n := false, 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if n++; n > 200 {
			return filepath.SkipAll
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".html" || ext == ".htm" {
			found = true
			return filepath.SkipAll
		}
		if ext != ".js" && ext != ".mjs" {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > 2<<20 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err == nil && (bytes.Contains(b, []byte("eval(")) || bytes.Contains(b, []byte("new Function("))) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// autoProvider: Anbieter nach Erkennung (ohne Festlegung, ohne Rücksicht auf die Einrichtung). def: Vorgabe für Vorlagen mit Code.
func autoProvider(root string, t Template, def string) string {
	switch {
	case t.HasScene:
		return providerBuiltin
	case shellIncompatibleCached(filepath.Join(root, t.ID)):
		return providerRenderer
	case t.Main != "":
		if def == providerRenderer {
			return providerRenderer
		}
		return providerBuiltin
	}
	return providerRenderer // weder Szene noch Modul: kann nur der Dienst (z. B. Vorlage mit anderer Einstiegsart)
}

// annotate ergänzt Anbieter-Angaben der Vorlagen. withRenderer: Renderdienst eingerichtet.
func annotate(root string, list []Template, overrides map[string]string, withRenderer bool, def string) []Template {
	for i := range list {
		t := &list[i]
		auto := autoProvider(root, *t, def)
		want := auto
		if o := overrides[t.ID]; o != "" {
			t.ProviderSet, want = o, o
		}
		t.ProviderAuto = auto
		t.NeedsRenderer = want == providerRenderer && !withRenderer
		t.Provider = want
		if !withRenderer {
			t.Provider = providerBuiltin
		}
	}
	return list
}

// templates: Bibliothek mit Anbietern.
func (s *service) templates() []Template {
	root := templatesDir()
	return annotate(root, listTemplates(root), s.providers.load(), s.gfx.enabled(), s.gfx.defaultProvider())
}

// providerOf: wer die Vorlage ref zeichnet.
func (s *service) providerOf(list []Template, ref string) string {
	for _, t := range list {
		if t.ID == ref {
			return t.Provider
		}
	}
	return providerBuiltin
}
