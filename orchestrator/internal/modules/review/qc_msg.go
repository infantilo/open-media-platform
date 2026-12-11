package review

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Befund-Meldungen sprachneutral (Kapitel 43, i18n): Jeder Befund trägt neben dem fertigen deutschen Text (`message`,
// für Export und ältere Berichte) seine Bausteine als Schlüssel + Werte (`msg`). Die Oberfläche setzt daraus den Text
// in der Bediensprache zusammen (Schlüssel `rv.qcm.<key>` in ui/modules/review/messages.ts, Platzhalter {p0} …).
// Die deutschen Vorlagen hier und dort müssen gleich lauten — TestQCMessagesMatchUI prüft das.

// MsgPart ist ein übersetzbarer Baustein einer Befund-Meldung; die Bausteine werden ohne Trenner aneinandergehängt.
type MsgPart struct {
	Key  string   `json:"key"`
	Args []string `json:"args,omitempty"`
}

// qcMsgDE: deutsche Vorlagen der Befund-Bausteine.
var qcMsgDE = map[string]string{
	"raw":                         "{p0}",
	"probe.unreadable":            "Datei nicht lesbar oder ohne Streams: ",
	"probe.unreadable.default":    "ffprobe konnte die Datei nicht lesen",
	"analysis.skipped":            "Inhaltsprüfungen übersprungen, weil die Datei nicht lesbar ist",
	"container.readable":          "Datei lesbar, Streams: {p0}",
	"container.format":            "Container {p0}",
	"container.mxf":               "MXF gelesen (nur ffprobe-Parser; keine Strukturvalidierung nach SMPTE ST 377 — dafür fehlt hier ein Spezialwerkzeug)",
	"delivery.container.ok":       "Container entspricht dem Profil",
	"delivery.container.bad":      "Container \"{p0}\", erwartet \"{p1}\"",
	"timecode.none":               "Kein Start-Timecode in der Datei; 00:00:00:00 angenommen",
	"timecode.bad":                "Start-Timecode nicht auswertbar: {p0}",
	"timecode.ok":                 "Start-Timecode {p0}",
	"video.vfr":                   "Variable Bildrate: Frame-Positionen beziehen sich auf den CFR-Review-Proxy und sind nur näherungsweise",
	"frames.ok":                   "{p0} Bilder ({p1})",
	"frames.bad":                  "Bildanzahl {p0} weicht von Dauer×Bildrate ({p1}) ab",
	"video.format":                "{p0} {p1}×{p2} {p3} ",
	"scan.progressive":            "progressiv",
	"scan.tt":                     "interlaced (TFF)",
	"scan.bb":                     "interlaced (BFF)",
	"scan.mixed":                  "interlaced (gemischt)",
	"scan.unknown":                "Halbbild-Reihenfolge unbekannt",
	"video.none":                  "Kein Videostream vorhanden",
	"video.multiple":              "{p0} Videostreams; analysiert wird nur der erste",
	"audio.toomany":               "Nur die ersten {p0} Tonspuren analysiert ({p1} vorhanden)",
	"delivery.resolution":         "Auflösung {p0}×{p1}, erwartet {p2}×{p3}",
	"delivery.framerate":          "Bildrate {p0}, erwartet {p1}",
	"delivery.codec":              "Video-Codec {p0}, erlaubt: {p1}",
	"delivery.video_profile":      "Videoprofil \"{p0}\", erwartet: {p1}",
	"delivery.chroma":             "Chroma {p0}, erwartet {p1}",
	"delivery.video_bitdepth":     "Bildtiefe {p0} Bit, mindestens {p1} erwartet",
	"delivery.scan":               "Halbbild-Reihenfolge \"{p0}\", erwartet \"{p1}\"",
	"audio.none":                  "Kein Audiostream vorhanden",
	"audio.format":                "Spur {p0}: {p1} {p2} Hz, {p3} Kanal/Kanäle, {p4} Bit",
	"audio.layout":                "Spur {p0}: Kanalbelegung nicht im Container angegeben (bei MXF: Zuordnung nur über MCA-Labels bestimmbar)",
	"delivery.samplerate":         "Spur {p0}: {p1} Hz, erwartet {p2}",
	"delivery.bitdepth":           "Spur {p0}: {p1} Bit, mindestens {p2} erwartet",
	"delivery.audio_tracks":       "{p0} Tonspur(en), mindestens {p1} erwartet",
	"delivery.audio_tracks_exact": "{p0} Tonspur(en), genau {p1} erwartet",
	"sync.start_offset":           "Spur {p0}: Startversatz zum Video {p1} ms",
	"sync.duration":               "Spur {p0}: Dauerdifferenz zum Video {p1} ms",
	"decode.clean":                "Vollständig dekodiert, keine Fehler gemeldet",
	"decode.errors":               "{p0} Dekodierfehler/-meldungen",
	"decode.none":                 "Keine Dekodierfehler",
	"trunc.none":                  "Keine Hinweise auf abgeschnittene Datei",
	"trunc.found":                 "Hinweise auf abgeschnittene/unvollständige Datei",
	"trunc.short":                 "Datei endet früher als angegeben: {p0} s von {p1} s lesbar",
	"disc.none":                   "Keine Zeitstempelsprünge gemeldet",
	"disc.found":                  "{p0} Meldung(en) zu Zeitstempelsprüngen",
	"filter.missing":              "ffmpeg-Filter \"{p0}\" ist in dieser ffmpeg-Version nicht verfügbar",
	"video.exitcode":              "Videoanalyse endete mit Exit-Code {p0}",
	"label.black":                 "Schwarzbild",
	"label.freeze":                "Standbild",
	"label.silence":               "Spur {p0}: Stille",
	"label.gamut":                 "Gamut-Fehler (EBU R 103)",
	"interval.found":              " {p0} s ({p1} – {p2})",
	"interval.open":               " – bis Dateiende",
	"none.black":                  "Kein Schwarzbild ≥ {p0} s",
	"none.freeze":                 "Kein Standbild ≥ {p0} s",
	"none.silence":                "Spur {p1}: keine Stille ≥ {p0} s",
	"none.gamut":                  "Kein Gamut-Fehler (EBU R 103) ≥ {p0} s",
	"scan.none":                   "Halbbild-Erkennung lieferte kein Ergebnis",
	"scan.detected":               "Erkannt: {p0} (deklariert: {p1})",
	"scan.mixedcadence":           "Gemischte Halbbild-/Vollbild-Kadenz erkannt (Kadenzwechsel möglich)",
	"scan.mismatch":               "Deklariert \"{p0}\", erkannt \"{p1}\" (bei Vollbildern in Halbbild-Container z. B. PsF möglich)",
	"audio.nofilters":             "Keine Audio-Analysefilter in diesem ffmpeg",
	"audio.exitcode":              "Spur {p0}: Analyse endete mit Exit-Code {p1}",
	"audio.silent":                "Spur {p0} vollständig stumm (ungenutzte Spur?)",
	"audio.peak":                  "Spur {p0}: Spitzenpegel {p1} dBFS",
	"audio.peak.clip":             "Spur {p0}: Spitzenpegel {p1} dBFS — Clipping-Verdacht",
	"audio.peak.none":             "Spur {p0}: astats lieferte keinen Pegel",
	"loud.silent":                 "Spur {p0} stumm — keine Lautheitsmessung",
	"loud.unmeasurable":           "Spur {p0}: Lautheit nicht messbar (zu kurz oder zu leise)",
	"loud.integrated":             "Spur {p0}: {p1} LUFS (Ziel {p2}, Abweichung {p3} LU)",
	"loud.st.none":                "Spur {p0}: kein Short-term-Wert (Datei kürzer als 3 s)",
	"loud.st.over":                "Spur {p0}: höchste Short-term-Lautheit {p1} LUFS über Grenze {p2}",
	"loud.st.ok":                  "Spur {p0}: höchste Short-term-Lautheit {p1} LUFS (Grenze {p2})",
	"loud.lra":                    "Spur {p0}: Lautheitsumfang {p1} LU über {p2}",
	"tp.ok":                       "Spur {p0}: True Peak {p1} dBTP",
	"tp.over":                     "Spur {p0}: True Peak {p1} dBTP über Grenze {p2}",
	"captions.present":            "{p0} Untertitel-/Datenstrom(e) vorhanden (Inhalt nicht geprüft)",
	"captions.missing":            "Untertitel/Zusatzdaten laut Profil erwartet, aber nicht vorhanden",
	"captions.notrequired":        "Nicht gefordert. ffprobe sieht keinen Untertitel-/Datenstrom (in Videodaten eingebettete CEA-608/708 sind hier nicht prüfbar)",
	"color.label":                 "Kennzeichnung {p0} (color_transfer={p1}, primaries={p2})",
	"color.unlabelled":            "Übertragungsfunktion nicht gekennzeichnet (SDR angenommen)",
	"color.hdrdepth":              " — HDR braucht mindestens 10 Bit, die Datei hat {p0} Bit",
	"color.hdrprimaries":          " — HDR erwartet BT.2020-Primärfarben, gekennzeichnet ist {p0}",
	"color.expected":              " — erwartet: {p0}",
	"gamut.exitcode":              "Gamut-Analyse endete mit Exit-Code {p0}",
	"gamut.noframes":              "Gamut-Analyse lieferte keine Bilder",
	// Fehler eines QC-Auftrags (Kasten „QC konnte nicht ausgeführt werden“)
	"job.exec":            "QC nicht ausführbar ({p0}): ",
	"job.tools.missing":   "ffmpeg/ffprobe nicht gefunden (PATH)",
	"job.tools.broken":    "{p0} nicht ausführbar",
	"job.tools.filters":   "Filterliste nicht lesbar",
	"job.timeout":         "Zeitlimit überschritten",
	"job.profile.gone":    "QC-Profil {p0} existiert nicht mehr",
	"job.report.save":     "Bericht nicht speicherbar: ",
	"job.item.gone":       "Eintrag nicht gefunden",
	"job.stale":           "Abgebrochen: Prozess ohne Lebenszeichen (mehrfach)",
	"job.cancelledBy":     "Abgebrochen von {p0}",
	"job.importCancelled": "Import abgebrochen",
	"src.notlocal":        "Ablage \"{p0}\" ist nicht lokal lesbar — die Datei muss zuerst bereitgestellt (materialisiert) werden",
	"src.notabs":          "kein absoluter Dateipfad: \"{p0}\"",
	"src.unreadable":      "Datei nicht lesbar: ",
	"src.notregular":      "keine reguläre Datei: {p0}",
	// Vergleich Original ↔ Aufnahme (compare.go)
	"cmp.same":           "gleich",
	"cmp.duration.ok":    "Abweichung {p0} ms (erlaubt ±{p1} ms)",
	"cmp.duration.bad":   "Abweichung {p0} ms, erlaubt sind ±{p1} ms (Aufnahme-Vorlauf {p2} s abgezogen)",
	"cmp.novideo":        "kein Videostream",
	"cmp.framerate.bad":  "{p0} ≠ {p1} Bilder/s",
	"cmp.resolution.bad": "Auflösung weicht ab (Aufnahmeprofil?)",
	"cmp.codec.bad":      "Codec weicht ab (Information)",
	"cmp.audiofacts":     "{p0} Spuren, {p1} Kanäle, {p2} Hz",
	"cmp.noaudio":        "kein Audio",
	"cmp.audio.missing":  "Aufnahme ohne Ton",
	"cmp.audio.bad":      "Kanalzahl oder Abtastrate weicht ab",
	"cmp.offset.error":   "automatische Bestimmung nicht möglich: ",
	"cmp.offset.unclear": "nicht eindeutig bestimmbar (z. B. fast einfarbiges Bild) — es gilt {p0} s",
	"cmp.offset.late":    "aus den Bildern bestimmt: Aufnahme beginnt {p0} s nach dem Original (Anfang fehlt)",
	"cmp.offset.early":   "aus den Bildern bestimmt: Aufnahme beginnt {p0} s vor dem Original",
	"cmp.notmeasured":    "nicht gemessen",
	"cmp.ssim.error":     "Messung fehlgeschlagen: ",
	"cmp.ssim.ok":        "SSIM {p0} ≥ {p1} (Stichprobe {p2} s ab {p3} s)",
	"cmp.ssim.bad":       "SSIM {p0} < {p1} — Aufnahme weicht sichtbar vom Original ab (oder Versatz {p2} s stimmt nicht)",
}

// P baut einen Baustein; Zahlen werden mit fmt.Sprint geschrieben (Gleitkommazahlen vorher selbst formatieren).
func P(key string, args ...any) MsgPart {
	p := MsgPart{Key: key}
	for _, a := range args {
		switch v := a.(type) {
		case string:
			p.Args = append(p.Args, v)
		case int:
			p.Args = append(p.Args, strconv.Itoa(v))
		default:
			p.Args = append(p.Args, fmt.Sprint(v))
		}
	}
	return p
}

// M: Meldung aus einem einzelnen Baustein.
func M(key string, args ...any) []MsgPart { return []MsgPart{P(key, args...)} }

// renderDE setzt die deutsche Meldung zusammen (gespeichertes `message`).
func renderDE(parts []MsgPart) string {
	var b strings.Builder
	for _, p := range parts {
		t, ok := qcMsgDE[p.Key]
		if !ok {
			t = p.Key
		}
		for i, a := range p.Args {
			t = strings.ReplaceAll(t, "{p"+strconv.Itoa(i)+"}", a)
		}
		b.WriteString(t)
	}
	return b.String()
}

// Zahlformate der Meldungen (wie zuvor im deutschen Text: Punkt als Dezimaltrenner).
func f0(x float64) string  { return fmt.Sprintf("%.0f", x) }
func f1(x float64) string  { return fmt.Sprintf("%.1f", x) }
func f1s(x float64) string { return fmt.Sprintf("%+.1f", x) }
func f2(x float64) string  { return fmt.Sprintf("%.2f", x) }
func fg(x float64) string  { return fmt.Sprintf("%g", x) }

// msgError: Fehler mit übersetzbaren Bausteinen; Error() liefert den deutschen Text (Log, Alarm, ältere Clients).
type msgError struct {
	parts   []MsgPart
	wrapped error
}

func (e *msgError) Error() string { return renderDE(e.parts) }
func (e *msgError) Unwrap() error { return e.wrapped }

// msgErr baut einen Fehler aus Bausteinen; wrapped (optional) bleibt per errors.Is/As erreichbar.
func msgErr(wrapped error, parts ...MsgPart) error { return &msgError{parts: parts, wrapped: wrapped} }

// errParts liefert die Bausteine eines Fehlers (ExecError, msgError), sonst seinen Text unverändert.
func errParts(err error) []MsgPart {
	var ee *ExecError
	if errors.As(err, &ee) {
		detail := ee.Parts
		if len(detail) == 0 {
			detail = M("raw", ee.Msg)
		}
		return append([]MsgPart{P("job.exec", ee.Phase)}, detail...)
	}
	var me *msgError
	if errors.As(err, &me) {
		return me.parts
	}
	return M("raw", err.Error())
}
