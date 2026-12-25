package flowstate

import "time"

// Zustände einer Leitung (Rang aufsteigend nach Schwere, s. rank).
const (
	Flowing    = "flowing"
	Idle       = "idle"
	Unmeasured = "unmeasured"
	Waiting    = "waiting"
	Degraded   = "degraded"
	NoWriter   = "no-writer"
	Stalled    = "stalled"
	Rejected   = "rejected"
)

// Gründe (feste Kennungen; den Text baut die Oberfläche).
const (
	ReasonSourceStalled = "source-stalled"
	ReasonFormat        = "format"
	ReasonRateLow       = "rate-low"
	ReasonLayout        = "layout"
	ReasonNoReport      = "no-report"
	ReasonNoReader      = "no-reader"
	ReasonNodeProblem   = "node-problem"
)

// Alle Schwellen sind eigene Vorgaben, keine Normwerte.
const (
	// StallAfter: so lange darf der Schreibstand stehen. Geparkte Ausgänge schreiben nur alle 2 s kurz.
	StallAfter = 5 * time.Second
	// rateFloor: Anteil geschriebener Bilder, unter dem die Rate als zu niedrig gilt …
	rateFloor = 0.9
	// … und das in so vielen Abtastungen nacheinander.
	rateSamples = 3
	// Haltezeit in Abtastungen.
	worsenAfter  = 2
	improveAfter = 3
)

var rank = map[string]int{Flowing: 0, Idle: 1, Unmeasured: 2, Waiting: 3, Degraded: 4, NoWriter: 5, Stalled: 6, Rejected: 7}

// Rate ist Soll und Ist in Einheiten je Sekunde.
type Rate struct {
	Nominal   float64 `json:"nominal"`
	Effective float64 `json:"effective"`
	// Basis: "ring" = Stichprobe im gemeinsamen Speicher.
	Basis string `json:"basis"`
}

// Media ist der gemessene Zustand einer Leitung. Felder, die nicht gemessen sind, fehlen (nie 0 als Ersatz).
type Media struct {
	State   string    `json:"state"`
	Reason  string    `json:"reason,omitempty"`
	Since   time.Time `json:"since"`
	Witness []string  `json:"witness,omitempty"`
	Rate    *Rate     `json:"rate,omitempty"`
	// Lost: vom Empfänger gezählt, in der letzten Minute verlorene Einheiten (Bilder, Tonblöcke).
	Lost uint64 `json:"lost,omitempty"`
	// Losing: der Verlust dauert noch an.
	Losing bool `json:"losing,omitempty"`
}

// Changed: unterscheidet sich die Aussage (ohne Messwerte, die ständig schwanken)?
func (m *Media) Changed(other *Media) bool {
	if m == nil || other == nil {
		return m != other
	}
	return m.State != other.State || m.Reason != other.Reason || m.Lost != other.Lost || m.Losing != other.Losing
}

// observation ist, was eine Abtastung an einem Flow sieht.
type observation struct {
	head      Head
	headErr   error
	writer    bool
	stillFor  time.Duration
	seenMove  bool
	ringRatio []float64 // jüngste Anteile geschriebener Bilder, neuester zuletzt
	unread    bool      // seit StallAfter kein Lesezugriff (nur Bild)
}

// evaluate ist die reine Regel (Reihenfolge ist Teil der Aussage). ok = false: noch keine Aussage möglich.
func evaluate(o observation) (state, reason string, ok bool) {
	switch {
	case o.headErr != nil:
		return Unmeasured, ReasonLayout, true
	case !o.writer:
		return NoWriter, "", true
	case o.head.Index == 0:
		return Waiting, "", true
	}
	// Datenflüsse dürfen leer sein: sie stehen nie „rot“.
	if o.head.Format == FormatData {
		return Flowing, "", true
	}
	if o.stillFor >= StallAfter {
		return Stalled, ReasonSourceStalled, true
	}
	if !o.seenMove {
		return "", "", false
	}
	if n := len(o.ringRatio); n >= rateSamples {
		low := true
		for _, r := range o.ringRatio[n-rateSamples:] {
			low = low && r < rateFloor
		}
		if low {
			// Wenige Bilder, die ohnehin niemand liest: Nodes sparen dann absichtlich.
			if o.unread {
				return Idle, ReasonNoReader, true
			}
			return Degraded, ReasonRateLow, true
		}
	}
	return Flowing, "", true
}
