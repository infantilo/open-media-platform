package extsvc

import (
	"errors"
	"strings"
	"time"
)

// Vollmacht (Fachdienste N3): Ein Fachdienst, der im Auftrag einer Person Dinge in der Plattform anlegt (Asset registrieren, Job
// einreichen), bekommt mit jeder Anfrage des Gateways ein kurzlebiges Token (`X-OMP-Delegation`). Damit ruft er die Plattform-API
// auf, und die Plattform behandelt den Aufruf **als die Person** — mit deren Rechten. Zusätzlich gilt die Schnittmenge mit dem, was
// der Dienst im Manifest unter `delegate` beantragt hat und was die Plattform überhaupt freigibt (`Delegable`): ein Dienst kann nie
// mehr, als die Person darf, und nie mehr, als er deklariert hat. Das Token gilt zwei Minuten und nur für Aufrufe dieses Dienstes.
const (
	// HDelegation: Kopfzeile des Gateways an den Dienst mit dem Vollmacht-Token.
	HDelegation = "X-OMP-Delegation"
	// DelegationPrefix: Anfang des Tokens (`s1.<art>.…`); die Plattform erkennt Vollmachten daran.
	DelegationPrefix = "s1." + kindDelegation + "."

	kindDelegation = "deleg"
	delegationTTL  = 2 * time.Minute

	// TicketTTL: Laufzeit einer Vollmachtskarte. Eine Ausgabe (Rendern) dauert länger als zwei Minuten; die Karte erlaubt **genau einen**
	// Aufruf, den Dienst und Person vorher vereinbart haben (`ResultTicketCall`), und sonst nichts.
	TicketTTL = 12 * time.Hour
	// ResultTicketCall: der einzige Aufruf, den eine Ergebniskarte erlaubt.
	ResultTicketCall = "POST /api/v1/material/results"
)

// DelegateRule ist eine Plattform-Route, die der Dienst im Namen der Person aufrufen darf. Muster wie bei Routen des Manifests
// (`{x}` = ein Segment); ein abschließendes `/**` steht für beliebig viele weitere Segmente.
type DelegateRule struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

// delegable ist die Liste der Plattform-Routen, die überhaupt in fremdem Namen aufgerufen werden dürfen — bewusst klein und nur
// für die Ein- und Ausgabe von Material: nie Anmeldung, Nutzer, Rechte, Einstellungen, Nodes oder Workflows.
var delegable = []DelegateRule{
	{"GET", "/api/v1/material/**"},
	{"GET", "/api/v1/assets/{id}"},
	{"POST", "/api/v1/assets"},
	{"POST", "/api/v1/review/register"},
	{"POST", "/api/v1/material/results"},
	{"POST", "/api/v1/material/result-tickets"},
	{"GET", "/api/v1/jobs/{id}"},
	{"POST", "/api/v1/jobs"},
	{"DELETE", "/api/v1/jobs/{id}"},
}

// Delegable: gibt die Plattform diese Route für Vollmachten frei?
func Delegable(method, path string) bool {
	for _, r := range delegable {
		if r.Method == method && matchDelegate(r.Path, path) {
			return true
		}
	}
	return false
}

// matchDelegate: wie matchPath, mit `/**` am Ende des Musters.
func matchDelegate(pattern, path string) bool {
	if prefix, ok := strings.CutSuffix(pattern, "/**"); ok {
		return path == prefix || (strings.HasPrefix(path, prefix+"/") && !strings.Contains(path, ".."))
	}
	return matchPath(pattern, path)
}

type delegationClaim struct {
	Svc  string `json:"s"`
	User string `json:"u"`
	// Only: bei einer Vollmachtskarte der einzige erlaubte Aufruf („METHODE /pfad“); leer bei der gewöhnlichen Vollmacht.
	Only string `json:"o,omitempty"`
}

// IssueResultTicket stellt für `service` im Namen von `user` eine Ergebniskarte aus: ein langlebiges Token, das nur
// `POST /api/v1/material/results` öffnet. So kann ein Dienst ein Ergebnis noch anmelden, wenn seine Arbeit (Rendern) die zwei Minuten
// der Vollmacht überdauert — ohne dass er dafür mehr bekommt. Der Dienst muss den Aufruf im Manifest beantragt haben.
func (m *Module) IssueResultTicket(service, user string) (string, error) {
	mf, ok := m.manifestOf(service)
	if m.S.Tokens == nil || !ok || user == "" {
		return "", ErrNotDelegated
	}
	asked := false
	for _, r := range mf.Delegate {
		if r.Method+" "+r.Path == ResultTicketCall {
			asked = true
		}
	}
	if !asked {
		return "", ErrNotDelegated
	}
	return m.S.Tokens.IssueScoped(kindDelegation, delegationClaim{Svc: service, User: user, Only: ResultTicketCall}, TicketTTL)
}

// issueDelegation: Token für `user`, nur wenn der Dienst Vollmachten beantragt hat.
func (m *Module) issueDelegation(mf Manifest, user string) string {
	if m.S.Tokens == nil || user == "" || len(mf.Delegate) == 0 {
		return ""
	}
	tok, err := m.S.Tokens.IssueScoped(kindDelegation, delegationClaim{Svc: mf.Name, User: user}, delegationTTL)
	if err != nil {
		return ""
	}
	return tok
}

// ErrNotDelegated: das Token ist keine gültige Vollmacht für diesen Aufruf.
var ErrNotDelegated = errors.New("Vollmacht ungültig oder für diesen Aufruf nicht vorgesehen")

// ResolveDelegation prüft ein Vollmacht-Token für den Aufruf `method path` und liefert Person und Dienst. Der Aufruf muss in der
// Liste des Dienstes stehen **und** von der Plattform freigegeben sein.
func (m *Module) ResolveDelegation(token, method, path string) (user, service string, err error) {
	if m.S.Tokens == nil {
		return "", "", ErrNotDelegated
	}
	var c delegationClaim
	if m.S.Tokens.VerifyScoped(kindDelegation, token, &c) != nil || c.User == "" || c.Svc == "" {
		return "", "", ErrNotDelegated
	}
	mf, ok := m.manifestOf(c.Svc)
	if !ok || !Delegable(method, path) || (c.Only != "" && c.Only != method+" "+path) {
		return "", "", ErrNotDelegated
	}
	for _, r := range mf.Delegate {
		if r.Method == method && matchDelegate(r.Path, path) {
			return c.User, c.Svc, nil
		}
	}
	return "", "", ErrNotDelegated
}

// validateDelegate: jede beantragte Route muss die Plattform freigeben (Schutz vor Manifesten, die mehr wollen).
func validateDelegate(rules []DelegateRule) error {
	for _, r := range rules {
		if !methods[r.Method] || !strings.HasPrefix(r.Path, "/api/") || strings.Contains(r.Path, "..") {
			return errors.New("Vollmacht " + r.Method + " " + r.Path + " ungültig")
		}
		ok := false
		for _, d := range delegable {
			if d.Method == r.Method && d.Path == r.Path {
				ok = true
			}
		}
		if !ok {
			return errors.New("Vollmacht " + r.Method + " " + r.Path + " wird von der Plattform nicht freigegeben")
		}
	}
	return nil
}
