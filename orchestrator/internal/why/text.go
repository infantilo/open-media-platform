package why

import (
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/flowstate"
)

type text struct {
	headline, cause string
	steps           []string
}

// Platzhalter: {node} betroffene Stelle, {other} Gegenstelle, {detail} Meldung des Nodes.
var texts = map[string]map[string]text{
	"healthy": {
		"de": {"Bei {node} ist nichts auffällig", "Alle gemessenen Eingänge liefern.", nil},
		"en": {"Nothing unusual at {node}", "All measured inputs are delivering.", nil},
	},
	"idle-no-reader": {
		"de": {"{node} läuft sparsam: niemand liest", "Ohne Abnehmer wird die Bildrate absichtlich reduziert. Das ist kein Fehler.", []string{"Den Ausgang mit einem Abnehmer verbinden oder die Vorschau öffnen."}},
		"en": {"{node} is saving power: nobody is reading", "Without a consumer the frame rate is reduced on purpose. This is not a fault.", []string{"Connect the output to a consumer or open the preview."}},
	},
	"not-connected": {
		"de": {"{node} hat keine Quelle", "Kein Eingang ist verbunden.", []string{"Im Flow-Editor die gewünschte Quelle auf den Eingang ziehen.", "Läuft ein Workflow, prüfen, ob er diese Verbindung vorsieht."}},
		"en": {"{node} has no source", "No input is connected.", []string{"Drag the wanted source onto the input in the flow editor.", "If a workflow is running, check whether it includes this connection."}},
	},
	"format-rejected": {
		"de": {"{node} nimmt die Quelle „{other}“ nicht an", "{detail}", []string{"Format der Quelle und von {node} vergleichen und angleichen.", "Oder einen Scaler/Normalizer dazwischenschalten."}},
		"en": {"{node} does not accept the source “{other}”", "{detail}", []string{"Compare and align the format of the source and of {node}.", "Or insert a scaler/normalizer in between."}},
	},
	"source-stalled": {
		"de": {"{node} liefert nichts mehr", "Der Prozess hält den Ausgang offen, schreibt aber keine Daten. {detail}", []string{"Prüfen, ob am Eingang der Quelle ein Signal anliegt (Datei am Ende, Kamera, Netz).", "Kachel {node}: Diagnose ansehen.", "Hilft das nicht: {node} neu starten. Betroffen ist dann auch „{other}“."}},
		"en": {"{node} stopped delivering", "The process keeps the output open but writes no data. {detail}", []string{"Check whether the source has an input signal (file ended, camera, network).", "Tile {node}: look at the diagnosis.", "If that does not help: restart {node}. This also affects “{other}”."}},
	},
	"no-writer": {
		"de": {"Niemand schreibt den Ausgang von {node}", "Der Ausgang ist angelegt, aber kein Prozess hält ihn. {detail}", []string{"Unter Hosts/Instanzen prüfen, ob {node} läuft.", "{node} neu starten."}},
		"en": {"Nobody writes the output of {node}", "The output exists but no process holds it. {detail}", []string{"Check under hosts/instances whether {node} is running.", "Restart {node}."}},
	},
	"never-started": {
		"de": {"{node} hat noch nie Daten geliefert", "Seit dem Start kam nichts an diesem Ausgang an. {detail}", []string{"Prüfen, ob {node} fertig eingerichtet ist (Datei, Gerät, Adresse).", "Kachel {node}: Diagnose ansehen."}},
		"en": {"{node} has never delivered data", "Nothing has appeared on this output since it started. {detail}", []string{"Check that {node} is fully set up (file, device, address).", "Tile {node}: look at the diagnosis."}},
	},
	"source-slow": {
		"de": {"{node} liefert zu wenige Bilder", "Am Ausgang kommt weniger an als eingestellt. {detail}", []string{"Last des Rechners von {node} prüfen.", "Format verkleinern oder Effekte abschalten."}},
		"en": {"{node} delivers too few frames", "Less arrives at the output than configured. {detail}", []string{"Check the load of the host running {node}.", "Use a smaller format or switch off effects."}},
	},
	"loss-in-node": {
		"de": {"{node} verliert Daten von „{other}“", "Die Quelle läuft, {node} bekommt aber nicht alles.", []string{"Last des Rechners von {node} prüfen.", "Läuft die Quelle auf einem anderen Rechner: Netz und Uhrzeit prüfen."}},
		"en": {"{node} is losing data from “{other}”", "The source is running but {node} does not get everything.", []string{"Check the load of the host running {node}.", "If the source runs on another host: check network and clock."}},
	},
	"node-problem": {
		"de": {"{node} meldet ein Problem", "{detail}", []string{"Kachel {node}: Diagnose ansehen und der Meldung folgen."}},
		"en": {"{node} reports a problem", "{detail}", []string{"Tile {node}: look at the diagnosis and follow the message."}},
	},
	"node-unhealthy": {
		"de": {"{node} antwortet nicht richtig", "Der Node meldet sich nicht als gesund (ausgefallen oder hängt).", []string{"Unter Hosts/Instanzen prüfen, ob {node} läuft und wie oft er neu gestartet wurde.", "{node} neu starten."}},
		"en": {"{node} is not responding properly", "The node does not report as healthy (failed or stuck).", []string{"Check under hosts/instances whether {node} runs and how often it was restarted.", "Restart {node}."}},
	},
	"source-gone": {
		"de": {"Die Quelle von {node} gibt es nicht mehr", "Die Verbindung zeigt auf einen Ausgang, der nicht mehr angemeldet ist.", []string{"Prüfen, ob die Quelle noch läuft, und neu verbinden."}},
		"en": {"The source of {node} no longer exists", "The connection points to an output that is no longer registered.", []string{"Check that the source is still running and reconnect."}},
	},
	"shm-full": {
		"de": {"Der gemeinsame Speicher ist fast voll", "Über ihn laufen Bild und Ton. Ist er voll, kommen bei {node} und anderen keine Daten mehr an.", []string{"Nicht gebrauchte Instanzen und Workflows stoppen.", "Unter Administration → MXL-Flows nach Resten beendeter Schreiber sehen."}},
		"en": {"Shared memory is almost full", "Picture and sound travel through it. When it is full, {node} and others receive no more data.", []string{"Stop instances and workflows that are not needed.", "Look for leftovers of ended writers under Administration → MXL flows."}},
	},
	"node-gone": {
		"de": {"Dieser Node ist nicht mehr da", "Er ist nicht (mehr) angemeldet.", []string{"Unter Hosts/Instanzen prüfen, ob die Instanz läuft."}},
		"en": {"This node is gone", "It is not (or no longer) registered.", []string{"Check under hosts/instances whether the instance is running."}},
	},
	"loop": {
		"de": {"Die Verbindungen bei {node} laufen im Kreis", "Eine Ursache lässt sich so nicht bestimmen.", []string{"Verbindungen im Flow-Editor prüfen."}},
		"en": {"The connections at {node} form a loop", "A cause cannot be determined this way.", []string{"Check the connections in the flow editor."}},
	},
	"unmeasured": {
		"de": {"Zu {node} gibt es keinen Messwert", "Die Eingänge werden nicht gemessen (kein MXL, anderer Rechner ohne aktuellen Agent).", []string{"Kachel {node}: Diagnose ansehen."}},
		"en": {"There is no measurement for {node}", "The inputs are not measured (not MXL, or another host without a recent agent).", []string{"Tile {node}: look at the diagnosis."}},
	},
}

