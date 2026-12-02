package mcr

import "strings"

// Englische Fassung der Befundtexte. Nur die Befundfelder werden übersetzt (nicht die ganze Antwort), damit Namen von
// Events und Leitungen unangetastet bleiben. Eigene Handlungsschritte des Hauses (`runbook`) bleiben, wie sie sind.
var diagnosisEN = map[string]string{
	"Eingang läuft nicht": "Input is not running",
	"Der Eingangs-Node der Leitung ist nicht gestartet oder abgestürzt.":           "The input node of the line is not started or has crashed.",
	"keine laufende Instanz für den Eingang":                                       "no running instance for the input",
	"Instanzliste prüfen: Startfehler und Protokoll des Eingangs-Nodes ansehen.":   "Check the instance list: look at start errors and the log of the input node.",
	"Instanz neu starten; bei wiederholtem Absturz anderen Host wählen.":           "Restart the instance; if it keeps crashing, choose another host.",
	"Leitung nicht verbunden":                                                      "Line not connected",
	"Der Eingang bekommt keine Verbindung zur Gegenstelle.":                        "The input cannot connect to the far end.",
	"Gegenstelle fragen, ob dort gesendet wird.":                                   "Ask the far end whether they are sending.",
	"Adresse, Port und Betriebsart (Caller/Listener) beider Seiten vergleichen.":   "Compare address, port and mode (caller/listener) on both sides.",
	"Passphrase und Stream-ID prüfen.":                                             "Check passphrase and stream ID.",
	"Netzweg und Firewall prüfen; wenn vorhanden auf die Reserveleitung schalten.": "Check network path and firewall; switch to the backup line if there is one.",
	"Wartet auf Signal": "Waiting for signal",
	"Der Eingang ist bereit, die Gegenstelle sendet (noch) nicht.": "The input is ready, the far end is not sending (yet).",
	"Verbunden, aber keine Daten":                                  "Connected, but no data",
	"Die Verbindung steht, es kommen jedoch keine Nutzdaten an.":   "The connection is up, but no payload arrives.",
	"Bitrate 0 kbit/s": "bit rate 0 kbit/s",
	"Gegenstelle prüfen: läuft dort der Encoder, ist die richtige Quelle aufgeschaltet?":                          "Check the far end: is the encoder running, is the right source selected?",
	"Stream-ID bzw. Ton-/Bild-PIDs prüfen.":                                                                       "Check stream ID or audio/video PIDs.",
	"Paketverluste auf der Leitung":                                                                               "Packet loss on the line",
	"Auf dem Übertragungsweg gehen Pakete verloren; Bild- und Tonstörungen folgen daraus.":                        "Packets are lost on the way; picture and sound disturbances follow from that.",
	"Pufferzeit (Latenz) der Leitung erhöhen, Richtwert mindestens das Vierfache der Laufzeit.":                   "Increase the buffer time (latency) of the line, at least four times the round trip time as a guide.",
	"Sendebitrate an der Gegenstelle senken.":                                                                     "Lower the send bit rate at the far end.",
	"Netzweg prüfen bzw. auf die Reserveleitung wechseln.":                                                        "Check the network path or switch to the backup line.",
	"Aufbereitung läuft nicht":                                                                                    "Processing is not running",
	"Der Normalizer der Leitung ist nicht gestartet oder abgestürzt.":                                             "The normalizer of the line is not started or has crashed.",
	"keine laufende Instanz für den Normalizer":                                                                   "no running instance for the normalizer",
	"Event-Workflow prüfen und die Normalizer-Rolle neu starten.":                                                 "Check the event workflow and restart the normalizer role.",
	"Ressourcen des Hosts prüfen (CPU, Speicher).":                                                                "Check the resources of the host (CPU, memory).",
	"Der Normalizer kann das Signal nicht verarbeiten.":                                                           "The normalizer cannot process the signal.",
	"Meldung des Normalizers prüfen.":                                                                             "Check the message of the normalizer.",
	"Normalizer neu starten; bei Formatproblem das Format an der Gegenstelle ändern.":                             "Restart the normalizer; for a format problem change the format at the far end.",
	"Das Eingangsformat weicht in einem Punkt ab, der nach der Einstellung nicht gewandelt wird (z. B. HDR/SDR).": "The input format differs in a point that is not converted according to the setting (e.g. HDR/SDR).",
	"Gegenstelle auf das Hausformat umstellen lassen.":                                                            "Ask the far end to switch to the house format.",
	"Oder an der Leitung das Hausformat bzw. die Regel für die Übertragungsfunktion bewusst ändern.":              "Or deliberately change the house format or the transfer function rule of the line.",
	"Am Normalizer kommt nichts an: Quelle liefert nicht oder ist nicht verbunden.":                               "Nothing arrives at the normalizer: the source delivers nothing or is not connected.",
	"Normalizer wartet auf das Signal":                                                                            "normalizer is waiting for the signal",
	"Prüfen, ob die Quelle läuft und im Flow-Editor mit dem Normalizer verbunden ist.":                            "Check that the source is running and connected to the normalizer in the flow editor.",
	"Bei vorhandener Quelle: gewählte Bild- und Ton-Ausgänge der Leitung prüfen.":                                 "If the source exists: check the selected video and audio outputs of the line.",
	"Übertragung und Aufbereitung ohne Fehler":                                                                    "transport and processing without errors",
	"Signalverlust": "Signal loss",
	"Eingang und Aufbereitung melden keinen Fehler, am Messplatz kommen aber keine neuen Bilder oder Töne mehr an: Der Datenstrom stockt, etwa weil die Quelle steht oder der Rechner überlastet ist.": "Input and processing report no error, but no new pictures or sound reach the measurement point: the stream stalls, for example because the source stopped or the machine is overloaded.",
	"Multiviewer bzw. Abhörstation prüfen: läuft die Leitung noch?":                                          "Check the multiviewer or listening station: is the line still running?",
	"Auslastung des Hosts ansehen (Reiter Hosts bzw. Instanzen); bei Überlast Last wegnehmen oder verlegen.": "Look at the load of the host (Hosts or Instances tab); if overloaded, remove or move load.",
	"Steht nur diese Leitung: Quelle bzw. Absender prüfen, dann Eingang und Normalizer neu starten.":         "If only this line stands still: check source or sender, then restart input and normalizer.",
	"Schwarz und Stille": "Black and silence",
	"Die Strecke ist in Ordnung; sehr wahrscheinlich liefert der Absender kein Programm (Quelle nicht aufgeschaltet, Pause, Band zu Ende).": "The path is fine; most likely the sender delivers no programme (source not selected, break, tape ended).",
	"Absender anrufen: was liegt dort auf dem Ausgang?":                                    "Call the sender: what is on their output?",
	"Bis zur Klärung nicht auf Sendung nehmen bzw. auf Reserve oder Einblendung wechseln.": "Do not take it to air until clarified, or switch to backup or a holding slate.",
	"Schwarzbild": "Black picture",
	"Die Strecke ist in Ordnung, Ton liegt an; vermutlich ist am Absender das Bild nicht aufgeschaltet.": "The path is fine and there is sound; probably the picture is not selected at the sender.",
	"Absender fragen, ob Kamera bzw. Kreuzschiene richtig geschaltet ist.":                               "Ask the sender whether camera or router is switched correctly.",
	"Gewollte Schwarzphase (Vorlauf, Pause)? Dann quittieren.":                                           "Intended black (pre-roll, break)? Then acknowledge.",
	"Standbild": "Frozen picture",
	"Das Bild ändert sich nicht, die Übertragung läuft: Standbild beim Absender oder dessen Encoder steht.": "The picture does not change while transport runs: a still at the sender or their encoder is stuck.",
	"Absender bitten, Encoder/Quelle zu prüfen.":                                                            "Ask the sender to check encoder/source.",
	"Gewolltes Standbild (Tafel)? Dann quittieren bzw. Profil der Leitung anpassen.":                        "Intended still (slate)? Then acknowledge or adjust the profile of the line.",
	"Stille": "Silence",
	"Bild ist da, Ton fehlt: häufig liegt der Ton beim Absender auf anderen Spuren oder ist stumm.": "Picture is there, sound is missing: often the sound is on other tracks at the sender or muted.",
	"Tonspur-Zuordnung der Leitung prüfen (welche Eingangskanäle gehen auf die Ausgänge?).":         "Check the audio track mapping of the line (which input channels go to the outputs?).",
	"Absender nach Spurbelegung fragen.": "Ask the sender for the track assignment.",
	"Zusatzdaten fehlen":                 "Ancillary data missing",
	"Bild und Ton sind da, die Datenspur (z. B. Untertitel, Zeitcode) fehlt.": "Picture and sound are there, the data track (e.g. subtitles, timecode) is missing.",
	"Absender prüfen, ob die Daten eingebettet werden.":                       "Check with the sender whether the data is embedded.",
	"Prüfen, ob alle Stufen der Leitung die Datenspur weitergeben.":           "Check that all stages of the line pass the data track on.",
	"Das Signal kommt an, verletzt aber die Qualitätsgrenzen der Leitung.":    "The signal arrives but violates the quality limits of the line.",
	"Absender auf Pegel, Phasenlage bzw. Farbaussteuerung hinweisen.":         "Point out level, phase or colour gamut to the sender.",
	"Grenzwerte im Überwachungsprofil prüfen.":                                "Check the limits in the monitoring profile.",
	"Für diese Meldung gibt es keine hinterlegte Deutung.":                    "There is no stored interpretation for this message.",
	"Leitung auf dem Messplatz bzw. der Abhörstation prüfen.":                 "Check the line on the measurement or listening station.",
	"Alarmtext und Verlauf der Leitung ansehen.":                              "Look at the alarm text and history of the line.",
	"Übersteuerung":                "Clipping",
	"Lautheit außerhalb des Ziels": "Loudness off target",
	"Phasenfehler":                 "Phase error",
	"Farbbereich verletzt":         "Colour gamut violation",
	"Mono-Ausfall":                 "One channel silent",
	"Format weicht ab":             "Format mismatch",
}

