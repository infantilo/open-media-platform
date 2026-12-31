package httpapi

import "github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"

// Befunde für einen KI-Zugang. Die Texte stehen fest: Meldungen der Prüfung können Namen aus der Anlage oder aus dem Entwurf
// tragen und damit eingeschleuste Anweisungen. Die KI bekommt Kennung, Fundstelle, festen Text und erlaubte Werte.
var agentIssueTexts = map[string]string{
	"invalid-graph":           "The step graph is invalid (start step, unknown or unreachable steps, duplicate ids).",
	"unknown-step-type":       "Unknown step type. Use one of the allowed values.",
	"config-not-object":       "The step config must be a JSON object.",
	"missing-field":           "A required config field is missing.",
	"wrong-type":              "This config field has the wrong type.",
	"not-allowed":             "This value is not allowed here.",
	"unknown-config-field":    "Unknown config field; it is ignored.",
	"invalid-expression":      "This expression cannot be compiled.",
	"external-effect":         "This step calls external targets or programs; a person must check it.",
	"unknown-node-type":       "This node type is not in the catalog. Use one of the allowed values.",
	"role-required":           "The definition needs at least one role.",
	"role-fields":             "Every role needs a name and a nodeType.",
	"duplicate-role":          "Role names must be unique.",
	"unknown-format":          "Unknown video format. Use one of the allowed values.",
	"invalid-healing":         "The self-healing settings are invalid.",
	"invalid-sync":            "The synchronisation settings are invalid.",
	"invalid-domain":          "A domain name on a role is invalid.",
	"invalid-role-group":      "A role group is invalid.",
	"invalid-env":             "An environment variable of this role is not allowed.",
	"io-port":                 "requiredIoPort needs a cardType and a direction.",
	"unknown-role":            "The connection refers to a role that does not exist.",
	"single-input":            "This role accepts at most one incoming connection.",
	"invalid-interface":       "The workflow interface refers to unknown roles or ports, or is incomplete.",
	"invalid-standby":         "Standby must refer to another role of the same nodeType; no chains, one standby per role.",
	"unknown-escalation":      "Unknown placement escalation. Use one of the allowed values.",
	"unknown-on-host-failure": "Unknown onHostFailure value. Use one of the allowed values.",
	"invalid-schedule":        "A schedule needs an action and, depending on its kind, a time, time of day and weekday.",
	"invalid-definition":      "The definition is invalid.",
	"unknown-host":            "A role refers to a host that does not exist; a host is chosen automatically at start.",
	"unknown-group":           "A role binding refers to a group that does not exist; it will not be created.",
	"no-version":              "The content carries no version.",
	"newer-file":              "The content comes from a newer version; unknown functions are lost.",
	"older-file":              "The content comes from an older version; defaults are filled in.",
	"unknown-fields":          "These fields are unknown and will be dropped.",
	"replace-running":         "A workflow with this name is running; replacing it takes effect at the next start.",
	"replace-blocked":         "A workflow with this name cannot be replaced in its current state.",
	"has-schedules":           "The draft contains schedules; they start and stop on their own once saved.",
	"no-workflows":            "Workflows are not available here.",
	"unknown-placeholder":     "The content contains placeholders that cannot be resolved (any more).",
	"withheld-values":         "The content contains withheld values from a filtered response; it would overwrite real values.",
	"unknown-asset":           "This asset does not exist.",
	"no-asset":                "An entry needs an assetId, or kind \"hold\".",
	"invalid-playlist":        "The playlist is invalid (number of entries, durations or marks).",
}

// processIssueText: Anzeigetexte der Prozessbefunde für Menschen.
var processIssueText = map[string]string{
	"invalid-graph":        "Der Schrittgraph ist ungültig (Startschritt, unbekannte oder unerreichbare Schritte, doppelte IDs).",
	"unknown-step-type":    "Unbekannter Schritttyp.",
	"config-not-object":    "Die Schritt-Konfiguration ist kein Objekt.",
	"missing-field":        "Ein Pflichtfeld fehlt.",
	"wrong-type":           "Ein Feld hat den falschen Typ.",
	"not-allowed":          "Ein Wert ist hier nicht erlaubt.",
	"unknown-config-field": "Unbekanntes Feld; es wird ignoriert.",
	"invalid-expression":   "Ein Ausdruck lässt sich nicht übersetzen.",
	"external-effect":      "Dieser Schritt ruft fremde Ziele oder Programme auf: vor der Übernahme prüfen.",
}

func agentIssueViews(issues []agentaccess.ProposalIssue) []map[string]any {
	out := []map[string]any{}
	for _, i := range issues {
		code := i.Code
		if i.Reason != "" {
			code = i.Reason
		}
		v := map[string]any{"level": i.Level, "code": code, "message": agentIssueTexts[code]}
		if i.Path != "" {
			v["path"] = i.Path
		}
		if len(i.Allowed) > 0 {
			v["allowed"] = i.Allowed
		}
		out = append(out, v)
	}
	return out
}
