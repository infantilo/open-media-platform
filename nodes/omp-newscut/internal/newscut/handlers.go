package newscut

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	code, msg := http.StatusInternalServerError, "interner Fehler"
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNotFound):
		code, msg = http.StatusNotFound, "nicht gefunden"
	case errors.Is(err, ErrConflict):
		code, msg = http.StatusConflict, err.Error()
	case errors.Is(err, ErrValidation):
		code, msg = http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, errNotReady):
		code, msg = http.StatusConflict, err.Error()
	default:
		slog.Warn("newscut", "error", err)
	}
	writeJSON(w, code, map[string]any{"error": msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(v); err != nil && err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "ungültiges JSON"})
		return false
	}
	return true
}

// Kopfzeilen des Gateways (docs/entwicklung/MODULE-SCHREIBEN.md): die Person und ihre Vollmacht.
const (
	HUser       = "X-OMP-User"
	HDelegation = "X-OMP-Delegation"
)

func actor(r *http.Request) string {
	if u := r.Header.Get(HUser); u != "" {
		return u
	}
	return "local"
}

// auth: Funktionsrechte einer Route (eines genügt). Das Gateway prüft sie vor dem Aufruf; hier dienen sie dem Manifest.
type auth struct {
	features []string
	maxBody  int64 // Manifest `maxBody`: >0 Upload wird durchgereicht (statt gepuffert), -1 Antwort ohne Gesamtzeitgrenze (Medien)
}

func feature(f ...string) auth { return auth{features: f} }

// withBody: dieselben Rechte, mit Körpergrenze für das Gateway.
func (a auth) withBody(n int64) auth { a.maxBody = n; return a }

// Routes nimmt die Routen des Dienstes an (Muster `METHODE /pfad`, relativ zur Basis des Manifests).
type Routes interface {
	Handle(pattern string, a auth, h http.HandlerFunc)
}

