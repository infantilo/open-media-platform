package httpapi

import (
	"net/http"
	"sync"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/apidoc"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/asrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/feed"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	feedmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/feed"
	playoutmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/playout"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/playout"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/serviceaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/version"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// Eingaben der stabilen Routen (Kap. 154): Handler und Beschreibung benutzen denselben Typ.
type (
	createWorkflowRequest struct {
		Name         string                           `json:"name" api:"required"`
		Definition   workflows.Definition             `json:"definition" api:"required"`
		AdoptRuntime map[string]workflows.RoleRuntime `json:"adoptRuntime,omitempty"`
	}
	updateWorkflowRequest struct {
		Name       string               `json:"name" api:"required"`
		Definition workflows.Definition `json:"definition" api:"required"`
	}
	stopWorkflowRequest struct {
		Confirm bool `json:"confirm"`
	}
	graphEdgeRequest struct {
		From string `json:"from" api:"required"`
		To   string `json:"to" api:"required"`
	}
	graphEdgeResponse struct {
		ID string `json:"id"`
	}
	createAssetRequest struct {
		Type        string `json:"type" api:"required"`
		Title       string `json:"title" api:"required"`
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
		{Method: "POST", Path: "/api/v1/assets", ID: "createAsset", Summary: "Material anlegen", Request: createAssetRequest{}, Response: asset.Asset{}, Right: "configure"},
		{Method: "GET", Path: "/api/v1/assets/{id}", ID: "getAsset", Summary: "Ein Material", Response: asset.Asset{}},
		{Method: "GET", Path: "/api/v1/events", ID: "streamEvents", Summary: "Ereignisse als Server-Sent Events", ContentType: "text/event-stream"},
		{Method: "GET", Path: "/api/v1/workflows", ID: "listWorkflows", Summary: "Workflows", Response: []workflows.Workflow{}},
		{Method: "POST", Path: "/api/v1/workflows", ID: "createWorkflow", Summary: "Workflow anlegen", Request: createWorkflowRequest{}, Response: workflows.Workflow{}, Right: "configure"},
		{Method: "GET", Path: "/api/v1/workflows/{id}", ID: "getWorkflow", Summary: "Ein Workflow", Response: workflows.Workflow{}},
		{Method: "PUT", Path: "/api/v1/workflows/{id}", ID: "updateWorkflow", Summary: "Workflow ändern", Request: updateWorkflowRequest{}, Response: workflows.Workflow{}, Right: "configure"},
		{Method: "DELETE", Path: "/api/v1/workflows/{id}", ID: "deleteWorkflow", Summary: "Workflow löschen", Response: okResponse{}, Right: "configure"},
		{Method: "POST", Path: "/api/v1/workflows/{id}/start", ID: "startWorkflow", Summary: "Starten", Response: workflows.Workflow{}, Right: "admin"},
		{Method: "POST", Path: "/api/v1/workflows/{id}/stop", ID: "stopWorkflow", Summary: "Stoppen", Request: stopWorkflowRequest{}, Response: workflows.Workflow{}, Right: "admin"},
	}
}

// Antworten der Dienstzugang-Verwaltung.
type (
	serviceAccessList struct {
		Accesses []serviceaccess.Access `json:"accesses"`
		Scopes   []string               `json:"scopes"`
	}
	serviceAccessCreated struct {
		Access serviceaccess.Access `json:"access"`
		Token  string               `json:"token"`
	}
	serviceAccessToken struct {
		Token string `json:"token"`
	}
)

// IntegrationOps: die Routen zur Anbindung externer Systeme. Noch ohne Stabilitätszusage (x-stability: preview).
func IntegrationOps() []apidoc.Op {
	ops := []apidoc.Op{
		{Method: "GET", Path: "/api/v1/playout/channels/{id}", ID: "getPlayoutChannel", Summary: "Sendekanal", Response: playout.Channel{}, ServiceScope: serviceaccess.ScheduleRead},
		{Method: "GET", Path: "/api/v1/playout/channels/{id}/as-run", ID: "getAsRun", Summary: "Sendeprotokoll (neueste zuerst)", Response: []asrun.Record{}, Right: "view", ServiceScope: serviceaccess.AsRunRead,
			Query: []apidoc.Param{{Name: "from", Type: "string", Description: "RFC 3339"}, {Name: "to", Type: "string", Description: "RFC 3339"}, {Name: "kind", Type: "string", Description: "Art des Eintrags"}, {Name: "limit", Type: "integer", Description: "Höchstzahl"}, {Name: "format", Type: "string", Description: "csv für eine Tabelle"},
				{Name: "after", Type: "string", Description: "Fortsetzungsmarke (0 = Anfang); Antwort dann {records, nextCursor}, älteste zuerst; 410, wenn seit der Marke Einträge gelöscht wurden"}, {Name: "expand", Type: "string", Description: "nur mit format=csv: Schlüssel eines Tabellenfelds (z. B. custom.musik), eine CSV-Zeile je Tabellenzeile"}}},
		{Method: "GET", Path: "/api/v1/playout/channels/{id}/pull-list", ID: "getPullList", Summary: "Fehlende Medien", Response: playoutmod.PullDoc{}, Right: "view", ServiceScope: serviceaccess.AsRunRead,
			Query:  []apidoc.Param{{Name: "hours", Type: "integer", Description: "Vorschau in Stunden"}, {Name: "from", Type: "string", Description: "RFC 3339"}, {Name: "to", Type: "string", Description: "RFC 3339"}, {Name: "format", Type: "string", Description: "csv für eine Tabelle"}},
			Errors: map[int]string{409: "Für den Kanal läuft keine Automation"}},
		{Method: "GET", Path: "/api/v1/admin/service-access", ID: "listServiceAccess", Summary: "Dienstzugänge (nur Admin im Browser)", Response: serviceAccessList{}, Right: "admin"},
		{Method: "POST", Path: "/api/v1/admin/service-access", ID: "createServiceAccess", Summary: "Dienstzugang anlegen; der Token erscheint nur hier", Request: serviceaccess.Params{}, Response: serviceAccessCreated{}, Right: "admin",
			Errors: map[int]string{409: "Name schon vergeben", 422: "Angabe ungültig (details)"}},
		{Method: "POST", Path: "/api/v1/admin/service-access/{id}/rotate", ID: "rotateServiceAccess", Summary: "Token wechseln (alter gilt noch 24 h)", Response: serviceAccessToken{}, Right: "admin"},
		{Method: "DELETE", Path: "/api/v1/admin/service-access/{id}", ID: "revokeServiceAccess", Summary: "Dienstzugang sperren", Right: "admin"},
		{Method: "PUT", Path: "/api/v1/playout/channels/{id}/feed/parts/{part}", ID: "putFeedPart", Summary: "Abschnitt einer Sendeliste ersetzen (Modul feed)", Request: feed.Document{}, Response: feedmod.Response{}, Right: "operate", ServiceScope: serviceaccess.ScheduleWrite,
			Query: []apidoc.Param{{Name: "dryRun", Type: "boolean", Description: "nur prüfen"}}, Errors: map[int]string{409: "Revision veraltet oder mit anderem Inhalt belegt", 413: "größer als 4 MiB", 422: "Inhalt ungültig (details)"}},
		{Method: "DELETE", Path: "/api/v1/playout/channels/{id}/feed/parts/{part}", ID: "deleteFeedPart", Summary: "Abschnitt zurückziehen", Response: feedmod.Response{}, Right: "operate", ServiceScope: serviceaccess.ScheduleWrite},
		{Method: "GET", Path: "/api/v1/playout/channels/{id}/feed/parts", ID: "listFeedParts", Summary: "Abschnitte und Zustellstand", Response: feedmod.PartList{}, Right: "view", ServiceScope: serviceaccess.ScheduleRead},
		{Method: "GET", Path: "/api/v1/playout/channels/{id}/feed/parts/{part}", ID: "getFeedPart", Summary: "Ein gespeicherter Abschnitt", Response: feed.Document{}, Right: "view", ServiceScope: serviceaccess.ScheduleRead},
		{Method: "PUT", Path: "/api/v1/playout/channels/{id}/feed/blocks/{key}/replacement", ID: "replaceBlock", Summary: "Kurzfristig ersetzen: Werbeblock (blockKey)", Request: feed.Replacement{}, Response: feed.ReplaceResult{}, Right: "operate", ServiceScope: serviceaccess.AdsWrite,
			Query: []apidoc.Param{{Name: "dryRun", Type: "boolean", Description: "nur prüfen"}}, Errors: map[int]string{404: "Ziel unbekannt", 409: "nicht ersetzbar, zu spät (feed.locked) oder Revision", 422: "Länge oder Inhalt"}},
		{Method: "DELETE", Path: "/api/v1/playout/channels/{id}/feed/blocks/{key}/replacement", ID: "revertBlock", Summary: "Ersatz zurücknehmen: Werbeblock (blockKey)", Response: feed.ReplaceResult{}, Right: "operate", ServiceScope: serviceaccess.AdsWrite,
			Errors: map[int]string{404: "kein Ersatz", 409: "zu spät (feed.locked)"}},
		{Method: "PUT", Path: "/api/v1/playout/channels/{id}/feed/events/{key}/replacement", ID: "replaceEvent", Summary: "Kurzfristig ersetzen: einzelnes Event (externalKey)", Request: feed.Replacement{}, Response: feed.ReplaceResult{}, Right: "operate", ServiceScope: serviceaccess.AdsWrite,
			Query: []apidoc.Param{{Name: "dryRun", Type: "boolean", Description: "nur prüfen"}}, Errors: map[int]string{404: "Ziel unbekannt", 409: "nicht ersetzbar, zu spät (feed.locked) oder Revision", 422: "Länge oder Inhalt"}},
		{Method: "DELETE", Path: "/api/v1/playout/channels/{id}/feed/events/{key}/replacement", ID: "revertEvent", Summary: "Ersatz zurücknehmen: einzelnes Event (externalKey)", Response: feed.ReplaceResult{}, Right: "operate", ServiceScope: serviceaccess.AdsWrite,
			Errors: map[int]string{404: "kein Ersatz", 409: "zu spät (feed.locked)"}},
		{Method: "GET", Path: "/api/v1/playout/channels/{id}/feed/blocks", ID: "listFeedBlocks", Summary: "Ersetzbare Blöcke mit Beginn, Frist und Zustand", Response: feedmod.BlockList{}, Right: "view", ServiceScope: serviceaccess.AdsWrite,
			Query: []apidoc.Param{{Name: "from", Type: "string", Description: "RFC 3339"}, {Name: "to", Type: "string", Description: "RFC 3339"}}},
		{Method: "PUT", Path: "/api/v1/media/external/{mediaId}", ID: "putExternalMedia", Summary: "Vorgaben zu einer Medienkennung (Modul feed)", Request: feed.Media{}, Response: feedmod.MediaResponse{}, Right: "operate", ServiceScope: serviceaccess.MediaWrite,
			Errors: map[int]string{422: "Inhalt ungültig (details)"}},
		{Method: "GET", Path: "/api/v1/media/external/{mediaId}", ID: "getExternalMedia", Summary: "Gespeicherte Vorgaben", Response: feed.Media{}, Right: "view", ServiceScope: serviceaccess.MediaWrite},
		{Method: "GET", Path: "/api/v1/openapi.json", ID: "getOpenAPI", Summary: "Diese Beschreibung", Response: map[string]any{}},
	}
	for i := range ops {
		ops[i].Preview = true
	}
	return ops
}

var openAPIDocument = sync.OnceValues(func() ([]byte, error) {
	return apidoc.Document("OpenMediaPlatform", "1", append(StableOps(), IntegrationOps()...))
})

// handleOpenAPI liefert GET /api/v1/openapi.json: stabile Routen und die Anbindung externer Systeme.
func handleOpenAPI(w http.ResponseWriter, _ *http.Request) {
	doc, err := openAPIDocument()
	if err != nil {
		http.Error(w, "api description unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(doc)
}
