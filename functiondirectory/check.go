package functiondirectory

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
	versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,63}$`)
	digestPattern  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	tagPattern     = regexp.MustCompile(`^[0-9A-Za-z_][0-9A-Za-z._-]{0,127}$`)
	repoPath       = regexp.MustCompile(`^[a-z0-9]+([._-]+[a-z0-9]+)*(/[a-z0-9]+([._-]+[a-z0-9]+)*)*$`)
	hostPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
	envName        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,99}$`)
	containerPath  = regexp.MustCompile(`^/[A-Za-z0-9._/-]{1,200}$`)
	placeholder    = regexp.MustCompile(`\{\{(.*?)\}\}`)
	langPattern    = regexp.MustCompile(`^[a-z]{2}$`)
	spdxPattern    = regexp.MustCompile(`^[A-Za-z0-9.+() -]{1,200}$`)
)

// Placeholders: Werte, die OMP beim Start in env einsetzt (podmanrun.templateValues).
var Placeholders = []string{"port", "extraPort", "host", "hostIP", "registryHost", "registryPort", "instance", "label", "mxlDomain", "domainID", "uiOrigins"}

// Capabilities: erlaubte Einordnungen.
var Capabilities = []string{"source", "processor", "sink", "gateway", "graphics", "audio", "video", "data", "monitoring", "widgets", "state-export"}

// checkText weist Steuerzeichen, unsichtbare und schreibrichtungsändernde Zeichen ab: sie können eine Anzeige verfälschen.
func checkText(field, s string, max int, required bool) error {
	if strings.TrimSpace(s) == "" {
		if required {
			return fmt.Errorf("%s is missing", field)
		}
		return nil
	}
	if !utf8.ValidString(s) {
		return fmt.Errorf("%s is not valid UTF-8", field)
	}
	if utf8.RuneCountInString(s) > max {
		return fmt.Errorf("%s is longer than %d characters", field, max)
	}
	for _, r := range s {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029') {
			return fmt.Errorf("%s contains an invisible or control character (U+%04X)", field, r)
		}
	}
	return nil
}

func checkI18n(field string, t Text, max int, required bool) error {
	if len(t) == 0 {
		if required {
			return fmt.Errorf("%s.en is missing", field)
		}
		return nil
	}
	if len(t) > 20 {
		return fmt.Errorf("%s has more than 20 languages", field)
	}
	if err := checkText(field+".en", t["en"], max, true); err != nil {
		return err
	}
	for lang, s := range t {
		if !langPattern.MatchString(lang) {
			return fmt.Errorf("%s: %q is not a two-letter language code", field, clip(lang, 20))
		}
		if err := checkText(field+"."+lang, s, max, true); err != nil {
			return err
		}
	}
	return nil
}

func checkURL(field, raw string, required bool) error {
	if raw == "" && !required {
		return nil
	}
	if err := checkText(field, raw, 500, true); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, " \n\"'<>\\") {
		return fmt.Errorf("%s must be an https:// address without credentials", field)
	}
	return nil
}

func checkDate(field, s string) error {
	if s == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, s); err != nil {
		return fmt.Errorf("%s must be a date (YYYY-MM-DD)", field)
	}
	return nil
}

// RegistryHost liefert den Rechnernamen (ohne Port) der Image-Registry.
func (i Image) RegistryHost() string {
	host, _, _ := strings.Cut(i.Repository, "/")
	host, _, _ = strings.Cut(host, ":")
	return host
}

func (i Image) check(o Options) error {
	hostPort, rest, ok := strings.Cut(i.Repository, "/")
	host, port, hasPort := strings.Cut(hostPort, ":")
	if !ok || len(i.Repository) > 255 || !hostPattern.MatchString(host) || !repoPath.MatchString(rest) {
		return errors.New("image.repository must be <registry host>/<path> in lower case, without tag or digest")
	}
	if hasPort {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return errors.New("image.repository: invalid port")
		}
	}
	// "library/x" statt "docker.io/library/x" würde je nach Rechner woanders gesucht.
	if !strings.Contains(host, ".") && !hasPort && host != "localhost" {
		return errors.New("image.repository must start with the registry host (e.g. ghcr.io or docker.io)")
	}
	if !o.Internal && (net.ParseIP(host) != nil || !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost")) {
		return errors.New("image.repository must name a public registry host")
	}
	if !tagPattern.MatchString(i.Tag) {
		return errors.New("image.tag is missing or invalid")
	}
	if !digestPattern.MatchString(i.Digest) {
		return errors.New("image.digest must be sha256:<64 hex digits> (see: omp-directory digest <image:tag>)")
	}
	if strings.Trim(i.Digest[7:], "0") == "" {
		return errors.New("image.digest is still the value from the template")
	}
	if i.SizeBytes < 0 {
		return errors.New("image.sizeBytes must not be negative")
	}
	if len(i.Arch) == 0 {
		return errors.New("image.arch is missing (amd64, arm64)")
	}
	for _, a := range i.Arch {
		if a != "amd64" && a != "arm64" {
			return fmt.Errorf("image.arch: %q is not supported (amd64, arm64)", clip(a, 20))
		}
	}
	return nil
}

