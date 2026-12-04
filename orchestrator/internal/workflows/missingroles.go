package workflows

import "sort"

// FindMissingRoles liefert die Rollen eines gestarteten Workflows, deren Instanz nicht in running steht.
func FindMissingRoles(wf Workflow, running map[string]bool) []string {
	if wf.Status != StatusStarted {
		return nil
	}
	var out []string
	for role, rt := range wf.Runtime {
		if rt.InstanceID != "" && !running[rt.InstanceID] {
			out = append(out, role)
		}
	}
	sort.Strings(out)
	return out
}
