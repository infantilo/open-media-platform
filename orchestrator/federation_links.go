package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	federationmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/federation"
	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

const federationLinkRole = "line"

// federationLinks baut das Ende einer Partner-Strecke als Workflow mit genau einem Leitungs-Node auf.
type federationLinks struct {
	wf    *workflows.Service
	nodes mcrNodes
}

func (f federationLinks) Create(ctx context.Context, s federationmod.LinkSpec) (string, error) {
	ports := func(names ...string) []workflows.InterfaceMember {
		out := []workflows.InterfaceMember{}
		for _, n := range names {
			out = append(out, workflows.InterfaceMember{Role: federationLinkRole, Port: n})
		}
		return out
	}
	def := workflows.Definition{Title: s.Name, Category: "federation", Tags: []string{"federation"}, Description: s.Description, Interface: &workflows.Interface{}}
	role := workflows.Role{Name: federationLinkRole, NodeType: "omp-contribution-in"}
	feed := &workflows.InterfaceFeed{WorkflowID: s.SourceWorkflow, Output: s.SourceOutput}
	switch s.Role {
	case federationmod.RoleSender:
		role.NodeType = "omp-contribution-out"
		def.Interface.Inputs = []workflows.InterfacePort{{Name: "Programm", Members: ports("Receiver 1", "Receiver 2"), Feed: feed}}
	case federationmod.RoleReturnSend: // nur Ton: „Receiver 2“
		role.NodeType = "omp-contribution-out"
		def.Interface.Inputs = []workflows.InterfacePort{{Name: "Rückton", Members: ports("Receiver 2"), Feed: feed}}
	default:
		def.Interface.Outputs = []workflows.InterfacePort{{Name: "Programm", Members: ports("Sender 1", "Sender 2")}}
	}
	def.Roles = []workflows.Role{role}
	wf, err := f.wf.Create(s.Name, def, nil, "")
	if err != nil {
		return "", err
	}
	if err := f.wf.Start(ctx, wf.ID); err != nil {
		_ = f.wf.Delete(wf.ID)
		return "", err
	}
	return wf.ID, nil
}

