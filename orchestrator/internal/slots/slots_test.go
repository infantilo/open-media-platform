package slots

import (
	"encoding/json"
	"strings"
	"testing"
)

var allIntercomRoles = []string{"panels", "status", "deck.state", "deck.command", "channels", "guest.create", "guest.revoke",
	"event.return.create", "event.return.delete", "event.links.set", "event.links.delete", "panel.notice"}

func find(t *testing.T, r Result, typ string) SlotView {
	t.Helper()
	for _, s := range r.Slots {
		if s.Type == typ {
			return s
		}
	}
	t.Fatalf("Platz %q fehlt", typ)
	return SlotView{}
}

func TestDefsKonsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range Defs() {
		if seen[d.Type] {
			t.Errorf("Typ doppelt: %s", d.Type)
		}
		seen[d.Type] = true
		if len(d.Profiles) == 0 {
			t.Errorf("%s: keine Profile", d.Type)
		}
		for n, p := range d.Profiles {
			if p.Version < 1 {
				t.Errorf("%s/%s: Version < 1", d.Type, n)
			}
		}
		switch d.Kind {
		case KindService:
			if !d.NoTile && (len(d.TileNeeds) == 0 || d.Home == nil) {
				t.Errorf("%s: Dienst-Platz braucht TileNeeds und Home", d.Type)
			}
		case KindNode:
			if len(d.Ports) == 0 {
				t.Errorf("%s: Node-Platz braucht Ports", d.Type)
			}
		default:
			t.Errorf("%s: unbekannte Art", d.Type)
		}
		// Rollen nur für vorhandene Profile.
		for p := range d.Roles {
			if _, ok := d.Profiles[p]; !ok {
				t.Errorf("%s: Rollen für unbekanntes Profil %s", d.Type, p)
			}
		}
	}
}

func TestIntercomProfileAusRollen(t *testing.T) {
	cases := []struct {
		name  string
		roles []string
		want  []string
		warn  bool
	}{
		{"alle", allIntercomRoles, []string{"basis", "deck", "guest", "event-return", "event-links", "notice"}, false},
		{"nur Pflicht", []string{"panels", "status"}, []string{"basis"}, false},
		{"ohne panels", []string{"status", "deck.state", "deck.command"}, []string{"deck"}, true},
		{"halbes Profil", []string{"panels", "status", "deck.state"}, []string{"basis"}, false},
	}
	for _, c := range cases {
		r := Collect(Defs(), Sources{Services: func() []ServiceInfo {
			return []ServiceInfo{{Name: "fremd-sprech", Kind: "intercom", Roles: c.roles}}
		}})
		v := find(t, r, "intercom")
		if len(v.Providers) != 1 || v.Providers[0].Kind != ProviderService {
			t.Fatalf("%s: Anbieter %+v", c.name, v.Providers)
		}
		got := v.Providers[0].Profiles
		if len(got) != len(c.want) {
			t.Errorf("%s: Profile %v, erwartet %v", c.name, got, c.want)
		}
		for _, w := range c.want {
			if got[w] != 1 {
				t.Errorf("%s: Profil %s fehlt", c.name, w)
			}
		}
		if (len(v.Warnings) > 0 && strings.Contains(strings.Join(v.Warnings, "|"), "Pflichtprofil")) != c.warn {
			t.Errorf("%s: Warnungen %v", c.name, v.Warnings)
		}
	}
}

func TestAktiverAnbieterDienst(t *testing.T) {
	svc := func(names ...string) func() []ServiceInfo {
		return func() []ServiceInfo {
			var o []ServiceInfo
			for _, n := range names {
				o = append(o, ServiceInfo{Name: n, Kind: "intercom", Roles: []string{"panels", "status"}})
			}
			return o
		}
	}
	if v := find(t, Collect(Defs(), Sources{}), "intercom"); v.Binding.Provider != "" || v.Binding.Source != "derived" {
		t.Errorf("ohne Anbieter: %+v", v.Binding)
	}
	if v := find(t, Collect(Defs(), Sources{Services: svc("a")}), "intercom"); v.Binding.Provider != "a" || len(v.Warnings) != 0 {
		t.Errorf("ein Anbieter: %+v %v", v.Binding, v.Warnings)
	}
	v := find(t, Collect(Defs(), Sources{Services: svc("zeta", "alpha")}), "intercom")
	if v.Binding.Provider != "alpha" || len(v.Warnings) == 0 {
		t.Errorf("zwei Anbieter: %+v %v", v.Binding, v.Warnings)
	}
}

