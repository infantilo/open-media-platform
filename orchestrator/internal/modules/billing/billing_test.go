package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func ptr(v float64) *float64 { return &v }

func TestAccountSplitsPowerAndKeepsIdle(t *testing.T) {
	wf := Subject{Type: SubjectWorkflow, ID: "w", Name: "W"}
	out := account([]Running{
		{Subject: wf, HostID: "h", Cores: ptr(1)},
		{Subject: wf, HostID: "h", Cores: ptr(1)},
		{Subject: Subject{Type: SubjectInstance, ID: "i"}, HostID: "nopower", Cores: ptr(2)},
	}, map[string]Host{"h": {Name: "H", PowerW: ptr(100), BusyCores: 4}, "nopower": {}}, time.Hour, 10)
	by := map[string]usage{}
	for _, u := range out {
		by[u.Subject.Type] = u
	}
	w := by[SubjectWorkflow]
	// Laufzeit des Workflows zählt einmal, die Node-Zeit je Node; 2 von 4 belegten Kernen = halbe Leistung.
	if !near(w.Seconds, 3600) || !near(w.NodeSeconds, 7200) || !near(w.CoreSeconds, 7200) || !near(w.Energy, 50) || w.Guess != 0 {
		t.Fatalf("workflow: %+v", w)
	}
	if i := by[SubjectInstance]; !near(i.Guess, 20) || i.Energy != 0 {
		t.Fatalf("ohne Messung nur Schätzung: %+v", i)
	}
	if idle := by[SubjectIdle]; !near(idle.Energy, 50) {
		t.Fatalf("Leerlauf: %+v", idle)
	}
}

func TestOccurrences(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse(dayFmt, s); return v }
	monthly := Item{Day: "2026-01-31", Monthly: true}
	if n := occurrences(monthly, d("2026-02-01"), d("2026-04-30")); n != 3 { // 28.2., 31.3., 30.4.
		t.Fatalf("monatlich: %d", n)
	}
	monthly.Until = "2026-03-15"
	if n := occurrences(monthly, d("2026-02-01"), d("2026-04-30")); n != 1 {
		t.Fatalf("mit Ende: %d", n)
	}
	if n := occurrences(Item{Day: "2026-05-01"}, d("2026-02-01"), d("2026-04-30")); n != 0 {
		t.Fatalf("außerhalb: %d", n)
	}
}

type memSettings map[string][]byte

func (m memSettings) Get(k string) ([]byte, error) {
	b, ok := m[k]
	if !ok {
		return nil, module.ErrNotFound
	}
	return b, nil
}
func (m memSettings) Put(k string, v []byte) error { m[k] = v; return nil }

type routes map[string]http.HandlerFunc

func (r routes) Handle(p string, _ module.Auth, h http.HandlerFunc) { r[p] = h }

type fakeSource struct {
	running []Running
	done    []Finished
}

func (f *fakeSource) Snapshot(context.Context) ([]Running, map[string]Host, error) {
	return f.running, map[string]Host{}, nil
}
func (f *fakeSource) Finished(context.Context, time.Time) ([]Finished, error) { return f.done, nil }
func (f *fakeSource) Subjects(context.Context) ([]Subject, error) {
	return []Subject{{Type: SubjectWorkflow, ID: "w", Name: "Regie"}}, nil
}

