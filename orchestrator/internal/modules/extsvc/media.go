package extsvc

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Tokens: eng begrenzte, kurzlebige Tokens (implementiert von auth.Service).
type Tokens interface {
	IssueScoped(kind string, payload any, ttl time.Duration) (string, error)
	VerifyScoped(kind, token string, out any) error
}

// Signierte Medien-URLs (Fachdienste N2): ein `<video>`- oder `<img>`-Element kann keinen Authorization-Header senden. Statt eines
// Anmeldetokens in der Adresse (der überall in Protokollen und im Verlauf landet) stellt das Gateway auf Anfrage einer angemeldeten
// Person eine Adresse aus, die **genau eine** Lese-Route des Dienstes für kurze Zeit öffnet.
const (
	kindMediaURL    = "media"
	defaultMediaTTL = 5 * time.Minute
	maxMediaTTL     = time.Hour
)

type mediaClaim struct {
	Svc  string `json:"s"`
	Path string `json:"p"` // Pfad mit Abfrage, relativ zum Dienst
	identity
}

type mediaURLRequest struct {
	Path       string `json:"path"`
	TTLSeconds int    `json:"ttlSeconds,omitempty"`
}

// mediaURL: `POST /api/v1/ext/{svc}/_media-url` `{"path":"/media/x/1","ttlSeconds":300}` → `{"url","expiresAt"}`. Die Person braucht das
// Funktionsrecht der Route; die Route muss eine GET-Route des Manifests sein.
func (m *Module) mediaURL(w http.ResponseWriter, r *http.Request) {
	if m.S.Tokens == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "signierte Adressen sind nicht eingerichtet"})
		return
	}
	name := r.PathValue("svc")
	mf, ok := m.manifestOf(name)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unbekannter Dienst"})
		return
	}
	var in mediaURLRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || !strings.HasPrefix(in.Path, "/") || strings.Contains(in.Path, "..") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "path fehlt oder ist ungültig"})
		return
	}
	pathOnly, _, _ := strings.Cut(in.Path, "?")
	route, ok := mf.Route(http.MethodGet, pathOnly)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unbekannte Route"})
		return
	}
	if !m.can(r, route.Features) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "Funktionsrecht fehlt"})
		return
	}
	ttl := defaultMediaTTL
	if in.TTLSeconds > 0 {
		ttl = min(time.Duration(in.TTLSeconds)*time.Second, maxMediaTTL)
	}
	// Der Dienst bekommt später die Rechte, die die Person jetzt hat — nur die der Route zählen für die Prüfung beim Abruf.
	id := m.identityOf(r, mf)
	tok, err := m.S.Tokens.IssueScoped(kindMediaURL, mediaClaim{Svc: name, Path: in.Path, identity: id}, ttl)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Adresse nicht ausstellbar"})
		return
	}
	last := pathOnly[strings.LastIndex(pathOnly, "/")+1:]
	if last == "" {
		last = "media"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"url":       "/api/v1/ext/" + name + "/_m/" + tok + "/" + last,
		"expiresAt": m.now().Add(ttl).UTC().Format(time.RFC3339),
	})
}

// serveMedia: `GET /api/v1/ext/{svc}/_m/{token}/{name}` ohne Anmeldung — der Besitz der Adresse ist die Berechtigung. Gilt nur für
// die im Token stehende Route; Teilabrufe (Range) laufen durch. Das Funktionsrecht der Route wird gegen die Rechte geprüft, die
// beim Ausstellen galten.
func (m *Module) serveMedia(w http.ResponseWriter, r *http.Request) {
	if m.S.Tokens == nil {
		http.NotFound(w, r)
		return
	}
	name := r.PathValue("svc")
	var c mediaClaim
	if err := m.S.Tokens.VerifyScoped(kindMediaURL, r.PathValue("token"), &c); err != nil || c.Svc != name {
		http.Error(w, "Adresse ungültig oder abgelaufen", http.StatusForbidden)
		return
	}
	mf, ok := m.manifestOf(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	pathOnly, query, _ := strings.Cut(c.Path, "?")
	route, ok := mf.Route(http.MethodGet, pathOnly)
	if !ok || !anyOf(route.Features, c.Features) {
		http.Error(w, "Adresse ungültig oder abgelaufen", http.StatusForbidden)
		return
	}
	l, ok := m.pick(name)
	if !ok {
		http.Error(w, "Dienst läuft nicht", http.StatusServiceUnavailable)
		return
	}
	// Abfrage und Pfad stammen aus dem Token, nicht aus der Anfrage; nur Range & Co. kommen vom Client
	r2 := r.Clone(r.Context())
	r2.URL.RawQuery = query
	w.Header().Set("Referrer-Policy", "no-referrer")
	m.forward(w, r2, l, route, pathOnly, c.identity)
}

func anyOf(need, have []string) bool {
	for _, n := range need {
		for _, h := range have {
			if n == h {
				return true
			}
		}
	}
	return false
}
