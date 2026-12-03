package update

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"errors"
	"io"
	"os"
	"strings"
)

// SignPackage signiert ein unsigniertes Paket nachträglich (z. B. in der CI gebaut, Schlüssel bleibt lokal): das Paket wird
// vollständig geprüft und mit manifest.sig direkt hinter dem Manifest neu geschrieben. dst darf noch nicht existieren.
func SignPackage(src, dst string, priv ed25519.PrivateKey) (Manifest, error) {
	pub := priv.Public().(ed25519.PublicKey)
	pkg, err := ReadPackage(src, Options{AllowUnsigned: true})
	if err != nil {
		return Manifest{}, err
	}
	in, err := os.Open(src)
	if err != nil {
		return Manifest{}, err
	}
	defer in.Close()
	gzIn, err := gzip.NewReader(in)
	if err != nil {
		return Manifest{}, err
	}
	tr := tar.NewReader(gzIn)
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return Manifest{}, err
	}
	defer out.Close()
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	signed := false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Manifest{}, err
		}
		switch strings.TrimPrefix(h.Name, "./") {
		case SignatureName:
			return Manifest{}, errors.New("update: Paket ist bereits signiert")
		case ManifestName:
			manifest, err := io.ReadAll(io.LimitReader(tr, MaxManifestBytes))
			if err != nil {
				return Manifest{}, err
			}
			for _, e := range []struct {
				name string
				data []byte
			}{{ManifestName, manifest}, {SignatureName, Sign(priv, manifest)}} {
				if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.data)), Typeflag: tar.TypeReg}); err != nil {
					return Manifest{}, err
				}
				if _, err := tw.Write(e.data); err != nil {
					return Manifest{}, err
				}
			}
			signed = true
		default:
			if err := tw.WriteHeader(h); err != nil {
				return Manifest{}, err
			}
			if _, err := io.Copy(tw, io.LimitReader(tr, MaxFileBytes)); err != nil {
				return Manifest{}, err
			}
		}
	}
	if !signed {
		return Manifest{}, ErrNoManifest
	}
	for _, c := range []io.Closer{tw, gz, out} {
		if err := c.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			return Manifest{}, err
		}
	}
	// Gegenprobe mit derselben Prüfung wie auf dem Server.
	if _, err := ReadPackage(dst, Options{Trusted: []ed25519.PublicKey{pub}}); err != nil {
		return Manifest{}, err
	}
	return pkg.Manifest, nil
}
