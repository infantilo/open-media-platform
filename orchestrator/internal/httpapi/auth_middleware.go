package httpapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/supportaccess"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/consoles"
)

// AuthService authentifiziert Bearer-Tokens und meldet den Bootstrap-
// Zustand (implementiert von *auth.Service, UMSETZUNG.md D3 Teil 2).
type AuthService interface {
	UserCount(ctx context.Context) (int, error)
	Authenticate(ctx context.Context, token string) (auth.Principal, error)
	Login(ctx context.Context, username, password string) (token string, expiresAt time.Time, err error)
	// orgID leer = Default-Organisation (Kapitel 21 B14, Nachtrag 283).
	CreateUser(ctx context.Context, username, password, orgID string) (auth.User, error)
	ListUsers(ctx context.Context) ([]auth.User, error)
	DeleteUser(ctx context.Context, username string) error
	SetPassword(ctx context.Context, username, password string) error
	// UpdateUserOrg (Kapitel 21 B14 UI-Anbindung, Nachtrag 284) — s.
	// handleUpdateUserOrg.
	UpdateUserOrg(ctx context.Context, username, orgID string) error
	// RevokeSessions (Sicherheits-Härtung 2026-08-10, ARCHITECTURE.md
	// §20.4) — s. handleRevokeSessions.
	RevokeSessions(ctx context.Context, username string) error
	// IssueServiceToken (ARCHITECTURE.md §24.1, UMSETZUNG.md C16) — s.
	// handleIssueServiceToken.
	IssueServiceToken(instanceID string) (token string, expiresAt time.Time, err error)
}

// AuthzChecker prüft Rollenbindungen (implementiert von *authz.Store).
type AuthzChecker interface {
	Check(subject, nodeID string, minVerb authz.Verb) (bool, error)
	// CheckWorkflow (Kapitel 12 Teil 4, §12.3e) prüft eine Workflow-
	// gescopte Bindung — role ist ein Rollenname aus
	// workflows.Definition.Roles, keine Instanz-ID.
	CheckWorkflow(subject, workflowID, role string, minVerb authz.Verb) (bool, error)
	Load() ([]authz.Binding, error)
	Create(subject, workflowID, nodeID string, verb authz.Verb) (authz.Binding, error)
	// CreateGroupBinding (Nutzerauftrag 2026-09-24: gruppenbasierte
	// Rechteverwaltung) — s. authz.Store.CreateGroupBinding-Doku.
	CreateGroupBinding(groupID, workflowID, nodeID string, verb authz.Verb) (authz.Binding, error)
	Delete(id string) error
	// DeleteBySubject (Nutzerfund 2026-09-24) — s.
	// authz.Store.DeleteBySubject-Doku, aufgerufen von handleDeleteUser.
	DeleteBySubject(username string) error
}

// WorkflowRoleFinder löst auf, ob ein Node aktuell eine Rolle in einem
// Workflow erfüllt (implementiert von *workflows.Service, Kapitel 12
// Teil 4) — für requireVerbOnNode, um eine konkrete Node-ID auf einen
// stabilen (Workflow, Rolle)-Wirkungsbereich abzubilden.
type WorkflowRoleFinder interface {
	FindRoleForNode(nodeID string) (workflowID, workflowName, role string, ok bool)
}

// AuditLogger protokolliert schreibende Zugriffe (implementiert von
// *audit.Store) — best-effort, kein Fehler-Rückgabewert (s.
// audit.Store.Log).
type AuditLogger interface {
	Log(username, method, path, nodeID string, status int)
}

// LoginRateLimiter drosselt Login-Versuche pro Nutzername (implementiert
// von *auth.LoginLockout, Sicherheits-Härtung 2026-08-10,
// ARCHITECTURE.md §20.4) — s. handleLogin.
type LoginRateLimiter interface {
	Locked(username string) bool
	RecordFailure(username string)
	RecordSuccess(username string)
}

type principalContextKey struct{}

