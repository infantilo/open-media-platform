// Command omp-directory: tool for authors and maintainers of a directory of third-party media functions.
//
//	omp-directory new <id>                       write <id>.json from the template
//	omp-directory digest <image:tag>             ask the registry for the digest, architectures and size
//	omp-directory check [flags] <file|folder>    validate (same rules as OpenMediaPlatform itself)
//	omp-directory build -o <folder> <folder>     write index.json and a page for people
//	omp-directory pack -o <folder> <folder>      like build, plus the images for sites without internet (needs podman)
package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	fd "github.com/infantilo/open-media-platform/functiondirectory"
)

//go:embed template.json
var entryTemplate string

//go:embed page.html
var pageTemplate string

var registry = fd.Registry{Client: &http.Client{Timeout: 30 * time.Second}}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

const usage = "usage: omp-directory new <id> | digest <image:tag> | check [-online] [-base folder] [-internal] <file|folder> | build -o <folder> [-name text] <folder> | pack -o <folder> [-only id,…] [-arch amd64] <folder>"

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	online := fs.Bool("online", false, "check: ask the image registry whether digest and architectures are right")
	base := fs.String("base", "", "check: earlier state of the folder; published versions must not change")
	internal := fs.Bool("internal", false, "allow image registries inside your own network (IP address, localhost)")
	target := fs.String("o", "", "build, pack: output folder")
	name := fs.String("name", "Function directory", "build, pack: name of the directory")
	only := fs.String("only", "", "pack: only these ids (comma-separated)")
	arch := fs.String("arch", runtime.GOARCH, "pack: architecture of the target machines")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New(usage)
	}
	arg, o := fs.Arg(0), fd.Options{Internal: *internal}
	switch args[0] {
	case "new":
		return newEntry(arg, out)
	case "digest":
		return digest(arg, out)
	case "check":
		return check(arg, *base, *online, o, out)
	case "build", "pack":
		if *target == "" {
			return errors.New("-o <folder> is missing")
		}
		d, err := load(arg, o)
		if err != nil {
			return err
		}
		if args[0] == "build" {
			return build(d, *name, *target, out)
		}
		return pack(d, *name, *target, *only, *arch, out)
	}
	return errors.New(usage)
}

func load(path string, o fd.Options) (fd.Directory, error) {
	st, err := os.Stat(path)
	if err != nil {
		return fd.Directory{}, err
	}
	var d fd.Directory
	if st.IsDir() {
		d, err = fd.ReadDir(path, o)
	} else {
		var data []byte
		if data, err = os.ReadFile(path); err == nil {
			d, err = fd.Parse(data, o)
		}
	}
	if err != nil {
		return d, err
	}
	var errs []error
	for _, p := range d.Problems {
		errs = append(errs, fmt.Errorf("%s: %s", p.Where, p.Error))
	}
	return d, errors.Join(errs...)
}

var validID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)

func newEntry(id string, out io.Writer) error {
	if !validID.MatchString(id) || strings.HasPrefix(id, "omp-") {
		return errors.New(`the id must be 2 to 63 lower-case letters, digits or hyphens and must not start with "omp-"`)
	}
	file := id + ".json"
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(strings.ReplaceAll(entryTemplate, "my-function", id)); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s written. Fill it in, then: omp-directory check -online %s\n", file, file)
	return nil
}

func digest(image string, out io.Writer) error {
	i := strings.LastIndex(image, ":")
	if i < strings.LastIndex(image, "/") || i < 0 {
		return errors.New("give the image with its tag, e.g. ghcr.io/me/my-function:1.0.0")
	}
	in, err := registry.Inspect(context.Background(), image[:i], image[i+1:])
	if err != nil {
		return err
	}
	if len(in.Arch) == 0 {
		fmt.Fprintln(os.Stderr, "note: the image names no architecture; fill in arch yourself")
	}
	b, err := json.MarshalIndent(fd.Image{Repository: image[:i], Tag: image[i+1:], Digest: in.Digest, SizeBytes: in.SizeBytes, Arch: in.Arch}, "", "  ")
	fmt.Fprintf(out, "\"image\": %s\n", b)
	return err
}

