package functiondirectory

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const registryDir = "../deploy/function-directory"

func validEntry(t *testing.T) Entry {
	t.Helper()
	data, err := os.ReadFile("cmd/omp-directory/template.json")
	if err != nil {
		t.Fatal(err)
	}
	var e Entry
	if err := decodeStrict(data, &e); err != nil {
		t.Fatal(err)
	}
	if err := e.Check(Options{}); err == nil || !strings.Contains(err.Error(), "template") {
		t.Fatalf("Vorlage mit Platzhalter-Digest muss abgewiesen werden: %v", err)
	}
	e.Versions[0].Image.Digest = "sha256:" + strings.Repeat("ab", 32)
	if err := e.Check(Options{}); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestShippedDirectoryIsValid(t *testing.T) {
	d, err := ReadDir(registryDir, Options{})
	if err != nil || len(d.Problems) != 0 || len(d.Entries) != 3 {
		t.Fatalf("%v %+v (%d Einträge)", err, d.Problems, len(d.Entries))
	}
	idx, err := d.Index("x")
	if err != nil {
		t.Fatal(err)
	}
	back, err := Parse(idx, Options{})
	if err != nil || !reflect.DeepEqual(back.Entries, d.Entries) {
		t.Fatalf("index.json gibt den Ordner nicht wieder: %v", err)
	}
	a, _ := os.ReadFile("cmd/omp-directory/template.json")
	b, _ := os.ReadFile(registryDir + "/template.json")
	if !bytes.Equal(a, b) {
		t.Error("template.json im Verzeichnis und im Werkzeug sind verschieden")
	}
}

func TestCheckRejects(t *testing.T) {
	for name, change := range map[string]func(*Entry){
		"reservierte Kennung":      func(e *Entry) { e.ID = "omp-source" },
		"Pfad in Kennung":          func(e *Entry) { e.ID = "../x" },
		"javascript-Link":          func(e *Entry) { e.Author.URL = "javascript:alert(1)" },
		"http-Link":                func(e *Entry) { e.Project.URL = "http://example.org/" },
		"Link mit Zugangsdaten":    func(e *Entry) { e.Project.URL = "https://a:b@example.org/" },
		"Schreibrichtung":          func(e *Entry) { e.Name = "abc\u202egnp" },
		"Steuerzeichen":            func(e *Entry) { e.Summary["en"] = "a\x1b[2J" },
		"kein Englisch":            func(e *Entry) { e.Summary = Text{"de": "nur deutsch"} },
		"OMP-Variable":             func(e *Entry) { e.Versions[0].Run.Env["OMP_MXL_DOMAIN_NAME"] = "geheim" },
		"OMP-Variable klein":       func(e *Entry) { e.Versions[0].Run.Env["omp_x"] = "1" },
		"Variable mit =":           func(e *Entry) { e.Versions[0].Run.Env["A=B"] = "1" },
		"unbekannter Platzhalter":  func(e *Entry) { e.Versions[0].Run.Env["A"] = "{{secret}}" },
		"Mount-Optionen":           func(e *Entry) { e.Versions[0].Run.DataDir = "/config:exec" },
		"Pfad mit ..":              func(e *Entry) { e.Versions[0].Run.MxlMountPath = "/a/../proc" },
		"Pfad /proc":               func(e *Entry) { e.Versions[0].Run.DataDir = "/proc/1" },
		"freies Gerät":             func(e *Entry) { e.Versions[0].Run.GPU = "/dev/sda" },
		"Tag statt Digest":         func(e *Entry) { e.Versions[0].Image.Digest = "latest" },
		"Option als Image":         func(e *Entry) { e.Versions[0].Image.Repository = "--privileged/x" },
		"Image ohne Registry":      func(e *Entry) { e.Versions[0].Image.Repository = "library/busybox" },
		"Image auf IP":             func(e *Entry) { e.Versions[0].Image.Repository = "169.254.169.254/x" },
		"Image auf localhost":      func(e *Entry) { e.Versions[0].Image.Repository = "localhost:5000/x" },
		"gleiche Version doppelt":  func(e *Entry) { e.Versions = append(e.Versions, e.Versions[0]) },
		"mxlDomain ohne mxlAccess": func(e *Entry) { e.Versions[0].Run.MxlAccess, e.Versions[0].Run.MxlMountPath = false, "" },
	} {
		e := validEntry(t)
		change(&e)
		if err := e.Check(Options{}); err == nil {
			t.Errorf("%s: wurde angenommen", name)
		}
	}
	e := validEntry(t)
	e.Versions[0].Image.Repository = "10.0.0.5:5000/media/x"
	if err := e.Check(Options{Internal: true}); err != nil {
		t.Errorf("interne Registry: %v", err)
	}
}

// Ein unbekanntes Feld (z. B. ein erfundenes "privileged") darf nie stillschweigend übergangen werden, und ein schlechter Eintrag
// macht die übrigen nicht unbrauchbar.
func TestUnknownFieldAndIsolation(t *testing.T) {
	e := validEntry(t)
	good, _ := json.Marshal(e)
	bad := bytes.Replace(bytes.Replace(good, []byte(`"contract"`), []byte(`"privileged":true,"contract"`), 1), []byte(`"id":"my-function"`), []byte(`"id":"evil"`), 1)
	doc := fmt.Sprintf(`{"schemaVersion":1,"name":"t","functions":[%s,%s,%s]}`, good, bad, good)
	d, err := Parse([]byte(doc), Options{})
	if err != nil || len(d.Entries) != 1 || len(d.Problems) != 2 {
		t.Fatalf("%v %+v", err, d.Problems)
	}
	if one, err := Parse(good, Options{}); err != nil || len(one.Entries) != 1 {
		t.Fatalf("Einzeldatei: %v", err)
	}
	for _, s := range []string{``, `[]`, `{}`, `<html>`, `{"schemaVersion":2,"name":"x","functions":[]}`} {
		if _, err := Parse([]byte(s), Options{}); err == nil {
			t.Errorf("%q angenommen", s)
		}
	}
	if _, err := Parse(make([]byte, MaxDocumentBytes+1), Options{}); err == nil {
		t.Error("zu großes Dokument angenommen")
	}
}

func TestReadDirStaysInside(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(outside, "s.json"), []byte(`{"secret":1}`), 0o644)
	_ = os.Mkdir(filepath.Join(dir, "functions"), 0o755)
	_ = os.Symlink(filepath.Join(outside, "s.json"), filepath.Join(dir, "functions", "s.json"))
	d, err := ReadDir(dir, Options{})
	if err != nil || len(d.Entries) != 0 || len(d.Problems) != 1 || strings.Contains(d.Problems[0].Error, "secret") {
		t.Fatalf("%v %+v", err, d)
	}
}

