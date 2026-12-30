package mcr

import (
	"regexp"
	"strings"
	"sync"
)

// Hinweistexte des MCR (Durchsicht O6). Jeder Text hat einen Schlüssel; die Oberfläche übersetzt ihn, der deutsche Text bleibt Rückfall
// (und das, was in der Datenbank steht). Die Werte werden aus dem fertigen Text wieder gelesen (Classify).
const (
	msgRetSrcMissing   = "Rückweg „%s“: Quellleitung %q nicht gefunden"
	msgRetMixerFields  = "Rückweg „%s“: Mischer-Quelle ohne Rolle oder Aux-Bus"
	msgRetMixerComment = "Rückweg „%s“: Mischer-Quelle ohne Kommentarkanal — der Kommentator würde sich selbst hören, kein Rückweg"
	msgRetPolicy       = "Rückweg „%s“: Regel „%s“ unbekannt (hold, newest, priority)"
	msgRetNoSource     = "Rückweg „%s“: keine Quelle eingetragen"
	msgRetIntercom     = "Rückweg „%s“: Intercom nicht erreichbar oder lehnt ab (%v %d %s)"
	msgRetSrcIdle      = "Rückweg „%s“: Quellleitung läuft noch nicht"
	msgRetSrcNoAudio   = "Rückweg „%s“: Quellleitung hat keinen Tonsender"
	msgRetMixerIdle    = "Rückweg „%s“: Mischer %q läuft nicht — kein N-1, kein Rückweg"
	msgRetN1           = "Rückweg „%s“: N-1-Bus am Mischer nicht anlegbar (%v)"
	msgRetN1Sender     = "Rückweg „%s“: Mischer hat keinen Sender für den N-1-Bus"
	msgRetProgIn       = "Rückweg „%s“: Programmeingang %d am Intercom nicht gefunden"
	msgRetSrcLink      = "Rückweg „%s“: Quelle nicht verbindbar (%v)"
	msgRetNodeIdle     = "Rückweg „%s“: Rückleitungs-Node läuft noch nicht"
	msgRetMixMissing   = "Rückweg „%s“: Mix-Ausgang oder Rückleitungs-Empfänger nicht gefunden"
	msgRetLink         = "Rückweg „%s“: Rückleitung nicht verbindbar (%v)"
	msgLinkLineGone    = "Sprechweg zu einer Leitung, die es nicht mehr gibt"
	msgLinkReturnTaken = "Leitung „%s“: die Rückleitung trägt schon den Rückweg, der Kanal-Mix kommt nicht darauf"
	msgLinkGroup       = "Gruppe „%s“ nicht erfüllt"
	msgLinkMember      = "Teilnehmer „%s“ abgelehnt (%s)"
	msgIcTeardown      = "Intercom nicht erreichbar: Die Rückwege werden noch abgebaut."
	msgCapUnavailable  = "Vorprüfung nicht verfügbar."
	msgCapNoHost       = "Kein Host mit bekannter Kapazität erreichbar — die Vorprüfung kann nichts belegen."
	msgCapCPU          = "Rechenleistung: erwartet %.1f Kerne, frei bis zur Überlastschwelle (%.0f %%) %.1f Kerne."
	msgCapSpread       = "Die Summe reicht, aber die Instanzen lassen sich nicht auf die einzelnen Hosts verteilen (ein Host zu klein für die großen Node-Typen)."
	msgCapMem          = "Arbeitsspeicher: erwartet %d MB, frei bis zur Überlastschwelle (%.0f %%) %d MB."
	msgCapHintProfile  = "Hinweis: für mindestens einen Node-Typ liegt noch kein gemessenes Profil vor, die Vorprüfung nutzt Richtwerte."
)

