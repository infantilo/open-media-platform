package httpapi

// Neustart von Orchestrator und Hosts aus der Oberfläche (Kap. 135): erst ein Plan mit den Auswirkungen, dann die Ausführung.
// Orchestrator: mit mindestens drei stimmberechtigten Mitgliedern geordnet über den Cluster-Rollout (Führung wird vorher übergeben),
// sonst nur mit ausdrücklich hingenommener Unterbrechung. Host: hostrestart.Manager (Wartungsmodus, Umzug, Befehl, Rückkehr).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/clusterupdate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostrestart"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/maintenance"
)

// RestartDeps: was die Neustart-Routen zusätzlich brauchen.
type RestartDeps struct {
	Hosts     *hostrestart.Manager
	AgentInfo func(hostID string) (hostrestart.AgentInfo, error)
	Roles     func(hostID string) []maintenance.Item
	Instances func(hostID string) []maintenance.Item
	// LocalRestart startet diesen Orchestrator neu (nil = kein Supervisor); ApplyMember ein anderes Mitglied.
	LocalRestart func(ctx context.Context) error
	ApplyMember  func(ctx context.Context, httpAddr string, term uint64) error
}

// WithRestart aktiviert /api/v1/admin/restart*.
func WithRestart(d RestartDeps) HandlerOption {
	return func(o *handlerOptions) { o.restart = &d }
}

type restartMember struct {
	ID       string `json:"id"`
	IsLeader bool   `json:"isLeader"`
}

type restartPlan struct {
	Target string `json:"target"` // "orchestrator" | "host"
	ID     string `json:"id"`
	// Blocked: Grund-Code, warum es gar nicht geht ("" = möglich).
	Blocked string `json:"blocked,omitempty"`
	// Mode (Orchestrator): "failover" (geordnet, ohne Ausfall) oder "outage".
	Mode        string             `json:"mode,omitempty"`
	NeedsAccept bool               `json:"needsAccept"`
	Notes       []string           `json:"notes"` // Code, die UI übersetzt
	Members     []restartMember    `json:"members,omitempty"`
	Roles       []maintenance.Item `json:"roles,omitempty"`     // werden umgezogen
	Instances   []maintenance.Item `json:"instances,omitempty"` // bleiben und werden unterbrochen
	Modes       []hostrestart.Mode `json:"modes,omitempty"`     // Host: erlaubte Arten
}

var errRestartTarget = errors.New("unbekanntes Ziel")

func orchestratorPlan(d *RestartDeps, clusterSvc ClusterService, rollout ClusterRolloutDriver, id string) (restartPlan, error) {
	st := clusterSvc.Status()
	if id == "" {
		id = st.NodeID
	}
	p := restartPlan{Target: "orchestrator", ID: id, Notes: []string{}}
	voters, found := 0, id == st.NodeID
	for _, m := range st.Peers {
		if m.Suffrage == "Voter" {
			voters++
		}
		found = found || m.ID == id
		p.Members = append(p.Members, restartMember{ID: m.ID, IsLeader: m.ID == st.LeaderID})
	}
	if !found {
		return p, errRestartTarget
	}
	if len(p.Members) == 0 {
		p.Members = []restartMember{{ID: st.NodeID, IsLeader: true}}
	}
	if voters >= 3 && rollout != nil {
		p.Mode = "failover"
		if id == st.LeaderID {
			p.Notes = append(p.Notes, "transferLeader")
		}
		p.Notes = append(p.Notes, "failover")
		return p, nil
	}
	p.Mode, p.NeedsAccept = "outage", true
	if voters == 2 {
		p.Notes = append(p.Notes, "twoMembers")
	} else {
		p.Notes = append(p.Notes, "single")
	}
	p.Notes = append(p.Notes, "outageUi", "outageControl", "mediaContinues")
	if id == st.NodeID && d.LocalRestart == nil {
		p.Blocked = "noSupervisor"
	}
	return p, nil
}

func hostPlan(d *RestartDeps, registry HostRegistry, metrics HostMetricsReader, id string) (restartPlan, error) {
	p := restartPlan{Target: "host", ID: id, Notes: []string{}, NeedsAccept: false}
	all, err := registry.ListHosts()
	if err != nil {
		return p, err
	}
	self, _ := os.Hostname()
	found, others := false, 0
	for _, h := range all {
		if h.ID != id {
			if m, ok := metrics.Get(h.ID); ok && !m.Goodbye && time.Since(m.ReceivedAt) < hostOnlineWindow && h.MaintenanceSince == nil {
				others++
			}
			continue
		}
		found = true
		if strings.EqualFold(h.Hostname, self) {
			p.Notes = append(p.Notes, "sameMachine")
		}
		if h.MaintenanceSince != nil {
			p.Notes = append(p.Notes, "alreadyMaintenance")
		}
	}
	if !found {
		return p, errRestartTarget
	}
	info, err := d.AgentInfo(id)
	if err != nil {
		p.Blocked = "agentUnreachable"
		return p, nil
	}
	if info.CanRestartAgent {
		p.Modes = append(p.Modes, hostrestart.ModeAgent)
	}
	if info.CanReboot {
		p.Modes = append(p.Modes, hostrestart.ModeReboot)
	} else {
		p.Notes = append(p.Notes, "noReboot")
	}
	if len(p.Modes) == 0 {
		p.Blocked = "notAllowed"
	}
	p.Roles = d.Roles(id)
	inRole := map[string]bool{}
	for _, r := range p.Roles {
		inRole[r.InstanceID] = true
	}
	for _, it := range d.Instances(id) {
		if !inRole[it.InstanceID] {
			p.Instances = append(p.Instances, it)
		}
	}
	sort.Slice(p.Instances, func(i, j int) bool { return p.Instances[i].InstanceID < p.Instances[j].InstanceID })
	if len(p.Roles) > 0 {
		p.Notes = append(p.Notes, "rolesMove")
		if others == 0 {
			p.Notes = append(p.Notes, "noOtherHost")
		}
	}
	if len(p.Instances) > 0 {
		p.Notes = append(p.Notes, "instancesInterrupted")
		p.NeedsAccept = true
	}
	if len(p.Roles) == 0 && len(p.Instances) == 0 {
		p.Notes = append(p.Notes, "empty")
	}
	return p, nil
}

