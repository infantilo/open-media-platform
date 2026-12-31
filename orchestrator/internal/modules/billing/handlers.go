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
	r.Handle("GET /api/v1/billing/assignments", module.Verb(authz.VerbAdmin), m.hAssignment)
	r.Handle("PUT /api/v1/billing/assignments", module.Verb(authz.VerbAdmin), m.hAssign)
	r.Handle("POST /api/v1/billing/rebook", module.Verb(authz.VerbAdmin), m.hRebook)
	r.Handle("GET /api/v1/billing/tariffs/versions", module.Verb(authz.VerbAdmin), m.hTariffVersions)
	r.Handle("DELETE /api/v1/billing/tariffs/versions/{validFrom}", module.Verb(authz.VerbAdmin), m.hDeleteTariffVersion)
	r.Handle("GET /api/v1/billing/closings", module.Verb(authz.VerbAdmin), m.hClosings)
	r.Handle("POST /api/v1/billing/closings", module.Verb(authz.VerbAdmin), m.hClose)
	r.Handle("DELETE /api/v1/billing/closings/{month}", module.Verb(authz.VerbAdmin), m.hReopen)
	r.Handle("PUT /api/v1/billing/items/{id}", module.Verb(authz.VerbAdmin), m.hEndItem)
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
	now := ratesOn(rates, m.now().Format(dayFmt))
	out := make([]assignedSubject, 0, len(subjects))
	for _, s := range subjects {
		out = append(out, assignedSubject{Subject: s, CostCenterID: as[[2]string{s.Type, s.ID}], PerHour: now[[2]string{s.Type, s.ID}]})
	}
	writeJSON(w, 200, map[string]any{"subjects": out})
}

// hAssignment: die eigene Nummer eines Trägers und die, die er von übergeordneten erbt.
func (m *Module) hAssignment(w http.ResponseWriter, r *http.Request) {
	typ, id := r.URL.Query().Get("type"), r.URL.Query().Get("id")
	if !assignable[typ] || len(id) > 200 || id == "" {
		invalid(w, "type und id angeben")
		return
	}
	as, err := m.st.Assignments(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]string{"costCenterId": as[[2]string{typ, id}], "inherited": "", "from": ""}
	if m.Parents != nil && out["costCenterId"] == "" {
		for _, p := range m.Parents(r.Context(), typ, id) {
			t, pid, _ := strings.Cut(p, ":")
			if cc := as[[2]string{t, pid}]; cc != "" {
				out["inherited"], out["from"] = cc, p
				break
			}
		}
	}
	writeJSON(w, 200, out)
}

