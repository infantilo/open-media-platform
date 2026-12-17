// Package slots beschreibt austauschbare Fachfunktionen: Ein Platz (Typ) legt fest, was die Plattform über eine Funktion
// bestimmt (Beschriftung, Kachel-Rechte, Profile, Anschluss-Rollen); ein Anbieter füllt ihn (eingebautes Modul, Dienst hinter
// dem Gateway oder Node-Typ aus dem Katalog). Dieses Paket ist rein (ohne Abhängigkeit auf Module oder HTTP) und nur lesend:
// es sammelt, wer einen Platz anbietet, und leitet den derzeit wirksamen Anbieter ab. Gespeichert wird nichts.
package slots

import "sort"

// Kind: Art des Platzes.
type Kind string

const (
	// KindService: Fachdienst mit Personen, Rechten und Kachel (z. B. Intercom).
	KindService Kind = "service"
	// KindNode: Verarbeitungsfunktion in einem Workflow ohne eigene Kachel (z. B. Normalizer).
	KindNode Kind = "node"
)

// Anbieterarten.
const (
	ProviderModule   = "module"
	ProviderService  = "service"
	ProviderNodeType = "node-type"
)

// ProfileDef: ein versionierter Teil des Vertrags eines Platzes.
type ProfileDef struct {
	Version  int  `json:"version"`
	Required bool `json:"required,omitempty"`
}

// PortDef: eine Anschluss-Rolle eines Node-Platzes.
type PortDef struct {
	Dir    string `json:"dir"`    // receiver | sender
	Format string `json:"format"` // video | audio | data
	Multi  bool   `json:"multi,omitempty"`
}

// Home: Stelle der Kachel auf der Startseite (nur Dienst-Plätze).
type Home struct {
	Section string `json:"section"`
	Order   int    `json:"order"`
}

// Def: ein Platz, wie die Plattform ihn festlegt.
type Def struct {
	Type      string                `json:"type"`
	Kind      Kind                  `json:"kind"`
	Label     map[string]string     `json:"label"`
	Icon      string                `json:"icon,omitempty"`
	Home      *Home                 `json:"home,omitempty"`
	TileNeeds []string              `json:"tileNeeds,omitempty"`
	Profiles  map[string]ProfileDef `json:"profiles"`
	Ports     map[string]PortDef    `json:"ports,omitempty"`
	// Roles: je Profil die Vertragsrollen (nur Dienst-Plätze mit Gateway-Vertrag); daraus leitet der Sammler die gemeldeten
	// Profile eines Dienstes ab.
	Roles map[string][]string `json:"-"`
	// RolesV2: Rollen, mit denen ein Profil in Version 2 gilt (auch ohne die Rollen der Version 1).
	RolesV2 map[string][]string `json:"-"`
	// DefaultNode: Standard-Node-Typ eines Node-Platzes (leer = keiner).
	DefaultNode string `json:"defaultNode,omitempty"`
	// NoTile: Dienst-Platz ohne Kachel und Reiter (reine Hintergrundfunktion, z. B. QC).
	NoTile bool `json:"noTile,omitempty"`
	// Settings: Einstellungs-Kern des Platzes (Standardformular der Shell, Prüfung bei der Plattform).
	Settings []Field `json:"settings,omitempty"`
	// Inline: ohne eigenen Anbieter erledigt der Normalizer die Funktion selbst (Converter, A/V-Delay).
	Inline bool `json:"inline,omitempty"`
}

// Provision: was ein Modul oder ein Katalogeintrag anbietet.
type Provision struct {
	Slot     string         `json:"type"`
	Profiles map[string]int `json:"profiles,omitempty"`
	// Media: welche Arten der Node trägt (video, audio, data); nur für Stufen der Verarbeitungskette gebraucht.
	Media []string `json:"media,omitempty"`
}

// ModuleInfo: ein eingebautes Modul.
type ModuleInfo struct {
	Name     string
	Mounted  bool
	Provides []Provision
}

// ServiceInfo: ein laufender Dienst hinter dem Gateway.
type ServiceInfo struct {
	Name  string
	Kind  string
	Roles []string
}

// CatalogProvision: ein Katalog-Node-Typ mit seinen Angeboten.
type CatalogProvision struct {
	NodeType string
	Provides []Provision
}

// Sources: Quellen des Sammlers als Funktionen (kein Import der Pakete, gut testbar). Nil-Funktionen zählen als leer.
type Sources struct {
	Modules  func() []ModuleInfo
	Services func() []ServiceInfo
	Catalog  func() []CatalogProvision
	// McrSlots: Platz-Typ → eingestellter Node-Typ (`mcr.slots`); fehlender oder leerer Eintrag = Standard bzw. inline.
	McrSlots func() map[string]string
	// McrStrict: Platz-Typ → „streng“ (der Normalizer wandelt dann nicht mehr selbst, `Slot.Strict`).
	McrStrict func() map[string]bool
	// Bindings: Platz-Typ → vom Betreiber gewählter Anbieter (nur Dienst-Plätze); leer = keine Wahl.
	Bindings func() map[string]string
}

