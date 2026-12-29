package workflows

import (
	"maps"
	"slices"
)

// Unwired nennt die Pflicht-Verdrahtungen, die fehlen (AP12): ohne sie fällt still eine Funktion aus.
func (s *Service) Unwired() []string {
	wired := map[string]bool{
		"SetDomains":        s.domains != nil,
		"SetHostMetrics":    s.hostMetrics != nil,
		"SetHostBeats":      s.hostBeats != nil,
		"SetLocalLoad":      s.localLoad != nil,
		"SetIdentity":       s.identity != "",
		"SetOperations":     s.opLog != nil,
		"SetOnAir":          s.onAir != nil,
		"SetAlert":          s.alert != nil,
		"SetRunRecorder":    s.runs != nil,
		"SetIOPortClaimer":  s.ioPorts != nil,
		"SetRegistryPoller": s.registryPoller != nil,
	}
	return slices.DeleteFunc(slices.Sorted(maps.Keys(wired)), func(name string) bool { return wired[name] })
}
