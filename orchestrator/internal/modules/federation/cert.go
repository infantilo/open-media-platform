package federation

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// Die Partner prüfen nicht eine Zertifizierungsstelle, sondern genau dieses Zertifikat (Fingerabdruck). Schlüssel und Zertifikat
// sind Dateien (0600), nie in Datenbank, Log oder Umgebung; im Cluster liegen auf allen Rechnern dieselben.

// Fingerprint ist der SHA-256 über das Zertifikat.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// LoadOrCreateCert lädt das Partner-Zertifikat; fehlen beide Dateien, entsteht ein neues.
func LoadOrCreateCert(certFile, keyFile string) (tls.Certificate, string, error) {
	_, errC := os.Stat(certFile)
	_, errK := os.Stat(keyFile)
	if errors.Is(errC, fs.ErrNotExist) && errors.Is(errK, fs.ErrNotExist) {
		if err := createCert(certFile, keyFile, time.Now()); err != nil {
			return tls.Certificate{}, "", fmt.Errorf("federation: Zertifikat erzeugen: %w", err)
		}
	}
	return loadCert(certFile, keyFile)
}

func loadCert(certFile, keyFile string) (tls.Certificate, string, error) {
	c, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return c, "", fmt.Errorf("federation: Zertifikat: %w", err)
	}
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		return c, "", fmt.Errorf("federation: Zertifikat: %w", err)
	}
	c.Leaf = leaf
	return c, Fingerprint(c.Certificate[0]), nil
}

func createCert(certFile, keyFile string, now time.Time) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return err
	}
	tpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "omp-federation"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(2, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	pk, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	for _, f := range []struct {
		path, kind string
		data       []byte
	}{{keyFile, "PRIVATE KEY", pk}, {certFile, "CERTIFICATE", der}} {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(f.path, pem.EncodeToMemory(&pem.Block{Type: f.kind, Bytes: f.data}), 0o600); err != nil {
			return err
		}
	}
	return nil
}

var errPeerCert = errors.New("federation: Zertifikat nicht zugelassen")

// peerFingerprint prüft Gültigkeit des vorgelegten Zertifikats und liefert seinen Fingerabdruck.
func peerFingerprint(certs []*x509.Certificate, now time.Time) (string, error) {
	if len(certs) == 0 || now.Before(certs[0].NotBefore) || now.After(certs[0].NotAfter) {
		return "", errPeerCert
	}
	return Fingerprint(certs[0].Raw), nil
}

// clientTLS: nur die genannten Zertifikate gelten. Die Kettenprüfung entfällt bewusst, die Prüfung übernimmt VerifyConnection.
func clientTLS(own tls.Certificate, pins ...string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{own},
		InsecureSkipVerify: true, // ersetzt durch den Vergleich des Fingerabdrucks
		VerifyConnection: func(cs tls.ConnectionState) error {
			fp, err := peerFingerprint(cs.PeerCertificates, time.Now())
			if err != nil {
				return err
			}
			for _, p := range pins {
				if p != "" && p == fp {
					return nil
				}
			}
			return errPeerCert
		},
	}
}