// Provider: ein Anbieter eines Platzes.
type Provider struct {
	Slot        string         `json:"slot"`
	Kind        string         `json:"kind"`
	Name        string         `json:"name"`
	Profiles    map[string]int `json:"profiles,omitempty"`
	Running     bool           `json:"running"`
	Builtin     bool           `json:"builtin,omitempty"`
	Conformance string         `json:"conformance"`
}

// Binding: der wirksame Anbieter eines Platzes. Source ist in dieser Stufe immer „derived“ (abgeleitet, nicht gespeichert).
type Binding struct {
	Provider string `json:"provider"`
	Source   string `json:"source"`
	// Inline: die Funktion bleibt im Normalizer (kein eigener Anbieter eingestellt).
	Inline bool `json:"inline,omitempty"`
}

// SlotView: ein Platz mit seinen Anbietern.
type SlotView struct {
	Def
	Providers []Provider `json:"providers"`
	Binding   Binding    `json:"binding"`
	Warnings  []string   `json:"warnings,omitempty"`
}

// Result: Ergebnis des Sammlers.
type Result struct {
	Slots []SlotView `json:"slots"`
}

// Collect sammelt Anbieter für die Plätze in `defs`. Reihenfolge der Ausgabe: wie `defs`; Anbieter je Platz nach Art, dann Name.
func Collect(defs []Def, src Sources) Result {
	var mods []ModuleInfo
	if src.Modules != nil {
		mods = src.Modules()
	}
	var svcs []ServiceInfo
	if src.Services != nil {
		svcs = src.Services()
	}
	var cat []CatalogProvision
	if src.Catalog != nil {
		cat = src.Catalog()
	}
	var mcr map[string]string
	strict := map[string]bool{}
	if src.McrStrict != nil {
		strict = src.McrStrict()
	}
	if src.McrSlots != nil {
		mcr = src.McrSlots()
	}
	var chosen map[string]string
	if src.Bindings != nil {
		chosen = src.Bindings()
	}
	out := Result{Slots: make([]SlotView, 0, len(defs))}
	for _, d := range defs {
		v := SlotView{Def: d, Providers: []Provider{}}
		for _, m := range mods {
			for _, p := range m.Provides {
				if p.Slot == d.Type && m.Mounted {
					v.Providers = append(v.Providers, Provider{Slot: d.Type, Kind: ProviderModule, Name: m.Name, Profiles: p.Profiles, Running: true, Builtin: true, Conformance: "unknown"})
				}
			}
		}
		for _, s := range svcs {
			if s.Kind != d.Type {
				continue
			}
			prof, warn := deriveProfiles(d, s.Roles)
			v.Warnings = append(v.Warnings, prefix(s.Name, warn)...)
			v.Providers = append(v.Providers, Provider{Slot: d.Type, Kind: ProviderService, Name: s.Name, Profiles: prof, Running: true, Conformance: "unknown"})
		}
		for _, c := range cat {
			for _, p := range c.Provides {
				if p.Slot == d.Type {
					v.Providers = append(v.Providers, Provider{Slot: d.Type, Kind: ProviderNodeType, Name: c.NodeType, Profiles: p.Profiles, Conformance: "unknown"})
				}
			}
		}
		sort.SliceStable(v.Providers, func(i, j int) bool {
			a, b := v.Providers[i], v.Providers[j]
			if a.Kind != b.Kind {
				return a.Kind < b.Kind
			}
			return a.Name < b.Name
		})
		bindActive(&v, d, mcr, chosen[d.Type])
		if d.Kind == KindNode {
			checkNodeBinding(&v, d, strict[d.Type])
		}
		out.Slots = append(out.Slots, v)
	}
	return out
}

func prefix(name string, w []string) []string {
	out := make([]string, 0, len(w))
	for _, x := range w {
		out = append(out, name+": "+x)
	}
	return out
}

