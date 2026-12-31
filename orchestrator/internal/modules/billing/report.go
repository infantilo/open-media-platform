package billing

import (
	"context"
	"math"
	"slices"
	"time"
)

const dayFmt, monthFmt = "2006-01-02", "2006-01"

// SubjectItem kennzeichnet Allgemeinkosten in der Auswertung.
const SubjectItem = "item"

// Report ist die Auswertung eines Zeitraums (beide Tage einschließlich).
type Report struct {
	From        string       `json:"from"`
	To          string       `json:"to"`
	Tariffs     Tariffs      `json:"tariffs"` // Stand am Ende des Zeitraums
	CostCenters []CostCenter `json:"costCenters"`
	Lines       []Line       `json:"lines"`
	Total       float64      `json:"total"`
	// Closed: Monate, deren festgehaltener Stand verwendet wurde.
	Closed []string `json:"closed,omitempty"`
}

func timed(t string) bool {
	return t == SubjectEvent || t == SubjectWorkflow || t == SubjectInstance || t == SubjectIngest
}

// basis: die Größe, nach der ein Posten umgelegt wird. Leerlauf und Posten selbst tragen nichts.
func basis(l Line, split string) float64 {
	if l.Type == SubjectIdle || l.Type == SubjectItem {
		return 0
	}
	switch split {
	case "hours":
		if timed(l.Type) {
			return l.Hours
		}
	case "coreHours":
		return l.CoreHours
	case "energy":
		return l.KWh + l.KWhEstimated
	}
	return 0
}

func (l *Line) part(name string, v float64) {
	if v == 0 {
		return
	}
	if l.Parts == nil {
		l.Parts = map[string]float64{}
	}
	l.Parts[name] += v
}

// spread legt `total` nach Nutzung auf die Zeilen um. Ist eine Bezugsgröße größer als die Nutzung, bleibt der
// entsprechende Anteil übrig (`rest`). ok=false: es gibt nichts umzulegen.
func spread(lines []Line, split string, total, reference float64) (rest float64, ok bool) {
	var sum float64
	for _, l := range lines {
		sum += basis(l, split)
	}
	if sum <= 0 {
		return total, false
	}
	// In Cent verteilt und laufend gerundet: Anteile und Rest ergeben zusammen genau den Posten.
	cents := math.Round(total * 100)
	denom := max(sum, reference)
	done, acc := 0.0, 0.0
	for i := range lines {
		b := basis(lines[i], split)
		if b <= 0 {
			continue
		}
		acc += b
		upto := math.Round(cents * acc / denom)
		lines[i].Share += (upto - done) / 100
		lines[i].part("share", (upto-done)/100)
		done = upto
	}
	return (cents - done) / 100, true
}

// price setzt die Teile und den Betrag einer Zeile aus den Preisen.
func price(l *Line, t Tariffs, rates map[[2]string]float64) {
	own, hasOwn := rates[[2]string{l.Type, l.ID}]
	l.Parts = nil
	l.part("energy", (l.KWh+l.KWhEstimated)*t.PerKWh)
	l.part("cpu", l.CoreHours*t.PerCoreHour)
	switch {
	case timed(l.Type):
		if !hasOwn {
			own = t.PerRunHour
		}
		l.part("time", l.Hours*own)
	case l.Type == SubjectJob:
		l.part("job", l.Hours*t.PerJobHour)
	case l.Type == SubjectProcess:
		l.part("runs", float64(l.Runs)*t.PerProcessRun)
	case l.Type == SubjectStorage:
		if !hasOwn {
			own = t.PerGBMonth
		}
		l.part("storage", l.GBMonths*own)
	}
	l.part("transcript", l.MediaHours*t.PerTranscriptHour)
	l.part("transfer", l.TransferGB*t.PerGBTransfer)
	l.Amount = 0
	for _, v := range l.Parts {
		l.Amount += v
	}
}

