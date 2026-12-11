// Package telemetry misst Host-Auslastung über /proc (Linux) —
// ARCHITECTURE.md §18.4: "Wie gemessen wird, ist zum
// Umsetzungszeitpunkt zu verifizieren, nicht zu raten". CPU/RAM seit
// D6 Teil 1, Netzwerk-Durchsatz/-Kapazität seit 2026-09-02 (Nutzerauftrag
// "netzwerkbandbreite ... auch relevant"; s. NetSample-Doku), GPU seit
// 2026-09-17 (Nutzerauftrag "GPU-Telemetrie im Placement jetzt
// umsetzen"; s. GpuSample-Doku) — herstellerspezifisch (NVIDIA/
// `nvidia-smi`), kein generisches /proc-Äquivalent existiert.
package telemetry

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/host-agent/internal/jobs"
)

// sensorReader hält den Zustand für die Leistungsberechnung zwischen zwei Messungen.
var sensorReader = NewSensorReader("")

// TakeSensors liefert Temperatur/Leistung des Hosts (nil = nicht verfügbar).
func TakeSensors() *SensorSample { return sensorReader.Read() }

// Sample ist eine Momentaufnahme der Host-Auslastung.
type Sample struct {
	CPUPercent    float64 `json:"cpuPercent"`
	MemUsedBytes  uint64  `json:"memUsedBytes"`
	MemTotalBytes uint64  `json:"memTotalBytes"`
	// Instances ist die additive Pro-Instanz-Ergänzung (Kapitel 14 Teil
	// 2, docs/END-GOAL-FEATURES.md §14.3b) — rein additiv befüllt von
	// main.go, unbekannt bleibt hosts.Tracker.Touch (Orchestrator-Seite)
	// bei einer älteren Agent-Version egal (json.Unmarshal ignoriert
	// fehlende Felder).
	Instances []InstanceSample `json:"instances,omitempty"`
	// RunningInstanceIDs: IDs ALLER Instanzen, die dieser Agent gerade führt (auch solche ohne Messwert in
	// Instances). Der Orchestrator gleicht damit seine Buchführung ab: fehlt eine dort als laufend geführte
	// Instanz mehrfach hintereinander (Agent- oder Host-Neustart, verlorenes Exit-Ereignis), startet er sie neu.
	// Bewusst ohne omitempty: eine leere Liste ("nichts läuft") muss von "Feld fehlt" (älterer Agent, null)
	// unterscheidbar sein.
	RunningInstanceIDs []string `json:"runningInstanceIds"`
	// Net ist nil, wenn OMP_HOST_AGENT_NET_IFACE nicht gesetzt ist (s.
	// main.go) — kein konfiguriertes Interface bedeutet "nicht
	// gemessen", nicht "0 Bandbreite" (gleiche Ehrlichkeitslinie wie
	// ProfileResponse.known=false in orchestrator/internal/profiles).
	Net *NetSample `json:"net,omitempty"`
	// Gpu ist nil, wenn OMP_HOST_AGENT_GPU_INDEX nicht gesetzt ist ODER
	// `nvidia-smi` sie nicht liefern konnte (s. TakeGPU) — kein
	// konfigurierter/erreichbarer Index bedeutet "nicht gemessen", nicht
	// "0% Auslastung" (gleiche Ehrlichkeitslinie wie Net oben).
	Gpu *GpuSample `json:"gpu,omitempty"`
	// Jobs: Fähigkeiten und Auslastung der Job-Ausführung (tools.json); nil = auf diesem Host nicht freigegeben.
	Jobs *jobs.Info `json:"jobs,omitempty"`
	// Clock: Zustand der Systemuhr (Synchronisation, TAI-Versatz); nil, wenn der Kernel ihn nicht liefert.
	Clock *ClockSample `json:"clock,omitempty"`
	// PTPService: PTP-Dienst des Betriebssystems (ptpservice.go); nil = Abfrage nicht eingeschaltet.
	PTPService *PTPServiceSample `json:"ptpService,omitempty"`
	// Sensors: Temperatur und Leistungsaufnahme (sensors.go); nil = der Host liefert beides nicht.
	Sensors *SensorSample `json:"sensors,omitempty"`
	// Nics: physische Netzwerkkarten (nic.go) mit Treiber, Link, PTP-Hardware-Uhr, RDMA, Bypass-Wegen.
	Nics []NicInfo `json:"nics,omitempty"`
	// Bridges: Gateway-Ketten, die dieser Host für Umzüge über Hostgrenzen bauen kann (Kap. 108); nil = ältere Version.
	Bridges *BridgeCaps `json:"bridges,omitempty"`
	// Goodbye markiert die letzte Nachricht eines Host-Agents, der per
	// SIGTERM/SIGINT ABSICHTLICH beendet wird (Nutzerauftrag 2026-09-21:
	// ein Host, der ohne manuelles Beenden offline geht, ist ein
	// kritischer Alarm — ein absichtlich beendeter nicht). Absturz,
	// SIGKILL und Netzausfall senden es nicht; die übrigen Felder sind
	// in dieser Nachricht bedeutungslos (Nullwerte).
	Goodbye bool `json:"goodbye,omitempty"`
	// FenceAfterSeconds: Frist der Selbst-Abgrenzung (OMP_HOST_AGENT_FENCE_AFTER), 0 = aus.
	FenceAfterSeconds int `json:"fenceAfterSeconds,omitempty"`
}

