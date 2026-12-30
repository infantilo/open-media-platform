package launcher

// Passphrase-Dateien für Nodes auf anderen Hosts (Föderation AP6). Die Startumgebung nennt eine Datei auf dem Rechner des
// Orchestrators; für einen Fernstart wird ihr Inhalt verschlüsselt mitgegeben und dort neu angelegt.

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/infantilo/openmediaplatform/jobwire"
)

// secretEnvKeys sind die Variablen, deren Datei mitreisen darf.
var secretEnvKeys = []string{"OMP_CONTRIB_PASSPHRASE_FILE"}

// SecretContext bindet ein verschlüsseltes Geheimnis an Instanz und Variable (Gegenstück im Host-Agent).
func SecretContext(instanceID, env string) string { return instanceID + "|" + env }

// SetSecretFiles aktiviert die Weitergabe. `roots` sind die Verzeichnisse, aus denen gelesen werden darf — alles andere (etwa ein
// von Hand gesetzter Pfad) bleibt ein Pfad auf dem Zielhost. `key` liefert den Kommando-Schlüssel des Hosts.
func (l *Launcher) SetSecretFiles(roots func() []string, key func(hostID string) (string, error)) {
	l.secretRoots, l.hostKey = roots, key
}

func (l *Launcher) sealedSecrets(hostID, instanceID string, env map[string]string) map[string]string {
	if l.secretRoots == nil || l.hostKey == nil {
		return nil
	}
	var out map[string]string
	for _, name := range secretEnvKeys {
		data, ok := readSecret(env[name], l.secretRoots())
		if !ok {
			continue
		}
		key, err := l.hostKey(hostID)
		if err == nil {
			var sealed string
			if sealed, err = jobwire.Seal(key, SecretContext(instanceID, name), data); err == nil {
				if out == nil {
					out = map[string]string{}
				}
				out[name] = sealed
				continue
			}
		}
		slog.Warn("launcher: Geheimnis nicht übertragbar, der Node braucht die Datei auf seinem Host", "host", hostID, "instance", instanceID, "error", err)
	}
	return out
}

// readSecret liest nur Dateien, die (nach Auflösen von Verknüpfungen) in einem der Geheimnis-Verzeichnisse liegen.
func readSecret(path string, roots []string) ([]byte, bool) {
	if path == "" {
		return nil, false
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, false
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		base, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(base, real)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		info, err := os.Stat(real)
		if err != nil || !info.Mode().IsRegular() || info.Size() > jobwire.MaxSecret {
			return nil, false
		}
		data, err := os.ReadFile(real)
		return data, err == nil
	}
	return nil, false
}
