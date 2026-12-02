package mcr

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/domainaudit"
)

func TestBuildReport(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
	tr := func(min int, to string) domainaudit.Entry {
		return domainaudit.Entry{OccurredAt: at(min), Actor: "anna", Action: "event.transition", Details: json.RawMessage(`{"to":"` + to + `"}`)}
	}
	end := at(25)
	r := BuildReport(Event{Name: "Finale", State: StateDone, Lines: []Line{{Name: "PGM", Kind: KindSRT}}},
		[]Alarm{{LineName: "PGM", Kind: "signal-black", StartedAt: at(20), EndedAt: &end, AckedBy: "tom"}, {LineName: "PGM", Kind: "signal-black", StartedAt: at(38)}},
		// neueste zuerst, wie das Audit liefert; zurück in die Planung und erneut testen
		[]domainaudit.Entry{tr(60, StateDone), tr(50, StateTeardown), tr(30, StateLive), tr(15, StateTesting), tr(10, StatePlanned), tr(0, StateTesting)}, at(90))
	if r.TestSeconds != 25*60 || r.LiveSeconds != 20*60 {
		t.Fatal(r.TestSeconds, r.LiveSeconds)
	}
	if !r.TestStart.Equal(at(0)) || !r.LiveStart.Equal(at(30)) || !r.End.Equal(at(50)) {
		t.Fatal(r.TestStart, r.LiveStart, r.End)
	}
	if len(r.Alarms) != 1 || r.Alarms[0].Count != 2 || r.Alarms[0].Unacked != 1 || r.Alarms[0].StillOn != 1 || r.Alarms[0].Seconds != (5+52)*60 {
		t.Fatalf("%+v", r.Alarms)
	}
	if len(r.History) != 6 || !r.History[0].OccurredAt.Equal(at(0)) {
		t.Fatal(r.History)
	}
}

func TestBuildReportEmpty(t *testing.T) {
	r := BuildReport(Event{Name: "neu", State: StatePlanned}, nil, nil, time.Now())
	b, err := json.Marshal(r)
	if err != nil || r.TestStart != nil || r.End != nil {
		t.Fatal(err, r)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"lines", "alarms", "alarmList", "history"} {
		if _, ok := m[k].([]any); !ok {
			t.Fatal("Liste fehlt: ", k)
		}
	}
}
