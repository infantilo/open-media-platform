// Package funcdir bindet das Verzeichnis fremder Medienfunktionen an (UMSETZUNG.md Kap. 111, ARCHITECTURE.md §36): Quellen
// verwalten, Einträge anzeigen, importieren und aktualisieren. Format und Prüfregeln stehen im Modul functiondirectory.
//
// Grundsätze:
//   - Nichts geschieht von selbst. Quellen werden nur auf Knopfdruck geladen, importiert wird nur nach Bestätigung durch einen
//     Administrator.
//   - Bestätigt wird genau das Gezeigte: der Auftrag trägt den Fingerabdruck des Eintrags und die Liste der Rechte. Weicht
//     eines davon vom aktuellen Stand ab, wird er abgelehnt.
//   - Das Image wird nur über seinen Digest geholt und danach unter einem lokalen Namen geführt. Der Name ist nötig, weil ein
//     Digest `podman save`/`load` (Verteilung auf Hosts, Offline-Archiv) nicht übersteht.
package funcdir

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	fd "github.com/infantilo/open-media-platform/functiondirectory"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/catalogdist"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
)

// PermSourceChange bestätigt, dass eine Funktion aus anderer Herkunft (von Hand importiert, andere Quelle) ersetzt wird.
const PermSourceChange = "source-change"

// Fehler.
var (
	ErrUnknownSource = errors.New("unknown source")
	ErrUnknownEntry  = errors.New("the source has no such function or version")
	ErrFixedSource   = errors.New("this source is set in OMP_FUNCTION_DIRECTORIES and cannot be changed here")
	ErrChanged       = errors.New("the entry has changed since it was shown; reload and check it again")
	ErrApproval      = errors.New("the confirmed permissions do not match what the function asks for")
	ErrBusy          = errors.New("another import is still running")
	// ErrRefused: aus sachlichem Grund nicht möglich; der Text nennt ihn.
	ErrRefused = errors.New("not possible")
)

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, a...))
}

// Catalog ist die benötigte Teilmenge von *launcher.Launcher.
type Catalog interface {
	Catalog() []launcher.CatalogEntry
	ImportCatalogEntry(launcher.CatalogEntry) error
	ActivateCatalogVersion(nodeType, version string) error
	RemoveCatalogEntry(nodeType, version string) error
}

// Distributor ist die benötigte Teilmenge von *catalogdist.Service (optional).
type Distributor interface {
	Rows() ([]catalogdist.Row, error)
	Distribute(typ, version string, hostIDs []string) error
	Withdraw(typ, version string, hostIDs []string) error
}

// Images sind die Podman-Handgriffe (Tests setzen eine Attrappe).
type Images interface {
	ID(ref string) (string, bool)
	Pull(ctx context.Context, ref string) error
	Load(ctx context.Context, archive string) error
	Tag(imageID, name string) error
	// Discard entfernt den lokalen Namen und, falls danach namenlos, das Image.
	Discard(name, imageID string)
}

// Audit protokolliert eine Aktion.
type Audit func(actor, objectID, action string, details map[string]any)

// Service verwaltet Quellen und Importe.
type Service struct {
	Store   *Store
	Catalog Catalog
	Dist    Distributor
	Images  Images
	Audit   Audit
	// Arch: Architektur dieses Rechners (Standard runtime.GOARCH).
	Arch string

	mu     sync.Mutex
	parsed map[string]parsedDoc
	jobs   []*Job // neueste zuerst
	busy   bool
}

type parsedDoc struct {
	sum [sha256.Size]byte
	o   fd.Options
	d   fd.Directory
	err error
}

// Job ist ein laufender oder abgeschlossener Import.
type Job struct {
	ID       string     `json:"id"`
	Function string     `json:"function"`
	Name     string     `json:"name"`
	Version  string     `json:"version"`
	State    string     `json:"state"` // image | check | done | failed
	Error    string     `json:"error,omitempty"`
	Note     string     `json:"note,omitempty"` // old-version-in-use
	Started  time.Time  `json:"started"`
	Finished *time.Time `json:"finished,omitempty"`
}

func (s *Service) arch() string {
	if s.Arch != "" {
		return s.Arch
	}
	return runtime.GOARCH
}

