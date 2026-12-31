package process

import (
	"encoding/json"
	"testing"
)

// Jeder Typ, für den die Engine oder die Verdrahtung einen Executor registriert, hat ein Schema; jedes Beispiel ist fehlerfrei.
func TestStepSchemasCoverRegisteredTypes(t *testing.T) {
	for _, typ := range []StepType{StepTypeWait, StepTypeTimer, StepTypeParallel, StepTypeJoin, StepTypeHumanTask, StepTypeApproval, StepTypeSubworkflow,
		StepTypeNotification, StepTypeCondition, StepTypeBranch, StepTypeServiceCall, StepTypeScript, StepTypeMediaFunction, StepTypeFileTransfer, StepTypeSubtitles, StepTypeMaterialize} {
		if _, ok := StepSchemaFor(typ); !ok {
			t.Errorf("kein Schema für %s", typ)
		}
	}
	for _, s := range StepSchemas() {
		if s.Example == nil {
			continue
		}
		d := Definition{StartStepID: "a", Steps: []Step{{ID: "a", Type: s.Type, Config: s.Example}}}
		for _, f := range Lint(d) {
			if f.Level == "error" {
				t.Errorf("%s: Beispiel fehlerhaft: %+v", s.Type, f)
			}
		}
	}
}

func TestLintFindsAllProblems(t *testing.T) {
	d := Definition{StartStepID: "a", Steps: []Step{
		{ID: "a", Type: "zaubern", Next: []string{"b"}},
		{ID: "b", Type: StepTypeCondition, Config: json.RawMessage(`{"expression":"input.x >"}`), Next: []string{"c"}},
		{ID: "c", Type: StepTypeScript, Config: json.RawMessage(`{"args":"x","zusatz":1}`)},
	}}
	got := map[string]string{}
	for _, f := range Lint(d) {
		got[f.Reason] = f.Path
	}
	for reason, path := range map[string]string{"unknown-step-type": "steps[0].type", "invalid-expression": "steps[1].config.expression", "missing-field": "steps[2].config.command",
		"wrong-type": "steps[2].config.args", "unknown-config-field": "steps[2].config", "external-effect": "steps[2]"} {
		if got[reason] != path {
			t.Errorf("%s: %q, erwartet %q (alle: %v)", reason, got[reason], path, got)
		}
	}
}