var diagnosisPrefixEN = []struct{ de, en string }{
	{"letzte Meldung: ", "last message: "},
	{"Zustand des Eingangs: ", "input state: "},
	{"Eingangsformat: ", "input format: "},
	{"Paketverlust ", "packet loss "},
	{"Laufzeit (RTT) ", "round trip time "},
}

var diagnosisPartEN = strings.NewReplacer("Aufbereitung meldet Fehler", "Processing reports an error", "Format gesperrt", "Format blocked",
	"Kein Signal", "No signal", "Bild und Ton", "video and audio", "Bild", "video", "Ton", "audio")

func textEN(s string) string {
	if t, ok := diagnosisEN[s]; ok {
		return t
	}
	for _, p := range diagnosisPrefixEN {
		if rest, ok := strings.CutPrefix(s, p.de); ok {
			return p.en + rest
		}
	}
	return s
}

// headlineEN: „<Leitung>: <Befund>“ — der Leitungsname bleibt.
func headlineEN(h string) string {
	i := strings.LastIndex(h, ": ")
	if i < 0 {
		return h
	}
	name, t := h[:i], h[i+2:]
	if en, ok := diagnosisEN[t]; ok {
		return name + ": " + en
	}
	return name + ": " + diagnosisPartEN.Replace(t)
}

// English liefert eine übersetzte Kopie (das Original bleibt, es wird von allen Anfragen geteilt).
func (d *Diagnosis) English() *Diagnosis {
	if d == nil {
		return nil
	}
	out := *d
	each := func(in []string) []string {
		if in == nil {
			return nil
		}
		res := make([]string, len(in))
		for i, s := range in {
			res[i] = textEN(s)
		}
		return res
	}
	out.Headline, out.Cause = headlineEN(d.Headline), textEN(d.Cause)
	out.Evidence, out.Steps, out.Also = each(d.Evidence), each(d.Steps), each(d.Also)
	return &out
}
