package module

import "testing"

type offModule struct{}

func (offModule) Name() string             { return "off" }
func (offModule) DefaultOff() bool         { return true }
func (offModule) Mount(Routes, Deps) error { return nil }

// T16: ein standardmäßig ausgeschaltetes Modul lädt nur nach ausdrücklichem Einschalten; Abschalten gewinnt.
func TestDefaultOffModule(t *testing.T) {
	for name, tc := range map[string]struct {
		reg  *Registry
		want bool
	}{
		"ohne Einschalten":      {NewRegistry(), false},
		"eingeschaltet":         {NewRegistry().Enable("off"), true},
		"Abschalten gewinnt":    {NewRegistry("off").Enable("off"), false},
		"anderes eingeschaltet": {NewRegistry().Enable("x", ""), false},
	} {
		if err := tc.reg.Register(offModule{}); err != nil {
			t.Fatal(err)
		}
		tc.reg.Mount(nil, Deps{})
		if got := tc.reg.Active("off"); got != tc.want {
			t.Errorf("%s: Active = %v, want %v", name, got, tc.want)
		}
	}
}