var evidence = map[string]map[string]string{
	"de": {flowstate.Stalled: "Schreibstand unverändert", flowstate.NoWriter: "Kein Schreiber am Ausgang", flowstate.Waiting: "Noch nie geschrieben",
		flowstate.Degraded: "Bildrate unter dem Soll", flowstate.Rejected: "Empfänger meldet ein Problem am Eingang", "lost": "Empfänger zählt verlorene Bilder/Tonblöcke"},
	"en": {flowstate.Stalled: "Write position unchanged", flowstate.NoWriter: "No writer on the output", flowstate.Waiting: "Never written",
		flowstate.Degraded: "Frame rate below nominal", flowstate.Rejected: "Receiver reports a problem on the input", "lost": "Receiver counts lost frames/audio blocks"},
}

func render(f finding, lang string) Result {
	// Wie überall im Orchestrator: ohne ausdrückliches „en“ deutsch.
	if lang != "en" {
		lang = "de"
	}
	t := texts[f.rule][lang]
	fill := strings.NewReplacer("{node}", f.node.Label, "{other}", f.source.Label, "{detail}", f.detail)
	r := Result{Rule: f.rule, Severity: f.severity, Confidence: f.confidence, Headline: fill.Replace(t.headline), Cause: strings.TrimSpace(fill.Replace(t.cause))}
	for _, s := range t.steps {
		r.Steps = append(r.Steps, Step{Text: fill.Replace(s), Node: f.node.ID})
	}
	if m := f.media; m != nil {
		if e := evidence[lang][m.State]; e != "" {
			r.Evidence = append(r.Evidence, e)
		}
		if m.Losing {
			r.Evidence = append(r.Evidence, evidence[lang]["lost"])
		}
	}
	return r
}
