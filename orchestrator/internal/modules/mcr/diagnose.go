package mcr

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Ursachenanalyse je Leitung (Kap. 113.8, Nutzerauftrag 2026-12-01): was ist passiert, warum (mit Beleg) und was ist zu tun.
// Rein: aus den Parametern von Eingang und Normalizer und den offenen Alarmen. Die Analyse folgt dem Signalweg — ein Fehler
// weiter vorn erklärt die Folgefehler; die werden als „deshalb auch“ geführt, nicht als eigene Ursache.

const (
	// ConfidenceConfirmed: ein Messwert zeigt die Ursache. ConfidenceProbable: naheliegende Deutung. ConfidenceUnknown: nur Prüfschritte.
	ConfidenceConfirmed = "confirmed"
	ConfidenceProbable  = "probable"
	ConfidenceUnknown   = "unknown"

	// Verlustschwellen in Promille (OMP-Vorgaben, keine Normwerte).
	lossWarnPermille = 5.0
	lossBadPermille  = 20.0
)

// Diagnosis ist die Erklärung zum Zustand einer Leitung.
type Diagnosis struct {
	// Rule: stabile Kennung der Regel (auch Schlüssel für eigene Schritte im `runbook` der Überwachung).
	Rule       string   `json:"rule"`
	Severity   string   `json:"severity"` // error | warning
	Headline   string   `json:"headline"`
	Cause      string   `json:"cause"`
	Confidence string   `json:"confidence"`
	Evidence   []string `json:"evidence"`
	Steps      []string `json:"steps"`
	// Also: weitere offene Meldungen, die diese Ursache mit erklärt (bzw. die zusätzlich anstehen).
	Also  []string   `json:"also,omitempty"`
	Since *time.Time `json:"since,omitempty"`
}

// LineFacts ist das, was über eine Leitung bekannt ist. nil-Karten = nicht lesbar.
type LineFacts struct {
	// HasInput: die Leitung hat einen eigenen Eingangs-Node; InputRunning: seine Instanz läuft.
	HasInput     bool
	InputRunning bool
	Input        map[string]any
	NormRunning  bool
	Norm         map[string]any
	// Alarms: offene Alarme dieser Leitung. Checks: aktive Prüfungen des Scope (ohne Präfix, z. B. „black“).
	Alarms []Alarm
	Checks []string
}

// param: Textwert eines Node-Parameters ohne Rand.
func param(m map[string]any, k string) string { return strings.TrimSpace(str(m, k)) }

var checkText = map[string]string{"black": "Schwarzbild", "freeze": "Standbild", "silence": "Stille", "clipping": "Übersteuerung", "loudness": "Lautheit außerhalb des Ziels", "phase": "Phasenfehler", "gamut": "Farbbereich verletzt", "dataLoss": "Zusatzdaten fehlen", "signalLoss": "Signalverlust", "monoDropout": "Mono-Ausfall", "formatMismatch": "Format weicht ab", "senderDown": "Sender sendet nicht", "senderLoss": "Paketverlust beim Senden"}

func checkName(kind string) string {
	k := strings.TrimPrefix(kind, "signal-")
	if t, ok := checkText[k]; ok {
		return t
	}
	return k
}

