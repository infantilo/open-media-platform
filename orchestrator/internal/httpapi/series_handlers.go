package httpapi

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/series"
)

// WithSeries aktiviert GET /api/v1/diag/series.
func WithSeries(s *series.Store) HandlerOption { return func(o *handlerOptions) { o.series = s } }

// handleSeries: ohne subject die Liste der Reihen (?prefix= filtert, mehrfach möglich), sonst eine Reihe
// (?subject=&metric=&from=&to=, Unix-Sekunden; &format=csv).
func handleSeries(s *series.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("subject") == "" {
			writeJSON(w, http.StatusOK, s.List(q["prefix"]...))
			return
		}
		now := time.Now()
		at := func(key string, def time.Time) time.Time {
			if n, err := strconv.ParseInt(q.Get(key), 10, 64); err == nil && n > 0 {
				return time.Unix(n, 0)
			}
			return def
		}
		d, ok := s.Query(series.ID{Subject: q.Get("subject"), Metric: q.Get("metric")}, at("from", now.Add(-15*time.Minute)), at("to", now), now)
		if !ok {
			http.Error(w, "no such series", http.StatusNotFound)
			return
		}
		if q.Get("format") != "csv" {
			writeJSON(w, http.StatusOK, d)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="omp-series-`+sanitizeFileName(d.Metric)+`.csv"`)
		out := csv.NewWriter(w)
		unit := d.Unit
		if unit == "" {
			unit = "count"
		}
		_ = out.Write([]string{"time_utc", "avg_" + unit, "min", "max"})
		num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
		for _, p := range d.Points {
			_ = out.Write([]string{time.Unix(int64(p[0]), 0).UTC().Format(time.RFC3339), num(p[1]), num(p[2]), num(p[3])})
		}
		out.Flush()
	}
}