func checkPath(field, p string) error {
	if p == "" {
		return nil
	}
	if !containerPath.MatchString(p) || path.Clean(p) != p {
		return fmt.Errorf("%s must be a clean absolute path (letters, digits, . _ - /)", field)
	}
	for _, bad := range []string{"/proc", "/sys", "/dev"} {
		if p == bad || strings.HasPrefix(p, bad+"/") {
			return fmt.Errorf("%s must not be below %s", field, bad)
		}
	}
	return nil
}

func (r Run) check() error {
	if r.Contract != ContractNMOS && r.Contract != ContractOMP {
		return errors.New(`run.contract must be "nmos" (own NMOS node) or "omp" (OMP node contract)`)
	}
	if len(r.Env) > 100 {
		return errors.New("run.env has more than 100 values")
	}
	for k, v := range r.Env {
		if !envName.MatchString(k) {
			return fmt.Errorf("run.env: invalid name %q", clip(k, 40))
		}
		// OMP_* steuert Domains, Mounts und Schlüssel der Plattform; ein Eintrag darf das nie setzen.
		if strings.HasPrefix(strings.ToUpper(k), "OMP_") {
			return fmt.Errorf("run.env: %s — names starting with OMP_ are reserved", k)
		}
		if err := checkText("run.env."+k, v, 4096, false); err != nil {
			return err
		}
		for _, m := range placeholder.FindAllStringSubmatch(v, -1) {
			if !slices.Contains(Placeholders, m[1]) {
				return fmt.Errorf("run.env.%s: unknown placeholder {{%s}} (known: %s)", k, clip(m[1], 40), strings.Join(Placeholders, ", "))
			}
			if m[1] == "extraPort" && !r.ExtraPort {
				return fmt.Errorf("run.env.%s uses {{extraPort}} but run.extraPort is not set", k)
			}
			if (m[1] == "mxlDomain" || m[1] == "domainID") && !r.MxlAccess {
				return fmt.Errorf("run.env.%s uses {{%s}} but run.mxlAccess is not set", k, m[1])
			}
		}
	}
	if len(r.Command) > 64 {
		return errors.New("run.command has more than 64 arguments")
	}
	for i, a := range r.Command {
		if err := checkText(fmt.Sprintf("run.command[%d]", i), a, 1000, false); err != nil {
			return err
		}
	}
	if err := errors.Join(checkPath("run.mxlMountPath", r.MxlMountPath), checkPath("run.dataDir", r.DataDir)); err != nil {
		return err
	}
	if r.MxlMountPath != "" && !r.MxlAccess {
		return errors.New("run.mxlMountPath needs run.mxlAccess")
	}
	if r.GPU != "" && r.GPU != "nvidia" && r.GPU != "dri" {
		return errors.New(`run.gpu must be "nvidia" or "dri"`)
	}
	if r.StateAPI && r.Contract != ContractNMOS {
		return errors.New(`run.stateApi is only for contract "nmos"`)
	}
	if r.MediaKind != "" && r.MediaKind != "audio" && r.MediaKind != "any" {
		return errors.New(`run.mediaKind must be "audio", "any" or omitted (video)`)
	}
	if n := r.Network; n != nil && (n.Direction != "in" && n.Direction != "out" && n.Direction != "both" || n.Mbps <= 0 || n.Mbps > 1e6) {
		return errors.New(`run.network needs direction "in", "out" or "both" and mbps above 0`)
	}
	return checkI18n("run.expectedResources", r.ExpectedResources, 200, false)
}

func (v Version) check(o Options) error {
	if !versionPattern.MatchString(v.Version) || strings.Contains(v.Version, "..") {
		return errors.New("version is missing or invalid (letters, digits, . _ -)")
	}
	if !versionPattern.MatchString(v.OMP.MinVersion) {
		return errors.New("omp.minVersion is missing or invalid")
	}
	if err := errors.Join(checkText("omp.testedWith", v.OMP.TestedWith, 64, false), checkDate("omp.tested", v.OMP.Tested), checkDate("released", v.Released),
		checkI18n("withdrawn", v.Withdrawn, 500, false), checkI18n("changes", v.Changes, 2000, false)); err != nil {
		return err
	}
	if r := v.Requirements; r != nil {
		if r.MemoryMB < 0 {
			return errors.New("requirements.memoryMB must not be negative")
		}
		if err := errors.Join(checkText("requirements.cpu", r.CPU, 200, false), checkI18n("requirements.notes", r.Notes, 500, false)); err != nil {
			return err
		}
	}
	if len(v.Ports) > 50 {
		return errors.New("more than 50 ports")
	}
	for i, p := range v.Ports {
		f := fmt.Sprintf("ports[%d]", i)
		if n, err := strconv.Atoi(p.Port); (err != nil || n < 1 || n > 65535) && p.Port != "{{port}}" && p.Port != "{{extraPort}}" {
			return fmt.Errorf(`%s.port must be a number (as text), "{{port}}" or "{{extraPort}}"`, f)
		}
		if p.Protocol != "tcp" && p.Protocol != "udp" {
			return fmt.Errorf(`%s.protocol must be "tcp" or "udp"`, f)
		}
		if err := checkI18n(f+".purpose", p.Purpose, 200, true); err != nil {
			return err
		}
	}
	if err := v.Image.check(o); err != nil {
		return err
	}
	return v.Run.check()
}

