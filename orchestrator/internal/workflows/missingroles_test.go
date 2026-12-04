package workflows

import (
	"reflect"
	"testing"
)

func TestFindMissingRoles(t *testing.T) {
	wf := Workflow{Status: StatusStarted, Runtime: map[string]RoleRuntime{"b": {InstanceID: "2"}, "a": {InstanceID: "1"}, "c": {InstanceID: "3"}, "leer": {}}}
	if got := FindMissingRoles(wf, map[string]bool{"3": true}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("%v", got)
	}
	if got := FindMissingRoles(wf, map[string]bool{"1": true, "2": true, "3": true}); got != nil {
		t.Fatalf("%v", got)
	}
	wf.Status = StatusStopped
	if got := FindMissingRoles(wf, nil); got != nil {
		t.Fatalf("gestoppt: %v", got)
	}
}