func (s *Service) audit(actor, objectID, action string, details map[string]any) {
	if s.Audit != nil {
		s.Audit(actor, objectID, action, details)
	}
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// SyncFixed gleicht die Quellen aus OMP_FUNCTION_DIRECTORIES ab: durch Komma getrennte Adressen (https://…) oder absolute
// Ordner; `internal+` davor kennzeichnet eine Quelle im eigenen Netz. Ordner werden sofort gelesen, Adressen nicht.
func (s *Service) SyncFixed(env string) error {
	want := map[string]Source{}
	for _, raw := range strings.Split(env, ",") {
		loc, internal := strings.CutPrefix(strings.TrimSpace(raw), "internal+")
		if loc == "" {
			continue
		}
		src := Source{Kind: KindURL, Location: loc, Internal: internal, Fixed: true}
		if filepath.IsAbs(loc) {
			src.Kind, src.Location = KindDir, filepath.Clean(loc)
		} else if _, err := checkSourceURL(loc, internal); err != nil {
			slog.Warn("funcdir: entry in OMP_FUNCTION_DIRECTORIES ignored", "entry", loc, "error", err)
			continue
		}
		sum := sha256.Sum256([]byte(src.Location))
		src.ID, src.Name = "env-"+hex.EncodeToString(sum[:6]), src.Location
		want[src.ID] = src
	}
	have, err := s.Store.List()
	if err != nil {
		return err
	}
	for _, h := range have {
		if _, ok := want[h.ID]; h.Fixed && !ok {
			if err := s.Store.Delete(h.ID); err != nil {
				return err
			}
		}
	}
	for _, src := range want {
		if err := s.Store.Put(src); err != nil {
			return err
		}
		if src.Kind == KindDir {
			if err := s.Refresh(context.Background(), src.ID); err != nil {
				slog.Warn("funcdir: folder not readable", "folder", src.Location, "error", err)
			}
		}
	}
	return nil
}

// AddURL legt eine Adresse an und lädt sie. Lässt sie sich nicht lesen, wird sie nicht angelegt.
func (s *Service) AddURL(ctx context.Context, actor, name, location string, internal bool) (Source, error) {
	location = strings.TrimSpace(location)
	if _, err := checkSourceURL(location, internal); err != nil {
		return Source{}, refuse("%v", err)
	}
	have, err := s.Store.List()
	if err != nil {
		return Source{}, err
	}
	for _, h := range have {
		if h.Location == location {
			return Source{}, refuse("this source already exists")
		}
	}
	data, err := fetch(ctx, location, internal)
	if err != nil {
		return Source{}, refuse("%v", err)
	}
	return s.add(actor, Source{Kind: KindURL, Name: name, Location: location, Internal: internal}, data)
}

// AddFile nimmt eine über den Browser geladene Datei auf (Betrieb ohne Netz).
func (s *Service) AddFile(actor, name string, data []byte, internal bool) (Source, error) {
	return s.add(actor, Source{Kind: KindFile, Name: name, Internal: internal}, data)
}

func (s *Service) add(actor string, src Source, data []byte) (Source, error) {
	d, err := fd.Parse(data, fd.Options{Internal: src.Internal})
	if err != nil {
		return Source{}, refuse("%v", err)
	}
	if src.Name = strings.TrimSpace(src.Name); src.Name == "" {
		src.Name = d.Name
	}
	if r := []rune(src.Name); len(r) > 80 {
		src.Name = string(r[:80])
	}
	src.ID = newID()
	if err := s.Store.Put(src); err != nil {
		return Source{}, err
	}
	if err := s.Store.SetDocument(src.ID, string(data)); err != nil {
		return Source{}, err
	}
	s.audit(actor, src.ID, "source-added", map[string]any{"kind": src.Kind, "name": src.Name, "location": src.Location, "internal": src.Internal})
	return s.Store.Get(src.ID)
}

// Remove entfernt eine Quelle. Bereits importierte Funktionen bleiben.
func (s *Service) Remove(actor, id string) error {
	src, err := s.Store.Get(id)
	if err != nil {
		return err
	}
	if src.Fixed {
		return ErrFixedSource
	}
	if err := s.Store.Delete(id); err != nil {
		return err
	}
	s.audit(actor, id, "source-removed", map[string]any{"name": src.Name, "location": src.Location})
	return nil
}

// Refresh lädt eine Quelle neu. Ein Fehlschlag lässt den letzten guten Stand stehen.
func (s *Service) Refresh(ctx context.Context, id string) error {
	src, err := s.Store.Get(id)
	if err != nil {
		return err
	}
	o := fd.Options{Internal: src.Internal}
	var data []byte
	switch src.Kind {
	case KindURL:
		if data, err = fetch(ctx, src.Location, src.Internal); err == nil {
			_, err = fd.Parse(data, o)
		}
	case KindDir:
		var d fd.Directory
		if d, err = fd.ReadDir(src.Location, o); err == nil {
			for _, p := range d.Problems {
				slog.Warn("funcdir: entry ignored", "folder", src.Location, "entry", p.Where, "error", p.Error)
			}
			data, err = d.Index("local folder")
		}
	default:
		return refuse("a loaded file has no address; load the new file instead")
	}
	if err != nil {
		if e := s.Store.SetError(id, err.Error()); e != nil {
			return e
		}
		return refuse("%v", err)
	}
	return s.Store.SetDocument(id, string(data))
}

func (s *Service) parse(src Source) (fd.Directory, error) {
	if src.document == "" {
		return fd.Directory{}, nil
	}
	sum, o := sha256.Sum256([]byte(src.document)), fd.Options{Internal: src.Internal}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.parsed[src.ID]; ok && p.sum == sum && p.o == o {
		return p.d, p.err
	}
	d, err := fd.Parse([]byte(src.document), o)
	if s.parsed == nil {
		s.parsed = map[string]parsedDoc{}
	}
	s.parsed[src.ID] = parsedDoc{sum, o, d, err}
	return d, err
}

// SourceView ist eine Quelle samt Lesefehlern.
type SourceView struct {
	Source
	Functions int          `json:"functions"`
	Problems  []fd.Problem `json:"problems"`
}

// VersionView ergänzt eine Version um das, was der Orchestrator dazu sagt.
type VersionView struct {
	fd.Version
	ImageRef    string   `json:"imageRef"`
	Permissions []string `json:"permissions"` // genau diese Liste muss der Auftrag bestätigen
	Fingerprint string   `json:"fingerprint"`
	// Blocked: Grund, warum diese Version hier nicht importierbar ist (withdrawn | arch | static | active), leer = importierbar.
	Blocked string `json:"blocked,omitempty"`
	// NeedsNewer: laut Autor braucht die Version ein neueres OMP. Nur ein Hinweis.
	NeedsNewer bool `json:"needsNewer,omitempty"`
}

// Installed ist eine bereits importierte Version dieser Funktion.
type Installed struct {
	Version    string `json:"version"`
	Superseded bool   `json:"superseded,omitempty"`
	// Origin: same (aus dieser Quelle) | other (andere Quelle) | manual (von Hand importiert).
	Origin string `json:"origin"`
	// Permissions: beim Import bestätigte Rechte (leer bei Import von Hand).
	Permissions []string `json:"permissions,omitempty"`
	// Changed: das Verzeichnis nennt unter derselben Versionsnummer inzwischen ein anderes Image.
	Changed bool `json:"changed,omitempty"`
	// Withdrawn: der Autor hat diese Version zurückgezogen.
	Withdrawn fd.Text `json:"withdrawn,omitempty"`
}

// EntryView ist eine Funktion in der Übersicht.
type EntryView struct {
	SourceID string `json:"sourceId"`
	fd.Entry
	Versions  []VersionView `json:"versions"`
	Installed []Installed   `json:"installed"`
	// Update: neuere importierbare Version als die geltende, leer = keine.
	Update string `json:"update,omitempty"`
	// Duplicate: dieselbe Kennung steht auch in einer anderen Quelle.
	Duplicate bool `json:"duplicate,omitempty"`
}

// View ist die gesamte Übersicht.
type View struct {
	Sources []SourceView `json:"sources"`
	Entries []EntryView  `json:"entries"`
	Jobs    []Job        `json:"jobs"`
	Arch    string       `json:"arch"`
}

// Release ist der Stand dieses OMP (z. B. "v0.13.0+90"), gesetzt in main.go.
var Release = ""

func needsNewer(min string) bool {
	rel, _, _ := strings.Cut(Release, "+")
	return rel != "" && fd.CompareVersions(rel, min) < 0
}

// Snapshot liefert die Übersicht.
func (s *Service) Snapshot() (View, error) {
	srcs, err := s.Store.List()
	if err != nil {
		return View{}, err
	}
	v := View{Sources: []SourceView{}, Entries: []EntryView{}, Jobs: []Job{}, Arch: s.arch()}
	catalog, count := s.Catalog.Catalog(), map[string]int{}
	for _, src := range srcs {
		d, err := s.parse(src)
		sv := SourceView{Source: src, Functions: len(d.Entries), Problems: d.Problems}
		if err != nil && sv.Error == "" {
			sv.Error = err.Error()
		}
		if sv.Problems == nil {
			sv.Problems = []fd.Problem{}
		}
		v.Sources = append(v.Sources, sv)
		for _, e := range d.Entries {
			count[e.ID]++
			v.Entries = append(v.Entries, s.view(src, e, catalog))
		}
	}
	for i := range v.Entries {
		v.Entries[i].Duplicate = count[v.Entries[i].ID] > 1
	}
	s.mu.Lock()
	for _, j := range s.jobs {
		v.Jobs = append(v.Jobs, *j)
	}
	s.mu.Unlock()
	return v, nil
}

func (s *Service) view(src Source, e fd.Entry, catalog []launcher.CatalogEntry) EntryView {
	out := EntryView{SourceID: src.ID, Entry: e, Versions: []VersionView{}, Installed: []Installed{}}
	static, active, changesSource := false, "", false
	for _, c := range catalog {
		if c.Type != e.ID {
			continue
		}
		if c.Image == "" || c.Runner != "podman" {
			static = true
			continue
		}
		in := Installed{Version: c.Version, Superseded: c.Superseded, Origin: "manual"}
		dv, known := e.Find(c.Version)
		if d := c.Directory; d != nil {
			in.Origin = "other"
			if d.SourceID == src.ID {
				in.Origin = "same"
			}
			in.Permissions = d.Permissions
			in.Changed = known && d.ImageRef != dv.Image.Ref()
		}
		if known {
			in.Withdrawn = dv.Withdrawn
		}
		if !c.Superseded {
			active = c.Version
		}
		changesSource = changesSource || in.Origin != "same"
		out.Installed = append(out.Installed, in)
	}
	for _, v := range e.Versions {
		vv := VersionView{Version: v, ImageRef: v.Image.Ref(), Permissions: v.Run.Permissions(), Fingerprint: e.Fingerprint(v), NeedsNewer: needsNewer(v.OMP.MinVersion)}
		if changesSource {
			vv.Permissions = append(vv.Permissions, PermSourceChange)
		}
		switch {
		case static:
			vv.Blocked = "static"
		case slices.ContainsFunc(out.Installed, func(i Installed) bool {
			return i.Version == v.Version && (!i.Superseded || i.Origin != "same" || i.Changed)
		}):
			vv.Blocked = "active"
		case len(v.Withdrawn) > 0:
			vv.Blocked = "withdrawn"
		case !slices.Contains(v.Image.Arch, s.arch()):
			vv.Blocked = "arch"
		}
		if out.Update == "" && active != "" && vv.Blocked == "" && fd.CompareVersions(v.Version, active) > 0 {
			out.Update = v.Version
		}
		out.Versions = append(out.Versions, vv)
	}
	return out
}

// ImportRequest ist der bestätigte Auftrag.
type ImportRequest struct {
	SourceID    string   `json:"sourceId"`
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Fingerprint string   `json:"fingerprint"`
	Permissions []string `json:"permissions"`
}

// Import prüft den Auftrag und startet ihn im Hintergrund (das Image kann groß sein).
func (s *Service) Import(actor string, req ImportRequest) (Job, error) {
	src, err := s.Store.Get(req.SourceID)
	if err != nil {
		return Job{}, err
	}
	d, err := s.parse(src)
	if err != nil {
		return Job{}, refuse("%v", err)
	}
	i := slices.IndexFunc(d.Entries, func(e fd.Entry) bool { return e.ID == req.ID })
	if i < 0 {
		return Job{}, ErrUnknownEntry
	}
	e := d.Entries[i]
	ev := s.view(src, e, s.Catalog.Catalog())
	i = slices.IndexFunc(ev.Versions, func(v VersionView) bool { return v.Version.Version == req.Version })
	if i < 0 {
		return Job{}, ErrUnknownEntry
	}
	v := ev.Versions[i]
	if v.Fingerprint != req.Fingerprint {
		return Job{}, ErrChanged
	}
	switch v.Blocked {
	case "":
	case "withdrawn":
		return Job{}, refuse("the author has withdrawn this version")
	case "arch":
		return Job{}, refuse("there is no image for this machine (%s)", s.arch())
	case "static":
		return Job{}, refuse("the type %s belongs to the catalog file of this installation", e.ID)
	default:
		return Job{}, refuse("this version is already in the catalog")
	}
	got, want := slices.Clone(req.Permissions), slices.Clone(v.Permissions)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		return Job{}, ErrApproval
	}

	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return Job{}, ErrBusy
	}
	s.busy = true
	job := &Job{ID: newID(), Function: e.ID, Name: e.Name, Version: req.Version, State: "image", Started: time.Now()}
	s.jobs = append([]*Job{job}, s.jobs...)
	if len(s.jobs) > 10 {
		s.jobs = s.jobs[:10]
	}
	first := *job
	s.mu.Unlock()
	details := map[string]any{"version": req.Version, "image": v.ImageRef, "source": src.Name, "sourceLocation": src.Location, "permissions": want}
	s.audit(actor, e.ID, "import-started", details)
	go s.run(job, actor, src, e, v.Version, details)
	return first, nil
}