// NetSample ist die zuletzt gemessene Durchsatz-/Kapazitäts-
// Momentaufnahme GENAU EINES, per OMP_HOST_AGENT_NET_IFACE explizit
// benannten Netzwerk-Interfaces (ARCHITECTURE.md §6.1: NIC-Auslastung ist
// wie CPU/RAM eine kontinuierliche, teilbare Ressource, keine
// diskret-exklusive wie ein I/O-Karten-Port — s. Erweiterung 2026-07-10
// dort). Seit 2026-10-07 standardmäßig das Default-Route-Interface
// (ResolveNetIface); auf Hosts mit dedizierter 2110-NIC per
// OMP_HOST_AGENT_NET_IFACE explizit überschreiben.
type NetSample struct {
	Iface         string  `json:"iface"`
	RxBytesPerSec float64 `json:"rxBytesPerSec"`
	TxBytesPerSec float64 `json:"txBytesPerSec"`
	// LinkMbps ist die vom Treiber gemeldete Verbindungsgeschwindigkeit
	// (/sys/class/net/<iface>/speed, Mbit/s) — 0 (Feld dadurch
	// weggelassen, omitempty), wenn der Treiber sie nicht meldet (z. B.
	// virtuelle/Bridge-Interfaces); dann bleibt nur der Rohdurchsatz oben
	// aussagekräftig, kein Auslastungs-%.
	LinkMbps float64 `json:"linkMbps,omitempty"`
}

// GpuSample ist die zuletzt gemessene Auslastungs-/Speicher-
// Momentaufnahme des GPU-Pools des Hosts (ARCHITECTURE.md §6.1: GPU-
// Auslastung ist wie CPU/RAM/NIC eine kontinuierliche, teilbare Ressource,
// keine diskret-exklusive wie ein I/O-Karten-Port).
//
// Seit 2026-10-01 automatisch: ohne OMP_HOST_AGENT_GPU_INDEX zählen ALLE
// vom Treiber gemeldeten GPUs als ein Pool (Count Stück, Kapazität =
// Count × 100 % Auslastung, Speicher summiert, Auslastung gemittelt) —
// ein gesetzter Index schränkt auf genau diese eine GPU ein (z. B. wenn
// eine GPU nur der Bildschirmausgabe dient). Herstellerspezifisch
// (`nvidia-smi`, s. queryNvidiaSmi) — ARCHITECTURE.md §18.4 nannte GPU-
// Telemetrie von Anfang an als herstellerspezifisch; kein generisches
// /proc-Äquivalent. Andere Hersteller (AMD ROCm, Intel) sind
// dokumentierte Folgearbeit.
type GpuSample struct {
	// Index: die gemessene GPU, -1 = alle (Pool).
	Index int `json:"index"`
	// Count: Anzahl der im Pool gemessenen GPUs.
	Count int `json:"count,omitempty"`
	// UtilizationPercent kommt direkt von nvidia-smi (`utilization.gpu`,
	// bei mehreren GPUs gemittelt) — anders als NetSample braucht das
	// keine Zwei-Zeitpunkt-Differenzmessung.
	UtilizationPercent float64 `json:"utilizationPercent"`
	MemUsedBytes       uint64  `json:"memUsedBytes"`
	MemTotalBytes      uint64  `json:"memTotalBytes"`
}

