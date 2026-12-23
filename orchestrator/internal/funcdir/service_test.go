package funcdir

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	fd "github.com/infantilo/open-media-platform/functiondirectory"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/catalogdist"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
)

const registryDir = "../../../deploy/function-directory"

// Das Schema ist nur Eingabehilfe für Autoren, muss aber dasselbe annehmen wie der Prüfcode.
func TestSchemaAcceptsShippedEntries(t *testing.T) {
	c := jsonschema.NewCompiler()
	sch, err := c.Compile(registryDir + "/schema/function-entry.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(registryDir + "/functions/*.json")
	for _, f := range append(files, registryDir+"/template.json") {
		data, _ := os.ReadFile(f)
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if err := sch.Validate(v); err != nil {
			t.Errorf("%s: %v", f, err)
		}
		v.(map[string]any)["versions"].([]any)[0].(map[string]any)["run"].(map[string]any)["privileged"] = true
		if sch.Validate(v) == nil {
			t.Errorf("%s: Schema nimmt ein unbekanntes Startfeld an", f)
		}
	}
}

// Der Weg über das Verzeichnis startet dasselbe wie der von Hand gepflegte Katalog deploy/mxl-stack/catalog.json.
func TestCatalogEntryMatchesHandwrittenCatalog(t *testing.T) {
	hand, err := launcher.LoadCatalog("../../../deploy/mxl-stack/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	d, err := fd.ReadDir(registryDir, fd.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range d.Entries {
		got := catalogEntry(e, e.Versions[0])
		i := slices.IndexFunc(hand, func(c launcher.CatalogEntry) bool { return c.Type == e.ID })
		if i < 0 {
			t.Fatalf("%s fehlt im Katalog", e.ID)
		}
		want := hand[i]
		if !strings.HasPrefix(got.Image, "localhost/directory/"+e.ID+":") {
			t.Errorf("Image %s", got.Image)
		}
		// Anzeigetexte und Image-Name dürfen abweichen, die Startangaben nicht.
		for _, c := range []*launcher.CatalogEntry{&got, &want} {
			c.Image, c.Description, c.I18n, c.Vendor, c.License, c.ExpectedResources, c.Command = "", "", nil, "", "", "", nil
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", e.ID, got, want)
		}
	}
}

type fakeCatalog struct {
	mu      sync.Mutex
	entries []launcher.CatalogEntry
	inUse   map[string]bool
	fail    error
}

func (f *fakeCatalog) Catalog() []launcher.CatalogEntry {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.entries)
}
func (f *fakeCatalog) ImportCatalogEntry(e launcher.CatalogEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	f.entries = append(f.entries, e)
	return nil
}
func (f *fakeCatalog) ActivateCatalogVersion(typ, version string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.entries {
		if f.entries[i].Type == typ {
			f.entries[i].Superseded = f.entries[i].Version != version
		}
	}
	return nil
}
func (f *fakeCatalog) RemoveCatalogEntry(typ, version string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.inUse[version] {
		return launcher.ErrCatalogTypeInUse
	}
	f.entries = slices.DeleteFunc(f.entries, func(e launcher.CatalogEntry) bool { return e.Type == typ && e.Version == version })
	return nil
}

type fakeImages struct {
	have      map[string]string // Name oder Digest-Adresse → ID
	pulled    []string
	discarded []string
}

func (f *fakeImages) ID(ref string) (string, bool) { id, ok := f.have[ref]; return id, ok }
func (f *fakeImages) Pull(_ context.Context, ref string) error {
	f.pulled = append(f.pulled, ref)
	f.have[ref] = "sha256:id-of-" + ref
	return nil
}
func (f *fakeImages) Load(context.Context, string) error { return errors.New("nicht erwartet") }
func (f *fakeImages) Tag(id, name string) error          { f.have[name] = id; return nil }
func (f *fakeImages) Discard(name, _ string) {
	f.discarded = append(f.discarded, name)
	delete(f.have, name)
}

type fakeDist struct {
	rows []catalogdist.Row
	log  []string
}

func (f *fakeDist) Rows() ([]catalogdist.Row, error) { return f.rows, nil }
func (f *fakeDist) Distribute(_, v string, h []string) error {
	f.log = append(f.log, "distribute "+v+" "+strings.Join(h, ","))
	return nil
}
func (f *fakeDist) Withdraw(_, v string, _ []string) error {
	f.log = append(f.log, "withdraw "+v)
	return nil
}

type env struct {
	s      *Service
	cat    *fakeCatalog
	img    *fakeImages
	dist   *fakeDist
	audits []string
}

func setup(t *testing.T) *env {
	db := dbtest.Open(t)
	if _, err := db.Exec(`DELETE FROM function_directory_sources`); err != nil {
		t.Fatal(err)
	}
	e := &env{cat: &fakeCatalog{inUse: map[string]bool{}}, img: &fakeImages{have: map[string]string{}}, dist: &fakeDist{}}
	e.s = &Service{Store: NewStore(db), Catalog: e.cat, Images: e.img, Dist: e.dist, Arch: "amd64",
		Audit: func(actor, id, action string, _ map[string]any) { e.audits = append(e.audits, actor+" "+id+" "+action) }}
	return e
}

// document baut ein Verzeichnis mit einer Funktion in den genannten Versionen (neueste zuerst).
func document(t *testing.T, change func(*fd.Entry), versions ...string) []byte {
	t.Helper()
	data, err := os.ReadFile(registryDir + "/template.json")
	if err != nil {
		t.Fatal(err)
	}
	var e fd.Entry
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	tmpl := e.Versions[0]
	e.Versions = nil
	for i, v := range versions {
		n := tmpl
		n.Version, n.Image.Digest = v, "sha256:"+strings.Repeat("0", 63)+string(rune('1'+i))
		e.Versions = append(e.Versions, n)
	}
	if change != nil {
		change(&e)
	}
	out, _ := fd.Directory{Entries: []fd.Entry{e}}.Index("Test")
	return out
}

// find liefert den bestätigten Auftrag für eine Version, wie ihn die Oberfläche schickt.
func (e *env) request(t *testing.T, source, version string) (ImportRequest, VersionView) {
	t.Helper()
	v, err := e.s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range v.Entries {
		for _, ver := range en.Versions {
			if en.SourceID == source && ver.Version.Version == version {
				return ImportRequest{SourceID: source, ID: en.ID, Version: version, Fingerprint: ver.Fingerprint, Permissions: ver.Permissions}, ver
			}
		}
	}
	t.Fatalf("Version %s nicht gefunden", version)
	return ImportRequest{}, VersionView{}
}

func (e *env) finish(t *testing.T, j Job) Job {
	t.Helper()
	for range 4000 {
		v, err := e.s.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range v.Jobs {
			if x.ID == j.ID && x.Finished != nil {
				return x
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("Import wurde nicht fertig")
	return j
}

func (e *env) install(t *testing.T, source, version string) Job {
	t.Helper()
	req, _ := e.request(t, source, version)
	j, err := e.s.Import("chef", req)
	if err != nil {
		t.Fatal(err)
	}
	if j = e.finish(t, j); j.State != "done" {
		t.Fatalf("%+v", j)
	}
	return j
}

func TestImportNeedsExactConfirmation(t *testing.T) {
	e := setup(t)
	src, err := e.s.AddFile("chef", "Datei", document(t, nil, "1.0.0"), true)
	if err != nil {
		t.Fatal(err)
	}
	good, view := e.request(t, src.ID, "1.0.0")
	if view.Blocked != "" || !slices.Contains(view.Permissions, fd.PermHostNetwork) {
		t.Fatalf("%+v", view)
	}
	less := good
	less.Permissions = slices.DeleteFunc(slices.Clone(good.Permissions), func(p string) bool { return p == fd.PermHostNetwork })
	if _, err := e.s.Import("chef", less); !errors.Is(err, ErrApproval) {
		t.Errorf("fehlende Bestätigung des Host-Netzes: %v", err)
	}
	stale := good
	stale.Fingerprint = "x"
	if _, err := e.s.Import("chef", stale); !errors.Is(err, ErrChanged) {
		t.Errorf("geänderter Eintrag: %v", err)
	}
	if len(e.img.pulled) != 0 || len(e.cat.entries) != 0 {
		t.Fatal("abgelehnter Auftrag hatte Wirkung")
	}
	e.install(t, src.ID, "1.0.0")
	got := e.cat.entries[0]
	if len(e.img.pulled) != 1 || !strings.Contains(e.img.pulled[0], "@sha256:") {
		t.Errorf("Image muss per Digest geholt werden: %v", e.img.pulled)
	}
	if got.Directory == nil || got.Directory.ImportedBy != "chef" || got.Directory.ImageRef != view.ImageRef || !got.Foreign {
		t.Errorf("%+v", got)
	}
	if _, v := e.request(t, src.ID, "1.0.0"); v.Blocked != "active" {
		t.Errorf("schon importiert, aber %q", v.Blocked)
	}
	if want := []string{"chef my-function import-started", "chef my-function imported"}; !reflect.DeepEqual(e.audits[1:], want) {
		t.Errorf("Audit %v", e.audits)
	}
}

func TestFailedImportCleansUp(t *testing.T) {
	e := setup(t)
	src, _ := e.s.AddFile("chef", "", document(t, nil, "1.0.0"), true)
	e.cat.fail = errors.New("Aufnahmeprüfung gescheitert")
	req, _ := e.request(t, src.ID, "1.0.0")
	j, err := e.s.Import("chef", req)
	if err != nil {
		t.Fatal(err)
	}
	if j = e.finish(t, j); j.State != "failed" || j.Error == "" || len(e.img.discarded) != 1 {
		t.Fatalf("%+v %v", j, e.img.discarded)
	}
	e.cat.fail = nil
	e.install(t, src.ID, "1.0.0") // danach wieder möglich
}

func TestUpdateReplacesAndKeepsUsedVersion(t *testing.T) {
	e := setup(t)
	src, _ := e.s.AddFile("chef", "", document(t, nil, "2.0.0", "1.0.0"), true)
	e.install(t, src.ID, "1.0.0")
	e.dist.rows = []catalogdist.Row{{Type: "my-function", Version: "1.0.0", HostID: "h1", Desired: catalogdist.DesiredPresent}}
	if v, _ := e.s.Snapshot(); v.Entries[0].Update != "2.0.0" {
		t.Fatalf("Update nicht angeboten: %+v", v.Entries[0])
	}
	e.cat.inUse["1.0.0"] = true
	if j := e.install(t, src.ID, "2.0.0"); j.Note != "old-version-in-use" {
		t.Errorf("%+v", j)
	}
	if len(e.cat.entries) != 2 || !e.cat.entries[0].Superseded || e.cat.entries[1].Superseded {
		t.Fatalf("%+v", e.cat.entries)
	}
	if !reflect.DeepEqual(e.dist.log, []string{"distribute 2.0.0 h1"}) {
		t.Errorf("%v", e.dist.log)
	}
	// Zurück auf die noch vorhandene alte Version: ohne erneutes Laden, die neue wird entfernt.
	e.install(t, src.ID, "1.0.0")
	if len(e.img.pulled) != 2 || len(e.cat.entries) != 1 || e.cat.entries[0].Version != "1.0.0" || e.cat.entries[0].Superseded {
		t.Fatalf("%v %+v", e.img.pulled, e.cat.entries)
	}
}

// Eine zweite Quelle mit derselben Kennung darf eine installierte Funktion nicht unbemerkt ersetzen.
func TestOtherSourceNeedsExtraConfirmation(t *testing.T) {
	e := setup(t)
	a, _ := e.s.AddFile("chef", "A", document(t, nil, "1.0.0"), true)
	b, _ := e.s.AddFile("chef", "B", document(t, nil, "9.0.0"), true)
	e.install(t, a.ID, "1.0.0")
	req, v := e.request(t, b.ID, "9.0.0")
	if !slices.Contains(v.Permissions, PermSourceChange) {
		t.Fatalf("%v", v.Permissions)
	}
	req.Permissions = slices.DeleteFunc(slices.Clone(req.Permissions), func(p string) bool { return p == PermSourceChange })
	if _, err := e.s.Import("chef", req); !errors.Is(err, ErrApproval) {
		t.Errorf("%v", err)
	}
	if s, _ := e.s.Snapshot(); !s.Entries[0].Duplicate {
		t.Error("doppelte Kennung nicht gemeldet")
	}
}

// Eine noch vorhandene abgelöste Version gilt nur wieder, wenn sie genau so startet wie bestätigt; aus anderer Quelle gar nicht.
func TestReinstateOnlyWhatWasConfirmed(t *testing.T) {
	e := setup(t)
	a, _ := e.s.AddFile("chef", "A", document(t, nil, "2.0.0", "1.0.0"), true)
	b, _ := e.s.AddFile("chef", "B", document(t, func(en *fd.Entry) { en.Versions[0].Image.Digest = "sha256:" + strings.Repeat("f", 64) }, "1.0.0"), true)
	e.install(t, a.ID, "1.0.0")
	e.cat.inUse["1.0.0"] = true
	e.install(t, a.ID, "2.0.0")
	req, _ := e.request(t, b.ID, "1.0.0")
	if _, err := e.s.Import("chef", req); !errors.Is(err, ErrRefused) {
		t.Errorf("andere Quelle: %v", err)
	}
	e.cat.mu.Lock()
	e.cat.entries[0].Env = map[string]string{"ALT": "1"}
	e.cat.mu.Unlock()
	req, _ = e.request(t, a.ID, "1.0.0")
	j, err := e.s.Import("chef", req)
	if err != nil {
		t.Fatal(err)
	}
	if j = e.finish(t, j); j.State != "failed" || !e.cat.Catalog()[0].Superseded {
		t.Fatalf("%+v", j)
	}
}

func TestBlockedVersions(t *testing.T) {
	e := setup(t)
	src, _ := e.s.AddFile("chef", "", document(t, func(en *fd.Entry) {
		en.Versions[0].Withdrawn = fd.Text{"en": "broken"}
		en.Versions[1].Image.Arch = []string{"arm64"}
	}, "3.0.0", "2.0.0", "1.0.0"), true)
	for version, want := range map[string]string{"3.0.0": "withdrawn", "2.0.0": "arch", "1.0.0": ""} {
		req, v := e.request(t, src.ID, version)
		if v.Blocked != want {
			t.Errorf("%s: %q, erwartet %q", version, v.Blocked, want)
		}
		if _, err := e.s.Import("chef", req); want != "" && !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v", version, err)
		}
	}
	for range 200 { // laufenden Import abwarten
		if v, _ := e.s.Snapshot(); v.Jobs[0].Finished != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.cat.entries = []launcher.CatalogEntry{{Type: "my-function", Runner: "process", Command: []string{"x"}}}
	if _, v := e.request(t, src.ID, "1.0.0"); v.Blocked != "static" {
		t.Errorf("%q", v.Blocked)
	}
}

func TestFixedSourcesFromEnvironment(t *testing.T) {
	e := setup(t)
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "index.json"), document(t, nil, "1.0.0"), 0o644)
	if err := e.s.SyncFixed("https://directory.example/index.json, http://unsicher.example/x, " + dir); err != nil {
		t.Fatal(err)
	}
	v, _ := e.s.Snapshot()
	if len(v.Sources) != 2 || len(v.Entries) != 1 {
		t.Fatalf("%+v", v.Sources)
	}
	for _, s := range v.Sources {
		if s.Kind == KindURL && s.FetchedAt != nil {
			t.Error("Adresse wurde beim Start abgerufen")
		}
		if err := e.s.Remove("chef", s.ID); !errors.Is(err, ErrFixedSource) {
			t.Errorf("%v", err)
		}
	}
	if err := e.s.SyncFixed(""); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.s.Snapshot(); len(v.Sources) != 0 {
		t.Errorf("%+v", v.Sources)
	}
}
