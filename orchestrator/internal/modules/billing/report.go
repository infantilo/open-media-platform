package billing

import (
	"context"
	"math"
	"time"
)

const dayFmt = "2006-01-02"

// SubjectItem kennzeichnet Allgemeinkosten in der Auswertung.
const SubjectItem = "item"

// Report ist die Auswertung eines Zeitraums (beide Tage einschließlich).
type Report struct {
	From        string       `json:"from"`
	To          string       `json:"to"`
	Tariffs     Tariffs      `json:"tariffs"`
	CostCenters []CostCenter `json:"costCenters"`
	Lines       []Line       `json:"lines"`
	Total       float64      `json:"total"`
}

func timed(t string) bool { return t == SubjectEvent || t == SubjectWorkflow || t == SubjectInstance }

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

// spread legt `total` nach Nutzung auf die Zeilen um; false, wenn es keine Nutzung gibt.
func spread(lines []Line, split string, total float64) bool {
	var sum float64
	for _, l := range lines {
		sum += basis(l, split)
	}
	if sum <= 0 {
		return false
	}
	// In Cent verteilt und laufend gerundet: die Anteile ergeben zusammen genau den Posten.
	cents, done, acc := math.Round(total*100), 0.0, 0.0
	for i := range lines {
		b := basis(lines[i], split)
		if b <= 0 {
			continue
		}
		acc += b
		upto := math.Round(cents * acc / sum)
		lines[i].Share += (upto - done) / 100
		done = upto
	}
	return true
}

func amount(l Line, t Tariffs, rates map[[2]string]float64) float64 {
	a := (l.KWh+l.KWhEstimated)*t.PerKWh + l.CoreHours*t.PerCoreHour + float64(l.Runs)*t.PerProcessRun
	if timed(l.Type) {
		rate, own := rates[[2]string{l.Type, l.ID}]
		if !own {
			rate = t.PerRunHour
		}
		a += l.Hours * rate
	}
	return a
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

// Report rechnet die Auswertung; die Tage gelten in der Zeitzone `loc`.
func (m *Module) Report(ctx context.Context, from, to time.Time, loc *time.Location) (Report, error) {
	r := Report{From: from.Format(dayFmt), To: to.Format(dayFmt)}
	var err error
	if r.Tariffs, err = m.tariffs(); err != nil {
		return r, err
	}
	if r.CostCenters, err = m.st.CostCenters(ctx); err != nil {
		return r, err
	}
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	end := time.Date(to.Year(), to.Month(), to.Day()+1, 0, 0, 0, 0, loc)
	if r.Lines, err = m.st.Sums(ctx, start, end); err != nil {
		return r, err
	}
	rates, err := m.st.Rates(ctx)
	if err != nil {
		return r, err
	}
	for i := range r.Lines {
		r.Lines[i].Amount = math.Round(amount(r.Lines[i], r.Tariffs, rates)*100) / 100
	}
	items, err := m.st.Items(ctx)
	if err != nil {
		return r, err
	}
	for _, i := range items {
		if n := occurrences(i, from, to); n > 0 {
			if i.Split != "" && spread(r.Lines, i.Split, float64(n)*i.Amount) {
				continue
			}
			r.Lines = append(r.Lines, Line{CostCenterID: i.CostCenterID, Type: SubjectItem, ID: i.ID, Name: i.Label, Runs: n, Amount: float64(n) * i.Amount})
		}
	}
	for i := range r.Lines {
		r.Lines[i].Share = math.Round(r.Lines[i].Share*100) / 100
		r.Lines[i].Amount = math.Round((r.Lines[i].Amount+r.Lines[i].Share)*100) / 100
		r.Total += r.Lines[i].Amount
	}
	r.Total = math.Round(r.Total*100) / 100
	return r, nil
}
