// Prozess-Schritt „Dateiübertragung“ (Kap. 124): kopiert oder verschiebt Dateien zwischen den Speicherorten des Datei-Moduls (auch
// zwischen Hosts). Die Arbeit macht das Datei-Modul mit allen seinen Sperren (nie mit „Erzwingen“); der Schritt startet die Übertragung
// und wartet (ErrStepWaiting), bis sie fertig ist.
package process

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// StepTypeFileTransfer: Dateien kopieren/verschieben.
const StepTypeFileTransfer StepType = "file_transfer"

// FileTransferConfig ist die ausgewertete Konfiguration eines Schritts.
type FileTransferConfig struct {
	Mode    string // copy | move
	SrcRoot string
	// Paths: Dateien oder Ordner, relativ zum Quellort. Mit Pattern sind es Ordner ("" = Wurzel).
	Paths   []string
	Pattern string // Namensmuster, mehrere mit Komma („*.mxf,*.mov“)
	// MinAgeSeconds: nur mit Pattern — jüngere Dateien bleiben liegen (werden vielleicht noch geschrieben).
	MinAgeSeconds int
	DstRoot       string
	DstDir        string
	Conflict      string // skip | overwrite | rename
}

// FileTransferResult ist die Ausgabe des Schritts.
type FileTransferResult struct {
	TransferID string   `json:"transferId,omitempty"`
	Files      int      `json:"files"`
	Skipped    int      `json:"skipped"`
	Bytes      int64    `json:"bytes"`
	Paths      []string `json:"paths"`             // Zielpfade relativ zum Zielort (höchstens 100)
	FirstPath  string   `json:"firstPath"`         // absoluter Pfad der ersten Zieldatei
	Omitted    []string `json:"omitted,omitempty"` // mit Muster: ausgelassene Dateien samt Grund
}

// FileTransferService verbindet den Schritt mit dem Datei-Modul. Step wird je Abfrage gerufen: der erste Aufruf startet die
// Übertragung (unter key, damit ein Neustart der Engine keine zweite startet). done=false: läuft noch.
type FileTransferService interface {
	Step(ctx context.Context, key, actor string, cfg FileTransferConfig) (res FileTransferResult, done bool, err error)
	Abort(keyPrefix string)
}

// FileTransferStepConfig ist die gespeicherte Form (mit ${…}-Ausdrücken). Exportiert für die Rechteprüfung beim Veröffentlichen.
type FileTransferStepConfig struct {
	Mode          string          `json:"mode"`
	SrcRoot       string          `json:"srcRoot"`
	Paths         []string        `json:"paths"`
	Pattern       string          `json:"pattern,omitempty"`
	MinAgeSeconds json.RawMessage `json:"minAgeSeconds,omitempty"`
	DstRoot       string          `json:"dstRoot"`
	DstDir        string          `json:"dstDir,omitempty"`
	Conflict      string          `json:"conflict,omitempty"`
}

// defaultMinAge: Vorgabe für MinAgeSeconds bei Muster-Übertragungen.
const defaultMinAge = 30

type fileTransferExecutor struct{ svc FileTransferService }

// NewFileTransferExecutor liefert den Executor für Übertragungs-Schritte.
func NewFileTransferExecutor(svc FileTransferService) StepExecutor { return fileTransferExecutor{svc} }

func transferKey(executionID, stepID string) string { return executionID + ":" + stepID + ":" }

// Abort bricht die laufende Übertragung eines abgebrochenen Prozesslaufs ab.
func (x fileTransferExecutor) Abort(executionID, stepID string) {
	x.svc.Abort(transferKey(executionID, stepID))
}

func (x fileTransferExecutor) Execute(ctx context.Context, ec ExecutionCtx, step Step) (json.RawMessage, error) {
	var raw FileTransferStepConfig
	if err := json.Unmarshal(step.Config, &raw); err != nil {
		return nil, fmt.Errorf("process: step %q: invalid file_transfer config: %w", step.ID, err)
	}
	ev := &Evaluator{}
	vars := exprVars(ec)
	sub := func(s string) (string, error) {
		out, err := interpolate(ev, vars, s)
		return strings.TrimSpace(out), err
	}
	cfg := FileTransferConfig{Mode: raw.Mode, SrcRoot: raw.SrcRoot, DstRoot: raw.DstRoot, Conflict: raw.Conflict}
	if cfg.Mode != "copy" && cfg.Mode != "move" {
		return nil, fmt.Errorf("process: step %q: mode must be copy or move", step.ID)
	}
	if cfg.SrcRoot == "" || cfg.DstRoot == "" {
		return nil, fmt.Errorf("process: step %q: source and target location are required", step.ID)
	}
	var err error
	if cfg.DstDir, err = sub(raw.DstDir); err != nil {
		return nil, fmt.Errorf("process: step %q: dstDir: %w", step.ID, err)
	}
	if cfg.Pattern, err = sub(raw.Pattern); err != nil {
		return nil, fmt.Errorf("process: step %q: pattern: %w", step.ID, err)
	}
	for _, p := range raw.Paths {
		p, err := sub(p)
		if err != nil {
			return nil, fmt.Errorf("process: step %q: paths: %w", step.ID, err)
		}
		if p = strings.Trim(p, "/"); p != "" {
			cfg.Paths = append(cfg.Paths, p)
		}
	}
	if cfg.Pattern == "" && len(cfg.Paths) == 0 {
		// Ohne Muster muss klar sein, was übertragen wird — ein leer ausgewerteter Ausdruck darf nicht „alles“ heißen.
		return nil, fmt.Errorf("process: step %q: no source path (and no pattern)", step.ID)
	}
	if cfg.Pattern != "" {
		if len(cfg.Paths) == 0 {
			if strings.Contains(strings.Join(raw.Paths, ""), "${") {
				return nil, fmt.Errorf("process: step %q: source folder expression evaluated to nothing", step.ID)
			}
			cfg.Paths = []string{""}
		}
		cfg.MinAgeSeconds = defaultMinAge
		if s := strings.Trim(strings.TrimSpace(string(raw.MinAgeSeconds)), `"`); s != "" && s != "null" {
			if s, err = sub(s); err != nil {
				return nil, fmt.Errorf("process: step %q: minAgeSeconds: %w", step.ID, err)
			}
			if cfg.MinAgeSeconds, err = strconv.Atoi(s); err != nil || cfg.MinAgeSeconds < 0 {
				return nil, fmt.Errorf("process: step %q: minAgeSeconds %q is not a number ≥ 0", step.ID, s)
			}
		}
	}
	key := transferKey(ec.Execution.ID, step.ID) + strconv.Itoa(ec.StepExec.Attempt)
	res, done, err := x.svc.Step(ctx, key, ec.Execution.CreatedBy, cfg)
	if err != nil {
		return nil, fmt.Errorf("process: step %q: %w", step.ID, err)
	}
	if !done {
		return nil, ErrStepWaiting
	}
	if res.Paths == nil {
		res.Paths = []string{}
	}
	return json.Marshal(res)
}
