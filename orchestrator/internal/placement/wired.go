package placement

import (
	"maps"
	"slices"
)

// Unwired nennt die Pflicht-Verdrahtungen, die fehlen (AP12): ohne sie fällt still eine Funktion aus.
func (e *Engine) Unwired() []string {
	wired := map[string]bool{
		"SetPrediction":       e.trends != nil,
		"SetAdviceObserver":   e.adviceObs != nil,
		"SetTypeAvailability": e.typeAvail != nil,
	}
	return slices.DeleteFunc(slices.Sorted(maps.Keys(wired)), func(name string) bool { return wired[name] })
}
