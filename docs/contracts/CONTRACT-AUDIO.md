# Vertrag: Ton-Teiler, Ton-Matrix, Sendeverzögerung (Node-Plätze)

Node-Plätze wie in `CONTRACT-NORMALIZER.md`: Ein Katalogeintrag meldet sie mit `provides`; der Betreiber wählt den Node-Typ je Event oder
Leitung (Einstellung `slots`, Abschnitt „Funktionen dieses Events/dieser Leitung“) oder global (`mcr.slots`).

## 1. Ton-Teiler `splitter` — Profil `audio-split@1` (Standard `omp-audio-split`)

* Ein Audio-Empfänger; je Ausgang ein Audio-Sender, **bezeichnet mit dem Ausgangsnamen** (das Label ist der Schlüssel).
* Die Ausgänge kommen beim Start über `OMP_SPLIT_OUTPUTS` (JSON-Liste `[{"name":"Programm","channels":[1,2]}, …]`). Alle Kanäle sind
  **Hauskanäle** der Leitung (nach dem Normalizer); ein Kanal darf in mehreren Ausgängen stehen, höchstens 32 Ausgänge.
* Verhalten: bitgleiches Kopieren, Zeitbezug der Samples und Nicht-PCM-Datenkanäle bleiben unverändert.
* Einstellung an der Leitung (`normalize.audioSplit`): `{"mode":"tracks"}`, `{"mode":"pairs"}` oder `{"outputs":[…]}`.

## 2. Ton-Matrix `matrix` — Profil `audio-matrix@1` (Standard `omp-audio-matrix`)

* Der **erste Eingang** bekommt den Ton der Leitung; weitere Eingänge werden im Flow-Editor verbunden. Jeder Ausgang ist ein eigener Sender
  mit dem Ausgangsnamen als Label; Kanal-Labels nach VSF TR-03 (L, R, C, LFE, Ls, Rs …).
* Konfiguration beim Start über `OMP_MATRIX_CONFIG` (JSON: `inputs`, `outputs`, `routes`; Kurzform `{"mode":"pairs"}` / `{"mode":"tracks"}`).
  Grenzen: 16 Eingänge, 32 Ausgänge, 64 Kanäle, 16 Quellen je Kanal; Quellen `audio/float32`, 48 kHz.
* Während des Betriebs änderbar ohne Unterbrechung: Kreuzpunkte, Pegel (−120…+24 dB), Labels, Namen. Ändert sich die Kanalzahl eines
  Ausgangs, entsteht ein neuer Flow (der Orchestrator verbindet angeschlossene Empfänger neu).
* Nicht zusammen mit dem Ton-Teiler an derselben Leitung.

## 3. Sendeverzögerung `audiodelay` — Profil `broadcast-delay@1` (Standard `omp-audio-delay`)

**Nicht** der A/V-Delay (`avdelay`, Lippensynchronität, `CONTRACT-NORMALIZER.md` §5): Diese Funktion verzögert den Programmton eines
Senders um Sekunden, um Eingriffe zu erlauben.

* Anschlüsse: Programm-Eingang (`audio-in`), Notquelle (`emergency-in`), Ausgang (`audio-out`; läuft auf eigener Uhr und reißt nie ab).
* Zahl-Parameter: `delayMs` (Sollverzögerung, Standard 8000, höchstens 60000), `rebuildPercent` (Wiederaufbau, ±Tonhöhe), Notquelle bei
  Ausfall (`deadAirEnabled`, `deadAirThresholdDb`, `deadAirHoldMs`, `deadAirReturnMs`).
* **Pflichtaktion `dump(ms)`**: springt um `ms` nach vorn (Beleidigung/Versprecher entfernen); danach baut der Node die Verzögerung wieder auf.
  Ein Anbieter ohne `dump` erfüllt das Profil nicht.
* Anzeige (nur lesen): `currentDelayMs`, `state`, `rebuilding`, `dumpedMs`, `underruns`, Pegel, `inputConnected`, `inputFlowing`,
  `emergencyConnected`, `deadAirActive`.
