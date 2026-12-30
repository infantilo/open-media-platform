package jobwire

// Geheimnisse im Start-Kommando (Föderation AP6): der Inhalt einer Passphrase-Datei reist verschlüsselt mit dem je Host geheimen
// Kommando-Schlüssel (AES-256-GCM), gebunden an Instanz und Zweck. Auf dem Bus steht nie Klartext.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

// MaxSecret: Passphrasen sind kurz; mehr wird nicht übertragen.
const MaxSecret = 256

var ErrSecret = errors.New("secret cannot be opened")

func secretAEAD(commandKey string) (cipher.AEAD, error) {
	if commandKey == "" {
		return nil, ErrSecret
	}
	h := hmac.New(sha256.New, []byte(commandKey))
	h.Write([]byte("omp-secret-v1"))
	block, err := aes.NewCipher(h.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal verschlüsselt `plain` für den Host mit diesem Kommando-Schlüssel.
func Seal(commandKey, context string, plain []byte) (string, error) {
	if len(plain) > MaxSecret {
		return "", errors.New("secret too long")
	}
	a, err := secretAEAD(commandKey)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(a.Seal(nonce, nonce, plain, []byte(context))), nil
}

// Open entschlüsselt; falscher Schlüssel, anderer Zweck oder Verfälschung ergeben ErrSecret.
func Open(commandKey, context, sealed string) ([]byte, error) {
	a, err := secretAEAD(commandKey)
	if err != nil {
		return nil, err
	}
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil || len(raw) < a.NonceSize() {
		return nil, ErrSecret
	}
	plain, err := a.Open(nil, raw[:a.NonceSize()], raw[a.NonceSize():], []byte(context))
	if err != nil {
		return nil, ErrSecret
	}
	return plain, nil
}
