// Vormerkungen: eine gerade gestartete Instanz taucht erst nach Sekunden in der Telemetrie auf. Bis dahin sähe jede
// weitere Platzwahl den Host so leer wie zuvor und legte mehrere Starts auf denselben Rechner. Der Launcher meldet
// deshalb jeden Remote-Start hier an; der Bedarf laut Verbrauchsprofil zählt mit, bis die Messung ihn selbst enthält.
package placement

import (
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/profiles"
)

const (
	reservationTTL = 60 * time.Second
	// reservationSettle: so lange nach dem Start ist die erste Messung noch kein Dauerwert (Anlaufphase).
	reservationSettle = 15 * time.Second
)

type reservation struct {
	hostID, nodeType string
	at               time.Time
}

// Reserve merkt den Start von instanceID (Typ nodeType) auf hostID vor.
func (e *Engine) Reserve(hostID, nodeType, instanceID string) {
	if hostID == "" || instanceID == "" {
		return
	}
	e.resMu.Lock()
	defer e.resMu.Unlock()
	if e.reservations == nil {
		e.reservations = map[string]reservation{}
	}
	e.reservations[instanceID] = reservation{hostID: hostID, nodeType: nodeType, at: time.Now()}
}

// Release hebt die Vormerkung auf (Start gescheitert oder Instanz wieder beendet).
func (e *Engine) Release(instanceID string) {
	e.resMu.Lock()
	defer e.resMu.Unlock()
	delete(e.reservations, instanceID)
}

// reservedLoad summiert die noch nicht in der Messung m enthaltenen Vormerkungen für hostID.
func (e *Engine) reservedLoad(hostID string, m hosts.Metrics) profiles.Snapshot {
	e.resMu.Lock()
	var open []string
	for id, r := range e.reservations {
		age := time.Since(r.at)
		if age >= reservationTTL {
			delete(e.reservations, id)
			continue
		}
		if r.hostID != hostID {
			continue
		}
		if age >= reservationSettle && hasInstance(m, id) {
			delete(e.reservations, id)
			continue
		}
		open = append(open, r.nodeType)
	}
	e.resMu.Unlock()
	var sum profiles.Snapshot
	for _, t := range open {
		if p, ok := e.lookupProfile(t, hostID); ok {
			sum = addLoad(sum, p)
		}
	}
	return sum
}

func hasInstance(m hosts.Metrics, id string) bool {
	for _, i := range m.Instances {
		if i.InstanceID == id {
			return true
		}
	}
	return false
}
