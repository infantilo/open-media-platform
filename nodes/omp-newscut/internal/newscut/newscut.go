// Package newscut ist der Schnittdienst News Cut als eigenständiger Dienst (Fachdienste N5): Projekte, Proxys, Voice-over, Grafiken,
// Rendern und Ausgabe. Er kennt die Plattform nur über deren öffentliche Schnittstelle (docs/contracts/CONTRACT-NEWSCUT.md §4):
// Material lesen, Ergebnis anmelden — immer im Namen der Person (Vollmacht), nie mit eigenem Recht. Eigene Daten liegen in Dateien.
package newscut

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Config richtet den Dienst ein.
type Config struct {
	// DataDir: Projekte, Aufträge, Proxys, Voice-over, Zwischenspeicher.
	DataDir string
	// FFmpeg/FFprobe: Programme (leer = im Suchpfad).
	FFmpeg, FFprobe string
	// PlatformURL: Adresse der Plattform-API (Orchestrator).
	PlatformURL string
	HTTP        *http.Client
	// Media: Quellen; nil = über die Plattform. Nur für Tests.
	Media Media
}

// Service ist der laufende Dienst.
type Service = service

// New baut den Dienst.
func New(cfg Config) *Service {
	dir := cfg.DataDir
	if dir == "" {
		dir = filepath.Join("data", "newscut-service")
	}
	t := newTools(cfg.FFmpeg, cfg.FFprobe)
	pf := &Platform{BaseURL: cfg.PlatformURL, HTTP: cfg.HTTP, tools: t}
	media := cfg.Media
	if media == nil {
		media = pf
	}
	return &service{st: newStore(dir), dir: dir, tools: t, media: media, platform: pf,
		gfx:       newGfxServiceFrom(envGfxConf(), filepath.Join(dir, "gfxcache")),
		providers: &providerStore{path: filepath.Join(dir, "graphics-providers.json")},
		voice:     &voiceStore{dir: filepath.Join(dir, "voice"), tools: t},
		proxy:     newProxies(context.Background(), filepath.Join(dir, "proxies"), t, media)}
}

// envGfxConf: Einrichtung des externen Grafik-Renderdienstes aus der Umgebung (OMP_NEWSCUT_GFX_URL, _TOKEN, _DEFAULT=renderer|builtin).
// Leer = aus, es zeichnet der eingebaute Anbieter (Chromium in diesem Dienst).
func envGfxConf() func() gfxConf {
	return slotGfxConf(func(string) (map[string]any, map[string]string, error) {
		return map[string]any{
				"renderer_url":     strings.TrimSpace(os.Getenv("OMP_NEWSCUT_GFX_URL")),
				"default_provider": strings.TrimSpace(os.Getenv("OMP_NEWSCUT_GFX_DEFAULT")),
			},
			map[string]string{"renderer_token": os.Getenv("OMP_NEWSCUT_GFX_TOKEN")}, nil
	})
}

var startOnce sync.Once

// Start: Render-Arbeiter (ein Auftrag zugleich) und Aufräumen; endet mit ctx.
func (s *service) Start(ctx context.Context) error {
	var err error
	startOnce.Do(func() {
		err = s.st.requeue(ctx)
	})
	if err != nil {
		return err
	}
	s.proxy.ctx = ctx
	s.proxy.Cleanup()
	go func() {
		t := time.NewTicker(2 * time.Second)
		clean := time.NewTicker(time.Hour)
		defer t.Stop()
		defer clean.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-clean.C:
				s.proxy.Cleanup()
				s.gfx.prune()
			case <-t.C:
				if _, err := s.runNextRender(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("newscut: Render-Arbeiter", "error", err)
				}
			}
		}
	}()
	return nil
}
