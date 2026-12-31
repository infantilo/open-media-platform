package billing

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

func (m *Module) mount(r module.Routes) {
	r.Handle("GET /api/v1/billing/cost-centers", module.Authenticated(), m.hCostCenters)
	r.Handle("POST /api/v1/billing/cost-centers", module.Verb(authz.VerbAdmin), m.hSaveCostCenter)
	r.Handle("PUT /api/v1/billing/cost-centers/{id}", module.Verb(authz.VerbAdmin), m.hSaveCostCenter)
	r.Handle("DELETE /api/v1/billing/cost-centers/{id}", module.Verb(authz.VerbAdmin), m.hDeleteCostCenter)
	r.Handle("GET /api/v1/billing/subjects", module.Verb(authz.VerbAdmin), m.hSubjects)
	r.Handle("PUT /api/v1/billing/assignments", module.Verb(authz.VerbAdmin), m.hAssign)
	r.Handle("PUT /api/v1/billing/rates", module.Verb(authz.VerbAdmin), m.hRate)
	r.Handle("GET /api/v1/billing/tariffs", module.Verb(authz.VerbAdmin), m.hTariffs)
	r.Handle("PUT /api/v1/billing/tariffs", module.Verb(authz.VerbAdmin), m.hSaveTariffs)
	r.Handle("GET /api/v1/billing/items", module.Verb(authz.VerbAdmin), m.hItems)
	r.Handle("POST /api/v1/billing/items", module.Verb(authz.VerbAdmin), m.hAddItem)
	r.Handle("DELETE /api/v1/billing/items/{id}", module.Verb(authz.VerbAdmin), m.hDeleteItem)
	r.Handle("GET /api/v1/billing/report", module.Verb(authz.VerbAdmin), m.hReport)
	r.Handle("GET /api/v1/billing/report.csv", module.Verb(authz.VerbAdmin), m.hReportCSV)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, errNotFound):
		code = http.StatusNotFound
	case errors.Is(err, errDuplicate):
		code = http.StatusConflict
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func invalid(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
}

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		invalid(w, "Anfrage nicht lesbar: "+err.Error())
		return false
	}
	return true
}

func (m *Module) log(r *http.Request, objectType, id, action string, details map[string]any) {
	if m.audit != nil {
		m.audit.Log(module.Actor(r), objectType, id, action, details)
	}
}

func (m *Module) hCostCenters(w http.ResponseWriter, r *http.Request) {
	out, err := m.st.CostCenters(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"costCenters": out})
}

func (m *Module) hSaveCostCenter(w http.ResponseWriter, r *http.Request) {
	var c CostCenter
	if !read(w, r, &c) {
		return
	}
	c.ID = r.PathValue("id")
	c.Number, c.Name = strings.TrimSpace(c.Number), strings.TrimSpace(c.Name)
	if c.Number == "" || len(c.Number) > 40 || c.Name == "" || len(c.Name) > 200 {
		invalid(w, "Nummer (bis 40 Zeichen) und Name (bis 200 Zeichen) angeben")
		return
	}
	if c.Kind != "costcenter" && c.Kind != "production" {
		invalid(w, "Art ist costcenter oder production")
		return
	}
	out, err := m.st.SaveCostCenter(r.Context(), c)
	if err != nil {
		fail(w, err)
		return
	}
	m.log(r, "costCenter", out.ID, "costCenter.save", map[string]any{"number": out.Number, "active": out.Active})
	writeJSON(w, 200, out)
}

func (m *Module) hDeleteCostCenter(w http.ResponseWriter, r *http.Request) {
	ok, err := m.st.DeleteCostCenter(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	if !ok {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Auf diese Nummer ist schon gebucht; sie kann nur deaktiviert werden", "code": "in-use"})
		return
	}
	m.log(r, "costCenter", r.PathValue("id"), "costCenter.delete", nil)
	w.WriteHeader(http.StatusNoContent)
}

type assignedSubject struct {
	Subject
	CostCenterID string  `json:"costCenterId"`
	PerHour      float64 `json:"perHour"`
}

func (m *Module) hSubjects(w http.ResponseWriter, r *http.Request) {
	var subjects []Subject
	if m.Source != nil {
		var err error
		if subjects, err = m.Source.Subjects(r.Context()); err != nil {
			fail(w, err)
			return
		}
	}
	as, err := m.st.Assignments(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	rates, err := m.st.Rates(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]assignedSubject, 0, len(subjects))
	for _, s := range subjects {
		out = append(out, assignedSubject{Subject: s, CostCenterID: as[[2]string{s.Type, s.ID}], PerHour: rates[[2]string{s.Type, s.ID}]})
	}
	writeJSON(w, 200, map[string]any{"subjects": out})
}

func (m *Module) hAssign(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type         string `json:"type"`
		ID           string `json:"id"`
		CostCenterID string `json:"costCenterId"`
		ApplyFrom    string `json:"applyFrom"`
	}
	if !read(w, r, &in) {
		return
	}
	if !assignable[in.Type] || (in.ID == "" && in.Type != SubjectIdle) || len(in.ID) > 200 {
		invalid(w, "type (event, workflow, instance, process, idle) und id angeben")
		return
	}
	var from *time.Time
	if in.ApplyFrom != "" {
		t, err := time.ParseInLocation(dayFmt, in.ApplyFrom, time.Local)
		if err != nil {
			invalid(w, "applyFrom ist ein Datum JJJJ-MM-TT")
			return
		}
		from = &t
	}
	if err := m.st.Assign(r.Context(), in.Type, in.ID, in.CostCenterID, from); err != nil {
		fail(w, err)
		return
	}
	m.log(r, in.Type, in.ID, "billing.assign", map[string]any{"costCenter": in.CostCenterID, "applyFrom": in.ApplyFrom})
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) hRate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type    string  `json:"type"`
		ID      string  `json:"id"`
		PerHour float64 `json:"perHour"`
	}
	if !read(w, r, &in) {
		return
	}
	if !timed(in.Type) || in.ID == "" || len(in.ID) > 200 || in.PerHour < 0 || in.PerHour > 1e6 {
		invalid(w, "type (event, workflow, instance), id und perHour (0 bis 1000000) angeben")
		return
	}
	if err := m.st.SetRate(r.Context(), in.Type, in.ID, in.PerHour); err != nil {
		fail(w, err)
		return
	}
	m.log(r, in.Type, in.ID, "billing.rate", map[string]any{"perHour": in.PerHour})
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) hTariffs(w http.ResponseWriter, _ *http.Request) {
	t, err := m.tariffs()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, t)
}

