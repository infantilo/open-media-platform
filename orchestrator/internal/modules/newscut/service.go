package newscut

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

type service struct {
	st     *store
	dir    string
	tools  *tools
	media  Media
	voice  *voiceStore
	proxy  *proxies
	assets *asset.Store
	audit  module.DomainAudit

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
	if s.audit != nil {
		s.audit.Log(actor, "newscut", projectID, action, details)
	}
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
	r, err := s.st.addRender(ctx, p, profile, actor)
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
	src := s.sources(ctx, r.Doc)
	if problems := Validate(r.Doc, p.Rate, src); len(problems) > 0 {
		return "", "", fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	dir := filepath.Join(s.dir, "renders")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	path, err = filepath.Abs(filepath.Join(dir, r.ID+"."+prof.Ext))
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
	class := jobrun.ClassBatch // fertige Fassungen: Klasse batch (weicht Live-Last aus)
	if r.Profile == "preview" {
		class = jobrun.ClassInteractive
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
	assetID, err = s.register(p, r, src, path)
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

// register legt das Ergebnis als neues Asset mit Herkunftsliste an; der Eingang nimmt es von dort in QC und Freigabe.
func (s *service) register(p Project, r Render, src map[string]Source, path string) (string, error) {
	if s.assets == nil {
		return "", nil
	}
	a, err := s.assets.CreateAsset("video", p.Title, "News Cut", r.CreatedBy, "")
	if err != nil {
		return "", err
	}
	v, err := s.assets.CreateVersion(a.ID, "", "News Cut", r.CreatedBy)
	if err != nil {
		return "", err
	}
	rep := asset.Representation{AssetVersionID: v.ID, Type: "rendered", Storage: asset.StorageLocation{Provider: "filesystem", URI: path},
		Container: strings.TrimPrefix(filepath.Ext(path), ".")}
	if st, e := os.Stat(path); e == nil {
		size := st.Size()
		rep.SizeBytes = &size
	}
	if _, err := s.assets.CreateRepresentation(rep); err != nil {
		return "", err
	}
	var from []map[string]any
	for _, c := range r.Doc.Clips {
		from = append(from, map[string]any{"ref": c.Ref, "title": src[c.Ref].Title, "track": c.Track, "in": c.In, "out": c.Out, "at": c.At})
	}
	cur, err := s.assets.GetAsset(a.ID)
	if err != nil {
		return "", err
	}
	if _, err := s.assets.UpdateAssetMetadata(a.ID, cur.RowVersion, asset.Metadata{System: map[string]any{
		"newscutProject": p.ID, "newscutRevision": r.Revision, "rate": review.Rate(p.Rate), "sources": from}}, r.CreatedBy); err != nil {
		return "", err
	}
	if _, err := s.assets.PublishVersion(v.ID); err != nil {
		return "", err
	}
	if cur, err = s.assets.GetAsset(a.ID); err == nil {
		_, err = s.assets.UpdateAssetStatus(a.ID, cur.RowVersion, asset.StatusRegistered, r.CreatedBy)
	}
	return a.ID, err
}
