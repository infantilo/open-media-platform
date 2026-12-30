package mcr

// assignRoleBases hält den Rollennamen jeder Leitung fest: bekannte Leitungen behalten ihren (ohne gespeicherten: den aus ihrem
// bisherigen Namen), neue bekommen einen aus dem aktuellen Namen, der noch frei ist. Angaben des Aufrufers zählen nicht.
func assignRoleBases(before, after []Line) {
	used := map[string]bool{}
	old := map[string]string{}
	for i, l := range before {
		old[l.ID] = lineBase(l, i, used)
	}
	used = map[string]bool{}
	for i := range after {
		after[i].RoleBase = old[after[i].ID]
		if after[i].RoleBase != "" {
			used[after[i].RoleBase] = true
		}
	}
	for i := range after {
		if after[i].RoleBase == "" {
			after[i].RoleBase = lineBase(Line{Name: after[i].Name}, i, used)
		}
	}
}