// Mount meldet die Routen an.
func Mount(rt Routes, s *service) error {
	view := feature("newscut.view", "newscut.edit", "newscut.render")
	edit := feature("newscut.edit")
	render := feature("newscut.render")
	const base = ""

	rt.Handle("GET "+base+"/sources", view, func(w http.ResponseWriter, r *http.Request) {
		list, err := s.media.List(r.Context(), r.URL.Query().Get("q"))
		if err != nil {
			fail(w, err)
			return
		}
		if list == nil {
			list = []Source{}
		}
		writeJSON(w, 200, map[string]any{"sources": list})
	})
	rt.Handle("GET "+base+"/graphics/templates", view, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"templates": s.templates(), "renderer": s.gfx.enabled()})
	})
	// Anbieter einer Vorlage festlegen (leer = automatisch)
	rt.Handle("PUT "+base+"/graphics/templates/{id}/provider", edit, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Provider string `json:"provider"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		id := r.PathValue("id")
		found := false
		for _, t := range listTemplates(templatesDir()) {
			found = found || t.ID == id
		}
		if !found {
			fail(w, ErrNotFound)
			return
		}
		if err := s.providers.set(id, in.Provider); err != nil {
			fail(w, err)
			return
		}
		s.log(actor(r), "", "graphics_provider_set", map[string]any{"template": id, "provider": in.Provider})
		writeJSON(w, 200, map[string]any{"templates": s.templates(), "renderer": s.gfx.enabled()})
	})
	// Standbild einer Grafik des Renderdienstes im Bild frame (ab Beginn der Grafik), mit ihren Marken: Grafikfenster, Scrubben.
	rt.Handle("POST "+base+"/projects/{id}/graphics/preview", view, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Graphic Gfx   `json:"graphic"`
			Frame   int64 `json:"frame"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		p, err := s.st.get(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		g := in.Graphic
		if g.ID == "" {
			g.ID = "preview"
		}
		if probs := validateGraphics([]Gfx{g}); len(probs) > 0 {
			writeJSON(w, 422, map[string]any{"error": strings.Join(probs, "; ")})
			return
		}
		if s.providerOf(s.templates(), g.Ref) != providerRenderer {
			writeJSON(w, 422, map[string]any{"error": "Vorlage wird nicht vom Renderdienst gezeichnet"})
			return
		}
		format, err := extFormat(p.Rate, p.Width, p.Height)
		if err != nil {
			fail(w, err)
			return
		}
		png, err := s.gfx.preview(r.Context(), g, format, p.Rate, in.Frame)
		if err != nil {
			if errors.Is(err, errGraphicsService) && !errors.Is(err, ErrValidation) {
				writeJSON(w, 502, map[string]any{"error": err.Error()})
				return
			}
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=300")
		_, _ = w.Write(png)
	})
	rt.Handle("GET "+base+"/graphics/templates/{id}/scene", view, func(w http.ResponseWriter, r *http.Request) {
		b, ok := readScene(templatesDir(), r.PathValue("id"))
		if !ok {
			writeJSON(w, 404, map[string]any{"error": "keine Szene"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	})
	// Dateien einer Vorlage (Modul, Schriften, Bilder) für die Vorschau im Monitor
	rt.Handle("GET "+base+"/graphics/templates/{id}/files/{path...}", view, func(w http.ResponseWriter, r *http.Request) {
		id, rel := r.PathValue("id"), r.PathValue("path")
		ct, okType := fileTypes[strings.ToLower(filepath.Ext(rel))]
		if !templateID.MatchString(id) || strings.Contains(id, "..") || !safeRel(rel) || !okType {
			writeJSON(w, 404, map[string]any{"error": "unbekannt"})
			return
		}
		b, err := os.ReadFile(filepath.Join(templatesDir(), id, filepath.FromSlash(rel)))
		if err != nil {
			writeJSON(w, 404, map[string]any{"error": "unbekannt"})
			return
		}
		w.Header().Set("Content-Type", ct)
		_, _ = w.Write(b)
	})
	rt.Handle("GET "+base+"/projects", view, func(w http.ResponseWriter, r *http.Request) {
		list, err := s.st.list(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"projects": list})
	})
	rt.Handle("POST "+base+"/projects", edit.withBody(2<<20), func(w http.ResponseWriter, r *http.Request) {
		var in Project
		if !readJSON(w, r, &in) {
			return
		}
		in.Title = strings.TrimSpace(in.Title)
		if in.Title == "" || len(in.Title) > 200 || in.Rate.Num <= 0 || in.Rate.Den <= 0 || in.Rate.Num/in.Rate.Den < 1 || in.Rate.Num/in.Rate.Den > 120 ||
			in.Width < 64 || in.Width > 4096 || in.Height < 64 || in.Height > 2304 || in.Width%2 != 0 || in.Height%2 != 0 {
			writeJSON(w, 422, map[string]any{"error": "Titel, Bildrate oder Bildgröße ungültig"})
			return
		}
		p, err := s.st.create(r.Context(), in, actor(r))
		if err != nil {
			fail(w, err)
			return
		}
		s.log(actor(r), p.ID, "project_created", map[string]any{"title": p.Title})
		writeJSON(w, 201, p)
	})
	// project antwortet mit Projekt, Angaben zu den verwendeten Quellen und den Gründen gegen „direkt sendbar“.
	project := func(w http.ResponseWriter, r *http.Request, code int, p Project) {
		src := s.sources(r.Context(), p.Doc)
		_, why := directPlayout(p.Doc, p.Rate, src)
		renders, err := s.st.renders(r.Context(), p.ID)
		if err != nil {
			fail(w, err)
			return
		}
		problems := Validate(p.Doc, p.Rate, src)
		writeJSON(w, code, map[string]any{"project": p, "sources": src, "problems": problems, "directBlockers": why, "renders": renders})
	}
	rt.Handle("GET "+base+"/projects/{id}", view, func(w http.ResponseWriter, r *http.Request) {
		p, err := s.st.get(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		project(w, r, 200, p)
	})
	rt.Handle("PUT "+base+"/projects/{id}", edit.withBody(2<<20), func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Title    string `json:"title"`
			Doc      Doc    `json:"doc"`
			Revision int64  `json:"revision"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		cur, err := s.st.get(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		if in.Title = strings.TrimSpace(in.Title); in.Title == "" || len(in.Title) > 200 {
			writeJSON(w, 422, map[string]any{"error": "Titel fehlt oder ist zu lang"})
			return
		}
		if in.Doc.Clips == nil {
			in.Doc.Clips = []Clip{}
		}
		if problems := Validate(in.Doc, cur.Rate, s.sources(r.Context(), in.Doc)); len(problems) > 0 {
			writeJSON(w, 422, map[string]any{"error": "Schnittliste ungültig", "problems": problems})
			return
		}
		p, err := s.st.save(r.Context(), cur.ID, in.Title, in.Doc, in.Revision, actor(r))
		if err != nil {
			fail(w, err)
			return
		}
		s.log(actor(r), p.ID, "project_saved", map[string]any{"revision": p.Revision, "clips": len(p.Doc.Clips)})
		project(w, r, 200, p)
	})
	rt.Handle("DELETE "+base+"/projects/{id}", edit, func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		renders, _ := s.st.renders(r.Context(), id)
		if err := s.st.delete(r.Context(), id); err != nil {
			fail(w, err)
			return
		}
		for _, x := range renders { // gerenderte Assets bleiben, nur Vorschauen gehen mit
			if x.Profile == "preview" && x.Path != "" {
				_ = os.Remove(x.Path)
			}
		}
		s.log(actor(r), id, "project_deleted", nil)
		w.WriteHeader(http.StatusNoContent)
	})

	// Schnitt-Proxy: anfordern/Stand abfragen
	rt.Handle("POST "+base+"/proxy", view, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Ref   string `json:"ref"`
			Retry bool   `json:"retry"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.Retry {
			s.proxy.Retry(in.Ref)
		}
		st, err := s.proxy.Ensure(r.Context(), in.Ref)
		if err != nil {
			fail(w, err)
			return
		}
		src, err := s.resolve(r.Context(), in.Ref)
		if err != nil {
			fail(w, err)
			return
		}
		src.Frames = st.Frames
		writeJSON(w, 200, map[string]any{"proxy": st, "source": src})
	})
	// Vorschaubild eines Proxy-Bildes (Zeitleiste: In/Out der Clips).
	rt.Handle("GET "+base+"/media/{key}/thumb/{frame}", view.withBody(-1), func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("key")
		frame, err := strconv.ParseInt(strings.TrimSuffix(r.PathValue("frame"), ".jpg"), 10, 64)
		if err != nil || len(key) != 24 || strings.Trim(key, "0123456789abcdef") != "" {
			http.Error(w, "ungültig", http.StatusBadRequest)
			return
		}
		path, err := s.proxy.Thumb(r.Context(), key, frame)
		if err != nil {
			http.Error(w, "Bild nicht vorhanden", http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=86400")
		serveFile(w, r, path, "image/jpeg")
	})
	rt.Handle("GET "+base+"/media/{key}/{n}", view.withBody(-1), func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.ParseInt(strings.TrimSuffix(r.PathValue("n"), ".mp4"), 10, 64)
		path, ok := s.proxy.SegmentFile(r.PathValue("key"), n)
		if err != nil || !ok {
			http.Error(w, "Stück nicht vorhanden", http.StatusNotFound)
			return
		}
		serveFile(w, r, path, "video/mp4")
	})

	rt.Handle("POST "+base+"/projects/{id}/voice", edit.withBody(maxVoiceBytes+1), func(w http.ResponseWriter, r *http.Request) {
		p, err := s.st.get(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		src, err := s.voice.Add(r.Context(), http.MaxBytesReader(w, r.Body, maxVoiceBytes+1), p.Rate)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 201, src)
	})

	// Vorschau darf, wer schneidet; eine Ausgabe als Asset braucht „render“.
	startRender := func(profile func(r *http.Request) string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			job, problems, err := s.requestRender(r.Context(), r.PathValue("id"), profile(r), actor(r))
			if len(problems) > 0 {
				writeJSON(w, 422, map[string]any{"error": "Rendern nicht möglich", "problems": problems})
				return
			}
			if err != nil {
				fail(w, err)
				return
			}
			writeJSON(w, 202, job)
		}
	}
	rt.Handle("POST "+base+"/projects/{id}/preview", edit, startRender(func(*http.Request) string { return "preview" }))
	rt.Handle("POST "+base+"/projects/{id}/render/{profile}", render, startRender(func(r *http.Request) string { return r.PathValue("profile") }))
	rt.Handle("GET "+base+"/media/render/{rid}", view.withBody(-1), func(w http.ResponseWriter, r *http.Request) {
		job, err := s.st.getRender(r.Context(), r.PathValue("rid"))
		if err != nil || job.State != "done" || job.Profile != "preview" {
			http.Error(w, "Vorschau nicht vorhanden", http.StatusNotFound)
			return
		}
		serveFile(w, r, job.Path, "video/mp4")
	})

	// Voice-over-Aufnahme zum Abhören (Live-Vorschau der Zeitleiste).
	rt.Handle("GET "+base+"/media/voice/{vid}", view.withBody(-1), func(w http.ResponseWriter, r *http.Request) {
		src, err := s.voice.Resolve("vo:" + strings.TrimSuffix(r.PathValue("vid"), ".wav"))
		if err != nil {
			http.Error(w, "Aufnahme nicht vorhanden", http.StatusNotFound)
			return
		}
		serveFile(w, r, src.Path, "audio/wav")
	})

	rt.Handle("GET "+base+"/projects/{id}/playout", render, func(w http.ResponseWriter, r *http.Request) {
		p, err := s.st.get(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		src := s.sources(r.Context(), p.Doc)
		events, why := directPlayout(p.Doc, p.Rate, src)
		why = append(why, Validate(p.Doc, p.Rate, src)...)
		if len(why) > 0 {
			writeJSON(w, 409, map[string]any{"error": "nicht direkt sendbar", "problems": why})
			return
		}
		doc, missing := playlistDocument(events, src)
		writeJSON(w, 200, map[string]any{"title": p.Title, "events": events, "document": doc, "documentProblems": missing})
	})
	// Datenübernahme aus dem früheren eingebauten News Cut (tar von `cmd/newscutexport`); wiederholbar, überschreibt nie.
	rt.Handle("POST "+base+"/import", feature("newscut.admin").withBody(2<<30), func(w http.ResponseWriter, r *http.Request) {
		res, err := s.importTar(r.Body)
		if err != nil {
			fail(w, err)
			return
		}
		s.log(actor(r), "", "import", map[string]any{"projects": res.Projects, "renders": res.Renders, "voice": res.Voice, "skipped": res.Skipped})
		writeJSON(w, 200, res)
	})
	rt.Handle("GET "+base+"/projects/{id}/otio", render, func(w http.ResponseWriter, r *http.Request) {
		p, err := s.st.get(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		src := s.sources(r.Context(), p.Doc)
		if problems := Validate(p.Doc, p.Rate, src); len(problems) > 0 {
			writeJSON(w, 409, map[string]any{"error": "Export nicht möglich", "problems": problems})
			return
		}
		writeJSON(w, 200, buildOTIO(p.Title, p.Doc, p.Rate, src))
	})
	return nil
}

func serveFile(w http.ResponseWriter, r *http.Request, path, contentType string) {
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "nicht vorhanden", http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.Error(w, "nicht vorhanden", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "", st.ModTime(), f)
}
