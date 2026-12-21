package newscut

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type service struct {
	st       *store
	dir      string
	tools    *tools
	media    Media
	voice    *voiceStore
	proxy    *proxies
	platform *Platform // Ergebnisse anmelden (Ergebniskarte); nil = nur Tests

	gfx       *gfxService    // Renderdienst (Anbieter Nr. 1); nil/leer = aus
	providers *providerStore // Festlegungen des Anbieters je Vorlage
}

// graphicLayers rendert die Grafiken des Dokuments, jede beim Anbieter ihrer Vorlage; Reihenfolge wie im Dokument (Stapelung).
func (s *service) graphicLayers(ctx context.Context, d Doc, p Project, w, h int, dir string) ([]gfxLayer, error) {
	d.Graphics = withTemplate(d.Graphics) // Platzhalter ohne Vorlage zeichnen nichts
	if len(d.Graphics) == 0 {
		return nil, nil
	}
	list := s.templates()
	var own Doc
	var ownIdx, extIdx []int
	for i, g := range d.Graphics {
		if s.providerOf(list, g.Ref) == providerRenderer {
			extIdx = append(extIdx, i)
		} else {
			ownIdx = append(ownIdx, i)
			own.Graphics = append(own.Graphics, g)
		}
	}
	layers := make([]gfxLayer, len(d.Graphics))
	if len(own.Graphics) > 0 {
		l, err := renderGraphics(ctx, own, p.Rate, w, h, dir)
		if err != nil {
			return nil, err
		}
		for k, i := range ownIdx {
			layers[i] = l[k]
		}
	}
	if len(extIdx) > 0 {
		format, err := extFormat(p.Rate, p.Width, p.Height)
		if err != nil {
			return nil, err
		}
		for _, i := range extIdx {
			l, err := s.gfx.layer(ctx, d.Graphics[i], format, p.Rate)
			if err != nil {
				return nil, fmt.Errorf("Grafik „%s“: %w", d.Graphics[i].Label, err)
			}
			layers[i] = l
		}
	}
	return layers, nil
}

func (s *service) resolve(ctx context.Context, ref string) (Source, error) {
	if strings.HasPrefix(ref, "vo:") {
		return s.voice.Resolve(ref)
	}
	return s.media.Resolve(ctx, ref)
}

// sources löst alle Verweise eines Dokuments auf. Nicht auflösbare fehlen in der Karte. Bei wachsenden Quellen gilt als
// Länge, was der Schnitt-Proxy bereits vollständig hat.
func (s *service) sources(ctx context.Context, d Doc) map[string]Source {
	out := map[string]Source{}
	for _, ref := range d.Refs() {
		src, err := s.resolve(ctx, ref)
		if err != nil {
			continue
		}
		if src.Growing {
			if m, ok := s.proxy.readMeta(proxyKey(ref)); ok && m.Done {
				src.Frames = m.Frames
			} else {
				src.Frames = s.proxy.segments(proxyKey(ref)) * segFramesFor(src)
			}
		}
		out[ref] = src
	}
	return out
}

func (s *service) log(actor, projectID, action string, details map[string]any) {
	slog.Info("newscut", "actor", actor, "project", projectID, "action", action, "details", details)
}

// requestRender prüft den gespeicherten Stand und legt den Auftrag an.
func (s *service) requestRender(ctx context.Context, projectID, profile, actor string) (Render, []string, error) {
	if _, ok := renderProfiles[profile]; !ok {
		return Render{}, nil, fmt.Errorf("%w: unbekanntes Ausgabeprofil", ErrValidation)
	}
	p, err := s.st.get(ctx, projectID)
	if err != nil {
		return Render{}, nil, err
	}
	src := s.sources(ctx, p.Doc)
	problems := append(Validate(p.Doc, p.Rate, src), s.extProblems(p.Doc, p)...)
	if p.Doc.Length() == 0 {
		problems = append(problems, "Die Zeitleiste ist leer")
	}
	for _, c := range src {
		if c.Growing {
			problems = append(problems, fmt.Sprintf("„%s“ wird noch aufgenommen – Rendern erst nach Aufnahmeende", c.Title))
		}
	}
	if len(problems) > 0 {
		return Render{}, problems, ErrValidation
	}
	// Vollmacht läuft bald ab: Quellen jetzt festhalten und für die Anmeldung des Ergebnisses eine Ergebniskarte holen.
	var ticket, resultDir string
	if profile != "preview" && s.platform != nil {
		if ticket, resultDir, err = s.platform.ResultTicket(ctx); err != nil {
			return Render{}, nil, fmt.Errorf("Ergebnis kann nicht angemeldet werden: %w", err)
		}
	}
	r, err := s.st.addRender(ctx, p, profile, actor, src, ticket, resultDir)
	if err == nil {
		s.log(actor, p.ID, "render_requested", map[string]any{"profile": profile, "revision": p.Revision})
	}
	return r, nil, err
}