func (s *Service) setJob(j *Job, f func(*Job)) {
	s.mu.Lock()
	f(j)
	s.mu.Unlock()
}

func (s *Service) run(job *Job, actor string, src Source, e fd.Entry, v fd.Version, details map[string]any) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()
	note, err := "", errors.New("internal error")
	defer func() {
		if r := recover(); r != nil {
			slog.Error("funcdir: import crashed", "function", e.ID, "panic", r)
			err = errors.New("internal error")
		}
		if err != nil {
			details["error"] = err.Error()
			s.audit(actor, e.ID, "import-failed", details)
		} else {
			s.audit(actor, e.ID, "imported", details)
		}
		now := time.Now()
		s.setJob(job, func(j *Job) {
			j.Finished, j.State, j.Note = &now, "done", note
			if err != nil {
				j.State, j.Error = "failed", err.Error()
			}
			s.busy = false
		})
	}()
	note, err = s.install(ctx, job, actor, src, e, v)
}

func (s *Service) install(ctx context.Context, job *Job, actor string, src Source, e fd.Entry, v fd.Version) (note string, err error) {
	cat := s.Catalog.Catalog()
	i := slices.IndexFunc(cat, func(c launcher.CatalogEntry) bool { return c.Type == e.ID && c.Version == v.Version })
	if i >= 0 { // abgelöste, noch vorhandene Version wieder in Kraft setzen, aber nur, wenn sie das Bestätigte ist
		if !sameStart(cat[i], catalogEntry(e, v)) {
			return "", errors.New("this version number is still in the node catalog with a different image or different start settings; remove it there first")
		}
	} else {
		id, err := s.obtain(ctx, src, v)
		if err != nil {
			return "", err
		}
		s.setJob(job, func(j *Job) { j.State = "check" })
		entry := catalogEntry(e, v)
		entry.Directory = &launcher.DirectoryOrigin{SourceID: src.ID, Source: src.Name, ImageRef: v.Image.Ref(), ImageID: id,
			Permissions: v.Run.Permissions(), ImportedBy: actor, ImportedAt: time.Now().UTC()}
		if err := s.Images.Tag(id, entry.Image); err != nil {
			return "", err
		}
		if err := s.Catalog.ImportCatalogEntry(entry); err != nil {
			s.Images.Discard(entry.Image, id)
			return "", err
		}
	}
	if err := s.Catalog.ActivateCatalogVersion(e.ID, v.Version); err != nil {
		return "", err
	}
	return s.retireOthers(e.ID, v.Version), nil
}