// deriveProfiles: gemeldete Profile eines Dienstes aus seinen Rollen. Ein Profil gilt, wenn alle seine Rollen vorhanden sind.
// Fehlt ein Pflichtprofil, kommt eine Warnung.
func deriveProfiles(d Def, roles []string) (map[string]int, []string) {
	have := map[string]bool{}
	for _, r := range roles {
		have[r] = true
	}
	prof := map[string]int{}
	var warn []string
	names := make([]string, 0, len(d.Profiles))
	for n := range d.Profiles {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		need, ok := d.Roles[n]
		if !ok {
			continue
		}
		all := len(need) > 0
		for _, r := range need {
			if !have[r] {
				all = false
			}
		}
		if v2 := d.RolesV2[n]; len(v2) > 0 && hasAll(have, v2) {
			// Version 2 gilt auch ohne die Rollen der Version 1 (ein Anbieter darf nur den Bedarf kennen).
			prof[n] = d.Profiles[n].Version + 1
		} else if all {
			prof[n] = d.Profiles[n].Version
		} else if d.Profiles[n].Required {
			warn = append(warn, "Pflichtprofil „"+n+"“ nicht erfüllt")
		}
	}
	return prof, warn
}

// bindActive leitet den wirksamen Anbieter ab (nur Anzeige, nichts wird gespeichert).
func bindActive(v *SlotView, d Def, mcr map[string]string, chosen string) {
	v.Binding = Binding{Source: "derived"}
	if d.Kind == KindNode {
		if t, set := mcr[d.Type]; set && t != "" {
			v.Binding.Provider = t
			return
		}
		if d.Inline {
			v.Binding.Inline = true
			return
		}
		v.Binding.Provider = d.DefaultNode
		return
	}
	// Gewählter Anbieter: gilt, solange er unter den Anbietern ist; läuft er nicht, bleibt die Wahl stehen (Warnung), es springt keiner ein.
	if chosen != "" {
		for _, p := range v.Providers {
			if p.Name == chosen {
				v.Binding = Binding{Provider: chosen, Source: "configured"}
				if !p.Running {
					v.Warnings = append(v.Warnings, "gewählter Anbieter läuft nicht: "+chosen)
				}
				return
			}
		}
		v.Warnings = append(v.Warnings, "gewählter Anbieter nicht vorhanden: "+chosen)
		return
	}
	// Dienst-Plätze: wie das Gateway heute — eingebaute Module zuerst (sie sind einzig), sonst erster laufender Dienst alphabetisch.
	var running []Provider
	for _, p := range v.Providers {
		if p.Running {
			running = append(running, p)
		}
	}
	if len(running) == 0 {
		return
	}
	// Eingebaute Module zuerst (Anbieter Nr. 0), dann Dienste alphabetisch.
	sort.SliceStable(running, func(i, j int) bool {
		if mi, mj := running[i].Kind == "module", running[j].Kind == "module"; mi != mj {
			return mi
		}
		return running[i].Name < running[j].Name
	})
	v.Binding.Provider = running[0].Name
	if len(running) > 1 {
		v.Warnings = append(v.Warnings, "mehrere Anbieter, keine Wahl: erster in alphabetischer Reihenfolge wirkt")
	}
}

func hasAll(have map[string]bool, roles []string) bool {
	for _, r := range roles {
		if !have[r] {
			return false
		}
	}
	return true
}

// checkNodeBinding prüft den gewählten Node-Typ eines Node-Platzes gegen den Katalog: ist er als Anbieter eingetragen, erfüllt er die
// Pflichtprofile, und wird die Farbumrechnung nicht doppelt oder gar nicht erbracht?
func checkNodeBinding(v *SlotView, d Def, strict bool) {
	if v.Binding.Provider == "" {
		return
	}
	var prov *Provider
	for i := range v.Providers {
		if v.Providers[i].Name == v.Binding.Provider {
			prov = &v.Providers[i]
		}
	}
	if prov == nil {
		v.Warnings = append(v.Warnings, "Node-Typ „"+v.Binding.Provider+"“ ist im Katalog nicht als Anbieter dieses Platzes eingetragen")
		return
	}
	names := make([]string, 0, len(d.Profiles))
	for n, pd := range d.Profiles {
		if pd.Required && prov.Profiles[n] == 0 {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		v.Warnings = append(v.Warnings, "Pflichtprofil „"+n+"“ nicht gemeldet von "+prov.Name)
	}
	// Farbe (Converter): ohne Profil `colour` rechnet der Converter nicht um. Streng → Abweichung blockiert mit Alarm; sonst bleibt der
	// Normalizer zuständig. Mit Profil und ohne `strict` können Converter und Normalizer beide umrechnen.
	if d.Type == "converter" {
		switch {
		case prov.Profiles["colour"] == 0 && strict:
			v.Warnings = append(v.Warnings, "streng ohne Profil „colour“: Farbraum/Transfer wird nicht umgerechnet, eine Abweichung blockiert mit Alarm")
		case prov.Profiles["colour"] > 0 && !strict:
			v.Warnings = append(v.Warnings, "Profil „colour“ vorhanden, aber nicht streng: Farbe kann doppelt umgerechnet werden (Converter und Normalizer)")
		}
	}
}
