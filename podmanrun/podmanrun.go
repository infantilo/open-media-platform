// Package podmanrun startet und beendet Node-Container mit Podman. Es wird vom Orchestrator
// (lokaler Podman-Runner) UND vom Host-Agent (Kap. 85: importierte Microservices auf Remote-Hosts)
// benutzt — gemeinsamer Code statt Duplikat, damit beide Seiten Port-Wahl, Adress-Umschreibung und
// Vertrauens-Opt-ins (MxlAccess, MediaRead, HostNetwork, ExtraPort, DataDir) identisch behandeln.
// Eigenes Go-Modul (Muster wie jobwire/nodeoptions), nur Standardbibliothek.
package podmanrun

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DefaultMxlDomain: Standard der MXL-Domain (OMP_MXL_DOMAIN), wie in deploy/dev/start-omp.sh.
const DefaultMxlDomain = "/dev/shm/omp-mxl"

// ContainerNetworkGateway ist der DNS-Alias, über den ein Container im Bridge-Netz den Host erreicht.
// Bewusst kein --network=host als Standard (Namensraum-Isolation für schwach geprüften Fremdcode).
const ContainerNetworkGateway = "host.containers.internal"

// Entry ist die für den Start nötige Teilmenge eines Katalogeintrags (runner:"podman").
type Entry struct {
	Type        string
	Image       string
	Command     []string
	Env         map[string]string
	MxlAccess   bool
	MediaRead   bool
	HostNetwork bool
	ExtraPort   bool
	DataDir     string
	// MxlMountPath: Pfad, unter dem die MXL-Domain im Container erscheint (leer = gleicher Pfad wie auf dem Host).
	// Für Fremd-Funktionen, die einen festen Pfad erwarten (mxl-stack: /Volumes/mxl).
	MxlMountPath string
	// KeepID: `--userns=keep-id` — der Container-Benutzer trägt die UID des aufrufenden Benutzers, damit er in die
	// Host-Domain schreiben darf (rootless Podman bildet sonst auf Unter-UIDs ab).
	KeepID bool
	// TemplateLibrary hängt die Grafik-Vorlagenbibliothek des Betreibers (OMP_OGRAF_TEMPLATES, absoluter Pfad) nach
	// /data/templates ein, damit News Cut, externer Renderer und Grafik-Container dieselben Vorlagen sehen.
	TemplateLibrary bool
	// GPU reicht eine Grafikkarte in den Container durch: "nvidia" (CDI, braucht das NVIDIA Container Toolkit) oder "dri"
	// (/dev/dri, Intel/AMD). Leer = keine. Bewusst nur diese beiden Werte, keine freien Gerätepfade.
	GPU string
}

// Erlaubte Werte des Katalogfelds gpu.
const (
	GPUNvidia = "nvidia"
	GPUDri    = "dri"
)

// driDir: Verzeichnis der DRM-Geräte (Variable für Tests).
var driDir = "/dev/dri"

func renderNodes() []string {
	n, _ := filepath.Glob(filepath.Join(driDir, "renderD*"))
	return n
}

// ValidGPU meldet, ob v ein erlaubter Wert für Entry.GPU ist.
func ValidGPU(v string) bool { return v == "" || v == GPUNvidia || v == GPUDri }

// Params sind die Laufzeitwerte eines Starts.
type Params struct {
	ID              string
	Label           string
	LaunchSecret    string
	ExtraEnv        map[string]string
	RegistryURL     string
	OrchestratorURL string
	NatsURL         string
	// AdvertiseHost: Adresse, unter der der Node sich per IS-04 ankündigt (OMP_HOST). Leer = 127.0.0.1.
	AdvertiseHost string
	// NodeAPIToken: wird als OMP_NODE_API_TOKEN gesetzt (leer = nicht gesetzt).
	NodeAPIToken string
	// NodePeerToken: wird als OMP_NODE_PEER_TOKEN gesetzt (leer = nicht gesetzt).
	NodePeerToken string
	// ServiceToken: wird als OMP_SERVICE_TOKEN gesetzt (leer = nicht gesetzt).
	ServiceToken string
}

