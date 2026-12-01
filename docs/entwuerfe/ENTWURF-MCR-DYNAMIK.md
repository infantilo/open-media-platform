# Entwurf: MCR – frei gepatchte Leitungen und dynamische Rückwege (Kap. 113)

Stand 2026-12-01. Konzept; Umsetzungsstand und Abweichungen je Schritt in `UMSETZUNG.md`, Kapitel 113 (u. a. Kommentarkanal wird erklärt, nicht automatisch ermittelt). Nutzerauftrag: Beim Hinzufügen einer Leitung Bild aus Quelle 1 und Ton aus
Quelle 2 und/oder 1 wählen, auskreuzen, Ton-zu-Bild-Versatz je Spur; die Rückweg-Quelle steht beim Anlegen oft noch nicht
fest und wechselt (zuerst gibt Workflow 1, später Workflow 2 die Leitung auf Sendung). **Leitgedanke: alles dynamisch.**

## 1. Ist-Stand (am Code geprüft)

| Thema | Heute | Fehlt |
|---|---|---|
| Quelle je Leitung | genau eine: neuer Eingang **oder** ein vorhandener Node mit je einem Bild- und Ton-Sender | mehrere Quellen je Leitung |
| Kanalzuordnung | `audioTracks` (innerhalb der einen Quelle); `omp-audio-matrix` mit mehreren Eingängen, weitere Eingänge von Hand verbinden, Einstellung als JSON-Feld | Kreuzschiene in der Oberfläche über Quellen hinweg |
| Versatz | je Leitung ein Wert (Normalizer bzw. `omp-avdelay`: eine Tonverzögerung für den ganzen Flow); die Matrix kann nicht verzögern | Versatz je Spur und je Quelle |
| Rückweg | fest an der Leitung: andere Leitung desselben Events oder Mischer-Rolle + Aux + Kommentarkanal; nur Ton | Quelle offen lassen, nach Sendestatus umschalten, Workflow-übergreifend |
| Bausteine dafür | Tally je Quelle **und Geber** (`mcr/tally.go`, `omp.tally.<quelle>` mit `src`), Workflow-Ausgänge/`Feed`, N-1-Bus (`aux.<id>.setN1`), Intercom-Rückweg mit Schlüssel je Leitung | Verknüpfung der drei |

## 2. Leitung als Patch: Quellen → Spuren

Eine Leitung beschreibt ihr **Ergebnis** (ein Bild, benannte Tonspuren). Woher es kommt, ist austauschbar.

```text
Quellen                         Patch (live änderbar)                 Ergebnis (Flow-IDs stabil)
 A  SRT 1      Bild + Ton 1–8 ──┐  Bild:  A  (Reserve: B)             ─► <Leitung> Bild
 B  2110       Bild + Ton 1–16 ─┼─ PGM L: A1            +0 ms         ─► <Leitung> PGM
 C  Kommentar  Ton 1–2 ─────────┘  PGM R: A2            +0 ms
                                   IT:    B3+B4 (Summe) −40 ms        ─► <Leitung> IT
                                   Komm:  C2→L, C1→R   +120 ms        ─► <Leitung> Kommentar
```

- **Quellen** (`sources[]`): beliebig viele, jede wie heute die eine (neu oder vorhandener Node), mit Namen. Jede läuft durch
  einen eigenen Normalizer ins Hausformat; sie dürfen beim Anlegen **leer** sein („Platzhalter“, später zugewiesen).
- **Bild**: eine aktive Quelle plus Reihenfolge von Reserven. Umschalten = IS-05-Neuverbindung, die Ausgänge bleiben (M1).
- **Ton**: Kreuzpunktfeld über alle Quellen (kreuzen, summieren, Pegel, Phase). Vorlagen per Knopf: 1:1, L/R tauschen,
  Paare, „Ton folgt Bild“ je Spur wahlweise.
- **Fällt eine Quelle aus**, hat jede Spur eine eigene Reserve (Kreuzpunkt-Alternative) oder Stille mit Alarm.
- **Live** ändern ist ein Entwurf mit „Übernehmen“ (kurze Blende), damit auf Sendung nichts durch Einzelklicks springt.

### Versatz je Spur

Eingegeben bzw. gemessen wird je Spur `d` = „Ton gegenüber Bild verzögern um d ms“, auch negativ. Negativ heißt: das
Bild muss warten. Daraus rechnet OMP selbst:

