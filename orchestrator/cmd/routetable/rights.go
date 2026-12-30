package main

import "github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"

var stable = func() map[string]bool {
	m := map[string]bool{}
	for _, o := range httpapi.StableOps() {
		m[o.Method+" "+o.Path] = true
	}
	return m
}()

// needsRights: Schreibrouten, bei denen „angemeldet“ allein nichts über das Recht sagt.
func needsRights(r Route) bool {
	return r.Auth == "auth" && r.Method != "GET" && r.Method != "HEAD"
}

const (
	anyUser    = "jeder Angemeldete; keine weitere Prüfung"
	channel    = "an den Channel gebundene Instanz oder operate (global)"
	mcrEdit    = "MCR-Recht „bearbeiten“: Verwaltung oder Leitung des Events"
	mcrTest    = "MCR-Recht „testen“: Verwaltung, Live-Recht oder Leitung/Technik des Events"
	slotRights = "Funktionsrecht laut Manifest des gewählten Dienstes"
	extRights  = "Funktionsrecht laut Manifest des Dienstes"
)

// handlerRights: aus dem Handler abgelesen (Kap. 154). Eine neue Route ohne Eintrag lässt den Test scheitern.
var handlerRights = map[string]string{
	"PUT /api/v1/clients/devices":                         "jeder Angemeldete, wirkt nur auf die eigene Verbindung",
	"POST /api/v1/event-catalog/test-filter":              anyUser + " (rechnet nur)",
	"POST /api/v1/audio-rules/simulate":                   anyUser + " (rechnet nur)",
	"POST /api/v1/cloud/estimate":                         anyUser + " (rechnet nur)",
	"POST /api/v1/ingest/plan":                            anyUser + " (rechnet nur)",
	"POST /api/v1/nodes/{id}/ui-grant":                    "jeder Angemeldete; der Schein trägt nur die eigenen Rechte",
	"POST /api/v1/me/processes/{id}/start":                "eigene Organisation und Operator-Freigabe des Prozesses",
	"PUT /api/v1/playout/channels/{id}/state":             channel,
	"POST /api/v1/playout/channels/{id}/executions":       channel,
	"POST /api/v1/playout/channels/{id}/preflight":        channel,
	"POST /api/v1/playout/channels/{id}/materialize":      channel,
	"POST /api/v1/playout/channels/{id}/as-run":           channel,
	"POST /api/v1/playout/channels/{id}/triggers":         channel + "; je Ziel erneut geprüft",
	"POST /api/v1/playout/channels/{id}/trigger-ack":      channel,
	"POST /api/v1/radio/as-run":                           "nur eine Instanz der Radio-Automation",
	"POST /api/v1/audio-rules/channel/{id}/targets":       "nur die an den Channel gebundene Automation",
	"PUT /api/v1/mcr/events/{id}":                         mcrEdit,
	"DELETE /api/v1/mcr/events/{id}":                      mcrEdit,
	"POST /api/v1/mcr/events/{id}/transition":             "nach Zielzustand: Test ↔ Geplant „testen“, sonst Leitung bzw. Live-Recht",
	"POST /api/v1/mcr/events/{id}/alarms/{alarmId}/ack":   mcrTest,
	"POST /api/v1/mcr/events/{id}/alarm-pip":              mcrTest,
	"POST /api/v1/mcr/events/{id}/duplicate":              "Funktionsrecht mcr.manage und Sichtrecht am Event",
	"POST /api/v1/mcr/events/{id}/template":               "Funktionsrecht mcr.manage und Sichtrecht am Event",
	"POST /api/v1/mcr/events/{id}/restart":                mcrTest,
	"POST /api/v1/mcr/station/keepalive":                  "jede angemeldete Person (verlängert nur die Nutzung der belegten Station)",
	"DELETE /api/v1/mcr/station/{action}":                 "wer belegt hat, sonst MCR-Recht „testen“ am belegenden Event",
	"POST /api/v1/mcr/events/{id}/lines/{lineId}/monitor": mcrTest,
	"POST /api/v1/mcr/events/{id}/lines/{lineId}/measure": mcrTest,
	"PUT /api/v1/mcr/events/{id}/lines/{lineId}/avsync":   mcrTest,
	"POST /api/v1/slot/{type}/{rest...}":                  slotRights,
	"PUT /api/v1/slot/{type}/{rest...}":                   slotRights,
	"PATCH /api/v1/slot/{type}/{rest...}":                 slotRights,
	"DELETE /api/v1/slot/{type}/{rest...}":                slotRights,
	"POST /api/v1/ext/{svc}/_media-url":                   extRights,
	"POST /api/v1/ext/{svc}/{rest...}":                    extRights,
	"PUT /api/v1/ext/{svc}/{rest...}":                     extRights,
	"PATCH /api/v1/ext/{svc}/{rest...}":                   extRights,
	"DELETE /api/v1/ext/{svc}/{rest...}":                  extRights,
}