var warnTemplates = []struct {
	key    string
	format string
	params []string
}{
	{"ret.srcMissing", msgRetSrcMissing, []string{"line", "source"}},
	{"ret.mixerFields", msgRetMixerFields, []string{"line"}},
	{"ret.mixerComment", msgRetMixerComment, []string{"line"}},
	{"ret.policy", msgRetPolicy, []string{"line", "policy"}},
	{"ret.noSource", msgRetNoSource, []string{"line"}},
	{"ret.intercom", msgRetIntercom, []string{"line", "error", "status", "detail"}},
	{"ret.srcIdle", msgRetSrcIdle, []string{"line"}},
	{"ret.srcNoAudio", msgRetSrcNoAudio, []string{"line"}},
	{"ret.mixerIdle", msgRetMixerIdle, []string{"line", "mixer"}},
	{"ret.n1", msgRetN1, []string{"line", "error"}},
	{"ret.n1Sender", msgRetN1Sender, []string{"line"}},
	{"ret.progIn", msgRetProgIn, []string{"line", "n"}},
	{"ret.srcLink", msgRetSrcLink, []string{"line", "error"}},
	{"ret.nodeIdle", msgRetNodeIdle, []string{"line"}},
	{"ret.mixMissing", msgRetMixMissing, []string{"line"}},
	{"ret.link", msgRetLink, []string{"line", "error"}},
	{"link.lineGone", msgLinkLineGone, []string{}},
	{"link.returnTaken", msgLinkReturnTaken, []string{"line"}},
	{"link.group", msgLinkGroup, []string{"group"}},
	{"link.member", msgLinkMember, []string{"member", "reason"}},
	{"ic.teardown", msgIcTeardown, []string{}},
	{"cap.unavailable", msgCapUnavailable, []string{}},
	{"cap.noHost", msgCapNoHost, []string{}},
	{"cap.cpu", msgCapCPU, []string{"need", "limit", "free"}},
	{"cap.spread", msgCapSpread, []string{}},
	{"cap.mem", msgCapMem, []string{"need", "limit", "free"}},
	{"cap.hintProfile", msgCapHintProfile, []string{}},
}

// Message ist ein Hinweis in maschinenlesbarer Form.
type Message struct {
	Key    string            `json:"key,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	Text   string            `json:"text"`
}

var verbRE = regexp.MustCompile(`%[.0-9]*[qsvdf]|%%`)

var warnPatterns = sync.OnceValue(func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(warnTemplates))
	for i, t := range warnTemplates {
		var b strings.Builder
		b.WriteString("(?s)^")
		last := 0
		for _, m := range verbRE.FindAllStringIndex(t.format, -1) {
			b.WriteString(regexp.QuoteMeta(t.format[last:m[0]]))
			switch t.format[m[1]-1] {
			case '%':
				b.WriteString("%")
			case 'q':
				b.WriteString(`"((?:[^"\\]|\\.)*)"`)
			case 'd', 'f':
				b.WriteString(`(-?[0-9.]+)`)
			default:
				b.WriteString(`(.*?)`)
			}
			last = m[1]
		}
		b.WriteString(regexp.QuoteMeta(t.format[last:]))
		b.WriteString("$")
		out[i] = regexp.MustCompile(b.String())
	}
	return out
})

// Classify erkennt Schlüssel und Werte eines Hinweistextes. Der Vorsatz der Sprechwege bleibt Teil von `Text`, zählt aber nicht
// zum Muster; unbekannte Texte kommen ohne Schlüssel zurück.
func Classify(text string) Message {
	msg := Message{Text: text}
	body := strings.TrimPrefix(text, linkWarnPrefix)
	for i, re := range warnPatterns() {
		m := re.FindStringSubmatch(body)
		if m == nil {
			continue
		}
		t := warnTemplates[i]
		msg.Key, msg.Params = t.key, map[string]string{}
		for j, name := range t.params {
			msg.Params[name] = m[j+1]
		}
		break
	}
	return msg
}

// ClassifyAll für eine Liste.
func ClassifyAll(texts []string) []Message {
	out := make([]Message, 0, len(texts))
	for _, t := range texts {
		out = append(out, Classify(t))
	}
	return out
}