// withPrincipal legt den Nutzer im Kontext ab — für die eigenen Handler und (als Nutzername) für Module.
func contextWithPrincipal(ctx context.Context, p auth.Principal) context.Context {
	ctx = module.WithUser(context.WithValue(ctx, principalContextKey{}, p), p.Username)
	if p.Via != "" {
		ctx = module.WithVia(ctx, p.Via)
	}
	return ctx
}

// principalFromContext liefert den authentifizierten Nutzer, den eine
// der Middleware-Funktionen unten im Erfolgsfall im Request-Kontext
// abgelegt hat. ok=false im Bootstrap-Modus (noch kein Nutzer angelegt,
// s. authGate.authenticate) — Handler behandeln das wie "kein
// spezifischer Nutzer", nicht wie einen Fehler.
func principalFromContext(r *http.Request) (auth.Principal, bool) {
	p, ok := r.Context().Value(principalContextKey{}).(auth.Principal)
	return p, ok
}

// authGate bündelt Authentifizierung, Rollenprüfung und Audit-Logging
// für die HTTP-Handler dieses Pakets.
type authGate struct {
	auth      AuthService
	authz     AuthzChecker
	audit     AuditLogger
	nodes     NodeLister
	workflows WorkflowRoleFinder // Kapitel 12 Teil 4 — darf nil sein (Tests)
	layouts   LayoutStore        // Panel-Freigaben (xy-panel-grants) — darf nil sein (Tests)
	// Bootstrap-Modus (noch kein Nutzer): s. bootstrapAllowed.
	bootstrapOpen  bool
	bootstrapToken string
	// support prüft Support-Zugänge (nur lesend, befristet); nil = ohne Support-Zugang.
	support SupportVerifier
	// delegation prüft Vollmachten von Fachdiensten (Kap. „Austauschbare Fachdienste“, N3); nil = keine Vollmachten.
	delegation DelegationResolver
}

// DelegationResolver prüft ein Vollmacht-Token für einen bestimmten Aufruf (implementiert von *extsvc.Module).
type DelegationResolver interface {
	ResolveDelegation(token, method, path string) (user, service string, err error)
}

// delegationPrefix: Anfang eines Vollmacht-Tokens (`extsvc.DelegationPrefix`, vom Test geprüft).
const delegationPrefix = "s1.deleg."

// principalLookup: optionale Fähigkeit des AuthService, den Principal eines Kontos zu liefern (auth.Service.PrincipalFor).
type principalLookup interface {
	PrincipalFor(ctx context.Context, username string) (auth.Principal, error)
}

// bootstrapAllowed: darf diese Anfrage im Bootstrap-Modus (noch kein Nutzer angelegt) ohne Anmeldung arbeiten?
// Audit 2026-10-23 H2: vorher war dann die ganze API für jeden im Netz offen. Jetzt nur lokal (Loopback und keine
// Proxy-Kopfzeilen — ein Reverse-Proxy auf demselben Rechner würde sonst jede Anfrage lokal aussehen lassen),
// mit OMP_BOOTSTRAP_OPEN=1 oder mit passender Kopfzeile X-Bootstrap-Token (OMP_BOOTSTRAP_TOKEN).
func (g *authGate) bootstrapAllowed(r *http.Request) bool {
	if g.bootstrapOpen {
		return true
	}
	// Über ein anderes Mitglied weitergeleitet: nicht „vom eigenen Rechner“.
	if wasForwarded(r) && (g.bootstrapToken == "" || r.Header.Get("X-Bootstrap-Token") == "") {
		return false
	}
	if g.bootstrapToken != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Bootstrap-Token")), []byte(g.bootstrapToken)) == 1 {
		return true
	}
	for _, h := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "X-Forwarded-Host"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// panelGrantsLayout ist der Layout-Name, unter dem die Panel-Freigaben liegen:
// {"grants": {"<Panel-Instanz-ID>": true}}. Schreiben darf nur `configure`
// (PUT /api/v1/layouts/{name}); Operatoren können sie lesen, aber nicht ändern.
const panelGrantsLayout = "xy-panel-grants"

