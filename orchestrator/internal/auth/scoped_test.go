package auth

import (
	"strings"
	"testing"
	"time"
)

func TestScopedRoundTripAndLimits(t *testing.T) {
	s := NewSigner([]byte("k"))
	now := time.Unix(1_800_000_000, 0)
	type P struct{ A string }
	tok, err := s.IssueScoped("media", P{"x"}, time.Minute, now)
	if err != nil {
		t.Fatal(err)
	}
	var p P
	if err := s.VerifyScoped("media", tok, &p, now.Add(30*time.Second)); err != nil || p.A != "x" {
		t.Fatalf("verify: %v %+v", err, p)
	}
	if err := s.VerifyScoped("media", tok, &p, now.Add(2*time.Minute)); err != ErrScopedExpired {
		t.Errorf("expired = %v", err)
	}
	if err := s.VerifyScoped("deleg", tok, &p, now); err != ErrScopedInvalid {
		t.Errorf("wrong kind = %v", err)
	}
	// Art im Token ändern, ohne neu zu signieren
	forged := strings.Replace(tok, ".media.", ".deleg.", 1)
	if err := s.VerifyScoped("deleg", forged, &p, now); err != ErrScopedInvalid {
		t.Errorf("forged kind = %v", err)
	}
	// Nutzlast verändern
	parts := strings.Split(tok, ".")
	parts[2] = parts[2][:len(parts[2])-2] + "AA"
	if err := s.VerifyScoped("media", strings.Join(parts, "."), &p, now); err != ErrScopedInvalid {
		t.Errorf("tampered = %v", err)
	}
	// anderer Schlüssel
	if err := NewSigner([]byte("other")).VerifyScoped("media", tok, &p, now); err != ErrScopedInvalid {
		t.Errorf("other key = %v", err)
	}
	// nie als Anmeldetoken gültig
	if _, err := s.verify(tok, now); err == nil {
		t.Error("scoped token accepted as login token")
	}
	if _, err := s.IssueScoped("a.b", P{}, time.Minute, now); err == nil {
		t.Error("kind with dot accepted")
	}
}
