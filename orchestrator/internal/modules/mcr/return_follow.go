package mcr

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// Anschluss des dynamischen Rückwegs (Kap. 113.6): laufende Workflows bieten Rückwege als Workflow-Ausgang mit Merkmal
// `return` an; gewählt wird nach Tally (`ChooseReturn`) und die Wahl auf den Programmeingang des Intercom-Rückwegs gelegt.
// Umgeschaltet wird als neue IS-05-Verbindung (ohne Blende).

// returnEvery: Takt der Entscheidung.
const returnEvery = time.Second

// ReturnStatus ist die Anzeige je Leitung.
type ReturnStatus struct {
	ReturnChoice
	Name  string    `json:"name"`
	Since time.Time `json:"since"`
	// Warn: warum nicht geschaltet werden konnte bzw. welche Angebote nicht taugen.
	Warn string `json:"warn,omitempty"`
	// Video: das Rückbild ist geschaltet.
	Video bool `json:"video,omitempty"`
}

type returnRun struct {
	state  ReturnState
	sig    string // zuletzt geschaltet: "<Empfänger>|<Sender>"
	status ReturnStatus
	// video: zuletzt geschaltetes Rückbild "<Empfänger>|<Sender>".
	video string
}

func dynamicPolicy(l Line) (ReturnPolicy, bool) {
	rc, ok := returnOf(l)
	if !ok || rc.Source.Type != "dynamic" {
		return ReturnPolicy{}, false
	}
	return rc.Source.ReturnPolicy, true
}

// ReturnProblem: Warum ein angebotener Ausgang nicht genommen werden darf. Nur belegbares Mix-minus zählt.
func ReturnProblem(spec workflows.ReturnSpec) string {
	switch {
	case spec.Clean:
		return ""
	case spec.MixerRole != "" && spec.AuxID != "" && spec.CommentChannel != "":
		return ""
	}
	return "Mix-minus nicht belegt (weder „enthält die Leitung nicht“ noch vollständiger N-1-Bus)"
}

type offerSource struct {
	wf   workflows.Workflow
	port workflows.InterfacePort
}

// returnOffers: alle Angebote laufender Workflows außerhalb des MCR; `sending` = Workflows, die die Leitung senden.
func returnOffers(all []workflows.Workflow, sending map[string]bool) ([]ReturnOffer, map[string]offerSource) {
	var out []ReturnOffer
	src := map[string]offerSource{}
	for _, w := range all {
		if w.Status != workflows.StatusStarted || w.Definition.Category == "mcr" || w.Definition.Interface == nil {
			continue
		}
		for _, p := range w.Definition.Interface.Outputs {
			if p.Return == nil {
				continue
			}
			if _, dup := src[w.ID]; dup {
				continue // ein Angebot je Workflow: das erste
			}
			src[w.ID] = offerSource{w, p}
			out = append(out, ReturnOffer{WorkflowID: w.ID, Name: w.Name, Output: p.Name, OnAir: sending[w.ID], Problem: ReturnProblem(*p.Return)})
		}
	}
	return out, src
}

// sendingWorkflows: welche Workflows eine der Quellen gerade auf Sendung melden.
func (rt *Runtime) sendingWorkflows(targets []string) map[string]bool {
	out := map[string]bool{}
	if rt.Tally == nil || rt.Resolve == nil {
		return out
	}
	for _, t := range targets {
		for _, g := range rt.Tally.Givers(t) {
			if wid, _, ok := rt.Resolve(g); ok {
				out[wid] = true
			}
		}
	}
	return out
}