func (m *Module) hSaveTariffs(w http.ResponseWriter, r *http.Request) {
	var t Tariffs
	if !read(w, r, &t) {
		return
	}
	t.Currency = strings.TrimSpace(t.Currency)
	if err := t.validate(); err != nil {
		invalid(w, err.Error())
		return
	}
	b, err := json.Marshal(t)
	if err == nil {
		err = m.settings.Put(tariffKey, b)
	}
	if err != nil {
		fail(w, err)
		return
	}
	m.log(r, "billing", "tariffs", "billing.tariffs", nil)
	writeJSON(w, 200, t)
}

func (m *Module) hItems(w http.ResponseWriter, r *http.Request) {
	out, err := m.st.Items(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": out})
}

func (m *Module) hAddItem(w http.ResponseWriter, r *http.Request) {
	var i Item
	if !read(w, r, &i) {
		return
	}
	i.Label = strings.TrimSpace(i.Label)
	if i.Label == "" || len(i.Label) > 200 {
		invalid(w, "Bezeichnung (bis 200 Zeichen) angeben")
		return
	}
	if _, err := time.Parse(dayFmt, i.Day); err != nil {
		invalid(w, "day ist ein Datum JJJJ-MM-TT")
		return
	}
	if i.Until != "" {
		if _, err := time.Parse(dayFmt, i.Until); err != nil || i.Until < i.Day {
			invalid(w, "until ist ein Datum ab day")
			return
		}
	}
	if i.Split != "" && i.Split != "hours" && i.Split != "coreHours" && i.Split != "energy" {
		invalid(w, "split ist leer, hours, coreHours oder energy")
		return
	}
	if i.Amount < -1e9 || i.Amount > 1e9 || i.Amount == 0 {
		invalid(w, "Betrag angeben")
		return
	}
	out, err := m.st.AddItem(r.Context(), i, module.Actor(r))
	if err != nil {
		fail(w, err)
		return
	}
	m.log(r, "billingItem", out.ID, "billing.item.add", map[string]any{"amount": out.Amount, "monthly": out.Monthly})
	writeJSON(w, 201, out)
}

func (m *Module) hDeleteItem(w http.ResponseWriter, r *http.Request) {
	if err := m.st.DeleteItem(r.Context(), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	m.log(r, "billingItem", r.PathValue("id"), "billing.item.delete", nil)
	w.WriteHeader(http.StatusNoContent)
}

func period(w http.ResponseWriter, r *http.Request) (time.Time, time.Time, bool) {
	from, err1 := time.Parse(dayFmt, r.URL.Query().Get("from"))
	to, err2 := time.Parse(dayFmt, r.URL.Query().Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 3*366*24*time.Hour {
		invalid(w, "from und to als Datum JJJJ-MM-TT, höchstens drei Jahre")
		return from, to, false
	}
	return from, to, true
}

func (m *Module) hReport(w http.ResponseWriter, r *http.Request) {
	from, to, ok := period(w, r)
	if !ok {
		return
	}
	rep, err := m.Report(r.Context(), from, to, time.Local)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, rep)
}

// csvText entschärft Zellen, die eine Tabellenkalkulation als Formel läse.
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (m *Module) hReportCSV(w http.ResponseWriter, r *http.Request) {
	from, to, ok := period(w, r)
	if !ok {
		return
	}
	rep, err := m.Report(r.Context(), from, to, time.Local)
	if err != nil {
		fail(w, err)
		return
	}
	by := map[string]CostCenter{}
	for _, c := range rep.CostCenters {
		by[c.ID] = c
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="abrechnung_`+rep.From+`_`+rep.To+`.csv"`)
	_, _ = w.Write([]byte("\ufeff")) // Umlaute in Tabellenkalkulationen
	c := csv.NewWriter(w)
	c.Comma = ';'
	num := func(v float64) string { return strings.Replace(strconv.FormatFloat(v, 'f', 3, 64), ".", ",", 1) }
	_ = c.Write([]string{"Nummer", "Bezeichnung", "Art", "Verursacher", "Stunden", "CPU-Kern-Stunden", "kWh gemessen", "kWh geschätzt", "Läufe", "davon Umlage", "Betrag", "Währung"})
	for _, l := range rep.Lines {
		cc := by[l.CostCenterID]
		_ = c.Write([]string{csvText(cc.Number), csvText(cc.Name), l.Type, csvText(l.Name), num(l.Hours), num(l.CoreHours), num(l.KWh), num(l.KWhEstimated), strconv.Itoa(l.Runs), num(l.Share), num(l.Amount), csvText(rep.Tariffs.Currency)})
	}
	c.Flush()
}
