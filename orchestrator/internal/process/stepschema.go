package process

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/expr-lang/expr"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/apidoc"
)

// Beschreibung und Prüfung der Schritt-Konfigurationen. Das Speichern eines Prozesses bleibt unverändert (Validate prüft nur
// den Graphen); Lint ist strenger und gilt für Vorschläge und Prüfläufe, damit ein Entwurf nicht erst beim Ausführen scheitert.

// StepField ist ein Feld einer Schritt-Konfiguration.
type StepField struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"` // string | integer | boolean | object | array | any
	Required bool     `json:"required,omitempty"`
	Allowed  []string `json:"allowed,omitempty"`
	Note     string   `json:"note,omitempty"`
}

// StepSchema beschreibt einen Schritttyp.
type StepSchema struct {
	Type   StepType    `json:"type"`
	Note   string      `json:"note"`
	Fields []StepField `json:"fields"`
	// Example ist eine gültige Konfiguration.
	Example json.RawMessage `json:"example,omitempty"`
	// ExternalEffect: der Schritt ruft fremde Ziele oder Programme auf; ein Mensch soll ihn vor der Übernahme ansehen.
	ExternalEffect bool `json:"externalEffect,omitempty"`
}

func ex(s string) json.RawMessage { return json.RawMessage(s) }

var stepSchemas = []StepSchema{
	{Type: StepTypeWait, Note: "Wartet ab Schrittbeginn.", Fields: []StepField{{Name: "seconds", Type: "integer", Required: true}}, Example: ex(`{"seconds":60}`)},
	{Type: StepTypeTimer, Note: "Wie wait.", Fields: []StepField{{Name: "seconds", Type: "integer", Required: true}}, Example: ex(`{"seconds":60}`)},
	{Type: StepTypeParallel, Note: "Verzweigt ohne Bedingung auf alle next-Schritte.", Fields: []StepField{}},
	{Type: StepTypeJoin, Note: "Wartet auf alle Vorgänger.", Fields: []StepField{}},
	{Type: StepTypeCompensation, Note: "Wird nur über compensationStepId erreicht.", Fields: []StepField{}},
	{Type: StepTypeHumanTask, Note: "Aufgabe für eine Person; das Ergebnis wählt einen Zweig (branches).", Fields: humanFields, Example: ex(`{"title":"Material prüfen","role":"redaktion"}`)},
	{Type: StepTypeApproval, Note: "Freigabe durch eine Person; branches nach Entscheidung.", Fields: humanFields, Example: ex(`{"title":"Sendefreigabe","role":"chefin-vom-dienst"}`)},
	{Type: StepTypeSubworkflow, Note: "Startet einen anderen Prozess und wartet.", Fields: []StepField{{Name: "processDefinitionId", Type: "string", Required: true}, {Name: "processVersionId", Type: "string"}, {Name: "input", Type: "any"}}},
	{Type: StepTypeNotification, Note: "Meldet ein Ereignis auf dem Bus.", Fields: []StepField{{Name: "subject", Type: "string", Required: true}, {Name: "payload", Type: "any"}}, Example: ex(`{"subject":"omp.process.done"}`)},
	{Type: StepTypeCondition, Note: "Zwei Zweige nach einem Ausdruck über input und outputs.", Fields: []StepField{{Name: "expression", Type: "string", Required: true}, {Name: "trueLabel", Type: "string", Note: "Vorgabe true"}, {Name: "falseLabel", Type: "string", Note: "Vorgabe false"}}, Example: ex(`{"expression":"input.duration > 60"}`)},
	{Type: StepTypeBranch, Note: "Mehrere Zweige; der erste zutreffende Fall gilt.", Fields: []StepField{{Name: "cases", Type: "array", Required: true, Note: "[{expression,label}]"}, {Name: "defaultLabel", Type: "string"}}, Example: ex(`{"cases":[{"expression":"input.kind == 'live'","label":"live"}],"defaultLabel":"other"}`)},
	{Type: StepTypeServiceCall, Note: "HTTP-Aufruf eines Dienstes.", ExternalEffect: true, Fields: []StepField{{Name: "url", Type: "string", Required: true}, {Name: "method", Type: "string", Note: "Vorgabe GET"}, {Name: "headers", Type: "object"}, {Name: "body", Type: "any"}, {Name: "timeoutSeconds", Type: "integer"}}, Example: ex(`{"url":"http://dienst.lokal/api","method":"POST"}`)},
	{Type: StepTypeScript, Note: "Programm aus der Freigabeliste der Anlage.", ExternalEffect: true, Fields: []StepField{{Name: "command", Type: "string", Required: true}, {Name: "args", Type: "array"}, {Name: "timeoutSeconds", Type: "integer"}, {Name: "target", Type: "string"}}, Example: ex(`{"command":"ffprobe","args":["-version"]}`)},
	{Type: StepTypeMediaFunction, Note: "Ruft eine Methode eines Nodes auf oder setzt einen Parameter. Entweder method, param oder fromStep.", Fields: []StepField{{Name: "instanceId", Type: "string"}, {Name: "method", Type: "string"}, {Name: "args", Type: "object"}, {Name: "param", Type: "string"}, {Name: "value", Type: "any"}, {Name: "fromStep", Type: "string"}}, Example: ex(`{"instanceId":"<instance id>","method":"take"}`)},
	{Type: StepTypeFileTransfer, Note: "Dateien zwischen Dateiorten übertragen.", ExternalEffect: true, Fields: []StepField{{Name: "mode", Type: "string", Required: true, Allowed: []string{"copy", "move"}}, {Name: "srcRoot", Type: "string", Required: true}, {Name: "paths", Type: "array", Required: true}, {Name: "pattern", Type: "string"}, {Name: "minAgeSeconds", Type: "integer"}, {Name: "dstRoot", Type: "string", Required: true}, {Name: "dstDir", Type: "string"}, {Name: "conflict", Type: "string", Allowed: []string{"skip", "overwrite", "rename"}}}, Example: ex(`{"mode":"copy","srcRoot":"<root id>","paths":["a.mxf"],"dstRoot":"<root id>"}`)},
	{Type: StepTypeSubtitles, Note: "Untertitel aus der Tonspur erzeugen (file oder assetId).", Fields: []StepField{{Name: "file", Type: "string"}, {Name: "assetId", Type: "string"}, {Name: "track", Type: "integer"}, {Name: "language", Type: "string"}, {Name: "speakers", Type: "integer"}, {Name: "names", Type: "any"}, {Name: "word", Type: "string"}, {Name: "style", Type: "string", Allowed: []string{"colon", "bracket", "dash"}}, {Name: "name", Type: "string"}}, Example: ex(`{"assetId":"<asset id>","language":"de"}`)},
	{Type: StepTypeMaterialize, Note: "Bringt Asset-Medien zu einem Player; die Angaben kommen aus der Eingabe des Laufs, nicht aus config.", Fields: []StepField{}},
}