func (f federationLinks) Remove(ctx context.Context, id string) error {
	if err := f.wf.Stop(ctx, id, true); err != nil && !errors.Is(err, workflows.ErrNotRunning) && !errors.Is(err, workflows.ErrNotFound) {
		return err
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		wf, err := f.wf.Get(id)
		if errors.Is(err, workflows.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if wf.Status == workflows.StatusStopped || wf.Status == workflows.StatusFailed {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("Workflow stoppt nicht")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	if err := f.wf.Delete(id); err != nil && !errors.Is(err, workflows.ErrNotFound) {
		return err
	}
	return nil
}

// State: idle | ready | running | fault, aus Workflow und `contrib.state` des Nodes.
func (f federationLinks) State(ctx context.Context, id string) string {
	wf, err := f.wf.Get(id)
	switch {
	case err != nil || wf.Status == workflows.StatusFailed || wf.Status == workflows.StatusStopped:
		return federationmod.EndFault
	case wf.Status != workflows.StatusStarted:
		return federationmod.EndIdle
	}
	base, ok := f.nodes.BaseURL(wf.Runtime[federationLinkRole].InstanceID)
	if !ok {
		return federationmod.EndReady
	}
	b, code, err := f.nodes.Do(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/params/contrib.state", nil)
	var v struct {
		Value string `json:"value"`
	}
	if err != nil || code != http.StatusOK || json.Unmarshal(b, &v) != nil {
		return federationmod.EndReady
	}
	switch v.Value {
	case "playing":
		return federationmod.EndRunning
	case "error":
		return federationmod.EndFault
	}
	return federationmod.EndReady
}

// federationRoleEnv gibt den Strecken-Nodes ihre Adresse und den Ort der Passphrase-Datei.
func federationRoleEnv(m *federationmod.Module) func(workflows.Definition, workflows.Role) map[string]string {
	return func(def workflows.Definition, _ workflows.Role) map[string]string {
		ref, ok := strings.CutPrefix(def.Description, federationmod.LinkDescription)
		if !ok {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return m.LinkEnv(ctx, ref)
	}
}

// federationOnAir: hat ein Geber einen Node des Workflows auf Sendung?
func federationOnAir(wf *workflows.Service, nodes interface{ List() []registry.NodeView }, tally *mcrmod.TallyBoard) func(context.Context, string) bool {
	return func(_ context.Context, workflowID string) bool {
		w, err := wf.Get(workflowID)
		if err != nil {
			return false
		}
		instance := w.Runtime[federationLinkRole].InstanceID
		for _, n := range nodes.List() {
			if instance != "" && n.InstanceID == instance && len(tally.Givers(n.ID)) > 0 {
				return true
			}
		}
		return false
	}
}

// federationLamps veröffentlicht Tally für die Quellen angebotener Ausgänge: Wechsel sofort, der ganze Stand alle 10 s.
func federationLamps(wf *workflows.Service, nodes interface{ List() []registry.NodeView }, publish func(subject string, data []byte) error) federationmod.Lamps {
	var mu sync.Mutex
	last := map[string]map[string]bool{} // Geber → Node
	var snapshot time.Time
	return func(_ context.Context, on map[string][]federationmod.SourceRef) {
		mu.Lock()
		defer mu.Unlock()
		var views []registry.NodeView
		if len(on) > 0 {
			views = nodes.List()
		}
		next := map[string]map[string]bool{}
		for giver, refs := range on {
			next[giver] = map[string]bool{}
			for _, ref := range refs {
				w, err := wf.Get(ref.WorkflowID)
				if err != nil || w.Definition.Interface == nil {
					continue
				}
				for _, port := range w.Definition.Interface.Outputs {
					if port.Name != ref.Output {
						continue
					}
					for _, m := range port.Members {
						instance := w.Runtime[m.Role].InstanceID
						for _, n := range views {
							if instance != "" && n.InstanceID == instance {
								next[giver][n.ID] = true
							}
						}
					}
				}
			}
		}
		send := func(subject string, v any) {
			b, err := json.Marshal(v)
			if err == nil {
				err = publish(subject, b)
			}
			if err != nil {
				slog.Warn("federation: Tally nicht gesendet", "subject", subject, "error", err)
			}
		}
		tally := func(node, giver string, state bool) {
			send("omp.tally."+node, map[string]any{"on": state, "src": giver})
		}
		for giver, set := range next {
			for node := range set {
				if !last[giver][node] {
					tally(node, giver, true)
				}
			}
		}
		for giver, set := range last {
			for node := range set {
				if !next[giver][node] {
					tally(node, giver, false)
				}
			}
		}
		if time.Since(snapshot) >= 10*time.Second {
			snapshot = time.Now()
			for giver, set := range next {
				send("omp.tallystate."+giver, map[string]any{"on": slices.Sorted(maps.Keys(set))})
			}
		}
		last = next
	}
}

// ReturnSources: Ausgänge, die als N-1-Bus eines Tonmischers angegeben sind (ein „sauberer“ Ausgang zählt hier nicht).
func (f federationLinks) ReturnSources(context.Context) ([]federationmod.ReturnSource, error) {
	all, err := f.wf.List()
	if err != nil {
		return nil, err
	}
	out := []federationmod.ReturnSource{}
	for _, w := range all {
		if w.Definition.Interface == nil {
			continue
		}
		for _, p := range w.Definition.Interface.Outputs {
			if !isN1(p.Return) {
				continue
			}
			label := p.Label
			if label == "" {
				label = p.Name
			}
			out = append(out, federationmod.ReturnSource{WorkflowID: w.ID, Output: p.Name, Label: w.Name + " · " + label})
		}
	}
	return out, nil
}

func isN1(r *workflows.ReturnSpec) bool {
	return r != nil && !r.Clean && r.MixerRole != "" && r.AuxID != "" && r.CommentChannel != ""
}

type mixState struct {
	Channels []struct {
		ID     string `json:"id"`
		Source string `json:"source"`
	} `json:"channels"`
	AuxBuses []struct {
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Exclude string `json:"exclude"`
	} `json:"auxBuses"`
}

// ProveReturn misst am Mischer: N-1-Bus richtig gestellt, Partnersignal direkt auf dem herausgenommenen Kanal und sonst nirgends.
func (f federationLinks) ProveReturn(ctx context.Context, src federationmod.SourceRef, programs []string) error {
	w, err := f.wf.Get(src.WorkflowID)
	if err != nil || w.Definition.Interface == nil {
		return errors.New("der Workflow des Rücktons fehlt")
	}
	var spec *workflows.ReturnSpec
	for _, p := range w.Definition.Interface.Outputs {
		if p.Name == src.Output {
			spec = p.Return
		}
	}
	if !isN1(spec) {
		return errors.New("der Ausgang ist kein N-1-Bus")
	}
	partner := map[string]bool{}
	for _, id := range programs {
		p, err := f.wf.Get(id)
		if err != nil {
			continue
		}
		instance := p.Runtime[federationLinkRole].InstanceID
		for _, n := range f.nodes.nodes.List() {
			if instance != "" && n.InstanceID == instance {
				for _, s := range n.Senders {
					partner[s.ID] = true
				}
			}
		}
	}
	if len(partner) == 0 {
		return errors.New("das Partnersignal läuft noch nicht")
	}
	base, ok := f.nodes.BaseURL(w.Runtime[spec.MixerRole].InstanceID)
	if !ok {
		return errors.New("der Tonmischer läuft nicht")
	}
	base = strings.TrimRight(base, "/")
	read := func() (mixState, error) {
		var v struct {
			Value mixState `json:"value"`
		}
		b, code, err := f.nodes.Do(ctx, http.MethodGet, base+"/params/mixState", nil)
		if err == nil && code != http.StatusOK {
			err = errors.New("Mischer antwortet nicht")
		}
		if err == nil {
			err = json.Unmarshal(b, &v)
		}
		return v.Value, err
	}
	st, err := read()
	if err != nil {
		return errors.New("Zustand des Tonmischers nicht lesbar")
	}
	found := false
	for _, c := range st.Channels {
		if partner[c.Source] && c.ID != spec.CommentChannel {
			return errors.New("das Partnersignal liegt auch auf Kanal " + c.ID)
		}
		if c.ID == spec.CommentChannel && partner[c.Source] {
			found = true
		}
	}
	if !found {
		return errors.New("das Partnersignal liegt noch nicht auf Kanal " + spec.CommentChannel)
	}
	excluded := func(st mixState) bool {
		for _, a := range st.AuxBuses {
			if a.ID == spec.AuxID {
				return a.Kind == "n1" && a.Exclude == spec.CommentChannel
			}
		}
		return false
	}
	if excluded(st) {
		return nil
	}
	_, code, err := f.nodes.Do(ctx, http.MethodPost, base+"/methods/aux."+spec.AuxID+".setN1", map[string]any{"exclude": spec.CommentChannel})
	if err != nil || code >= 300 {
		return errors.New("N-1-Bus " + spec.AuxID + " nicht anlegbar")
	}
	if st, err = read(); err != nil || !excluded(st) {
		return errors.New("N-1-Bus " + spec.AuxID + " ist nicht aktiv")
	}
	return nil
}
