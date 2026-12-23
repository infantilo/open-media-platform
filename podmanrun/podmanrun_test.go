package podmanrun

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestRewriteForContainer(t *testing.T) {
	if got := RewriteForContainer("http://127.0.0.1:8010/x"); got != "http://host.containers.internal:8010/x" {
		t.Fatal(got)
	}
	if got := RewriteForContainer("nats://10.0.0.5:4222"); got != "nats://10.0.0.5:4222" {
		t.Fatal(got)
	}
}

func TestBuildArgsDefaultAndOptIns(t *testing.T) {
	e := Entry{Type: "t", Image: "img:1", Command: []string{"run", "--x"}, Env: map[string]string{"A": "1"}}
	p := Params{ID: "i1", Label: "L", RegistryURL: "http://127.0.0.1:8010", NatsURL: "nats://127.0.0.1:4222", OrchestratorURL: "http://127.0.0.1:8000", LaunchSecret: "s"}
	a := strings.Join(BuildArgs(e, p, 5555, 0), " ")
	for _, want := range []string{"run -d --rm --name omp-i1", "-p 5555:5555", "OMP_HOST=127.0.0.1", "OMP_PORT=5555", "OMP_REGISTRY_URL=http://host.containers.internal:8010", "OMP_LAUNCH_SECRET=s", "A=1", "img:1 run --x"} {
		if !strings.Contains(a, want) {
			t.Errorf("fehlt %q in %s", want, a)
		}
	}
	for _, not := range []string{"--network=host", "-v "} {
		if strings.Contains(a, not) {
			t.Errorf("unerwartet %q in %s", not, a)
		}
	}
	e.HostNetwork, e.MxlAccess, e.DataDir, e.ExtraPort = true, true, "/data", true
	p.AdvertiseHost = "10.1.2.3"
	a = strings.Join(BuildArgs(e, p, 5555, 6666), " ")
	for _, want := range []string{"--network=host", "omp-data-t:/data", "OMP_HOST=10.1.2.3", "OMP_EXTRA_PORT=6666", "OMP_REGISTRY_URL=http://127.0.0.1:8010"} {
		if !strings.Contains(a, want) {
			t.Errorf("fehlt %q in %s", want, a)
		}
	}
	if strings.Contains(a, "-p 5555") {
		t.Errorf("Host-Netz darf keine Port-Veröffentlichung haben: %s", a)
	}
}

// fakePodman schreibt ein Skript, das seine Argumente protokolliert.
func fakePodman(t *testing.T, stdout string, exit int) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\nprintf '%s' '" + stdout + "'\nexit " + string(rune('0'+exit)) + "\n"
	bin := filepath.Join(dir, "podman")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := Binary
	Binary = bin
	t.Cleanup(func() { Binary = old })
	return log
}

func TestRunStopWaitRunning(t *testing.T) {
	log := fakePodman(t, "cid123", 0)
	id, port, err := Run(Entry{Type: "t", Image: "img"}, Params{ID: "x"})
	if err != nil || id != "cid123" || port == 0 {
		t.Fatalf("Run: %q %d %v", id, port, err)
	}
	if err := Stop("cid123", 0); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "stop --time 1 cid123") {
		t.Fatalf("log: %s", b)
	}
}

func TestRunError(t *testing.T) {
	fakePodman(t, "", 1)
	if _, _, err := Run(Entry{Type: "t", Image: "img"}, Params{ID: "x"}); err == nil {
		t.Fatal("Fehler erwartet")
	}
}

