package uiorigin

import "strings"

// Rule erlaubt einer isolierten Oberfläche einen Aufruf außerhalb ihres eigenen Nodes: Methode und Pfadmuster ("*" = ein Segment, "**" am Ende = beliebig viele).
// Die Regeln je Node-Typ stehen hier im Orchestrator (vertrauenswürdig) — nie aus dem Manifest oder der Antwort des Nodes. Die Rechte des Nutzers gelten zusätzlich weiter.
type Rule struct{ Method, Pattern string }

func (r Rule) match(method, path string) bool {
	if r.Method != "*" && !strings.EqualFold(r.Method, method) {
		return false
	}
	want := strings.Split(strings.Trim(r.Pattern, "/"), "/")
	got := strings.Split(strings.Trim(path, "/"), "/")
	for i, w := range want {
		if w == "**" && i == len(want)-1 {
			return len(got) >= i
		}
		if i >= len(got) {
			return false
		}
		if w != "*" && w != got[i] {
			return false
		}
	}
	return len(got) == len(want)
}

func anyRule(rules []Rule, method, path string) bool {
	for _, r := range rules {
		if r.match(method, path) {
			return true
		}
	}
	return false
}

// DefaultRules: was die Oberfläche des jeweiligen Node-Typs außerhalb ihres Nodes aufruft (aus dem Bundle-Quelltext ermittelt, im Browser geprüft).
var DefaultRules = map[string][]Rule{
	"omp-switcher": append([]Rule{
		{"GET", "/api/v1/graph"}, {"GET", "/api/v1/workflows"}, {"GET", "/api/v1/layouts/*"},
	}, previewRules...),
	"omp-video-mixer-me": append([]Rule{
		{"GET", "/api/v1/graph"}, {"GET", "/api/v1/workflows"}, {"GET", "/api/v1/snapshots"}, {"POST", "/api/v1/snapshots"},
		{"POST", "/api/v1/snapshots/*/apply"}, {"POST", "/api/v1/workflows/*/roles/*/restart"},
		// Gesundheit der Quellen (BCP-008) und Grafikvorlagen der OGraf-Nodes
		{"GET", "/api/v1/nodes"}, {"GET", "/api/v1/instances"}, {"GET", "/api/v1/nodes/*/params/templates"},
		{"GET", "/api/v1/nodes/*/params/monitor.overallStatus"}, {"GET", "/api/v1/nodes/*/params/monitor.overallStatusMessage"},
		{"GET", "/api/v1/nodes/*/params/monitor.transmissionStatus"}, {"GET", "/api/v1/nodes/*/params/monitor.connectionStatus"},
		{"GET", "/api/v1/nodes/*/params/monitor.essenceStatus"}, {"GET", "/api/v1/nodes/*/params/monitor.streamStatus"},
		{"GET", "/api/v1/nodes/*/params/monitor.linkStatus"},
	}, previewRules...),
	// Virtuelles Studio: eigene Bilder in den Dateispeicher laden und in den Papierkorb legen (Rechte files.upload/files.delete gelten)
	"omp-virtual-studio": {{"GET", "/api/v1/files/roots"}, {"POST", "/api/v1/files/upload"}, {"POST", "/api/v1/files/delete"}},
	// Raumhall: eigene Impulsantworten in den Dateispeicher laden bzw. in den Papierkorb legen (Rechte files.upload/files.delete gelten)
	"omp-audio-reverb": {{"GET", "/api/v1/files/roots"}, {"POST", "/api/v1/files/upload"}, {"POST", "/api/v1/files/delete"}},
	"omp-audio-mixer":        {{"GET", "/api/v1/audio-rules"}, {"GET", "/api/v1/nodes"}},
	"omp-audio-monitor":      sourceSelectorRules,
	"omp-subtitle-asr":       sourceSelectorRules,
	"omp-multiviewer-custom": append(append([]Rule{}, sourceSelectorRules...), previewRules...),
	"omp-multiviewer":        previewRules,
	"omp-playout-automation": {
		{"GET", "/api/v1/nodes"}, {"GET", "/api/v1/sources"}, {"GET", "/api/v1/assets"},
		{"GET", "/api/v1/playout/channels"}, {"POST", "/api/v1/playout/channels"}, {"PUT", "/api/v1/playout/channels/*"},
		{"GET", "/api/v1/audio-rules/channel/*"}, {"PUT", "/api/v1/audio-rules/channel/*"}, {"DELETE", "/api/v1/audio-rules/channel/*"},
		{"GET", "/api/v1/audio-rules/default"}, {"POST", "/api/v1/audio-rules/simulate"},
	},
	"omp-vfa": {{"GET", "/api/v1/nodes"}},
	// Studio-Logik: Ziele wählen und die Kanäle/Aux/Gruppen des gewählten Mischers für die Auswahl lesen
	"omp-studio-logic":           {{"GET", "/api/v1/nodes"}, {"GET", "/api/v1/nodes/*/params/channels"}, {"GET", "/api/v1/nodes/*/params/groups"}, {"GET", "/api/v1/nodes/*/params/auxBuses"}},
	"omp-radio-automation":       {{"GET", "/api/v1/nodes"}, {"*", "/api/v1/radio/shows"}, {"*", "/api/v1/radio/shows/**"}},
	"omp-webrtc-gateway-camera":  webrtcRules,
	"omp-webrtc-gateway-monitor": webrtcRules,
}

// webrtcRules: die Kamera-/Monitor-Oberfläche koppelt den Intercom-Dienst (Verträge über /api/v1/ext, Funktionsrechte des Nutzers gelten).
var webrtcRules = []Rule{{"GET", "/api/v1/nodes"}, {"GET", "/api/v1/instances"}, {"GET", "/api/v1/ext"}, {"*", "/api/v1/ext/**"}}

// sourceSelectorRules: das Kit-Element <omp-source-selector> baut seinen Quellkatalog aus Graph und Workflows (ui/kit/source-catalog.ts).
var sourceSelectorRules = []Rule{{"GET", "/api/v1/graph"}, {"GET", "/api/v1/workflows"}}

// previewRules: Live-Vorschaubilder anderer Nodes (Quelltasten, Wand) — nur lesend, nur der Bildparameter und sein WebSocket (ui/kit/pictures.ts).
var previewRules = []Rule{{"GET", "/api/v1/nodes/*/stream/previewUrl"}, {"GET", "/api/v1/nodes/*/stream/previewUrl/ws"}}