var humanFields = []StepField{{Name: "title", Type: "string", Required: true}, {Name: "description", Type: "string"}, {Name: "assignee", Type: "string"}, {Name: "role", Type: "string"}, {Name: "priority", Type: "string"}, {Name: "chooseFunction", Type: "boolean"}, {Name: "controls", Type: "array"}}

// StepSchemas liefert alle bekannten Schritttypen in fester Reihenfolge.
func StepSchemas() []StepSchema { return stepSchemas }

// StepSchemaFor sucht den Schritttyp.
func StepSchemaFor(t StepType) (StepSchema, bool) {
	for _, s := range stepSchemas {
		if s.Type == t {
			return s, true
		}
	}
	return StepSchema{}, false
}

// Finding ist ein Befund an einer Prozess-Definition. Message nennt keine Namen aus der Definition; Path die Fundstelle.
type Finding struct {
	Level   string // error | warn
	Reason  string
	Path    string
	Allowed []string
}

// Lint prüft Graph und Schritt-Konfigurationen und liefert alle Befunde.
func Lint(d Definition) []Finding {
	var out []Finding
	add := func(level, reason, path string, allowed []string) {
		out = append(out, Finding{Level: level, Reason: reason, Path: path, Allowed: allowed})
	}
	if err := d.Validate(); err != nil {
		add("error", "invalid-graph", "steps", nil)
	}
	types := make([]string, 0, len(stepSchemas))
	for _, s := range stepSchemas {
		types = append(types, string(s.Type))
	}
	for n, step := range d.Steps {
		at := fmt.Sprintf("steps[%d]", n)
		schema, ok := StepSchemaFor(step.Type)
		if !ok {
			add("error", "unknown-step-type", at+".type", types)
			continue
		}
		cfg := map[string]any{}
		if len(step.Config) > 0 && json.Unmarshal(step.Config, &cfg) != nil {
			add("error", "config-not-object", at+".config", nil)
			continue
		}
		names := make([]string, 0, len(schema.Fields))
		for _, f := range schema.Fields {
			names = append(names, f.Name)
			v, present := cfg[f.Name]
			path := at + ".config." + f.Name
			if !present || v == nil || v == "" {
				if f.Required {
					add("error", "missing-field", path, nil)
				}
				continue
			}
			if !fieldTypeOK(f.Type, v) {
				add("error", "wrong-type", path, []string{f.Type})
			}
			if s, isText := v.(string); isText && len(f.Allowed) > 0 && !strings.Contains(s, "${") && !slices.Contains(f.Allowed, s) {
				add("error", "not-allowed", path, f.Allowed)
			}
		}
		var unknown []string
		for k := range cfg {
			if !slices.Contains(names, k) {
				unknown = append(unknown, k)
			}
		}
		if sort.Strings(unknown); len(unknown) > 0 && step.Type != StepTypeMaterialize {
			add("warn", "unknown-config-field", at+".config", names)
		}
		lintExpressions(step, cfg, at, add)
		if schema.ExternalEffect {
			add("warn", "external-effect", at, nil)
		}
	}
	return out
}