func TestModulIstAnbieterNull(t *testing.T) {
	mods := func() []ModuleInfo {
		return []ModuleInfo{{Name: "newscut", Mounted: true, Provides: []Provision{{Slot: "newscut", Profiles: map[string]int{"basis": 1}}}},
			{Name: "mcr", Mounted: false, Provides: []Provision{{Slot: "mcr"}}}}
	}
	r := Collect(Defs(), Sources{Modules: mods})
	n := find(t, r, "newscut")
	if len(n.Providers) != 1 || !n.Providers[0].Builtin || n.Binding.Provider != "newscut" {
		t.Errorf("newscut: %+v %+v", n.Providers, n.Binding)
	}
	if m := find(t, r, "mcr"); len(m.Providers) != 0 {
		t.Errorf("nicht gemountetes Modul darf nicht auftauchen: %+v", m.Providers)
	}
}

func TestMcrPlaetze(t *testing.T) {
	r := Collect(Defs(), Sources{McrSlots: func() map[string]string { return nil }})
	if b := find(t, r, "normalizer").Binding; b.Provider != "omp-normalizer" {
		t.Errorf("normalizer: %+v", b)
	}
	if b := find(t, r, "converter").Binding; b.Provider != "" || !b.Inline {
		t.Errorf("converter leer: %+v", b)
	}
	// avdelay hat einen Standardtyp, ist aber inline, solange nichts eingestellt ist.
	if b := find(t, r, "avdelay").Binding; b.Provider != "" || !b.Inline {
		t.Errorf("avdelay leer: %+v", b)
	}
	if b := find(t, r, "splitter").Binding; b.Provider != "omp-audio-split" {
		t.Errorf("splitter: %+v", b)
	}
	r = Collect(Defs(), Sources{McrSlots: func() map[string]string {
		return map[string]string{"converter": "fremd-conv", "normalizer": "fremd-norm"}
	}})
	if b := find(t, r, "converter").Binding; b.Provider != "fremd-conv" || b.Inline {
		t.Errorf("converter gesetzt: %+v", b)
	}
	if b := find(t, r, "normalizer").Binding; b.Provider != "fremd-norm" {
		t.Errorf("normalizer gesetzt: %+v", b)
	}
}

func TestKatalogAnbieter(t *testing.T) {
	cat := func() []CatalogProvision {
		return []CatalogProvision{{NodeType: "omp-normalizer", Provides: []Provision{{Slot: "normalizer", Profiles: map[string]int{"format": 1}}}}, {NodeType: "omp-source"}}
	}
	v := find(t, Collect(Defs(), Sources{Catalog: cat}), "normalizer")
	if len(v.Providers) != 1 || v.Providers[0].Kind != ProviderNodeType || v.Providers[0].Name != "omp-normalizer" || v.Providers[0].Running {
		t.Errorf("%+v", v.Providers)
	}
}

func TestNeuerPlatzOhneAenderungAmSammler(t *testing.T) {
	defs := append(Defs(), Def{Type: "fake", Kind: KindService, Profiles: map[string]ProfileDef{"basis": {Version: 1, Required: true}},
		Roles: map[string][]string{"basis": {"a"}}})
	r := Collect(defs, Sources{Services: func() []ServiceInfo { return []ServiceInfo{{Name: "x", Kind: "fake", Roles: []string{"a"}}} }})
	if v := find(t, r, "fake"); v.Binding.Provider != "x" || v.Providers[0].Profiles["basis"] != 1 {
		t.Errorf("%+v", v)
	}
}

func TestAusgabeStabil(t *testing.T) {
	src := Sources{
		Services: func() []ServiceInfo {
			return []ServiceInfo{{Name: "b", Kind: "intercom", Roles: allIntercomRoles}, {Name: "a", Kind: "intercom", Roles: allIntercomRoles}}
		},
		Catalog: func() []CatalogProvision {
			return []CatalogProvision{{NodeType: "omp-normalizer", Provides: []Provision{{Slot: "normalizer"}}}}
		},
	}
	a, _ := json.Marshal(Collect(Defs(), src))
	b, _ := json.Marshal(Collect(Defs(), src))
	if string(a) != string(b) {
		t.Error("Ausgabe nicht stabil")
	}
}

func TestDefsOhneProduktnamenInDienstPlaetzen(t *testing.T) {
	for _, d := range Defs() {
		if d.Kind == KindService && d.DefaultNode != "" {
			t.Errorf("%s: Dienst-Platz mit festem Node-Typ", d.Type)
		}
	}
}

