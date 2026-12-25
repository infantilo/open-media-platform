package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/freeze"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/incidents"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/support"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/version"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/why"
)

// Störungsfälle (Paket incidents) und das Übergabe-Paket an den 2nd Level.

// WithIncidents aktiviert /api/v1/incidents; extra liefert zusätzliche Dateien für die Übergabe (Messstände).
func WithIncidents(s *incidents.Store, extra func() []support.File) HandlerOption {
	return func(o *handlerOptions) { o.incidents, o.handoverExtra = s, extra }
}

type incidentView struct {
	incidents.Incident
	// Result in der gewünschten Sprache (überdeckt die Ablage beider Sprachen).
	Result   why.Result          `json:"result"`
	Entries  []incidents.Entry   `json:"entries"`
	Feedback *incidents.Feedback `json:"feedback,omitempty"`
}

// handleListIncidents: GET /api/v1/incidents?lang=
func handleListIncidents(s *incidents.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := s.List(r.Context(), 50)
		if err != nil {
			http.Error(w, "failed to list incidents", http.StatusInternalServerError)
			return
		}
		fb, err := s.FeedbackByRule(r.Context())
		if err != nil {
			http.Error(w, "failed to list incidents", http.StatusInternalServerError)
			return
		}
		lang := "de"
		if r.URL.Query().Get("lang") == "en" || requestLang(r) == "en" {
			lang = "en"
		}
		out := make([]incidentView, 0, len(list))
		for _, i := range list {
			v := incidentView{Incident: i, Result: i.Result[lang]}
			if v.Entries, err = s.Entries(r.Context(), i.ID); err != nil {
				http.Error(w, "failed to list incidents", http.StatusInternalServerError)
				return
			}
			// Erst ab 5 Rückmeldungen sagt die Quote etwas.
			if f := fb[i.Rule]; f.Total >= 5 {
				v.Feedback = &f
			}
			out = append(out, v)
		}
		writeJSON(w, http.StatusOK, out)
	}
}

type incidentAction struct {
	Note   string `json:"note"`
	Helped *bool  `json:"helped"`
	Lang   string `json:"lang"`
}

// handleIncidentAction: POST /api/v1/incidents/{id}/{action} mit action note | feedback | close | handover.
func handleIncidentAction(s *incidents.Store, f *freeze.Freezer, extra func() []support.File, changed func()) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		var req incidentAction
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req)
		i, err := s.Get(r.Context(), id)
		if errors.Is(err, incidents.ErrUnknown) {
			http.Error(w, "incident not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "failed to read incident", http.StatusInternalServerError)
			return
		}
		by, note := currentUser(r), strings.TrimSpace(req.Note)
		var out any = map[string]bool{"ok": true}
		var entry incidents.Entry
		switch r.PathValue("action") {
		case "note":
			if note == "" {
				http.Error(w, "note is empty", http.StatusBadRequest)
				return
			}
			entry = incidents.Entry{Kind: "note", Data: map[string]any{"text": note}}
		case "feedback":
			if req.Helped == nil {
				http.Error(w, "helped is missing", http.StatusBadRequest)
				return
			}
			entry = incidents.Entry{Kind: "step", Data: map[string]any{"helped": *req.Helped}}
		case "close":
			i.State, i.ClosedAt, i.ClosedBy = incidents.Closed, time.Now(), by
			entry = incidents.Entry{Kind: "close"}
		case "handover":
			if f == nil {
				http.Error(w, "snapshots are not available", http.StatusServiceUnavailable)
				return
			}
			m, err := handover(r.Context(), s, f, extra, i, by, note, req.Lang)
			if err != nil {
				http.Error(w, "failed to create the handover package", http.StatusInternalServerError)
				return
			}
			if i.State != incidents.Closed {
				i.State = incidents.HandedOver
			}
			entry, out = incidents.Entry{Kind: "handover", Data: map[string]any{"freeze": m.ID, "text": note}}, m
		default:
			http.Error(w, "unknown action", http.StatusNotFound)
			return
		}
		entry.Actor = by
		if _, err := s.Save(r.Context(), i); err != nil {
			http.Error(w, "failed to save incident", http.StatusInternalServerError)
			return
		}
		if err := s.AddEntry(r.Context(), id, entry); err != nil {
			http.Error(w, "failed to save incident", http.StatusInternalServerError)
			return
		}
		changed()
		writeJSON(w, http.StatusOK, out)
	}
}

// handover packt die Momentaufnahme der betroffenen Kette mit Fall, Antwort und Messständen.
func handover(ctx context.Context, s *incidents.Store, f *freeze.Freezer, extra func() []support.File, i incidents.Incident, by, note, lang string) (freeze.Meta, error) {
	if lang != "en" {
		lang = "de"
	}
	entries, err := s.Entries(ctx, i.ID)
	if err != nil {
		return freeze.Meta{}, err
	}
	res := i.Result[lang]
	file := func(name string, v any) support.File {
		b, _ := json.MarshalIndent(v, "", "  ")
		return support.File{Name: name, Data: b}
	}
	files := []support.File{
		file("incident.json", map[string]any{"incident": i, "entries": entries}),
		file("why.json", res),
		file("versions.json", map[string]string{"orchestrator": version.Version}),
		{Name: "LIESMICH.txt", Data: []byte(readme(i, res, note, by, lang))},
	}
	if extra != nil {
		files = append(files, extra()...)
	}
	var scope []string
	for _, c := range res.Chain {
		scope = append(scope, c.NodeID)
	}
	return f.Freeze(ctx, freeze.Request{By: by, Trigger: "handover", Reason: res.Headline, Note: note, Window: 30 * time.Minute, Scope: scope, Extra: files})
}

// readme: eine Seite Klartext für den, der das Paket öffnet.
func readme(i incidents.Incident, res why.Result, note, by, lang string) string {
	de := lang == "de"
	word := func(a, b string) string {
		if de {
			return a
		}
		return b
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %d: %s\n\n%s\n\n", word("Störungsfall", "Incident"), i.ID, res.Headline, res.Cause)
	fmt.Fprintf(&b, "%s: %s\n%s: %s\n%s: %d\n", word("Beginn", "Start"), i.OpenedAt.Format("2006-01-02 15:04:05 MST"),
		word("Zuletzt gesehen", "Last seen"), i.LastSeenAt.Format("2006-01-02 15:04:05 MST"), word("Aufgetreten", "Occurrences"), i.Occurrences)
	if len(i.Affected) > 0 {
		fmt.Fprintf(&b, "%s: %s\n", word("Auch betroffen", "Also affected"), strings.Join(i.Affected, ", "))
	}
	if len(res.Chain) > 1 {
		labels := make([]string, len(res.Chain))
		for n, c := range res.Chain {
			labels[n] = c.Label
		}
		fmt.Fprintf(&b, "%s: %s\n", word("Kette", "Chain"), strings.Join(labels, " → "))
	}
	if note != "" {
		fmt.Fprintf(&b, "\n%s (%s):\n%s\n", word("Notiz", "Note"), by, note)
	}
	fmt.Fprintf(&b, "\n%s\n", word("Dateien: why.json (Antwort), incident.json (Verlauf), flows.json und ports.json (Messstände), timeline.json, logs.json, state/, series/.",
		"Files: why.json (answer), incident.json (history), flows.json and ports.json (measurements), timeline.json, logs.json, state/, series/."))
	return b.String()
}