// queryNvidiaSmi liest Index/Auslastung/Speicher über
// `nvidia-smi --query-gpu=index,... --format=csv,noheader,nounits` — für
// alle GPUs (index < 0) oder genau eine (`-i <index>`). ctx begrenzt eine
// hängende/fehlende Binary auf einen Timeout statt den Telemetrie-Tick zu
// blockieren (s. TakeGPU-Aufrufstelle in main.go).
func queryNvidiaSmi(ctx context.Context, index int) (GpuSample, error) {
	args := []string{"--query-gpu=index,utilization.gpu,memory.used,memory.total", "--format=csv,noheader,nounits"}
	if index >= 0 {
		args = append(args, "-i", strconv.Itoa(index))
	}
	out, err := exec.CommandContext(ctx, "nvidia-smi", args...).Output()
	if err != nil {
		return GpuSample{}, fmt.Errorf("telemetry: nvidia-smi: %w", err)
	}
	return parseNvidiaSmiOutput(index, string(out))
}

// parseNvidiaSmiOutput parst eine oder mehrere CSV-Zeilen im Format
// "<index>, <utilization%>, <memory.used MiB>, <memory.total MiB>"
// (nvidia-smis `--format=csv,noheader,nounits`) und fasst sie zum Pool
// zusammen — als eigene, von exec.Command getrennte Funktion, damit dieser
// Teil ohne echte GPU testbar ist (reine String-Verarbeitung).
func parseNvidiaSmiOutput(index int, out string) (GpuSample, error) {
	const bytesPerMiB = 1024 * 1024
	var s GpuSample
	var utilSum float64
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Split(strings.TrimSpace(line), ",")
		if len(fields) != 4 {
			return GpuSample{}, fmt.Errorf("telemetry: unexpected nvidia-smi output: %q", out)
		}
		nums := make([]float64, 4)
		for i, f := range fields {
			v, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
			if err != nil {
				return GpuSample{}, fmt.Errorf("telemetry: parse nvidia-smi field %d: %w", i, err)
			}
			nums[i] = v
		}
		s.Count++
		utilSum += nums[1]
		s.MemUsedBytes += uint64(nums[2] * bytesPerMiB)
		s.MemTotalBytes += uint64(nums[3] * bytesPerMiB)
	}
	if s.Count == 0 {
		return GpuSample{}, fmt.Errorf("telemetry: nvidia-smi: keine GPU in der Ausgabe: %q", out)
	}
	s.Index = index
	s.UtilizationPercent = utilSum / float64(s.Count)
	return s, nil
}