func (d *RestartDeps) plan(clusterSvc ClusterService, rollout ClusterRolloutDriver, registry HostRegistry, metrics HostMetricsReader, target, id string) (restartPlan, error) {
	switch target {
	case "orchestrator":
		return orchestratorPlan(d, clusterSvc, rollout, id)
	case "host":
		return hostPlan(d, registry, metrics, id)
	}
	return restartPlan{}, errRestartTarget
}

func restartError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, errRestartTarget) {
		status = http.StatusNotFound
	}
	http.Error(w, err.Error(), status)
}

// handleRestartPlan: GET /api/v1/admin/restart/plan?target=orchestrator|host&id=…
func handleRestartPlan(d *RestartDeps, clusterSvc ClusterService, rollout ClusterRolloutDriver, registry HostRegistry, metrics HostMetricsReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d == nil {
			http.Error(w, "restart not available", http.StatusNotImplemented)
			return
		}
		if !clusterSvc.IsLeader() {
			forwardToLeader(clusterSvc, w, r)
			return
		}
		p, err := d.plan(clusterSvc, rollout, registry, metrics, r.URL.Query().Get("target"), r.URL.Query().Get("id"))
		if err != nil {
			restartError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, p)
	}
}

// handleRestartRuns: GET /api/v1/admin/restart — laufende/letzte Host-Neustarts.
func handleRestartRuns(d *RestartDeps, clusterSvc ClusterService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d == nil {
			http.Error(w, "restart not available", http.StatusNotImplemented)
			return
		}
		if !clusterSvc.IsLeader() {
			forwardToLeader(clusterSvc, w, r)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"runs": d.Hosts.Runs()})
	}
}

// handleStartRestart: POST /api/v1/admin/restart {"target","id","mode","confirm":true,"acceptOutage"}
func handleStartRestart(d *RestartDeps, clusterSvc ClusterService, rollout ClusterRolloutDriver, registry HostRegistry, metrics HostMetricsReader, domainAudit DomainAuditLogger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d == nil {
			http.Error(w, "restart not available", http.StatusNotImplemented)
			return
		}
		if !clusterSvc.IsLeader() {
			forwardToLeader(clusterSvc, w, r)
			return
		}
		var body struct {
			Target       string           `json:"target"`
			ID           string           `json:"id"`
			Mode         hostrestart.Mode `json:"mode"`
			Confirm      bool             `json:"confirm"`
			AcceptOutage bool             `json:"acceptOutage"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		if !body.Confirm {
			http.Error(w, "Bestätigung erforderlich (confirm: true)", http.StatusBadRequest)
			return
		}
		p, err := d.plan(clusterSvc, rollout, registry, metrics, body.Target, body.ID)
		if err != nil {
			restartError(w, err)
			return
		}
		if p.Blocked != "" {
			http.Error(w, "Neustart nicht möglich: "+p.Blocked, http.StatusConflict)
			return
		}
		if p.NeedsAccept && !body.AcceptOutage {
			http.Error(w, "Die Unterbrechung muss ausdrücklich hingenommen werden (acceptOutage)", http.StatusConflict)
			return
		}
		actor := actorFromRequest(r)
		audit := func() {
			logDomainAudit(domainAudit, actor, "system_update", p.ID, "restart_requested",
				map[string]any{"target": p.Target, "mode": body.Mode, "acceptOutage": body.AcceptOutage})
		}

		if p.Target == "host" {
			allowed := false
			for _, m := range p.Modes {
				allowed = allowed || m == body.Mode
			}
			if !allowed {
				http.Error(w, "diese Art des Neustarts erlaubt der Host nicht", http.StatusConflict)
				return
			}
			already := false
			for _, n := range p.Notes {
				already = already || n == "alreadyMaintenance"
			}
			audit()
			if err := d.Hosts.Start(p.ID, body.Mode, body.AcceptOutage, already); err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			return
		}

		if p.Mode == "failover" {
			_, findings, err := rollout.Start(r.Context(), clusterupdate.StartParams{Kind: clusterupdate.KindRestart, Only: p.ID, By: actor})
			if errors.Is(err, clusterupdate.ErrActive) {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if len(findings) > 0 {
				writeJSON(w, http.StatusConflict, map[string]any{"findings": findings})
				return
			}
			audit()
			w.WriteHeader(http.StatusAccepted)
			return
		}

		st := clusterSvc.Status()
		if p.ID == st.NodeID {
			err = d.LocalRestart(r.Context())
		} else if addr := st.PeerHTTPAddrs[p.ID]; addr != "" {
			err = d.ApplyMember(r.Context(), addr, st.Term)
		} else {
			err = errors.New("keine HTTP-Adresse für dieses Mitglied bekannt")
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		audit()
		w.WriteHeader(http.StatusAccepted)
	}
}
