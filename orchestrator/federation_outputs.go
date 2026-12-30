package main

import (
	"strings"

	federationmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/federation"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// federationOutputs zeigt der Föderation die benannten Workflow-Ausgänge (Kapitel 88).
type federationOutputs struct{ wf *workflows.Service }

func (f federationOutputs) List() ([]federationmod.OutputRef, error) {
	list, err := f.wf.ListShared()
	if err != nil {
		return nil, err
	}
	out := []federationmod.OutputRef{}
	for _, w := range list {
		if w.Definition.Interface == nil {
			continue
		}
		for _, p := range w.Definition.Interface.Outputs {
			out = append(out, federationmod.OutputRef{WorkflowID: w.ID, WorkflowName: w.Name, Output: p.Name, Label: p.Label})
		}
	}
	return out, nil
}

func (f federationOutputs) Resolve(workflowID, output string) (federationmod.OutputRef, bool) {
	ifc, err := f.wf.ResolveInterface(workflowID)
	if err != nil {
		return federationmod.OutputRef{}, false
	}
	for _, p := range ifc.Outputs {
		if p.Name != output {
			continue
		}
		ref := federationmod.OutputRef{WorkflowID: workflowID, WorkflowName: ifc.WorkflowName, Output: output, Label: p.Label, Available: p.Available}
		seen := map[string]bool{}
		for _, m := range p.Members {
			kind := m.Format[strings.LastIndex(m.Format, ":")+1:]
			if (kind == "video" || kind == "audio" || kind == "data") && !seen[kind] {
				seen[kind] = true
				ref.Media = append(ref.Media, kind)
			}
		}
		return ref, true
	}
	return federationmod.OutputRef{}, false
}
