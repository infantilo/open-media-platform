package launcher

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/gpu"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
	"github.com/infantilo/openmediaplatform/podmanrun"
)

// recordingPublisher sammelt Broadcast()-Aufrufe statt sie an echte SSE-
// Clients zu senden — Stand-in für den *sse.Hub in Tests.
type recordingPublisher struct {
	mu     sync.Mutex
	events []sse.Event
}

func (p *recordingPublisher) Broadcast(e sse.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, e)
}

func (p *recordingPublisher) snapshot() []sse.Event {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]sse.Event{}, p.events...)
}

// fakeInstanceStore ist ein In-Memory-Test-Double für instanceStore
// (S4, docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) — für Tests, denen es
// nicht um die Postgres-Persistenz selbst geht (die hat store_test.go
// gegen eine echte Datenbank), gleiches Muster wie workflows_test.go's
// fakeStore. Eine Instanz kann über zwei Launcher hinweg geteilt werden
// (newFakeInstanceStore() einmal aufrufen, an beide New()-Aufrufe
// übergeben), um einen Orchestrator-Neustart zu simulieren, ohne eine
// echte Datenbank zu brauchen.
type fakeInstanceStore struct {
	mu   sync.Mutex
	data map[string]Instance
}

func newFakeInstanceStore() *fakeInstanceStore {
	return &fakeInstanceStore{data: map[string]Instance{}}
}

func (s *fakeInstanceStore) Put(inst Instance) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[inst.ID] = inst
	return nil
}

func (s *fakeInstanceStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, id)
	return nil
}

func (s *fakeInstanceStore) List() ([]Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Instance, 0, len(s.data))
	for _, inst := range s.data {
		out = append(out, inst)
	}
	return out, nil
}

// sleepyCatalog startet einen echten, kurzlebigen Subprozess, der lang
// genug lebt, um in Tests beobachtet zu werden — os/exec lässt sich
// nicht sinnvoll ohne echten Subprozess testen (kein Interface-Seam im
// Standardpaket). `sleep` direkt (kein Shell-Wrapper): terminiert per
// Default-Disposition sofort auf SIGTERM, kein Risiko verwaister
// Hintergrund-Kindprozesse wie bei einem "cmd & wait"-Shell-Muster.
func sleepyCatalog() []CatalogEntry {
	return []CatalogEntry{{
		Type:    "sleepy",
		Label:   "Sleepy",
		Runner:  "process",
		Command: []string{"sleep", "30"},
		Env:     map[string]string{},
	}}
}

// stubbornCatalog ignoriert SIGTERM, damit der SIGKILL-Fallback in
// Stop() getestet werden kann. `trap ” TERM` setzt die Disposition auf
// SIG_IGN, die laut POSIX über `exec` hinweg erhalten bleibt — `exec
// sleep 30` ersetzt den Shell-Prozess durch `sleep` selbst (gleiche PID,
// kein separater Hintergrund-Kindprozess).
func stubbornCatalog() []CatalogEntry {
	return []CatalogEntry{{
		Type:    "stubborn",
		Label:   "Stubborn",
		Runner:  "process",
		Command: []string{"/bin/sh", "-c", "trap '' TERM; exec sleep 30"},
		Env:     map[string]string{},
	}}
}

// disableAutoRestart schaltet K7-Teil-1s automatischen Neustart für die
// Dauer eines Tests ab (maxCrashRestarts=0 löst die Crash-Loop-Bremse
// bereits beim ersten unerwarteten Ende aus) — für Tests, die einen
// Subprozess bewusst enden lassen und das bisherige "bleibt einfach
// crashed"-Verhalten prüfen wollen, ohne dass im Hintergrund eine
// Neustart-Goroutine über den Testlauf hinaus weiterläuft.
func disableAutoRestart(t *testing.T) {
	t.Helper()
	originalMax := maxCrashRestarts.Load()
	maxCrashRestarts.Store(0)
	t.Cleanup(func() { maxCrashRestarts.Store(originalMax) })
}

// podmanCatalog (Kapitel 17 Teil 4): startet ein echtes, kurzlebiges
// `busybox`-Image über den Podman-Runner — kein Node-Contract-HTTP
// nötig für diesen Test, nur der Start-/Stop-/Supervise-Mechanismus
// selbst (der eigentliche Node-Contract-/IS-04-Nachweis lief bereits
// live gegen ein echtes `omp-mock`-Image, s. docs/decisions.md).
// `sleep 3600` hält den Container künstlich am Leben, `-p` bewusst
// nicht Teil des Katalog-Eintrags — runPodmanEntry wählt den Port
// selbst (s. podman.go).
func podmanCatalog() []CatalogEntry {
	return []CatalogEntry{{
		Type:    "podman-sleepy",
		Label:   "Podman Sleepy",
		Runner:  runnerPodman,
		Image:   "docker.io/library/busybox:latest",
		Command: []string{"sleep", "3600"},
	}}
}

// requirePodman überspringt den Test, wenn kein `podman`-Binary im PATH
// gefunden wird — gleiche Nachsicht wie `testDB` in anderen Paketen
// (Postgres nicht erreichbar) statt eines harten Fehlschlags in
// Umgebungen ohne Podman.
func requirePodman(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("podman"); err != nil {
		t.Skip("podman nicht im PATH — Podman-Runner-Test übersprungen")
	}
}

func TestLauncherStartUnknownTypeReturnsError(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)

	if _, err := l.Start("does-not-exist", "", "", nil); err != ErrUnknownType {
		t.Fatalf("Start() error = %v, want ErrUnknownType", err)
	}
}