func TestDomainPathAndBuildArgs(t *testing.T) {
	t.Setenv("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl")
	for name, want := range map[string]string{"test": "/dev/shm/omp-mxl-test", "studio-2": "/dev/shm/omp-mxl-studio-2"} {
		if got, ok := DomainPath(name); !ok || got != want {
			t.Errorf("DomainPath(%q) = %q, %v", name, got, ok)
		}
	}
	for _, bad := range []string{"", "default", "Test", "1a", "a--b", "../x", "a/b", "a-"} {
		if _, ok := DomainPath(bad); ok {
			t.Errorf("%q muss abgelehnt werden", bad)
		}
	}
	e := Entry{Type: "box", Image: "img", MxlAccess: true}
	args := strings.Join(BuildArgs(e, Params{ID: "i1", ExtraEnv: map[string]string{DomainNameKey: "test"}}, 1234, 0), " ")
	if !strings.Contains(args, "-v /dev/shm/omp-mxl-test:/dev/shm/omp-mxl-test") || !strings.Contains(args, "OMP_MXL_DOMAIN=/dev/shm/omp-mxl-test") {
		t.Errorf("Domain nicht eingehängt: %s", args)
	}
	if strings.Contains(args, DomainNameKey) {
		t.Errorf("der Name darf nicht in die Container-Umgebung: %s", args)
	}
	plain := strings.Join(BuildArgs(e, Params{ID: "i1"}, 1234, 0), " ")
	if !strings.Contains(plain, "-v /dev/shm/omp-mxl:/dev/shm/omp-mxl") || strings.Contains(plain, "omp-mxl-") {
		t.Errorf("Standard unverändert: %s", plain)
	}
}

func TestDomainID(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-9a-f][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	a, b := DomainID("default"), DomainID("studio")
	if !re.MatchString(a) || !re.MatchString(b) {
		t.Fatalf("keine gültige BCP-007-03-UUID: %s %s", a, b)
	}
	if a == b || a != DomainID("default") {
		t.Errorf("IDs müssen stabil und je Domain verschieden sein: %s %s", a, b)
	}
	if a[14] != '5' {
		t.Errorf("Version 5 erwartet: %s", a)
	}
	m := map[string]string{DomainNameKey: "studio", TargetDomainNameKey: "test"}
	ApplyDomainEnv(m)
	if m["OMP_MXL_DOMAIN_ID"] != b || m["OMP_MXL_TARGET_DOMAIN_ID"] != DomainID("test") {
		t.Errorf("IDs fehlen: %v", m)
	}
	d := map[string]string{}
	ApplyDomainEnv(d)
	if d["OMP_MXL_DOMAIN_ID"] != a {
		t.Errorf("Standarddomain bekommt ihre ID: %v", d)
	}
}

// Ein Rechner mit abweichendem Pfad der Standarddomain: der Container bekommt genau den eingehängten Pfad genannt.
func TestMxlAccessNamesTheMountedDomain(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OMP_MXL_DOMAIN", dir)
	a := strings.Join(BuildArgs(Entry{Type: "t", Image: "i", MxlAccess: true}, Params{ID: "i1"}, 5555, 0), " ")
	for _, want := range []string{"-v " + dir + ":" + dir + ":z", "-e OMP_MXL_DOMAIN=" + dir + " "} {
		if !strings.Contains(a+" ", want) {
			t.Fatalf("fehlt %q in %s", want, a)
		}
	}
}

func TestBuildArgsForeignFunctionTemplates(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OMP_MXL_DOMAIN", dir)
	e := Entry{Type: "mxl-test-player", Image: "img:1", HostNetwork: true, ExtraPort: true, MxlAccess: true,
		MxlMountPath: "/Volumes/mxl", KeepID: true,
		Env: map[string]string{
			"WEB_PORT": "{{port}}", "NMOS_PORT": "{{extraPort}}", "NMOS_REGISTRY_ADDRESS": "{{registryHost}}",
			"NMOS_REGISTRY_PORT": "{{registryPort}}", "NMOS_HOST_ADDRESS": "{{host}}", "NMOS_SEED": "{{instance}}",
			"MXL_OUTPUT_DOMAIN_DIR": "{{mxlDomain}}", "MXL_OUTPUT_DOMAIN_ID": "{{domainID}}", "KEEP": "{{unbekannt}}"}}
	p := Params{ID: "i1", Label: "L", AdvertiseHost: "10.1.2.3", RegistryURL: "http://10.1.2.3:8010", NatsURL: "nats://10.1.2.3:4222"}
	a := strings.Join(BuildArgs(e, p, 5555, 6666), " ")
	for _, want := range []string{"--userns=keep-id", "-v " + dir + ":/Volumes/mxl:z", "WEB_PORT=5555", "NMOS_PORT=6666",
		"NMOS_REGISTRY_ADDRESS=10.1.2.3", "NMOS_REGISTRY_PORT=8010", "NMOS_HOST_ADDRESS=10.1.2.3", "NMOS_SEED=i1",
		"MXL_OUTPUT_DOMAIN_DIR=/Volumes/mxl", "MXL_OUTPUT_DOMAIN_ID=" + DomainDefinitionID(dir, "default"), "KEEP={{unbekannt}}"} {
		if !strings.Contains(a, want) {
			t.Errorf("fehlt %q in %s", want, a)
		}
	}
}