func TestRecordAssignAndReport(t *testing.T) {
	db := dbtest.Open(t)
	src := &fakeSource{}
	m := New()
	m.Source = src
	reg := module.NewRegistry()
	if err := reg.Register(m); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := reg.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range []string{"billing_usage", "billing_booked_runs", "billing_items", "billing_rates", "billing_assignments", "billing_cost_centers"} {
		if _, err := db.Exec("DELETE FROM " + tbl); err != nil {
			t.Fatal(err)
		}
	}
	rt := routes{}
	if err := m.Mount(rt, module.Deps{DB: db, Settings: memSettings{}}); err != nil {
		t.Fatal(err)
	}
	call := func(route, url, id, body string) *httptest.ResponseRecorder {
		t.Helper()
		method, _, _ := strings.Cut(route, " ")
		req := httptest.NewRequest(method, url, bytes.NewReader([]byte(body)))
		req.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		rt[route](rec, req)
		return rec
	}
	rec := call("POST /api/v1/billing/cost-centers", "/x", "", `{"number":"P-100","name":"Wahlabend","kind":"production","active":true}`)
	var cc CostCenter
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &cc) != nil || cc.ID == "" {
		t.Fatalf("anlegen: %d %s", rec.Code, rec.Body)
	}
	if rec := call("POST /api/v1/billing/cost-centers", "/x", "", `{"number":"P-100","name":"x","kind":"production"}`); rec.Code != 409 {
		t.Fatalf("doppelte Nummer: %d", rec.Code)
	}
	if rec := call("PUT /api/v1/billing/tariffs", "/x", "", `{"currency":"EUR","perRunHour":60,"perProcessRun":2,"wattsPerCore":10,"perKWh":0,"perCoreHour":0}`); rec.Code != 200 {
		t.Fatalf("tarife: %d %s", rec.Code, rec.Body)
	}

	at := time.Date(2026, 3, 10, 12, 30, 0, 0, time.Local)
	src.running = []Running{{Subject: Subject{Type: SubjectWorkflow, ID: "w", Name: "Regie"}, Cores: ptr(1)}}
	src.done = []Finished{{ExecutionID: "e1", Process: Subject{Type: SubjectProcess, ID: "p", Name: "Eingang"}, CompletedAt: at, Duration: time.Minute}}
	// Erst ohne Zuordnung erfassen, dann ab diesem Tag zuordnen: das Erfasste zieht mit.
	for range 2 {
		if err := m.Record(ctx, at, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	if rec := call("PUT /api/v1/billing/assignments", "/x", "", `{"type":"workflow","id":"w","costCenterId":"`+cc.ID+`","applyFrom":"2026-03-10"}`); rec.Code != 204 {
		t.Fatalf("zuordnen: %d %s", rec.Code, rec.Body)
	}
	call("POST /api/v1/billing/items", "/x", "", `{"costCenterId":"`+cc.ID+`","day":"2026-03-01","label":"Miete","amount":100,"monthly":true}`)
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	rep, err := m.Report(ctx, day, day, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	// 2 min Workflow à 60/h = 2; 1 Prozesslauf (nur einmal gebucht) = 2; die Miete vom 1.3. liegt nicht im Zeitraum.
	if len(rep.Lines) != 2 || !near(rep.Total, 4) {
		t.Fatalf("Bericht: %+v", rep)
	}
	for _, l := range rep.Lines {
		if l.Type == SubjectWorkflow && (l.CostCenterID != cc.ID || !near(l.KWhEstimated, 10*2.0/60/1000)) {
			t.Fatalf("Workflow-Zeile: %+v", l)
		}
		if l.Type == SubjectProcess && l.Runs != 1 {
			t.Fatalf("Prozess: %+v", l)
		}
	}
	// Ein Lauf aus dem Zeitplan bucht auf die Nummer des Eintrags; rückwirkendes Umbuchen lässt ihn dort.
	rec = call("POST /api/v1/billing/cost-centers", "/x", "", `{"number":"P-200","name":"Sport","kind":"production","active":true}`)
	var other CostCenter
	_ = json.Unmarshal(rec.Body.Bytes(), &other)
	src.running[0].CostCenter = other.ID
	if err := m.Record(ctx, at, time.Minute); err != nil {
		t.Fatal(err)
	}
	call("PUT /api/v1/billing/assignments", "/x", "", `{"type":"workflow","id":"w","costCenterId":"`+cc.ID+`","applyFrom":"2026-03-10"}`)
	rep, _ = m.Report(ctx, day, day, time.Local)
	minutes := map[string]float64{}
	for _, l := range rep.Lines {
		if l.Type == SubjectWorkflow {
			minutes[l.CostCenterID] += l.Hours * 60
		}
	}
	if !near(minutes[cc.ID], 2) || !near(minutes[other.ID], 1) {
		t.Fatalf("Zeitplan-Nummer: %v", minutes)
	}
	// Miete wird nach Laufstunden umgelegt (2 : 1), ein eigener Stundensatz gilt nur für seinen Verursacher.
	call("POST /api/v1/billing/items", "/x", "", `{"day":"2026-03-10","label":"Hardwaremiete","amount":30,"split":"hours"}`)
	if rec := call("PUT /api/v1/billing/rates", "/x", "", `{"type":"workflow","id":"w","perHour":600}`); rec.Code != 204 {
		t.Fatalf("satz: %d %s", rec.Code, rec.Body)
	}
	rep, _ = m.Report(ctx, day, day, time.Local)
	got := map[string][2]float64{}
	for _, l := range rep.Lines {
		if l.Type == SubjectWorkflow {
			got[l.CostCenterID] = [2]float64{l.Share, l.Amount}
		}
		if l.Type == SubjectItem {
			t.Fatalf("umgelegter Posten erscheint nicht zusätzlich: %+v", l)
		}
	}
	// 2 min bzw. 1 min à 600/h = 20 bzw. 10, dazu 20 bzw. 10 Umlage.
	if got[cc.ID] != [2]float64{20, 40} || got[other.ID] != [2]float64{10, 20} {
		t.Fatalf("Umlage: %v", got)
	}
	csv := call("GET /api/v1/billing/report.csv", "/x?from=2026-03-01&to=2026-03-31", "", "")
	if csv.Code != 200 || !strings.Contains(csv.Body.String(), "P-100;Wahlabend;item;Miete") {
		t.Fatalf("csv: %d %s", csv.Code, csv.Body)
	}
	if rec := call("DELETE /api/v1/billing/cost-centers/{id}", "/x", cc.ID, ""); rec.Code != 409 {
		t.Fatalf("bebuchte Nummer löschen: %d", rec.Code)
	}
}

func TestSpreadKeepsTheTotal(t *testing.T) {
	lines := []Line{{Type: SubjectWorkflow, Hours: 1}, {Type: SubjectWorkflow, Hours: 1}, {Type: SubjectEvent, Hours: 1}, {Type: SubjectIdle, Hours: 100}}
	if !spread(lines, "hours", 100) || !near(lines[0].Share+lines[1].Share+lines[2].Share, 100) || lines[3].Share != 0 {
		t.Fatalf("%+v", lines)
	}
	if spread([]Line{{Type: SubjectIdle, Hours: 1}}, "hours", 5) {
		t.Fatal("ohne Nutzung bleibt der Posten stehen")
	}
}
