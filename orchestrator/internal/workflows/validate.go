package workflows

import "fmt"

// Problem ist ein einzelner Fehler einer Definition: Fundstelle, stabile Kennung und – wo es eine geschlossene Auswahl gibt –
// die erlaubten Werte. Err trägt den bisherigen Fehlertext (samt Namen aus der Definition).
type Problem struct {
	Path    string
	Reason  string
	Allowed []string
	Err     error
}

// validate liefert den ersten Fehler einer Definition (Verhalten wie bisher).
func validate(def Definition) error {
	if p := Problems(def); len(p) > 0 {
		return p[0].Err
	}
	return nil
}

// Problems prüft eine Definition vollständig und liefert alle Fehler in fester Reihenfolge.
func Problems(def Definition) []Problem {
	var problems []Problem
	bad := func(path, reason string, allowed []string, format string, args ...any) {
		problems = append(problems, Problem{Path: path, Reason: reason, Allowed: allowed, Err: fmt.Errorf("%w: "+format, append([]any{ErrValidation}, args...)...)})
	}
	sub := func(path, reason string, err error) {
		if err != nil {
			problems = append(problems, Problem{Path: path, Reason: reason, Err: err})
		}
	}
	if len(def.Roles) == 0 {
		bad("roles", "role-required", nil, "at least one role required")
	}
	if def.Settings.ProgramFormat != "" {
		if _, ok := standardFormats[def.Settings.ProgramFormat]; !ok {
			bad("settings.programFormat", "unknown-format", StandardFormatNames(), "settings reference unknown format %q (not one of %v)", def.Settings.ProgramFormat, StandardFormatNames())
		}
	}
	sub("settings.healing", "invalid-healing", validateHealing(def.Settings.Healing))
	sub("settings", "invalid-sync", validateSync(def.Settings))
	sub("roles", "invalid-domain", validateDomainNames(def))
	sub("roleGroups", "invalid-role-group", validateRoleGroups(pruneRoleGroups(def)))
	nodeTypeByRole := map[string]string{}
	for n, r := range def.Roles {
		at := fmt.Sprintf("roles[%d]", n)
		if r.Name == "" || r.NodeType == "" {
			bad(at, "role-fields", nil, "role name and nodeType required")
			continue
		}
		if _, ok := nodeTypeByRole[r.Name]; ok {
			bad(at+".name", "duplicate-role", nil, "duplicate role name %q", r.Name)
		}
		if r.Format != "" {
			if _, ok := standardFormats[r.Format]; !ok {
				bad(at+".format", "unknown-format", StandardFormatNames(), "role %q references unknown format %q (not one of %v)", r.Name, r.Format, StandardFormatNames())
			}
		}
		if err := validateRoleEnv(r); err != nil {
			bad(at+".env", "invalid-env", nil, "%v", err)
		}
		if r.RequiredIOPort != nil {
			if r.RequiredIOPort.CardType == "" {
				bad(at+".requiredIoPort.cardType", "io-port", nil, "role %q requiredIoPort needs a cardType", r.Name)
			}
			if r.RequiredIOPort.Direction != "in" && r.RequiredIOPort.Direction != "out" && r.RequiredIOPort.Direction != "both" {
				bad(at+".requiredIoPort.direction", "io-port", []string{"in", "out", "both"}, "role %q requiredIoPort.direction must be \"in\", \"out\" or \"both\", got %q", r.Name, r.RequiredIOPort.Direction)
			}
		}
		nodeTypeByRole[r.Name] = r.NodeType
	}
	// Crosspoint-Zielrollen (s. Connection-Doku in types.go) haben genau
	// einen aktiven Eingang — mehr als eine eingehende Connection wäre
	// eine unauflösbare Mehrdeutigkeit ("welcher Sender gewinnt beim
	// Start?"), anders als bei Receiver-Zielen, wo mehrere Connections
	// auf verschiedene Receiver-Labels durchaus gültig sind.
	crosspointTargets := map[string]bool{}
	for n, c := range def.Connections {
		at := fmt.Sprintf("connections[%d]", n)
		if _, ok := nodeTypeByRole[c.FromRole]; !ok {
			bad(at+".fromRole", "unknown-role", nil, "connection references unknown role %q", c.FromRole)
		}
		if _, ok := nodeTypeByRole[c.ToRole]; !ok {
			bad(at+".toRole", "unknown-role", nil, "connection references unknown role %q", c.ToRole)
		}
		if _, ok := crosspointByNodeType[nodeTypeByRole[c.ToRole]]; ok {
			if crosspointTargets[c.ToRole] {
				bad(at+".toRole", "single-input", nil, "role %q accepts at most one incoming connection (crosspoint target)", c.ToRole)
			}
			crosspointTargets[c.ToRole] = true
		}
	}
	sub("interface", "invalid-interface", validateInterface(def.Interface, nodeTypeByRole))
	// K7 Teil 4 (Hot-Standby, docs/END-GOAL-FEATURES.md §7.4): StandbyFor
	// muss eine andere, existierende Rolle desselben NodeTypes referenzieren
	// — keine Selbstreferenz, keine Ketten (eine Rolle ist entweder Primär-
	// oder Standby-Rolle, nie beides), höchstens ein Standby pro Primärrolle.
	roleByName := map[string]Role{}
	for _, r := range def.Roles {
		roleByName[r.Name] = r
	}
	standbyOfPrimary := map[string]string{} // primaryRole -> standbyRole (Eindeutigkeit)
	for n, r := range def.Roles {
		at := fmt.Sprintf("roles[%d].standbyFor", n)
		if r.StandbyLive && r.StandbyFor == "" {
			bad(at, "invalid-standby", nil, "role %q sets standbyLive but is not a standby role (standbyFor empty)", r.Name)
		}
		if r.StandbyFor == "" {
			continue
		}
		if r.StandbyFor == r.Name {
			bad(at, "invalid-standby", nil, "role %q cannot be a standby for itself", r.Name)
			continue
		}
		primary, ok := roleByName[r.StandbyFor]
		if !ok {
			bad(at, "invalid-standby", nil, "role %q references unknown standbyFor role %q", r.Name, r.StandbyFor)
			continue
		}
		if primary.NodeType != r.NodeType {
			bad(at, "invalid-standby", nil, "standby role %q (%s) must match nodeType of %q (%s)", r.Name, r.NodeType, r.StandbyFor, primary.NodeType)
			continue
		}
		if primary.StandbyFor != "" {
			bad(at, "invalid-standby", nil, "role %q is itself a standby role, cannot have a standby (no chains)", r.StandbyFor)
			continue
		}
		if existing, ok := standbyOfPrimary[r.StandbyFor]; ok {
			bad(at, "invalid-standby", nil, "role %q already has a standby role %q, at most one standby per primary", r.StandbyFor, existing)
			continue
		}
		standbyOfPrimary[r.StandbyFor] = r.Name
	}

	// D6 Teil 4 (ARCHITECTURE.md §6.1 Erweiterung 2026-07-13 Punkt 2):
	// nur die drei dokumentierten Eskalationsstufen sind gültig — leer
	// zählt als "advisory" (Default, s. Role.Placement-Doku), kein
	// eigener Sonderfall nötig.
	for n, r := range def.Roles {
		at := fmt.Sprintf("roles[%d].placement", n)
		switch esc := r.PlacementEscalation(); esc {
		case EscalationAdvisory, EscalationAutoConfirmWindow, EscalationAuto, EscalationPinned:
		default:
			bad(at+".escalation", "unknown-escalation", []string{EscalationAdvisory, EscalationAutoConfirmWindow, EscalationAuto, EscalationPinned}, "role %q has unknown placement escalation %q", r.Name, esc)
		}
		if r.Placement != nil {
			switch r.Placement.OnHostFailure {
			case "", HostFailureRelocate, HostFailureStay:
			default:
				bad(at+".onHostFailure", "unknown-on-host-failure", []string{HostFailureRelocate, HostFailureStay}, "role %q has unknown onHostFailure %q", r.Name, r.Placement.OnHostFailure)
			}
		}
	}

	for n, sched := range def.Schedules {
		sub(fmt.Sprintf("schedules[%d]", n), "invalid-schedule", validateSchedule(sched))
	}
	return problems
}