// TakeGPU misst die aktuelle Auslastung/Speichernutzung des GPU-Pools
// (index < 0: alle GPUs) bzw. der per index benannten GPU (s. GpuSample-Doku). Anders als Take() (CPU/Net) braucht
// das keine Zwei-Zeitpunkt-Differenzmessung über ein Sleep-Fenster —
// nvidia-smis utilization.gpu ist bereits eine treiberseitig gemittelte
// Momentanauslastung, ein zusätzlicher Sleep würde nur den Telemetrie-
// Tick unnötig verlängern. ok=false heißt "keine gemessene
// Momentaufnahme" (nvidia-smi fehlt/Index existiert nicht/Timeout) — der
// Aufrufer behandelt das als "GPU-Telemetrie nicht verfügbar", nicht als
// 0% Auslastung (gleiche Ehrlichkeitslinie wie NetSample).
func TakeGPU(ctx context.Context, index int) (GpuSample, bool) {
	sample, err := queryNvidiaSmi(ctx, index)
	if err != nil {
		return GpuSample{}, false
	}
	return sample, true
}

// InstanceSample ist die Pro-Instanz-Telemetrie einer vom Host-Agent
// verwalteten Instanz (Kapitel 14 Teil 2) — Spiegelbild von
// orchestrator/internal/hosts.InstanceMetrics (eigenständige Go-Module,
// gleiche bewusste kleine Duplikation wie beim übrigen Wire-Format
// dieses Projekts, s. host-agent/internal/commands-Paketkommentar).
type InstanceSample struct {
	InstanceID string  `json:"instanceId"`
	CPUPercent float64 `json:"cpuPercent"`
	RSSBytes   uint64  `json:"rssBytes"`
	// GpuPercent: Auslastung der konfigurierten GPU durch diese Instanz
	// (inkl. Kindprozesse, Prozent einer GPU). nil = nicht gemessen (keine
	// GPU konfiguriert / nvidia-smi nicht verfügbar), nie "0 %".
	GpuPercent *float64 `json:"gpuPercent,omitempty"`
	// GpuMemBytes: VRAM, den diese Instanz (inkl. Kindprozesse) belegt; nil
	// = nicht gemessen (Treiber ohne fb-Spalte in `pmon`).
	GpuMemBytes *uint64 `json:"gpuMemBytes,omitempty"`
	// Outdated: Binary seit dem Prozessstart ersetzt (System-Update).
	Outdated bool `json:"outdated,omitempty"`
}

// cpuTimes ist die für die Auslastungsberechnung nötige Teilmenge der
// Felder aus /proc/stats erster Zeile ("cpu  user nice system idle
// iowait irq softirq steal guest guest_nice").
type cpuTimes struct {
	idle  uint64
	total uint64
}

func readCPUTimes() (cpuTimes, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return cpuTimes{}, fmt.Errorf("telemetry: open /proc/stat: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	if !scanner.Scan() {
		return cpuTimes{}, fmt.Errorf("telemetry: /proc/stat empty")
	}
	fields := strings.Fields(scanner.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuTimes{}, fmt.Errorf("telemetry: unexpected /proc/stat format: %q", scanner.Text())
	}

	var values []uint64
	for _, f := range fields[1:] {
		v, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return cpuTimes{}, fmt.Errorf("telemetry: parse /proc/stat field %q: %w", f, err)
		}
		values = append(values, v)
	}

	var total uint64
	for _, v := range values {
		total += v
	}
	// idle (Index 3) + iowait (Index 4) zählen beide als "nicht
	// arbeitend" — Standardpraxis für CPU%-Berechnung aus /proc/stat.
	idle := values[3]
	if len(values) > 4 {
		idle += values[4]
	}
	return cpuTimes{idle: idle, total: total}, nil
}

// netBytes ist rx/tx aus /proc/net/dev für ein einzelnes Interface.
type netBytes struct {
	rx uint64
	tx uint64
}

