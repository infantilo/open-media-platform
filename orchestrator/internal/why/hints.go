package why

import (
	"fmt"
	"slices"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
)

// PortHint ist, was ein Node billig über den Inhalt eines Anschlusses gemessen hat. Hinweise ändern weder Regel noch
// Schwere und alarmieren nie.
type PortHint struct {
	Node, Dir           string // Dir: "in" | "out"
	Video, Audio        bool
	Still, Dark, Silent bool
}

const (
	// StillAfterSec, SilentAfterSec: so lange unverändert bzw. still, bis es genannt wird.
	StillAfterSec  = 10
	SilentAfterSec = 10
	DarkPct        = 98
)

var hintText = map[string]map[string][2]string{ // [Quelle, ab einer Station]
	"de": {
		"still":  {"%s zeigt seit über 10 s ein unbewegtes Bild (Standbild oder Testbild).", "Ab %s steht das Bild; der Eingang bewegt sich noch."},
		"dark":   {"%s liefert ein dunkles (schwarzes) Bild.", "Ab %s ist das Bild dunkel; am Eingang ist es das nicht."},
		"silent": {"%s liefert keinen hörbaren Ton.", "Ab %s ist kein Ton mehr zu hören; am Eingang noch schon (Fader oder Stummschaltung prüfen)."},
	},
	"en": {
		"still":  {"%s has shown an unchanged picture for more than 10 s (still or test pattern).", "The picture freezes at %s; its input is still moving."},
		"dark":   {"%s delivers a dark (black) picture.", "The picture turns dark at %s; its input is not."},
		"silent": {"%s delivers no audible sound.", "Sound is lost at %s; its input still has it (check fader or mute)."},
	},
}

// Hints nennt je Art die erste Station von den Quellen her, an deren Ausgang das Merkmal auftritt, am Eingang aber nicht.
func Hints(f Facts, ports []PortHint, target, lang string) []string {
	text, ok := hintText[lang]
	if !ok {
		text = hintText["de"]
	}
	ix := build(f)
	var order []string
	seen := map[string]bool{}
	var walkUp func(string)
	walkUp = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		for _, e := range f.Edges {
			if ix.owner[e.ToReceiver] == id && ix.owner[e.FromSender] != "" {
				walkUp(ix.owner[e.FromSender])
			}
		}
		order = append(order, id)
	}
	walkUp(target)
	var out []string
	for _, kind := range []struct {
		name string
		has  func(PortHint) bool
		is   func(PortHint) bool
	}{
		{"still", func(p PortHint) bool { return p.Video }, func(p PortHint) bool { return p.Still }},
		{"dark", func(p PortHint) bool { return p.Video }, func(p PortHint) bool { return p.Dark }},
		{"silent", func(p PortHint) bool { return p.Audio }, func(p PortHint) bool { return p.Silent }},
	} {
		for _, node := range order {
			at := func(dir string) (measured, marked bool) {
				for _, p := range ports {
					if p.Node == node && p.Dir == dir && kind.has(p) {
						measured = true
						marked = marked || kind.is(p)
					}
				}
				return
			}
			_, outMarked := at("out")
			inMeasured, inMarked := at("in")
			// Ein Abnehmer ohne Ausgang (Monitor) zeigt nur, was er bekommt — das sagt schon die Station davor.
			if !outMarked || inMarked {
				continue
			}
			from := 0
			if inMeasured {
				from = 1
			} else if slices.ContainsFunc(f.Edges, func(e graph.Edge) bool { return ix.owner[e.ToReceiver] == node }) {
				continue // hat Eingänge, die nicht gemessen sind: keine Aussage, wo es entsteht
			}
			out = append(out, fmt.Sprintf(text[kind.name][from], ix.nodes[node].Label))
			break
		}
	}
	return out
}