// sameStart: starten beide Einträge dasselbe? Anzeigetexte und Herkunft zählen nicht.
func sameStart(a, b launcher.CatalogEntry) bool {
	for _, c := range []*launcher.CatalogEntry{&a, &b} {
		c.Label, c.Description, c.I18n, c.Vendor, c.License, c.ExpectedResources = "", "", nil, "", "", ""
		c.Directory, c.Superseded = nil, false
	}
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}

// retireOthers verteilt die neue Version auf die Hosts der alten und entfernt alte Versionen, soweit keine Instanz sie benutzt.
func (s *Service) retireOthers(typ, version string) (note string) {
	var old []string
	for _, c := range s.Catalog.Catalog() {
		if c.Type == typ && c.Version != version {
			old = append(old, c.Version)
		}
	}
	if len(old) == 0 {
		return ""
	}
	if s.Dist != nil {
		rows, err := s.Dist.Rows()
		var hosts []string
		for _, r := range rows {
			if r.Type == typ && slices.Contains(old, r.Version) && r.Desired == catalogdist.DesiredPresent && !slices.Contains(hosts, r.HostID) {
				hosts = append(hosts, r.HostID)
			}
		}
		if err == nil && len(hosts) > 0 {
			err = s.Dist.Distribute(typ, version, hosts)
		}
		if err != nil {
			slog.Warn("funcdir: new version not scheduled for the hosts", "type", typ, "version", version, "error", err)
			note = "hosts-failed"
		}
	}
	for _, o := range old {
		err := s.Catalog.RemoveCatalogEntry(typ, o)
		if errors.Is(err, launcher.ErrCatalogTypeInUse) {
			note = "old-version-in-use"
			continue
		}
		if err != nil {
			slog.Warn("funcdir: old version not removed cleanly", "type", typ, "version", o, "error", err)
		}
		if s.Dist != nil {
			if err := s.Dist.Withdraw(typ, o, nil); err != nil {
				slog.Warn("funcdir: old version not withdrawn from the hosts", "type", typ, "version", o, "error", err)
			}
		}
	}
	return note
}