// readNetDevBytes liest rx_bytes/tx_bytes für iface aus /proc/net/dev.
// Format je Zeile (Documentation/filesystems/proc.rst): "<iface>: <rx
// bytes> <rx packets> ... (6 weitere rx-Felder) <tx bytes> ..." — nach
// dem Doppelpunkt ist Feld 0 rx_bytes, Feld 8 tx_bytes.
func readNetDevBytes(iface string) (netBytes, error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return netBytes{}, fmt.Errorf("telemetry: open /proc/net/dev: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue // Kopfzeilen (die ersten zwei) haben keinen Doppelpunkt.
		}
		name := strings.TrimSpace(line[:colon])
		if name != iface {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 9 {
			return netBytes{}, fmt.Errorf("telemetry: unexpected /proc/net/dev format for %q: %q", iface, line)
		}
		rx, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return netBytes{}, fmt.Errorf("telemetry: parse rx_bytes for %q: %w", iface, err)
		}
		tx, err := strconv.ParseUint(fields[8], 10, 64)
		if err != nil {
			return netBytes{}, fmt.Errorf("telemetry: parse tx_bytes for %q: %w", iface, err)
		}
		return netBytes{rx: rx, tx: tx}, nil
	}
	return netBytes{}, fmt.Errorf("telemetry: interface %q not found in /proc/net/dev", iface)
}

// readNetLinkMbps liest die vom Treiber gemeldete Verbindungs-
// geschwindigkeit aus /sys/class/net/<iface>/speed. 0 heißt "unbekannt"
// (virtuelles Interface, Link down, oder Treiber unterstützt es nicht) —
// bewusst kein Fehler, s. NetSample.LinkMbps-Doku.
func readNetLinkMbps(iface string) float64 {
	data, err := os.ReadFile(fmt.Sprintf("/sys/class/net/%s/speed", iface))
	if err != nil {
		return 0
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil || v <= 0 {
		return 0
	}
	return float64(v)
}

// memoryUsage liest /proc/meminfo. "used" ist MemTotal-MemAvailable
// (Standardpraxis — genauer als MemTotal-MemFree, weil MemAvailable
// Caches/Buffers berücksichtigt, die tatsächlich verfügbar sind).
func memoryUsage() (usedBytes, totalBytes uint64, err error) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, fmt.Errorf("telemetry: open /proc/meminfo: %w", err)
	}
	defer f.Close()

	var totalKB, availableKB uint64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "MemTotal:"):
			totalKB = parseMeminfoLine(line)
		case strings.HasPrefix(line, "MemAvailable:"):
			availableKB = parseMeminfoLine(line)
		}
	}
	if totalKB == 0 {
		return 0, 0, fmt.Errorf("telemetry: MemTotal not found in /proc/meminfo")
	}
	usedKB := totalKB - availableKB
	return usedKB * 1024, totalKB * 1024, nil
}

func parseMeminfoLine(line string) uint64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	v, _ := strconv.ParseUint(fields[1], 10, 64)
	return v
}

// Take nimmt eine Momentaufnahme — blockiert für interval, um die
// CPU-Auslastung UND (falls netIface gesetzt ist) den Netzwerk-Durchsatz
// über dasselbe Zeitfenster zu messen (ein zweiter, eigener Sleep für Net
// wäre unnötig verdoppelte Wartezeit). netIface == "" überspringt die
// Netz-Messung komplett (Sample.Net bleibt nil) — s. NetSample-Doku,
// warum das Interface explizit benannt statt erraten wird.
func Take(interval time.Duration, netIface string) (Sample, error) {
	firstCPU, err := readCPUTimes()
	if err != nil {
		return Sample{}, err
	}

	var firstNet netBytes
	haveNet := netIface != ""
	if haveNet {
		firstNet, err = readNetDevBytes(netIface)
		if err != nil {
			// Interface (noch) nicht vorhanden/falsch benannt — kein
			// Fehlschlag der gesamten Momentaufnahme, gleiche Nachsicht
			// wie ein bereits beendeter Prozess in ProcessSampler.Sample.
			// main.go loggt den ersten Fehlschlag beim Start bereits.
			haveNet = false
		}
	}

	time.Sleep(interval)

	secondCPU, err := readCPUTimes()
	if err != nil {
		return Sample{}, err
	}
	var cpu float64
	if totalDelta := secondCPU.total - firstCPU.total; totalDelta > 0 {
		idleDelta := secondCPU.idle - firstCPU.idle
		cpu = (1 - float64(idleDelta)/float64(totalDelta)) * 100
	}

	used, total, err := memoryUsage()
	if err != nil {
		return Sample{}, err
	}
	sample := Sample{CPUPercent: cpu, MemUsedBytes: used, MemTotalBytes: total}

	if haveNet {
		if secondNet, err := readNetDevBytes(netIface); err == nil {
			elapsed := interval.Seconds()
			sample.Net = &NetSample{
				Iface:         netIface,
				RxBytesPerSec: float64(secondNet.rx-firstNet.rx) / elapsed,
				TxBytesPerSec: float64(secondNet.tx-firstNet.tx) / elapsed,
				LinkMbps:      readNetLinkMbps(netIface),
			}
		}
	}

	return sample, nil
}

