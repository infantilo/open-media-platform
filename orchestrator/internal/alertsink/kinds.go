package alertsink

import (
	"regexp"
	"sort"
	"sync"
)

// Alarmarten sind dynamisch: jede Quelle (Kern, Module) meldet ihre Arten mit RegisterKind an; Regeln, Oberfläche und
// Prüfungen lesen immer die aktuelle Liste. Eine Regel darf auch eine Art nennen, die gerade nicht angemeldet ist
// (Modul aus) — sie bleibt erhalten und greift wieder, sobald die Art zurückkehrt.

// Schweregrade eines Alarms (wie im Reiter „Alarme“: kritisch/Warnung; zusätzlich Info für Entwarnungen).
const (
	SevCritical = "critical"
	SevWarning  = "warning"
	SevInfo     = "info"
)

// KindInfo beschreibt eine Alarmart.
type KindInfo struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"` // Standard-Schweregrad
	Group    string `json:"group"`    // Quelle, z. B. nodes, hosts, process, review, user
	Label    string `json:"label"`    // Anzeigetext (Deutsch); die Oberfläche übersetzt bekannte Arten selbst
	LabelEN  string `json:"labelEn,omitempty"`
	// OptIn: nur Regeln, die die Art ausdrücklich nennen, lösen sie aus (nie „alle“, nie die Standard-Empfänger, nie der Webhook).
	// Für Arten, die sonst überfluten würden (Benutzeraktionen).
	OptIn bool `json:"optIn,omitempty"`
}

