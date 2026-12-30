package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/infantilo/openmediaplatform/jobwire"
)

// Passphrase-Dateien aus dem Start-Kommando (Föderation AP6): mit dem Kommando-Schlüssel entschlüsselt, als 0600-Datei abgelegt,
// beim Stoppen gelöscht. Die Startumgebung nennt dann diese Datei.

var secretEnvKeys = map[string]bool{"OMP_CONTRIB_PASSPHRASE_FILE": true}

// SetSecrets legt Verzeichnis und Schlüsselquelle fest; ohne sie werden mitgeschickte Geheimnisse abgelehnt.
func (e *Executor) SetSecrets(dir string, key func() string) {
	e.secretsDir, e.secretKey = dir, key
}

func (e *Executor) secretPath(instanceID, env string) string {
	sum := sha256.Sum256([]byte(instanceID + "|" + env))
	return filepath.Join(e.secretsDir, hex.EncodeToString(sum[:16]))
}

func (e *Executor) writeSecrets(instanceID string, sealed, extra map[string]string) error {
	for env, value := range sealed {
		if !secretEnvKeys[env] || e.secretsDir == "" || e.secretKey == nil {
			return fmt.Errorf("secret %q not accepted", env)
		}
		plain, err := jobwire.Open(e.secretKey(), instanceID+"|"+env, value)
		if err != nil {
			return fmt.Errorf("secret %q: %w", env, err)
		}
		if err := os.MkdirAll(e.secretsDir, 0o700); err != nil {
			return err
		}
		path := e.secretPath(instanceID, env)
		_ = os.Remove(path) // Rechte nicht von einer alten Datei erben
		if err := os.WriteFile(path, plain, 0o600); err != nil {
			return err
		}
		extra[env] = path
	}
	return nil
}

func (e *Executor) removeSecrets(instanceID string) {
	if e.secretsDir == "" {
		return
	}
	for env := range secretEnvKeys {
		_ = os.Remove(e.secretPath(instanceID, env))
	}
}
