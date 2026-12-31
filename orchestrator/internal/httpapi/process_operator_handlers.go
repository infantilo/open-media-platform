package httpapi

import (
	"encoding/json"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/costref"
	"net/http"
	"sort"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
)

// Prozesse für Operatoren: ein Prozess mit operatorAccess.enabled erscheint auf dem Dashboard der erlaubten Personen mit einem
// Startknopf; die offenen Aufgaben (Human Tasks) der Läufe stehen in deren Aufgabenliste.

// meIdentity: Name und Gruppen-IDs der angemeldeten Person (ohne Anmeldung leer).
func meIdentity(r *http.Request, authzStore AuthzChecker) (string, []string, error) {
	p, ok := principalFromContext(r)
	if !ok {
		return "", nil, nil
	}
	fs, ok := authzStore.(featureStore)
	if !ok {
		return p.Username, nil, nil
	}
	groups, err := fs.GroupsOf(p.Username)
	return p.Username, groups, err
}

// handleSetOperatorAccess: PUT /api/v1/process-definitions/{id}/operator-access {"enabled":bool,"users":[…],"groups":[…]}.
func handleSetOperatorAccess(svc ProcessStoreService, domainAudit DomainAuditLogger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		pd, err := svc.GetDefinition(id)
		if err != nil {
			writeProcessError(w, err)
			return
		}
		if !orgMatches(r, pd.OwnerOrgID) {
			writeOrgNotFound(w)
			return
		}
		var body process.OperatorAccess
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		out, err := svc.SetOperatorAccess(id, body)
		if err != nil {
			writeProcessError(w, err)
			return
		}
		logDomainAudit(domainAudit, actorFromRequest(r), "process_definition", id, "operator_access", map[string]any{"enabled": body.Enabled, "users": body.Users, "groups": body.Groups})
		writeJSON(w, http.StatusOK, out)
	}
}

type meProcess struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	VersionID   string `json:"versionId"`
}

// publishedVersionOf liefert die jüngste veröffentlichte Version (leer, wenn es keine gibt).
func publishedVersionOf(svc ProcessStoreService, defID string) string {
	vs, err := svc.ListVersions(defID)
	if err != nil {
		return ""
	}
	best, bestNr := "", -1
	for _, v := range vs {
		if v.Status == process.VersionStatusPublished && v.VersionNumber > bestNr {
			best, bestNr = v.ID, v.VersionNumber
		}
	}
	return best
}

// handleMeProcesses: GET /api/v1/me/processes — Prozesse, die die Person vom Dashboard aus starten darf.
func handleMeProcesses(svc ProcessStoreService, authzStore AuthzChecker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, groups, err := meIdentity(r, authzStore)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defs, err := svc.ListDefinitions()
		if err != nil {
			writeProcessError(w, err)
			return
		}
		out := []meProcess{}
		for _, d := range defs {
			if !d.OperatorAccess.Allows(user, groups) || !orgMatches(r, d.OwnerOrgID) {
				continue
			}
			if v := publishedVersionOf(svc, d.ID); v != "" {
				out = append(out, meProcess{ID: d.ID, Name: d.Name, Description: d.Description, VersionID: v})
			}
		}
		sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
		writeJSON(w, http.StatusOK, map[string]any{"processes": out})
	}
}