func TestPermissionsAndFingerprint(t *testing.T) {
	e := validEntry(t)
	v := e.Versions[0]
	want := []string{"data-volume", "extra-port", "host-network", "keep-id", "mxl-write"}
	if got := v.Run.Permissions(); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	before := e.Fingerprint(v)
	v.Run.GPU = "nvidia"
	if e.Fingerprint(v) == before {
		t.Error("Fingerabdruck übersieht eine Änderung der Rechte")
	}
	if err := Unchanged(e, e); err != nil {
		t.Error(err)
	}
	changed := validEntry(t)
	changed.Versions[0].Run.HostNetwork = false
	if Unchanged(e, changed) == nil {
		t.Error("geänderte Startangaben einer veröffentlichten Version angenommen")
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range [][2]string{{"1.2.3", "1.10.0"}, {"1.0.0-rc1", "1.0.0"}, {"1.0.0-rc1", "1.0.0-rc2"}, {"1", "1.0.1"}, {"v0.13.0", "0.14.0"}} {
		if CompareVersions(c[0], c[1]) >= 0 || CompareVersions(c[1], c[0]) <= 0 {
			t.Errorf("%s < %s erwartet", c[0], c[1])
		}
	}
	if CompareVersions("1.0", "1.0.0") != 0 {
		t.Error("1.0 = 1.0.0")
	}
}

func digestOf(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

// Registry mit Anmeldeablauf, Manifest-Liste und Archivprüfung in einem Durchgang.
func TestRegistryChainAndArchive(t *testing.T) {
	id := "sha256:" + strings.Repeat("c1", 32)
	man := []byte(`{"config":{"digest":"` + id + `"},"layers":[{"size":40},{"size":2}]}`)
	idx := []byte(`{"manifests":[{"digest":"` + digestOf(man) + `","platform":{"os":"linux","architecture":"amd64"}}]}`)
	mux := http.NewServeMux()
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"token":"T"}`) })
	mux.HandleFunc("/v2/me/x/manifests/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer T" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+srv.URL+`/token",service="s",scope="repository:me/x:pull"`)
			w.WriteHeader(401)
			return
		}
		if strings.HasSuffix(r.URL.Path, digestOf(man)) {
			_, _ = w.Write(man)
			return
		}
		_, _ = w.Write(idx)
	})
	reg := Registry{Client: srv.Client()}
	img := Image{Repository: strings.TrimPrefix(srv.URL, "https://") + "/me/x", Tag: "1", Digest: digestOf(idx)}
	in, err := reg.Inspect(context.Background(), img.Repository, "1")
	if err != nil || in.Digest != img.Digest || in.SizeBytes != 42 || len(in.Arch) != 1 {
		t.Fatalf("%v %+v", err, in)
	}
	if _, _, err := reg.Manifest(context.Background(), img.Repository, "sha256:"+strings.Repeat("0", 64)); err == nil {
		t.Error("falscher Inhalt zum Digest angenommen")
	}
	chain, err := reg.Chain(context.Background(), img, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ImageID(img.Digest, "amd64", chain); err != nil || got != id {
		t.Fatalf("%v %s", err, got)
	}
	if _, err := ImageID(img.Digest, "amd64", [][]byte{idx, []byte(`{"config":{"digest":"` + digestOf(idx) + `"}}`)}); err == nil {
		t.Error("untergeschobenes Manifest angenommen")
	}

	dir := t.TempDir()
	_ = os.Mkdir(filepath.Join(dir, "images"), 0o755)
	archive := func(tags string) OfflineImage {
		var b bytes.Buffer
		w := tar.NewWriter(&b)
		body := []byte(`[{"Config":"` + strings.TrimPrefix(id, "sha256:") + `.json","RepoTags":` + tags + `}]`)
		_ = w.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o644, Size: int64(len(body))})
		_, _ = w.Write(body)
		_ = w.Close()
		_ = os.WriteFile(filepath.Join(dir, "images", "x.tar"), b.Bytes(), 0o644)
		return OfflineImage{Digest: img.Digest, Arch: "amd64", File: "x.tar", SHA256: strings.TrimPrefix(digestOf(b.Bytes()), "sha256:"), Manifests: chain}
	}
	if _, got, err := VerifyArchive(dir, img, archive(`[]`)); err != nil || got != id {
		t.Fatalf("%v %s", err, got)
	}
	if _, _, err := VerifyArchive(dir, img, archive(`["localhost/omp-intercom:1"]`)); err == nil {
		t.Error("Archiv mit fremdem Namen angenommen")
	}
	o := archive(`[]`)
	o.SHA256 = strings.Repeat("0", 64)
	if _, _, err := VerifyArchive(dir, img, o); err == nil {
		t.Error("falsche Prüfsumme angenommen")
	}
	o.File = "../x.tar"
	if _, _, err := VerifyArchive(dir, img, o); err == nil {
		t.Error("Pfad nach außen angenommen")
	}
}
