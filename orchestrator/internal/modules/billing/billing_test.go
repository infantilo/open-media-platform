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
	jobs    []Job
	done    []Booking
	stored  []Stored
}

func (f *fakeSource) Snapshot(context.Context) ([]Running, map[string]Host, error) {
	return f.running, map[string]Host{}, nil
}
func (f *fakeSource) Jobs(context.Context, time.Time) ([]Job, error)         { return f.jobs, nil }
func (f *fakeSource) Bookings(context.Context, time.Time) ([]Booking, error) { return f.done, nil }
func (f *fakeSource) Storage(context.Context) ([]Stored, error)              { return f.stored, nil }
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
	for _, tbl := range []string{"billing_usage", "billing_meters", "billing_tariffs", "billing_closings", "billing_items", "billing_rates", "billing_assignments", "billing_cost_centers"} {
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
	if rec := call("PUT /api/v1/billing/tariffs", "/x", "", `{"currency":"EUR","perRunHour":60,"perProcessRun":2,"wattsPerCore":10,"perKWh":0,"perCoreHour":0,"validFrom":"2000-01-01"}`); rec.Code != 200 {
		t.Fatalf("tarife: %d %s", rec.Code, rec.Body)
	}

	at := time.Date(2026, 3, 10, 12, 30, 0, 0, time.Local)
	src.running = []Running{{Subject: Subject{Type: SubjectWorkflow, ID: "w", Name: "Regie"}, Cores: ptr(1)}}
	src.done = []Booking{{Key: "run:e1", Subject: Subject{Type: SubjectProcess, ID: "p", Name: "Eingang"}, At: at, Seconds: 60, Runs: 1}}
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
	if rec := call("PUT /api/v1/billing/rates", "/x", "", `{"type":"workflow","id":"w","perHour":600,"validFrom":"2026-03-01"}`); rec.Code != 204 {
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
	if rest, ok := spread(lines, "hours", 100, 0); !ok || rest != 0 || !near(lines[0].Share+lines[1].Share+lines[2].Share, 100) || lines[3].Share != 0 {
		t.Fatalf("%+v rest=%v", lines, rest)
	}
	// Bezugsgröße 30 h bei 3 h Nutzung: ein Zehntel wird umgelegt, der Rest bleibt.
	lines = []Line{{Type: SubjectWorkflow, Hours: 3}}
	if rest, _ := spread(lines, "hours", 100, 30); !near(lines[0].Share, 10) || !near(rest, 90) {
		t.Fatalf("Bezugsgröße: %v %v", lines[0].Share, rest)
	}
	if _, ok := spread([]Line{{Type: SubjectIdle, Hours: 1}}, "hours", 5, 0); ok {
		t.Fatal("ohne Nutzung bleibt der Posten stehen")
	}
}

func TestResolveOrderAndJobAccounting(t *testing.T) {
	as := map[string]string{"collection:c": "B", "jobkind:qc": "C"}
	chain := []string{"asset:a", "collection:c", "jobkind:qc"}
	if got := resolveCC(chain, as); got != "B" {
		t.Fatalf("Sammlung vor Jobart: %q", got)
	}
	as["asset:a"] = "A"
	if got := resolveCC(chain, as); got != "A" {
		t.Fatalf("Asset zuerst: %q", got)
	}
	if got := resolveCC([]string{"asset:x"}, as); got != "" {
		t.Fatalf("nichts: %q", got)
	}
	// 100 W, 4 belegte Kerne: Node 1, Job 2 → 25 / 50 / 25 W Leerlauf.
	sec := 30.0
	out := account([]Running{
		{Subject: Subject{Type: SubjectWorkflow, ID: "w"}, HostID: "h", Cores: ptr(1)},
		{Subject: Subject{Type: SubjectJob, ID: "qc:"}, HostID: "h", Cores: ptr(2), Seconds: &sec, Runs: 1},
	}, map[string]Host{"h": {PowerW: ptr(100), BusyCores: 4}}, time.Hour, 0)
	by := map[string]usage{}
	for _, u := range out {
		by[u.Subject.Type] = u
	}
	if !near(by[SubjectWorkflow].Energy, 25) || !near(by[SubjectJob].Energy, 50) || !near(by[SubjectIdle].Energy, 25) || by[SubjectJob].Seconds != 30 || by[SubjectJob].Runs != 1 {
		t.Fatalf("%+v", by)
	}
}

func TestMetersStorageAndClosing(t *testing.T) {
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
	for _, tbl := range []string{"billing_usage", "billing_meters", "billing_tariffs", "billing_closings", "billing_items", "billing_rates", "billing_assignments", "billing_cost_centers"} {
		if _, err := db.Exec("DELETE FROM " + tbl); err != nil {
			t.Fatal(err)
		}
	}
	rt := routes{}
	if err := m.Mount(rt, module.Deps{DB: db, Settings: memSettings{tariffKey: []byte(`{"currency":"EUR","perJobHour":3600,"perGBMonth":730.5}`)}}); err != nil {
		t.Fatal(err)
	}
	cc, err := m.st.SaveCostCenter(ctx, CostCenter{Number: "K-1", Name: "Archiv", Kind: "costcenter", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Assign(ctx, SubjectAsset, "a", cc.ID); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 3, 10, 12, 0, 0, 0, time.Local)
	qc := Job{ID: "1", Subject: Subject{Type: SubjectJob, ID: "qc:asset:a", Name: "QC"}, Chain: []string{"asset:a"}, WallSeconds: 100, CPUSeconds: 100, Done: true}
	old := qc
	old.ID = "0"
	src.jobs = []Job{old} // schon beendet, bevor die Abrechnung das erste Mal lief
	src.stored = []Stored{{Subject: Subject{Type: SubjectStorage, ID: "r", Name: "Platte"}, Chain: []string{"asset:a"}, Bytes: 2e9}}
	if err := m.Record(ctx, at, time.Minute); err != nil {
		t.Fatal(err)
	}
	src.jobs = []Job{old, qc}
	for _, when := range []time.Time{at.Add(time.Minute), at.Add(2 * time.Minute), at.Add(24 * time.Hour)} {
		if err := m.Record(ctx, when, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	rep, err := m.Report(ctx, day, day.AddDate(0, 1, -1), time.Local)
	if err != nil {
		t.Fatal(err)
	}
	// Job: 100 s à 3600/h = 100, genau einmal; Speicher: 2 GB × 24 h à 730,5 je GB-Monat (= 1 je GB-Stunde) = 48.
	if len(rep.Lines) != 2 || !near(rep.Total, 148) || rep.Lines[0].CostCenterID != cc.ID {
		t.Fatalf("%+v", rep.Lines)
	}
	do := func(route, url, key, val, body string) int {
		method, _, _ := strings.Cut(route, " ")
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.SetPathValue(key, val)
		rec := httptest.NewRecorder()
		rt[route](rec, req)
		return rec.Code
	}
	m.now = func() time.Time { return at.AddDate(0, 1, 0) }
	if code := do("POST /api/v1/billing/closings", "/x", "month", "", `{"month":"2026-03"}`); code != 201 {
		t.Fatalf("abschließen: %d", code)
	}
	if code := do("PUT /api/v1/billing/tariffs", "/x", "month", "", `{"currency":"EUR","perJobHour":1,"validFrom":"2026-03-15"}`); code != 409 {
		t.Fatalf("Tarif im abgeschlossenen Monat: %d", code)
	}
	if code := do("PUT /api/v1/billing/tariffs", "/x", "month", "", `{"currency":"EUR","perJobHour":1,"validFrom":"2026-04-01"}`); code != 200 {
		t.Fatalf("Tarif danach: %d", code)
	}
	// Spät Gemeldetes aus dem abgeschlossenen Monat landet in der ersten offenen Stunde.
	src.done = []Booking{{Key: "run:late", Subject: Subject{Type: SubjectProcess, ID: "p"}, At: at, Seconds: 1, Runs: 1}}
	if err := m.Record(ctx, at.AddDate(0, 1, 0), time.Minute); err != nil {
		t.Fatal(err)
	}
	again, _ := m.Report(ctx, day, day.AddDate(0, 1, -1), time.Local)
	if !near(again.Total, 148) || len(again.Closed) != 1 {
		t.Fatalf("festgehaltener Stand: %+v", again)
	}
	if code := do("DELETE /api/v1/billing/closings/{month}", "/x?reason=Korrektur", "month", "2026-03", ""); code != 204 {
		t.Fatalf("wieder öffnen: %d", code)
	}
}
