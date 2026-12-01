package mcr

import (
	"context"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

func TestReturnOffersOnlyFromRunningForeignWorkflowsWithProvenMixMinus(t *testing.T) {
	port := func(r *workflows.ReturnSpec) *workflows.Interface {
		return &workflows.Interface{Outputs: []workflows.InterfacePort{{Name: "PGM"}, {Name: "Rückweg", Return: r, Members: []workflows.InterfaceMember{{Role: "mix"}}}}}
	}
	wf := func(id, status, category string, ifc *workflows.Interface) workflows.Workflow {
		return workflows.Workflow{ID: id, Name: id, Status: status, Definition: workflows.Definition{Category: category, Interface: ifc}}
	}
	all := []workflows.Workflow{
		wf("clean", workflows.StatusStarted, "", port(&workflows.ReturnSpec{Clean: true})),
		wf("n1", workflows.StatusStarted, "", port(&workflows.ReturnSpec{MixerRole: "mix", AuxID: "1", CommentChannel: "3"})),
		wf("halb", workflows.StatusStarted, "", port(&workflows.ReturnSpec{MixerRole: "mix", AuxID: "1"})),
		wf("aus", workflows.StatusStopped, "", port(&workflows.ReturnSpec{Clean: true})),
		wf("event", workflows.StatusStarted, "mcr", port(&workflows.ReturnSpec{Clean: true})),
		wf("ohne", workflows.StatusStarted, "", &workflows.Interface{Outputs: []workflows.InterfacePort{{Name: "PGM"}}}),
	}
	offers, src := returnOffers(all, map[string]bool{"n1": true})
	if len(offers) != 3 || len(src) != 3 {
		t.Fatalf("%+v", offers)
	}
	got := map[string]ReturnOffer{}
	for _, o := range offers {
		got[o.WorkflowID] = o
	}
	if got["clean"].Problem != "" || got["n1"].Problem != "" || !got["n1"].OnAir || got["halb"].Problem == "" {
		t.Fatalf("%+v", got)
	}
	l := Line{ID: "l1", Name: "L1", Intercom: []byte(`{"return":{"source":{"type":"dynamic","policy":"newest","order":["clean"],"holdSec":5}}}`)}
	p, ok := dynamicPolicy(l)
	if !ok || p.Policy != ReturnNewest || p.HoldSec != 5 || p.Order[0] != "clean" {
		t.Fatalf("%+v %v", p, ok)
	}
	if plan := PlanReturn(l, []Line{l}); plan.Action != "dynamic" || plan.Warn != "" {
		t.Fatalf("%+v", plan)
	}
	l.Intercom = []byte(`{"return":{"source":{"type":"dynamic","policy":"irgendwas"}}}`)
	if plan := PlanReturn(l, []Line{l}); plan.Action != "warn" {
		t.Fatalf("%+v", plan)
	}
}

func TestReturnVideoFollowsAndDisconnects(t *testing.T) {
	fab := &fakeFabric{}
	rt := &Runtime{Intercom: &Intercom{Fabric: fab}}
	var run returnRun
	step := func(sender string) {
		t.Helper()
		if err := rt.switchReturnVideo(context.Background(), &run, "ret", sender); err != nil {
			t.Fatal(err)
		}
	}
	step("")   // nichts zu tun
	step("v1") // verbinden
	step("v1") // unverändert
	step("v2") // wechseln
	step("")   // trennen
	got := strings.Join(fab.connects, ",")
	if len(fab.connects) != 3 || !strings.Contains(got, "v1") || !strings.Contains(got, "v2") || !strings.Contains(got, "trennen>vrecv-ret") {
		t.Fatal(got)
	}
}