func check(path, base string, online bool, o fd.Options, out io.Writer) error {
	d, err := load(path, o)
	if err != nil {
		return err
	}
	var errs []error
	if base != "" {
		old, err := load(base, o)
		if err != nil {
			fmt.Fprintf(out, "note: earlier state has problems: %v\n", err)
		}
		for _, before := range old.Entries {
			i := slices.IndexFunc(d.Entries, func(e fd.Entry) bool { return e.ID == before.ID })
			if i < 0 {
				errs = append(errs, fmt.Errorf("%s was removed; mark its versions as withdrawn instead", before.ID))
			} else if err := fd.Unchanged(before, d.Entries[i]); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", before.ID, err))
			}
		}
	}
	for _, e := range d.Entries {
		for _, v := range e.Versions {
			if online && len(v.Withdrawn) == 0 {
				if err := checkOnline(v.Image); err != nil {
					errs = append(errs, fmt.Errorf("%s %s: %w", e.ID, v.Version, err))
				}
			}
		}
		if v, ok := e.Latest(); ok {
			fmt.Fprintf(out, "%s %s — %s — asks for: %s\n", e.ID, v.Version, v.Image.Ref(), strings.Join(v.Run.Permissions(), ", "))
		} else {
			fmt.Fprintf(out, "%s — all versions withdrawn\n", e.ID)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	fmt.Fprintf(out, "ok: %d function(s)\n", len(d.Entries))
	return nil
}

func checkOnline(img fd.Image) error {
	in, err := registry.Inspect(context.Background(), img.Repository, img.Digest)
	if err != nil {
		return err
	}
	if len(in.Arch) == 0 {
		return nil
	}
	for _, a := range img.Arch {
		if !slices.Contains(in.Arch, a) {
			return fmt.Errorf("image.arch lists %s, but the image only has %s", a, strings.Join(in.Arch, ", "))
		}
	}
	return nil
}

func build(d fd.Directory, name, target string, out io.Writer) error {
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	data, err := d.Index(name)
	if err != nil {
		return err
	}
	if _, err := fd.Parse(data, fd.Options{Internal: true}); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(target, "index.json"), data, 0o644); err != nil {
		return err
	}
	t, err := template.New("page").Parse(pageTemplate)
	if err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(target, "index.html"))
	if err != nil {
		return err
	}
	defer f.Close()
	if err := t.Execute(f, map[string]any{"Name": name, "Entries": d.Entries}); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: index.json and index.html with %d function(s)\n", target, len(d.Entries))
	return nil
}

func podman(args ...string) (string, error) {
	b, err := exec.Command("podman", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("podman %s: %w (%s)", args[0], err, strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}

// pack legt die neueste Version jeder gewählten Funktion samt Image ab.
func pack(d fd.Directory, name, target, only, arch string, out io.Writer) error {
	if only != "" {
		ids := strings.Split(only, ",")
		for _, id := range ids {
			if !slices.ContainsFunc(d.Entries, func(e fd.Entry) bool { return e.ID == id }) {
				return fmt.Errorf("%q is not in this directory", id)
			}
		}
		d.Entries = slices.DeleteFunc(d.Entries, func(e fd.Entry) bool { return !slices.Contains(ids, e.ID) })
	}
	if err := build(d, name, target, out); err != nil {
		return err
	}
	images := filepath.Join(target, "images")
	if err := os.MkdirAll(images, 0o755); err != nil {
		return err
	}
	list := []fd.OfflineImage{}
	notice := "Images in this folder come from their authors under their own licences.\nWho passes them on must follow those licences (e.g. offer the source code of GPL parts).\n"
	for _, e := range d.Entries {
		v, ok := e.Latest()
		if !ok || !slices.Contains(v.Image.Arch, arch) {
			fmt.Fprintf(out, "%s: skipped (no current version for %s)\n", e.ID, arch)
			continue
		}
		fmt.Fprintf(out, "%s %s: fetching %s\n", e.ID, v.Version, v.Image.Ref())
		chain, err := registry.Chain(context.Background(), v.Image, arch)
		if err != nil {
			return fmt.Errorf("%s: %w", e.ID, err)
		}
		if _, err := podman("pull", "-q", "--arch", arch, v.Image.Ref()); err != nil {
			return err
		}
		file := e.ID + "-" + v.Version + "-" + arch + ".tar"
		path := filepath.Join(images, file)
		_ = os.Remove(path)
		id, err := fd.ImageID(v.Image.Digest, arch, chain)
		if err != nil {
			return err
		}
		// über die Image-ID, damit keine Namen im Archiv stehen
		if _, err := podman("save", "-q", "-o", path, strings.TrimPrefix(id, "sha256:")); err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		item := fd.OfflineImage{Digest: v.Image.Digest, Arch: arch, File: file, SHA256: hex.EncodeToString(h.Sum(nil)), Manifests: chain}
		if _, _, err := fd.VerifyArchive(target, v.Image, item); err != nil {
			return fmt.Errorf("%s: %w", e.ID, err)
		}
		list = append(list, item)
		notice += fmt.Sprintf("\n%s %s\n  image: %s\n  licence of the function: %s\n  licence of the image: %s\n  licence text: %s\n  project: %s\n",
			e.Name, v.Version, v.Image.Ref(), e.Licenses.Function, e.Licenses.Image, e.Licenses.LicenseURL, e.Project.URL)
	}
	b, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(target, fd.OfflineList), append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(target, "NOTICE.txt"), []byte(notice), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: %d image(s) packed for %s\n", target, len(list), arch)
	return nil
}
