package serviceaccess

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
)

func TestServiceAccessLifecycle(t *testing.T) {
	database := dbtest.Open(t)
	if _, err := database.Exec(`DELETE FROM service_access`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := NewStore(database)
	now := time.Now()
	s.now = func() time.Time { return now }
	p := Params{Name: "hub", Scopes: []string{AsRunRead}, Channels: []string{"ch1"}, CIDRs: []string{"10.0.0.0/8"}, ExpiresAt: now.Add(48 * time.Hour)}

	for _, bad := range []Params{
		{Name: "X", Scopes: p.Scopes, Channels: p.Channels, ExpiresAt: p.ExpiresAt},
		{Name: "hub", Scopes: []string{"root"}, Channels: p.Channels, ExpiresAt: p.ExpiresAt},
		{Name: "hub", Scopes: p.Scopes, ExpiresAt: p.ExpiresAt},
		{Name: "hub", Scopes: p.Scopes, Channels: p.Channels, CIDRs: []string{"10.0.0.1"}, ExpiresAt: p.ExpiresAt},
		{Name: "hub", Scopes: p.Scopes, Channels: p.Channels, ExpiresAt: now.Add(MaxLifetime + time.Hour)},
	} {
		var in InputError
		if _, _, err := s.Create(ctx, "admin", "default", bad); !errors.As(err, &in) {
			t.Errorf("%+v angenommen: %v", bad, err)
		}
	}
	a, token, err := s.Create(ctx, "admin", "default", p)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Create(ctx, "admin", "default", p); !errors.Is(err, ErrExists) {
		t.Errorf("doppelter Name: %v", err)
	}
	if _, err := s.Verify(ctx, token, "10.1.2.3"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Verify(ctx, token, "192.168.1.1"); err == nil {
		t.Error("fremdes Netz angenommen")
	}
	if _, err := s.Rotate(ctx, a.ID, "andere-org"); !errors.Is(err, ErrNotFound) {
		t.Errorf("fremde Organisation: %v", err)
	}
	next, err := s.Rotate(ctx, a.ID, "default")
	if err != nil {
		t.Fatal(err)
	}
	for _, tk := range []string{token, next} {
		if _, err := s.Verify(ctx, tk, "10.1.2.3"); err != nil {
			t.Errorf("nach Wechsel abgelehnt: %v", err)
		}
	}
	now = now.Add(RotationGrace + time.Minute)
	if _, err := s.Verify(ctx, token, "10.1.2.3"); err == nil {
		t.Error("alter Token nach der Übergangszeit angenommen")
	}
	now = now.Add(48 * time.Hour)
	if _, err := s.Verify(ctx, next, "10.1.2.3"); err == nil {
		t.Error("abgelaufener Zugang angenommen")
	}
	now = now.Add(-72 * time.Hour)
	if err := s.Revoke(ctx, a.ID, "default"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Verify(ctx, next, "10.1.2.3"); err == nil {
		t.Error("widerrufener Zugang angenommen")
	}
}
