package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/operations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/tracing"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// handleListWorkflows liefert GET /api/v1/workflows (ARCHITECTURE.md
// §6.2, UMSETZUNG.md D7 Teil 1).
// runningInstances: IDs der Instanzen, die nicht abgestürzt sind.
func runningInstances(launcherSvc LauncherService) map[string]bool {
	running := map[string]bool{}
	for _, inst := range launcherSvc.List() {
		if !inst.Crashed {
			running[inst.ID] = true
		}
	}
	return running
}

func handleListWorkflows(svc WorkflowService, launcherSvc LauncherService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Nur lesend + serialisiert -> geteilter Cache genügt (Lastfund 2026-11-12).
		lister := svc.List
		if sh, ok := svc.(interface {
			ListShared() ([]workflows.Workflow, error)
		}); ok {
			lister = sh.ListShared
		}
		list, err := lister()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		// Kapitel 21 B14: nur die eigene Organisation, s. org_enforcement.go.
		visible := make([]workflows.Workflow, 0, len(list))
		running := runningInstances(launcherSvc)
		ops := latestOperations(svc)
		for _, wf := range list {
			if orgMatches(r, wf.OwnerOrgID) {
				wf.MissingRoles = workflows.FindMissingRoles(wf, running) // wf ist eine Kopie, der Cache bleibt unberührt
				if sw, ok := svc.(interface{ SyncWarnings(string) []string }); ok {
					wf.SyncWarnings = sw.SyncWarnings(wf.ID)
				}
				attachOperation(&wf, ops)
				visible = append(visible, wf)
			}
		}
		writeJSON(w, http.StatusOK, visible)
	}
}

// handleGetWorkflow liefert GET /api/v1/workflows/{id}.
func handleGetWorkflow(svc WorkflowService, launcherSvc LauncherService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		wf, err := svc.Get(r.PathValue("id"))
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		if !orgMatches(r, wf.OwnerOrgID) {
			writeOrgNotFound(w)
			return
		}
		wf.MissingRoles = workflows.FindMissingRoles(wf, runningInstances(launcherSvc))
		attachOperation(&wf, latestOperations(svc))
		writeJSON(w, http.StatusOK, wf)
	}
}

// workflowOrgGuard liest den aktuellen Workflow und lehnt mit 404 ab,
// wenn er einer fremden Organisation gehört (Kapitel 21 B14) — vor
// JEDER ID-gescopten Mutation aufgerufen (Update/Delete/Start/Stop/…),
// damit ein Aufrufer nicht allein durch Erraten/Kennen einer fremden ID
// überhaupt einen Seiteneffekt auslösen kann.
func workflowOrgGuard(w http.ResponseWriter, r *http.Request, svc WorkflowService, id string) bool {
	wf, err := svc.Get(id)
	if err != nil {
		writeWorkflowError(w, err)
		return false
	}
	if !orgMatches(r, wf.OwnerOrgID) {
		writeOrgNotFound(w)
		return false
	}
	return true
}

// handleCreateWorkflow liefert POST /api/v1/workflows:
// {"name": "...", "definition": {"roles": [...], "connections": [...]},
// "adoptRuntime": {"<roleName>": {"instanceId": "...", "nodeId": "..."}}}.
// adoptRuntime ist optional (Nutzerwunsch: "Als Workflow speichern" aus
// einer bereits laufenden Gruppe soll den Workflow nicht fälschlich als
// "stopped" anzeigen) — s. workflows.Service.Create-Doku zur Validierung
// (muss, wenn gesetzt, exakt alle Rollen abdecken).
func handleCreateWorkflow(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body createWorkflowRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		wf, err := svc.Create(body.Name, body.Definition, body.AdoptRuntime, callerOrgID(r))
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}

// handleUpdateWorkflow liefert PUT /api/v1/workflows/{id} — nur im
// Zustand "stopped" (s. workflows.Service.Update, Kapitel 12 Teil 1).
// Gleicher Body wie POST /api/v1/workflows.
func handleUpdateWorkflow(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body updateWorkflowRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		wf, err := svc.Update(id, body.Name, body.Definition)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}

