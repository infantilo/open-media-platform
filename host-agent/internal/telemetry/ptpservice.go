package telemetry

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// PTPServiceSample ist der Stand des PTP-Dienstes des Betriebssystems (Kap. 115.15), abgefragt mit dem Verwaltungs-
// werkzeug `pmc` aus linuxptp über den lokalen Socket von ptp4l. Nur lesende GET-Abfragen.
type PTPServiceSample struct {
	Domain int `json:"domain"`
	// Error: "" = Antwort erhalten; "no-pmc" (Werkzeug fehlt), "no-answer" (Dienst läuft nicht, anderer Socket,
	// andere Domain oder keine Rechte — pmc unterscheidet das nicht verlässlich).
	Error string `json:"error,omitempty"`
	// Synced: ein Port folgt einem Master (SLAVE), oder dieser Rechner ist selbst Grandmaster.
	Synced     bool     `json:"synced"`
	GMID       string   `json:"gmid,omitempty"` // Form wie IS-04 `gmid`: acht Hex-Paare mit Bindestrich
	PortStates []string `json:"portStates,omitempty"`
	// OffsetNs/MeanPathDelayNs: CURRENT_DATA_SET des Dienstes.
	OffsetNs        *float64 `json:"offsetNs,omitempty"`
	MeanPathDelayNs *float64 `json:"meanPathDelayNs,omitempty"`
}

// PTPServiceConfig: Socket und Domain des abzufragenden Dienstes.
type PTPServiceConfig struct {
	Socket string
	Domain int
}

const pmcTimeout = time.Second

// TakePTPService fragt den Dienst einmal ab. Die Antwortadresse von pmc liegt im Temp-Verzeichnis, weil der Standardort
// /var/run Root-Rechte braucht.
func TakePTPService(ctx context.Context, cfg PTPServiceConfig) PTPServiceSample {
	s := PTPServiceSample{Domain: cfg.Domain}
	bin, err := exec.LookPath("pmc")
	if err != nil {
		if bin, err = exec.LookPath("/usr/sbin/pmc"); err != nil {
			s.Error = "no-pmc"
			return s
		}
	}
	ctx, cancel := context.WithTimeout(ctx, pmcTimeout)
	defer cancel()
	local := filepath.Join(os.TempDir(), "omp-pmc."+strconv.Itoa(os.Getpid()))
	defer os.Remove(local)
	out, _ := exec.CommandContext(ctx, bin, "-u", "-b", "0", "-d", strconv.Itoa(cfg.Domain), "-s", cfg.Socket, "-i", local,
		"GET PARENT_DATA_SET", "GET PORT_DATA_SET", "GET CURRENT_DATA_SET").Output()
	return parsePMC(cfg.Domain, string(out))
}

// parsePMC liest die Textausgabe von pmc (linuxptp 3.1.1, pmc.c): je Antwort eine Kopfzeile mit "RESPONSE MANAGEMENT
// <NAME>", danach eingerückte Zeilen "<Schlüssel> <Wert>".
func parsePMC(domain int, out string) PTPServiceSample {
	s := PTPServiceSample{Domain: domain}
	set, stepsRemoved := "", ""
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if i := strings.Index(line, " RESPONSE MANAGEMENT "); i >= 0 {
			set = strings.TrimSpace(line[i+len(" RESPONSE MANAGEMENT "):])
			continue
		}
		if !strings.HasPrefix(line, "\t\t") || len(f) != 2 {
			if !strings.HasPrefix(line, "\t\t") {
				set = ""
			}
			continue
		}
		key, val := f[0], f[1]
		switch {
		case set == "PARENT_DATA_SET" && key == "grandmasterIdentity":
			s.GMID = gmidText(val)
		case set == "PORT_DATA_SET" && key == "portState":
			s.PortStates = append(s.PortStates, val)
		case set == "CURRENT_DATA_SET" && key == "stepsRemoved":
			stepsRemoved = val
		case set == "CURRENT_DATA_SET" && key == "offsetFromMaster":
			s.OffsetNs = parseFloat(val)
		case set == "CURRENT_DATA_SET" && key == "meanPathDelay":
			s.MeanPathDelayNs = parseFloat(val)
		}
	}
	if s.GMID == "" && len(s.PortStates) == 0 {
		s.Error = "no-answer"
		return s
	}
	for _, p := range s.PortStates {
		if p == "SLAVE" || (stepsRemoved == "0" && (p == "MASTER" || p == "GRAND_MASTER")) {
			s.Synced = true
		}
	}
	return s
}

func parseFloat(v string) *float64 {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return nil
	}
	return &f
}

// gmidText wandelt "001122.fffe.334455" in "00-11-22-ff-fe-33-44-55"; "" bei unerwarteter Länge.
func gmidText(v string) string {
	hex := strings.ToLower(strings.ReplaceAll(v, ".", ""))
	if len(hex) != 16 || strings.Trim(hex, "0123456789abcdef") != "" {
		return ""
	}
	pairs := make([]string, 8)
	for i := range pairs {
		pairs[i] = hex[2*i : 2*i+2]
	}
	return strings.Join(pairs, "-")
}
