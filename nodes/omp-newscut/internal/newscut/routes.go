package newscut

import (
	"net/http"
	"strings"
)

// RouteInfo ist eine eingehängte Route, wie das Manifest sie braucht.
type RouteInfo struct {
	Method   string
	Path     string
	Features []string
	MaxBody  int64
}

// MuxRoutes hängt Routen in einen ServeMux und merkt sie sich fürs Manifest — Routen und Manifest können so nicht auseinanderlaufen.
// Jeder Handler bekommt die Vollmacht der Person aus der Kopfzeile des Gateways im Kontext.
type MuxRoutes struct {
	Mux    *http.ServeMux
	Routes []RouteInfo
}

func (m *MuxRoutes) Handle(pattern string, a auth, h http.HandlerFunc) {
	method, path, _ := strings.Cut(pattern, " ")
	m.Routes = append(m.Routes, RouteInfo{Method: method, Path: path, Features: a.features, MaxBody: a.maxBody})
	m.Mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if tok := r.Header.Get(HDelegation); tok != "" {
			r = r.WithContext(WithDelegation(r.Context(), tok))
		}
		h(w, r)
	})
}

// Features: die Funktionsrechte des Dienstes (Namen bleiben `newscut.*`, damit vergebene Rechte weiter gelten).
func Features() []FeatureInfo {
	return []FeatureInfo{
		{ID: "newscut.view", De: "News Cut ansehen", En: "View news cut"},
		{ID: "newscut.edit", De: "Schneiden", En: "Edit cuts"},
		{ID: "newscut.render", De: "Ausgeben (rendern, Export)", En: "Render and export"},
		{ID: "newscut.admin", De: "Daten übernehmen (Umzug)", En: "Import data (migration)"},
	}
}

type FeatureInfo struct{ ID, De, En string }
