package newscut

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

// Anbieter Nr. 1 des Platzes „graphics“ (Entwurf docs/contracts/CONTRACT-GRAPHICS.md §4): ein eigenständiger OGraf-Renderdienst
// (eigener Container, HTTP-API, Chromium ohne Anzeige). Fremder Vorlagen-Code läuft dort, nie im Orchestrator oder in der Shell;
// Echtzeit-Vorlagen (eigene Zeitgeber, GSAP, Lottie) laufen im Dienst auf einer virtuellen Uhr und werden bildgenau.
//
// Es gibt eine Bibliothek: der Dienst liest dasselbe Vorlagenverzeichnis (OMP_OGRAF_TEMPLATES, nur lesend eingehängt). Welcher
// Anbieter eine Vorlage zeichnet, gilt je Vorlage (providers.go): Szenen des Leinwand-Editors bleiben beim eingebauten Anbieter,
// Vorlagen mit Code, die in der Shell nicht laufen (HTML-Seite im iframe, eval), gehen an den Dienst. Ohne Dienst bleibt alles
// beim eingebauten Anbieter wie bisher.
//
// Für Vorschau (Grafikfenster, Scrubben) liefert der Dienst Standbilder genau der Bilder, die er rendern würde; für die Ausgabe eine
// Bildfolge mit Alpha (frames.tar). Sie liegt im Zwischenspeicher (Schlüssel = Hash aus Vorlage, Daten, Format, Länge, Zeitplan)
// und wird wie die Bildfolgen des eingebauten Anbieters per ffmpeg-overlay über das Bild gelegt.
// Einrichtung im Platz `graphics` (Plätze und Anbieter): Adresse, Token (Geheimnis, verschlüsselt, nie im Browser) und Vorgabe für
// Vorlagen mit Code. Änderungen wirken nach höchstens extConfMaxAge ohne Neustart.

const (
	maxExtList        = 32 << 20
	maxExtStill       = 32 << 20
	maxExtFrames      = int64(8) << 30
	extRenderTimeout  = time.Hour
	extTemplateMaxAge = 30 * time.Second
	extCacheMaxAge    = 14 * 24 * time.Hour
	extConfMaxAge     = 5 * time.Second
)

var errGraphicsService = errors.New("Grafik-Renderdienst")

// extTemplate ist eine Vorlage, wie der Dienst sie meldet (GET /api/graphics).
type extTemplate struct {
	Ref        string          `json:"ref"`
	Name       string          `json:"name"`
	Version    string          `json:"version"`
	RenderMode string          `json:"renderMode"`
	StepCount  int             `json:"stepCount"`
	Formats    []string        `json:"formats"`
	Schema     json.RawMessage `json:"schema,omitempty"`
}

// gfxConf: Einrichtung des Dienstes. base leer = aus.
type gfxConf struct {
	base  string // ohne Schrägstrich am Ende
	token string
	def   string // Vorgabe für Vorlagen mit Code: builtin | renderer
}

type gfxService struct {
	conf  func() gfxConf
	cache string // Zwischenspeicher der gerenderten Bildfolgen
	http  *http.Client
	poll  time.Duration

	mu      sync.Mutex
	cur     gfxConf
	curAt   time.Time
	list    []extTemplate
	listAt  time.Time
	running map[string]*sync.Mutex // je Zwischenspeicher-Schlüssel höchstens ein Auftrag
}

// newGfxService: feste Einrichtung (Tests).
func newGfxService(base, token, cache string) *gfxService {
	c := gfxConf{base: strings.TrimRight(base, "/"), token: token, def: providerBuiltin}
	return newGfxServiceFrom(func() gfxConf { return c }, cache)
}