// followReturns entscheidet und schaltet die dynamischen Rückwege eines Events.
func (rt *Runtime) followReturns(ctx context.Context, s *Service, e Event, now time.Time) {
	if rt.Intercom == nil || rt.Intercom.Svc == nil || rt.Intercom.Fabric == nil || rt.Monitor == nil || e.WorkflowID == "" {
		return
	}
	var dyn []Line
	for _, l := range e.Lines {
		if _, ok := dynamicPolicy(l); ok {
			dyn = append(dyn, l)
		}
	}
	if len(dyn) == 0 {
		return
	}
	wf, err := rt.Wf.Get(e.WorkflowID)
	if err != nil {
		return
	}
	_, roles, err := rt.definitionFor(s, e)
	if err != nil {
		return
	}
	all, err := rt.listWorkflows()
	if err != nil {
		return
	}
	for _, l := range dyn {
		policy, _ := dynamicPolicy(l)
		lr := roles[l.ID]
		var targets []string
		for _, role := range []string{lr.VideoOut(), lr.AudioOut()} {
			if inst := instanceOf(wf, role); inst != "" {
				if id, ok := rt.Monitor.NodeID(inst); ok {
					targets = append(targets, id)
				}
			}
		}
		offers, sources := returnOffers(all, rt.sendingWorkflows(targets))
		key := e.ID + "/" + l.ID
		rt.mu.Lock()
		run := rt.returns[key]
		rt.mu.Unlock()
		settled := rt.Tally != nil && rt.Tally.settled() && len(targets) > 0
		choice, state := ChooseReturn(policy, offers, run.state, now, settled)
		run.state = state
		if choice.Reason == "unknown" {
			run.status = ReturnStatus{ReturnChoice: choice, Name: run.status.Name, Since: run.status.Since}
			rt.setReturn(key, run)
			continue
		}
		var warn []string
		for _, o := range offers {
			if o.Problem != "" {
				warn = append(warn, o.Name+": "+o.Problem)
			}
		}
		name, sender := "", ""
		if lineID, ok := strings.CutPrefix(choice.Key, returnFallbackPrefix); ok {
			for _, other := range e.Lines {
				if other.ID == lineID && other.ID != l.ID {
					name = other.Name
					if inst := instanceOf(wf, roles[lineID].AudioOut()); inst != "" {
						sender, _ = rt.Intercom.Fabric.AudioSender(inst, "")
					}
				}
			}
		} else if os, ok := sources[choice.Key]; ok {
			name = os.wf.Name
			var problem string
			sender, problem = rt.offerSender(ctx, os)
			if problem != "" {
				warn = append(warn, name+": "+problem)
			}
		}
		if choice.Key != run.status.Key {
			run.status.Since = now
		}
		run.status = ReturnStatus{ReturnChoice: choice, Name: name, Since: run.status.Since}
		if err := rt.switchReturn(ctx, e, l, &run, sender); err != nil {
			warn = append(warn, err.Error())
		}
		// Rückbild: nur wenn die Leitung eine Rückleitung hat; folgt demselben Anbieter wie der Ton.
		if ret := roles[l.ID].Return; ret != "" {
			video := ""
			if os, ok := sources[choice.Key]; ok {
				video = rt.offerVideo(os)
			}
			if err := rt.switchReturnVideo(ctx, &run, instanceOf(wf, ret), video); err != nil {
				warn = append(warn, "Rückbild: "+err.Error())
			}
		}
		run.status.Video = run.video != "" && !strings.HasSuffix(run.video, "|")
		run.status.Warn = strings.Join(warn, "; ")
		rt.setReturn(key, run)
	}
}

func (rt *Runtime) setReturn(key string, run returnRun) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.returns == nil {
		rt.returns = map[string]returnRun{}
	}
	rt.returns[key] = run
}

// ReturnStatusOf: letzter Stand je Leitung eines Events (nil = kein dynamischer Rückweg).
func (rt *Runtime) ReturnStatusOf(eventID, lineID string) *ReturnStatus {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	r, ok := rt.returns[eventID+"/"+lineID]
	if !ok {
		return nil
	}
	st := r.status
	return &st
}

// offerSender stellt den N-1-Bus sicher und liefert den Tonsender des Angebots.
func (rt *Runtime) offerSender(ctx context.Context, os offerSource) (string, string) {
	spec := *os.port.Return
	if !spec.Clean {
		mixer := instanceOf(os.wf, spec.MixerRole)
		if mixer == "" {
			return "", "Mischer für den N-1-Bus läuft nicht"
		}
		if err := rt.CallMethod(ctx, mixer, "aux."+spec.AuxID+".setN1", map[string]any{"exclude": spec.CommentChannel}); err != nil {
			return "", "N-1-Bus nicht anlegbar: " + err.Error()
		}
	}
	for _, m := range os.port.Members {
		if inst := instanceOf(os.wf, m.Role); inst != "" {
			if id, ok := rt.Intercom.Fabric.AudioSender(inst, m.Port); ok {
				return id, ""
			}
		}
	}
	return "", "der angebotene Ausgang hat keinen Tonsender"
}