```text
Bildverzögerung V (ganze Bilder) = aufrunden( max(0, −kleinstes d) / Bilddauer )
Tonverzögerung der Spur          = d + V·Bilddauer      (immer ≥ 0, samplegenau)
```

`d` = Grundversatz der Quelle (je Quelle messbar über das vorhandene Testsignal) + Feinkorrektur der Spur. Die Oberfläche
zeigt beides und das Ergebnis („Bild +2 Bilder, Komm +80 ms“). Nötig: Verzögerung je Matrix-Ausgang in
`omp_mediaio::matrix`/`omp-audio-matrix`; Bild wie bisher über `omp-avdelay`. Nicht-PCM-Spuren nur um ganze Samples.

## 3. Dynamischer Rückweg: „wer mich sendet, bekommt mich zurück“

Der Rückweg ist keine feste Verbindung, sondern ein **Anschluss mit Regel**. Er existiert ab Anlage der Leitung (Intercom,
Rückleitung, Zugangsdaten bleiben gleich) und wechselt nur seine Speisung.

### 3.1 Angebote statt Verdrahtung

Jeder Workflow, der Leitungen senden kann, **bietet** einen Rückweg an: ein Workflow-Ausgang mit Merkmal „Rückweg“ (Ton,
wahlweise Bild, Sprechverbindung der Regie). Kein Event muss ihn beim Anlegen kennen; ein später gestarteter Workflow
meldet sein Angebot selbst. Die Leitung nennt nur eine **Regel**:

```text
1. Handschaltung (angeheftet)                         höchste Stufe
2. „auf Sendung“: Angebot des Workflows, dessen Mischer die Leitung gerade im Programm hat
3. „in Vorbereitung“: Angebot des Workflows, der sie in der Vorschau hat (oder disponiert ist: Zeitplan/Channel)
4. feste Rangliste (z. B. Event-Programm)
5. Ersatz: Ruheton/Ansage + Sprechverbindung zur Leitstelle
```

Stufe 2 nutzt das vorhandene Tally: `quelle` ist der Normalizer der Leitung, `geber` der Mischer; der Geber gehört zu genau
einem Workflow. Damit wandert der Rückweg **von selbst** von Workflow 1 zu Workflow 2.

### 3.2 Übergabe ohne Überraschung

| Situation | Verhalten |
|---|---|
| WF2 nimmt die Leitung in die Vorschau | Rückweg von WF2 wird **vorbereitet** (N-1 angelegt, verbunden, stumm) |
| WF2 geht auf Sendung, WF1 nicht mehr | Überblenden nach WF2 (Vorgabe 200 ms) |
| beide gleichzeitig auf Sendung | Regel je Leitung: `halten` (Vorgabe: wer zuerst da war), `neuester`, `Rangfolge`; Anzeige „2 Sender“ |
| kurz von keinem gesendet (Schnitt) | letzter Rückweg bleibt für eine Haltezeit (Vorgabe 10 s), dann Vorschau-/Ersatzstufe |
| Anbieter-Workflow stoppt oder Verbindung weg | sofort nächste Stufe, Alarm |
| Stand unbekannt (Neustart) | **nichts umschalten**, bis alle Geber gemeldet haben |

Die Person am Kommentarplatz kann je nach Rolle selbst wählen; die Leitstelle sieht je Leitung „Rückweg: WF2 · seit 14:03 ·
weil auf Sendung“ mit Protokoll.

### 3.3 Mix-minus automatisch

Wer sich selbst hört, ist der schlimmste Fehler. Ein Angebot gilt nur, wenn Mix-minus **belegbar** ist:

1. OMP kennt die Herkunft: welche Mischerkanäle bekommen Ton dieser Leitung (über die IS-05-Verbindungen bis zum
   Matrix-Ausgang). Genau diese Kanäle werden aus dem N-1-Bus genommen — der Kommentarkanal muss **nicht** mehr von Hand
   eingetragen werden, und ein Umstecken wird nachgeführt.
2. Alternativ erklärt das Angebot „enthält diese Leitung nicht“ (z. B. internationaler Ton).
3. Sonst: nicht verwenden, nächste Stufe, Warnung mit Grund. Kein stiller Ersatz.

