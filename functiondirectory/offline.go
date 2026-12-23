package functiondirectory

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Offline-Ordner: neben index.json liegt images/ mit `podman save`-Archiven und dieser Liste (erzeugt von `omp-directory pack`).
const OfflineList = "images/images.json"

// OfflineImage ist ein mitgeliefertes Image-Archiv.
type OfflineImage struct {
	Digest string `json:"digest"` // Digest aus dem Verzeichnis
	Arch   string `json:"arch"`
	File   string `json:"file"` // Dateiname in images/
	SHA256 string `json:"sha256"`
	// Manifests: Kette vom Digest zur Image-ID, s. ImageID.
	Manifests [][]byte `json:"manifests"`
}

var archiveName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,200}\.tar$`)

// FindOffline sucht das Archiv zu einem Image. Ohne Treffer: ok = false.
func FindOffline(dir string, img Image, arch string) (o OfflineImage, ok bool, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return o, false, err
	}
	defer root.Close()
	data, err := ReadFile(root, OfflineList, MaxDocumentBytes)
	if errors.Is(err, os.ErrNotExist) {
		return o, false, nil
	}
	if err != nil {
		return o, false, err
	}
	var list []OfflineImage
	if err := json.Unmarshal(data, &list); err != nil {
		return o, false, fmt.Errorf("%s: %w", OfflineList, err)
	}
	for _, c := range list {
		if c.Digest == img.Digest && c.Arch == arch {
			return c, true, nil
		}
	}
	return o, false, nil
}

// VerifyArchive prüft Prüfsumme und Inhalt eines Archivs, BEVOR es geladen wird, und liefert Pfad und Image-ID. Das Archiv
// darf genau das gepinnte Image und keine Namen enthalten: `podman load` würde sonst lokale Images umbenennen.
func VerifyArchive(dir string, img Image, o OfflineImage) (path, imageID string, err error) {
	if imageID, err = ImageID(img.Digest, o.Arch, o.Manifests); err != nil {
		return "", "", err
	}
	if !archiveName.MatchString(o.File) {
		return "", "", errors.New("invalid archive name")
	}
	path = filepath.Join(dir, "images", o.File)
	st, err := os.Lstat(path)
	if err != nil {
		return "", "", err
	}
	if !st.Mode().IsRegular() {
		return "", "", fmt.Errorf("%s is not a regular file", o.File)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", "", err
	}
	if hex.EncodeToString(h.Sum(nil)) != o.SHA256 {
		return "", "", fmt.Errorf("%s: checksum does not match, the file is damaged or was changed", o.File)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", "", err
	}
	var content []struct {
		Config   string
		RepoTags []string
	}
	found := 0
	for tr := tar.NewReader(f); ; {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", "", fmt.Errorf("%s: %w", o.File, err)
		}
		if hdr.Name == "manifest.json" {
			found++
			if err := json.NewDecoder(io.LimitReader(tr, maxManifestBytes)).Decode(&content); err != nil {
				return "", "", fmt.Errorf("%s: %w", o.File, err)
			}
		}
	}
	if found != 1 || len(content) != 1 || len(content[0].RepoTags) != 0 || strings.TrimSuffix(content[0].Config, ".json") != strings.TrimPrefix(imageID, "sha256:") {
		return "", "", fmt.Errorf("%s does not contain exactly the listed image", o.File)
	}
	return path, imageID, nil
}