// occurrences: wie oft ein Posten im Zeitraum anfällt (monatlich: je Monat am Tag des ersten Anfalls).
func occurrences(i Item, from, to time.Time) int {
	first, err := time.Parse(dayFmt, i.Day)
	if err != nil {
		return 0
	}
	if !i.Monthly {
		if first.Before(from) || first.After(to) {
			return 0
		}
		return 1
	}
	last := to
	if u, err := time.Parse(dayFmt, i.Until); err == nil && u.Before(last) {
		last = u
	}
	n := 0
	for k := 0; k < 1200; k++ {
		// Der 31. fällt in kürzeren Monaten auf deren letzten Tag.
		month := time.Date(first.Year(), first.Month()+time.Month(k), 1, 0, 0, 0, 0, time.UTC)
		day := min(first.Day(), month.AddDate(0, 1, -1).Day())
		at := month.AddDate(0, 0, day-1)
		if at.After(last) {
			break
		}
		if !at.Before(from) {
			n++
		}
	}
	return n
}

// merge addiert Zeilen gleichen Verursachers und gleicher Nummer.
func merge(dst []Line, idx map[[3]string]int, lines []Line) []Line {
	for _, l := range lines {
		k := [3]string{l.CostCenterID, l.Type, l.ID}
		i, ok := idx[k]
		if !ok {
			idx[k] = len(dst)
			l.Parts = cloneParts(l.Parts)
			dst = append(dst, l)
			continue
		}
		d := &dst[i]
		d.Name = l.Name
		d.Hours += l.Hours
		d.NodeHours += l.NodeHours
		d.CoreHours += l.CoreHours
		d.KWh += l.KWh
		d.KWhEstimated += l.KWhEstimated
		d.Runs += l.Runs
		d.TransferGB += l.TransferGB
		d.GBMonths += l.GBMonths
		d.MediaHours += l.MediaHours
		d.Share += l.Share
		d.Amount += l.Amount
		for name, v := range l.Parts {
			d.part(name, v)
		}
	}
	return dst
}

func cloneParts(p map[string]float64) map[string]float64 {
	if p == nil {
		return nil
	}
	out := make(map[string]float64, len(p))
	for k, v := range p {
		out[k] = v
	}
	return out
}

type prices struct {
	tariffs []TariffVersion
	rates   []Rate
	items   []Item
}

// month rechnet einen Abschnitt innerhalb eines Kalendermonats: Verbrauch je Preisstand, dann die Umlagen.
func (m *Module) month(ctx context.Context, p prices, from, to time.Time, loc *time.Location) ([]Line, error) {
	cuts := []time.Time{from}
	for _, v := range p.tariffs {
		cuts = append(cuts, parseDay(v.ValidFrom))
	}
	for _, r := range p.rates {
		cuts = append(cuts, parseDay(r.ValidFrom))
	}
	cuts = slices.DeleteFunc(cuts, func(t time.Time) bool { return t.Before(from) || t.After(to) })
	slices.SortFunc(cuts, time.Time.Compare)
	cuts = slices.Compact(cuts)
	var lines []Line
	idx := map[[3]string]int{}
	local := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc) }
	for i, start := range cuts {
		end := to.AddDate(0, 0, 1)
		if i+1 < len(cuts) {
			end = cuts[i+1]
		}
		sums, err := m.st.Sums(ctx, local(start), local(end))
		if err != nil {
			return nil, err
		}
		day := start.Format(dayFmt)
		t, rates := tariffsOn(p.tariffs, day), ratesOn(p.rates, day)
		for j := range sums {
			price(&sums[j], t, rates)
		}
		lines = merge(lines, idx, sums)
	}
	if tariffsOn(p.tariffs, to.Format(dayFmt)).SpreadIdle {
		spreadIdle(lines)
	}
	for _, i := range p.items {
		n := occurrences(i, from, to)
		if n == 0 {
			continue
		}
		total := float64(n) * i.Amount
		label := i.Label
		if i.Split != "" {
			rest, ok := spread(lines, i.Split, total, float64(n)*i.Basis)
			if ok {
				if math.Round(rest*100) == 0 {
					continue
				}
				total, label = rest, i.Label+" (nicht genutzt)"
			}
		}
		lines = append(lines, Line{CostCenterID: i.CostCenterID, Type: SubjectItem, ID: i.ID, Name: label, Runs: n, Amount: total})
	}
	return slices.DeleteFunc(lines, func(l Line) bool { return l.Type == "" }), nil
}