// runNextRender führt einen wartenden Auftrag aus; false = nichts zu tun.
func (s *service) runNextRender(ctx context.Context) (bool, error) {
	r, err := s.st.nextRender(ctx)
	if err == ErrNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	path, assetID, err := s.render(ctx, r)
	if ctx.Err() != nil {
		return true, nil // bleibt „running“ und wird beim nächsten Start neu eingereiht
	}
	if err != nil {
		return true, s.st.finishRender(ctx, r.ID, "failed", "", "", err.Error())
	}
	return true, s.st.finishRender(ctx, r.ID, "done", path, assetID, "")
}

func (s *service) render(ctx context.Context, r Render) (path, assetID string, err error) {
	p, err := s.st.get(ctx, r.ProjectID)
	if err != nil {
		return "", "", err
	}
	prof := renderProfiles[r.Profile]
	src := r.Sources // beim Anfordern aufgelöst, damit der Auftrag nicht von der Vollmacht der Person abhängt
	if problems := Validate(r.Doc, p.Rate, src); len(problems) > 0 {
		return "", "", fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	dir := filepath.Join(s.dir, "renders")
	if r.Profile != "preview" && r.ResultDir != "" {
		dir = r.ResultDir // fertige Fassungen liegen im Ausgabeverzeichnis der Plattform (nur dort nimmt sie Ergebnisse an)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	name := r.ID + "." + prof.Ext
	if r.Profile != "preview" {
		name = "newscut-" + name
	}
	path, err = filepath.Abs(filepath.Join(dir, name))
	if err != nil {
		return "", "", err
	}
	part := path + ".part"
	defer os.Remove(part)
	rctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	w, h := p.Width, p.Height
	if prof.Width > 0 {
		w, h = prof.Width, prof.Height
	}
	gdir := filepath.Join(s.dir, "gfx", r.ID)
	layers, err := s.graphicLayers(rctx, r.Doc, p, w, h, gdir)
	defer os.RemoveAll(gdir)
	if err != nil {
		return "", "", err
	}
	args, err := buildRender(r.Doc, p.Rate, p.Width, p.Height, prof, src, "file:"+part, layers...)
	if err != nil {
		return "", "", err
	}
	totalS := float64(r.Doc.Length()) * float64(p.Rate.Den) / float64(p.Rate.Num)
	class := "batch" // fertige Fassungen: weichen Live-Last aus
	if r.Profile == "preview" {
		class = "interactive"
	}
	j := job{caller: callerRender, class: class, label: fmt.Sprintf("News Cut %s: %s", r.Profile, p.Title), args: args}
	if err := s.tools.runProgress(rctx, j, totalS, func(pct int) { s.st.renderProgress(ctx, r.ID, pct) }); err != nil {
		return "", "", err
	}
	if err := os.Rename(part, path); err != nil {
		return "", "", err
	}
	if r.Profile == "preview" {
		s.prunePreviews(ctx, p.ID, r.ID)
		return path, "", nil
	}
	assetID, err = s.register(ctx, p, r, src, path)
	return path, assetID, err
}

// prunePreviews: je Projekt bleibt nur die jüngste Vorschaudatei.
func (s *service) prunePreviews(ctx context.Context, projectID, keep string) {
	list, err := s.st.renders(ctx, projectID)
	if err != nil {
		return
	}
	for _, r := range list {
		if r.Profile == "preview" && r.ID != keep && r.Path != "" {
			_ = os.Remove(r.Path)
		}
	}
}

// register meldet das Ergebnis bei der Plattform an (Asset mit Herkunftsliste; der Eingang nimmt es von dort in QC und Freigabe) — mit der
// Ergebniskarte, die die Person beim Anfordern ausgestellt hat.
func (s *service) register(ctx context.Context, p Project, r Render, src map[string]Source, path string) (string, error) {
	if s.platform == nil {
		return "", nil
	}
	var from []ResultSource
	for _, c := range r.Doc.Clips {
		from = append(from, ResultSource{Ref: c.Ref, Title: src[c.Ref].Title, Track: c.Track, In: c.In, Out: c.Out, At: c.At})
	}
	title := r.Title
	if title == "" {
		title = p.Title
	}
	return s.platform.RegisterResult(ctx, r.Ticket, ResultBody{Title: title, Path: path, Rate: p.Rate, Sources: from, ExternalRef: fmt.Sprintf("%s@%d", p.ID, r.Revision)})
}
