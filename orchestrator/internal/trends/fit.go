package trends

import (
	"slices"
	"time"
)

// Fit ist die Startprüfung „passt das?“: was ein Node-Typ bisher gebraucht hat gegen die aktuelle Last des Rechners.
// Sie warnt nur, sie sperrt nie.
type Fit struct {
	Verdict    string  `json:"verdict"`    // ok | tight | over | unknown
	Confidence string  `json:"confidence"` // good | rough | none
	NeedCPU    float64 `json:"needCpu"`    // Prozent des ganzen Rechners (95. Perzentil der Stundenwerte)
	HostCPU    float64 `json:"hostCpu"`
	Days       int     `json:"days"`
}

// EvaluateFit: unter 70 % Summe passt es, bis 90 % wird es knapp.
func EvaluateFit(pts []Point, hostCPU float64, hostKnown bool) Fit {
	f := Fit{Verdict: "unknown", Confidence: "none", HostCPU: hostCPU}
	if len(pts) == 0 || !hostKnown {
		return f
	}
	values := make([]float64, len(pts))
	days := map[string]bool{}
	for i, p := range pts {
		values[i] = p.Max
		days[p.T.UTC().Format(time.DateOnly)] = true
	}
	slices.Sort(values)
	f.NeedCPU, f.Days = values[(len(values)-1)*95/100], len(days)
	f.Confidence = "rough"
	if f.Days >= 14 {
		f.Confidence = "good"
	}
	switch sum := hostCPU + f.NeedCPU; {
	case sum < 70:
		f.Verdict = "ok"
	case sum < 90:
		f.Verdict = "tight"
	default:
		f.Verdict = "over"
	}
	return f
}
