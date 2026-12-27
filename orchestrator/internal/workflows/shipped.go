package workflows

import (
	"embed"
	"encoding/json"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/version"
)

//go:embed templates/*.json
var shippedFS embed.FS

// TemplateText ist der Anzeigetext einer Vorlage in einer Sprache.
type TemplateText struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Template ist eine mitgelieferte Workflow-Vorlage. Document hat das Format von Export/Import; angelegt wird darüber nichts.
type Template struct {
	ID       string                  `json:"id"`
	Text     map[string]TemplateText `json:"text"` // "de", "en"
	Document json.RawMessage         `json:"document"`
}

var shipped = []struct{ id, deName, deDesc, enName, enDesc string }{
	{"fernsehplatz", "Fernsehplatz (3 Sendekanäle)", "Playout-Automation, Kanal-Player, Bild- und Tonmischer für drei Sendekanäle.", "TV desk (3 channels)", "Playout automation, channel players, video and audio mixer for three channels."},
	{"radio-moderationsplatz", "Radio-Moderationsplatz", "Segue-Player, Radio-Automation, Mischer, Mikrofon, Abhöre, GPIO und Studio-Logik.", "Radio presenter desk", "Segue player, radio automation, mixer, microphone, monitoring, GPIO and studio logic."},
	{"kommentarplatz", "Kommentarplatz", "Kommentar von außen im Browser: Programmbild an den Kommentator, Intercom, Programmverzögerung und Endmischung.", "Commentary position", "Remote commentary in the browser: programme picture to the commentator, intercom, programme delay and final mix."},
	{"ograf-folgt-pips", "OGraf folgt PIPs", "Grafik „PIP-Wand“, deren Fenster den PIP-Slots des Bildmischers folgen (480p25). Braucht den OGraf-Node.", "OGraf follows PIPs", "“PIP wall” graphic whose windows follow the video mixer's PIP slots (480p25). Needs the OGraf node."},
	{"virtuelles-studio", "Virtuelles Studio", "Kamera per Handy oder Browser in einem gerechneten Studio mit zwei Monitorflächen.", "Virtual studio", "Phone or browser camera in a computed studio with two monitor surfaces."},
	{"zonentrennung", "Zonentrennung (MXL-Domains)", "Zwei Domains, Übergang nur über die Domain-Brücke. Braucht die Domains demo-studio und demo-external.", "Zone separation (MXL domains)", "Two domains, crossing only through the domain bridge. Needs the domains demo-studio and demo-external."},
	{"redundanter-sendeweg", "Redundanter Sendeweg", "Zwei Mischer (einer als Live-Standby) hinter einem Umschalter.", "Redundant send path", "Two mixers (one as live standby) behind a failover switch."},
}

// Templates liefert die mitgelieferten Vorlagen in fester Reihenfolge.
func Templates() []Template {
	out := make([]Template, 0, len(shipped))
	for _, s := range shipped {
		raw, err := shippedFS.ReadFile("templates/" + s.id + ".json")
		if err != nil {
			panic("Vorlage fehlt: " + s.id) // eingebettet, per Test abgesichert
		}
		out = append(out, Template{ID: s.id, Document: stamped(raw), Text: map[string]TemplateText{
			"de": {s.deName, s.deDesc}, "en": {s.enName, s.enDesc},
		}})
	}
	return out
}

// stamped trägt die laufende Version ein: die Vorlage gehört zu diesem Stand und ist kein „älterer Export“.
func stamped(raw []byte) json.RawMessage {
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil {
		return raw
	}
	doc["meta"], _ = json.Marshal(ExportMeta{OrchestratorVersion: version.Version})
	out, err := json.Marshal(doc)
	if err != nil {
		return raw
	}
	return out
}