// spreadIdle verteilt den Leerlauf ohne eigene Nummer nach CPU-Stunden; ohne Nutzung bleibt er stehen.
func spreadIdle(lines []Line) {
	var total float64
	for _, l := range lines {
		if l.Type == SubjectIdle && l.CostCenterID == "" {
			total += l.Amount
		}
	}
	if total == 0 {
		return
	}
	if _, ok := spread(lines, "coreHours", total, 0); !ok {
		return
	}
	for i := range lines {
		if lines[i].Type == SubjectIdle && lines[i].CostCenterID == "" {
			lines[i].Amount, lines[i].Parts = 0, nil
		}
	}
}

func parseDay(s string) time.Time {
	t, _ := time.Parse(dayFmt, s)
	return t
}

// Report rechnet die Auswertung Monat für Monat; die Tage gelten in der Zeitzone `loc`. Abgeschlossene Monate, die
// ganz im Zeitraum liegen, kommen aus ihrem festgehaltenen Stand.
func (m *Module) Report(ctx context.Context, from, to time.Time, loc *time.Location) (Report, error) {
	r := Report{From: from.Format(dayFmt), To: to.Format(dayFmt), Lines: []Line{}}
	var p prices
	var err error
	if p.tariffs, err = m.st.TariffVersions(ctx, m.legacyTariffs); err != nil {
		return r, err
	}
	if p.rates, err = m.st.Rates(ctx); err != nil {
		return r, err
	}
	if p.items, err = m.st.Items(ctx); err != nil {
		return r, err
	}
	if r.CostCenters, err = m.st.CostCenters(ctx); err != nil {
		return r, err
	}
	r.Tariffs = tariffsOn(p.tariffs, r.To)
	closings, err := m.st.Closings(ctx)
	if err != nil {
		return r, err
	}
	closed := map[string]Report{}
	for _, c := range closings {
		closed[c.Month] = c.report
	}
	idx := map[[3]string]int{}
	known := map[string]bool{}
	for _, c := range r.CostCenters {
		known[c.ID] = true
	}
	for start := from; !start.After(to); {
		last := time.Date(start.Year(), start.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		end := last
		if to.Before(end) {
			end = to
		}
		if snap, ok := closed[start.Format(monthFmt)]; ok && start.Day() == 1 && end.Equal(last) {
			r.Lines = merge(r.Lines, idx, snap.Lines)
			r.Closed = append(r.Closed, start.Format(monthFmt))
			for _, c := range snap.CostCenters {
				if !known[c.ID] {
					known[c.ID], r.CostCenters = true, append(r.CostCenters, c)
				}
			}
		} else {
			lines, err := m.month(ctx, p, start, end, loc)
			if err != nil {
				return r, err
			}
			// Umlagen sind schon in Share; Beträge je Monat ohne sie führen, damit nichts doppelt zählt.
			r.Lines = merge(r.Lines, idx, withShare(lines))
		}
		start = last.AddDate(0, 0, 1)
	}
	for i := range r.Lines {
		l := &r.Lines[i]
		l.Share = math.Round(l.Share*100) / 100
		l.Amount = math.Round(l.Amount*100) / 100
		r.Total += l.Amount
	}
	r.Total = math.Round(r.Total*100) / 100
	slices.SortStableFunc(r.Lines, func(a, b Line) int {
		switch {
		case a.CostCenterID != b.CostCenterID:
			if a.CostCenterID < b.CostCenterID {
				return -1
			}
			return 1
		case a.Type < b.Type:
			return -1
		case a.Type > b.Type:
			return 1
		}
		return 0
	})
	return r, nil
}

// withShare rechnet die Umlage in den Betrag ein.
func withShare(lines []Line) []Line {
	for i := range lines {
		lines[i].Amount += lines[i].Share
	}
	return lines
}