func lintExpressions(step Step, cfg map[string]any, at string, add func(level, reason, path string, allowed []string)) {
	check := func(v any, path string) {
		s, ok := v.(string)
		if !ok || s == "" {
			return
		}
		// Nur übersetzen, nie ausführen.
		if _, err := expr.Compile(s, expr.AllowUndefinedVariables()); err != nil {
			add("error", "invalid-expression", path, nil)
		}
	}
	switch step.Type {
	case StepTypeCondition:
		check(cfg["expression"], at+".config.expression")
	case StepTypeBranch:
		cases, _ := cfg["cases"].([]any)
		for i, c := range cases {
			m, _ := c.(map[string]any)
			path := fmt.Sprintf("%s.config.cases[%d]", at, i)
			if m == nil || m["label"] == nil || m["expression"] == nil {
				add("error", "missing-field", path, []string{"expression", "label"})
				continue
			}
			check(m["expression"], path+".expression")
		}
	}
}

// fieldTypeOK akzeptiert bei Zahlen und Wahrheitswerten auch Platzhalter („${…}“), die erst beim Lauf ersetzt werden.
func fieldTypeOK(typ string, v any) bool {
	if s, ok := v.(string); ok && strings.Contains(s, "${") {
		return true
	}
	switch typ {
	case "string":
		_, ok := v.(string)
		return ok
	case "integer":
		if s, ok := v.(string); ok {
			_, err := json.Number(s).Int64()
			return err == nil
		}
		f, ok := v.(float64)
		return ok && f == float64(int64(f))
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	}
	return true
}

// DefinitionSchema beschreibt eine Prozess-Definition samt aller Schritttypen.
func DefinitionSchema() map[string]any {
	schema, components := apidoc.Schema(Definition{})
	return map[string]any{
		"schema":     schema,
		"components": map[string]any{"schemas": components},
		"rules": []string{
			"startStepId names one step; every other step needs a predecessor (next or branches), except compensation steps",
			"step ids are unique; config depends on the step type, see steps",
			"text values may contain ${input.x} or ${outputs.stepId.x}",
		},
		"steps":   StepSchemas(),
		"example": json.RawMessage(`{"startStepId":"check","steps":[{"id":"check","type":"approval","config":{"title":"Freigabe"},"branches":{"approved":"notify"}},{"id":"notify","type":"notification","config":{"subject":"omp.process.done"}}]}`),
	}
}
