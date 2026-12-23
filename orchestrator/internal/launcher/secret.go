package launcher

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
)

// Das Launch-Secret wird aus einem Server-Schlüssel und der Instanz-ID abgeleitet statt gewürfelt: so kennt es jeder
// Orchestrator nach Neustart oder Führungswechsel wieder, ohne es zu speichern. Vorher (Review 2026-12-23 F1) verloren
// weiterlaufende Nodes nach einem Neustart die Token-Erneuerung und damit 12–24 h später die Steuerung.

// SetLaunchSecretKey setzt den dauerhaften, im Cluster gemeinsamen Schlüssel. Vor RestoreLocal/RestoreRemote aufrufen.
// Ohne Aufruf gilt ein Zufallsschlüssel je Prozess (Tests).
func (l *Launcher) SetLaunchSecretKey(key []byte) {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("omp-launch-secret-key"))
	l.secretKey = mac.Sum(nil)
}

func (l *Launcher) secretFor(id string) string {
	mac := hmac.New(sha256.New, l.secretKey)
	mac.Write([]byte(id))
	return hex.EncodeToString(mac.Sum(nil))
}

func randomKey() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand liefert seit Go 1.24 keinen Fehler
	return b
}