Dieselbe Regel gilt für **Rückbild** (SRT zurück zum Außenstandort) und für die **Sprechverbindung**: die Intercom-Gruppe des
gerade sendenden Workflows bekommt Vorrang auf dem Ohr der Gegenstelle.

## 4. Datenmodell (Quelle der Wahrheit: Datenbank, Stop/Start verliert nichts)

```json
{
  "sources": [{"id": "a", "name": "SRT 1", "transport": {…}}, {"id": "c", "name": "Kommentar", "transport": null}],
  "patch": {
    "video": {"source": "a", "backup": ["b"]},
    "tracks": [{"name": "Komm", "delayMs": 120,
                "channels": [{"from": [{"source": "c", "ch": 2}]}, {"from": [{"source": "c", "ch": 1}]}]}]
  },
  "return": {"policy": "hold", "holdSec": 10, "fadeMs": 200,
             "order": ["pinned", "onAir", "preview", {"workflowTag": "event-pgm"}, "fallback"]}
}
```

Bestehende Leitungen (`transport`, `intercom.return`) bleiben gültig und werden als eine Quelle bzw. feste Rangliste gelesen.

## 5. Schritte

| Schritt | Inhalt | Verifikation |
|---|---|---|
| 113.1 | Verzögerung je Matrix-Ausgang (samplegenau, Rampe) | Ton-Test: Versatz exakt, keine Knackser |
| 113.2 | Mehrere Quellen je Leitung, Materialisierung, Platzhalter | Event mit zwei Testquellen; Quelle im Betrieb zuweisen |
| 113.3 | Versatzrechnung (§2) rein + Anschluss an Delay-Node, Messung je Quelle | `av-marker` je Spur |
| 113.4 | Patch-Oberfläche (Kreuzschiene, Vorlagen, Entwurf/Übernehmen) | Klicktest mit echter Maus |
| 113.5 | Rückweg-Regel als reine Funktion (Angebote, Tally, Zeit → Wahl) | Tests aller Zeilen aus §3.2 |
| 113.6 | Angebote an Workflows, Herkunfts-Ermittlung, N-1 automatisch | zwei Mischer-Workflows, Übergabe live, Eigenton nie im Rückweg |
| 113.7 | Rückbild, Sprech-Vorrang, Bedienung/Protokoll | Live |
| 113.8 | Alarm mit Ursache und Handlungsanweisung im Multiviewer und in der Oberfläche (§7) | Tests der Analyse; Klicktest |

## 6. Grenzen und offene Fragen

- Tally melden heute Bildquellen-Geber. Eine Leitung, die **nur im Ton** auf Sendung ist (Radio, Schalte), braucht ein
  Tally des Audiomischers (Regler offen) — prüfen, welche Mischer das melden.
- Herkunfts-Ermittlung über Zwischenstufen (Teiler, Verzögerung, Brücken) braucht, dass jede Stufe ihre Eingänge nennt.
- Fragen: Wer darf den Rückweg selbst wählen? Vorgabe bei zwei gleichzeitigen Sendern? Soll ein fremder Workflow sein
  Angebot freigeben müssen (Zugriffsregeln)? Braucht die Gegenstelle eine hörbare Ankündigung beim Wechsel?

## 7. Alarm erklärt sich selbst (Nutzerauftrag 2026-12-01)

Erscheint im Multiviewer ein Event-Alarm, steht dort sofort: **Was** ist passiert (Leitung, seit wann), **warum**
(wahrscheinlichste Ursache mit dem Beleg dafür) und **was tun** (wenige konkrete Schritte).

- Die Analyse ist eine reine Funktion über die gerade offenen Alarme des Events und den Zustand der Kette. Sie
  folgt dem Signalweg: Eingang → Normalizer → Stufen → Überwachung. Ein Fehler weiter vorn **erklärt** die Folgefehler
  (Eingang weg erklärt Schwarz, Stille, Formatalarm) — angezeigt wird die Ursache, die Folgen darunter als „deshalb auch“.
- Ehrlichkeit: „belegt“ nur, wenn ein Messwert die Ursache zeigt (z. B. Paketverlust der Leitung); sonst „wahrscheinlich“
  bzw. „unklar“ mit den Prüfschritten. Texte und Schritte sind Daten und je Haus änderbar.