func newGfxServiceFrom(conf func() gfxConf, cache string) *gfxService {
	return &gfxService{conf: conf, cache: cache, poll: time.Second, running: map[string]*sync.Mutex{},
		http: &http.Client{
			// Weiterleitungen nie folgen: das Token geht nur an die eingerichtete Adresse.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}}
}

// slotGfxConf liest die Einrichtung aus dem Platz `graphics`. read = extsvc.Module.SlotConfig; nil = aus.
func slotGfxConf(read func(kind string) (map[string]any, map[string]string, error)) func() gfxConf {
	var mu sync.Mutex
	lastWarn := ""
	warn := func(msg string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		if msg != lastWarn {
			lastWarn = msg
			slog.Warn(msg, args...)
		}
	}
	return func() gfxConf {
		c := gfxConf{def: providerBuiltin}
		if read == nil {
			return c
		}
		values, secrets, err := read("graphics")
		if err != nil {
			// ohne Token weiter: der Dienst lehnt dann sichtbar ab
			warn("newscut: Geheimnis des Grafik-Renderdienstes nicht lesbar", "error", err)
		}
		if v, _ := values["default_provider"].(string); v == providerRenderer {
			c.def = providerRenderer
		}
		base, _ := values["renderer_url"].(string)
		if base = strings.TrimRight(strings.TrimSpace(base), "/"); base == "" {
			return c
		}
		if u, err := url.Parse(base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			warn("newscut: Adresse des Grafik-Renderdienstes ungültig, Dienst bleibt aus")
			return c
		}
		c.base, c.token = base, strings.TrimSpace(secrets["renderer_token"])
		return c
	}
}

// current: aktuelle Einrichtung (kurz zwischengespeichert). Wechselt die Adresse, gilt die Vorlagenliste nicht mehr.
func (g *gfxService) current() gfxConf {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.curAt.IsZero() || time.Since(g.curAt) > extConfMaxAge {
		c := g.conf()
		if c.base != g.cur.base || c.token != g.cur.token {
			g.list, g.listAt = nil, time.Time{}
		}
		g.cur, g.curAt = c, time.Now()
	}
	return g.cur
}

func (g *gfxService) enabled() bool { return g != nil && g.current().base != "" }

// defaultProvider: Vorgabe der Installation für Vorlagen mit Code, die in der Shell laufen könnten.
func (g *gfxService) defaultProvider() string {
	if g == nil {
		return providerBuiltin
	}
	return g.current().def
}

// extFormat wählt das Format des Dienstes zum Projekt. Andere Größen im gleichen Seitenverhältnis skaliert das Overlay.
func extFormat(rate review.Rate, width, height int) (string, error) {
	fps := ""
	switch {
	case sameRate(rate, review.Rate{Num: 25, Den: 1}):
		fps = "p25"
	case sameRate(rate, review.Rate{Num: 50, Den: 1}):
		fps = "p50"
	default:
		return "", fmt.Errorf("%w: Grafiken des Renderdienstes gibt es nur für Projekte mit 25 oder 50 Bildern/s", ErrValidation)
	}
	switch {
	case width*9 == height*16 && height > 1080:
		return "2160" + fps, nil
	case width*9 == height*16:
		return "1080" + fps, nil
	case width*16 == height*9:
		return "1080x1920" + fps, nil
	case width == height:
		return "1080x1080" + fps, nil
	}
	return "", fmt.Errorf("%w: Grafiken des Renderdienstes gibt es nur für 16:9, 9:16 und 1:1", ErrValidation)
}

// request ruft den Dienst auf; der Aufrufer schließt den Körper.
func (g *gfxService) request(ctx context.Context, method, p string, body any) (*http.Response, error) {
	c := g.current()
	if c.base == "" {
		return nil, fmt.Errorf("%w: %v nicht eingerichtet (Plätze und Anbieter → Grafik-Renderer)", ErrValidation, errGraphicsService)
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+p, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := g.http.Do(req)
	if err != nil {
		slog.Warn("newscut: Grafik-Renderdienst nicht erreichbar", "error", err)
		return nil, fmt.Errorf("%w nicht erreichbar", errGraphicsService)
	}
	if res.StatusCode/100 != 2 {
		defer res.Body.Close()
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&e)
		return nil, &gfxServiceStatus{code: res.StatusCode, msg: e.Error}
	}
	return res, nil
}

// gfxServiceStatus: ablehnende Antwort des Dienstes. Eine inhaltliche Ablehnung (400) ist ein Eingabefehler.
type gfxServiceStatus struct {
	code int
	msg  string
}

func (e *gfxServiceStatus) Error() string {
	if e.msg == "" {
		return fmt.Sprintf("%v: HTTP %d", errGraphicsService, e.code)
	}
	return fmt.Sprintf("%v: %s", errGraphicsService, e.msg)
}

func (e *gfxServiceStatus) Unwrap() []error {
	if e.code == http.StatusBadRequest {
		return []error{errGraphicsService, ErrValidation}
	}
	return []error{errGraphicsService}
}

func (g *gfxService) call(ctx context.Context, method, p string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := g.request(ctx, method, p, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, maxExtList)).Decode(out); err != nil {
		return fmt.Errorf("%w: Antwort nicht lesbar", errGraphicsService)
	}
	return nil
}

// extTemplates: Vorlagen des Dienstes (kurz zwischengespeichert: die Liste wird bei jeder Vorschau gebraucht).
func (g *gfxService) extTemplates(ctx context.Context) ([]extTemplate, error) {
	g.mu.Lock()
	if g.list != nil && time.Since(g.listAt) < extTemplateMaxAge {
		l := g.list
		g.mu.Unlock()
		return l, nil
	}
	g.mu.Unlock()
	var all []extTemplate
	if err := g.call(ctx, http.MethodGet, "/api/graphics", nil, &all); err != nil {
		return nil, err
	}
	g.mu.Lock()
	g.list, g.listAt = all, time.Now()
	g.mu.Unlock()
	return all, nil
}

// template: die Vorlage der Bibliothek (Ordnername = Verweis des Dienstes), wenn es sie im Format gibt.
func (g *gfxService) template(ctx context.Context, name, format string) (extTemplate, error) {
	all, err := g.extTemplates(ctx)
	if err != nil {
		return extTemplate{}, err
	}
	for _, t := range all {
		if t.Ref != name {
			continue
		}
		for _, f := range t.Formats {
			if f == format {
				return t, nil
			}
		}
		return extTemplate{}, fmt.Errorf("%w: Vorlage „%s“ gibt es nicht im Format %s", ErrValidation, t.Name, format)
	}
	return extTemplate{}, fmt.Errorf("%w: Vorlage %q ist beim Grafik-Renderdienst unbekannt", ErrValidation, name)
}

// withDefaults ergänzt fehlende Felder aus den Vorgaben des Schemas (auch in verschachtelten Objekten). Der Dienst nimmt Daten
// unverändert; ohne Ergänzung fehlten z. B. die Farben, wenn nur die Texte angegeben sind.
func withDefaults(schema json.RawMessage, data map[string]json.RawMessage) map[string]json.RawMessage {
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(schema, &s)
	out := map[string]json.RawMessage{}
	for k, v := range data {
		out[k] = v
	}
	for k, raw := range s.Properties {
		var p struct {
			Default    json.RawMessage            `json:"default"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		v, given := out[k]
		if !given && len(p.Default) > 0 {
			v, given = p.Default, true
			out[k] = v
		}
		if len(p.Properties) == 0 {
			continue
		}
		var sub map[string]json.RawMessage
		if given && (json.Unmarshal(v, &sub) != nil || sub == nil) {
			continue // kein Objekt angegeben: so lassen
		}
		if merged := withDefaults(raw, sub); len(merged) > 0 {
			if b, err := json.Marshal(merged); err == nil {
				out[k] = b
			}
		}
	}
	return out
}

// extSchedule: Zeitplan für den Dienst aus den Marken der Grafik („auto“ ohne Marken).
func extSchedule(g Gfx) any {
	s := map[string]any{}
	if g.Out > 0 && g.Out < g.Len {
		s["outFrame"] = g.Out
	}
	if len(g.Steps) > 0 {
		s["steps"] = g.Steps
	}
	if len(s) == 0 {
		return "auto"
	}
	return s
}

// job: was der Dienst für diese Grafik rendern soll (Daten um die Vorgaben ergänzt).
func (g *gfxService) job(ctx context.Context, gx Gfx, format string) (map[string]any, error) {
	t, err := g.template(ctx, gx.Ref, format)
	if err != nil {
		return nil, err
	}
	var data map[string]json.RawMessage
	if len(gx.Data) > 0 && json.Unmarshal(gx.Data, &data) != nil {
		return nil, fmt.Errorf("%w: Felderdaten sind kein Objekt", ErrValidation)
	}
	return map[string]any{"graphic": t.Ref, "format": format, "durationFrames": gx.Len, "schedule": extSchedule(gx),
		"data": withDefaults(t.Schema, data)}, nil
}

// preview: ein Standbild (PNG mit Alpha) der Grafik im Bild frame (ab ihrem Beginn), mit ihren Marken. „at“ geht als
// Näherung für Dienste mit, die Länge und Zeitplan in der Vorschau noch nicht kennen.
func (g *gfxService) preview(ctx context.Context, gx Gfx, format string, rate review.Rate, frame int64) ([]byte, error) {
	body, err := g.job(ctx, gx, format)
	if err != nil {
		return nil, err
	}
	frame = min(max(frame, 0), gx.Len-1)
	body["frame"] = frame
	body["at"] = frame * 1000 * rate.Den / rate.Num
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	res, err := g.request(ctx, http.MethodPost, "/api/preview", body)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxExtStill+1))
	if err != nil || len(b) > maxExtStill || !bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return nil, fmt.Errorf("%w: Standbild nicht lesbar", errGraphicsService)
	}
	return b, nil
}

var extFrameName = regexp.MustCompile(`^[0-9]{6}\.png$`)

// layer liefert die gerenderte Bildfolge der Grafik als concat-Liste. Gleiche Eingaben rendern nur einmal (auch nach Neustart).
func (g *gfxService) layer(ctx context.Context, gx Gfx, format string, rate review.Rate) (gfxLayer, error) {
	body, err := g.job(ctx, gx, format)
	if err != nil {
		return gfxLayer{}, err
	}
	key, err := json.Marshal(body)
	if err != nil {
		return gfxLayer{}, err
	}
	sum := sha256.Sum256(key)
	id := hex.EncodeToString(sum[:16])
	dir, err := filepath.Abs(filepath.Join(g.cache, id))
	if err != nil {
		return gfxLayer{}, err
	}
	list := filepath.Join(dir, "list.txt")

	g.mu.Lock()
	lock := g.running[id]
	if lock == nil {
		lock = &sync.Mutex{}
		g.running[id] = lock
	}
	g.mu.Unlock()
	lock.Lock()
	defer lock.Unlock()

	if _, err := os.Stat(list); err == nil {
		now := time.Now()
		_ = os.Chtimes(dir, now, now) // zuletzt benutzt: hält ihn im Zwischenspeicher
		return gfxLayer{List: list, At: gx.At}, nil
	}
	_ = os.RemoveAll(dir) // halber Stand eines abgebrochenen Laufs
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return gfxLayer{}, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	var job struct {
		ID string `json:"id"`
	}
	if err := g.call(ctx, http.MethodPost, "/api/renders", body, &job); err != nil {
		return gfxLayer{}, err
	}
	if !validRenderID(job.ID) {
		return gfxLayer{}, fmt.Errorf("%w: Auftragskennung ungültig", errGraphicsService)
	}
	if err := g.wait(ctx, job.ID); err != nil {
		return gfxLayer{}, err
	}
	frames, err := g.download(ctx, job.ID, dir)
	if err != nil {
		return gfxLayer{}, err
	}
	if int64(len(frames)) != gx.Len {
		return gfxLayer{}, fmt.Errorf("%w: %d statt %d Bilder geliefert", errGraphicsService, len(frames), gx.Len)
	}
	var b strings.Builder
	frameSec := float64(rate.Den) / float64(rate.Num)
	for _, f := range frames {
		fmt.Fprintf(&b, "file '%s'\nduration %.6f\n", f, frameSec)
	}
	fmt.Fprintf(&b, "file '%s'\n", frames[len(frames)-1]) // concat-Demuxer: letztes Bild noch einmal, sonst fehlt seine Dauer
	if err := os.WriteFile(list+".part", []byte(b.String()), 0o644); err != nil {
		return gfxLayer{}, err
	}
	if err := os.Rename(list+".part", list); err != nil {
		return gfxLayer{}, err
	}
	ok = true
	return gfxLayer{List: list, At: gx.At}, nil
}

func validRenderID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// wait wartet auf das Ende des Auftrags. Kurze Ausfälle des Dienstes werden überbrückt.
func (g *gfxService) wait(ctx context.Context, id string) error {
	deadline := time.Now().Add(extRenderTimeout)
	t := time.NewTicker(g.poll)
	defer t.Stop()
	for {
		var st struct {
			State string `json:"state"`
			Error string `json:"error"`
		}
		err := g.call(ctx, http.MethodGet, "/api/renders/"+id, nil, &st)
		var rejected *gfxServiceStatus
		switch {
		case errors.As(err, &rejected) && rejected.code == http.StatusNotFound:
			return fmt.Errorf("%w: Auftrag nicht mehr vorhanden", errGraphicsService)
		case err == nil && st.State == "done":
			return nil
		case err == nil && (st.State == "failed" || st.State == "cancelled"):
			if st.Error == "" {
				st.Error = st.State
			}
			return fmt.Errorf("%w: %s", errGraphicsService, st.Error)
		}
		if time.Now().After(deadline) {
			g.cancel(ctx, id)
			return fmt.Errorf("%w: Zeitlimit überschritten", errGraphicsService)
		}
		select {
		case <-ctx.Done():
			g.cancel(ctx, id)
			return ctx.Err()
		case <-t.C:
		}
	}
}

// cancel bricht den Auftrag beim Dienst ab, damit er nicht für niemanden weiterrendert; ein Fehler dabei ändert nichts.
func (g *gfxService) cancel(ctx context.Context, id string) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if res, err := g.request(ctx, http.MethodPost, "/api/renders/"+id+"/cancel", nil); err == nil {
		res.Body.Close()
	}
}

// download holt frames.tar und legt die Einzelbilder (nur „frames/NNNNNN.png“, nichts anderes) in dir ab; Rückgabe sortiert.
func (g *gfxService) download(ctx context.Context, id, dir string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, extRenderTimeout)
	defer cancel()
	res, err := g.request(ctx, http.MethodGet, "/api/renders/"+id+"/frames.tar", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	tr := tar.NewReader(io.LimitReader(res.Body, maxExtFrames+1))
	var frames []string
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: Bildfolge nicht lesbar", errGraphicsService)
		}
		name := path.Clean(h.Name)
		if h.Typeflag != tar.TypeReg || path.Base(path.Dir(name)) != "frames" || !extFrameName.MatchString(path.Base(name)) {
			continue
		}
		if total += h.Size; total > maxExtFrames {
			return nil, fmt.Errorf("%w: Bildfolge zu groß", errGraphicsService)
		}
		f := filepath.Join(dir, path.Base(name))
		w, err := os.Create(f)
		if err != nil {
			return nil, err
		}
		_, err = io.Copy(w, tr)
		if e := w.Close(); err == nil {
			err = e
		}
		if err != nil {
			return nil, fmt.Errorf("%w: Bildfolge nicht vollständig geladen", errGraphicsService)
		}
		frames = append(frames, f)
	}
	if len(frames) == 0 {
		return nil, fmt.Errorf("%w: Bildfolge leer", errGraphicsService)
	}
	// Die Namen sind nullgefüllt: lexikalisch = zeitlich. Lücken in der Folge wären ein Fehler des Dienstes.
	for i, f := range frames {
		if filepath.Base(f) != fmt.Sprintf("%06d.png", i) {
			return nil, fmt.Errorf("%w: Bildfolge unvollständig", errGraphicsService)
		}
	}
	return frames, nil
}

// prune löscht Bildfolgen, die länger nicht benutzt wurden.
func (g *gfxService) prune() {
	if g == nil || g.cache == "" {
		return
	}
	ents, err := os.ReadDir(g.cache)
	if err != nil {
		return
	}
	for _, e := range ents {
		info, err := e.Info()
		if err != nil || !e.IsDir() || time.Since(info.ModTime()) <= extCacheMaxAge {
			continue
		}
		g.mu.Lock()
		lock := g.running[e.Name()]
		if lock == nil {
			lock = &sync.Mutex{}
			g.running[e.Name()] = lock
		}
		g.mu.Unlock()
		if !lock.TryLock() {
			continue // wird gerade gerendert oder benutzt
		}
		_ = os.RemoveAll(filepath.Join(g.cache, e.Name()))
		lock.Unlock()
	}
}

// extProblems: Gründe, warum die Grafiken des Renderdienstes in diesem Projekt nicht ausgegeben werden können.
func (s *service) extProblems(d Doc, p Project) []string {
	list := s.templates()
	n := 0
	for _, gx := range d.Graphics {
		if s.providerOf(list, gx.Ref) == providerRenderer {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	if _, err := extFormat(p.Rate, p.Width, p.Height); err != nil {
		return []string{strings.TrimPrefix(err.Error(), ErrValidation.Error()+": ")}
	}
	return nil
}
