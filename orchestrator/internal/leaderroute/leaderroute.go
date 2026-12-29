// Package leaderroute legt fest, welches Cluster-Mitglied eine Route ausführt (Kap. 149). Teile des Steuerungszustands
// leben nur im Speicher eines Mitglieds, deshalb handelt der Leader. Die Klasse steht in der Routentabelle
// (cmd/routetable), damit jede neue Route bewusst eingeordnet wird.
package leaderroute

import "strings"

const (
	// Member: meint ausdrücklich das angesprochene Mitglied.
	Member = "member"
	// Leader: wird an den Leader weitergeleitet (Vorgabe für /api/v1/). Ohne Leader antworten lesende Aufrufe lokal
	// mit dem Hinweis „möglicherweise veraltet“, ändernde mit 503.
	Leader = "leader"
	// LeaderOrLocal: wie Leader, ohne Leader aber lokal — sonst könnte sich während eines Ausfalls niemand anmelden
	// (etwa für den Notausgang).
	LeaderOrLocal = "leader-or-local"
)

// memberExact: genau diese Pfade.
var memberExact = map[string]bool{
	"/api/v1/version":                true,
	"/api/v1/info":                   true,
	"/api/v1/errorcodes":             true,
	"/api/v1/cluster/status":         true, // Sicht dieses Mitglieds
	"/api/v1/cluster/emergency-solo": true, // Notausgang für genau dieses Mitglied
	"/api/v1/ui-origin":              true, // zweiter Ursprung dieses Mitglieds
}

// memberPrefix: ganze Bäume.
var memberPrefix = []string{
	"/api/v1/internal/",     // Mitglieder untereinander (rollierendes Update)
	"/api/v1/host-updates/", // Paketdatei liegt auf dem Mitglied, das die Adresse genannt hat
	"/api/v1/host-catalog/", // ebenso
}

var localFallback = map[string]bool{
	"/api/v1/auth/login":         true,
	"/api/v1/auth/logout":        true,
	"/api/v1/auth/session":       true,
	"/api/v1/auth/support-login": true,
}

// Class liefert die Klasse einer Route bzw. Anfrage. path darf ein Muster mit {platzhaltern} oder ein echter Pfad sein.
func Class(method, path string) string {
	if !strings.HasPrefix(path, "/api/v1/") || memberExact[path] {
		return Member // Oberfläche, /healthz, /metrics
	}
	for _, p := range memberPrefix {
		if strings.HasPrefix(path, p) {
			return Member
		}
	}
	// Die Freigabe für eine isolierte Node-Oberfläche liegt im Speicher des Mitglieds, das die Oberfläche ausliefert.
	if strings.HasPrefix(path, "/api/v1/nodes/") && strings.HasSuffix(path, "/ui-grant") {
		return Member
	}
	if localFallback[path] {
		return LeaderOrLocal
	}
	return Leader
}
