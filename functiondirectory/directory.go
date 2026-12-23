// Package functiondirectory liest und prüft das Verzeichnis fremder Medienfunktionen (UMSETZUNG.md Kap. 111).
//
// Derselbe Code läuft im Orchestrator (vor jedem Anzeigen und Importieren) und im Werkzeug cmd/omp-directory (beim Autor und
// in der CI des Verzeichnisses) — es gibt nur eine Fassung der Regeln. Eigenes Modul ohne Abhängigkeiten, damit Autoren es
// ohne den Rest des Projekts starten können; der Modulpfad entspricht deshalb dem Repository-Namen.
//
// Alles, was hier gelesen wird, gilt als nicht vertrauenswürdig: Größe, Zeichen, Adressen und Startangaben sind begrenzt,
// unbekannte Felder machen einen Eintrag ungültig. Die Meldungen sind englisch, weil Autoren sie in der CI lesen.
package functiondirectory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
)

// SchemaVersion des Formats.
const SchemaVersion = 1

// Grenzen.
const (
	MaxDocumentBytes = 8 << 20
	MaxEntryBytes    = 256 << 10
	MaxEntries       = 2000
	MaxVersions      = 50
)

// Text: Sprachcode → Text; "en" ist Pflicht.
type Text map[string]string

// Link ist ein benannter Verweis (nur https).
type Link struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Project ist das Projekt hinter der Funktion.
type Project struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	SourceRepo string `json:"sourceRepo,omitempty"`
}

// Licenses: Lizenz der Funktion und des Images (können abweichen).
type Licenses struct {
	Function   string `json:"function"`
	Image      string `json:"image"`
	LicenseURL string `json:"licenseUrl"`
	Notes      Text   `json:"notes,omitempty"`
	// ConfirmedByAuthor: der Autor hat die Angaben selbst gemacht oder bestätigt.
	ConfirmedByAuthor bool `json:"confirmedByAuthor"`
}

// Entry ist eine Funktion im Verzeichnis (functions/<id>.json).
type Entry struct {
	Schema        string    `json:"$schema,omitempty"`
	SchemaVersion int       `json:"schemaVersion"`
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Summary       Text      `json:"summary"`
	Description   Text      `json:"description,omitempty"`
	Author        Link      `json:"author"`
	Project       Project   `json:"project"`
	Licenses      Licenses  `json:"licenses"`
	Capabilities  []string  `json:"capabilities,omitempty"`
	Versions      []Version `json:"versions"`
}

// Version ist ein veröffentlichter, unveränderlicher Stand (neueste zuerst).
type Version struct {
	Version  string `json:"version"`
	Released string `json:"released,omitempty"`
	// Withdrawn: Grund, falls der Autor den Stand zurückgezogen hat (Sicherheitslücke, defekt).
	Withdrawn    Text          `json:"withdrawn,omitempty"`
	Changes      Text          `json:"changes,omitempty"`
	Image        Image         `json:"image"`
	OMP          Compatibility `json:"omp"`
	Requirements *Requirements `json:"requirements,omitempty"`
	Ports        []Port        `json:"ports,omitempty"`
	Run          Run           `json:"run"`
}

// Image ist das Container-Image; bezogen wird immer repository@digest.
// SizeBytes: Download-Größe.
type Image struct {
	Repository string   `json:"repository"`
	Tag        string   `json:"tag"`
	Digest     string   `json:"digest"`
	SizeBytes  int64    `json:"sizeBytes,omitempty"`
	Arch       []string `json:"arch"`
}

// Ref ist die unveränderliche Adresse des Images.
func (i Image) Ref() string { return i.Repository + "@" + i.Digest }

// Compatibility: Angaben des Autors, womit getestet wurde.
type Compatibility struct {
	MinVersion string `json:"minVersion"`
	TestedWith string `json:"testedWith,omitempty"`
	Tested     string `json:"tested,omitempty"`
}

// Requirements: Hardware-Bedarf laut Autor (nur Anzeige).
type Requirements struct {
	CPU      string `json:"cpu,omitempty"`
	MemoryMB int    `json:"memoryMB,omitempty"`
	Notes    Text   `json:"notes,omitempty"`
}

// Port: Anschluss, den die Funktion laut Autor öffnet (nur Anzeige).
type Port struct {
	Port     string `json:"port"` // Zahl oder Platzhalter {{port}} / {{extraPort}}
	Protocol string `json:"protocol"`
	Purpose  Text   `json:"purpose"`
}

// Verträge zwischen OMP und Funktion.
const (
	// ContractNMOS: eigene NMOS-Node (IS-04/IS-05, MXL) mit eigener Oberfläche.
	ContractNMOS = "nmos"
	// ContractOMP: spricht den OMP-Node-Vertrag (descriptor.json, Parameter).
	ContractOMP = "omp"
)

