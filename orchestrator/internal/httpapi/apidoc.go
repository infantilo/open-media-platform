package httpapi

import (
	"github.com/infantilo/openmediaplatform/orchestrator/internal/apidoc"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/version"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// Eingaben der stabilen Routen (Kap. 154): Handler und Beschreibung benutzen denselben Typ.
type (
	createWorkflowRequest struct {
		Name         string                           `json:"name"`
		Definition   workflows.Definition             `json:"definition"`
		AdoptRuntime map[string]workflows.RoleRuntime `json:"adoptRuntime,omitempty"`
	}
	updateWorkflowRequest struct {
		Name       string               `json:"name"`
		Definition workflows.Definition `json:"definition"`
	}
	stopWorkflowRequest struct {
		Confirm bool `json:"confirm"`
	}
	graphEdgeRequest struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	graphEdgeResponse struct {
		ID string `json:"id"`
	}
	createAssetRequest struct {
		Type        string `json:"type"`
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	okResponse struct {
		OK bool `json:"ok"`
	}
)

// StableOps: die Routen mit Zusage. Alle anderen gelten als intern, auch wenn sie erreichbar sind.
// Die Antworttypen müssen dem entsprechen, was der Handler schreibt.
func StableOps() []apidoc.Op {
	return []apidoc.Op{
		{Method: "GET", Path: "/api/v1/version", ID: "getVersion", Summary: "Build des Orchestrators", Response: version.Info{}, Anonymous: true},
		{Method: "GET", Path: "/api/v1/info", ID: "getInfo", Summary: "Name und Version", Response: InfoResponse{}, Anonymous: true},
		{Method: "POST", Path: "/api/v1/auth/login", ID: "login", Summary: "Anmelden", Request: loginRequest{}, Response: loginResponse{}, Anonymous: true},
		{Method: "GET", Path: "/api/v1/nodes", ID: "listNodes", Summary: "Registrierte Nodes", Response: []registry.NodeView{}},
		{Method: "GET", Path: "/api/v1/graph", ID: "getGraph", Summary: "Nodes und Verbindungen", Response: graph.Graph{}},
		{Method: "POST", Path: "/api/v1/graph/edges", ID: "connect", Summary: "Sender mit Empfänger verbinden", Request: graphEdgeRequest{}, Response: graphEdgeResponse{}},
		{Method: "GET", Path: "/api/v1/catalog", ID: "listCatalog", Summary: "Node-Typen", Response: []launcher.CatalogEntry{}},
		{Method: "GET", Path: "/api/v1/instances", ID: "listInstances", Summary: "Instanzen", Response: []launcher.Instance{}},
		{Method: "GET", Path: "/api/v1/hosts", ID: "listHosts", Summary: "Hosts", Response: []hostResponse{}},
		{Method: "GET", Path: "/api/v1/slots", ID: "listSlots", Summary: "Austauschbare Plätze", Response: slots.Result{}},
		{Method: "GET", Path: "/api/v1/assets", ID: "listAssets", Summary: "Material", Response: []asset.Asset{}},
		{Method: "POST", Path: "/api/v1/assets", ID: "createAsset", Summary: "Material anlegen", Request: createAssetRequest{}, Response: asset.Asset{}},
		{Method: "GET", Path: "/api/v1/assets/{id}", ID: "getAsset", Summary: "Ein Material", Response: asset.Asset{}},
		{Method: "GET", Path: "/api/v1/events", ID: "streamEvents", Summary: "Ereignisse als Server-Sent Events", ContentType: "text/event-stream"},
		{Method: "GET", Path: "/api/v1/workflows", ID: "listWorkflows", Summary: "Workflows", Response: []workflows.Workflow{}},
		{Method: "POST", Path: "/api/v1/workflows", ID: "createWorkflow", Summary: "Workflow anlegen", Request: createWorkflowRequest{}, Response: workflows.Workflow{}},
		{Method: "GET", Path: "/api/v1/workflows/{id}", ID: "getWorkflow", Summary: "Ein Workflow", Response: workflows.Workflow{}},
		{Method: "PUT", Path: "/api/v1/workflows/{id}", ID: "updateWorkflow", Summary: "Workflow ändern", Request: updateWorkflowRequest{}, Response: workflows.Workflow{}},
		{Method: "DELETE", Path: "/api/v1/workflows/{id}", ID: "deleteWorkflow", Summary: "Workflow löschen", Response: okResponse{}},
		{Method: "POST", Path: "/api/v1/workflows/{id}/start", ID: "startWorkflow", Summary: "Starten", Response: workflows.Workflow{}},
		{Method: "POST", Path: "/api/v1/workflows/{id}/stop", ID: "stopWorkflow", Summary: "Stoppen", Request: stopWorkflowRequest{}, Response: workflows.Workflow{}},
	}
}