// panelGranted meldet, ob das X/Y-Panel panelID zum Schalten freigegeben ist.
func (g *authGate) panelGranted(panelRole string) bool {
	if g.layouts == nil {
		return false
	}
	raw, err := g.layouts.Get(panelGrantsLayout)
	if err != nil || len(raw) == 0 {
		return false
	}
	var doc struct {
		Grants map[string]bool `json:"grants"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return false
	}
	return doc.Grants[panelRole]
}

// queryTokenAllowedPath meldet, ob r.URL.Path einer der wenigen Routen
// entspricht, für die bearerToken() unten den ?access_token=-Fallback
// akzeptiert — jede davon wird vom Browser über eine Web-API aufgerufen,
// die keine eigenen Header setzen kann:
//   - GET /api/v1/events (SSE, EventSource-API).
//   - GET /api/v1/nodes/<id>/ui/bundle.js (natives import() umgeht den
//     in ui/shell/auth.ts gepatchten fetch()-Wrapper, s. dortige Doku in
//     ui/shell/ui-bundle.ts).
//   - GET /api/v1/nodes/<id>/stream/<name> (Node-Stream-Proxy, K4 —
//     MJPEG-Vorschau/Level-SSE je nach Stream-Typ, aus demselben Grund).
//   - GET /api/v1/review/media/<asset>/proxy und …/frame/<n> (Kapitel 43: <video>/<img> im
//     Review-Player, gleicher Grund; nur lesend).
//   - GET /api/v1/nodes/<id>/invites/qr (omp-webrtc-gateway-Bedienober-
//     fläche, Nachtrag 278: QR-Code als <img src=...>, live gefunden —
//     "kaputtes Bild"-Symptom war exakt dieselbe fehlende
//     Authorization-Header-Fähigkeit von <img> wie beim Stream-Proxy
//     oben, nur beim Schreiben dieser neuen Route nicht mitgezogen).
//
// Explizite Allowlist statt Header-Heuristik (z. B. `Accept: text/
// event-stream`): eine Heuristik hätte den import()-Fall übersehen
// (dessen Accept-Header ist nicht text/event-stream) — live beim
// Schreiben dieser Änderung bemerkt, bevor es zur Regression wurde. Beim
// Hinzufügen eines künftigen Endpunkts mit demselben "Browser-API ohne
// eigene Header"-Bedürfnis: hier ergänzen.
func queryTokenAllowedPath(path string) bool {
	if path == "/api/v1/events" {
		return true
	}
	// Review-Player (Kapitel 43): <video src>/<img src> können keinen Authorization-Header senden. Nur die lesenden
	// Medien-Routen (Proxy mit Range-Unterstützung, Einzelbild) — alle anderen Review-Routen bleiben beim Header.
	if strings.HasPrefix(path, "/api/v1/review/media/") {
		return true
	}
	if !strings.HasPrefix(path, "/api/v1/nodes/") {
		return false
	}
	return strings.HasSuffix(path, "/ui/bundle.js") || strings.Contains(path, "/stream/") || strings.HasSuffix(path, "/invites/qr")
}

// bearerToken liest das Token aus dem Authorization-Header oder,
// ersatzweise (nur für queryTokenAllowedPath-Routen), aus ?access_token=.
//
// Sicherheits-Härtung 2026-08-10 (ARCHITECTURE.md §20.4): der Fallback
// galt zuvor für JEDEN Request, nicht nur für die drei Routen, die ihn
// tatsächlich brauchen — ein Token in der URL landet in Browser-
// Historie/Server-Logs/Referrer-Headern, eine unnötig breite
// Angriffsfläche für alle anderen (insbesondere schreibenden)
// Endpunkte, die den Fallback nie nutzen.
func bearerToken(r *http.Request) (string, bool) {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer "), true
	}
	if queryTokenAllowedPath(r.URL.Path) {
		if t := r.URL.Query().Get("access_token"); t != "" {
			return t, true
		}
	}
	// Sitzungs-Cookie (H1) — nur, wenn die Anfrage zulässig aus der eigenen Seite kommt (CSRF-Schutz, s. cookieRequestAllowed).
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" && cookieRequestAllowed(r) {
		return c.Value, true
	}
	return "", false
}

