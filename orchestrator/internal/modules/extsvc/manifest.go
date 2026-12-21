package extsvc

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

// Manifest beschreibt einen Dienst, der in einem Node läuft (`GET <node>/service.json`): was das Gateway über ihn
// wissen muss. Alles, was nicht im Manifest steht, ist verboten (Routen ohne Eintrag antworten mit 404).
type Manifest struct {
	// Name ist eindeutig und stabil (`/api/v1/ext/<Name>/…`).
	Name string `json:"name"`
	// Kind: Diensttyp (Vertrag, z. B. "intercom"); die Rollen der Routen (`RouteDef.Role`) folgen diesem Vertrag
	// (contracts.go). Ohne Typ: Dienst ohne Vertrag.
	Kind    string `json:"kind,omitempty"`
	Version int    `json:"version"`
	// Base: Pfadpräfix der Dienst-Routen am Node (z. B. "/service").
	Base string `json:"base"`
	// Features: Funktionsrechte des Dienstes; sie erscheinen im Rechte-Katalog wie die eines Moduls.
	Features []module.FeatureDef `json:"features,omitempty"`
	Routes   []RouteDef          `json:"routes"`
	UI       []module.UITab      `json:"ui,omitempty"`
	Tiles    []module.UITile     `json:"tiles,omitempty"`
	// Metrics: Pfad (relativ zu Base) mit Metriken im Prometheus-Textformat.
	Metrics string `json:"metrics,omitempty"`
	// Import: Altdaten aus dem Einstellungsspeicher, die der Dienst einmalig übernimmt.
	Import *ImportDef `json:"import,omitempty"`
	// Backup: Pfad (relativ zu Base), unter dem der Dienst seinen Stand als Sicherungskopie liefert. Das Gateway legt sie in
	// der Datenbank ab (Datensicherung des Orchestrators) und spielt sie über `Import.Path` ein, wenn der Dienst leer startet.
	Backup string `json:"backup,omitempty"`
	// Delegate: Plattform-Routen, die der Dienst im Namen der Person aufrufen will (Vollmacht, s. delegation.go). Nur Routen aus
	// der Freigabeliste der Plattform sind zulässig; ohne Eintrag bekommt der Dienst keine Vollmacht.
	Delegate []DelegateRule `json:"delegate,omitempty"`
}

// RouteDef ist eine erlaubte Route: Methode, Pfad relativ zum Dienst (`{name}` = ein Segment) und die Funktionsrechte, von
// denen **eines** genügt. Ohne Rechte ist eine Route ungültig (nie offen).
type RouteDef struct {
	Method   string   `json:"method"`
	Path     string   `json:"path"`
	Features []string `json:"features"`
	// Role: Rolle im Vertrag des Diensttyps (z. B. "panels"); Clients finden die Route über Typ und Rolle.
	Role string `json:"role,omitempty"`
	// MaxBody: größter Anfragekörper in Bytes bei POST/PUT/PATCH. 0 = 1 MiB (gepuffert, Standard); größer = der Körper wird zum
	// Dienst durchgereicht (Uploads wie Sprecheraufnahmen), höchstens MaxStreamBody. Bei GET: -1 = Antwort ohne Zeitgrenze streamen.
	MaxBody int64 `json:"maxBody,omitempty"`
}

// MaxStreamBody ist die Obergrenze für `RouteDef.MaxBody` (2 GiB).
const MaxStreamBody int64 = 2 << 30

// ImportDef: `SettingsKey` im Einstellungsspeicher wird einmal per POST an `Path` des Dienstes gegeben, sobald der Dienst
// `Importable` meldet (seine Konfiguration ist leer).
type ImportDef struct {
	SettingsKey string `json:"settings_key"`
	Path        string `json:"path"`
	Importable  bool   `json:"importable"`
}

var (
	nameRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	featureRe = regexp.MustCompile(`^[a-z0-9._-]+$`)
)

var methods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}