func TestLauncherStartUnsupportedRunnerReturnsError(t *testing.T) {
	// "quadlet" statt "podman": seit Kapitel 17 Teil 4 ist "podman" ein
	// echter, unterstützter Runner (s. TestLauncherStartPodman* weiter
	// unten) — dieser Test prüft weiterhin, dass ein drittes, noch
	// nicht implementiertes Runner-Ziel sauber abgelehnt wird.
	catalog := []CatalogEntry{{Type: "x", Label: "X", Runner: "quadlet", Command: []string{"true"}}}
	l := newWithStore(catalog, "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)

	if _, err := l.Start("x", "", "", nil); err != ErrUnsupportedRunner {
		t.Fatalf("Start() error = %v, want ErrUnsupportedRunner", err)
	}
}

func TestLauncherStartAppearsInListAndStopRemovesIt(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)

	inst, err := l.Start("sleepy", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if inst.Type != "sleepy" || inst.PID <= 0 {
		t.Fatalf("Start() = %+v, want valid type/pid", inst)
	}
	if !processAlive(inst.PID) {
		t.Fatal("started process is not alive")
	}

	list := l.List()
	if len(list) != 1 || list[0].ID != inst.ID {
		t.Fatalf("List() = %+v, want one entry with id %s", list, inst.ID)
	}

	if err := l.Stop(inst.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if processAlive(inst.PID) {
		t.Error("process still alive after Stop()")
	}
	if len(l.List()) != 0 {
		t.Errorf("List() after Stop() = %+v, want empty", l.List())
	}
}

// TestLauncherGetReturnsInstanceWithLaunchSecret (ARCHITECTURE.md
// §24.1, UMSETZUNG.md C16): Get() ist der Lookup-Pfad, den
// handleIssueServiceToken nutzt, um das instanzeigene LaunchSecret zu
// prüfen — muss dasselbe LaunchSecret liefern wie Start().
func TestLauncherGetReturnsInstanceWithLaunchSecret(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)

	inst, err := l.Start("sleepy", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer func() { _ = l.Stop(inst.ID) }()

	if inst.LaunchSecret == "" {
		t.Fatal("Start() returned an empty LaunchSecret")
	}

	got, ok := l.Get(inst.ID)
	if !ok {
		t.Fatalf("Get(%s) = not found, want the just-started instance", inst.ID)
	}
	if got.LaunchSecret != inst.LaunchSecret {
		t.Errorf("Get().LaunchSecret = %q, want %q", got.LaunchSecret, inst.LaunchSecret)
	}

	if _, ok := l.Get("does-not-exist"); ok {
		t.Error("Get() for an unknown ID returned ok=true, want false")
	}
}

// TestLauncherStartStopPodmanReal (Kapitel 17 Teil 4): echter
// Podman-Runner-Test gegen einen echten Container (kein Mock/Fake
// möglich — `os/exec`-Aufrufe an das `podman`-Binary haben keinen
// Interface-Seam im Standardpaket, gleiche Begründung wie
// sleepyCatalog für den Prozess-Runner). Prüft nur den Start-/Stop-
// Mechanismus des Launchers selbst; der vollständige Node-Contract-/
// IS-04-Registrierungsnachweis lief live gegen ein echtes
// `omp-mock`-Image (docs/decisions.md).
func TestLauncherStartStopPodmanReal(t *testing.T) {
	requirePodman(t)
	l := newWithStore(podmanCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)

	inst, err := l.Start("podman-sleepy", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if inst.ContainerID == "" {
		t.Fatalf("Start() = %+v, want a non-empty ContainerID", inst)
	}
	if !podmanContainerRunning(inst.ContainerID) {
		t.Fatal("started container is not running")
	}

	list := l.List()
	if len(list) != 1 || list[0].ID != inst.ID {
		t.Fatalf("List() = %+v, want one entry with id %s", list, inst.ID)
	}

	if err := l.Stop(inst.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if podmanContainerRunning(inst.ContainerID) {
		t.Error("container still running after Stop()")
	}
	if len(l.List()) != 0 {
		t.Errorf("List() after Stop() = %+v, want empty", l.List())
	}
}

// TestLauncherPodmanMxlAccessMount (PIPELINE-CONTROLLER-Microservice-Runde,
// s. UMSETZUNG.md): echter Nachweis, dass `MxlAccess:true` die lokale
// MXL-Domain 1:1 in den Container mountet, und dass ein Katalog-Eintrag
// OHNE das Feld (weiterhin) keinen Zugriff bekommt — beides live gegen
// echtes `podman exec` geprüft, nicht nur die Kommandozeilen-Konstruktion.
func TestLauncherPodmanMxlAccessMount(t *testing.T) {
	requirePodman(t)

	domain := t.TempDir()
	t.Setenv("OMP_MXL_DOMAIN", domain)
	marker := domain + "/marker.txt"
	if err := os.WriteFile(marker, []byte("hello"), 0o644); err != nil {
		t.Fatalf("WriteFile(marker) error = %v", err)
	}

	withAccess := []CatalogEntry{{
		Type: "podman-mxl-on", Label: "Podman MXL On", Runner: runnerPodman,
		Image: "docker.io/library/busybox:latest", Command: []string{"sleep", "3600"},
		MxlAccess: true,
	}}
	withoutAccess := []CatalogEntry{{
		Type: "podman-mxl-off", Label: "Podman MXL Off", Runner: runnerPodman,
		Image: "docker.io/library/busybox:latest", Command: []string{"sleep", "3600"},
	}}

	lOn := newWithStore(withAccess, "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)
	instOn, err := lOn.Start("podman-mxl-on", "", "", nil)
	if err != nil {
		t.Fatalf("Start(mxlAccess=true) error = %v", err)
	}
	defer func() { _ = lOn.Stop(instOn.ID) }()

	out, err := exec.Command("podman", "exec", instOn.ContainerID, "cat", marker).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "hello" {
		t.Fatalf("mit MxlAccess=true: marker nicht sichtbar, out=%q err=%v", out, err)
	}

	lOff := newWithStore(withoutAccess, "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)
	instOff, err := lOff.Start("podman-mxl-off", "", "", nil)
	if err != nil {
		t.Fatalf("Start(mxlAccess=false) error = %v", err)
	}
	defer func() { _ = lOff.Stop(instOff.ID) }()

	if err := exec.Command("podman", "exec", instOff.ContainerID, "cat", marker).Run(); err == nil {
		t.Fatal("ohne MxlAccess: marker unerwartet sichtbar — Domain wurde trotzdem gemountet")
	}
}

// requireImage überspringt den Test, wenn image lokal nicht vorhanden
// ist — genutzt für den echten Admission-Check-Test gegen ein reales
// omp-mock-Image, das (anders als busybox) keine Containerfile im Repo
// hat: es wurde im Rahmen der Kapitel-17-Teil-4-Live-Verifikation von
// Hand gebaut (docs/decisions.md) und ist daher nicht in jeder Umgebung
// verfügbar — gleiche Nachsichts-Idee wie requirePodman/testDB.
func requireImage(t *testing.T, image string) {
	t.Helper()
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("Image %s lokal nicht vorhanden — Admission-Check-Test übersprungen", image)
	}
}

func TestImportCatalogEntryUnavailableWithoutCatalogStore(t *testing.T) {
	l := newWithStore(nil, "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)
	entry := CatalogEntry{Vendor: "Acme", SoftwareVersion: "1", License: "MIT", Type: "x", Runner: runnerPodman, Image: "example.com/x:1.0"}
	if err := l.ImportCatalogEntry(entry); err != ErrCatalogImportUnavailable {
		t.Fatalf("ImportCatalogEntry() error = %v, want ErrCatalogImportUnavailable", err)
	}
	if err := l.RemoveCatalogEntry("x", ""); err != ErrCatalogImportUnavailable {
		t.Fatalf("RemoveCatalogEntry() error = %v, want ErrCatalogImportUnavailable", err)
	}
}

// TestImportCatalogEntryRejectsInvalidEntry (§17 Teil 4): Import ist per
// Nutzerentscheidung (2026-07-20) ausschließlich für Podman-Container-
// Images vorgesehen — ein Prozess-Runner-Eintrag oder ein Podman-
// Eintrag ohne Image wird schon vor jedem Admission-Check (also ohne
// `podman`-Aufruf) abgelehnt.
func TestImportCatalogEntryRejectsInvalidEntry(t *testing.T) {
	l := newWithStore(nil, "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, testCatalogStore(t))

	cases := []CatalogEntry{
		{Type: "", Runner: runnerPodman, Image: "example.com/x:1.0"},
		{Type: "x", Runner: runnerProcess, Command: []string{"true"}},
		{Type: "x", Runner: runnerPodman},
	}
	for _, entry := range cases {
		if err := l.ImportCatalogEntry(entry); err != ErrCatalogInvalidEntry {
			t.Errorf("ImportCatalogEntry(%+v) error = %v, want ErrCatalogInvalidEntry", entry, err)
		}
	}
}

// TestImportCatalogEntryRejectsCollisionWithStaticType prüft, dass die
// Typ-Kollisionsprüfung *vor* dem (teuren, echten Container startenden)
// Admission-Check greift — ein Import unter einem bereits statisch
// vergebenen Typnamen scheitert sofort, ohne jemals `podman run`
// aufzurufen (kein requirePodman(t) nötig, dieser Test braucht kein
// echtes Podman).
func TestImportCatalogEntryRejectsCollisionWithStaticType(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, testCatalogStore(t))
	entry := CatalogEntry{Vendor: "Acme", SoftwareVersion: "1", License: "MIT", Type: "sleepy", Runner: runnerPodman, Image: "example.com/sleepy:1.0"}
	if err := l.ImportCatalogEntry(entry); err != ErrCatalogTypeExists {
		t.Fatalf("ImportCatalogEntry() error = %v, want ErrCatalogTypeExists", err)
	}
}

// TestImportCatalogEntryRealAdmissionCheck (§17 Teil 4): echter
// End-to-End-Test der C9-Mindestprüfung — importiert ein reales
// omp-mock-Image gegen die laufende Dev-Registry/-NATS (`make up`),
// erwartet PASS (das Image hat sich in früheren Sitzungen bereits live
// als node-contract-konform erwiesen, s. docs/decisions.md), prüft dass
// der Eintrag danach in Catalog() auftaucht und über RemoveCatalogEntry
// wieder verschwindet. Kein Fake möglich (echter `podman run` + echte
// IS-04-Registrierung gegen eine echte Registry) — requireImage/
// requirePodman überspringen sauber, wenn die lokale Dev-Umgebung dafür
// fehlt.
func TestImportCatalogEntryRealAdmissionCheck(t *testing.T) {
	requirePodman(t)
	const image = "localhost/omp-mock-test:latest"
	requireImage(t, image)

	stubImageRemoval(t) // das Test-Image soll das Entfernen des Eintrags überleben
	l := newWithStore(nil, "http://localhost:8010", "nats://localhost:4222", newFakeInstanceStore(), nil, nil, testCatalogStore(t))
	entry := CatalogEntry{
		Vendor: "Acme", SoftwareVersion: "1", License: "MIT",
		Type:   "imported-mock",
		Label:  "Imported Mock",
		Runner: runnerPodman,
		Image:  image,
	}

	if err := l.ImportCatalogEntry(entry); err != nil {
		t.Fatalf("ImportCatalogEntry() error = %v, want nil (real admission check should PASS)", err)
	}

	found := false
	for _, e := range l.Catalog() {
		if e.Type == entry.Type {
			found = true
		}
	}
	if !found {
		t.Fatalf("Catalog() after import = %+v, want an entry with type %q", l.Catalog(), entry.Type)
	}

	if err := l.RemoveCatalogEntry(entry.Type, entry.Version); err != nil {
		t.Fatalf("RemoveCatalogEntry() error = %v", err)
	}
	for _, e := range l.Catalog() {
		if e.Type == entry.Type {
			t.Fatalf("Catalog() after RemoveCatalogEntry() still contains %q", entry.Type)
		}
	}
}

// TestImportCatalogEntryRealAdmissionCheckRejectsNonConformingImage
// (§17 Teil 4): das Gegenstück zum PASS-Fall — busybox hat keinerlei
// Node-Contract-HTTP-Server, der Kandidat wird also nie erreichbar
// (waitForAdmissionCandidateReady läuft in den admissionStartupTimeout,
// s. admission.go — deshalb ein Plain-Error statt *ErrAdmissionCheck-
// Failed, das Ergebnis eines tatsächlich gelaufenen, aber
// fehlgeschlagenen checker.Run wäre; für die Nutzerentscheidung
// "Mindestprüfung" zählt hier nur "Import abgelehnt", nicht welche der
// beiden Fehlerformen es war). ~15s Laufzeit (admissionStartupTimeout).
func TestImportCatalogEntryRealAdmissionCheckRejectsNonConformingImage(t *testing.T) {
	requirePodman(t)
	l := newWithStore(nil, "http://localhost:8010", "nats://localhost:4222", newFakeInstanceStore(), nil, nil, testCatalogStore(t))
	entry := CatalogEntry{
		Vendor: "Acme", SoftwareVersion: "1", License: "MIT",
		Type:    "imported-busybox",
		Label:   "Imported Busybox",
		Runner:  runnerPodman,
		Image:   "docker.io/library/busybox:latest",
		Command: []string{"sleep", "60"},
	}

	if err := l.ImportCatalogEntry(entry); err == nil {
		t.Fatal("ImportCatalogEntry() error = nil, want a rejection (candidate never implements the node contract)")
	}
	for _, e := range l.Catalog() {
		if e.Type == entry.Type {
			t.Fatalf("Catalog() after rejected import still contains %q", entry.Type)
		}
	}
}

// TestResolveCatalogEntryVersioning (§17 Teil 5): weißbox-artiger Test
// der reinen Auflösungslogik (resolveCatalogEntry/findEntry) — seedet
// l.importedCatalog direkt statt über ImportCatalogEntry (das würde
// einen echten Admission-Check pro Fall verlangen, hier geht es nur um
// die Auflösung selbst, nicht um den Import-Weg). Deckt genau die drei
// im Dokument (§17.4 Teil 5) verlangten Fälle ab: mehrere Versionen
// desselben Typs koexistieren, eine eindeutige Version wird ohne
// explizite Angabe gefunden, eine mehrdeutige verlangt eine Angabe.
func TestResolveCatalogEntryVersioning(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)
	v1 := CatalogEntry{Vendor: "Acme", SoftwareVersion: "1", License: "MIT", Type: "acme-widget", Label: "Acme v1", Runner: runnerPodman, Image: "acme:1.0", Version: "1.0.0"}
	v2 := CatalogEntry{Vendor: "Acme", SoftwareVersion: "1", License: "MIT", Type: "acme-widget", Label: "Acme v2", Runner: runnerPodman, Image: "acme:2.0", Version: "2.0.0"}
	l.importedCatalog[catalogKey(v1.Type, v1.Version)] = v1
	l.importedCatalog[catalogKey(v2.Type, v2.Version)] = v2

	// Beide Versionen erscheinen als getrennte Katalog-Einträge.
	var seenVersions []string
	for _, e := range l.Catalog() {
		if e.Type == "acme-widget" {
			seenVersions = append(seenVersions, e.Version)
		}
	}
	if len(seenVersions) != 2 {
		t.Fatalf("Catalog() acme-widget entries = %v, want 2 (1.0.0 and 2.0.0)", seenVersions)
	}

	// Exakte Version aufgelöst.
	got, err := l.resolveCatalogEntry("acme-widget", "2.0.0")
	if err != nil || got.Label != "Acme v2" {
		t.Fatalf("resolveCatalogEntry(acme-widget, 2.0.0) = %+v, %v, want Acme v2, nil", got, err)
	}

	// Unbekannte Version → ErrUnknownType, nicht ambigious.
	if _, err := l.resolveCatalogEntry("acme-widget", "9.9.9"); err != ErrUnknownType {
		t.Fatalf("resolveCatalogEntry(acme-widget, 9.9.9) error = %v, want ErrUnknownType", err)
	}

	// Keine Version angegeben, aber zwei importierte Versionen vorhanden
	// → ErrCatalogVersionAmbiguous mit beiden Versionen in der Meldung.
	_, err = l.resolveCatalogEntry("acme-widget", "")
	var ambiguous *ErrCatalogVersionAmbiguous
	if !errors.As(err, &ambiguous) {
		t.Fatalf("resolveCatalogEntry(acme-widget, \"\") error = %v, want *ErrCatalogVersionAmbiguous", err)
	}
	if ambiguous.Type != "acme-widget" || len(ambiguous.Versions) != 2 {
		t.Fatalf("ambiguous = %+v, want Type=acme-widget with 2 versions", ambiguous)
	}

	// Ein Typ mit genau einer importierten Version bleibt ohne
	// explizite Angabe eindeutig auflösbar (unverändertes Verhalten seit
	// §17 Teil 4 für den Ein-Versionen-Fall).
	single := CatalogEntry{Vendor: "Acme", SoftwareVersion: "1", License: "MIT", Type: "solo-widget", Label: "Solo", Runner: runnerPodman, Image: "solo:1.0", Version: "1.0.0"}
	l.importedCatalog[catalogKey(single.Type, single.Version)] = single
	got, err = l.resolveCatalogEntry("solo-widget", "")
	if err != nil || got.Label != "Solo" {
		t.Fatalf("resolveCatalogEntry(solo-widget, \"\") = %+v, %v, want Solo, nil", got, err)
	}

	// Statische Einträge bleiben unverändert ohne Version auflösbar,
	// auch wenn irgendein importierter Typ mehrdeutig ist.
	got, err = l.resolveCatalogEntry("sleepy", "")
	if err != nil || got.Label != "Sleepy" {
		t.Fatalf("resolveCatalogEntry(sleepy, \"\") = %+v, %v, want Sleepy, nil", got, err)
	}
}

// TestRemoveCatalogEntryVersionScoped (§17 Teil 5): RemoveCatalogEntry
// muss exakt das angegebene (Type, Version)-Paar treffen — eine
// laufende Instanz einer ANDEREN Version desselben Typs darf das
// Entfernen nicht blockieren, und ein falsches Versions-Argument gilt
// als "nicht importiert", nicht als Fund.
func TestRemoveCatalogEntryVersionScoped(t *testing.T) {
	l := newWithStore(nil, "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, testCatalogStore(t))
	v1 := CatalogEntry{Vendor: "Acme", SoftwareVersion: "1", License: "MIT", Type: "acme-widget", Label: "Acme v1", Runner: runnerPodman, Image: "acme:1.0", Version: "1.0.0"}
	v2 := CatalogEntry{Vendor: "Acme", SoftwareVersion: "1", License: "MIT", Type: "acme-widget", Label: "Acme v2", Runner: runnerPodman, Image: "acme:2.0", Version: "2.0.0"}
	l.importedCatalog[catalogKey(v1.Type, v1.Version)] = v1
	l.importedCatalog[catalogKey(v2.Type, v2.Version)] = v2
	l.instances["running-1"] = Instance{ID: "running-1", Type: "acme-widget", Version: "1.0.0"}

	if err := l.RemoveCatalogEntry("acme-widget", "2.0.0"); err != nil {
		t.Fatalf("RemoveCatalogEntry(acme-widget, 2.0.0) error = %v, want nil (only v1 is in use)", err)
	}
	if _, ok := l.importedCatalog[catalogKey("acme-widget", "1.0.0")]; !ok {
		t.Fatal("v1 entry should still be present")
	}

	if err := l.RemoveCatalogEntry("acme-widget", "1.0.0"); err != ErrCatalogTypeInUse {
		t.Fatalf("RemoveCatalogEntry(acme-widget, 1.0.0) error = %v, want ErrCatalogTypeInUse", err)
	}

	if err := l.RemoveCatalogEntry("acme-widget", "9.9.9"); err != ErrCatalogTypeNotImported {
		t.Fatalf("RemoveCatalogEntry(acme-widget, 9.9.9) error = %v, want ErrCatalogTypeNotImported", err)
	}
}

// TestImportCatalogEntryRealMultiVersion (§17 Teil 5): echter
// End-to-End-Test mit ZWEI Versionen desselben Typs, jede mit ihrem
// eigenen echten Admission-Check (dasselbe omp-mock-Testimage zweimal
// importiert, unterschiedlich versioniert — Import prüft nicht das
// Image selbst auf "schon mal gesehen", jede Version durchläuft ihren
// eigenen vollen Check). Bestätigt live: beide koexistieren im Katalog,
// ein dritter Import derselben (Type, Version)-Kombination wird als
// Duplikat abgelehnt, Start ohne Version bei zwei vorhandenen Versionen
// scheitert mit einer Mehrdeutigkeits-Meldung, Start MIT Version trifft
// die richtige.
func TestImportCatalogEntryRealMultiVersion(t *testing.T) {
	requirePodman(t)
	const image = "localhost/omp-mock-test:latest"
	requireImage(t, image)

	l := newWithStore(nil, "http://localhost:8010", "nats://localhost:4222", newFakeInstanceStore(), nil, nil, testCatalogStore(t))
	base := CatalogEntry{Vendor: "Acme", SoftwareVersion: "1", License: "MIT", Type: "imported-mock-mv", Label: "Imported Mock MV", Runner: runnerPodman, Image: image}
	v1 := base
	v1.Version = "1.0.0"
	v2 := base
	v2.Version = "2.0.0"

	if err := l.ImportCatalogEntry(v1); err != nil {
		t.Fatalf("ImportCatalogEntry(v1) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = l.RemoveCatalogEntry(v1.Type, v1.Version) })
	if err := l.ImportCatalogEntry(v2); err != nil {
		t.Fatalf("ImportCatalogEntry(v2) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = l.RemoveCatalogEntry(v2.Type, v2.Version) })

	if err := l.ImportCatalogEntry(v1); err != ErrCatalogTypeExists {
		t.Fatalf("re-importing v1 error = %v, want ErrCatalogTypeExists", err)
	}

	var versions []string
	for _, e := range l.Catalog() {
		if e.Type == base.Type {
			versions = append(versions, e.Version)
		}
	}
	if len(versions) != 2 {
		t.Fatalf("Catalog() imported-mock-mv entries = %v, want 2", versions)
	}

	var ambiguous *ErrCatalogVersionAmbiguous
	if _, err := l.startLocal(base.Type, "", "", nil, "", ""); !errors.As(err, &ambiguous) {
		t.Fatalf("startLocal(imported-mock-mv, \"\") error = %v, want *ErrCatalogVersionAmbiguous", err)
	}

	inst, err := l.startLocal(base.Type, "2.0.0", "", nil, "", "")
	if err != nil {
		t.Fatalf("startLocal(imported-mock-mv, 2.0.0) error = %v", err)
	}
	t.Cleanup(func() { _ = l.Stop(inst.ID) })
	if inst.Version != "2.0.0" {
		t.Fatalf("started instance version = %q, want 2.0.0", inst.Version)
	}

	if err := l.RemoveCatalogEntry(v2.Type, v2.Version); err != ErrCatalogTypeInUse {
		t.Fatalf("RemoveCatalogEntry(v2) while running error = %v, want ErrCatalogTypeInUse", err)
	}
	if err := l.Stop(inst.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
}

// TestLauncherSampleLocalResourcesPopulatesListEntry (Kapitel 14 Teil
// 2): List() bleibt ohne CPU/RSS-Werte, solange sampleLocalResources()
// noch nicht (mindestens zweimal, für ein CPU%-Delta) gelaufen ist;
// danach liefert List() CPUPercent/RSSBytes für die lokale Instanz.
func TestLauncherSampleLocalResourcesPopulatesListEntry(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)
	inst, err := l.Start("sleepy", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = l.Stop(inst.ID) })

	if list := l.List(); list[0].CPUPercent != nil || list[0].RSSBytes != nil {
		t.Fatalf("List() vor jedem Sample = %+v, want nil CPUPercent/RSSBytes", list[0])
	}

	l.sampleLocalResources() // erster Sample: legt den Ticks-Zustand an, noch kein Delta
	time.Sleep(20 * time.Millisecond)
	l.sampleLocalResources() // zweiter Sample: jetzt existiert ein Delta

	list := l.List()
	if len(list) != 1 {
		t.Fatalf("List() = %+v, want one entry", list)
	}
	if list[0].CPUPercent == nil {
		t.Fatalf("List()[0].CPUPercent = nil, want a value after two samples")
	}
	if list[0].RSSBytes == nil || *list[0].RSSBytes == 0 {
		t.Fatalf("List()[0].RSSBytes = %v, want > 0", list[0].RSSBytes)
	}
}

// TestLauncherSampleLocalResourcesPrunesStoppedInstance (Kapitel 14
// Teil 2): nach dem Stop verschwindet der gemerkte Ressourcen-Zustand,
// damit er nicht unbegrenzt wächst und eine wiederverwendete PID nicht
// fälschlich ein Delta gegen einen veralteten Wert bildet.
func TestLauncherSampleLocalResourcesPrunesStoppedInstance(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)
	inst, err := l.Start("sleepy", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	l.sampleLocalResources()
	time.Sleep(20 * time.Millisecond)
	l.sampleLocalResources()

	l.mu.Lock()
	_, hadState := l.procState[inst.ID]
	l.mu.Unlock()
	if !hadState {
		t.Fatalf("procState[%s] fehlt vor dem Stop, want present", inst.ID)
	}

	if err := l.Stop(inst.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	l.sampleLocalResources()

	l.mu.Lock()
	_, stillThere := l.procState[inst.ID]
	_, stillSampled := l.resourceSamples[inst.ID]
	l.mu.Unlock()
	if stillThere || stillSampled {
		t.Errorf("procState/resourceSamples für %s noch vorhanden nach Stop()+sampleLocalResources()", inst.ID)
	}
}

func TestLauncherStopSendsSigkillIfSigtermIgnored(t *testing.T) {
	original := stopGracePeriod
	stopGracePeriod = 500 * time.Millisecond
	defer func() { stopGracePeriod = original }()

	l := newWithStore(stubbornCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)
	inst, err := l.Start("stubborn", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	if err := l.Stop(inst.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if processAlive(inst.PID) {
		t.Error("process still alive after Stop() should have escalated to SIGKILL")
	}
}

func TestLauncherStopUnknownInstanceReturnsError(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)
	if err := l.Stop("does-not-exist"); err != ErrUnknownInstance {
		t.Fatalf("Stop() error = %v, want ErrUnknownInstance", err)
	}
}

// TestLauncherReloadsStillRunningInstanceAfterRestart läuft seit S4
// (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) gegen eine echte,
// migrierte Postgres-Datenbank statt gegen data/instances.json — die
// beiden Launcher (l1/l2, simulieren einen Orchestrator-Neustart) teilen
// sich denselben *Store auf derselben Datenbankverbindung.
func TestLauncherReloadsStillRunningInstanceAfterRestart(t *testing.T) {
	store := NewStore(testDB(t))
	l1 := New(sleepyCatalog(), "http://registry", "nats://nats", store, nil, nil, nil)
	inst, err := l1.Start("sleepy", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer func() { _ = l1.Stop(inst.ID) }()

	l2 := New(sleepyCatalog(), "http://registry", "nats://nats", store, nil, nil, nil)
	list := l2.List()
	if len(list) != 1 || list[0].ID != inst.ID || list[0].PID != inst.PID {
		t.Fatalf("List() after restart = %+v, want the still-running instance %+v", list, inst)
	}
}

// TestLauncherDropsDeadInstanceAfterRestart — gleicher Grund wie oben:
// echte Datenbank statt Datei, S4.
func TestLauncherDropsDeadInstanceAfterRestart(t *testing.T) {
	disableAutoRestart(t)
	store := NewStore(testDB(t))
	quickExit := []CatalogEntry{{Type: "quick", Label: "Quick", Runner: "process", Command: []string{"/bin/sh", "-c", "exit 0"}}}

	l1 := New(quickExit, "http://registry", "nats://nats", store, nil, nil, nil)
	inst, err := l1.Start("quick", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for processAlive(inst.PID) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(inst.PID) {
		t.Fatal("quick-exit process did not terminate in time")
	}

	l2 := New(quickExit, "http://registry", "nats://nats", store, nil, nil, nil)
	if list := l2.List(); len(list) != 0 {
		t.Errorf("List() after restart = %+v, want empty (dead instance dropped)", list)
	}
}

func TestLauncherStartSetsRequiredEnvVars(t *testing.T) {
	disableAutoRestart(t)
	envFile := t.TempDir() + "/env.txt"
	catalog := []CatalogEntry{{
		Type:   "envdump",
		Label:  "EnvDump",
		Runner: "process",
		Command: []string{
			"/bin/sh", "-c",
			"env > " + envFile,
		},
		Env: map[string]string{"OMP_CUSTOM": "from-catalog"},
	}}
	l := newWithStore(catalog, "http://registry:8010", "nats://nats:4222", newFakeInstanceStore(), nil, nil, nil)
	// ARCHITECTURE.md §24.1, UMSETZUNG.md C16.
	l.SetOrchestratorURL("http://orchestrator:8000")

	inst, err := l.Start("envdump", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if inst.LaunchSecret == "" {
		t.Fatal("Start() returned an empty LaunchSecret")
	}

	deadline := time.Now().Add(2 * time.Second)
	var data []byte
	for time.Now().Before(deadline) {
		data, err = os.ReadFile(envFile)
		if err == nil && len(data) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("read env dump: %v", err)
	}

	env := string(data)
	checks := map[string]string{
		"OMP_INSTANCE_ID":      inst.ID,
		"OMP_LABEL":            inst.Label,
		"OMP_PORT":             "0",
		"OMP_REGISTRY_URL":     "http://registry:8010",
		"OMP_NATS_URL":         "nats://nats:4222",
		"OMP_CUSTOM":           "from-catalog",
		"OMP_ORCHESTRATOR_URL": "http://orchestrator:8000",
		"OMP_LAUNCH_SECRET":    inst.LaunchSecret,
	}
	for key, want := range checks {
		if !strings.Contains(env, key+"="+want) {
			t.Errorf("subprocess env missing %s=%s;\nfull env:\n%s", key, want, env)
		}
	}
}

// TestLauncherStartExtraEnvOverridesCatalogButNotReservedVars ist die
// Kern-Verifikation für Kapitel 15 (docs/END-GOAL-FEATURES.md §15.3c,
// 2026-07-17): Start()s extraEnv-Parameter (z. B. eine Workflow-
// Auflösungs-Einstellung) muss den Katalog-eigenen env-Block
// überschreiben können, darf aber niemals gegen die fünf vom Launcher
// selbst gesetzten OMP_*-Variablen gewinnen.
func TestLauncherStartExtraEnvOverridesCatalogButNotReservedVars(t *testing.T) {
	disableAutoRestart(t)
	envFile := t.TempDir() + "/env.txt"
	catalog := []CatalogEntry{{
		Type:   "envdump2",
		Label:  "EnvDump2",
		Runner: "process",
		Command: []string{
			"/bin/sh", "-c",
			"env > " + envFile,
		},
		Env: map[string]string{"OMP_CUSTOM": "from-catalog", "OMP_WIDTH": "640"},
	}}
	l := newWithStore(catalog, "http://registry:8010", "nats://nats:4222", newFakeInstanceStore(), nil, nil, nil)

	inst, err := l.Start("envdump2", "", "", map[string]string{
		"OMP_WIDTH":         "1280",          // überschreibt den Katalog-Wert
		"OMP_INSTANCE_ID":   "hacked",        // darf NICHT gegen die reservierte Variable gewinnen
		"OMP_LAUNCH_SECRET": "hacked-secret", // ARCHITECTURE.md §24.1 — ebenso reserviert
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	var data []byte
	for time.Now().Before(deadline) {
		data, err = os.ReadFile(envFile)
		if err == nil && len(data) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("read env dump: %v", err)
	}

	env := string(data)
	if !strings.Contains(env, "OMP_WIDTH=1280") {
		t.Errorf("extraEnv did not override catalog env; full env:\n%s", env)
	}
	if !strings.Contains(env, "OMP_INSTANCE_ID="+inst.ID) {
		t.Errorf("extraEnv illegally overrode the reserved OMP_INSTANCE_ID; full env:\n%s", env)
	}
	if strings.Contains(env, "OMP_INSTANCE_ID=hacked") {
		t.Errorf("extraEnv illegally overrode the reserved OMP_INSTANCE_ID; full env:\n%s", env)
	}
	if !strings.Contains(env, "OMP_LAUNCH_SECRET="+inst.LaunchSecret) {
		t.Errorf("extraEnv illegally overrode the reserved OMP_LAUNCH_SECRET; full env:\n%s", env)
	}
	if strings.Contains(env, "OMP_LAUNCH_SECRET=hacked-secret") {
		t.Errorf("extraEnv illegally overrode the reserved OMP_LAUNCH_SECRET; full env:\n%s", env)
	}
}

func TestLauncherMarksUnexpectedExitAsCrashedAndBroadcasts(t *testing.T) {
	disableAutoRestart(t)
	crashing := []CatalogEntry{{
		Type:    "crashy",
		Label:   "Crashy",
		Runner:  "process",
		Command: []string{"/bin/sh", "-c", "echo boom >&2; exit 1"},
	}}
	pub := &recordingPublisher{}
	l := newWithStore(crashing, "http://registry", "nats://nats", newFakeInstanceStore(), pub, nil, nil)

	inst, err := l.Start("crashy", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	var list []Instance
	for time.Now().Before(deadline) {
		list = l.List()
		if len(list) == 1 && list[0].Crashed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if len(list) != 1 || list[0].ID != inst.ID {
		t.Fatalf("List() = %+v, want one entry for %s", list, inst.ID)
	}
	if !list[0].Crashed {
		t.Fatalf("List()[0].Crashed = false, want true")
	}
	if !strings.Contains(list[0].CrashMessage, "boom") {
		t.Errorf("CrashMessage = %q, want it to contain stderr tail %q", list[0].CrashMessage, "boom")
	}

	events := pub.snapshot()
	if len(events) != 1 || events[0].Type != "instance.crashed" {
		t.Fatalf("Broadcast events = %+v, want one instance.crashed event", events)
	}
	if !strings.Contains(string(events[0].Data), inst.ID) {
		t.Errorf("event data = %s, want it to contain instance id %s", events[0].Data, inst.ID)
	}

	// Aufräumen ohne processAlive-Race: eine bereits tote Instanz per
	// Stop() zu entfernen muss trotzdem funktionieren (kein Fehler nötig).
	_ = l.Stop(inst.ID)
}

// recordingRestartObserver zeichnet InstanceRestarted()-Aufrufe auf —
// Stand-in für *workflows.Service in Tests.
type recordingRestartObserver struct {
	mu  sync.Mutex
	ids []string
}

func (o *recordingRestartObserver) InstanceRestarted(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ids = append(o.ids, id)
}

func (o *recordingRestartObserver) snapshot() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string{}, o.ids...)
}

// shortCrashRestartTiming setzt Backoff/Fenster auf testtaugliche Werte
// (Sekunden statt der Produktions-Voreinstellung 2s/60s) und stellt sie
// nach dem Test wieder her — gleiches Muster wie stopGracePeriod.
func shortCrashRestartTiming(t *testing.T, backoff, window time.Duration) {
	t.Helper()
	origBackoff, origWindow := crashRestartBackoff, crashRestartWindow
	crashRestartBackoff, crashRestartWindow = backoff, window
	t.Cleanup(func() { crashRestartBackoff, crashRestartWindow = origBackoff, origWindow })
}

// TestLauncherAutoRestartsCrashedInstanceInPlace ist die Kern-
// Verifikation aus dem Phasenplan (docs/END-GOAL-FEATURES.md §7.4
// K7-Teil-1): ein abgestürzter Prozess wird unter **derselben**
// Instanz-ID neu gestartet (nicht als neue Instanz), mit hochgezähltem
// RestartCount, Crashed wieder false, und der RestartObserver wird
// benachrichtigt.
func TestLauncherAutoRestartsCrashedInstanceInPlace(t *testing.T) {
	shortCrashRestartTiming(t, 50*time.Millisecond, time.Minute)

	// Stirbt beim ersten Start (Marker-Datei fehlt noch), überlebt ab dem
	// Neustart (Marker-Datei wurde beim ersten, gescheiterten Versuch
	// angelegt) — simuliert einen einmaligen, sich selbst heilenden Fehler
	// ohne einen externen Zähler-Mechanismus im Testskript zu brauchen.
	marker := t.TempDir() + "/seen"
	catalog := []CatalogEntry{{
		Type:   "flaky",
		Label:  "Flaky",
		Runner: "process",
		Command: []string{
			"/bin/sh", "-c",
			"if [ -e " + marker + " ]; then exec sleep 30; else touch " + marker + "; exit 1; fi",
		},
	}}
	pub := &recordingPublisher{}
	obs := &recordingRestartObserver{}
	l := newWithStore(catalog, "http://registry", "nats://nats", newFakeInstanceStore(), pub, nil, nil)
	l.SetRestartObserver(obs)

	inst, err := l.Start("flaky", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	var list []Instance
	for time.Now().Before(deadline) {
		list = l.List()
		// Das Ereignis kommt erst nach der Zustandsänderung — auch darauf warten (sonst schlägt der Test unter Last fehl).
		restarted := false
		for _, e := range pub.snapshot() {
			restarted = restarted || e.Type == "instance.restarted"
		}
		if restarted && len(list) == 1 && !list[0].Crashed && list[0].RestartCount > 0 && list[0].PID != inst.PID {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer func() { _ = l.Stop(inst.ID) }()

	if len(list) != 1 || list[0].ID != inst.ID {
		t.Fatalf("List() = %+v, want one entry for the same instance id %s (restart-in-place)", list, inst.ID)
	}
	if list[0].Crashed {
		t.Errorf("List()[0].Crashed = true, want false after a successful auto-restart")
	}
	if list[0].RestartCount != 1 {
		t.Errorf("List()[0].RestartCount = %d, want 1", list[0].RestartCount)
	}
	if list[0].PID == inst.PID {
		t.Errorf("List()[0].PID = %d, want a different PID than the original %d (in-place restart replaces the process)", list[0].PID, inst.PID)
	}
	if !processAlive(list[0].PID) {
		t.Errorf("restarted process (PID %d) is not alive", list[0].PID)
	}

	events := pub.snapshot()
	foundRestarted := false
	for _, e := range events {
		if e.Type == "instance.restarted" && strings.Contains(string(e.Data), inst.ID) {
			foundRestarted = true
		}
	}
	if !foundRestarted {
		t.Errorf("Broadcast events = %+v, want an instance.restarted event containing %s", events, inst.ID)
	}

	obsIDs := obs.snapshot()
	if len(obsIDs) != 1 || obsIDs[0] != inst.ID {
		t.Errorf("RestartObserver.InstanceRestarted calls = %v, want exactly [%s]", obsIDs, inst.ID)
	}
}

// TestLauncherCrashLoopBrakeStopsAutoRestarting verifiziert die
// Crash-Loop-Bremse (docs/decisions.md 2026-07-14 Kapitel-10-
// Entscheidung Punkt 8): ein Prozess, der immer wieder sofort abstürzt,
// darf nicht endlos neu gestartet werden — nach maxCrashRestarts
// Versuchen innerhalb des Fensters bleibt die Instanz crashed stehen.
func TestLauncherCrashLoopBrakeStopsAutoRestarting(t *testing.T) {
	shortCrashRestartTiming(t, 10*time.Millisecond, time.Minute)
	origMax := maxCrashRestarts.Load()
	maxCrashRestarts.Store(2)
	t.Cleanup(func() { maxCrashRestarts.Store(origMax) })

	crashing := []CatalogEntry{{
		Type:    "loopy",
		Label:   "Loopy",
		Runner:  "process",
		Command: []string{"/bin/sh", "-c", "exit 1"},
	}}
	pub := &recordingPublisher{}
	l := newWithStore(crashing, "http://registry", "nats://nats", newFakeInstanceStore(), pub, nil, nil)

	inst, err := l.Start("loopy", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	var list []Instance
	for time.Now().Before(deadline) {
		list = l.List()
		if len(list) == 1 && list[0].Crashed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(list) != 1 || !list[0].Crashed {
		t.Fatalf("List() = %+v, want the instance to end up crashed once the crash-loop brake trips", list)
	}
	// RestartCount zählt jedes unerwartete Prozessende, auch das letzte,
	// das die Bremse auslöst (nicht nur die tatsächlich erfolgten
	// Neustarts) — bei maxCrashRestarts=2 sind das 2 Neustarts plus der
	// 3. Absturz, bei dem countInWindow die Grenze überschreitet und
	// eskaliert wird.
	wantRestartCount := int(maxCrashRestarts.Load()) + 1
	if list[0].RestartCount != wantRestartCount {
		t.Errorf("List()[0].RestartCount = %d, want %d", list[0].RestartCount, wantRestartCount)
	}
	if !strings.Contains(list[0].CrashMessage, "Crash-Loop") {
		t.Errorf("CrashMessage = %q, want it to mention the crash-loop brake", list[0].CrashMessage)
	}

	// Sicherstellen, dass wirklich nicht weiter neu gestartet wird: PID
	// und RestartCount bleiben über eine weitere Backoff-Periode hinweg
	// stabil.
	time.Sleep(200 * time.Millisecond)
	after := l.List()
	if len(after) != 1 || after[0].RestartCount != list[0].RestartCount {
		t.Errorf("instance kept changing after the crash-loop brake tripped: before=%+v after=%+v", list[0], after)
	}

	_ = l.Stop(inst.ID)
}

// fakeNATSRequester ist ein Test-Double für NATSRequester — zeichnet
// die zuletzt gesendete Subject/Payload-Kombination auf und liefert
// eine vorgegebene Antwort (oder einen Fehler), ohne echtes NATS.
type fakeNATSRequester struct {
	lastSubject string
	lastPayload []byte
	response    remoteResponse
	err         error
}

func (f *fakeNATSRequester) RequestBytes(subject string, data []byte, timeout time.Duration) ([]byte, error) {
	f.lastSubject = subject
	f.lastPayload = data
	if f.err != nil {
		return nil, f.err
	}
	return json.Marshal(f.response)
}

func TestLauncherStartRemoteWithoutNATSReturnsError(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)

	if _, err := l.Start("sleepy", "", "host-1", nil); err != ErrRemoteUnavailable {
		t.Fatalf("Start() error = %v, want ErrRemoteUnavailable", err)
	}
}

func TestLauncherStartRemoteSendsCorrectSubjectAndSucceeds(t *testing.T) {
	fake := &fakeNATSRequester{response: remoteResponse{OK: true, PID: 4242}}
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, fake, nil)

	// Remote-Start prüft nicht gegen den eigenen (hier: lokalen)
	// Katalog — der Host-Agent hat seinen eigenen, s. Paketkommentar —
	// deshalb funktioniert ein beim Orchestrator unbekannter Typ hier
	// bewusst trotzdem.
	inst, err := l.Start("omp-source", "", "host-1", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if inst.HostID != "host-1" || inst.PID != 4242 || inst.Type != "omp-source" {
		t.Fatalf("Start() = %+v, unexpected", inst)
	}
	if fake.lastSubject != "omp.host.host-1.cmd" {
		t.Errorf("subject = %q, want omp.host.host-1.cmd", fake.lastSubject)
	}
	var sent remoteCommand
	if err := json.Unmarshal(fake.lastPayload, &sent); err != nil {
		t.Fatalf("payload not valid JSON: %v", err)
	}
	if sent.Action != "start" || sent.Type != "omp-source" || sent.InstanceID != inst.ID {
		t.Errorf("sent command = %+v, unexpected", sent)
	}

	list := l.List()
	if len(list) != 1 || list[0].HostID != "host-1" {
		t.Fatalf("List() = %+v, want one remote instance", list)
	}
}

func TestLauncherStartRemoteFailureResponse(t *testing.T) {
	fake := &fakeNATSRequester{response: remoteResponse{OK: false, Error: "unknown catalog type"}}
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, fake, nil)

	if _, err := l.Start("omp-source", "", "host-1", nil); err == nil {
		t.Fatal("Start() error = nil, want an error for a failed remote response")
	}
	if len(l.List()) != 0 {
		t.Errorf("List() = %+v, want empty after a failed remote start", l.List())
	}
}

func TestLauncherStopRemoteSendsStopCommand(t *testing.T) {
	fake := &fakeNATSRequester{response: remoteResponse{OK: true, PID: 4242}}
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, fake, nil)

	inst, err := l.Start("omp-source", "", "host-1", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	fake.response = remoteResponse{OK: true}
	if err := l.Stop(inst.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	var sent remoteCommand
	if err := json.Unmarshal(fake.lastPayload, &sent); err != nil {
		t.Fatalf("payload not valid JSON: %v", err)
	}
	if sent.Action != "stop" || sent.InstanceID != inst.ID {
		t.Errorf("sent command = %+v, unexpected", sent)
	}
	if len(l.List()) != 0 {
		t.Errorf("List() = %+v, want empty after Stop()", l.List())
	}
}

// --- S3: HandleRemoteExit (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) ---

func exitEventJSON(t *testing.T, instanceID string, exitCode int, stderrTail string) []byte {
	t.Helper()
	data, err := json.Marshal(remoteExitEvent{InstanceID: instanceID, ExitCode: exitCode, StderrTail: stderrTail})
	if err != nil {
		t.Fatalf("marshal exit event: %v", err)
	}
	return data
}

// TestHandleRemoteExitRestartsInPlaceAndNotifiesObserver ist das
// Remote-Pendant zu TestLauncherAutoRestartsCrashedInstanceInPlace:
// dieselbe Instanz-ID, hochgezähltes RestartCount, instance.restarted-
// Event, RestartObserver benachrichtigt — nur über ein Remote-Start-
// Kommando statt eines lokalen os/exec-Aufrufs.
func TestHandleRemoteExitRestartsInPlaceAndNotifiesObserver(t *testing.T) {
	shortCrashRestartTiming(t, 10*time.Millisecond, time.Minute)
	fake := &fakeNATSRequester{response: remoteResponse{OK: true, PID: 4242}}
	pub := &recordingPublisher{}
	obs := &recordingRestartObserver{}
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), pub, fake, nil)
	l.SetRestartObserver(obs)

	inst, err := l.Start("omp-source", "", "host-1", map[string]string{"OMP_WIDTH": "1280"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	fake.response = remoteResponse{OK: true, PID: 9999}
	l.HandleRemoteExit("host-1", exitEventJSON(t, inst.ID, 1, "boom"))

	list := l.List()
	if len(list) != 1 || list[0].ID != inst.ID {
		t.Fatalf("List() = %+v, want one entry for %s (restart-in-place)", list, inst.ID)
	}
	if list[0].Crashed {
		t.Errorf("List()[0].Crashed = true, want false after a successful auto-restart")
	}
	if list[0].RestartCount != 1 {
		t.Errorf("List()[0].RestartCount = %d, want 1", list[0].RestartCount)
	}
	if list[0].PID != 9999 {
		t.Errorf("List()[0].PID = %d, want 9999 (from the restart response)", list[0].PID)
	}

	var sent remoteCommand
	if err := json.Unmarshal(fake.lastPayload, &sent); err != nil {
		t.Fatalf("payload not valid JSON: %v", err)
	}
	if sent.Action != "start" || sent.Type != "omp-source" || sent.InstanceID != inst.ID {
		t.Errorf("sent restart command = %+v, unexpected", sent)
	}
	if sent.ExtraEnv["OMP_WIDTH"] != "1280" {
		t.Errorf("sent restart command ExtraEnv = %+v, want OMP_WIDTH=1280 (replayed from the original start)", sent.ExtraEnv)
	}

	events := pub.snapshot()
	foundRestarted := false
	for _, e := range events {
		if e.Type == "instance.restarted" && strings.Contains(string(e.Data), inst.ID) {
			foundRestarted = true
		}
	}
	if !foundRestarted {
		t.Errorf("Broadcast events = %+v, want an instance.restarted event containing %s", events, inst.ID)
	}

	obsIDs := obs.snapshot()
	if len(obsIDs) != 1 || obsIDs[0] != inst.ID {
		t.Errorf("RestartObserver.InstanceRestarted calls = %v, want exactly [%s]", obsIDs, inst.ID)
	}
}

// TestHandleRemoteExitCrashLoopBrakeStopsAutoRestarting ist das
// Remote-Pendant zu TestLauncherCrashLoopBrakeStopsAutoRestarting.
func TestHandleRemoteExitCrashLoopBrakeStopsAutoRestarting(t *testing.T) {
	shortCrashRestartTiming(t, time.Millisecond, time.Minute)
	origMax := maxCrashRestarts.Load()
	maxCrashRestarts.Store(2)
	t.Cleanup(func() { maxCrashRestarts.Store(origMax) })

	fake := &fakeNATSRequester{response: remoteResponse{OK: true, PID: 1111}}
	pub := &recordingPublisher{}
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), pub, fake, nil)

	inst, err := l.Start("omp-source", "", "host-1", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	// maxCrashRestarts=2: die ersten beiden Exit-Events lösen noch einen
	// Neustart aus, das dritte trifft auf die Bremse.
	l.HandleRemoteExit("host-1", exitEventJSON(t, inst.ID, 1, "crash 1"))
	l.HandleRemoteExit("host-1", exitEventJSON(t, inst.ID, 1, "crash 2"))
	l.HandleRemoteExit("host-1", exitEventJSON(t, inst.ID, 1, "crash 3"))

	list := l.List()
	if len(list) != 1 || list[0].ID != inst.ID {
		t.Fatalf("List() = %+v, want one entry for %s", list, inst.ID)
	}
	if !list[0].Crashed {
		t.Errorf("List()[0].Crashed = false after exceeding maxCrashRestarts, want true")
	}
	if !strings.Contains(list[0].CrashMessage, "Crash-Loop erkannt") {
		t.Errorf("CrashMessage = %q, want it to mention the crash-loop brake", list[0].CrashMessage)
	}

	events := pub.snapshot()
	foundCrashed := false
	for _, e := range events {
		if e.Type == "instance.crashed" && strings.Contains(string(e.Data), inst.ID) {
			foundCrashed = true
		}
	}
	if !foundCrashed {
		t.Errorf("Broadcast events = %+v, want an instance.crashed event containing %s", events, inst.ID)
	}
}

// TestHandleRemoteExitIgnoresUnknownInstance — ein Exit-Event für eine
// nicht (mehr) getrackte Instanz (z. B. bereits per Stop() entfernt,
// Race zwischen Stop() und Prozessende) darf keinen Neustart auslösen.
func TestHandleRemoteExitIgnoresUnknownInstance(t *testing.T) {
	fake := &fakeNATSRequester{response: remoteResponse{OK: true, PID: 1}}
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, fake, nil)

	l.HandleRemoteExit("host-1", exitEventJSON(t, "does-not-exist", 1, ""))

	if fake.lastSubject != "" {
		t.Errorf("lastSubject = %q, want no command sent for an unknown instance", fake.lastSubject)
	}
	if len(l.List()) != 0 {
		t.Errorf("List() = %+v, want empty", l.List())
	}
}

// TestHandleRemoteExitIgnoresEventFromWrongHost — Vertrauensgrenze:
// ein Exit-Event, dessen Subject-hostID nicht zum HostID der getrackten
// Instanz passt, wird ignoriert (kein Host kann im Namen eines anderen
// Hosts einen Neustart auslösen).
func TestHandleRemoteExitIgnoresEventFromWrongHost(t *testing.T) {
	fake := &fakeNATSRequester{response: remoteResponse{OK: true, PID: 1}}
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, fake, nil)

	inst, err := l.Start("omp-source", "", "host-1", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	fake.lastSubject = "" // Start() selbst hat schon ein Kommando gesendet — zurücksetzen

	l.HandleRemoteExit("host-2", exitEventJSON(t, inst.ID, 1, ""))

	if fake.lastSubject != "" {
		t.Errorf("lastSubject = %q, want no restart command sent for an event from the wrong host", fake.lastSubject)
	}
	list := l.List()
	if len(list) != 1 || list[0].Crashed {
		t.Errorf("List() = %+v, want the instance untouched (not marked crashed) by a foreign-host event", list)
	}
}

// TestHandleRemoteExitStopDuringBackoffSkipsRestart — Stop() während
// des crashRestartBackoff-Delays muss den Neustart verhindern (gleiche
// Race-Absicherung wie supervise()'s lokaler Pfad).
func TestHandleRemoteExitStopDuringBackoffSkipsRestart(t *testing.T) {
	shortCrashRestartTiming(t, 200*time.Millisecond, time.Minute)
	fake := &fakeNATSRequester{response: remoteResponse{OK: true, PID: 1}}
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, fake, nil)

	inst, err := l.Start("omp-source", "", "host-1", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	done := make(chan struct{})
	go func() {
		l.HandleRemoteExit("host-1", exitEventJSON(t, inst.ID, 1, ""))
		close(done)
	}()

	time.Sleep(20 * time.Millisecond) // sicherstellen, dass HandleRemoteExit schon im Backoff-Sleep steckt
	if err := l.Stop(inst.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	<-done

	if len(l.List()) != 0 {
		t.Errorf("List() = %+v, want empty (Stop() during backoff must win)", l.List())
	}
}

// GPU je lokaler Instanz und Host-Pool kommen aus gpuProbe (hier ein
// Fake: kein nvidia-smi nötig). Ohne Messung bleibt alles nil.
func TestLauncherSampleLocalGPU(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)
	inst, err := l.Start("sleepy", "", "", nil)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = l.Stop(inst.ID) })

	l.gpuProbe = func(context.Context) gpu.Result { return gpu.Result{} }
	l.sampleLocalResources()
	time.Sleep(20 * time.Millisecond)
	l.sampleLocalResources()
	if l.LocalGPU() != nil || l.List()[0].GPUPercent != nil {
		t.Fatalf("ohne Messung darf nichts gesetzt sein: %+v / %+v", l.LocalGPU(), l.List()[0])
	}

	l.gpuProbe = func(context.Context) gpu.Result {
		return gpu.Result{
			Host:    &gpu.HostSample{Count: 2, UtilPercent: 30, MemUsed: 4 << 30, MemTotal: 16 << 30},
			Procs:   map[int]gpu.Proc{inst.PID: {SM: 25, FB: 2 << 30, HasFB: true}},
			Parents: map[int]int{},
		}
	}
	l.sampleLocalResources()
	time.Sleep(20 * time.Millisecond)
	l.sampleLocalResources()
	got := l.List()[0]
	if got.GPUPercent == nil || *got.GPUPercent != 25 || got.GPUMemBytes == nil || *got.GPUMemBytes != 2<<30 {
		t.Errorf("instance gpu = %v / %v", got.GPUPercent, got.GPUMemBytes)
	}
	if lg := l.LocalGPU(); lg == nil || lg.Count != 2 || lg.MemTotal != 16<<30 {
		t.Errorf("LocalGPU = %+v", lg)
	}
}

// TestRestoreLocalRestartsDeadInstanceUnderSameID — Reboot-Fall: eine persistierte, nicht mehr
// laufende Instanz kommt mit derselben ID/demselben Label wieder; eine fremde Herkunft (anderer
// Orchestrator im Cluster) bleibt unberührt.
func TestRestoreLocalRestartsDeadInstanceUnderSameID(t *testing.T) {
	disableAutoRestart(t)
	store := newFakeInstanceStore()
	_ = store.Put(Instance{ID: "mine-1", Type: "sleepy", Label: "Meine Quelle", PID: 999999999, Origin: "http://me:8000"})
	_ = store.Put(Instance{ID: "legacy-1", Type: "sleepy", Label: "Alt ohne Origin", PID: 999999998})
	_ = store.Put(Instance{ID: "other-1", Type: "sleepy", Label: "Fremd", PID: 999999997, Origin: "http://other:8000"})
	_ = store.Put(Instance{ID: "crashed-1", Type: "sleepy", Label: "Abgestürzt", PID: 999999996, Crashed: true, Origin: "http://me:8000"})

	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", store, nil, nil, testCatalogStore(t))
	if got := l.List(); len(got) != 0 {
		t.Fatalf("List() before restore = %+v, want empty", got)
	}
	l.SetOrchestratorURL("http://me:8000")
	l.RestoreLocal()
	defer func() { _ = l.Stop("mine-1"); _ = l.Stop("legacy-1") }()

	byID := map[string]Instance{}
	for _, in := range l.List() {
		byID[in.ID] = in
	}
	for _, id := range []string{"mine-1", "legacy-1"} {
		in, ok := byID[id]
		if !ok || !processAlive(in.PID) || in.Crashed {
			t.Errorf("instance %s not restored alive: %+v (found=%v)", id, in, ok)
		}
	}
	if byID["mine-1"].Label != "Meine Quelle" {
		t.Errorf("label = %q, want %q", byID["mine-1"].Label, "Meine Quelle")
	}
	if _, ok := byID["other-1"]; ok {
		t.Errorf("foreign-origin instance must not be restored by this orchestrator")
	}
	if _, ok := byID["crashed-1"]; ok {
		t.Errorf("crashed instance must not be restored")
	}
	if _, ok := store.data["other-1"]; !ok {
		t.Errorf("foreign-origin row must stay in the store")
	}
}

// stubImageRemoval ersetzt `podman rmi` durch eine Aufzeichnung und liefert die Liste der gelöschten Images.
func stubImageRemoval(t *testing.T) *[]string {
	t.Helper()
	var removed []string
	orig := removeContainerImage
	removeContainerImage = func(image string) error {
		removed = append(removed, image)
		return nil
	}
	t.Cleanup(func() { removeContainerImage = orig })
	return &removed
}

// Deinstallation: Das Image eines importierten Nodes verschwindet mit dem Katalogeintrag — außer ein anderer Eintrag nutzt es noch.
func TestRemoveCatalogEntryDeletesItsImageUnlessAnotherEntryUsesIt(t *testing.T) {
	removed := stubImageRemoval(t)
	l := newWithStore(nil, "http://localhost:8010", "nats://localhost:4222", newFakeInstanceStore(), nil, nil, testCatalogStore(t))
	add := func(typ, version, image string) {
		e := CatalogEntry{Vendor: "Acme", SoftwareVersion: "1", License: "MIT", Type: typ, Version: version, Runner: runnerPodman, Image: image}
		if err := l.catalog.Put(e); err != nil {
			t.Fatal(err)
		}
		l.importedCatalog[catalogKey(typ, version)] = e
	}
	add("pkg", "1", "localhost/pkg:1")
	add("pkg", "2", "localhost/pkg:shared")
	add("other", "", "localhost/pkg:shared")

	if err := l.RemoveCatalogEntry("pkg", "1"); err != nil {
		t.Fatal(err)
	}
	if len(*removed) != 1 || (*removed)[0] != "localhost/pkg:1" {
		t.Fatalf("gelöschte Images = %v, want [localhost/pkg:1]", *removed)
	}
	if err := l.RemoveCatalogEntry("pkg", "2"); err != nil {
		t.Fatal(err)
	}
	if len(*removed) != 1 {
		t.Fatalf("geteiltes Image wurde gelöscht: %v", *removed)
	}
	if err := l.RemoveCatalogEntry("other", ""); err != nil {
		t.Fatal(err)
	}
	if len(*removed) != 2 || (*removed)[1] != "localhost/pkg:shared" {
		t.Fatalf("gelöschte Images = %v, want das geteilte Image nach dem letzten Eintrag", *removed)
	}
}

// Das Datenvolumen eines Typs verschwindet erst mit dessen letzter importierter Version.
func TestRemoveCatalogEntryDeletesDataVolumeWithLastVersion(t *testing.T) {
	stubImageRemoval(t)
	var vols []string
	orig := removeDataVolume
	removeDataVolume = func(nodeType string) error { vols = append(vols, nodeType); return nil }
	t.Cleanup(func() { removeDataVolume = orig })
	l := newWithStore(nil, "http://localhost:8010", "nats://localhost:4222", newFakeInstanceStore(), nil, nil, testCatalogStore(t))
	for _, v := range []string{"1", "2"} {
		e := CatalogEntry{Vendor: "Acme", SoftwareVersion: "1", License: "MIT", Type: "svc", Version: v, Runner: runnerPodman, Image: "localhost/svc:" + v, DataDir: "/data"}
		if err := l.catalog.Put(e); err != nil {
			t.Fatal(err)
		}
		l.importedCatalog[catalogKey("svc", v)] = e
	}
	if err := l.RemoveCatalogEntry("svc", "1"); err != nil {
		t.Fatal(err)
	}
	if len(vols) != 0 {
		t.Fatalf("Volume zu früh gelöscht: %v", vols)
	}
	if err := l.RemoveCatalogEntry("svc", "2"); err != nil {
		t.Fatal(err)
	}
	if len(vols) != 1 || vols[0] != "svc" {
		t.Fatalf("gelöschte Volumes = %v, want [svc]", vols)
	}
}

// Container-Messung: CPU-Zeit und Speicher kommen aus der cgroup des Containers.
func TestContainerUsageReadsCgroup(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/cpu.stat", []byte("usage_usec 2500000\nuser_usec 2000000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/memory.current", []byte("123456789\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ticks, rss, err := containerUsage(dir)
	if err != nil || ticks != 250 || rss != 123456789 {
		t.Fatalf("ticks=%d rss=%d err=%v, want 250 / 123456789 / nil", ticks, rss, err)
	}
}

// Ohne eigene cgroup zählt der Prozessbaum: der eigene Prozess liefert CPU-Zeit und Speicher.
func TestProcessTreeUsageIncludesOwnProcess(t *testing.T) {
	_, rss, err := processTreeUsage(os.Getpid())
	if err != nil || rss == 0 {
		t.Fatalf("rss=%d err=%v, want >0 / nil", rss, err)
	}
}

// Ohne Anbieter, Version oder Lizenz kein Import; nativ ist nur, was als eigener Node mitgeliefert wird.
func TestCatalogOriginRequiredAndComputed(t *testing.T) {
	l := newWithStore([]CatalogEntry{{Type: "omp-own", Runner: "process", Command: []string{"true"}}, {Type: "mxl-x", Runner: runnerPodman, Image: "x:1", Foreign: true}},
		"http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, testCatalogStore(t))
	for _, e := range []CatalogEntry{
		{Type: "a", Runner: runnerPodman, Image: "a:1", SoftwareVersion: "1", License: "MIT"},
		{Type: "a", Runner: runnerPodman, Image: "a:1", Vendor: "Acme", License: "MIT"},
		{Type: "a", Runner: runnerPodman, Image: "a:1", Vendor: "Acme", SoftwareVersion: "1", License: " "},
	} {
		if err := l.ImportCatalogEntry(e); err != ErrCatalogMissingOrigin {
			t.Errorf("ImportCatalogEntry(%+v) = %v, want ErrCatalogMissingOrigin", e, err)
		}
	}
	cat := l.Catalog()
	if cat[0].Origin != "native" || cat[0].Vendor != "OpenMediaPlatform" || cat[0].License != "Apache-2.0" || cat[0].SoftwareVersion == "" {
		t.Errorf("own node: %+v", cat[0])
	}
	if cat[1].Origin != "third-party" || cat[1].Vendor != "" || cat[1].License != "" {
		t.Errorf("foreign node must not be claimed as ours: %+v", cat[1])
	}
}

// Eigene Container-Pakete gelten als nativ; früher importierte Einträge lassen sich um die Herkunft ergänzen, sonst nichts.
func TestCatalogOwnPackageAndOriginBackfill(t *testing.T) {
	store := testCatalogStore(t)
	old := CatalogEntry{Type: "mxl-y", Label: "Y", Runner: runnerPodman, Image: "y:1", Foreign: true}
	pkg := CatalogEntry{Type: "omp-z-pkg", Runner: runnerPodman, Image: "localhost/omp-z:v1", Version: "v1"}
	for _, e := range []CatalogEntry{old, pkg} {
		if err := store.Put(e); err != nil {
			t.Fatal(err)
		}
	}
	l := newWithStore(nil, "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, store)
	changed := old
	changed.Label, changed.Vendor, changed.SoftwareVersion, changed.License = "anders", "Acme", "1", "MIT"
	if err := l.ImportCatalogEntry(changed); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	got := map[string]CatalogEntry{}
	for _, e := range l.Catalog() {
		got[e.Type] = e
	}
	if y := got["mxl-y"]; y.Vendor != "Acme" || y.License != "MIT" || y.Label != "Y" || y.Origin != "third-party" {
		t.Errorf("mxl-y = %+v", y)
	}
	if z := got["omp-z-pkg"]; z.Origin != "native" || z.Vendor != "OpenMediaPlatform" || z.SoftwareVersion != "v1" || z.License != "Apache-2.0" {
		t.Errorf("own package = %+v", z)
	}
	if err := l.ImportCatalogEntry(changed); err != ErrCatalogTypeExists {
		t.Errorf("second import = %v, want ErrCatalogTypeExists", err)
	}
}

// Fremdfunktion auf einem Host: Port und Adresse kommen vom Agent; unbrauchbare Angaben landen nicht in URLs oder der CSP.
func TestApplyRemoteWeb(t *testing.T) {
	l := &Launcher{staticCatalog: []CatalogEntry{{Type: "ext", Foreign: true}, {Type: "own"}}}
	for _, tc := range []struct {
		typ, addr string
		port      int
		target    string
	}{
		{"ext", "10.0.0.7", 40001, "10.0.0.7:40001"},
		{"ext", "studio2.lan", 40001, "studio2.lan:40001"},
		{"ext", "boese; script-src *", 40001, ""},
		{"ext", "a/b", 40001, ""},
		{"ext", "10.0.0.7", 0, ""},
		{"ext", "", 40001, ""},
		{"own", "10.0.0.7", 40001, ""},
	} {
		in := Instance{Type: tc.typ, HostID: "h1"}
		l.applyRemoteWeb(&in, remoteResponse{OK: true, Port: tc.port, Address: tc.addr})
		if got := in.WebTarget(); got != tc.target {
			t.Errorf("%s %q %d: %q, erwartet %q", tc.typ, tc.addr, tc.port, got, tc.target)
		}
	}
	if got := (Instance{WebPort: 40002}).WebTarget(); got != "127.0.0.1:40002" {
		t.Errorf("lokal: %q", got)
	}
}

// Ein Neustart auf dem Host darf den Launcher nicht verklemmen, auch wenn der Typ nicht im statischen Katalog steht
// (applyRemoteWeb sucht dann unter l.mu); eine ausbleibende Antwort gibt die Instanz nicht auf (Review 2026-12-23 F7).
func TestRemoteRestartNoDeadlockAndTimeoutStaysUnconfirmed(t *testing.T) {
	shortCrashRestartTiming(t, time.Millisecond, time.Minute)
	nc := &fakeNATSRequester{response: remoteResponse{OK: true, PID: 7}}
	store := newFakeInstanceStore()
	store.data["x"] = Instance{ID: "x", Type: "imported", Version: "1.0", HostID: "h", Crashed: true}
	l := newWithStore(nil, "", "", store, nil, nc, nil)
	l.mu.Lock()
	in := l.instances["x"]
	in.Crashed = false
	l.instances["x"] = in
	l.mu.Unlock()
	payload, _ := json.Marshal(remoteExitEvent{InstanceID: "x", ExitCode: 1})
	done := make(chan struct{})
	go func() { l.HandleRemoteExit("h", payload); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock")
	}

	nc.err = context.DeadlineExceeded
	l.HandleRemoteExit("h", payload)
	if got, _ := l.Get("x"); got.Crashed {
		t.Fatalf("unanswered restart must stay unconfirmed: %+v", got)
	}
	l.ReconcileRemote("h", []string{"x"})
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.rewireWhenSeen) != 0 {
		t.Fatal("seen instance must be rewired")
	}
}

// Verzeichnis (Kap. 111): nach einem Update gilt für Starts ohne Versionsangabe die neue Version, auch solange die alte noch benutzt
// wird; Importe von Hand können sich keine Verzeichnis-Herkunft geben (s. httpapi).
func TestSupersededVersionIsNotAmbiguous(t *testing.T) {
	l := newWithStore(nil, "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, nil)
	l.importedCatalog[catalogKey("fn", "1")] = CatalogEntry{Type: "fn", Version: "1", Runner: runnerPodman, Superseded: true}
	l.importedCatalog[catalogKey("fn", "2")] = CatalogEntry{Type: "fn", Version: "2", Runner: runnerPodman}
	if e, err := l.resolveCatalogEntry("fn", ""); err != nil || e.Version != "2" {
		t.Fatalf("%+v %v", e, err)
	}
	if e, ok := l.ImportedEntry("fn", ""); !ok || e.Version != "2" {
		t.Fatalf("%+v %v", e, ok)
	}
	if e, err := l.resolveCatalogEntry("fn", "1"); err != nil || e.Version != "1" {
		t.Fatalf("laufende Instanzen brauchen ihre alte Version: %+v %v", e, err)
	}
	delete(l.importedCatalog, catalogKey("fn", "2"))
	if e, err := l.resolveCatalogEntry("fn", ""); err != nil || e.Version != "1" {
		t.Fatalf("letzte verbliebene Version: %+v %v", e, err)
	}
}

func TestActivateCatalogVersionPersists(t *testing.T) {
	store := testCatalogStore(t)
	l := newWithStore(nil, "http://registry", "nats://nats", newFakeInstanceStore(), nil, nil, store)
	for _, v := range []string{"1", "2"} {
		e := CatalogEntry{Type: "fn-activate", Version: v, Runner: runnerPodman}
		if err := store.Put(e); err != nil {
			t.Fatal(err)
		}
		l.importedCatalog[catalogKey(e.Type, v)] = e
	}
	if err := l.ActivateCatalogVersion("fn-activate", "3"); err != ErrCatalogTypeNotImported {
		t.Fatalf("%v", err)
	}
	for _, active := range []string{"2", "1"} {
		if err := l.ActivateCatalogVersion("fn-activate", active); err != nil {
			t.Fatal(err)
		}
		all, _ := store.List()
		for _, e := range all {
			if e.Type == "fn-activate" && e.Superseded != (e.Version != active) {
				t.Errorf("aktiv %s: %s superseded=%v", active, e.Version, e.Superseded)
			}
		}
	}
}

// Eine Fremdfunktion bekommt weder den Startschlüssel noch die NATS-Adresse.
func TestForeignContainerGetsNoPlatformSecrets(t *testing.T) {
	dir := t.TempDir()
	fake := dir + "/podman"
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" >> "+dir+"/args\necho cid\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := podmanrun.Binary
	podmanrun.Binary = fake
	defer func() { podmanrun.Binary = old }()
	for _, foreign := range []bool{true, false} {
		_ = os.Remove(dir + "/args")
		if _, _, err := runPodmanEntry(CatalogEntry{Type: "fn", Image: "x", Foreign: foreign}, "id", "l", "geheim", nil, "http://r", "http://o", "nats://u:p@n"); err != nil {
			t.Fatal(err)
		}
		args, _ := os.ReadFile(dir + "/args")
		if got := strings.Contains(string(args), "geheim") || strings.Contains(string(args), "u:p@n"); got == foreign {
			t.Errorf("foreign=%v: %s", foreign, args)
		}
	}
}