// openChecks: alle anstehenden Prüfungen (Alarme und aktive Scope-Prüfungen), ohne Doppelte, sortiert.
func openChecks(f LineFacts) []string {
	set := map[string]bool{}
	for _, a := range f.Alarms {
		set[strings.TrimPrefix(a.Kind, "signal-")] = true
	}
	for _, c := range f.Checks {
		set[strings.TrimPrefix(c, "signal-")] = true
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Diagnose liefert die Erklärung oder nil, wenn nichts auffällt.
func Diagnose(line string, f LineFacts) *Diagnosis {
	checks := openChecks(f)
	d := diagnoseChain(f, checks)
	if d == nil {
		d = diagnoseContent(f, checks)
	}
	if d == nil {
		return nil
	}
	d.Headline = line + ": " + d.Headline
	for _, a := range f.Alarms {
		t := a.StartedAt
		if !t.IsZero() && (d.Since == nil || t.Before(*d.Since)) {
			d.Since = &t
		}
	}
	return d
}

func names(checks []string, skip ...string) []string {
	var out []string
	for _, c := range checks {
		if !slices.Contains(skip, c) {
			out = append(out, checkName(c))
		}
	}
	return out
}

// diagnoseChain: Fehler der Kette (Eingang → Leitung → Normalizer); sie erklären alles dahinter.
func diagnoseChain(f LineFacts, checks []string) *Diagnosis {
	if f.HasInput && !f.InputRunning {
		return &Diagnosis{Rule: "input-down", Severity: "error", Headline: "Eingang läuft nicht", Confidence: ConfidenceConfirmed,
			Cause: "Der Eingangs-Node der Leitung ist nicht gestartet oder abgestürzt.", Evidence: []string{"keine laufende Instanz für den Eingang"},
			Steps: []string{"Instanzliste prüfen: Startfehler und Protokoll des Eingangs-Nodes ansehen.", "Instanz neu starten; bei wiederholtem Absturz anderen Host wählen."}, Also: names(checks)}
	}
	state := param(f.Input, "contrib.state")
	if state == "" {
		state = param(f.Input, "state")
	}
	lastErr := param(f.Input, "contrib.lastError")
	if lastErr == "" {
		lastErr = param(f.Input, "lastError")
	}
	evidence := func(extra ...string) []string {
		out := extra
		if lastErr != "" {
			out = append(out, "letzte Meldung: "+lastErr)
		}
		return out
	}
	switch state {
	case "error", "connecting", "reconnecting", "waiting":
		d := &Diagnosis{Rule: "input-disconnected", Severity: "error", Headline: "Leitung nicht verbunden", Confidence: ConfidenceConfirmed,
			Cause: "Der Eingang bekommt keine Verbindung zur Gegenstelle.", Evidence: evidence("Zustand des Eingangs: " + state),
			Steps: []string{"Gegenstelle fragen, ob dort gesendet wird.", "Adresse, Port und Betriebsart (Caller/Listener) beider Seiten vergleichen.", "Passphrase und Stream-ID prüfen.", "Netzweg und Firewall prüfen; wenn vorhanden auf die Reserveleitung schalten."}, Also: names(checks)}
		if state == "waiting" {
			d.Headline, d.Rule = "Wartet auf Signal", "input-waiting"
			d.Cause = "Der Eingang ist bereit, die Gegenstelle sendet (noch) nicht."
		}
		return d
	}
	loss, hasLoss := num(f.Input["contrib.lossPermille"])
	rate, hasRate := num(f.Input["contrib.bitrateKbps"])
	if f.Input != nil && state == "playing" && hasRate && rate < 1 {
		return &Diagnosis{Rule: "input-no-data", Severity: "error", Headline: "Verbunden, aber keine Daten", Confidence: ConfidenceConfirmed,
			Cause: "Die Verbindung steht, es kommen jedoch keine Nutzdaten an.", Evidence: evidence("Bitrate 0 kbit/s"),
			Steps: []string{"Gegenstelle prüfen: läuft dort der Encoder, ist die richtige Quelle aufgeschaltet?", "Stream-ID bzw. Ton-/Bild-PIDs prüfen."}, Also: names(checks)}
	}
	if hasLoss && (loss >= lossBadPermille || (loss >= lossWarnPermille && len(checks) > 0)) {
		ev := []string{fmt.Sprintf("Paketverlust %.1f ‰", loss)}
		if rtt, ok := num(f.Input["contrib.rttMs"]); ok {
			ev = append(ev, fmt.Sprintf("Laufzeit (RTT) %.0f ms", rtt))
		}
		sev := "warning"
		if loss >= lossBadPermille {
			sev = "error"
		}
		return &Diagnosis{Rule: "input-loss", Severity: sev, Headline: "Paketverluste auf der Leitung", Confidence: ConfidenceConfirmed,
			Cause: "Auf dem Übertragungsweg gehen Pakete verloren; Bild- und Tonstörungen folgen daraus.", Evidence: evidence(ev...),
			Steps: []string{"Pufferzeit (Latenz) der Leitung erhöhen, Richtwert mindestens das Vierfache der Laufzeit.", "Sendebitrate an der Gegenstelle senken.", "Netzweg prüfen bzw. auf die Reserveleitung wechseln."}, Also: names(checks)}
	}
	if !f.NormRunning {
		return &Diagnosis{Rule: "normalizer-down", Severity: "error", Headline: "Aufbereitung läuft nicht", Confidence: ConfidenceConfirmed,
			Cause: "Der Normalizer der Leitung ist nicht gestartet oder abgestürzt.", Evidence: []string{"keine laufende Instanz für den Normalizer"},
			Steps: []string{"Event-Workflow prüfen und die Normalizer-Rolle neu starten.", "Ressourcen des Hosts prüfen (CPU, Speicher)."}, Also: names(checks)}
	}
	normErr := param(f.Norm, "normalize.lastError")
	nev := func(extra ...string) []string {
		if normErr != "" {
			extra = append(extra, "letzte Meldung: "+normErr)
		}
		if in := param(f.Norm, "normalize.inputFormat"); in != "" {
			extra = append(extra, "Eingangsformat: "+in)
		}
		return extra
	}
	video, audio := param(f.Norm, "normalize.videoState"), param(f.Norm, "normalize.audioState")
	part := func(state string) string {
		switch {
		case video == state && audio == state:
			return "Bild und Ton"
		case video == state:
			return "Bild"
		}
		return "Ton"
	}
	switch overallState := param(f.Norm, "normalize.state"); {
	case overallState == "error" || video == "error" || audio == "error":
		return &Diagnosis{Rule: "normalizer-error", Severity: "error", Headline: "Aufbereitung meldet Fehler (" + part("error") + ")", Confidence: ConfidenceConfirmed,
			Cause: "Der Normalizer kann das Signal nicht verarbeiten.", Evidence: nev(), Steps: []string{"Meldung des Normalizers prüfen.", "Normalizer neu starten; bei Formatproblem das Format an der Gegenstelle ändern."}, Also: names(checks)}
	case overallState == "blocked" || video == "blocked" || audio == "blocked":
		return &Diagnosis{Rule: "format-blocked", Severity: "error", Headline: "Format gesperrt (" + part("blocked") + ")", Confidence: ConfidenceConfirmed,
			Cause: "Das Eingangsformat weicht in einem Punkt ab, der nach der Einstellung nicht gewandelt wird (z. B. HDR/SDR).", Evidence: nev(param(f.Norm, "normalize.warnings")),
			Steps: []string{"Gegenstelle auf das Hausformat umstellen lassen.", "Oder an der Leitung das Hausformat bzw. die Regel für die Übertragungsfunktion bewusst ändern."}, Also: names(checks)}
	case video == "waiting" || audio == "waiting":
		conf, cause := ConfidenceProbable, "Am Normalizer kommt nichts an: Quelle liefert nicht oder ist nicht verbunden."
		return &Diagnosis{Rule: "no-signal", Severity: "error", Headline: "Kein Signal (" + part("waiting") + ")", Confidence: conf, Cause: cause, Evidence: nev("Normalizer wartet auf das Signal"),
			Steps: []string{"Prüfen, ob die Quelle läuft und im Flow-Editor mit dem Normalizer verbunden ist.", "Bei vorhandener Quelle: gewählte Bild- und Ton-Ausgänge der Leitung prüfen."}, Also: names(checks)}
	}
	return nil
}

// diagnoseContent: die Kette ist in Ordnung, die Prüfungen schlagen am Inhalt an.
func diagnoseContent(f LineFacts, checks []string) *Diagnosis {
	if len(checks) == 0 {
		return nil
	}
	ok := []string{"Übertragung und Aufbereitung ohne Fehler"}
	if loss, has := num(f.Input["contrib.lossPermille"]); has {
		ok = append(ok, fmt.Sprintf("Paketverlust %.1f ‰", loss))
	}
	has := func(c string) bool { return slices.Contains(checks, c) }
	d := &Diagnosis{Severity: "error", Confidence: ConfidenceProbable, Evidence: ok}
	switch {
	// Zuerst: ohne neue Daten sagen die inhaltlichen Prüfungen nichts über den Absender aus.
	case has("signalLoss"):
		d.Rule, d.Headline = "signal-loss", "Signalverlust"
		d.Cause = "Eingang und Aufbereitung melden keinen Fehler, am Messplatz kommen aber keine neuen Bilder oder Töne mehr an: Der Datenstrom stockt, etwa weil die Quelle steht oder der Rechner überlastet ist."
		d.Steps = []string{"Multiviewer bzw. Abhörstation prüfen: läuft die Leitung noch?", "Auslastung des Hosts ansehen (Reiter Hosts bzw. Instanzen); bei Überlast Last wegnehmen oder verlegen.", "Steht nur diese Leitung: Quelle bzw. Absender prüfen, dann Eingang und Normalizer neu starten."}
		d.Also = names(checks, "signalLoss")
	case has("black") && has("silence"):
		d.Rule, d.Headline = "content-black-silent", "Schwarz und Stille"
		d.Cause = "Die Strecke ist in Ordnung; sehr wahrscheinlich liefert der Absender kein Programm (Quelle nicht aufgeschaltet, Pause, Band zu Ende)."
		d.Steps = []string{"Absender anrufen: was liegt dort auf dem Ausgang?", "Bis zur Klärung nicht auf Sendung nehmen bzw. auf Reserve oder Einblendung wechseln."}
		d.Also = names(checks, "black", "silence")
	case has("black"):
		d.Rule, d.Headline = "content-black", "Schwarzbild"
		d.Cause = "Die Strecke ist in Ordnung, Ton liegt an; vermutlich ist am Absender das Bild nicht aufgeschaltet."
		d.Steps = []string{"Absender fragen, ob Kamera bzw. Kreuzschiene richtig geschaltet ist.", "Gewollte Schwarzphase (Vorlauf, Pause)? Dann quittieren."}
		d.Also = names(checks, "black")
	case has("freeze"):
		d.Rule, d.Headline = "content-freeze", "Standbild"
		d.Cause = "Das Bild ändert sich nicht, die Übertragung läuft: Standbild beim Absender oder dessen Encoder steht."
		d.Steps = []string{"Absender bitten, Encoder/Quelle zu prüfen.", "Gewolltes Standbild (Tafel)? Dann quittieren bzw. Profil der Leitung anpassen."}
		d.Also = names(checks, "freeze")
	case has("silence"):
		d.Rule, d.Headline = "content-silence", "Stille"
		d.Cause = "Bild ist da, Ton fehlt: häufig liegt der Ton beim Absender auf anderen Spuren oder ist stumm."
		d.Steps = []string{"Tonspur-Zuordnung der Leitung prüfen (welche Eingangskanäle gehen auf die Ausgänge?).", "Absender nach Spurbelegung fragen."}
		d.Also = names(checks, "silence")
	case has("dataLoss"):
		d.Rule, d.Headline, d.Severity = "data-loss", "Zusatzdaten fehlen", "warning"
		d.Cause = "Bild und Ton sind da, die Datenspur (z. B. Untertitel, Zeitcode) fehlt."
		d.Steps = []string{"Absender prüfen, ob die Daten eingebettet werden.", "Prüfen, ob alle Stufen der Leitung die Datenspur weitergeben."}
		d.Also = names(checks, "dataLoss")
	case has("clipping") || has("phase") || has("loudness") || has("gamut"):
		first := ""
		for _, c := range []string{"clipping", "phase", "loudness", "gamut"} {
			if has(c) {
				first = c
				break
			}
		}
		d.Rule, d.Headline, d.Severity = "content-quality", checkName(first), "warning"
		d.Cause = "Das Signal kommt an, verletzt aber die Qualitätsgrenzen der Leitung."
		d.Steps = []string{"Absender auf Pegel, Phasenlage bzw. Farbaussteuerung hinweisen.", "Grenzwerte im Überwachungsprofil prüfen."}
		d.Also = names(checks, first)
	default:
		d.Rule, d.Headline, d.Confidence = "unknown", checkName(checks[0]), ConfidenceUnknown
		d.Cause = "Für diese Meldung gibt es keine hinterlegte Deutung."
		d.Steps = []string{"Leitung auf dem Messplatz bzw. der Abhörstation prüfen.", "Alarmtext und Verlauf der Leitung ansehen."}
		d.Also = names(checks[1:])
	}
	return d
}

// ApplyRunbook stellt die Schritte des Hauses (Überwachung `runbook.<Regel>`) vor die eingebauten.
func ApplyRunbook(d *Diagnosis, books ...map[string][]string) {
	if d == nil {
		return
	}
	var own []string
	for _, b := range books {
		if s := b[d.Rule]; len(s) > 0 {
			own = s // spätere (engere) Angabe ersetzt frühere
		}
	}
	d.Steps = append(slices.Clone(own), d.Steps...)
}
