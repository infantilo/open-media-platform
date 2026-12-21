package newscut

import (
	"context"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/material"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/ingest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

// Module ist das News-Cut-Modul.
type Module struct {
	Review  *review.Module
	Ingest  *ingest.Module
	Assets  *asset.Store
	DataDir string // leer = $OMP_NEWSCUT_DIR oder data/newscut
	Media   Media  // nur Tests
	// Jobs: Job-Dispatcher (Hostwahl, Sperren je Aufrufer, Anzeige unter „ffmpeg-Jobs“); nil = ffmpeg direkt starten.
	Jobs *jobrun.Dispatcher
	// SlotConfig: Einrichtung eines Platzes (Werte, Geheimnisse) — für den Grafik-Renderdienst im Platz `graphics`; nil = Dienst aus.
	SlotConfig func(kind string) (map[string]any, map[string]string, error)

	mu  sync.Mutex
	svc *service
	ctx context.Context
	end context.CancelFunc
}

// New: Konstruktor für main.go.
func New(r *review.Module, i *ingest.Module) *Module { return &Module{Review: r, Ingest: i} }

func (*Module) Name() string { return "newscut" }

func (m *Module) service(d module.Deps) *service {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.svc != nil {
		return m.svc
	}
	if m.Assets == nil && d.DB != nil {
		m.Assets = asset.NewStore(d.DB)
	}
	dir := m.DataDir
	if dir == "" {
		if dir = os.Getenv("OMP_NEWSCUT_DIR"); dir == "" {
			dir = filepath.Join("data", "newscut")
		}
	}
	t := newTools(os.Getenv("OMP_FFMPEG"), os.Getenv("OMP_FFPROBE"))
	if m.Jobs != nil {
		t.jobs = m.Jobs
	}
	media := m.Media
	if media == nil {
		media = material.NewPlatform(m.Review, m.Ingest, t.probe)
	}
	m.ctx, m.end = context.WithCancel(context.Background())
	m.svc = &service{st: &store{db: d.DB}, dir: dir, tools: t, media: media, assets: m.Assets, audit: d.Audit,
		gfx:       newGfxServiceFrom(slotGfxConf(m.SlotConfig), filepath.Join(dir, "gfxcache")),
		providers: &providerStore{path: filepath.Join(dir, "graphics-providers.json")},
		voice:     &voiceStore{dir: filepath.Join(dir, "voice"), tools: t},
		proxy:     newProxies(m.ctx, filepath.Join(dir, "proxies"), t, media)}
	return m.svc
}

// Features: Funktionsrechte (Kapitel 44). Wer schneiden darf, sieht damit auch das Material des Eingangs.
func (*Module) Features() []module.FeatureDef {
	label := func(de, en string) map[string]string { return map[string]string{"de": de, "en": en} }
	return []module.FeatureDef{
		{ID: "newscut.view", Label: label("News Cut ansehen", "View news cut")},
		{ID: "newscut.edit", Label: label("Schneiden", "Edit cuts")},
		{ID: "newscut.render", Label: label("Ausgeben (rendern, Export)", "Render and export")},
	}
}

// Tiles: Kachel auf der Arbeitsplatz-Startseite (Kapitel 44) für Personen mit einem News-Cut-Recht.
func (*Module) Tiles() []module.UITile {
	return []module.UITile{{
		ID: "cut", Label: map[string]string{"de": "News Cut", "en": "News Cut"},
		Needs:   []string{"newscut.*"},
		Element: "omp-newscut-view", Bundle: "/dist/modules/newscut.js",
	}}
}

// Provides: dieses Modul füllt den Platz „newscut“ und als Anbieter Nr. 0 den Platz „graphics“ (Chromium im Orchestrator; der externe
// Render-Dienst wird in den Einstellungen dieses Platzes eingerichtet).
func (*Module) Provides() []slots.Provision {
	return []slots.Provision{{Slot: "newscut", Profiles: map[string]int{"basis": 1}}, {Slot: "graphics", Profiles: map[string]int{"basis": 1}}}
}

// UI: Tab „News Cut“ nach dem Eingang.
func (*Module) UI() []module.UITab {
	return []module.UITab{{
		ID: "newscut", Placement: "main", After: "review",
		Label:   map[string]string{"de": "News Cut", "en": "News Cut"},
		Element: "omp-newscut-view", Bundle: "/dist/modules/newscut.js",
	}}
}

// Start: Render-Arbeiter (ein Auftrag zugleich) und Aufräumen.
func (m *Module) Start(ctx context.Context, d module.Deps) error {
	svc := m.service(d)
	if err := svc.st.requeue(ctx); err != nil {
		return err
	}
	svc.proxy.Cleanup()
	go func() {
		t := time.NewTicker(2 * time.Second)
		clean := time.NewTicker(time.Hour)
		defer t.Stop()
		defer clean.Stop()
		for {
			select {
			case <-ctx.Done():
				m.end() // laufende Mitleser beenden
				return
			case <-clean.C:
				svc.proxy.Cleanup()
				svc.gfx.prune()
			case <-t.C:
				if _, err := svc.runNextRender(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("newscut: Render-Arbeiter", "error", err)
				}
			}
		}
	}()
	return nil
}