// handleSetWorkflowFolders liefert PUT /api/v1/workflow-folders {"assignments": {"<workflowId>": "<Ordner>"}} —
// "" nimmt den Workflow aus seinem Ordner. Alles oder nichts.
func handleSetWorkflowFolders(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Assignments map[string]string `json:"assignments"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || len(body.Assignments) == 0 {
			http.Error(w, "assignments fehlt", http.StatusBadRequest)
			return
		}
		for id := range body.Assignments {
			if !workflowOrgGuard(w, r, svc, id) {
				return
			}
		}
		if err := svc.SetFolders(body.Assignments); err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

// handleListWorkflowCategories liefert GET /api/v1/workflow-categories {"categories": [...]}.
func handleListWorkflowCategories(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		list, err := svc.Categories()
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"categories": list})
	}
}

// handleChangeWorkflowCategories liefert PUT /api/v1/workflow-categories (s. workflows.CategoryChange). Umbenennen und
// Löschen wirken nur auf Workflows der eigenen Organisation.
func handleChangeWorkflowCategories(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body workflows.CategoryChange
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		for id := range body.Assignments {
			if !workflowOrgGuard(w, r, svc, id) {
				return
			}
		}
		all, err := svc.List()
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		scope := []string{}
		for _, wf := range all {
			if orgMatches(r, wf.OwnerOrgID) {
				scope = append(scope, wf.ID)
			}
		}
		if err := svc.ChangeCategories(body, scope); err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

// handleDeleteWorkflow liefert DELETE /api/v1/workflows/{id} — nur im
// Zustand "stopped" (s. workflows.Service.Delete).
func handleDeleteWorkflow(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		if err := svc.Delete(id); err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, okResponse{OK: true})
	}
}

// handleStartWorkflow liefert POST /api/v1/workflows/{id}/start —
// provisioniert alle Rollen im Hintergrund (s. workflows.Service.Start),
// die Antwort trägt bereits den Zwischenzustand "starting", nicht das
// Endergebnis; Fortschritt per GET /api/v1/workflows/{id} oder SSE
// ("workflow.updated").
func handleStartWorkflow(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		ctx := tracing.FromRequest(r)
		w.Header().Set(tracing.HeaderTraceID, tracing.TraceID(ctx))
		if err := svc.Start(ctx, id); err != nil {
			writeWorkflowError(w, err)
			return
		}
		wf, err := svc.Get(id)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}

// handleStopWorkflow liefert POST /api/v1/workflows/{id}/stop — analog
// zu handleStartWorkflow asynchron, liefert den Zwischenzustand
// "stopping". Body optional: {"confirm": true} (D7 Teil 2,
// ARCHITECTURE.md §6.2 Punkt 2) — nur nötig, wenn der Workflow
// `settings.confirmStop` gesetzt hat; ein leerer Body entspricht
// confirm=false (unverändertes Verhalten für alle Workflows ohne
// confirm_stop).
func handleStopWorkflow(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		var body stopWorkflowRequest
		if r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
				return
			}
		}
		if err := svc.Stop(r.Context(), id, body.Confirm); err != nil {
			writeWorkflowError(w, err)
			return
		}
		wf, err := svc.Get(id)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}

// handleRestartWorkflowRole liefert POST
// /api/v1/workflows/{id}/roles/{role}/restart — Nutzerwunsch 2026-07-29,
// s. workflows.Service.RestartRole-Doku. Body optional: {"format": "...",
// "mixerLevels": N} (beide unabhängig voneinander optional). "format"
// fehlend/leer = Node-eigener Default, identisch zu role.Format beim
// Anlegen (unverändertes Verhalten). "mixerLevels" FEHLEND (kein Feld im
// JSON) lässt role.MixerLevels unangetastet — wichtig, weil das
// generische Property-Panel (Format-Sektion, flow-canvas.ts) und das
// omp-video-mixer-me-eigene UI-Bundle (Ebenen-Sektion) unabhängige
// Buttons/Requests sind: ein reiner Format-Restart darf eine zuvor
// gesetzte Ebenenzahl nicht stillschweigend auf den Default
// zurücksetzen, und umgekehrt (Nutzerwunsch 2026-08-24, "im laufenden
// Betrieb im property panel, mit restart aber reconnect aller zuvor
// aufgelegten quellen"). *int statt int, weil 0 ein gültiger expliziter
// Wert ist ("auf Node-Default zurücksetzen") und von "Feld fehlt" (nil)
// unterscheidbar bleiben muss. Asynchron wie Start/Stop: liefert sofort
// den aktuellen Workflow-Stand zurück, der eigentliche Rollen-Neustart
// läuft im Hintergrund weiter (per SSE/Poll beobachtbar).
func handleRestartWorkflowRole(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		role := r.PathValue("role")
		var body struct {
			Format      string `json:"format"`
			MixerLevels *int   `json:"mixerLevels"`
		}
		if r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
				return
			}
		}
		if err := svc.RestartRole(r.Context(), id, role, body.Format, body.MixerLevels); err != nil {
			writeWorkflowError(w, err)
			return
		}
		wf, err := svc.Get(id)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}

// handleMigrateWorkflowRole liefert POST
// /api/v1/workflows/{id}/roles/{role}/migrate (Kapitel 13 Teil 3,
// docs/END-GOAL-FEATURES.md §13.4) — s. workflows.Service.MigrateRole-
// Doku. Body: {"targetHostId": "..."} ("" oder fehlend = lokal, gleiche
// Konvention wie überall sonst). Asynchron wie Restart: liefert sofort
// den aktuellen Workflow-Stand zurück, der eigentliche Make-before-
// break-Umzug läuft im Hintergrund weiter (per SSE/Poll beobachtbar).
func handleMigrateWorkflowRole(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		role := r.PathValue("role")
		var body struct {
			TargetHostID string `json:"targetHostId"`
		}
		if r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
				return
			}
		}
		if err := svc.MigrateRole(r.Context(), id, role, body.TargetHostID); err != nil {
			writeWorkflowError(w, err)
			return
		}
		wf, err := svc.Get(id)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}

// handlePauseWorkflow liefert POST /api/v1/workflows/{id}/pause
// (Kapitel 12 Teil 3, §12.3c) — analog zu handleStopWorkflow, gleiches
// optionales {"confirm": true} für confirm_stop (gilt identisch für
// Pause, s. workflows.Service.Pause).
func handlePauseWorkflow(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		var body struct {
			Confirm bool `json:"confirm"`
		}
		if r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
				return
			}
		}
		if err := svc.Pause(r.Context(), id, body.Confirm); err != nil {
			writeWorkflowError(w, err)
			return
		}
		wf, err := svc.Get(id)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}

// handleExportWorkflow liefert GET /api/v1/workflows/{id}/export
// (Kapitel 12 Teil 3, §12.3d) — in jedem Zustand abrufbar. Optionales
// `?includeBindings=true` (Nutzerwunsch 2026-07-28) hängt die aktuellen
// Workflow-gescopten Rollenbindungen an (s. workflows.ExportedWorkflow.
// Bindings-Doku) — Default `false`, damit der portable Standard-Export
// unverändert ohne Nutzerdaten bleibt.
func handleExportWorkflow(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		includeBindings := r.URL.Query().Get("includeBindings") == "true"
		exported, err := svc.Export(id, includeBindings)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, exported)
	}
}

// handleWorkflowTemplates liefert GET /api/v1/workflows/templates: die mitgelieferten Vorlagen; angelegt wird per Import.
func handleWorkflowTemplates() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, workflows.Templates()) }
}

// handleImportWorkflow liefert POST /api/v1/workflows/import — Body ist
// exakt das von handleExportWorkflow gelieferte Format. Legt immer
// einen neuen, gestoppten Workflow an (kein Überschreiben eines
// bestehenden).
func handleImportWorkflow(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body workflows.ExportedWorkflow
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		// `?replace=<workflowId>`: statt eines neuen Workflows die Definition des vorhandenen ersetzen
		if id := r.URL.Query().Get("replace"); id != "" {
			if !workflowOrgGuard(w, r, svc, id) {
				return
			}
			wf, err := svc.ImportReplace(id, body)
			if err != nil {
				writeWorkflowError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, wf)
			return
		}
		wf, err := svc.Import(body, callerOrgID(r))
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}

// handleRearmStandby liefert POST /api/v1/workflows/{id}/roles/{role}/rearm-standby: läuft die Rolle nach einer
// Übernahme auf ihrem Standby, wird ein neuer Standby auf einem anderen Host aufgebaut (workflows.Service.
// RearmStandby). Antwortet sofort; der Fortschritt kommt als SSE-Ereignis "workflow.standby". 409, wenn es nichts
// wiederherzustellen gibt.
func handleRearmStandby(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		if err := svc.RearmStandby(r.Context(), id, r.PathValue("role")); err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	}
}

// handleWorkflowStateHolds liefert GET /api/v1/workflows/{id}/state-holds: die Rollen, deren gesicherter Zustand nach
// einem Absturz-Neustart gehalten wird ({"roles":[...]}).
// operationLog: Workflow-Dienst mit Buchführung der Vorgänge (Kap. 156).
type operationLog interface {
	Operations(workflowID string) ([]operations.Operation, error)
	LatestOperations() map[string]operations.Operation
}

func latestOperations(svc WorkflowService) map[string]operations.Operation {
	if l, ok := svc.(operationLog); ok {
		return l.LatestOperations()
	}
	return nil
}

func attachOperation(wf *workflows.Workflow, latest map[string]operations.Operation) {
	if o, ok := latest[wf.ID]; ok {
		wf.Operation = &o
	}
}

// handleWorkflowOperations liefert GET /api/v1/workflows/{id}/operations: die Vorgänge, neueste zuerst.
func handleWorkflowOperations(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		list := []operations.Operation{}
		if l, ok := svc.(operationLog); ok {
			var err error
			if list, err = l.Operations(id); err != nil {
				writeWorkflowError(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, list)
	}
}

func handleWorkflowStateHolds(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		roles, err := svc.HeldStates(id)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string][]string{"roles": roles})
	}
}

// handleWorkflowStateHoldAction liefert POST /api/v1/workflows/{id}/roles/{role}/state-hold mit
// {"action":"restore"} (gehaltenen Zustand in den laufenden Node einspielen) oder {"action":"discard"} (aufgeben,
// der jetzige Stand gilt). 409, wenn für die Rolle nichts gehalten wird.
func handleWorkflowStateHoldAction(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		var body struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		var err error
		switch body.Action {
		case "restore":
			err = svc.RestoreHeldState(r.Context(), id, r.PathValue("role"))
		case "discard":
			err = svc.DiscardHeldState(id, r.PathValue("role"))
		default:
			http.Error(w, `action must be "restore" or "discard"`, http.StatusBadRequest)
			return
		}
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// handleWorkflowAdoptInstance liefert POST /api/v1/workflows/{id}/runtime-roles mit {"role","instanceId","nodeId","hostId"?}:
// eine im laufenden Workflow neu gestartete Instanz wird als Laufzeit-Rolle aufgenommen (nur zur Laufzeit; dauerhaft erst
// durch „Im Workflow speichern“). 409, wenn die Instanz schon zu einem Workflow gehört.
func handleWorkflowAdoptInstance(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		var body struct {
			Role       string `json:"role"`
			InstanceID string `json:"instanceId"`
			NodeID     string `json:"nodeId"`
			HostID     string `json:"hostId"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		wf, err := svc.AdoptInstance(id, body.Role, body.InstanceID, body.NodeID, body.HostID)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}