// clockTicksPerSecond ist USER_HZ, der Skalierungsfaktor von
// utime/stime in /proc/<pid>/stat (Kernel-ABI, "man proc"). Kein
// Rate-Raten (UMSETZUNG.md §0 Punkt 9 gilt sinngemäß auch außerhalb von
// GStreamer): per `getconf CLK_TCK` auf der Entwicklungsmaschine
// verifiziert (=100, der praktisch universelle Linux-Default seit
// Jahrzehnten — ein System mit abweichendem Wert bräuchte eine eigene
// Kernel-Konfiguration, die dieses Projekt laut UMSETZUNG.md §0 Punkt 7
// ohnehin nicht als Zielplattform hat).
const clockTicksPerSecond = 100

// processTimes liest utime+stime (Klock-Ticks) aus /proc/<pid>/stat.
// comm (Feld 2) kann Leerzeichen/Klammern enthalten — deshalb hinter
// der letzten ")" weiterparsen statt naiv nach Leerzeichen zu splitten
// (gleiche Technik wie bei jedem robusten /proc/stat-Parser). Nach der
// schließenden Klammer beginnt state (Feld 3) als Index 0; utime (Feld
// 14 gesamt) liegt damit bei Index 11, stime (Feld 15) bei Index 12.
func processTimes(pid int) (ticks uint64, err error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, err
	}
	text := string(data)
	closeParen := strings.LastIndexByte(text, ')')
	if closeParen < 0 {
		return 0, fmt.Errorf("telemetry: unexpected /proc/%d/stat format", pid)
	}
	fields := strings.Fields(text[closeParen+1:])
	if len(fields) < 13 {
		return 0, fmt.Errorf("telemetry: too few fields in /proc/%d/stat", pid)
	}
	utime, err := strconv.ParseUint(fields[11], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("telemetry: parse utime for pid %d: %w", pid, err)
	}
	stime, err := strconv.ParseUint(fields[12], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("telemetry: parse stime for pid %d: %w", pid, err)
	}
	return utime + stime, nil
}

// processRSSBytes liest VmRSS aus /proc/<pid>/status (gleiche Quelle
// wie ein `ps`/`top` RSS-Wert).
func processRSSBytes(pid int) (uint64, error) {
	f, err := os.Open(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, fmt.Errorf("telemetry: unexpected VmRSS line %q for pid %d", line, pid)
		}
		kb, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("telemetry: parse VmRSS for pid %d: %w", pid, err)
		}
		return kb * 1024, nil
	}
	// Keine VmRSS-Zeile (z. B. Prozess bereits beendet, kein Anonymous-
	// Memory mehr zugeordnet) — 0 statt Fehler, gleiche Nachsicht wie ein
	// fehlendes Feld anderswo in diesem Paket.
	return 0, nil
}

type processState struct {
	ticks uint64
	at    time.Time
}

