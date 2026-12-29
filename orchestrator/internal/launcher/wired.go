package launcher

import (
	"maps"
	"slices"
)

// Unwired nennt die Pflicht-Verdrahtungen, die fehlen (AP12): ohne sie fällt still eine Funktion aus.
func (l *Launcher) Unwired() []string {
	wired := map[string]bool{
		"SetServiceToken":       l.serviceToken != "",
		"SetNodeAPIToken":       l.nodeAPIToken != "",
		"SetOrchestratorURL":    l.orchestratorURL != "",
		"SetRestartObserver":    l.restartObserver != nil,
		"SetFailoverObserver":   l.failoverObserver != nil,
		"SetStartReserver":      l.startReserver != nil,
		"SetRemoteRestoredHook": l.remoteRestored != nil,
		"SetLaunchSecretKey":    l.secretKey != nil,
		"SetRemoteTypeCheck":    l.remoteTypeCheck != nil,
		"SetBinaryLookup":       l.binaryLookup != nil,
		"SetBinaryResolver":     l.binaryResolver != nil,
	}
	return slices.DeleteFunc(slices.Sorted(maps.Keys(wired)), func(name string) bool { return wired[name] })
}