// handleMeStartProcess: POST /api/v1/me/processes/{id}/start {"input":…} — startet die veröffentlichte Version eines für die Person
// angebotenen Prozesses (kein Admin-Recht nötig, aber nur für freigegebene Prozesse).
func handleMeStartProcess(engine ProcessEngineService, svc ProcessStoreService, authzStore AuthzChecker, domainAudit DomainAuditLogger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, groups, err := meIdentity(r, authzStore)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		id := r.PathValue("id")
		pd, err := svc.GetDefinition(id)
		if err != nil {
			writeProcessError(w, err)
			return
		}
		if !orgMatches(r, pd.OwnerOrgID) {
			writeOrgNotFound(w)
			return
		}
		if !pd.OperatorAccess.Allows(user, groups) {
			http.Error(w, "this process is not offered to you", http.StatusForbidden)
			return
		}
		ver := publishedVersionOf(svc, id)
		if ver == "" {
			http.Error(w, "process has no published version", http.StatusConflict)
			return
		}
		var body struct {
			Input json.RawMessage `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		exec, err := engine.Start(process.CreateExecutionParams{ProcessDefinitionID: id, ProcessVersionID: ver, CreatedBy: user, Input: body.Input, CostCenterID: costref.From(r.Context()).CostCenterID})
		if err != nil {
			writeProcessError(w, err)
			return
		}
		logDomainAudit(domainAudit, user, "process_execution", exec.ID, "started", map[string]any{"processDefinitionId": id, "processVersionId": ver, "via": "dashboard"})
		writeJSON(w, http.StatusOK, exec)
	}
}

// processTasksFor: offene Aufgaben der Prozesse als Dashboard-Aufgaben. „Meine“: der Person zugewiesen. Übernehmbar: noch
// niemandem zugewiesen und ohne Rolle oder die Rolle entspricht einer Gruppe der Person (ID oder Name).
func processTasksFor(svc ProcessStoreService, r *http.Request, user string, groupIDs []string, groupNames map[string]string) []module.Task {
	if svc == nil || user == "" {
		return nil
	}
	open, err := svc.ListOpenHumanTasks()
	if err != nil {
		return nil
	}
	mine := groupKeys(groupIDs, groupNames)
	execCache := map[string]*process.ProcessExecution{}
	defCache := map[string]*process.ProcessDefinition{}
	var out []module.Task
	for _, t := range open {
		ex := execCache[t.ProcessExecutionID]
		if ex == nil {
			e, err := svc.GetExecution(t.ProcessExecutionID)
			if err != nil {
				continue
			}
			ex = &e
			execCache[t.ProcessExecutionID] = ex
		}
		isMine, claimable := taskRelation(t, *ex, user, mine)
		if !isMine && !claimable {
			continue
		}
		d := defCache[ex.ProcessDefinitionID]
		if d == nil {
			x, err := svc.GetDefinition(ex.ProcessDefinitionID)
			if err != nil {
				continue
			}
			d = &x
			defCache[ex.ProcessDefinitionID] = d
		}
		if !orgMatches(r, d.OwnerOrgID) {
			continue
		}
		status := "warn"
		if t.Status == "claimed" {
			status = "active"
		}
		due := t.Deadline
		out = append(out, module.Task{
			ID: t.ID, Module: "process", Kind: "process", Title: t.Title, Detail: d.Name,
			State: t.Status, Status: status, Assignee: t.Assignee, Mine: isMine, Claimable: claimable && !isMine,
			DueAt: due,
		})
	}
	return out
}

// groupKeys: IDs und Namen der Gruppen einer Person (klein geschrieben) — eine Rolle an einer Aufgabe passt auf beides.
func groupKeys(groupIDs []string, groupNames map[string]string) map[string]bool {
	mine := map[string]bool{}
	for _, g := range groupIDs {
		mine[strings.ToLower(g)] = true
		if n := groupNames[g]; n != "" {
			mine[strings.ToLower(n)] = true
		}
	}
	return mine
}

// taskRelation: Bezug einer Person zu einer offenen Aufgabe. „Meine“: ihr zugewiesen. „Übernehmbar“: niemandem zugewiesen und
// (Rolle entspricht einer Gruppe der Person ODER keine Rolle und die Person hat den Lauf gestartet) — sonst würden Sammelaufgaben
// ohne Zuständigkeit (z. B. des Dateieingangs) jedem angezeigt.
func taskRelation(t process.HumanTask, ex process.ProcessExecution, user string, groups map[string]bool) (mine, claimable bool) {
	mine = t.Assignee == user
	claimable = t.Assignee == "" && ((t.Role != "" && groups[strings.ToLower(t.Role)]) || (t.Role == "" && ex.CreatedBy == user))
	return
}

// requireTaskActor: Übernehmen/Erledigen einer Aufgabe darf, wer das globale Recht „operate“ hat ODER einen Bezug zur Aufgabe hat
// (zugewiesen, übernehmbar). So kann ein Operator ohne globales Recht die Aufgaben seiner eigenen Prozesse bearbeiten.
func (g *authGate) requireTaskActor(svc ProcessStoreService, authzStore AuthzChecker, groupSvc GroupService, next http.HandlerFunc) http.HandlerFunc {
	return g.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		p, ok := principalFromContext(r)
		if !ok { // Bootstrap-Modus ohne Anmeldung
			next(w, r)
			return
		}
		if allowed, err := authzStore.Check(p.Username, authz.AnyNode, authz.VerbOperate); err == nil && allowed {
			next(w, r)
			return
		}
		task, err := svc.GetHumanTask(r.PathValue("id"))
		if err != nil {
			writeProcessError(w, err)
			return
		}
		ex, err := svc.GetExecution(task.ProcessExecutionID)
		if err != nil {
			writeProcessError(w, err)
			return
		}
		user, groups, err := meIdentity(r, authzStore)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		names := map[string]string{}
		if groupSvc != nil {
			if gs, err := groupSvc.List(); err == nil {
				for _, gr := range gs {
					names[gr.ID] = gr.Name
				}
			}
		}
		if m, c := taskRelation(task, ex, user, groupKeys(groups, names)); m || c {
			next(w, r)
			return
		}
		http.Error(w, "forbidden", http.StatusForbidden)
	})
}