// obtain sorgt dafür, dass das Image lokal vorhanden ist, und liefert seine ID.
func (s *Service) obtain(ctx context.Context, src Source, v fd.Version) (string, error) {
	ref := v.Image.Ref()
	if id, ok := s.Images.ID(ref); ok {
		return id, nil
	}
	if src.Kind == KindDir {
		o, ok, err := fd.FindOffline(src.Location, v.Image, s.arch())
		if err != nil {
			return "", err
		}
		if ok {
			path, id, err := fd.VerifyArchive(src.Location, v.Image, o)
			if err != nil {
				return "", err
			}
			if _, have := s.Images.ID(id); !have {
				if err := s.Images.Load(ctx, path); err != nil {
					return "", err
				}
			}
			if got, have := s.Images.ID(id); !have || got != id {
				return "", errors.New("the loaded image is not the listed one")
			}
			return id, nil
		}
	}
	if !src.Internal {
		if err := checkImageHost(ctx, v.Image); err != nil {
			return "", err
		}
	}
	if err := s.Images.Pull(ctx, ref); err != nil {
		return "", err
	}
	id, ok := s.Images.ID(ref)
	if !ok {
		return "", errors.New("the image is not available after the download")
	}
	return id, nil
}

// LocalImage ist der lokale Name eines Images aus dem Verzeichnis.
func LocalImage(id string, v fd.Version) string {
	return "localhost/directory/" + id + ":" + v.Version[:min(len(v.Version), 64)] + "-" + strings.TrimPrefix(v.Image.Digest, "sha256:")[:12]
}

