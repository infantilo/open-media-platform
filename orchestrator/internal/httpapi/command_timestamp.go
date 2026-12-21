package httpapi

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Kapitel 109 Stufe D1: gemeinsamer Wirkzeitpunkt je Befehl. Hat ein Mischer einen Live-Standby, bekommen die zeitkritischen
// Befehle (Schnitt, Take, automatischer Übergang) vor der Weiterleitung ein `takeAt` — einen absoluten TAI-Zeitpunkt in ns,
// auf das Bildraster gerundet. Primär und Standby führen den Befehl dann im selben Ausgangsbild aus (der Mischer kennt `takeAt`
// seit Kap. 31.4), statt „zuerst Primär, Millisekunden später Standby“. Ein vom Aufrufer schon gesetztes `takeAt` bleibt.

const (
	mirrorLeadEnv      = "OMP_MIRROR_TAKE_LEAD_MS" // Vorlauf in ms; 0 = aus (Standard 250, wie in der Automation erprobt)
	mirrorFramerateEnv = "OMP_MIRROR_FRAMERATE"    // Bildrate des Rasters (Standard 25)
	defaultMirrorLead  = 250 * time.Millisecond
)

// timedMethodSuffixes sind die Methoden, die der Mischer mit `takeAt` zeitgenau ausführt (Ebenen-Präfix möglich).
var timedMethodSuffixes = []string{"crosspoint.cut", "crosspoint.take", "crosspoint.autoTrans"}

// taiNow liefert die TAI-Zeit in ns (CLOCK_TAI) — dieselbe Uhr wie `omp_mediaio::timebase::tai_now_ns`. 0 bei Fehler.
var taiNow = func() uint64 {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_TAI, &ts); err != nil {
		return 0
	}
	return uint64(ts.Sec)*1_000_000_000 + uint64(ts.Nsec)
}

func mirrorLead() time.Duration {
	v := strings.TrimSpace(os.Getenv(mirrorLeadEnv))
	if v == "" {
		return defaultMirrorLead
	}
	ms, err := strconv.ParseFloat(v, 64)
	if err != nil || ms < 0 {
		return defaultMirrorLead
	}
	return time.Duration(ms * float64(time.Millisecond))
}

func mirrorFramePeriodNs() uint64 {
	fps := 25.0
	if v, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv(mirrorFramerateEnv)), 64); err == nil && v >= 1 && v <= 240 {
		fps = v
	}
	return uint64(1e9 / fps)
}

// isTimedMethod: gehört der Pfad hinter /api/v1/nodes/{id} zu einer zeitgenau ausführbaren Methode?
func isTimedMethod(path string) bool {
	name, ok := strings.CutPrefix(path, "/methods/")
	if !ok {
		return false
	}
	for _, s := range timedMethodSuffixes {
		if name == s || strings.HasSuffix(name, "."+s) {
			return true
		}
	}
	return false
}

// stampTakeAt setzt `takeAt` in den JSON-Body, wenn es fehlt. Der Wert ist das nächste Bildraster nach now+lead plus 0,5 ms (wie
// die Automation). Liefert den neuen Body; ok=false, wenn nichts zu tun ist (aus, kein Objekt, schon gesetzt, keine Uhr).
func stampTakeAt(raw []byte, now uint64, lead time.Duration, period uint64) ([]byte, bool) {
	if lead <= 0 || now == 0 || period == 0 {
		return nil, false
	}
	args := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil || args == nil {
			return nil, false
		}
	}
	if v, ok := args["takeAt"]; ok {
		if f, isNum := v.(float64); !isNum || f > 0 {
			return nil, false // Aufrufer hat einen Zeitpunkt vorgegeben
		}
	}
	at := now + uint64(lead)
	at = (at+period-1)/period*period + 500_000
	args["takeAt"] = at
	out, err := json.Marshal(args)
	if err != nil {
		return nil, false
	}
	return out, true
}