// MediaMountPaths: absolute Pfade aus OMP_MEDIA_MOUNTS (durch `:` getrennt).
func MediaMountPaths() []string {
	var out []string
	for _, p := range strings.Split(os.Getenv("OMP_MEDIA_MOUNTS"), ":") {
		if p = strings.TrimSpace(p); filepath.IsAbs(p) {
			out = append(out, filepath.Clean(p))
		}
	}
	return out
}

// MxlDomainPath: lokale MXL-Domain (OMP_MXL_DOMAIN oder Standard).
func MxlDomainPath() string {
	if d := os.Getenv("OMP_MXL_DOMAIN"); d != "" {
		return d
	}
	return DefaultMxlDomain
}

// DomainNameKey ist der extraEnv-Schlüssel, mit dem der Orchestrator den NAMEN einer getrennten MXL-Domain an eine
// Instanz weitergibt (Kap. 103). Der Pfad wird erst dort abgeleitet, wo die Instanz läuft (Orchestrator-Rechner,
// Host-Agent, Container): `<lokale Standarddomain>-<Name>` — ein Host mit anderem Standardpfad bekommt so seinen
// eigenen, und über das Netz läuft nie ein Pfad.
const DomainNameKey = "OMP_MXL_DOMAIN_NAME"

// TargetDomainNameKey: Zieldomain einer Domain-Brücke (omp-mxl-bridge); wird wie DomainNameKey zu `OMP_MXL_TARGET_DOMAIN`.
const TargetDomainNameKey = "OMP_MXL_TARGET_DOMAIN_NAME"

// ApplyDomainEnv übersetzt die Domain-Namen in `merged` in Pfade (OMP_MXL_DOMAIN, OMP_MXL_TARGET_DOMAIN), legt die
// Verzeichnisse an und entfernt die Namensschlüssel. Gemeinsamer Ort für Launcher und Host-Agent.
func ApplyDomainEnv(merged map[string]string) {
	// BCP-007-03: `mxl_domain_id` ist eine UUID. Jede Instanz bekommt die ID ihrer Domain (auch die Standarddomain) und,
	// bei einer Brücke, die der Zieldomain — der Node-SDK trägt sie in die IS-05-Transportparameter ein.
	own := merged[DomainNameKey]
	if own == "" {
		own = "default"
	}
	merged["OMP_MXL_DOMAIN_ID"] = DomainID(own)
	if t := merged[TargetDomainNameKey]; t != "" {
		merged["OMP_MXL_TARGET_DOMAIN_ID"] = DomainID(t)
	}
	if dp, ok := DomainPath(merged[DomainNameKey]); ok {
		merged["OMP_MXL_DOMAIN"] = dp
		_ = os.MkdirAll(dp, 0o755)
	}
	// Zieldomain "default" = die Standarddomain dieses Rechners (kein Namenszusatz am Pfad).
	if merged[TargetDomainNameKey] == "default" {
		merged["OMP_MXL_TARGET_DOMAIN"] = MxlDomainPath()
	} else if dp, ok := DomainPath(merged[TargetDomainNameKey]); ok {
		merged["OMP_MXL_TARGET_DOMAIN"] = dp
		_ = os.MkdirAll(dp, 0o755)
	}
	name := merged[DomainNameKey]
	if name == "" {
		name = "default"
	}
	merged["OMP_MXL_DOMAIN_ID"] = DomainID(name)
	delete(merged, DomainNameKey)
	delete(merged, TargetDomainNameKey)
	if ms, err := strconv.Atoi(merged[HistoryKey]); err == nil && ms > 0 {
		own := merged["OMP_MXL_DOMAIN"]
		if own == "" {
			own = MxlDomainPath()
		}
		_ = WriteDomainOptions(own, ms)
		if t := merged["OMP_MXL_TARGET_DOMAIN"]; t != "" {
			_ = WriteDomainOptions(t, ms)
		}
	}
}

// HistoryKey: extraEnv-Schlüssel für den Puffer je MXL-Fluss in Millisekunden (Betriebswert OMP_MXL_HISTORY_MS). Der Ort,
// an dem die Instanz startet, schreibt ihn als Domänenoption (WriteDomainOptions) — er gilt für alle Flüsse der Domain,
// die danach angelegt werden.
const HistoryKey = "OMP_MXL_HISTORY_MS"

