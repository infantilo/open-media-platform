package workflows

import (
	"testing"
)

// Kap. 156: ohne Erlaubnis wird nie geheilt; „offair“ nur bei nachweislich nicht auf Sendung.
func TestMayHeal(t *testing.T) {
	s := &Service{}
	wf := func(mode string) Workflow {
		return Workflow{Definition: Definition{Settings: Settings{Healing: mode}}}
	}
	for _, mode := range []string{"", HealingOff, HealingOffAir} {
		if s.mayHeal(wf(mode)) {
			t.Errorf("%q: healed without permission", mode)
		}
	}
	if !s.mayHeal(wf(HealingAlways)) {
		t.Error("always: not healed")
	}
	onAir := true
	s.SetOnAir(func([]string) bool { return onAir })
	if s.mayHeal(wf(HealingOffAir)) {
		t.Error("offair: healed while on air")
	}
	onAir = false
	if !s.mayHeal(wf(HealingOffAir)) || s.mayHeal(wf("")) {
		t.Error("offair/off wrong after going off air")
	}
	if validateHealing("maybe") == nil || validateHealing(HealingOffAir) != nil {
		t.Error("validation")
	}
}