// open verweigert Änderungen, die in einen abgeschlossenen Zeitraum wirken würden.
func (m *Module) open(w http.ResponseWriter, r *http.Request, day string) bool {
	until, err := m.st.closedUntil(r.Context())
	if err != nil {
		fail(w, err)
		return false
	}
	if until != "" && day <= until {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Bis " + until + " ist abgeschlossen", "code": "closed"})
		return false
	}
	return true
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
	if !assignable[in.Type] || (in.ID == "" && in.Type != SubjectIdle && in.Type != SubjectStorage) || len(in.ID) > 200 {
		invalid(w, "type (event, workflow, instance, process, idle, ingest, asset, collection, storage, jobkind) und id angeben")
		return
	}
	var from *time.Time
	if in.ApplyFrom != "" {
		t, err := time.ParseInLocation(dayFmt, in.ApplyFrom, time.Local)
		if err != nil {
			invalid(w, "applyFrom ist ein Datum JJJJ-MM-TT")
			return
		}
		if !m.open(w, r, in.ApplyFrom) {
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

func (m *Module) hRebook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		From string `json:"from"`
		To   string `json:"to"`
		Old  string `json:"fromCostCenterId"`
		New  string `json:"toCostCenterId"`
	}
	if !read(w, r, &in) {
		return
	}
	from, err1 := time.ParseInLocation(dayFmt, in.From, time.Local)
	to, err2 := time.ParseInLocation(dayFmt, in.To, time.Local)
	if err1 != nil || err2 != nil || to.Before(from) || in.Type == "" || len(in.Type) > 20 || len(in.ID) > 200 || in.Old == in.New {
		invalid(w, "type, id, from, to (JJJJ-MM-TT) und zwei verschiedene Nummern angeben")
		return
	}
	if !m.open(w, r, in.From) {
		return
	}
	if in.New != "" {
		if err := m.Check(r.Context(), in.New); err != nil {
			fail(w, err)
			return
		}
	}
	n, err := m.st.Rebook(r.Context(), in.Type, in.ID, in.Old, in.New, from, to.AddDate(0, 0, 1))
	if err != nil {
		fail(w, err)
		return
	}
	m.log(r, in.Type, in.ID, "billing.rebook", map[string]any{"from": in.From, "to": in.To, "old": in.Old, "new": in.New, "rows": n})
	writeJSON(w, 200, map[string]int{"rows": n})
}

func (m *Module) hRate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type      string  `json:"type"`
		ID        string  `json:"id"`
		PerHour   float64 `json:"perHour"`
		ValidFrom string  `json:"validFrom"`
	}
	if !read(w, r, &in) {
		return
	}
	if !(timed(in.Type) || in.Type == SubjectStorage) || (in.ID == "" && in.Type != SubjectStorage) || len(in.ID) > 200 || in.PerHour < 0 || in.PerHour > 1e6 {
		invalid(w, "type (event, workflow, instance, ingest, storage), id und perHour (0 bis 1000000) angeben")
		return
	}
	if in.ValidFrom == "" {
		in.ValidFrom = m.now().Format(dayFmt)
	}
	if _, err := time.Parse(dayFmt, in.ValidFrom); err != nil {
		invalid(w, "validFrom ist ein Datum JJJJ-MM-TT")
		return
	}
	if !m.open(w, r, in.ValidFrom) {
		return
	}
	if err := m.st.SetRate(r.Context(), Rate{Type: in.Type, ID: in.ID, ValidFrom: in.ValidFrom, Price: in.PerHour}); err != nil {
		fail(w, err)
		return
	}
	m.log(r, in.Type, in.ID, "billing.rate", map[string]any{"perHour": in.PerHour, "validFrom": in.ValidFrom})
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) hTariffs(w http.ResponseWriter, r *http.Request) {
	t, err := m.st.TariffAt(r.Context(), m.now(), m.legacyTariffs)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, t)
}

func (m *Module) hTariffVersions(w http.ResponseWriter, r *http.Request) {
	out, err := m.st.TariffVersions(r.Context(), m.legacyTariffs)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"versions": out})
}

// hSaveTariffs: ein Stand ab `validFrom` (ohne Angabe ab heute; der allererste gilt schon immer).
func (m *Module) hSaveTariffs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tariffs
		ValidFrom string `json:"validFrom"`
	}
	if !read(w, r, &in) {
		return
	}
	in.Currency = strings.TrimSpace(in.Currency)
	if err := in.validate(); err != nil {
		invalid(w, err.Error())
		return
	}
	all, err := m.st.TariffVersions(r.Context(), m.legacyTariffs)
	if err != nil {
		fail(w, err)
		return
	}
	if in.ValidFrom == "" {
		in.ValidFrom = m.now().Format(dayFmt)
		if len(all) == 0 {
			in.ValidFrom = firstDay
		}
	}
	if _, err := time.Parse(dayFmt, in.ValidFrom); err != nil {
		invalid(w, "validFrom ist ein Datum JJJJ-MM-TT")
		return
	}
	if !(len(all) == 0 && in.ValidFrom == firstDay) && !m.open(w, r, in.ValidFrom) {
		return
	}
	if err := m.st.SaveTariffs(r.Context(), TariffVersion{ValidFrom: in.ValidFrom, Tariffs: in.Tariffs}, module.Actor(r)); err != nil {
		fail(w, err)
		return
	}
	m.log(r, "billing", "tariffs", "billing.tariffs", map[string]any{"validFrom": in.ValidFrom})
	writeJSON(w, 200, in.Tariffs)
}

func (m *Module) hDeleteTariffVersion(w http.ResponseWriter, r *http.Request) {
	day := r.PathValue("validFrom")
	if !m.open(w, r, day) {
		return
	}
	res, err := m.st.db.ExecContext(r.Context(), `DELETE FROM billing_tariffs WHERE to_char(valid_from,'YYYY-MM-DD')=$1`, day)
	if err != nil {
		fail(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, errNotFound)
		return
	}
	m.log(r, "billing", "tariffs", "billing.tariffs.delete", map[string]any{"validFrom": day})
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) hClosings(w http.ResponseWriter, r *http.Request) {
	out, err := m.st.Closings(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"closings": out})
}