// authenticate liefert den Principal, ob der Bootstrap-Bypass griff
// (noch kein Nutzer angelegt — ARCHITECTURE.md §12: "Auth deaktivierbar
// solange kein Nutzer angelegt ist", Muster aus PIPELINE CONTROLLER
// übernommen, s. docs/decisions.md D3 Teil 2) und ob die Anfrage
// überhaupt authentifiziert werden konnte.
func (g *authGate) authenticate(r *http.Request) (p auth.Principal, bypass bool, ok bool) {
	count, err := g.auth.UserCount(r.Context())
	if err != nil {
		return auth.Principal{}, false, false
	}
	if count == 0 {
		if !g.bootstrapAllowed(r) {
			return auth.Principal{}, false, false
		}
		return auth.Principal{}, true, true
	}
	// KI-Zugang (Kap. 119): gilt nur, wenn die KI-Schranke die Anfrage geprüft und den Zugang in den Kontext gelegt hat.
	if grant, viaAgent := agentGrantFrom(r.Context()); viaAgent {
		return agentPrincipal(grant), false, true
	}
	// Dienstzugang: gilt nur, wenn die Dienst-Schranke Token, Route, Freigabe und Kanal geprüft hat.
	if a, viaService := serviceAccessFrom(r.Context()); viaService {
		return servicePrincipal(a), false, true
	}
	token, present := bearerToken(r)
	if !present || strings.HasPrefix(token, agentaccess.TokenPrefix) {
		return auth.Principal{}, false, false
	}
	// Vollmacht eines Fachdienstes: die Anfrage gilt als die Person, aber nur für Aufrufe, die Plattform und Dienst freigeben.
	if strings.HasPrefix(token, delegationPrefix) {
		if g.delegation == nil {
			return auth.Principal{}, false, false
		}
		lookup, ok := g.auth.(principalLookup)
		if !ok {
			return auth.Principal{}, false, false
		}
		user, svc, err := g.delegation.ResolveDelegation(token, r.Method, r.URL.Path)
		if err != nil {
			return auth.Principal{}, false, false
		}
		p, err := lookup.PrincipalFor(r.Context(), user)
		if err != nil {
			return auth.Principal{}, false, false
		}
		// Audit: wer handelte, und durch welchen Dienst (nur Schreibzugriffe; die Rechteprüfung der Route folgt danach)
		if r.Method != http.MethodGet && g.audit != nil {
			g.audit.Log(p.Username, r.Method, r.URL.Path, "via:"+svc, 0)
		}
		p.Via = svc
		return p, false, true
	}
	// Support-Zugang (Kap. 72.9): eigenes Token-Schema; die Einschränkung auf lesende, freigegebene Pfade erzwingt supportReadOnly.
	if strings.HasPrefix(token, supportaccess.TokenPrefix) {
		if g.support == nil {
			return auth.Principal{}, false, false
		}
		grant, err := g.support.Verify(r.Context(), token)
		if err != nil {
			return auth.Principal{}, false, false
		}
		g.support.Touch(r.Context(), grant.ID)
		return auth.Principal{UserID: "support:" + grant.ID, Username: "support:" + grant.ID, Support: true}, false, true
	}
	p, err = g.auth.Authenticate(r.Context(), token)
	if err != nil {
		return auth.Principal{}, false, false
	}
	return p, false, true
}

// requireAuth verlangt nur eine gültige Anmeldung (kein Rollen-/
// Node-Scope) — für lesende Endpunkte, deren Sichtbarkeit heute noch
// nicht pro Workflow gefiltert wird (§12 Punkt 3: "Filterung ist Komfort
// … Durchsetzung bleibt beim Orchestrator", hier gibt es aktuell nur den
// einen impliziten Workflow, s. consoles.StubWorkflowID — feingranulare
// Sichtbarkeits-Filterung ist erst mit echten Workflow-Objekten, D7,
// sinnvoll).
func (g *authGate) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, bypass, ok := g.authenticate(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !bypass {
			r = r.WithContext(contextWithPrincipal(r.Context(), p))
		}
		next(w, r)
	}
}