func writeWorkflowError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, workflows.ErrNothingToRearm), errors.Is(err, workflows.ErrNoHeldState), errors.Is(err, workflows.ErrInstanceTaken):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, workflows.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, workflows.ErrValidation), errors.Is(err, workflows.ErrLatencyBudgetInsufficient):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, workflows.ErrNotStopped), errors.Is(err, workflows.ErrNotRunning), errors.Is(err, workflows.ErrConfirmationRequired),
		errors.Is(err, workflows.ErrStaleDefinition), errors.Is(err, workflows.ErrOperationRunning):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// handleWorkflowPlan liefert GET /api/v1/workflows/{id}/plan: voraussichtlicher Host je Rolle, erwarteter
// Bedarf und Engpass-Warnungen (Plan-Vorschau, startet nichts).
func handleWorkflowPlan(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		plan, err := svc.PlanStart(id)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, plan)
	}
}

// handleWorkflowInterface liefert GET /api/v1/workflows/{id}/interface (Kapitel 88): die benannten Ausgänge und
// Eingänge des Workflows mit den aktuell aufgelösten Sender-/Empfänger-IDs.
func handleWorkflowInterface(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		ifc, err := svc.ResolveInterface(id)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, ifc)
	}
}

// handleWorkflowInterfaceConnect liefert POST /api/v1/workflows/{id}/interface/inputs/{name}/connect (Kapitel 88):
// schaltet die genannten Sender auf den benannten Workflow-Eingang. Body: {"senderIds":["…"]}.
func handleWorkflowInterfaceConnect(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SenderIDs []string                 `json:"senderIds"`
			Feed      *workflows.InterfaceFeed `json:"feed"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		res, err := svc.ConnectInput(r.Context(), id, r.PathValue("name"), body.SenderIDs, body.Feed)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"members": res})
	}
}

// handleWorkflowInterfaceDisconnect liefert POST /api/v1/workflows/{id}/interface/inputs/{name}/disconnect (Kapitel 88):
// löscht die dauerhafte Zuordnung des Eingangs und heftet seine Quellen im Mischer/Umschalter ab.
func handleWorkflowInterfaceDisconnect(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		n, err := svc.DisconnectInput(r.Context(), id, r.PathValue("name"))
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"unpinned": n})
	}
}

// handleWorkflowDrift liefert GET /api/v1/workflows/{id}/drift: {"roles":[…]} — Rollen mit gepinntem Startzustand, der vom
// Live-Stand abweicht (Warnung vor dem Stop; nur lesend).
func handleWorkflowDrift(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		roles, err := svc.PinnedDrift(id)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"roles": roles})
	}
}

// handleImportPreview liefert POST /api/v1/workflows/import/preview — prüft eine Exportdatei (Katalog, Definition, Hosts,
// Gruppen, Version, unbekannte Felder) und meldet, ob schon ein Workflow gleichen Namens existiert, samt Unterschieden.
// Verändert nichts.
func handleImportPreview(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if err != nil {
			http.Error(w, "unreadable body", http.StatusBadRequest)
			return
		}
		var body workflows.ExportedWorkflow
		if err := json.Unmarshal(raw, &body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		report, err := svc.Preview(body, raw)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, report)
	}
}

// roleRenamer: optionale Fähigkeit des Workflow-Dienstes (kein Teil von WorkflowService, damit Test-Doubles unberührt bleiben).
type roleRenamer interface {
	RenameRoles(id string, m map[string]string) (workflows.Workflow, error)
}

// handleRenameWorkflowRoles liefert POST /api/v1/workflows/{id}/rename-roles `{"roles":{"alt":"neu"}}` — benennt Rollen eines
// gestoppten Workflows um und migriert Verbindungen, Schnittstelle, Umgebungswerte und den gesicherten Zustand (workflows/rename.go).
func handleRenameWorkflowRoles(svc WorkflowService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rn, ok := svc.(roleRenamer)
		if !ok {
			http.Error(w, "rename not supported", http.StatusNotImplemented)
			return
		}
		var body struct {
			Roles map[string]string `json:"roles"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		id := r.PathValue("id")
		if !workflowOrgGuard(w, r, svc, id) {
			return
		}
		wf, err := rn.RenameRoles(id, body.Roles)
		if err != nil {
			writeWorkflowError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}