func TestUIOrigins(t *testing.T) {
	t.Setenv("OMP_WIDGET_ORIGINS", "")
	if got := UIOrigins(); got != "*" {
		t.Fatal(got)
	}
	t.Setenv("OMP_WIDGET_ORIGINS", "https://omp.example, https://x:9")
	if got := UIOrigins(); got != "https://omp.example https://x:9" {
		t.Fatal(got)
	}
}

func TestTemplatesOnlyExpandCatalogEnv(t *testing.T) {
	e := Entry{Type: "t", Image: "img:1", Env: map[string]string{"A": "{{port}}"}}
	p := Params{ID: "i1", Label: "L", ExtraEnv: map[string]string{"B": "{{port}}", "A2": "x"}, RegistryURL: "http://127.0.0.1:8010"}
	a := strings.Join(BuildArgs(e, p, 5555, 0), " ")
	if !strings.Contains(a, "A=5555") || !strings.Contains(a, "B={{port}}") {
		t.Fatal(a)
	}
}

// Der Platzhalter {{domainID}} muss zu domain_def.json passen (sonst starten Fremdfunktionen nicht).
func TestDomainDefinitionID(t *testing.T) {
	dir := t.TempDir()
	id := DomainDefinitionID(dir, "default")
	if again := DomainDefinitionID(dir, "default"); again != id || id == DomainID("default") {
		t.Fatalf("angelegte ID nicht stabil: %q %q", id, again)
	}
	if err := os.WriteFile(filepath.Join(dir, "domain_def.json"), []byte(`{"id":"ba126435-d280-41e0-ad29-2906407a0477"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := DomainDefinitionID(dir, "default"); got != "ba126435-d280-41e0-ad29-2906407a0477" {
		t.Fatalf("vorhandene Datei nicht gelesen: %q", got)
	}
}

func TestTemplateLibraryMount(t *testing.T) {
	t.Setenv("OMP_OGRAF_TEMPLATES", "/srv/vorlagen")
	for _, on := range []bool{true, false} {
		args := strings.Join(BuildArgs(Entry{Type: "x", Image: "img", TemplateLibrary: on}, Params{}, 1, 0), " ")
		if strings.Contains(args, "/srv/vorlagen:/data/templates:z") != on {
			t.Fatalf("on=%v: %s", on, args)
		}
	}
}

func TestBuildArgsGPU(t *testing.T) {
	old := driDir
	driDir = t.TempDir()
	defer func() { driDir = old }()
	node := driDir + "/renderD128"
	join := func(gpu string) string {
		return strings.Join(BuildArgs(Entry{Image: "img", GPU: gpu}, Params{ID: "i1"}, 4000, 0), " ")
	}
	if a := join(GPUNvidia); !strings.Contains(a, "--device nvidia.com/gpu=all") {
		t.Fatal(a)
	}
	if a := join(GPUDri); !strings.Contains(a, "--device "+driDir+" --group-add keep-groups") {
		t.Fatal("ohne Render-Knoten muss der Start scheitern, nicht ohne GPU laufen: " + a)
	}
	os.WriteFile(node, nil, 0o600)
	if a := join(GPUDri); !strings.Contains(a, "--device "+node+" --group-add keep-groups") {
		t.Fatal(a)
	}
	for _, v := range []string{"", "/dev/sda"} {
		if a := join(v); strings.Contains(a, "--device") {
			t.Fatalf("%q darf nichts durchreichen: %s", v, a)
		}
	}
	if ValidGPU("/dev/sda") || !ValidGPU("") || !ValidGPU("nvidia") {
		t.Fatal("ValidGPU")
	}
}
