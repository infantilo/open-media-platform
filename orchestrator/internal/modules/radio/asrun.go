package radio

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

// As-Run der Radio-Automation: der Node liefert seine Ereignisse, sie landen in derselben Tabelle wie das Fernseh-As-Run
// (Kanal "radio:<Name der Instanz>") und erscheinen damit im Rückblick.

const radioNodeType = "omp-radio-automation"

// airEvent ist eine Zeile des Node-As-Runs.
type airEvent struct {
	Event      string `json:"event"`
	AtUnixMs   int64  `json:"atUnixMs"`
	ID         string `json:"id"`
	VoiceID    string `json:"voiceId"`
	Title      string `json:"title"`
	Label      string `json:"label"`
	Text       string `json:"text"`
	By         string `json:"by"`
	Auto       bool   `json:"auto"`
	Index      int    `json:"index"`
	DurationMs int64  `json:"durationMs"`
	EndUnixMs  int64  `json:"endUnixMs"`
	ResidualMs *int64 `json:"residualMs"`
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// airRecord übersetzt ein Ereignis; ok=false: ohne Zeitpunkt oder Art nicht protokollierbar.
func airRecord(e airEvent) (asrun.Record, bool) {
	if e.Event == "" || e.AtUnixMs <= 0 {
		return asrun.Record{}, false
	}
	at := time.UnixMilli(e.AtUnixMs).UTC()
	r := asrun.Record{Key: e.Event + ":" + strconv.FormatInt(e.AtUnixMs, 10), RecordedAt: at, Source: "radio", Kind: asrun.KindChild,
		Label: first(e.Title, e.Label, e.ID, e.Text), Action: e.Event}
	switch e.Event {
	case "scheduled":
		r.Kind, r.Status, r.Asset, r.ActualStart = asrun.KindPrimary, "SCHEDULED", e.ID, &at
		if e.VoiceID != "" {
			r.Key = "s:" + e.VoiceID
		}
		if e.DurationMs > 0 {
			r.PlannedDurationMs = &e.DurationMs
		}
	case "break", "cart":
		r.ActualStart, r.Status = &at, "FIRED"
		if e.EndUnixMs > e.AtUnixMs {
			end := time.UnixMilli(e.EndUnixMs).UTC()
			r.ActualEnd = &end
		}
	case "break-end":
		r.Status, r.Reason = "COMPLETED", e.By
	case "stop":
		r.Kind, r.Operator = asrun.KindOperator, "radio"
	case "skipped", "break-skipped", "resent":
		r.Kind, r.Reason = asrun.KindWarning, e.Text
	case "backtiming-result":
		r.Kind = asrun.KindTrigger
		if e.ResidualMs != nil {
			r.Reason = "Rest " + strconv.FormatInt(*e.ResidualMs, 10) + " ms"
		}
	default: // Hinweise: backtiming, autoload, break-note
		r.Kind, r.Reason = asrun.KindTrigger, e.Text
	}
	return r, true
}

// postAsRun: POST /api/v1/radio/as-run {"events":[…]} — nur eine laufende Radio-Automation für sich selbst.
func (m *Module) postAsRun() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d := m.deps()
		actor := module.Actor(r)
		if d.Instances == nil || d.DB == nil {
			http.Error(w, "nicht verfügbar", http.StatusServiceUnavailable)
			return
		}
		nodeType, label, ok := d.Instances.Describe(actor)
		if !ok || nodeType != radioNodeType {
			http.Error(w, "nur die Radio-Automation meldet ihr As-Run", http.StatusForbidden)
			return
		}
		var body struct {
			Events []airEvent `json:"events"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || len(body.Events) > asrun.MaxBatch {
			http.Error(w, "ungültige Lieferung", http.StatusBadRequest)
			return
		}
		records := make([]asrun.Record, 0, len(body.Events))
		for _, e := range body.Events {
			if rec, ok := airRecord(e); ok {
				records = append(records, rec)
			}
		}
		if err := asrun.NewStore(d.DB, nil).Upsert(r.Context(), "radio:"+first(label, actor), records); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"accepted": len(records)})
	}
}