// historyOption: Domänenoption der MXL-Bibliothek (v1.1.0, lib/internal/src/Instance.cpp, Datei options.json im
// Domänenverzeichnis): Vorhaltezeit je Fluss in Nanosekunden. Bildflüsse halten history × Bildrate Bilder, Tonflüsse
// das Doppelte der Zeit.
const historyOption = "urn:x-mxl:option:history_duration/v1.0"

// WriteDomainOptions legt options.json im Domänenverzeichnis an bzw. aktualisiert sie (nur bei Änderung; atomar über eine
// Temporärdatei, damit ein gleichzeitig startender Node nie eine halbe Datei liest). Weitere Schlüssel bleiben erhalten.
func WriteDomainOptions(dir string, historyMs int) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, "options.json")
	opts := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &opts)
	}
	ns := float64(historyMs) * 1e6
	if v, ok := opts[historyOption].(float64); ok && v == ns {
		return nil
	}
	opts[historyOption] = ns
	b, err := json.MarshalIndent(opts, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".options-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	tmp.Close()
	_ = os.Chmod(tmp.Name(), 0o644)
	return os.Rename(tmp.Name(), path)
}

// ValidDomainName: Kleinbuchstaben, Ziffern, Bindestrich; beginnt mit einem Buchstaben; höchstens 32 Zeichen; kein
// "--", nicht "default" (gleiche Regel wie orchestrator/internal/mxldomains.ValidateName).
func ValidDomainName(n string) bool {
	if n == "" || n == "default" || len(n) > 32 || strings.Contains(n, "--") {
		return false
	}
	for i, r := range n {
		switch {
		case r >= 'a' && r <= 'z':
		case i > 0 && (r >= '0' && r <= '9' || r == '-'):
		default:
			return false
		}
	}
	return !strings.HasSuffix(n, "-")
}

// domainNamespace: Namensraum der Domain-UUIDs (UUIDv5, RFC 9562 §5.5). Fest, damit dieselbe Domain überall dieselbe ID
// trägt (Orchestrator, Host-Agents, Nodes).
var domainNamespace = [16]byte{0x6f, 0x7b, 0x3c, 0x1e, 0x5d, 0x2a, 0x4f, 0x8e, 0x9a, 0x41, 0x3c, 0x0d, 0x1e, 0x2f, 0x4b, 0x57}

