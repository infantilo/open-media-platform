package main

// `update-bundle notices` sammelt die Lizenz- und Hinweistexte aller in die ausgelieferten Binaries einkompilierten
// Fremdbibliotheken (Rust-Crates, Go-Module samt Go-Standardbibliothek). MIT, BSD, Apache-2.0 und MPL-2.0 verlangen, dass
// diese Texte bzw. ein Quellverweis der Weitergabe von Binaries beiliegen. `pack -legal-dir` legt das Ergebnis ins Paket.

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var licenseFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|copyright|unlicense|patents)([-._].*)?$`)

type notice struct {
	name, license, source string
	dirs                  []string
}

// licenseTexts liest die Lizenzdateien aus dem ersten Verzeichnis, das welche enthält (auch im Unterordner LICENSES/).
func licenseTexts(dirs []string) []string {
	var out []string
	for _, dir := range dirs {
		for _, d := range []string{dir, filepath.Join(dir, "LICENSES")} {
			entries, _ := os.ReadDir(d)
			for _, e := range entries {
				if e.IsDir() || !(d != dir || licenseFile.MatchString(e.Name())) {
					continue
				}
				if b, err := os.ReadFile(filepath.Join(d, e.Name())); err == nil {
					out = append(out, strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n")))
				}
			}
		}
		if len(out) > 0 {
			break
		}
	}
	return out
}

// renderNotices: je Bibliothek ein Eintrag mit Verweisen auf die (zusammengefassten, nur einmal abgedruckten) Texte.
// Zweiter Rückgabewert: Bibliotheken, zu denen keine Lizenzdatei gefunden wurde.
func renderNotices(list []notice) (string, []string) {
	sort.Slice(list, func(i, j int) bool { return list[i].name < list[j].name })
	var head, body strings.Builder
	var missing []string
	ids := map[string]int{}
	head.WriteString("Third-party software compiled into the OpenMediaPlatform binaries\n" +
		"==================================================================\n\n" +
		"Each component keeps its own license. Source code of every component (including the MPL-2.0 ones) is available\n" +
		"at the address given with it. Texts referenced as [n] follow after the list. Dual-licensed components that ship\n" +
		"no license file of their own are used under the Apache License 2.0 (LICENSE.txt next to this file).\n\n")
	for _, n := range list {
		refs := []string{}
		for _, t := range licenseTexts(n.dirs) {
			if ids[t] == 0 {
				ids[t] = len(ids) + 1
				fmt.Fprintf(&body, "\n\n---------- [%d] ----------\n\n%s\n", ids[t], t)
			}
			refs = append(refs, fmt.Sprintf("[%d]", ids[t]))
		}
		if len(refs) == 0 {
			missing = append(missing, n.name)
			refs = []string{"no license file in the upstream package, see source"}
		}
		lic := ""
		if n.license != "" {
			lic = " — " + n.license
		}
		fmt.Fprintf(&head, "* %s%s\n  %s\n  %s\n", n.name, lic, n.source, strings.Join(refs, " "))
	}
	return head.String() + body.String(), missing
}

func notices(args []string) error {
	fset := flag.NewFlagSet("notices", flag.ExitOnError)
	root := fset.String("root", ".", "Wurzelverzeichnis des Repos")
	out := fset.String("out", "", "Ausgabeverzeichnis (Pflicht)")
	_ = fset.Parse(args)
	if *out == "" {
		return fmt.Errorf("-out ist Pflicht")
	}
	var list []notice

	raw, err := runIn(filepath.Join(*root, "nodes"), "cargo", "metadata", "--format-version", "1", "--locked", "--all-features")
	if err != nil {
		return err
	}
	var meta cargoMeta
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return fmt.Errorf("cargo metadata: %w", err)
	}
	var where struct {
		Packages []struct {
			Name         string  `json:"name"`
			Version      string  `json:"version"`
			ManifestPath string  `json:"manifest_path"`
			Repository   *string `json:"repository"`
		} `json:"packages"`
	}
	if err := json.Unmarshal([]byte(raw), &where); err != nil {
		return fmt.Errorf("cargo metadata: %w", err)
	}
	comps, _ := buildCargoComponents(meta, nil) // dieselbe Auswahl wie die Stückliste
	shipped := map[string]cdxComponent{}
	for _, c := range comps {
		if c.Type == "library" {
			shipped[c.Name+"@"+c.Version] = c
		}
	}
	for _, p := range where.Packages {
		c, ok := shipped[p.Name+"@"+p.Version]
		if !ok {
			continue
		}
		dir := filepath.Dir(p.ManifestPath)
		n := notice{name: p.Name + " " + p.Version, source: "https://crates.io/crates/" + p.Name + "/" + p.Version, dirs: []string{dir}}
		if len(c.Licenses) > 0 {
			n.license = c.Licenses[0].Expression
		}
		if p.Repository != nil {
			n.source = *p.Repository
		}
		// Crates aus einem Quellbaum (MXL) tragen den Lizenztext weiter oben.
		if abs, err := filepath.Abs(filepath.Join(*root, "third_party", "mxl")); err == nil && strings.HasPrefix(dir, abs) {
			n.dirs = append(n.dirs, abs)
		}
		list = append(list, n)
	}

	seen := map[string]bool{}
	for _, d := range sbomGoDirs {
		o, err := runIn(filepath.Join(*root, d), "go", "list", "-deps", "-f",
			"{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./...")
		if err != nil {
			return err
		}
		for _, line := range strings.Split(o, "\n") {
			f := strings.Split(line, "\t")
			// Eigene Module des Repos werden per replace eingebunden und haben keine Version aus dem Modul-Cache.
			if len(f) != 3 || strings.HasPrefix(f[0], "github.com/infantilo/openmediaplatform") || seen[f[0]+f[1]] {
				continue
			}
			seen[f[0]+f[1]] = true
			list = append(list, notice{name: f[0] + " " + f[1], source: "https://pkg.go.dev/" + f[0] + "@" + f[1], dirs: []string{f[2]}})
		}
	}
	goroot, err := runIn(*root, "go", "env", "GOROOT")
	if err != nil {
		return err
	}
	list = append(list, notice{name: "Go standard library and runtime", license: "BSD-3-Clause", source: "https://go.dev/dl/",
		dirs: []string{strings.TrimSpace(goroot), "/usr/share/doc/golang-go"}})
	list = append(list, notice{name: "Rust standard library", license: "MIT OR Apache-2.0", source: "https://github.com/rust-lang/rust"})

	text, missing := renderNotices(list)
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*out, "THIRD-PARTY-LICENSES.txt"), []byte(text), 0o644); err != nil {
		return err
	}
	for src, dst := range map[string]string{"LICENSE": "LICENSE.txt", "NOTICE": "NOTICE.txt",
		"THIRD-PARTY-NOTICES.md": "THIRD-PARTY-NOTICES.md", "docs/RECHTLICHE-HINWEISE.md": "RECHTLICHE-HINWEISE.md"} {
		b, err := os.ReadFile(filepath.Join(*root, src))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(*out, dst), b, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("Lizenztexte geschrieben: %s (%d Bibliotheken, ohne eigene Lizenzdatei: %d)\n", *out, len(list), len(missing))
	for _, m := range missing {
		fmt.Println("  ohne Lizenzdatei:", m)
	}
	return nil
}
