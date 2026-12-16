package httpapi

import (
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxldomains"
)

type bridgeDomains struct{ MXLDomainStore }

func (bridgeDomains) Resolve(n string) (string, error) {
	if n == "studio" {
		return "/x", nil
	}
	return "", mxldomains.ErrNotFound
}
func (bridgeDomains) Isolated(string) bool { return false }

// Brücke aus einer benannten Domain in die Standarddomain: ohne genanntes Ziel startet sie nicht.
func TestDomainStartEnvKeepsDefaultTarget(t *testing.T) {
	env, err := domainStartEnv(bridgeDomains{}, "studio", "default")
	if err != nil {
		t.Fatal(err)
	}
	if env["OMP_MXL_TARGET_DOMAIN_NAME"] != "default" || env["OMP_MXL_DOMAIN_NAME"] != "studio" {
		t.Fatalf("env = %v", env)
	}
}