// DomainID: stabile UUID (v5) einer Domain aus ihrem Namen ("default" für die Standarddomain) — der BCP-007-03-Wert für
// `mxl_domain_id` (kleingeschriebene kanonische UUID, Version 5, Variante RFC 4122/9562).
func DomainID(name string) string {
	h := sha1.New()
	h.Write(domainNamespace[:])
	h.Write([]byte("omp-mxl-domain:" + name))
	b := h.Sum(nil)[:16]
	b[6] = (b[6] & 0x0f) | 0x50
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// DomainDefinitionID liefert die ID aus `<dir>/domain_def.json`. Fehlt die Datei, wird sie wie im Node-SDK mit einer
// neuen UUID angelegt (gleich benannte Domains auf verschiedenen Rechnern haben verschiedene Identitäten; gleichzeitige
// Starts: der erste gewinnt). Ist das nicht möglich, gilt die aus dem Namen abgeleitete ID.
func DomainDefinitionID(dir, name string) string {
	path := filepath.Join(dir, "domain_def.json")
	read := func() string {
		var def struct {
			ID string `json:"id"`
		}
		b, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(b, &def) != nil {
			return ""
		}
		return def.ID
	}
	if id := read(); id != "" {
		return id
	}
	var b [16]byte
	if _, err := os.Stat(path); os.IsNotExist(err) && os.MkdirAll(dir, 0o755) == nil {
		if _, err := rand.Read(b[:]); err == nil {
			b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
			id := fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
			def, _ := json.Marshal(map[string]any{"id": id, "label": filepath.Base(dir), "description": "", "tags": map[string]any{}})
			tmp := filepath.Join(dir, ".domain_def."+id+".tmp")
			if os.WriteFile(tmp, def, 0o644) == nil {
				_ = os.Link(tmp, path) // scheitert, wenn schon jemand anders angelegt hat
				_ = os.Remove(tmp)
			}
		}
	}
	if id := read(); id != "" {
		return id
	}
	return DomainID(name)
}

// DomainPath leitet den Pfad einer benannten Domain aus der lokalen Standarddomain ab. Ungültiger Name → "", false.
func DomainPath(name string) (string, bool) {
	if !ValidDomainName(name) {
		return "", false
	}
	return strings.TrimRight(MxlDomainPath(), "/") + "-" + name, true
}

// RewriteForContainer ersetzt localhost/127.0.0.1 im Host-Anteil durch ContainerNetworkGateway.
func RewriteForContainer(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	host := parsed.Hostname()
	if host != "localhost" && host != "127.0.0.1" {
		return rawURL
	}
	if port := parsed.Port(); port != "" {
		parsed.Host = ContainerNetworkGateway + ":" + port
	} else {
		parsed.Host = ContainerNetworkGateway
	}
	return parsed.String()
}

// FindFreePort bittet das Betriebssystem um einen freien TCP-Port (kleines TOCTOU-Fenster bis `podman run`).
func FindFreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("podmanrun: find free port: %w", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// DataVolumeName: Name des dauerhaften Datenvolumens eines Node-Typs.
func DataVolumeName(nodeType string) string { return "omp-data-" + nodeType }

// BuildArgs liefert die `podman`-Argumente und die gewählten Ports (ohne etwas zu starten — testbar).
func BuildArgs(e Entry, p Params, port, extraPort int) []string {
	merged := map[string]string{}
	for k, v := range e.Env {
		merged[k] = v
	}
	for k, v := range p.ExtraEnv {
		merged[k] = v
	}
	advertise := p.AdvertiseHost
	if advertise == "" {
		advertise = "127.0.0.1"
	}
	merged["OMP_INSTANCE_ID"] = p.ID
	merged["OMP_LABEL"] = p.Label
	merged["OMP_HOST"] = advertise
	merged["OMP_PORT"] = strconv.Itoa(port)
	rewrite := RewriteForContainer
	if e.HostNetwork {
		rewrite = func(u string) string { return u }
	} else {
		merged["OMP_LOOPBACK_ALIAS"] = ContainerNetworkGateway
	}
	merged["OMP_REGISTRY_URL"] = rewrite(p.RegistryURL)
	merged["OMP_NATS_URL"] = rewrite(p.NatsURL)
	merged["OMP_ORCHESTRATOR_URL"] = rewrite(p.OrchestratorURL)
	if p.LaunchSecret != "" {
		merged["OMP_LAUNCH_SECRET"] = p.LaunchSecret
	}
	if p.NodeAPIToken != "" {
		merged["OMP_NODE_API_TOKEN"] = p.NodeAPIToken
	}
	if p.NodePeerToken != "" {
		merged["OMP_NODE_PEER_TOKEN"] = p.NodePeerToken
	}
	if p.ServiceToken != "" {
		merged["OMP_SERVICE_TOKEN"] = p.ServiceToken
	}
	if e.ExtraPort {
		merged["OMP_EXTRA_PORT"] = strconv.Itoa(extraPort)
	}

	args := []string{"run", "-d", "--rm", "--name", "omp-" + p.ID}
	if e.KeepID {
		args = append(args, "--userns=keep-id")
	}
	switch e.GPU {
	case GPUNvidia:
		args = append(args, "--device", "nvidia.com/gpu=all")
	case GPUDri:
		// keep-groups: ohne die Zusatzgruppen (render/video) darf ein rootless Container /dev/dri nicht öffnen.
		// Jeden Render-Knoten einzeln: `--device /dev/dri` (Verzeichnis) scheiterte mit Podman 4.3.1 rootless
		// ("no devices found"). Ohne Knoten bleibt das Verzeichnis stehen, damit der Start mit Fehler endet statt ohne GPU.
		nodes := renderNodes()
		if len(nodes) == 0 {
			nodes = []string{driDir}
		}
		for _, n := range nodes {
			args = append(args, "--device", n)
		}
		args = append(args, "--group-add", "keep-groups")
	}
	mxlTarget := ""
	domainName := merged[DomainNameKey]
	if e.HostNetwork {
		args = append(args, "--network=host")
	} else {
		args = append(args, "-p", fmt.Sprintf("%d:%d", port, port))
	}
	if e.DataDir != "" {
		args = append(args, "-v", DataVolumeName(e.Type)+":"+e.DataDir)
	}
	if e.ExtraPort && !e.HostNetwork {
		args = append(args, "-p", fmt.Sprintf("%d:%d", extraPort, extraPort))
	}
	if e.MxlAccess {
		domain := MxlDomainPath()
		// Getrennte Domain (Kap. 103): nur DIESE Domain einhängen und dem Node ihren Pfad nennen.
		if dp, ok := DomainPath(merged[DomainNameKey]); ok {
			domain = dp
		}
		// Auch ohne getrennte Domain den eingehängten Pfad nennen: weicht OMP_MXL_DOMAIN des Rechners vom Standard ab,
		// suchte der Node sonst am Standardpfad und fände ihn im Container nicht.
		merged["OMP_MXL_DOMAIN"] = domain
		mxlTarget = domain
		if e.MxlMountPath != "" {
			mxlTarget = e.MxlMountPath
			merged["OMP_MXL_DOMAIN"] = mxlTarget
		}
		// ":z": unter SELinux (Rocky/RHEL) darf der Container das Verzeichnis nur mit dem gemeinsamen Container-Label
		// benutzen; neue Flows erben es vom Verzeichnis. Ohne SELinux wirkungslos.
		args = append(args, "-v", domain+":"+mxlTarget+":z")
	}
	delete(merged, DomainNameKey)
	if e.MediaRead {
		// Medienverzeichnisse gehören dem Betreiber und werden nicht umgelabelt: stattdessen keine SELinux-Trennung für diesen Container.
		if len(MediaMountPaths()) > 0 {
			args = append(args, "--security-opt", "label=disable")
		}
		for _, d := range MediaMountPaths() {
			args = append(args, "-v", d+":"+d+":ro")
		}
	}
	if dir := os.Getenv("OMP_OGRAF_TEMPLATES"); e.TemplateLibrary && filepath.IsAbs(dir) {
		// ":z" wie bei der MXL-Domain: gemeinsames Container-Label, damit Host und Container das Verzeichnis nutzen.
		args = append(args, "-v", filepath.Clean(dir)+":/data/templates:z")
		merged["OMP_OGRAF_TEMPLATES"] = "/data/templates"
	}
	// Platzhalter in Werten (Fremd-Funktionen mit eigener Konfiguration, die unseren OMP_*-Vertrag nicht kennen).
	tpl := templateValues(merged, port, extraPort, mxlTarget, domainName)
	// Nur Werte aus dem Katalogeintrag (vom Administrator importiert) werden ersetzt, nie Werte aus Optionen oder Instanz-Startdaten.
	for k, v := range e.Env {
		if strings.Contains(v, "{{") && merged[k] == v {
			merged[k] = ExpandTemplate(v, tpl)
		}
	}
	// Reihenfolge der -e-Argumente stabil halten (Tests, Logs)
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for _, k := range keys {
		args = append(args, "-e", k+"="+merged[k])
	}
	args = append(args, e.Image)
	args = append(args, e.Command...)
	return args
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// Binary ist der aufgerufene Podman-Befehl (Variable: Tests setzen ein Fake-Skript).
var Binary = "podman"

// Run startet den Container und liefert Container-ID und den vorab gewählten Port.
func Run(e Entry, p Params) (containerID string, hostPort int, err error) {
	port, err := FindFreePort()
	if err != nil {
		return "", 0, err
	}
	var extraPort int
	if e.ExtraPort {
		if extraPort, err = FindFreePort(); err != nil {
			return "", 0, err
		}
	}
	// Getrennte MXL-Domain (Kap. 103): das Verzeichnis muss vor dem Einhängen existieren.
	if dp, ok := DomainPath(p.ExtraEnv[DomainNameKey]); ok && e.MxlAccess {
		_ = os.MkdirAll(dp, 0o755)
	}
	if ms, err := strconv.Atoi(p.ExtraEnv[HistoryKey]); err == nil && ms > 0 && e.MxlAccess {
		dp, ok := DomainPath(p.ExtraEnv[DomainNameKey])
		if !ok {
			dp = MxlDomainPath()
		}
		_ = WriteDomainOptions(dp, ms)
	}
	out, err := exec.Command(Binary, BuildArgs(e, p, port, extraPort)...).Output()
	if err != nil {
		return "", 0, fmt.Errorf("podman run %s: %w", e.Image, DescribeExitError(err))
	}
	return strings.TrimSpace(string(out)), port, nil
}

// Stop beendet einen Container graceful (SIGTERM, nach grace SIGKILL).
func Stop(containerID string, grace time.Duration) error {
	seconds := int(grace.Round(time.Second) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	if out, err := exec.Command(Binary, "stop", "--time", strconv.Itoa(seconds), containerID).CombinedOutput(); err != nil {
		return fmt.Errorf("podman stop %s: %w (%s)", containerID, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Kill beendet einen Container sofort (SIGKILL) — für hängende Instanzen, deren Ende als Absturz gelten soll.
func Kill(containerID string) error {
	if out, err := exec.Command(Binary, "kill", containerID).CombinedOutput(); err != nil {
		return fmt.Errorf("podman kill %s: %w (%s)", containerID, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Wait blockiert bis der Container endet und liefert den Exit-Code.
func Wait(containerID string) (int, error) {
	out, err := exec.Command(Binary, "wait", containerID).Output()
	if err != nil {
		return 0, fmt.Errorf("podman wait %s: %w", containerID, DescribeExitError(err))
	}
	code, perr := strconv.Atoi(strings.TrimSpace(string(out)))
	if perr != nil {
		return 0, fmt.Errorf("podman wait %s: unparsable exit code %q", containerID, out)
	}
	return code, nil
}

// Running prüft, ob der Container noch läuft.
func Running(containerID string) bool {
	out, err := exec.Command(Binary, "inspect", "--format", "{{.State.Running}}", containerID).Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// DescribeExitError hängt Podmans Stderr an einen *exec.ExitError.
func DescribeExitError(err error) error {
	if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
	}
	return err
}

// RemoveImage löscht ein Image (ohne -f; "schon weg" ist kein Fehler).
func RemoveImage(image string) error {
	out, err := exec.Command(Binary, "rmi", image).CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		if strings.Contains(text, "image not known") || strings.Contains(text, "no such image") {
			return nil
		}
		return fmt.Errorf("podman rmi %s: %w (%s)", image, err, text)
	}
	return nil
}

// RemoveUnnamedImage löscht ein Image über seine ID, aber nur, wenn es keinen Namen mehr trägt (sonst gehört es noch jemandem).
func RemoveUnnamedImage(imageID string) error {
	if imageID == "" {
		return nil
	}
	out, err := exec.Command(Binary, "image", "inspect", "--format", "{{len .RepoTags}}", imageID).Output()
	if err != nil || strings.TrimSpace(string(out)) != "0" {
		return nil
	}
	return RemoveImage(imageID)
}

// RemoveDataVolume löscht das Datenvolumen eines Typs (fehlt es, ist das kein Fehler).
func RemoveDataVolume(nodeType string) error {
	out, err := exec.Command(Binary, "volume", "rm", DataVolumeName(nodeType)).CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		if strings.Contains(text, "no such volume") || strings.Contains(text, "no volume with name") {
			return nil
		}
		return fmt.Errorf("podman volume rm %s: %w (%s)", DataVolumeName(nodeType), err, text)
	}
	return nil
}

// ImageExists: `podman image exists`.
func ImageExists(image string) bool {
	return exec.Command(Binary, "image", "exists", image).Run() == nil
}

// ImageDigest liefert die ID (sha256:…) des lokal vorhandenen Images.
func ImageDigest(image string) (string, error) {
	out, err := exec.Command(Binary, "image", "inspect", "--format", "{{.Id}}", image).Output()
	if err != nil {
		return "", fmt.Errorf("podman image inspect %s: %w", image, DescribeExitError(err))
	}
	id := strings.TrimSpace(string(out))
	if !strings.HasPrefix(id, "sha256:") {
		id = "sha256:" + id
	}
	return id, nil
}

// PID liefert die Host-PID des Container-Hauptprozesses (0 wenn unbekannt) — für die CPU-/RAM-Telemetrie.
func PID(containerID string) int {
	out, err := exec.Command(Binary, "inspect", "--format", "{{.State.Pid}}", containerID).Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// templateValues: die Werte, die {{name}}-Platzhalter in Env-Werten ersetzen.
//
//	port, extraPort        vorab gewählte Host-Ports (bei HostNetwork die echten Listen-Ports)
//	hostIP                 erste Nicht-Loopback-IPv4 des Rechners (OMP_HOST_IP überschreibt); Fremd-Funktionen
//	                       wie mxl-stack verweigern 127.0.0.1 als NMOS-Adresse
//	host                   Adresse, unter der sich der Node ankündigt
//	registryHost/Port      Registry (IS-04 Registrierung und Abfrage liegen auf demselben Port)
//	instance, label        Instanz-ID und Anzeigename
//	mxlDomain              Pfad der MXL-Domain im Container (leer ohne mxlAccess)
//	uiOrigins              Ursprünge, von denen aus unsere Oberfläche Fenster der Funktion einbetten darf (CSP frame-ancestors);
//	                       OMP_WIDGET_ORIGINS (durch Leerzeichen oder Komma getrennt) überschreibt die abgeleitete Liste
//	domainID               unsere mxl_domain_id (UUID) dieser Domain — Fremd-Funktionen nehmen sie statt einer eigenen
func templateValues(merged map[string]string, port, extraPort int, mxlDomain, domainName string) map[string]string {
	v := map[string]string{
		"port":      strconv.Itoa(port),
		"extraPort": strconv.Itoa(extraPort),
		"host":      merged["OMP_HOST"],
		"instance":  merged["OMP_INSTANCE_ID"],
		"label":     merged["OMP_LABEL"],
		"mxlDomain": mxlDomain,
		"hostIP":    HostIP(),
	}
	if domainName == "" {
		domainName = "default"
	}
	// Dieselbe ID, die in der Domain steht: BCP-007-03 verlangt domain_def.json, Fremdfunktionen verweigern bei Abweichung.
	dir, ok := DomainPath(domainName)
	if !ok {
		dir = MxlDomainPath()
	}
	v["domainID"] = DomainDefinitionID(dir, domainName)
	v["uiOrigins"] = UIOrigins()
	if u, err := url.Parse(merged["OMP_REGISTRY_URL"]); err == nil {
		v["registryHost"] = u.Hostname()
		v["registryPort"] = u.Port()
		if v["registryPort"] == "" {
			v["registryPort"] = "80"
		}
	}
	return v
}

// ExpandTemplate ersetzt {{name}} durch vals[name]; Unbekanntes bleibt unverändert stehen.
func ExpandTemplate(s string, vals map[string]string) string {
	for {
		i := strings.Index(s, "{{")
		if i < 0 {
			return s
		}
		j := strings.Index(s[i:], "}}")
		if j < 0 {
			return s
		}
		name := s[i+2 : i+j]
		v, ok := vals[name]
		if !ok {
			// Unbekannter Name: stehen lassen, dahinter weitersuchen
			rest := ExpandTemplate(s[i+j+2:], vals)
			return s[:i+j+2] + rest
		}
		s = s[:i] + v + s[i+j+2:]
	}
}

// HostIP: Adresse des Rechners im Netz (Umgebung OMP_HOST_IP, sonst die Quelladresse der Standardroute; es wird nichts gesendet).
// Leer, wenn keine Route besteht.
func HostIP() string {
	if v := strings.TrimSpace(os.Getenv("OMP_HOST_IP")); v != "" {
		return v
	}
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok && !a.IP.IsLoopback() {
		return a.IP.String()
	}
	return ""
}

// UIOrigins: Wert für `frame-ancestors` einer Fremdfunktion. Unsere Oberfläche ist unter Namen erreichbar, die der Orchestrator nicht
// kennt (Rechnername, Tailscale, Container-/VM-Namen, Proxy mit https). Deshalb gilt standardmäßig `*`: die Seiten der Funktionen haben
// ohnehin keinen Login und sind von jedem Rechner im Netz direkt erreichbar. OMP_WIDGET_ORIGINS (durch Leerzeichen oder Komma getrennt)
// schränkt das auf die genannten Ursprünge ein.
func UIOrigins() string {
	if v := strings.TrimSpace(os.Getenv("OMP_WIDGET_ORIGINS")); v != "" {
		return strings.Join(strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }), " ")
	}
	return "*"
}
