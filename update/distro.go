package update

import (
	"os"
	"regexp"
	"strings"
)

// Zieldistribution eines Pakets. Steht als "distro:<kennung>" in Manifest.Notes statt in einem eigenen Feld: ältere
// Server lehnen unbekannte Manifest-Felder ab, ignorieren aber den Hinweistext. Pakete ohne Angabe gelten wie bisher.

var distroMarker = regexp.MustCompile(`(?:^|\s)distro:([a-z0-9]+)`)

// hostDistro ist in Tests ersetzbar.
var hostDistro = HostDistro

// HostDistro: Kennung dieses Rechners aus /etc/os-release, z. B. "debian12", "el10"; leer, wenn unbekannt.
func HostDistro() string {
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	v := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if k, val, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			v[k] = strings.Trim(val, `"'`)
		}
	}
	major, _, _ := strings.Cut(v["VERSION_ID"], ".")
	if v["ID"] == "" || major == "" {
		return ""
	}
	return NormalizeDistro(v["ID"] + major)
}

// NormalizeDistro fasst die Enterprise-Linux-Familie zusammen (rocky10, almalinux10, rhel10 → el10).
func NormalizeDistro(d string) string {
	for _, p := range []string{"rocky", "almalinux", "rhel", "centos"} {
		if rest, ok := strings.CutPrefix(d, p); ok {
			return "el" + rest
		}
	}
	return d
}

// DistroOf liefert die im Hinweistext genannte Zieldistribution (normalisiert), sonst leer.
func DistroOf(m Manifest) string {
	if s := distroMarker.FindStringSubmatch(m.Notes); s != nil {
		return NormalizeDistro(s[1])
	}
	return ""
}
