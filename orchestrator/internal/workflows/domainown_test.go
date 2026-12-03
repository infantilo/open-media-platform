package workflows

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/infantilo/openmediaplatform/podmanrun"
)

func TestOwnDomain(t *testing.T) {
	wf := Workflow{ID: "abc", Definition: Definition{Settings: Settings{Isolated: true}, Roles: []Role{
		{Name: "a", NodeType: "omp-source"},
		{Name: "in", NodeType: "omp-mxl-bridge", Domain: "default", TargetDomain: WorkflowDomainRef},
	}}}
	own := OwnDomainName("abc")
	if !podmanrun.ValidDomainName(own) {
		t.Fatalf("ungültiger Name %q", own)
	}
	def := domainDef(wf)
	if got := effectiveDomain(def, def.Roles[0]); got != own {
		t.Errorf("Rolle ohne Domain: %q", got)
	}
	if def.Roles[1].TargetDomain != own || effectiveDomain(def, def.Roles[1]) != "" {
		t.Errorf("Brücke herein: %+v", def.Roles[1])
	}
	if wf.Definition.Roles[1].TargetDomain != WorkflowDomainRef || wf.Definition.Settings.Domain != "" {
		t.Error("die gespeicherte Definition darf nicht verändert werden")
	}
	if got := domainRole(wf, wf.Definition.Roles[1]).TargetDomain; got != own {
		t.Errorf("domainRole: %q", got)
	}
}

func TestValidateIsolated(t *testing.T) {
	for name, def := range map[string]Definition{
		"mit Domain":            {Settings: Settings{Isolated: true, Domain: "x"}},
		"Grenze ohne Schalter":  {Settings: Settings{DomainLimitMB: 100}},
		"Verweis ohne Schalter": {Roles: []Role{{Name: "a", Domain: WorkflowDomainRef}}},
	} {
		if err := validateDomainNames(def); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := validateDomainNames(Definition{Settings: Settings{Isolated: true, DomainLimitMB: 100}}); err != nil {
		t.Error(err)
	}
}

type dirDomains struct {
	dir     string
	removed []string
}

func (d *dirDomains) Resolve(string) (string, error)    { return d.dir, nil }
func (d *dirDomains) Ensure(string, string, bool) error { return nil }
func (d *dirDomains) Remove(n string) error             { d.removed = append(d.removed, n); return nil }

func TestCleanupOwnDomain(t *testing.T) {
	d := &dirDomains{dir: t.TempDir()}
	flow := filepath.Join(d.dir, "5fbec3b1-1b0f-417d-9059-8b94a47197ed.mxl-flow")
	if err := os.MkdirAll(flow, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flow, "data"), make([]byte, 3<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := domainBytes(d.dir) >> 20; got != 3 {
		t.Errorf("belegt = %d MB", got)
	}
	s := &Service{}
	s.SetDomains(d)
	wf := Workflow{ID: "abc"}
	s.cleanupOwnDomain(wf, true)
	if _, err := os.Stat(flow); !os.IsNotExist(err) {
		t.Error("Flow-Rest nicht entfernt")
	}
	if len(d.removed) != 1 {
		t.Errorf("Domain entfernt: %v", d.removed)
	}
}