// Run beschreibt den Start. Es gibt bewusst kein Feld für freie Mounts, Geräte, Capabilities oder Podman-Argumente.
type Run struct {
	Contract     string            `json:"contract"`
	Command      []string          `json:"command,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	MxlAccess    bool              `json:"mxlAccess,omitempty"`
	MxlMountPath string            `json:"mxlMountPath,omitempty"`
	HostNetwork  bool              `json:"hostNetwork,omitempty"`
	ExtraPort    bool              `json:"extraPort,omitempty"`
	KeepID       bool              `json:"keepId,omitempty"`
	GPU          string            `json:"gpu,omitempty"`
	DataDir      string            `json:"dataDir,omitempty"`
	MediaRead    bool              `json:"mediaRead,omitempty"`
	// StateAPI: config/export und config/import sind stabil (Zustand sichern); nur mit contract "nmos".
	StateAPI  bool   `json:"stateApi,omitempty"`
	HostBound bool   `json:"hostBound,omitempty"`
	MediaKind string `json:"mediaKind,omitempty"`
	// Network: geschätzter Netzverkehr über die Karte des Hosts (Planung), nicht der MXL-Verkehr.
	Network           *Network `json:"network,omitempty"`
	ExpectedResources Text     `json:"expectedResources,omitempty"`
}

// Network ist eine Schätzung des Autors.
type Network struct {
	Direction string  `json:"direction"` // in | out | both
	Mbps      float64 `json:"mbps"`
}

// Rechte, die ein Start gewährt. Der Administrator bestätigt genau diese Liste.
const (
	PermNodeContract = "node-contract"
	PermMXL          = "mxl-write"
	PermHostNetwork  = "host-network"
	PermGPUNvidia    = "gpu-nvidia"
	PermGPUDri       = "gpu-dri"
	PermMediaRead    = "media-read"
	PermKeepID       = "keep-id"
	PermDataVolume   = "data-volume"
	PermExtraPort    = "extra-port"
)

// Permissions liefert die Rechte, sortiert.
func (r Run) Permissions() []string {
	out := []string{}
	for p, on := range map[string]bool{
		PermNodeContract: r.Contract == ContractOMP, PermMXL: r.MxlAccess, PermHostNetwork: r.HostNetwork,
		PermGPUNvidia: r.GPU == "nvidia", PermGPUDri: r.GPU == "dri", PermMediaRead: r.MediaRead,
		PermKeepID: r.KeepID, PermDataVolume: r.DataDir != "", PermExtraPort: r.ExtraPort,
	} {
		if on {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// Fingerprint fasst alles zusammen, was der Administrator beim Bestätigen sieht. Ändert sich die Quelle dazwischen, passt er nicht mehr.
func (e Entry) Fingerprint(v Version) string {
	e.Versions = []Version{v}
	b, _ := json.Marshal(e)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Find liefert eine Version.
func (e Entry) Find(version string) (Version, bool) {
	for _, v := range e.Versions {
		if v.Version == version {
			return v, true
		}
	}
	return Version{}, false
}

// Latest: neueste nicht zurückgezogene Version.
func (e Entry) Latest() (Version, bool) {
	for _, v := range e.Versions {
		if len(v.Withdrawn) == 0 {
			return v, true
		}
	}
	return Version{}, false
}

// Problem ist ein nicht verwendbarer Eintrag.
type Problem struct {
	Where string `json:"where"`
	Error string `json:"error"`
}

// Directory ist ein gelesenes Verzeichnis. Ungültige Einträge stehen in Problems, die übrigen bleiben nutzbar.
type Directory struct {
	Name     string    `json:"name"`
	Entries  []Entry   `json:"entries"`
	Problems []Problem `json:"problems"`
}

// Options steuert die Prüfung.
type Options struct {
	// Internal: Quelle im eigenen Netz — Image-Registries dürfen dann auch IP-Adressen oder localhost sein.
	Internal bool
}

type indexFile struct {
	SchemaVersion int               `json:"schemaVersion"`
	Name          string            `json:"name"`
	Functions     []json.RawMessage `json:"functions"`
}

func decodeStrict(data []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("unexpected data after the JSON document")
	}
	return nil
}

// ParseEntry liest und prüft einen einzelnen Eintrag.
func ParseEntry(data []byte, o Options) (Entry, error) {
	var e Entry
	if len(data) > MaxEntryBytes {
		return e, fmt.Errorf("entry is larger than %d KiB", MaxEntryBytes>>10)
	}
	if err := decodeStrict(data, &e); err != nil {
		return e, err
	}
	return e, e.Check(o)
}

// Parse liest ein Verzeichnis (index.json) oder die Datei einer einzelnen Funktion.
func Parse(data []byte, o Options) (Directory, error) {
	if len(data) > MaxDocumentBytes {
		return Directory{}, fmt.Errorf("document is larger than %d MiB", MaxDocumentBytes>>20)
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil {
		return Directory{}, fmt.Errorf("not a JSON object: %w", err)
	}
	if _, single := probe["versions"]; single {
		e, err := ParseEntry(data, o)
		if err != nil {
			return Directory{}, err
		}
		return Directory{Name: e.Name, Entries: []Entry{e}, Problems: []Problem{}}, nil
	}
	if _, ok := probe["functions"]; !ok {
		return Directory{}, errors.New(`neither a directory ("functions") nor a function entry ("versions")`)
	}
	var idx indexFile
	if err := json.Unmarshal(data, &idx); err != nil {
		return Directory{}, err
	}
	if idx.SchemaVersion != SchemaVersion {
		return Directory{}, fmt.Errorf("schemaVersion %d is not supported (expected %d)", idx.SchemaVersion, SchemaVersion)
	}
	if err := checkText("name", idx.Name, 80, true); err != nil {
		return Directory{}, err
	}
	raws := make([]rawEntry, len(idx.Functions))
	for i, r := range idx.Functions {
		raws[i] = rawEntry{fmt.Sprintf("functions[%d]", i), r}
	}
	return collect(idx.Name, raws, o)
}

type rawEntry struct {
	where string
	data  []byte
}

func collect(name string, raws []rawEntry, o Options) (Directory, error) {
	d := Directory{Name: name, Entries: []Entry{}, Problems: []Problem{}}
	if len(raws) > MaxEntries {
		return d, fmt.Errorf("more than %d functions", MaxEntries)
	}
	seen := map[string]bool{}
	for _, r := range raws {
		e, err := ParseEntry(r.data, o)
		if err == nil && seen[e.ID] {
			err = errors.New("id is used twice in this directory")
		}
		where := r.where
		if idPattern.MatchString(e.ID) {
			where = e.ID
		}
		if err != nil {
			d.Problems = append(d.Problems, Problem{Where: where, Error: clip(err.Error(), 400)})
			continue
		}
		seen[e.ID] = true
		d.Entries = append(d.Entries, e)
	}
	sort.Slice(d.Entries, func(i, j int) bool { return d.Entries[i].ID < d.Entries[j].ID })
	return d, nil
}

func clip(s string, n int) string {
	r := []rune(strings.ToValidUTF8(s, "?"))
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}

// ReadFile liest eine reguläre Datei unterhalb der Wurzel, höchstens limit Bytes (kein Ausbruch über symbolische Links).
func ReadFile(root *os.Root, name string, limit int64) ([]byte, error) {
	st, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = fmt.Errorf("%s is larger than %d KiB", name, limit>>10)
	}
	return data, err
}

// ReadDir liest einen Ordner: functions/*.json (Git-Klon), sonst index.json (gebautes Verzeichnis).
func ReadDir(path string, o Options) (Directory, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return Directory{}, err
	}
	defer root.Close()
	list, err := fs.ReadDir(root.FS(), "functions")
	if errors.Is(err, fs.ErrNotExist) {
		data, err := ReadFile(root, "index.json", MaxDocumentBytes)
		if err != nil {
			return Directory{}, fmt.Errorf("neither functions/ nor index.json: %w", err)
		}
		return Parse(data, o)
	}
	if err != nil {
		return Directory{}, err
	}
	var raws []rawEntry
	var bad []Problem
	total := 0
	for _, f := range list {
		if !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		data, err := ReadFile(root, "functions/"+f.Name(), MaxEntryBytes)
		if err != nil {
			bad = append(bad, Problem{Where: clip(f.Name(), 100), Error: clip(err.Error(), 400)})
			continue
		}
		if total += len(data); total > MaxDocumentBytes {
			return Directory{}, fmt.Errorf("directory is larger than %d MiB", MaxDocumentBytes>>20)
		}
		var id struct{ ID string }
		if json.Unmarshal(data, &id) == nil && id.ID+".json" != f.Name() {
			bad = append(bad, Problem{Where: clip(f.Name(), 100), Error: "file name must be <id>.json"})
			continue
		}
		raws = append(raws, rawEntry{f.Name(), data})
	}
	d, err := collect("", raws, o)
	d.Problems = append(d.Problems, bad...)
	return d, err
}

// Index erzeugt index.json: alle Einträge in einer Datei, damit ein Abruf genügt.
func (d Directory) Index(name string) ([]byte, error) {
	b, err := json.MarshalIndent(struct {
		SchemaVersion int     `json:"schemaVersion"`
		Name          string  `json:"name"`
		Functions     []Entry `json:"functions"`
	}{SchemaVersion, name, d.Entries}, "", " ")
	return append(b, '\n'), err
}
