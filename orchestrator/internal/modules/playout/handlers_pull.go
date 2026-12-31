package playout

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/playout"
)

// Pullliste (Kap. 127): was einem Channel für die kommende Sendung noch fehlt, für Archiv-/MAM-Systeme und Menschen.
// Die Automation rechnet sie (Node-Parameter `pullList`); hier werden Zeitraum und Ausgabeformat gewählt.

// NodeParamReader liest einen Parameter der Automations-Instanz eines Channels.
type NodeParamReader func(ctx context.Context, ch playout.Channel, name string) (json.RawMessage, error)

// ErrNoInstance: für den Channel läuft gerade keine Automation.
var ErrNoInstance = errors.New("für diesen Channel läuft keine Automation")

type pullEntry struct {
	Kind            string  `json:"kind"`
	Name            string  `json:"name"`
	Title           string  `json:"title"`
	State           string  `json:"state"`
	Detail          string  `json:"detail"`
	FirstStartMs    *int64  `json:"firstStartMs"`
	Count           int     `json:"count"`
	Urgency         string  `json:"urgency"`
	AssetID         string  `json:"assetId,omitempty"`
	Fetchable       bool    `json:"fetchable"`
	Progress        float64 `json:"progress"`
	EstimateSeconds float64 `json:"estimateSeconds"`
}

type pullDoc struct {
	UpdatedMs int64       `json:"updatedMs"`
	Events    int         `json:"events"`
	Error     string      `json:"error"`
	Entries   []pullEntry `json:"entries"`
}

// PullDoc ist die Antwort der Pull-Liste (für die API-Beschreibung).
type PullDoc = pullDoc

// handleGetPullList: GET /api/v1/playout/channels/{id}/pull-list?hours=24&from=…&to=…&format=csv
func handleGetPullList(read NodeParamReader, svc PlayoutService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ch, err := svc.GetChannel(r.PathValue("id"))
		if err != nil {
			writePlayoutError(w, err)
			return
		}
		q := r.URL.Query()
		var from, to time.Time
		for name, dst := range map[string]*time.Time{"from": &from, "to": &to} {
			if v := q.Get(name); v != "" {
				if *dst, err = time.Parse(time.RFC3339, v); err != nil {
					http.Error(w, name+": RFC 3339 erwartet", http.StatusBadRequest)
					return
				}
			}
		}
		if v := q.Get("hours"); v != "" {
			h, err := strconv.ParseFloat(v, 64)
			if err != nil || !(h > 0 && h <= 24*31) {
				http.Error(w, "hours: Zahl größer 0 bis 744 erwartet", http.StatusBadRequest)
				return
			}
			to = time.Now().Add(time.Duration(h * float64(time.Hour)))
		}
		raw, err := read(r.Context(), ch, "pullList")
		if errors.Is(err, ErrNoInstance) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, "Automation nicht erreichbar: "+err.Error(), http.StatusBadGateway)
			return
		}
		var doc pullDoc
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &doc); err != nil {
				http.Error(w, "Pullliste der Automation nicht lesbar", http.StatusBadGateway)
				return
			}
		}
		kept := make([]pullEntry, 0, len(doc.Entries))
		for _, e := range doc.Entries {
			// Ohne bekannte Sendezeit (manueller Start davor) kann es jederzeit gebraucht werden: nie wegfiltern.
			if e.FirstStartMs != nil {
				t := time.UnixMilli(*e.FirstStartMs)
				if (!from.IsZero() && t.Before(from)) || (!to.IsZero() && t.After(to)) {
					continue
				}
			}
			kept = append(kept, e)
		}
		doc.Entries = kept
		if q.Get("format") == "csv" {
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="pull-list-`+ch.ID+`.csv"`)
			cw := csv.NewWriter(w)
			_ = cw.Write([]string{"first_start", "urgency", "kind", "name", "title", "state", "detail", "count", "asset_id"})
			for _, e := range kept {
				start := ""
				if e.FirstStartMs != nil {
					start = time.UnixMilli(*e.FirstStartMs).UTC().Format(time.RFC3339)
				}
				_ = cw.Write([]string{start, e.Urgency, e.Kind, csvSafe(e.Name), csvSafe(e.Title), e.State, csvSafe(e.Detail), strconv.Itoa(e.Count), e.AssetID})
			}
			cw.Flush()
			return
		}
		writeJSON(w, http.StatusOK, doc)
	}
}

// csvSafe verhindert, dass ein Titel in Tabellenprogrammen als Formel ausgeführt wird.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@", rune(s[0])) {
		return "'" + s
	}
	return s
}
