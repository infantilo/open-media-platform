package httpapi

import (
	"bytes"
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/apidoc"
)

var updateAPIDoc = flag.Bool("update-api", false, "docs/api/openapi.json neu schreiben")

const apiDocFile = "../../../docs/api/openapi.json"

// Kap. 154: die Beschreibung entspricht dem Code; unverträgliche Änderungen lassen sich nicht einfach übernehmen.
func TestStableAPIDescription(t *testing.T) {
	got, err := apidoc.Document("OpenMediaPlatform (stabile Routen)", "1", StableOps())
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(apiDocFile)
	if err != nil && !(*updateAPIDoc && os.IsNotExist(err)) {
		t.Fatal(err)
	}
	if old != nil {
		breaking, err := apidoc.Breaking(old, got)
		if err != nil {
			t.Fatal(err)
		}
		if len(breaking) > 0 {
			t.Fatalf("unverträgliche Änderung an stabilen Routen (Zusage, docs/api/README.md):\n%s", strings.Join(breaking, "\n"))
		}
	}
	if *updateAPIDoc {
		if err := os.WriteFile(apiDocFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if !bytes.Equal(old, got) {
		t.Fatal("docs/api/openapi.json ist veraltet: go test ./internal/httpapi -run StableAPI -update-api")
	}
}

const referenceFile = "../../../docs/api/REFERENZ.md"

type docRoute struct{ Method, Path, Auth, Rights, Stability, Domain string }

func docRoutes(t *testing.T) []docRoute {
	raw, err := os.ReadFile("../../cmd/routetable/testdata/routes.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var out []docRoute
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func requiredRight(r docRoute) string {
	if _, verb, ok := strings.Cut(r.Auth, "verb:"); ok {
		return strings.ToLower(verb)
	}
	return r.Rights
}

// Beschriebene Rechte und Freigaben müssen denen der Routentabelle und der Dienst-Schranke entsprechen.
func TestAPIOpsMatchRoutesRightsAndScopes(t *testing.T) {
	routes := map[string]docRoute{}
	for _, r := range docRoutes(t) {
		routes[r.Method+" "+r.Path] = r
	}
	documented := map[string]apidoc.Op{}
	for _, o := range append(StableOps(), IntegrationOps()...) {
		key := o.Method + " " + o.Path
		documented[key] = o
		r, ok := routes[key]
		if !ok {
			t.Errorf("%s: beschrieben, aber nicht in der Routentabelle", key)
			continue
		}
		want := requiredRight(r)
		if strings.HasPrefix(o.Path, "/api/v1/admin/service-access") {
			want = "admin" // humanAdmin prüft im Handler
		}
		if o.Right != want {
			t.Errorf("%s: Recht %q beschrieben, Routentabelle %q", key, o.Right, want)
		}
		if o.ServiceScope != serviceRoutes[key].scope {
			t.Errorf("%s: Freigabe %q beschrieben, Schranke %q", key, o.ServiceScope, serviceRoutes[key].scope)
		}
	}
	for key := range serviceRoutes {
		if _, ok := documented[key]; !ok {
			t.Errorf("%s: für Dienste freigegeben, aber nicht beschrieben", key)
		}
	}
}

// reference baut die Liste aller Routen aus der Routentabelle.
func reference(routes []docRoute) string {
	var b strings.Builder
	b.WriteString("# Alle Routen des Orchestrators\n\nErzeugt aus der Routentabelle — nicht von Hand ändern (`go test ./internal/httpapi -run Reference -update-api`).\n" +
		"**Zugang:** `offen`, `Anmeldung` oder das nötige Recht. **Dienst:** Freigabe eines Dienstzugangs; leer = gesperrt.\n" +
		"**Stufe:** nur `stable` hat eine Zusage ([README](README.md)); Beschreibung der Felder: [openapi.json](openapi.json) und `GET /api/v1/openapi.json`.\n")
	sorted := slices.Clone(routes)
	group := func(p string) string {
		rest, ok := strings.CutPrefix(p, "/api/v1/")
		if !ok {
			return "außerhalb von /api/v1"
		}
		name, _, _ := strings.Cut(rest, "/")
		return name
	}
	slices.SortStableFunc(sorted, func(a, b docRoute) int {
		return cmp.Or(cmp.Compare(group(a.Path), group(b.Path)), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
	})
	last := ""
	for _, r := range sorted {
		if g := group(r.Path); g != last {
			last = g
			fmt.Fprintf(&b, "\n## %s\n\n| Methode | Pfad | Zugang | Dienst | Stufe |\n|---|---|---|---|---|\n", g)
		}
		access := requiredRight(r)
		switch {
		case access != "":
		case r.Auth == "none":
			access = "offen"
		case r.Auth == "auth":
			access = "Anmeldung"
		default:
			access = "eigene Prüfung"
		}
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s | %s |\n", r.Method, r.Path, access, serviceRoutes[r.Method+" "+r.Path].scope, r.Stability)
	}
	return b.String()
}

func TestAPIReferenceIsCurrent(t *testing.T) {
	got := reference(docRoutes(t))
	if *updateAPIDoc {
		if err := os.WriteFile(referenceFile, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if old, err := os.ReadFile(referenceFile); err != nil || string(old) != got {
		t.Fatal("docs/api/REFERENZ.md ist veraltet: go test ./internal/httpapi -run Reference -update-api")
	}
}