// hClose schließt einen vergangenen Kalendermonat ab, lückenlos nach dem letzten.
func (m *Module) hClose(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Month string `json:"month"`
	}
	if !read(w, r, &in) {
		return
	}
	from, err := time.Parse(monthFmt, in.Month)
	if err != nil || in.Month >= m.now().Format(monthFmt) {
		invalid(w, "month ist ein vergangener Monat JJJJ-MM")
		return
	}
	all, err := m.st.Closings(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if n := len(all); n > 0 {
		prev, _ := time.Parse(monthFmt, all[n-1].Month)
		if next := prev.AddDate(0, 1, 0).Format(monthFmt); in.Month != next {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Als Nächstes ist " + next + " abzuschließen", "code": "order"})
			return
		}
	}
	rep, err := m.Report(r.Context(), from, from.AddDate(0, 1, -1), time.Local)
	if err != nil {
		fail(w, err)
		return
	}
	b, err := json.Marshal(rep)
	if err == nil {
		_, err = m.st.db.ExecContext(r.Context(), `INSERT INTO billing_closings (month, report, closed_by) VALUES ($1,$2,$3)`, in.Month, b, module.Actor(r))
	}
	if err != nil {
		fail(w, err)
		return
	}
	m.log(r, "billing", in.Month, "billing.close", map[string]any{"total": rep.Total})
	writeJSON(w, 201, map[string]any{"month": in.Month, "total": rep.Total})
}

// hReopen öffnet nur den letzten Abschluss wieder, mit Begründung.
func (m *Module) hReopen(w http.ResponseWriter, r *http.Request) {
	month, reason := r.PathValue("month"), strings.TrimSpace(r.URL.Query().Get("reason"))
	if reason == "" || len(reason) > 500 {
		invalid(w, "reason (Begründung, bis 500 Zeichen) angeben")
		return
	}
	res, err := m.st.db.ExecContext(r.Context(), `DELETE FROM billing_closings WHERE month=$1 AND month=(SELECT max(month) FROM billing_closings)`, month)
	if err != nil {
		fail(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Nur der letzte Abschluss lässt sich wieder öffnen", "code": "order"})
		return
	}
	m.log(r, "billing", month, "billing.reopen", map[string]any{"reason": reason})
	w.WriteHeader(http.StatusNoContent)
}

// hEndItem setzt nur das Ende eines monatlichen Postens: so bleibt Abgerechnetes unverändert.
func (m *Module) hEndItem(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Until string `json:"until"`
	}
	if !read(w, r, &in) {
		return
	}
	if _, err := time.Parse(dayFmt, in.Until); err != nil {
		invalid(w, "until ist ein Datum JJJJ-MM-TT")
		return
	}
	if !m.open(w, r, in.Until) {
		return
	}
	res, err := m.st.db.ExecContext(r.Context(), `UPDATE billing_items SET until=$2 WHERE id=$1 AND monthly AND day<=$2`, r.PathValue("id"), in.Until)
	if err != nil {
		fail(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, errNotFound)
		return
	}
	m.log(r, "billingItem", r.PathValue("id"), "billing.item.end", map[string]any{"until": in.Until})
	w.WriteHeader(http.StatusNoContent)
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
	if !m.open(w, r, i.Day) {
		return
	}
	if i.Basis < 0 || i.Basis > 1e9 {
		invalid(w, "basis liegt zwischen 0 und 1000000000")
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
	items, err := m.st.Items(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	for _, i := range items {
		if i.ID == r.PathValue("id") && !m.open(w, r, i.Day) {
			return
		}
	}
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
	_ = c.Write([]string{"Nummer", "Bezeichnung", "Art", "Verursacher", "Stunden", "CPU-Kern-Stunden", "kWh gemessen", "kWh geschätzt", "Läufe", "GB übertragen", "GB-Monate", "Medienstunden", "davon Umlage", "Betrag", "Währung"})
	for _, l := range rep.Lines {
		cc := by[l.CostCenterID]
		_ = c.Write([]string{csvText(cc.Number), csvText(cc.Name), l.Type, csvText(l.Name), num(l.Hours), num(l.CoreHours), num(l.KWh), num(l.KWhEstimated), strconv.Itoa(l.Runs), num(l.TransferGB), num(l.GBMonths), num(l.MediaHours), num(l.Share), num(l.Amount), csvText(rep.Tariffs.Currency)})
	}
	c.Flush()
}
