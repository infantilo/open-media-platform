package mcr

// Abschlussbericht je Produktion (EBU DMF „Finalise & Review“): auf Abruf aus vorhandenen Daten zusammengestellt —
// Zustandswechsel und Bedienschritte aus dem Domänen-Audit, Alarme aus `mcr_alarms`. Es wird nichts zusätzlich
// gespeichert; nach Ablauf der Aufbewahrung (oder Löschen des Events) fehlen die Angaben.

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/domainaudit"
)

// historyReader liest das Domänen-Audit eines Objekts (erfüllt von *domainaudit.Store).
type historyReader interface {
	ListByObject(objectType, objectID string, limit int) ([]domainaudit.Entry, error)
}

const reportMaxEntries = 500

type ReportLine struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type ReportAlarmSum struct {
	Line     string  `json:"line"`
	Kind     string  `json:"kind"`
	Count    int     `json:"count"`
	Seconds  float64 `json:"seconds"`
	Unacked  int     `json:"unacked"`
	StillOn  int     `json:"stillOpen"`
	Severity string  `json:"severity"`
}

type Report struct {
	Name         string       `json:"name"`
	State        string       `json:"state"`
	Owner        string       `json:"owner,omitempty"`
	PlannedStart *time.Time   `json:"plannedStart,omitempty"`
	PlannedEnd   *time.Time   `json:"plannedEnd,omitempty"`
	TestStart    *time.Time   `json:"testStart,omitempty"`
	LiveStart    *time.Time   `json:"liveStart,omitempty"`
	End          *time.Time   `json:"end,omitempty"`
	TestSeconds  float64      `json:"testSeconds"`
	LiveSeconds  float64      `json:"liveSeconds"`
	Lines        []ReportLine `json:"lines"`
	// Alarms: Summen je Leitung und Art; AlarmList: die einzelnen Alarme, älteste zuerst.
	Alarms    []ReportAlarmSum    `json:"alarms"`
	AlarmList []Alarm             `json:"alarmList"`
	History   []domainaudit.Entry `json:"history"`
	// Truncated: mehr Einträge vorhanden, als der Bericht lädt.
	Truncated bool      `json:"truncated,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// BuildReport ist rein. `history` und `alarms` dürfen in beliebiger Reihenfolge kommen.
func BuildReport(e Event, alarms []Alarm, history []domainaudit.Entry, now time.Time) Report {
	r := Report{Name: e.Name, State: e.State, Owner: e.Owner, PlannedStart: e.PlannedStart, PlannedEnd: e.PlannedEnd,
		Lines: []ReportLine{}, Alarms: []ReportAlarmSum{}, AlarmList: []Alarm{}, History: []domainaudit.Entry{}, CreatedAt: now}
	for _, l := range e.Lines {
		r.Lines = append(r.Lines, ReportLine{Name: l.Name, Kind: l.Kind})
	}
	r.History = append(r.History, history...)
	sort.SliceStable(r.History, func(i, j int) bool { return r.History[i].OccurredAt.Before(r.History[j].OccurredAt) })

	state, since := "", time.Time{}
	leave := func(at time.Time) {
		switch state {
		case StateTesting:
			r.TestSeconds += at.Sub(since).Seconds()
		case StateLive:
			r.LiveSeconds += at.Sub(since).Seconds()
		}
	}
	for _, h := range r.History {
		to := transitionTarget(h)
		if to == "" {
			continue
		}
		at := h.OccurredAt
		leave(at)
		state, since = to, at
		switch to {
		case StateTesting:
			if r.TestStart == nil {
				r.TestStart = &at
			}
		case StateLive:
			if r.LiveStart == nil {
				r.LiveStart = &at
			}
		}
		if to == StateTeardown || to == StateDone || to == StateCancelled {
			if r.End == nil {
				r.End = &at
			}
		} else {
			r.End = nil
		}
	}
	leave(now) // läuft noch

	r.AlarmList = append(r.AlarmList, alarms...)
	sort.SliceStable(r.AlarmList, func(i, j int) bool { return r.AlarmList[i].StartedAt.Before(r.AlarmList[j].StartedAt) })
	index := map[string]int{}
	for i, a := range r.AlarmList {
		end := now
		if a.EndedAt != nil {
			end = *a.EndedAt
		}
		r.AlarmList[i].DurationSec = end.Sub(a.StartedAt).Seconds()
		key := a.LineName + "\x00" + a.Kind
		j, ok := index[key]
		if !ok {
			j = len(r.Alarms)
			index[key] = j
			r.Alarms = append(r.Alarms, ReportAlarmSum{Line: a.LineName, Kind: a.Kind, Severity: a.Severity})
		}
		s := &r.Alarms[j]
		s.Count++
		s.Seconds += r.AlarmList[i].DurationSec
		if a.AckedBy == "" {
			s.Unacked++
		}
		if a.EndedAt == nil {
			s.StillOn++
		}
	}
	sort.SliceStable(r.Alarms, func(i, j int) bool { return r.Alarms[i].Seconds > r.Alarms[j].Seconds })
	return r
}

func transitionTarget(h domainaudit.Entry) string {
	if h.Action != "event.transition" {
		return ""
	}
	var d struct {
		To string `json:"to"`
	}
	if json.Unmarshal(h.Details, &d) != nil {
		return ""
	}
	return d.To
}

func (a *api) report() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		e, ok := a.authorize(w, r, r.PathValue("id"), ActView)
		if !ok {
			return
		}
		alarms, err := a.svc.St.EventAlarms(r.Context(), e.ID, false)
		if err != nil {
			writeErr(w, err)
			return
		}
		var history []domainaudit.Entry
		if h, ok := a.svc.Audit.(historyReader); ok {
			if history, err = h.ListByObject("mcr", e.ID, reportMaxEntries); err != nil {
				writeErr(w, err)
				return
			}
		}
		out := BuildReport(e, alarms, history, time.Now())
		out.Truncated = len(alarms) >= reportMaxEntries || len(history) >= reportMaxEntries
		writeJSON(w, 200, out)
	}
}