// Validate prüft ein Manifest streng: ein fehlerhaftes wird nicht übernommen.
func (m Manifest) Validate() error {
	if !nameRe.MatchString(m.Name) {
		return fmt.Errorf("Name %q ungültig", m.Name)
	}
	if !strings.HasPrefix(m.Base, "/") || strings.Contains(m.Base, "..") || strings.Contains(m.Base, "?") {
		return fmt.Errorf("Base %q ungültig", m.Base)
	}
	declared := map[string]bool{}
	for _, f := range m.Features {
		if !featureRe.MatchString(f.ID) {
			return fmt.Errorf("Funktionsrecht %q ungültig", f.ID)
		}
		// Rechte tragen den Dienstnamen oder (Plätze) den Diensttyp: `<typ>.use` gilt für jeden Anbieter des Typs.
		if !strings.HasPrefix(f.ID, m.Name+".") && !(m.Kind != "" && strings.HasPrefix(f.ID, m.Kind+".")) {
			return fmt.Errorf("Funktionsrecht %q muss mit %q beginnen", f.ID, m.Name+".")
		}
		declared[f.ID] = true
	}
	for _, r := range m.Routes {
		if !methods[r.Method] {
			return fmt.Errorf("Route %s %s: Methode unbekannt", r.Method, r.Path)
		}
		if !strings.HasPrefix(r.Path, "/") || strings.Contains(strings.Replace(r.Path, "...}", "}", 1), "..") || strings.Contains(r.Path, "?") {
			return fmt.Errorf("Route %s %s: Pfad ungültig", r.Method, r.Path)
		}
		if len(r.Features) == 0 {
			return fmt.Errorf("Route %s %s: ohne Funktionsrecht", r.Method, r.Path)
		}
		if r.MaxBody > MaxStreamBody || (r.MaxBody < 0 && r.Method != "GET") || (r.MaxBody > 0 && r.Method == "GET") {
			return fmt.Errorf("Route %s %s: maxBody %d ungültig", r.Method, r.Path, r.MaxBody)
		}
		for _, f := range r.Features {
			if !declared[f] {
				return fmt.Errorf("Route %s %s: Funktionsrecht %q nicht deklariert", r.Method, r.Path, f)
			}
		}
	}
	for _, t := range m.UI {
		if t.Element == "" || !validBundle(t.Bundle) {
			return fmt.Errorf("UI-Tab %q ohne Element/gültiges Bundle", t.ID)
		}
	}
	for _, t := range m.Tiles {
		if t.Element == "" || !validBundle(t.Bundle) {
			return fmt.Errorf("Kachel %q ohne Element/gültiges Bundle", t.ID)
		}
	}
	if err := m.CheckContract(); err != nil {
		return err
	}
	if m.Metrics != "" && !strings.HasPrefix(m.Metrics, "/") {
		return fmt.Errorf("Metrikpfad %q ungültig", m.Metrics)
	}
	if m.Import != nil && (m.Import.SettingsKey == "" || !strings.HasPrefix(m.Import.Path, "/")) {
		return fmt.Errorf("Import unvollständig")
	}
	if err := validateDelegate(m.Delegate); err != nil {
		return err
	}
	if m.Backup != "" && !strings.HasPrefix(m.Backup, "/") {
		return fmt.Errorf("Sicherungspfad %q ungültig", m.Backup)
	}
	return nil
}

// validBundle: ein Pfad der Plattform (`/dist/…`) oder, ohne führenden Schrägstrich, eine Datei, die der Dienst selbst
// ausliefert (`admin.js` → `/api/v1/ext/<name>/_ui/admin.js`).
func validBundle(b string) bool {
	if b == "" || strings.Contains(b, "..") || strings.Contains(b, "?") || strings.Contains(b, "//") || strings.Contains(b, "\\") {
		return false
	}
	return true
}

// BundleURL macht aus dem Bundle-Eintrag die URL, die der Browser lädt.
func (m Manifest) BundleURL(b string) string {
	if strings.HasPrefix(b, "/") {
		return b
	}
	return "/api/v1/ext/" + m.Name + "/_ui/" + b
}

// match prüft, ob `path` zur Muster-Route passt (`{x}` = genau ein nicht leeres Segment).
func matchPath(pattern, path string) bool {
	ps := strings.Split(strings.Trim(pattern, "/"), "/")
	xs := strings.Split(strings.Trim(path, "/"), "/")
	// Letztes Segment `{name...}`: steht für ein oder mehrere weitere Segmente (Dateipfade unterhalb einer Route).
	if last := ps[len(ps)-1]; strings.HasPrefix(last, "{") && strings.HasSuffix(last, "...}") {
		if len(xs) < len(ps) || strings.Contains(path, "..") {
			return false
		}
		for _, x := range xs[len(ps)-1:] {
			if x == "" {
				return false
			}
		}
		ps, xs = ps[:len(ps)-1], xs[:len(ps)-1]
	}
	if len(ps) != len(xs) {
		return false
	}
	for i := range ps {
		if strings.HasPrefix(ps[i], "{") && strings.HasSuffix(ps[i], "}") {
			if xs[i] == "" {
				return false
			}
			continue
		}
		if ps[i] != xs[i] {
			return false
		}
	}
	return true
}

// Route sucht die Route für Methode und Pfad (relativ zum Dienst).
func (m Manifest) Route(method, path string) (RouteDef, bool) {
	for _, r := range m.Routes {
		if r.Method == method && matchPath(r.Path, path) {
			return r, true
		}
	}
	return RouteDef{}, false
}
