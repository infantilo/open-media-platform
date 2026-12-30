package federation

import (
	"slices"
	"time"
)

// State ist der Zustand einer Buchung. Er wird aus beiden Dokumenten berechnet, nie übertragen.
type State string

const (
	StateRequested State = "requested"
	StateAccepted  State = "accepted"
	StateReady     State = "ready"
	StateRunning   State = "running"
	StateEnded     State = "ended"
	StateRejected  State = "rejected"
	StateCancelled State = "cancelled"
	StateDisturbed State = "disturbed"
)

type Status struct {
	State State `json:"state"`
	// Diverged: die Enden widersprechen sich; jede Seite steuert nur ihr Ende, nichts wird automatisch „geheilt“.
	Diverged bool `json:"diverged,omitempty"`
	// Overrun: das Buchungsende ist erreicht, das Signal läuft noch (Nachlauf).
	Overrun bool `json:"overrun,omitempty"`
}

// Compute bestimmt den Zustand. `decision`, `sender` und `receiver` dürfen fehlen.
func Compute(b Booking, decision *Decision, sender, receiver *LinkEnd, now time.Time) Status {
	st := func(e *LinkEnd) string {
		if e == nil {
			return ""
		}
		return e.State
	}
	s, r := st(sender), st(receiver)
	running := s == EndRunning || r == EndRunning
	ended := s == EndEnded || r == EndEnded
	over := !b.To.IsZero() && !now.Before(b.To)
	switch {
	case b.Cancelled:
		return Status{State: StateCancelled, Diverged: running}
	case decision != nil && !decision.Accepted:
		return Status{State: StateRejected, Diverged: running}
	case ended:
		return Status{State: StateEnded, Diverged: running}
	case over && !running:
		return Status{State: StateEnded}
	case decision == nil:
		return Status{State: StateRequested, Diverged: running}
	case s == EndFault || r == EndFault:
		return Status{State: StateDisturbed, Overrun: over}
	case r == EndRunning:
		return Status{State: StateRunning, Overrun: over}
	case s == EndRunning || (s == EndReady && r == EndReady):
		return Status{State: StateReady, Overrun: over}
	}
	return Status{State: StateAccepted}
}

// Verdict beurteilt ein eingehendes Dokument gegen das, was über den Partner bekannt ist.
type Verdict string

const (
	VerdictOK           Verdict = "ok"
	VerdictIncompatible Verdict = "incompatible" // andere Hauptversion: Laufendes bleibt, Neues ist gesperrt
	VerdictOwnID        Verdict = "own-id"       // der Partner trägt unsere Kennung: geklonte Anlage
	VerdictWrongSite    Verdict = "wrong-site"   // andere Kennung als gekoppelt
	VerdictCloned       Verdict = "cloned"       // zwei Anlagen mit derselben Kennung melden sich abwechselnd
	VerdictRestored     Verdict = "restored"     // Stand ist älter als bekannt: nichts beenden, Verwaltung bestätigt
)

// Peer ist der gemerkte Stand eines Partners.
type Peer struct {
	SiteID    string
	Epoch     string
	OldEpochs []string
	Revision  uint64
}

// Judge prüft ein Dokument. Nur bei VerdictOK darf der gemerkte Stand fortgeschrieben werden (Next).
func Judge(own string, p Peer, d Document) Verdict {
	switch {
	case d.Site.ID == own:
		return VerdictOwnID
	case p.SiteID != "" && d.Site.ID != p.SiteID:
		return VerdictWrongSite
	case d.Contract.Major != ContractMajor:
		return VerdictIncompatible
	case p.Epoch == "":
		return VerdictOK
	case d.Site.Epoch != p.Epoch && slices.Contains(p.OldEpochs, d.Site.Epoch):
		return VerdictCloned
	case d.Site.Epoch != p.Epoch || d.Revision < p.Revision:
		return VerdictRestored
	}
	return VerdictOK
}

// Next schreibt den gemerkten Stand fort; nach VerdictRestored nur auf Bestätigung der Verwaltung aufrufen.
func Next(p Peer, d Document) Peer {
	if p.Epoch != "" && p.Epoch != d.Site.Epoch {
		p.OldEpochs = append(p.OldEpochs, p.Epoch)
		if len(p.OldEpochs) > 8 {
			p.OldEpochs = p.OldEpochs[len(p.OldEpochs)-8:]
		}
	}
	p.SiteID, p.Epoch, p.Revision = d.Site.ID, d.Site.Epoch, d.Revision
	return p
}