// Check prüft den Eintrag vollständig.
func (e Entry) Check(o Options) error {
	if e.SchemaVersion != SchemaVersion {
		return fmt.Errorf("schemaVersion %d is not supported (expected %d)", e.SchemaVersion, SchemaVersion)
	}
	if !idPattern.MatchString(e.ID) {
		return errors.New("id must be 2 to 63 lower-case letters, digits or hyphens")
	}
	if strings.HasPrefix(e.ID, "omp-") {
		return errors.New(`id must not start with "omp-" (reserved for the platform's own nodes)`)
	}
	if err := errors.Join(
		checkText("name", e.Name, 80, true), checkI18n("summary", e.Summary, 200, true), checkI18n("description", e.Description, 4000, false),
		checkText("author.name", e.Author.Name, 100, true), checkURL("author.url", e.Author.URL, true),
		checkText("project.name", e.Project.Name, 100, true), checkURL("project.url", e.Project.URL, true), checkURL("project.sourceRepo", e.Project.SourceRepo, false),
		checkURL("licenses.licenseUrl", e.Licenses.LicenseURL, true), checkI18n("licenses.notes", e.Licenses.Notes, 500, false),
	); err != nil {
		return err
	}
	if strings.Contains(e.Name, "\n") || strings.Contains(e.Author.Name, "\n") || strings.Contains(e.Project.Name, "\n") {
		return errors.New("names must be a single line")
	}
	if !spdxPattern.MatchString(e.Licenses.Function) || !spdxPattern.MatchString(e.Licenses.Image) {
		return errors.New("licenses.function and licenses.image must be SPDX expressions (e.g. MIT, GPL-2.0-or-later)")
	}
	for _, c := range e.Capabilities {
		if !slices.Contains(Capabilities, c) {
			return fmt.Errorf("capabilities: %q is unknown (allowed: %s)", clip(c, 40), strings.Join(Capabilities, ", "))
		}
	}
	if len(e.Versions) == 0 || len(e.Versions) > MaxVersions {
		return fmt.Errorf("versions: 1 to %d entries needed", MaxVersions)
	}
	for i, v := range e.Versions {
		if err := v.check(o); err != nil {
			return fmt.Errorf("version %s: %w", clip(v.Version, 64), err)
		}
		if i > 0 && CompareVersions(e.Versions[i-1].Version, v.Version) <= 0 {
			return fmt.Errorf("versions must be unique and newest first (%s before %s)", e.Versions[i-1].Version, v.Version)
		}
	}
	return nil
}

// CompareVersions vergleicht zahlenweise; ein Zusatz nach "-" gilt als Vorabversion (1.0.0-rc1 < 1.0.0).
func CompareVersions(a, b string) int {
	coreA, preA, _ := strings.Cut(strings.TrimPrefix(a, "v"), "-")
	coreB, preB, _ := strings.Cut(strings.TrimPrefix(b, "v"), "-")
	if c := compareParts(coreA, coreB); c != 0 {
		return c
	}
	switch {
	case preA == preB:
		return 0
	case preA == "":
		return 1
	case preB == "":
		return -1
	}
	return compareParts(preA, preB)
}

func compareParts(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(as), len(bs)) {
		x, y := "0", "0"
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		nx, ex := strconv.ParseUint(x, 10, 64)
		ny, ey := strconv.ParseUint(y, 10, 64)
		switch {
		case ex == nil && ey == nil && nx != ny:
			if nx < ny {
				return -1
			}
			return 1
		case (ex != nil || ey != nil) && x != y:
			return strings.Compare(x, y)
		}
	}
	return 0
}

// Unchanged prüft gegen den vorherigen Stand: veröffentlichte Versionen dürfen nicht verschwinden und weder Image noch Startangaben ändern.
func Unchanged(before, after Entry) error {
	for _, old := range before.Versions {
		now, ok := after.Find(old.Version)
		if !ok {
			return fmt.Errorf("version %s was removed; mark it as withdrawn instead", old.Version)
		}
		if now.Image.Ref() != old.Image.Ref() {
			return fmt.Errorf("version %s: the image changed; publish a new version instead", old.Version)
		}
		if a, b := (Entry{}).Fingerprint(Version{Run: old.Run}), (Entry{}).Fingerprint(Version{Run: now.Run}); a != b {
			return fmt.Errorf("version %s: the run settings changed; publish a new version instead", old.Version)
		}
	}
	return nil
}