var (
	kindMu    sync.RWMutex
	kindList  []KindInfo
	kindNamed = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,63}$`)
)

// RegisterKind meldet eine Alarmart an (erneutes Anmelden ersetzt sie).
func RegisterKind(k KindInfo) {
	if !validSeverity(k.Severity) {
		k.Severity = SevWarning
	}
	kindMu.Lock()
	defer kindMu.Unlock()
	for i := range kindList {
		if kindList[i].Kind == k.Kind {
			kindList[i] = k
			return
		}
	}
	kindList = append(kindList, k)
}

// UnregisterKind nimmt eine Art zurück (z. B. Modul abgeschaltet).
func UnregisterKind(kind string) {
	kindMu.Lock()
	defer kindMu.Unlock()
	for i := range kindList {
		if kindList[i].Kind == kind {
			kindList = append(kindList[:i], kindList[i+1:]...)
			return
		}
	}
}

// ListKinds liefert die angemeldeten Arten (stabil: nach Gruppe, dann Anmeldereihenfolge).
func ListKinds() []KindInfo {
	kindMu.RLock()
	out := append([]KindInfo(nil), kindList...)
	kindMu.RUnlock()
	sort.SliceStable(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out
}

func lookupKind(kind string) (KindInfo, bool) {
	kindMu.RLock()
	defer kindMu.RUnlock()
	for _, k := range kindList {
		if k.Kind == kind {
			return k, true
		}
	}
	return KindInfo{}, false
}

func isOptIn(kind string) bool { k, ok := lookupKind(kind); return ok && k.OptIn }

// DefaultSeverity liefert den Standard-Schweregrad einer Alarmart (unbekannt: Warnung).
func DefaultSeverity(kind string) string {
	if k, ok := lookupKind(kind); ok {
		return k.Severity
	}
	if kind == "test" {
		return SevInfo
	}
	return SevWarning
}

func validSeverity(s string) bool { return s == SevCritical || s == SevWarning || s == SevInfo }

// validKindName prüft nur die Schreibweise, nicht die Anmeldung (siehe oben).
func validKindName(k string) bool { return kindNamed.MatchString(k) }

func init() {
	for _, k := range []KindInfo{
		{Kind: "node-alert", Severity: SevCritical, Group: "nodes", Label: "Node-Alarm (z. B. Pipeline gerissen)"},
		{Kind: "media-lost", Severity: SevCritical, Group: "nodes", Label: "Sendeweg liefert keine Medien"},
		{Kind: "mcr-recording", Severity: SevCritical, Group: "nodes", Label: "Sendeaufzeichnung während der Sendung beendet"},
		{Kind: "failover-connection", Severity: SevCritical, Group: "nodes", Label: "Verbindung nach Übernahme fehlt"},
		{Kind: "schedule-failed", Severity: SevCritical, Group: "nodes", Label: "Zeitplan gescheitert oder verpasst"},
		{Kind: "node-silent", Severity: SevCritical, Group: "nodes", Label: "Node ohne Lebenszeichen"},
		{Kind: "shm-full", Severity: SevCritical, Group: "nodes", Label: "Gemeinsamer Speicher fast voll", OptIn: true},
		{Kind: "flow-stalled", Severity: SevWarning, Group: "nodes", Label: "Quelle liefert kein Signal", OptIn: true},
		{Kind: "flow-recovered", Severity: SevInfo, Group: "nodes", Label: "Signal läuft wieder", OptIn: true},
		{Kind: "node-worker-stuck", Severity: SevWarning, Group: "nodes", Label: "Ablauf im Node hängt", OptIn: true},
		{Kind: "node-worker-recovered", Severity: SevInfo, Group: "nodes", Label: "Ablauf im Node läuft wieder", OptIn: true},
		{Kind: "node-recovered", Severity: SevInfo, Group: "nodes", Label: "Node meldet sich wieder"},
		{Kind: "media-recovered", Severity: SevInfo, Group: "nodes", Label: "Sendeweg liefert wieder Medien"},
		{Kind: "host-offline", Severity: SevCritical, Group: "hosts", Label: "Host offline"},
		{Kind: "host-online", Severity: SevInfo, Group: "hosts", Label: "Host wieder online"},
		{Kind: "load-high", Severity: SevWarning, Group: "hosts", Label: "Last zu hoch"},
		{Kind: "load-recovered", Severity: SevInfo, Group: "hosts", Label: "Last wieder normal"},
		{Kind: "mxl-domain-limit", Severity: SevWarning, Group: "hosts", Label: "MXL-Domain eines Workflows über der Größengrenze", LabelEN: "Workflow MXL domain above its size limit"},
		{Kind: "sync-delay-overrun", Severity: SevWarning, Group: "hosts", Label: "Eingang zu spät für die gemeinsame Latenz", LabelEN: "Input too late for the common latency"},
		{Kind: "dialog-clarity-fallback", Severity: SevWarning, Group: "nodes", Label: "Klare Sprache: Sprachspur ausgefallen", LabelEN: "Clear speech: speech track lost"},
		{Kind: "mxl-reader-late", Severity: SevWarning, Group: "hosts", Label: "MXL-Leser anhaltend zu spät", LabelEN: "MXL reader persistently late"},
		{Kind: "instance-gave-up", Severity: SevCritical, Group: "nodes", Label: "Node stürzt wiederholt ab, kein Neustart mehr", LabelEN: "Node keeps crashing, no further restart"},
		{Kind: "relocation-failed", Severity: SevCritical, Group: "hosts", Label: "Umzug einer Rolle nicht möglich", LabelEN: "Role could not be moved"},
		{Kind: "standby-failed", Severity: SevWarning, Group: "hosts", Label: "Reserve (Standby) nicht wiederhergestellt", LabelEN: "Standby could not be re-established"},
		{Kind: "job-waiting", Severity: SevWarning, Group: "hosts", Label: "ffmpeg-Job wartet zu lange auf einen Host", LabelEN: "ffmpeg job waits too long for a host"},
		{Kind: "process-failed", Severity: SevCritical, Group: "process", Label: "Prozess fehlgeschlagen"},
		{Kind: "qc-failed", Severity: SevWarning, Group: "review", Label: "Datei hat die QC nicht bestanden"},
		{Kind: "qc-error", Severity: SevWarning, Group: "review", Label: "QC konnte nicht ausgeführt werden"},
		{Kind: "file-rejected", Severity: SevWarning, Group: "review", Label: "Datei im Eingang abgelehnt"},
		{Kind: "file-missing", Severity: SevWarning, Group: "files", Label: "Datei eines Assets fehlt"},
		{Kind: "file-recovered", Severity: SevInfo, Group: "files", Label: "Fehlende Datei ist wieder da"},
		{Kind: "file-trash-emergency", Severity: SevWarning, Group: "files", Label: "Speicher knapp (Papierkorb vorzeitig geleert)"},
		{Kind: "file-mount-hung", Severity: SevCritical, Group: "files", Label: "Mount hängt (Ort antwortet nicht)"},
		{Kind: "file-root-unreachable", Severity: SevWarning, Group: "files", Label: "Ort nicht erreichbar (Host offline oder Pfad fehlt)"},
		{Kind: "file-mount-recovered", Severity: SevInfo, Group: "files", Label: "Ort antwortet wieder"},
		{Kind: "file-force-delete", Severity: SevWarning, Group: "files", Label: "Gesperrte Datei erzwungen gelöscht"},
		{Kind: "marker", Severity: SevWarning, Group: "support", Label: "Marker „Problem jetzt“ gesetzt", OptIn: true},
		{Kind: "freeze", Severity: SevInfo, Group: "support", Label: "Momentaufnahme (Freeze) erstellt", OptIn: true},
		{Kind: "signal-black", Severity: SevCritical, Group: "signal", Label: "Signal: Schwarzbild", LabelEN: "Signal: black picture"},
		{Kind: "signal-freeze", Severity: SevWarning, Group: "signal", Label: "Signal: Standbild", LabelEN: "Signal: frozen picture"},
		{Kind: "signal-silence", Severity: SevCritical, Group: "signal", Label: "Signal: Stille", LabelEN: "Signal: silence"},
		{Kind: "signal-clipping", Severity: SevWarning, Group: "signal", Label: "Signal: Übersteuerung", LabelEN: "Signal: clipping"},
		{Kind: "signal-loudness", Severity: SevWarning, Group: "signal", Label: "Signal: Lautheit zu hoch", LabelEN: "Signal: loudness too high"},
		{Kind: "signal-phase", Severity: SevWarning, Group: "signal", Label: "Signal: Phasenfehler", LabelEN: "Signal: phase error"},
		{Kind: "signal-monoDropout", Severity: SevWarning, Group: "signal", Label: "Signal: Mono-Ausfall", LabelEN: "Signal: mono dropout"},
		{Kind: "signal-dataLoss", Severity: SevWarning, Group: "signal", Label: "Signal: Datenspur fehlt (ANC, Zeitcode, Untertitel)", LabelEN: "Signal: data track missing (ANC, timecode, subtitles)"},
		{Kind: "signal-signalLoss", Severity: SevCritical, Group: "signal", Label: "Signal: Signalverlust", LabelEN: "Signal: signal loss"},
		{Kind: "signal-formatMismatch", Severity: SevWarning, Group: "signal", Label: "Signal: Format weicht ab", LabelEN: "Signal: format mismatch"},
		{Kind: "net-redundancy-lost", Severity: SevWarning, Group: "net", Label: "Netz: Redundanz verloren (ST 2022-7)", LabelEN: "Network: redundancy lost (ST 2022-7)"},
		{Kind: "net-diffdelay-high", Severity: SevWarning, Group: "net", Label: "Netz: Laufzeitunterschied der Wege zu groß", LabelEN: "Network: path delay difference too large"},
		{Kind: "ptp-unlocked", Severity: SevCritical, Group: "net", Label: "Takt: PTP nicht synchron", LabelEN: "Timing: PTP not locked"},
		{Kind: "ptp-service-unlocked", Severity: SevCritical, Group: "net", Label: "Takt: PTP-Dienst des Hosts nicht synchron", LabelEN: "Timing: host PTP service not locked"},
		{Kind: "ptp-gm-changed", Severity: SevWarning, Group: "net", Label: "Takt: PTP-Grandmaster gewechselt", LabelEN: "Timing: PTP grandmaster changed"},
		{Kind: "ptp-gm-disagree", Severity: SevWarning, Group: "net", Label: "Takt: verschiedene PTP-Grandmaster", LabelEN: "Timing: different PTP grandmasters"},
		{Kind: "alerts-lost", Severity: SevCritical, Group: "system", Label: "Alarme verloren (Überlast)", LabelEN: "Alerts lost (overload)"},
		{Kind: "cluster-member-lost", Severity: SevCritical, Group: "system", Label: "Cluster: Mitglied antwortet nicht", LabelEN: "Cluster: member not responding"},
		{Kind: "cluster-member-back", Severity: SevInfo, Group: "system", Label: "Cluster: Mitglied wieder da", LabelEN: "Cluster: member is back"},
		{Kind: "leader-load-failed", Severity: SevCritical, Group: "system", Label: "Cluster: neuer Leader kann nicht laden", LabelEN: "Cluster: new leader cannot load state"},
		{Kind: "user-action", Severity: SevInfo, Group: "user", Label: "Manuelle Benutzeraktion", OptIn: true},
	} {
		RegisterKind(k)
	}
}