func TestGewaehlterAnbieterGiltAuchWennErNichtErsterIst(t *testing.T) {
	svc := func() []ServiceInfo {
		return []ServiceInfo{{Name: "alpha", Kind: "intercom", Roles: []string{"panels", "status"}}, {Name: "zeta", Kind: "intercom", Roles: []string{"panels", "status"}}}
	}
	v := find(t, Collect(Defs(), Sources{Services: svc, Bindings: func() map[string]string { return map[string]string{"intercom": "zeta"} }}), "intercom")
	if v.Binding.Provider != "zeta" || v.Binding.Source != "configured" {
		t.Errorf("%+v", v.Binding)
	}
	for _, w := range v.Warnings {
		if strings.Contains(w, "mehrere Anbieter") {
			t.Errorf("bei gesetzter Wahl keine Mehrdeutigkeits-Warnung: %v", v.Warnings)
		}
	}
	// Gewählter Dienst nicht vorhanden: keiner springt ein, Warnung.
	v = find(t, Collect(Defs(), Sources{Services: svc, Bindings: func() map[string]string { return map[string]string{"intercom": "weg"} }}), "intercom")
	if v.Binding.Provider != "" || len(v.Warnings) == 0 {
		t.Errorf("%+v %v", v.Binding, v.Warnings)
	}
}

func TestProfilEventLinksVersion2(t *testing.T) {
	d := Defs()[0]
	v1 := []string{"panels", "status", "event.links.set", "event.links.delete"}
	p, _ := deriveProfiles(d, v1)
	if p["event-links"] != 1 {
		t.Fatalf("Version 1: %v", p)
	}
	p, _ = deriveProfiles(d, append(v1, "event.demand.put", "event.demand.get", "event.demand.delete"))
	if p["event-links"] != 2 {
		t.Fatalf("Version 2: %v", p)
	}
	p, _ = deriveProfiles(d, []string{"panels", "status", "event.demand.put", "event.demand.get", "event.demand.delete"})
	if p["event-links"] != 2 {
		t.Fatalf("Version 2 ohne Version-1-Rollen: %v", p)
	}
	p, _ = deriveProfiles(d, append(v1, "event.demand.put"))
	if p["event-links"] != 1 {
		t.Fatalf("unvollständige Bedarfsrollen: %v", p)
	}
}

func TestNodePlatzPruefungKatalogProfilFarbe(t *testing.T) {
	cat := []CatalogProvision{
		{NodeType: "omp-normalizer", Provides: []Provision{{Slot: "normalizer", Profiles: map[string]int{"format": 1, "colour": 1}}}},
		{NodeType: "conv-a", Provides: []Provision{{Slot: "converter", Profiles: map[string]int{"format": 1}}}},
		{NodeType: "conv-b", Provides: []Provision{{Slot: "converter", Profiles: map[string]int{"format": 1, "colour": 1}}}},
		{NodeType: "conv-c", Provides: []Provision{{Slot: "converter", Profiles: map[string]int{"colour": 1}}}},
	}
	view := func(node string, strict bool) []string {
		r := Collect(Defs(), Sources{
			Catalog:   func() []CatalogProvision { return cat },
			McrSlots:  func() map[string]string { return map[string]string{"converter": node} },
			McrStrict: func() map[string]bool { return map[string]bool{"converter": strict} },
		})
		for _, s := range r.Slots {
			if s.Type == "converter" {
				return s.Warnings
			}
		}
		return nil
	}
	has := func(w []string, sub string) bool {
		for _, x := range w {
			if strings.Contains(x, sub) {
				return true
			}
		}
		return false
	}
	if w := view("conv-a", false); len(w) != 0 {
		t.Errorf("conv-a nicht streng ohne Farbe: %v", w)
	}
	if w := view("conv-a", true); !has(w, "streng ohne Profil „colour“") {
		t.Errorf("conv-a streng: %v", w)
	}
	if w := view("conv-b", false); !has(w, "doppelt") {
		t.Errorf("conv-b nicht streng: %v", w)
	}
	if w := view("conv-b", true); len(w) != 0 {
		t.Errorf("conv-b streng: %v", w)
	}
	if w := view("conv-c", true); !has(w, "Pflichtprofil „format“") {
		t.Errorf("Pflichtprofil: %v", w)
	}
	if w := view("unbekannt", false); !has(w, "nicht als Anbieter") {
		t.Errorf("unbekannter Typ: %v", w)
	}
}

func TestDefaultEingebauterAnbieterVorDienst(t *testing.T) {
	v := SlotView{Providers: []Provider{{Kind: "service", Name: "aaa", Running: true}, {Kind: "module", Name: "review", Running: true}}}
	bindActive(&v, Def{Type: "qc", Kind: KindService}, nil, "")
	if v.Binding.Provider != "review" {
		t.Fatalf("Anbieter Nr. 0 zuerst: %q", v.Binding.Provider)
	}
}
