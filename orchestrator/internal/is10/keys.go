package is10

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"sort"
	"time"
)

const kindKey = "key"

// publishLead: ein neuer Schlüssel steht erst so lange im JWKS, bevor mit ihm signiert wird (IS-10, Verhalten des
// Autorisierungsservers: mindestens zwei Stunden), damit Resource Server ihn vorher holen.
const publishLead = 2 * time.Hour

// Sealer verschlüsselt den privaten Schlüssel in der Datenbank (auth.SecretBox; nil-Box = Klartext).
type Sealer interface {
	Seal(name, plain string) (string, error)
	Open(name, stored string) (string, error)
}

type storedKey struct {
	Kid     string    `json:"kid"`
	Created time.Time `json:"created"`
	PEM     string    `json:"pem"` // ggf. verschlüsselt
}

type signingKey struct {
	kid     string
	created time.Time
	key     *rsa.PrivateKey
}

var b64 = base64.RawURLEncoding

func (s *Server) newKey(ctx context.Context) (signingKey, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return signingKey{}, err
	}
	der := x509.MarshalPKCS1PrivateKey(key)
	sum := sha256.Sum256(x509.MarshalPKCS1PublicKey(&key.PublicKey))
	k := signingKey{kid: b64.EncodeToString(sum[:12]), created: s.now(), key: key}
	text := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: der}))
	if s.cfg.Sealer != nil {
		if text, err = s.cfg.Sealer.Seal("is10-key-"+k.kid, text); err != nil {
			return signingKey{}, err
		}
	}
	return k, s.cfg.Store.Put(ctx, kindKey, k.kid, storedKey{Kid: k.kid, Created: k.created, PEM: text}, time.Time{})
}

// keys liefert alle Schlüssel, ältester zuerst; der erste Aufruf erzeugt einen.
func (s *Server) keys(ctx context.Context) ([]signingKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := s.cfg.Store.List(ctx, kindKey)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		k, err := s.newKey(ctx)
		if err != nil {
			return nil, err
		}
		return []signingKey{k}, nil
	}
	var out []signingKey
	for _, r := range raw {
		var st storedKey
		if err := json.Unmarshal(r, &st); err != nil {
			return nil, err
		}
		if k, ok := s.parsed[st.Kid]; ok {
			out = append(out, signingKey{kid: st.Kid, created: st.Created, key: k})
			continue
		}
		text := st.PEM
		if s.cfg.Sealer != nil {
			if text, err = s.cfg.Sealer.Open("is10-key-"+st.Kid, text); err != nil {
				return nil, err
			}
		}
		block, _ := pem.Decode([]byte(text))
		if block == nil {
			return nil, errors.New("is10: stored signing key is not readable (wrap key set?)")
		}
		key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, err
		}
		s.parsed[st.Kid] = key
		out = append(out, signingKey{kid: st.Kid, created: st.Created, key: key})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].created.Before(out[j].created) })
	return out, nil
}

// signer: der jüngste Schlüssel, der schon lange genug veröffentlicht ist; sonst der älteste.
func signer(keys []signingKey, now time.Time) signingKey {
	best := keys[0]
	for _, k := range keys[1:] {
		if now.Sub(k.created) >= publishLead {
			best = k
		}
	}
	return best
}

// Rotate erzeugt einen neuen Schlüssel. Er wird sofort veröffentlicht, aber erst nach publishLead zum Signieren benutzt.
// Ältere als die zwei jüngsten werden entfernt.
func (s *Server) Rotate(ctx context.Context) error {
	if _, err := s.keys(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	_, err := s.newKey(ctx)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	keys, err := s.keys(ctx)
	if err != nil {
		return err
	}
	for i := 0; i < len(keys)-2; i++ {
		if err := s.cfg.Store.Delete(ctx, kindKey, keys[i].kid); err != nil {
			return err
		}
	}
	return nil
}

func jwk(k signingKey) map[string]string {
	pub := k.key.PublicKey
	return map[string]string{"kty": "RSA", "use": "sig", "alg": "RS512", "kid": k.kid,
		"n": b64.EncodeToString(pub.N.Bytes()), "e": b64.EncodeToString(big.NewInt(int64(pub.E)).Bytes())}
}

// signJWT signiert mit RS512 (IS-10, Verhalten — Access Tokens).
func signJWT(k signingKey, claims any) (string, error) {
	head, err := json.Marshal(map[string]string{"alg": "RS512", "typ": "JWT", "kid": k.kid})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signing := b64.EncodeToString(head) + "." + b64.EncodeToString(body)
	sum := sha512.Sum512([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k.key, crypto.SHA512, sum[:])
	if err != nil {
		return "", err
	}
	return signing + "." + b64.EncodeToString(sig), nil
}