// offerVideo: Bildsender des Angebots ("" = das Angebot hat kein Bild).
func (rt *Runtime) offerVideo(os offerSource) string {
	for _, m := range os.port.Members {
		if inst := instanceOf(os.wf, m.Role); inst != "" {
			if id, ok := rt.Intercom.Fabric.ReturnVideoSender(inst, m.Port); ok {
				return id
			}
		}
	}
	return ""
}

// switchReturnVideo legt das Rückbild auf die Rückleitung bzw. trennt es.
func (rt *Runtime) switchReturnVideo(ctx context.Context, run *returnRun, instance, sender string) error {
	if instance == "" {
		run.video = ""
		return nil
	}
	recv, ok := rt.Intercom.Fabric.ReturnVideoReceiver(instance)
	if !ok {
		run.video = ""
		return nil // die Rückleitung nimmt kein Bild
	}
	sig := recv + "|" + sender
	if sig == run.video || (sender == "" && run.video == "") {
		return nil
	}
	var err error
	if sender == "" {
		err = rt.Intercom.Fabric.Disconnect(ctx, recv)
	} else {
		err = rt.Intercom.Fabric.Connect(ctx, sender, recv)
	}
	if err != nil {
		run.video = ""
		return err
	}
	run.video = sig
	return nil
}

// switchReturn legt `sender` auf den Programmeingang des Rückwegs; ohne Sender wird getrennt (nie bleibt ein ungeprüfter Ton liegen).
func (rt *Runtime) switchReturn(ctx context.Context, e Event, l Line, run *returnRun, sender string) error {
	rc, _ := returnOf(l)
	mode := rc.Mode
	if mode == "" {
		mode = "mix"
	}
	code, body, err := rt.Intercom.Svc.CallRole(ctx, "intercom", "event.return.create", nil, map[string]any{
		"key": ReturnKey(e, l), "event": e.ID, "name": l.Name, "mode": mode, "ttl_minutes": max(rc.TTLMinutes, 24*60)}, "mcr")
	if err != nil || code >= 300 {
		run.sig = ""
		return errIntercom
	}
	var rr returnReply
	_ = json.Unmarshal(body, &rr)
	recv, ok := rt.Intercom.Fabric.IntercomReceiver(rr.Return.RetIn)
	if !ok {
		run.sig = ""
		return errIntercomInput
	}
	sig := recv + "|" + sender
	if sig == run.sig {
		return nil
	}
	if sender == "" {
		err = rt.Intercom.Fabric.Disconnect(ctx, recv)
	} else {
		err = rt.Intercom.Fabric.Connect(ctx, sender, recv)
	}
	if err != nil {
		run.sig = ""
		return err
	}
	slog.Info("mcr: Rückweg geschaltet", "event", e.Name, "line", l.Name, "source", run.status.Name, "reason", run.status.Reason)
	run.sig = sig
	return nil
}

// ReturnLoop führt die dynamischen Rückwege nach (nur auf dem Leader).
func (rt *Runtime) ReturnLoop(ctx context.Context, s *Service) {
	t := time.NewTicker(returnEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			var linked []Event
			listed := true
			for _, st := range []string{StatePlanned, StateTesting, StateLive} {
				evs, err := s.St.ListEvents(ctx, st)
				if err != nil {
					listed = false
					continue
				}
				for _, e := range evs {
					full, err := s.St.GetEvent(ctx, e.ID)
					if err != nil {
						listed = false
						continue
					}
					linked = append(linked, full)
					if st == StatePlanned {
						continue
					}
					c, cancel := context.WithTimeout(ctx, 10*time.Second)
					rt.followReturns(c, s, full, now)
					cancel()
				}
			}
			// Nur bei vollständiger Liste: sonst würde ein Datenbankfehler laufende Sprechwege abbauen.
			if listed {
				rt.SyncLinks(ctx, s, linked, now)
			}
		}
	}
}
