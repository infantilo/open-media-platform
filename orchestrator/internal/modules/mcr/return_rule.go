package mcr

import (
	"slices"
	"sort"
	"time"
)

// Dynamischer Rückweg (Kap. 113.5, Konzept `docs/entwuerfe/ENTWURF-MCR-DYNAMIK.md` §3): „wer mich sendet, bekommt mich
// zurück“. Rein: aus den Angeboten der laufenden Workflows, dem Sendestatus und der Zeit wird die Speisung gewählt.

const (
	ReturnHold     = "hold"     // wer zuerst auf Sendung war, bleibt (Standard)
	ReturnNewest   = "newest"   // der zuletzt hinzugekommene Sender gewinnt
	ReturnPriority = "priority" // Rangfolge `order`

	DefaultReturnHoldSec = 10
	// returnFallbackPrefix kennzeichnet eine Ersatzleitung als Auswahl.
	returnFallbackPrefix = "line:"
)

// ReturnPolicy ist die Regel an der Leitung.
type ReturnPolicy struct {
	Policy  string   `json:"policy,omitempty"`
	HoldSec int      `json:"holdSec,omitempty"`
	Order   []string `json:"order,omitempty"`  // Workflow-IDs in Rangfolge (auch ohne Sendestatus nutzbar)
	Pinned  string   `json:"pinned,omitempty"` // Handschaltung: diese Workflow-ID
	// Fallback: Leitung des Events, deren Ton läuft, wenn kein Angebot taugt.
	Fallback string `json:"fallback,omitempty"`
}

// ReturnOffer ist das Angebot eines laufenden Workflows für eine Leitung.
type ReturnOffer struct {
	WorkflowID string `json:"workflowId"`
	Name       string `json:"name"`
	Output     string `json:"output"`
	OnAir      bool   `json:"onAir"`
	// Problem: warum das Angebot nicht genommen werden darf (z. B. Mix-minus nicht belegbar); leer = brauchbar.
	Problem string `json:"problem,omitempty"`
}

// ReturnState ist das Gedächtnis zwischen zwei Entscheidungen.
type ReturnState struct {
	Current string
	// OnSince: seit wann ein Workflow die Leitung (ununterbrochen) sendet.
	OnSince map[string]time.Time
	// LostSince: seit wann niemand mehr sendet (Null = jemand sendet oder nie gesendet).
	LostSince time.Time
}

// ReturnChoice ist die Entscheidung. Key: Workflow-ID, `line:<Leitung>` (Ersatz) oder leer (nichts).
type ReturnChoice struct {
	Key    string `json:"key"`
	Reason string `json:"reason"` // pinned | onAir | hold | order | fallback | none | unknown
	// OnAirCount: so viele brauchbare Angebote senden gerade.
	OnAirCount int `json:"onAirCount"`
}

// ChooseReturn wählt die Speisung. `settled` = der Sendestatus ist vollständig bekannt; sonst wird nichts umgeschaltet.
func ChooseReturn(p ReturnPolicy, offers []ReturnOffer, st ReturnState, now time.Time, settled bool) (ReturnChoice, ReturnState) {
	if !settled {
		return ReturnChoice{Key: st.Current, Reason: "unknown"}, st
	}
	next := ReturnState{OnSince: map[string]time.Time{}, LostSince: st.LostSince}
	usable := map[string]ReturnOffer{}
	var sending []string
	for _, o := range offers {
		if o.OnAir {
			since, ok := st.OnSince[o.WorkflowID]
			if !ok {
				since = now
			}
			next.OnSince[o.WorkflowID] = since
		}
		if o.Problem != "" {
			continue
		}
		usable[o.WorkflowID] = o
		if o.OnAir {
			sending = append(sending, o.WorkflowID)
		}
	}
	done := func(key, reason string) (ReturnChoice, ReturnState) {
		next.Current = key
		return ReturnChoice{Key: key, Reason: reason, OnAirCount: len(sending)}, next
	}
	if len(sending) > 0 {
		next.LostSince = time.Time{}
	} else if next.LostSince.IsZero() && len(st.OnSince) > 0 {
		next.LostSince = now
	}
	if _, ok := usable[p.Pinned]; ok && p.Pinned != "" {
		return done(p.Pinned, "pinned")
	}
	if len(sending) > 0 {
		rank := func(id string) int {
			if i := slices.Index(p.Order, id); i >= 0 {
				return i
			}
			return len(p.Order)
		}
		sort.Slice(sending, func(i, j int) bool {
			a, b := sending[i], sending[j]
			switch {
			case p.Policy == ReturnPriority && rank(a) != rank(b):
				return rank(a) < rank(b)
			case !next.OnSince[a].Equal(next.OnSince[b]):
				if p.Policy == ReturnNewest {
					return next.OnSince[a].After(next.OnSince[b])
				}
				return next.OnSince[a].Before(next.OnSince[b])
			case rank(a) != rank(b):
				return rank(a) < rank(b)
			}
			return a < b
		})
		if (p.Policy == "" || p.Policy == ReturnHold) && slices.Contains(sending, st.Current) {
			return done(st.Current, "onAir")
		}
		return done(sending[0], "onAir")
	}
	// Niemand sendet: den letzten Rückweg eine Haltezeit behalten.
	hold := p.HoldSec
	if hold <= 0 {
		hold = DefaultReturnHoldSec
	}
	if _, ok := usable[st.Current]; ok && !next.LostSince.IsZero() && now.Sub(next.LostSince) < time.Duration(hold)*time.Second {
		return done(st.Current, "hold")
	}
	for _, id := range p.Order {
		if _, ok := usable[id]; ok {
			return done(id, "order")
		}
	}
	if p.Fallback != "" {
		return done(returnFallbackPrefix+p.Fallback, "fallback")
	}
	return done("", "none")
}