// ProcessSampler misst CPU%/RSS pro verwalteter PID über zwei
// aufeinanderfolgende Aufrufe von Sample() (Kapitel 14 Teil 2,
// docs/END-GOAL-FEATURES.md §14.3b) — anders als die blockierende
// cpuPercent()-Messung für den Host-Gesamtwert nutzt dies den ohnehin
// vorhandenen Telemetrie-Tick-Abstand als Delta-Fenster, kein eigenes
// time.Sleep (bei potenziell vielen verwalteten Instanzen wäre ein
// blockierendes Sample pro PID unnötig teuer). Die erste Messung einer
// PID liefert deshalb noch kein CPU%-Delta (ok=false) — der Aufrufer
// verwirft diesen ersten Sample statt eine falsche 0%-Momentaufnahme zu
// veröffentlichen.
type ProcessSampler struct {
	mu   sync.Mutex
	prev map[int]processState
}

// NewProcessSampler erstellt einen leeren ProcessSampler.
func NewProcessSampler() *ProcessSampler {
	return &ProcessSampler{prev: map[int]processState{}}
}

// Sample misst den aktuellen Zustand von pid. ok=false bedeutet: kein
// verwertbarer Wert (erster Sample dieser PID, Prozess nicht mehr
// vorhanden, oder eine Uhrzeit-/Ticks-Anomalie) — der Aufrufer soll in
// dem Fall nichts veröffentlichen, nicht 0 als echten Wert interpretieren.
func (s *ProcessSampler) Sample(pid int) (cpuPercent float64, rssBytes uint64, ok bool) {
	ticks, err := processTimes(pid)
	if err != nil {
		return 0, 0, false
	}
	rss, err := processRSSBytes(pid)
	if err != nil {
		return 0, 0, false
	}
	now := time.Now()

	s.mu.Lock()
	prev, hadPrev := s.prev[pid]
	s.prev[pid] = processState{ticks: ticks, at: now}
	s.mu.Unlock()

	if !hadPrev {
		return 0, rss, false
	}

	elapsed := now.Sub(prev.at).Seconds()
	if elapsed <= 0 || ticks < prev.ticks {
		return 0, rss, false
	}
	deltaSeconds := float64(ticks-prev.ticks) / clockTicksPerSecond
	return (deltaSeconds / elapsed) * 100, rss, true
}

// Prune entfernt den gemerkten Zustand jeder PID, die nicht in keep
// steht — verhindert unbegrenztes Wachstum von ProcessSampler.prev über
// die Laufzeit des Agents hinweg, wenn Instanzen kommen und gehen
// (jeder Neustart einer Instanz bekommt ohnehin eine neue PID, ein
// altes Delta wäre falsch).
func (s *ProcessSampler) Prune(keep map[int]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for pid := range s.prev {
		if !keep[pid] {
			delete(s.prev, pid)
		}
	}
}

// ResolveNetIface wertet OMP_HOST_AGENT_NET_IFACE aus (seit 2026-10-07
// automatisch, Nutzerauftrag "Netzwerkbandbreite im Scheduler"): leer oder
// "auto" = Interface der Default-Route, "off" = Netz-Telemetrie aus, alles
// andere = dieses Interface explizit (überschreibt die Erkennung, z. B.
// für eine dedizierte 2110-NIC). Leerer Rückgabewert = nicht gemessen.
func ResolveNetIface(spec string) string {
	switch s := strings.TrimSpace(spec); strings.ToLower(s) {
	case "", "auto":
		f, err := os.Open("/proc/net/route")
		if err != nil {
			return ""
		}
		defer f.Close()
		return parseDefaultRouteIface(f)
	case "off":
		return ""
	default:
		return s
	}
}

// parseDefaultRouteIface liefert das Interface mit der Default-Route
// (Destination 00000000, Mask 00000000) und der kleinsten Metric aus dem
// Format von /proc/net/route.
func parseDefaultRouteIface(r io.Reader) string {
	best, bestMetric := "", int64(-1)
	sc := bufio.NewScanner(r)
	sc.Scan() // Kopfzeile
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		m, err := strconv.ParseInt(f[6], 10, 64)
		if err != nil {
			continue
		}
		if bestMetric < 0 || m < bestMetric {
			best, bestMetric = f[0], m
		}
	}
	return best
}