// catalogEntry übersetzt einen Verzeichniseintrag in einen Katalogeintrag. Nur hier entsteht, was gestartet wird.
func catalogEntry(e fd.Entry, v fd.Version) launcher.CatalogEntry {
	pick := func(t fd.Text, lang string) string {
		if s := t[lang]; s != "" {
			return s
		}
		return t["en"]
	}
	desc := e.Description
	if len(desc) == 0 {
		desc = e.Summary
	}
	r := v.Run
	c := launcher.CatalogEntry{
		Type: e.ID, Version: v.Version, SoftwareVersion: v.Version, Vendor: e.Author.Name + " (" + e.Project.Name + ")", License: e.Licenses.Function,
		Label: e.Name, Runner: "podman", Image: LocalImage(e.ID, v), Command: r.Command, Env: r.Env,
		Description: pick(desc, "de"), ExpectedResources: pick(r.ExpectedResources, "de"),
		I18n:      map[string]launcher.CatalogText{},
		MxlAccess: r.MxlAccess, MxlMountPath: r.MxlMountPath, HostNetwork: r.HostNetwork, ExtraPort: r.ExtraPort, KeepID: r.KeepID,
		GPU: r.GPU, DataDir: r.DataDir, MediaRead: r.MediaRead, HostBound: r.HostBound, MediaKind: r.MediaKind,
		Foreign: r.Contract == fd.ContractNMOS, ForeignState: r.StateAPI,
	}
	if e.Licenses.Image != e.Licenses.Function {
		c.License += " (Image " + e.Licenses.Image + ")"
	}
	if c.Env == nil {
		c.Env = map[string]string{}
	}
	for lang := range desc {
		if lang != "de" {
			c.I18n[lang] = launcher.CatalogText{Description: desc[lang], ExpectedResources: pick(r.ExpectedResources, lang)}
		}
	}
	if n := r.Network; n != nil {
		c.Network = &launcher.CatalogNetwork{Direction: n.Direction, Kind: "fixed", Mbps: n.Mbps, Estimated: true}
	}
	return c
}
