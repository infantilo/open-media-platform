package review

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Fremde Dateiprüfung (Platz `qc`, Funktion `file@1`, docs/contracts/CONTRACT-QC.md §1): Ist für den Platz ein Dienst hinter dem Gateway
// gewählt, übergibt der Eingang die Prüfung an ihn. Zustandsautomat, Berichtsablage und Abbruch durch die Bedienung bleiben hier.
//
// Rollen des Dienstes: `qc.start` (POST, Auftrag anlegen → {"id"}), `qc.status` (GET, Zustand/Fortschritt/Ergebnis), `qc.cancel`
// (DELETE, Auftrag abbrechen).

// BuiltinQC ist der Name des eingebauten Anbieters (dieses Modul).
const BuiltinQC = "review"

// RoleCaller ist der Teil des Gateways, den die Prüfung braucht.
type RoleCaller interface {
	CallRole(ctx context.Context, kind, role string, params []string, body any, actor string) (int, []byte, error)
	Bindings() map[string]string
}

type remoteQC struct {
	c    RoleCaller
	poll time.Duration
}

// wireResult ist die Ergebnisform des Dienstes (nur Pflichtfelder + Gewohntes).
type wireResult struct {
	Overall  string            `json:"overall"`
	Findings []Finding         `json:"findings"`
	Counts   map[string]int    `json:"counts"`
	Tools    map[string]string `json:"tools"`
	Streams  json.RawMessage   `json:"streams"`
	Loudness *LoudnessMeasure  `json:"loudness"`
}

type wireStatus struct {
	State   string      `json:"state"`
	Phase   string      `json:"phase"`
	Percent int         `json:"percent"`
	Error   string      `json:"error"`
	Result  *wireResult `json:"result"`
}

func (r *remoteQC) RunQC(ctx context.Context, file string, prof QCProfile, progress func(phase string, pct int)) (*QCOutput, error) {
	code, body, err := r.c.CallRole(ctx, "qc", "qc.start", nil, map[string]any{"file": file, "profile": prof}, "review")
	if err != nil {
		return nil, fmt.Errorf("QC-Dienst: %w", err)
	}
	var st struct {
		ID string `json:"id"`
	}
	if code/100 != 2 || json.Unmarshal(body, &st) != nil || strings.TrimSpace(st.ID) == "" {
		return nil, fmt.Errorf("QC-Dienst: Auftrag nicht angenommen (HTTP %d)", code)
	}
	poll := r.poll
	if poll <= 0 {
		poll = time.Second
	}
	cancel := func() {
		cctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, _, _ = r.c.CallRole(cctx, "qc", "qc.cancel", []string{st.ID}, nil, "review")
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			cancel()
			return nil, context.Cause(ctx)
		case <-tick.C:
		}
		code, body, err := r.c.CallRole(ctx, "qc", "qc.status", []string{st.ID}, nil, "review")
		if err != nil {
			if ctx.Err() != nil {
				continue
			}
			return nil, fmt.Errorf("QC-Dienst: %w", err)
		}
		var s wireStatus
		if code/100 != 2 || json.Unmarshal(body, &s) != nil {
			return nil, fmt.Errorf("QC-Dienst: Zustand nicht lesbar (HTTP %d)", code)
		}
		switch s.State {
		case "running", "queued":
			if progress != nil {
				progress(s.Phase, s.Percent)
			}
		case "done":
			return r.output(s.Result, prof)
		case "failed", "cancelled":
			msg := s.Error
			if msg == "" {
				msg = s.State
			}
			return nil, fmt.Errorf("QC-Dienst: %s", msg)
		default:
			return nil, fmt.Errorf("QC-Dienst: unbekannter Zustand %q", s.State)
		}
	}
}

func (r *remoteQC) output(w *wireResult, prof QCProfile) (*QCOutput, error) {
	if w == nil {
		return nil, fmt.Errorf("QC-Dienst: Ergebnis fehlt")
	}
	switch w.Overall {
	case OverallPass, OverallWarning, OverallFail, OverallIncomplete:
	default:
		return nil, fmt.Errorf("QC-Dienst: ungültiger Gesamtstatus %q", w.Overall)
	}
	counts := map[string]int{}
	for i := range w.Findings {
		f := &w.Findings[i]
		switch f.Status {
		case CheckPass, CheckWarning, CheckFail, CheckNotEvaluated:
		default:
			return nil, fmt.Errorf("QC-Dienst: Befund %q hat ungültigen Status %q", f.CheckID, f.Status)
		}
		if f.Ruleset == "" {
			f.Ruleset = fmt.Sprintf("%s@%d", prof.ID, prof.Version)
		}
		counts[f.Status]++
	}
	// Zählung gehört der Plattform (aus den Befunden), nicht dem Dienst.
	return &QCOutput{Overall: w.Overall, Findings: w.Findings, Streams: w.Streams, Tools: w.Tools, Profile: prof, Counts: counts, Loudness: w.Loudness}, nil
}

// QCEngineForTest macht die Wahl der Prüfung für Tests außerhalb des Pakets sichtbar.
func (s *Service) QCEngineForTest() QCEngine { return s.qcEngine() }
