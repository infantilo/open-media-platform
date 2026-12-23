package functiondirectory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Registry fragt Manifeste einer Container-Registry ohne Anmeldung ab (OCI Distribution Spec, Bearer-Token-Ablauf).
type Registry struct{ Client *http.Client }

const (
	maxManifestBytes = 4 << 20
	manifestAccept   = "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, " +
		"application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json"
)

var challengeParam = regexp.MustCompile(`([a-z]+)="([^"]*)"`)

func (r Registry) client() *http.Client {
	if r.Client != nil {
		return r.Client
	}
	return http.DefaultClient
}

func (r Registry) token(ctx context.Context, challenge string) (string, error) {
	if !strings.HasPrefix(strings.ToLower(challenge), "bearer ") {
		return "", errors.New("registry needs a login that is not supported here")
	}
	p := map[string]string{}
	for _, m := range challengeParam.FindAllStringSubmatch(challenge, -1) {
		p[m[1]] = m[2]
	}
	u, err := url.Parse(p["realm"])
	if err != nil || u.Scheme != "https" {
		return "", errors.New("registry names no usable token address")
	}
	q := u.Query()
	for _, k := range []string{"service", "scope"} {
		if p[k] != "" {
			q.Set(k, p[k])
		}
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	res, err := r.client().Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t) != nil {
		return "", fmt.Errorf("registry refused anonymous access (%s) — is the image public?", res.Status)
	}
	if t.Token == "" {
		t.Token = t.AccessToken
	}
	return t.Token, nil
}

// Manifest holt ein Manifest nach Tag oder Digest und liefert es mit seinem berechneten Digest.
func (r Registry) Manifest(ctx context.Context, repository, reference string) ([]byte, string, error) {
	host, name, ok := strings.Cut(repository, "/")
	if !ok {
		return nil, "", errors.New("repository needs a registry host")
	}
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	target := "https://" + host + "/v2/" + name + "/manifests/" + reference
	token := ""
	for range 2 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("Accept", manifestAccept)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := r.client().Do(req)
		if err != nil {
			return nil, "", err
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, maxManifestBytes+1))
		res.Body.Close()
		if err != nil {
			return nil, "", err
		}
		if res.StatusCode == http.StatusUnauthorized && token == "" {
			if token, err = r.token(ctx, res.Header.Get("WWW-Authenticate")); err != nil {
				return nil, "", err
			}
			continue
		}
		if res.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("%s:%s: registry answered %s", repository, reference, res.Status)
		}
		if len(body) > maxManifestBytes {
			return nil, "", errors.New("manifest is too large")
		}
		sum := sha256.Sum256(body)
		digest := "sha256:" + hex.EncodeToString(sum[:])
		if strings.HasPrefix(reference, "sha256:") && digest != reference {
			return nil, "", errors.New("manifest does not match its digest")
		}
		return body, digest, nil
	}
	return nil, "", errors.New("registry refused access")
}

type descriptor struct {
	Digest   string `json:"digest"`
	Size     int64  `json:"size"`
	Platform *struct {
		Architecture string `json:"architecture"`
		OS           string `json:"os"`
	} `json:"platform"`
}

type manifest struct {
	Manifests []descriptor `json:"manifests"`
	Config    *descriptor  `json:"config"`
	Layers    []descriptor `json:"layers"`
}

// Inspected fasst zusammen, was die Registry über ein Image sagt.
type Inspected struct {
	Digest string
	// Arch ist leer, wenn das Image nur aus einem Manifest ohne Plattformliste besteht.
	Arch []string
	// SizeBytes: Summe der gepackten Schichten einer Plattform (Download-Größe).
	SizeBytes int64
}

// Inspect löst Tag oder Digest auf.
func (r Registry) Inspect(ctx context.Context, repository, reference string) (Inspected, error) {
	body, digest, err := r.Manifest(ctx, repository, reference)
	if err != nil {
		return Inspected{}, err
	}
	out := Inspected{Digest: digest}
	var m manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return out, err
	}
	first := ""
	for _, d := range m.Manifests {
		if d.Platform != nil && d.Platform.OS == "linux" && !slices.Contains(out.Arch, d.Platform.Architecture) {
			out.Arch = append(out.Arch, d.Platform.Architecture)
			if first == "" {
				first = d.Digest
			}
		}
	}
	if first != "" {
		if body, _, err = r.Manifest(ctx, repository, first); err != nil {
			return out, err
		}
		m = manifest{}
		if err := json.Unmarshal(body, &m); err != nil {
			return out, err
		}
	}
	for _, l := range m.Layers {
		out.SizeBytes += l.Size
	}
	return out, nil
}

// Chain holt die Manifeste vom gepinnten Digest bis zum Manifest der Plattform. ImageID prüft sie später ohne Netz nach.
func (r Registry) Chain(ctx context.Context, img Image, arch string) ([][]byte, error) {
	body, _, err := r.Manifest(ctx, img.Repository, img.Digest)
	if err != nil {
		return nil, err
	}
	chain := [][]byte{body}
	next, _, err := step(body, img.Digest, arch)
	if err != nil {
		return nil, err
	}
	if next != "" {
		if body, _, err = r.Manifest(ctx, img.Repository, next); err != nil {
			return nil, err
		}
		chain = append(chain, body)
	}
	return chain, nil
}

// step prüft ein Manifest gegen den erwarteten Digest und liefert entweder das nächste Manifest oder die Image-ID.
func step(body []byte, want, arch string) (next, imageID string, err error) {
	sum := sha256.Sum256(body)
	if "sha256:"+hex.EncodeToString(sum[:]) != want {
		return "", "", errors.New("manifest does not match the pinned digest")
	}
	var m manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return "", "", err
	}
	if m.Config != nil {
		if !digestPattern.MatchString(m.Config.Digest) {
			return "", "", errors.New("manifest names no usable image id")
		}
		return "", m.Config.Digest, nil
	}
	for _, d := range m.Manifests {
		if d.Platform != nil && d.Platform.OS == "linux" && d.Platform.Architecture == arch && digestPattern.MatchString(d.Digest) {
			return d.Digest, "", nil
		}
	}
	return "", "", fmt.Errorf("image has no variant for linux/%s", arch)
}

// ImageID leitet aus der Manifest-Kette die Image-ID (Digest der Konfiguration) ab. Damit ist ein per Archiv geladenes Image
// kryptografisch an den Digest im Verzeichnis gebunden, obwohl `podman save`/`load` den Manifest-Digest selbst verändert.
func ImageID(digest, arch string, chain [][]byte) (string, error) {
	want := digest
	for i, body := range chain {
		if i > 1 {
			break
		}
		next, id, err := step(body, want, arch)
		if err != nil {
			return "", err
		}
		if id != "" {
			return id, nil
		}
		want = next
	}
	return "", errors.New("manifest chain is incomplete")
}
