package trends

import (
	"context"
	"time"
)

// BandDays: unter so vielen Vergleichswerten wird kein Normalbereich gezeigt.
const BandDays = 7

// Band ist der Normalbereich einer Stunde: Median ± 3 × 1,4826 × MAD der gleichen Tageszeit an früheren Tagen.
type Band struct {
	Hour   int64   `json:"hour"` // Unix-Sekunden, Beginn der Stunde
	Median float64 `json:"median"`
	Low    float64 `json:"low"`
	High   float64 `json:"high"`
}

// Bands liefert den Normalbereich für jede Stunde zwischen from und to; Stunden mit zu wenig Vergleich fehlen.
func Bands(pts []Point, from, to, now time.Time) []Band {
	out := []Band{}
	for h := from.UTC().Truncate(time.Hour); !h.After(to); h = h.Add(time.Hour) {
		base := baselineFor(pts, Point{T: h}, now)
		if len(base) < BandDays {
			continue
		}
		m := median(base)
		d := devMADFactor * 1.4826 * mad(base, m)
		out = append(out, Band{Hour: h.Unix(), Median: m, Low: max(0, m-d), High: m + d})
	}
	return out
}

// History liefert den Stundenverlauf einer Reihe.
func (c *Collector) History(ctx context.Context, subject, metric string) ([]Point, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT hour, avg, max FROM trend_hourly WHERE subject = $1 AND metric = $2 ORDER BY hour`, subject, metric)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Point
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.T, &p.Avg, &p.Max); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
