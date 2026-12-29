package main

import (
	"reflect"
	"slices"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
)

func TestMissingWiring(t *testing.T) {
	a := &app{}
	m := a.missing()
	for _, want := range []string{"database", "workflowSvc", "serviceToken", "clusterNode"} {
		if !slices.Contains(m, want) {
			t.Errorf("%s not reported: %v", want, m)
		}
	}
	if slices.Contains(m, "nc") {
		t.Error("optional field reported")
	}
	for name := range optionalAppFields {
		if _, ok := reflect.TypeOf(app{}).FieldByName(name); !ok {
			t.Errorf("optionalAppFields: no field %q", name)
		}
	}
	a.launcherSvc = &launcher.Launcher{}
	if !slices.Contains(a.missing(), "launcherSvc.SetStartReserver") {
		t.Error("unwired setter not reported")
	}
}