// requireVerbOnNode verlangt minVerb auf der Rolle des Nodes aus
// {id} im Pfad — für den generischen Node-Proxy (A8): PATCH params,
// POST methods. Node-Rolle wird exakt wie in internal/consoles aufgelöst
// (Instanz-ID, ersatzweise rohe Node-ID), damit dieselbe Bindung gilt,
// die auch die Operator-Console (§14) nutzt.
//
// Kapitel 12 Teil 4 (§12.3e): eine global/Node-gescopte Bindung (wie
// bisher) genügt weiterhin; fehlt die, wird zusätzlich geprüft, ob der
// Node gerade eine Rolle in einem Workflow erfüllt, für die subject eine
// Workflow-gescopte Bindung hat (der Bildmeister-Fall: "nur den
// Bildmischer in Regieplatz 1", stabil über Rollen-Neustarts hinweg,
// anders als eine Instanz-ID-Bindung).
func (g *authGate) requireVerbOnNode(minVerb authz.Verb, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, bypass, ok := g.authenticate(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if p.Support || p.External {
			next(w, r.WithContext(contextWithPrincipal(r.Context(), p)))
			return
		}

		pathID := r.PathValue("id")
		nodeRoleID := pathID
		rawNodeID := pathID
		if node, found := g.nodes.Get(pathID); found {
			nodeRoleID = consoles.NodeRoleID(consoles.NodeInfo{ID: node.ID, InstanceID: node.InstanceID})
			rawNodeID = node.ID
		}

		if !bypass {
			allowed, err := g.authz.Check(p.Username, nodeRoleID, minVerb)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if !allowed && g.workflows != nil {
				if workflowID, _, role, found := g.workflows.FindRoleForNode(rawNodeID); found {
					allowed, err = g.authz.CheckWorkflow(p.Username, workflowID, role, minVerb)
					if err != nil {
						http.Error(w, err.Error(), http.StatusInternalServerError)
						return
					}
				}
			}
			if !allowed {
				g.audit.Log(p.Username, r.Method, r.URL.Path, nodeRoleID, http.StatusForbidden)
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			r = r.WithContext(contextWithPrincipal(r.Context(), p))
		}

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next(rec, r)
		if !bypass && r.Method != http.MethodGet {
			g.audit.Log(p.Username, r.Method, r.URL.Path, nodeRoleID, rec.status)
		}
	}
}

// requireVerbOnReceiver schaltet Graph-Kanten: erlaubt ist, wer global
// `configure` hat (Engineering) ODER `minVerb` (operate) auf dem Node des
// Ziel-Receivers besitzt — per Node-/Instanz-Bindung oder Workflow-Rolle,
// wie requireVerbOnNode. So darf ein Operator in seinem Workflow schalten
// (X/Y-Panel, Stream Deck), aber keine Ziele fremder Workflows.
// Ziel-Receiver: POST-Body {"to"} bzw. Pfad {id}.
func (g *authGate) requireVerbOnReceiver(minVerb authz.Verb, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, bypass, ok := g.authenticate(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if p.Support || p.External {
			next(w, r.WithContext(contextWithPrincipal(r.Context(), p)))
			return
		}
		auditNode := ""
		if !bypass {
			allowed, err := g.authz.Check(p.Username, authz.AnyNode, authz.VerbConfigure)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if !allowed {
				receiverID := r.PathValue("id")
				if r.Method == http.MethodPost {
					raw, rerr := io.ReadAll(io.LimitReader(r.Body, 1<<20))
					if rerr != nil {
						http.Error(w, "invalid body", http.StatusBadRequest)
						return
					}
					r.Body = io.NopCloser(bytes.NewReader(raw))
					var b struct {
						To string `json:"to"`
					}
					_ = json.Unmarshal(raw, &b)
					receiverID = b.To
				}
				for _, n := range g.nodes.List() {
					for _, rc := range n.Receivers {
						if rc.ID != receiverID {
							continue
						}
						auditNode = consoles.NodeRoleID(consoles.NodeInfo{ID: n.ID, InstanceID: n.InstanceID})
						allowed, err = g.authz.Check(p.Username, auditNode, minVerb)
						if err == nil && !allowed && g.workflows != nil {
							if wfID, _, role, found := g.workflows.FindRoleForNode(n.ID); found {
								allowed, err = g.authz.CheckWorkflow(p.Username, wfID, role, minVerb)
							}
						}
						if err != nil {
							http.Error(w, err.Error(), http.StatusInternalServerError)
							return
						}
					}
				}
				// Panel-Freigabe: das X/Y-Panel (Header X-OMP-Panel) ist zum
				// Schalten freigegeben UND der Nutzer hat `minVerb` auf dem
				// Panel-Node (Node-Bindung, auch über Gruppen).
				if !allowed {
					if panelID := r.Header.Get("X-OMP-Panel"); panelID != "" {
						for _, n := range g.nodes.List() {
							if n.ID != panelID && n.InstanceID != panelID {
								continue
							}
							role := consoles.NodeRoleID(consoles.NodeInfo{ID: n.ID, InstanceID: n.InstanceID})
							if !g.panelGranted(role) {
								break
							}
							ok, perr := g.authz.Check(p.Username, role, minVerb)
							if perr != nil {
								http.Error(w, perr.Error(), http.StatusInternalServerError)
								return
							}
							if ok {
								allowed = true
								auditNode = role
							}
							break
						}
					}
				}
			}
			if !allowed {
				g.audit.Log(p.Username, r.Method, r.URL.Path, auditNode, http.StatusForbidden)
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			r = r.WithContext(contextWithPrincipal(r.Context(), p))
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next(rec, r)
		if !bypass && r.Method != http.MethodGet {
			g.audit.Log(p.Username, r.Method, r.URL.Path, auditNode, rec.status)
		}
	}
}

// requireVerbGlobal verlangt minVerb auf einer "*"-Bindung (kein
// Node-Bezug) — für Aktionen, die den ganzen (heute einzigen impliziten)
// Workflow betreffen: Graph-Verkabelung, Layouts, Snapshots, Instanz-
// Launcher, Admin-Endpunkte.
func (g *authGate) requireVerbGlobal(minVerb authz.Verb, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, bypass, ok := g.authenticate(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if p.Support || p.External {
			next(w, r.WithContext(contextWithPrincipal(r.Context(), p)))
			return
		}

		if !bypass {
			allowed, err := g.authz.Check(p.Username, authz.AnyNode, minVerb)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if !allowed {
				g.audit.Log(p.Username, r.Method, r.URL.Path, "", http.StatusForbidden)
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			r = r.WithContext(contextWithPrincipal(r.Context(), p))
		}

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next(rec, r)
		if !bypass && r.Method != http.MethodGet {
			g.audit.Log(p.Username, r.Method, r.URL.Path, "", rec.status)
		}
	}
}

// statusRecorder fängt den vom Handler gesetzten Status-Code ab, damit
// requireVerbOnNode/-Global ihn nach next() für den Audit-Log-Eintrag
// kennen (der generische Node-Proxy, proxy.go, ruft WriteHeader selbst
// auf — ohne diesen Wrapper bliebe der Status für den Aufrufer unsichtbar).
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// Unwrap erlaubt http.NewResponseController (Hijack für den Bild-Push, framepush.go).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Flush leitet an den zugrundeliegenden ResponseWriter weiter, sofern er
// http.Flusher unterstützt — ohne das würde eine Einbettung von
// http.ResponseWriter als Interface-Feld die Flusher-Fähigkeit *nicht*
// automatisch mitbringen (Go promotet nur Methoden des statischen
// Feld-Typs, nicht die des zugrundeliegenden konkreten Werts). S8
// (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) wickelt mit
// countRequests jetzt *jeden* Request in einen statusRecorder — ohne
// dieses Flush() bräche das SSE-Streaming (GET /api/v1/events)
// still, weil dessen eigener `w.(http.Flusher)`-Type-Assert dann immer
// fehlschlägt (per Testlauf gefunden:
// TestHandleEventsStreamsBroadcastEvents scheiterte mit "streaming
// unsupported").
func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
