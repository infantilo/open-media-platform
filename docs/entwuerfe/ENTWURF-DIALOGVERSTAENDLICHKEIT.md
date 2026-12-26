# Entwurf: Klare Sprache (`omp-dialog-clarity`)

Stand: 2026-12-26 · Status: **Entwurf, nichts umgesetzt, nichts gemessen, kein Modell ausgeführt oder angehört.** Codebezug: Arbeitsstand nach `bf1b46e0`
(Kap. 129 noch nicht committet, Stellen vor dem Bau neu prüfen). Kennzeichnung: **[Code]** im Quelltext gelesen · **[Quelle]** an der Primärquelle
gelesen (§14) · **[abgeleitet]** gerechnet oder geschlossen · **[offen]** nicht geprüft.

## 1. Ergebnis

Der Node erzeugt aus dem Programmton live eine **zweite, vollständige Tonspur** mit besser verständlicher Sprache. Das Programm selbst bleibt unberührt.
Drei Wege, der beste verfügbare wird genommen:

| Rang | Weg | Voraussetzung | Güte |
|---|---|---|---|
| 1 | **Stems:** Sprache und Hintergrund kommen getrennt aus dem Mischer | Produktion im eigenen Haus | bestmöglich, keine Artefakte |
| 2 | **Neuronale Trennung** des fertigen Mixes, Hintergrund wird nur **abgesenkt**, nie entfernt | geprüftes Modell | gut bei Atmo und Geräusch; **bei Musik unbelegt** |
| 3 | **Klassische DSP:** Mitte betonen, Seiten und Umgebung absenken, Sprachbereich anheben | nichts | bei 5.1 brauchbar, bei Stereo begrenzt; zugleich Rückfallebene |

- **Modellwahl: DeepFilterNet 3**, 48 kHz, Code und Gewichte unter MIT oder Apache-2.0. In der Veröffentlichung Echtzeitfaktor 0,19 auf einem Thread
  desselben Prozessortyps, der im Entwicklungsrechner steckt (i5-8250U) **[Quelle]**; 40 ms algorithmische Latenz.
- **Vorbehalt:** Das Modell wurde für Sprache gegen Störgeräusch trainiert, nicht für Dialog gegen Filmmusik. Deshalb ist Schritt K1 eine
  **Eignungsprüfung mit Abbruchkriterium**, bevor der neuronale Weg gebaut wird.
- **Zeit:** Der Ursprungsindex bleibt erhalten. Die Spur liegt rund 65 ms nach Block-Anfang bereit; das Programm muss am Ausgang ebenso lange warten.
- **Sofort möglich ohne neuen Node:** Wo getrennte Kanäle am Tonmischer liegen, genügt ein zweiter Bus mit abgesenktem Hintergrund. Der Node ergänzt
  Pegelregelung, Lautheit, Kennzeichnung und den Fall „nur fertiger Mix“.

## 2. Verfahren im Vergleich

### 2.1 Klassische DSP

| Verfahren | Nutzen | Grenze |
|---|---|---|
| Center aus 5.1 | Dialog liegt meist im Center, EBU R 128 s4 nennt ihn für die Dialogmessung **[Quelle]** | Center enthält auch Effekte und Musik; bei Reportage liegt Sprache auch vorn links/rechts |
| Mitte/Seite aus Stereo | senkt breite Musik und Atmo | alles Mittige (Gesang, Bass, Effekte) bleibt; Sprache außerhalb der Mitte wird mit abgesenkt |
| Ducking über Sprachpegel | wirksam, einfach | braucht getrennte Signale; im fertigen Mix senkt es die Sprache mit ab |
| EQ (Tiefen senken, etwa 1–4 kHz heben) | hilft bei Höhenverlust etwas | hebt auch Störungen an, schnell scharf |
| Kompression | leise Silben werden hörbar | hebt Atmo in Pausen an |

### 2.2 Neuronale Verfahren (Lizenzen von Code und Gewichten am 2026-12-26 geprüft)

| Modell | Code | Gewichte | Aufwand, Latenz **[Quelle]** | Urteil |
|---|---|---|---|---|
| **DeepFilterNet 3** | MIT oder Apache-2.0 | liegen im selben Repo unter denselben Lizenzdateien, keine eigene Modelllizenz | 48 kHz, Fenster 20 ms, Schritt 10 ms, 2 Schritte Vorausschau = 40 ms; Echtzeitfaktor 0,19 | **gewählt**, wenn K1 besteht |
| DeepFilterNet 3 ohne Vorausschau | wie oben | wie oben (36 MB) | 20 ms | Reserve bei knapper Latenz; Qualität nicht verglichen |
| GTCRN | MIT | im selben Repo | 16 kHz, 48 000 Parameter, Echtzeitfaktor 0,07 (neuerer Prozessor), Fenster 32 ms | Sparvariante; über 8 kHz fehlt jede Aussage |
| TIGER-DnR | MIT | Apache-2.0 laut Modellkarte | trennt **Dialog/Musik/Effekte**; 1,4 Mio. Parameter, 4,07 GMAC/s, 44,1 kHz; Auswertung in 6-s-Abschnitten mit 50 % Überlappung | fachlich das passende Ziel, aber **nicht kausal**: mehrere Sekunden Vorausschau. Nur Vergleichsmaßstab und Dateibetrieb |
| DBS-TIGER-DnR | im Repo nicht geprüft | Apache-2.0 laut Modellkarte (Oktober 2026) | 1,0 Mio. Parameter, ebenfalls 6 s/3 s | wie TIGER-DnR |
| Bandit v2 | Apache-2.0 | **CC BY-SA 4.0**, 447 MB je Sprache, auch Deutsch | groß | Weitergabe unter gleichen Bedingungen; für diesen Rechner zu schwer. Verworfen |
| Demucs | MIT | nicht geprüft | Musiktrennung, Repo archiviert | falsche Aufgabe |
| weitere gefundene Entrauscher | teils **CC BY-NC 4.0** oder „nicht kommerziell“ | – | – | ausgeschlossen |

**Trainingsdaten:** DeepFilterNet nutzt laut Veröffentlichung den mehrsprachigen DNS4-Datensatz, dazu PTDB und VCTK; TIGER-DnR den Datensatz DnR (CC BY 4.0, gebaut aus
LibriSpeech, FMA und FSD50K). Die Lizenzen der einzelnen Aufnahmen darin sind gemischt. Ob daraus Pflichten für Gewichte folgen, ist rechtlich
ungeklärt und hier **[offen]**; in `docs/LIZENZ-INVENTAR.md` so vermerken.

### 2.3 Warum absenken statt entfernen

Aus dem Mix `x` schätzt das Modell die Sprache `ŝ`. Der Hintergrund ist genau der Rest `b̂ = x − ŝ`. Ausgabe: `g_s·ŝ + g_b·b̂`.

- Bei `g_s = g_b = 1` kommt exakt das Original heraus. Bypass und Rückfall sind damit nahtlos.
- Schätzfehler landen im abgesenkten Rest und werden vom Original überdeckt. Je stärker `g_b` senkt, desto deutlicher werden sie; darum ist die Absenkung
  begrenzt (Vorgabe 12 dB).
- Atmosphäre und Musik bleiben erkennbar. Das ist auch gestalterisch gewollt: klare Sprache, kein Hörspiel ohne Raum.

## 3. Signalweg

```
Programm (Mono/Stereo/5.1) ─┬───────── Original, 1920 Samples gehalten ──────────────┐
Sprache  (optional) ────────┤                                                        │ Rückfall / Bypass
Hintergrund (optional) ─────┤                                                        ▼
                            └► Trennung ► ŝ, b̂ ► Pegelregler ► EQ/Kompr. (nur ŝ) ► Summe ► Lautheit ► Limiter ► „Klare Sprache“
                               (Stems | Modell | klassisch)   g_s, g_b                      Angleich   −1 dBTP
```

### 3.1 Trennung je Format

| Eingang | Modell rechnet auf | Zusammensetzung |
|---|---|---|
| Mono | dem Kanal | `g_s·ŝ + g_b·(x − ŝ)` |
| Stereo | `M = (L+R)/2` | `M' = g_s·ŝ + g_b·(M − ŝ)`, `S' = g_b·S` mit `S = (L−R)/2`, zurück nach L/R |
| 5.1 | Center | `C' = g_s·ŝ + g_b·(C − ŝ)`; L, R, Ls, Rs, LFE mit `g_b` |
| Stems „Sprache + Hintergrund“ | – | `g_s·Sprache + g_b·Hintergrund` |
| Stems „Sprache + Programm“ | – | `Programm + k·Sprache` (nur addieren, **nicht** abziehen) |

- Nur **eine** Modellinstanz je Node, unabhängig von der Kanalzahl.
- Stereo: Sprache außerhalb der Mitte verliert etwas Pegel und rückt zur Mitte. `S'` wird nie stärker als um 9 dB gesenkt; die Oberfläche warnt, wenn Sprachanteile
  in `S` erkannt werden (hoher Gleichlauf der Hüllkurven von `ŝ` und `S`).
- „Sprache + Programm“ zieht bewusst nichts ab: Nach Buslimiter oder Summenkompression ist der Stem nicht mehr sample-gleich im Programm enthalten, eine Subtraktion
  ließe hörbare Reste. Addieren ist bei gleichem Etikett immer ungefährlich.
- Liegt bei 5.1 kaum Sprache im Center (z. B. nur Phantom-Mitte), Umschaltung auf `(L+R)/2 + C` als Modelleingang: `centerSource = auto|center|front`.
- Klassischer Weg: `ŝ` = Center bzw. `M` im Band 150 Hz–8 kHz, Rest = `b̂`. Bei Stereo ist das eine Betonung, keine Trennung. Die Oberfläche nennt es auch so.

### 3.2 Pegelregler

Zielgröße ist der **Lautheitsabstand Sprache − Hintergrund (LD)** in LU, gemessen an `ŝ` und `b̂` mit K-Bewertung (Crate `ebur128`, schon im Projekt).

| Stufe | Ziel-LD | größte Absenkung | größte Anhebung Sprache | EQ/Kompression |
|---|---|---|---|---|
| Leicht | 10 LU | 6 dB | 2 dB | aus |
| **Klar** (Vorgabe) | 15 LU | 12 dB | 3 dB | mild |
| Stark | 20 LU | 18 dB | 4 dB | deutlich |

Grundlage: Eine Untersuchung zum Ducking im Fernsehen empfiehlt mindestens 10 LU über Musik und 15 LU über Atmo; Laien wollten im Mittel 4 LU mehr als Fachleute (22
**normalhörende** Personen; nur Zusammenfassung gelesen, §14). Für Menschen mit Hörbeeinträchtigung ist mehr Abstand plausibel, aber hier nicht belegt. Die
Stufen sind deshalb **Startwerte für die Hörabnahme** (K7), keine Normwerte.

Regeln: Absenken in 150 ms, Rückkehr in 1,5 s, Halten 800 ms; ist der Abstand schon groß genug, passiert nichts; in Sprechpausen geht `g_b` auf höchstens
`pauseReductionDb` (Vorgabe −3 dB) zurück, damit Musikszenen leben. Spracherkennung: Verhältnis `ŝ/x` und Pegel von `ŝ`, mit Hysterese.
EQ nur auf `ŝ`: Hochpass 100 Hz, Glocke +2…+4 dB um 2,5 kHz. Kompressor 2:1. Keine Anhebung über 6 kHz (Zischlaute).

## 4. Lautheit

| Vorgabe | Quelle **[Quelle]** | Umsetzung |
|---|---|---|
| Programmlautheit −23,0 LUFS; live ±1,0 LU | EBU R 128 (V5, November 2023), h) | die neue Spur soll **gleich laut wie das Programm** sein, damit beim Umschalten nichts springt |
| Spitzenpegel höchstens −1 dBTP | R 128, m) | Limiter am Ende |
| Messung nach ITU-R BS.1770 | R 128, k) | `ebur128` 0.1.11, besteht laut README die Prüffälle aus EBU Tech 3341/3342 |
| Abstand Programm- zu Dialoglautheit (LDR) höchstens 5 LU; Anheben auf LDR = 0 vermeiden | R 128 s4 (November 2023), j) k) | **Anzeigewert**. s4 gilt für szenische Langformate und schließt Live-Sendungen ausdrücklich aus |
| Dialogmessung: Methode festlegen | R 128 s4, h) | gemessen wird die Lautheit von `ŝ` bzw. des Sprach-Stems; so im Bericht benennen |

- **Zur Abgrenzung:** s4 beschreibt die Anpassung des **Hauptprogramms**. Diese Spur ist ein zusätzliches Angebot und darf dichter an LDR = 0 liegen. Bei
  durchgehender Sprache und 15 LU Abstand ist die Gesamtlautheit nur 0,14 LU höher als die der Sprache **[abgeleitet]**.
- **Angleich:** `Verstärkung = Short-term(Programm) − Short-term(Ausgang)`, über 30 s geglättet, höchstens ±6 dB, bei Stille gehalten. **Nicht** den
  vorhandenen `Normalizer` aus `omp-audio-rules` verwenden: Der regelt auf ein festes Ziel und würde die Dramaturgie der Sendung verändern.
- **Limiter:** neu, mit Vorausschau 1,5 ms und vierfacher Überabtastung für die Zwischenspitzen. Der Spitzenschutz im `Normalizer` ist laut eigenem Kommentar kein
  True-Peak-Limiter **[Code]**.
- **BS.1770-6** wurde am 2026-12-15 genehmigt. R 128 verweist undatiert auf BS.1770. Der gelesene Teil (Anhang 1, Gating −70 LKFS und −10 LU) entspricht dem bekannten
  Verfahren; ob sich gegenüber Fassung 5 etwas ändert, das `ebur128` betrifft, ist **[offen]** und in K4 zu klären.

## 5. Zeitmodell

1. Der Ausgang trägt den Index des Samples, aus dem er entstand. Das Modell liefert Ergebnisse 1440 Samples später (`Fenster − Schritt + 2 Schritte`, so auch im
   Quelltext des Modells **[Quelle]**). Der Node schreibt deshalb an einen **zurückliegenden** Index, statt den Inhalt zu verschieben.
2. **Feste Verschiebung 1920 Samples (40 ms)** in allen Betriebsarten: 1440 Modell, bis 480 für Limiter und Reserve. Stems, klassischer Weg und Bypass werden auf
   denselben Wert gehalten. Umschalten ändert daher weder Zeitlage noch Vorhalt.
3. Alle Eingänge werden mit demselben Index gelesen (gemeinsamer Rahmen `omp-mediaio/src/rawproc.rs`, ENTWURF-RAUMHALL.md §3.1).

| Anteil | Wert |
|---|---|
| Verschiebung (Vorausschau, Fenster, Limiter) | 40 ms |
| Block füllen | 10 ms |
| Spielraum | 10 ms |
| Rechnen, Ziel p99 | 5 ms **[offen]** |
| **Bereitstellung ab Block-Anfang** | **rund 65 ms**; ein Leser mit 10-ms-Raster braucht 70 ms **[abgeleitet]** |

Deskriptor und Katalog: `latency.audio` min 2400, max 3360 Samples, nach Messung in K3 ersetzen.

### Zusammenspiel mit dem Latenzausgleich (Kap. 129)

- Der Node liegt **hinter** dem Tonmischer. Sein Eingang trägt `T0 + D`, sein Ausgang ebenso. **Nicht** in `syncMixerTypes`/`syncAlignTypes` eintragen, kein
  `setInputOffset`, kein `setOutputDelay`.
- Die Ausgänge richten aus: Mit `OMP_SYNC_ALIGN=1` teilen alle Leser eines Prozesses die größte Latenz **[Code]**. Bild, Programmton und klare Sprache verlassen den
  Ausgang mit gleichem Abstand. Preis: **Auch das Hauptprogramm** wartet dann im selben Ausgang bis zu rund 40 ms länger.
- `OMP_SYNC_OUTPUT_MS` ist eine Untergrenze, kein Festwert **[Code]**. Empfehlung: `syncOutputMs` ≥ 100, damit die Latenz von Anfang an passt und nicht auf Sendung wächst.
- Liegen Programm und klare Sprache in **verschiedenen** Ausgangsprozessen (zwei ST-2110-Sender), brauchen beide dieselbe `syncOutputMs`; ohne sie driften die Vorhalte
  auseinander. Prüfen in K6.
- Zieht der Node in einen Mischer zurück, gilt dieselbe Einschränkung wie beim Hall (`T0 + 2·D`). Dafür ist er nicht gedacht.
- **Achtung Audio-Matrix/-Teiler:** Die Matrix liest fest einen Block hinter „jetzt“ und wartet 4 ms **[Code]**. Ein um 65 ms verspäteter, richtig etikettierter
  Eingang käme dort als **Stille** an **[abgeleitet]**. Vor dem Zusammenlegen beider Spuren in einen Mehrkanal-Flow muss `rawmatrix` den anpassenden Spielraum bekommen
  (Schritt K6).

## 6. Ausfall und Rückfall

Grundsatz: **Die Spur wird nie still und nie schlechter als das Programm.**

| Ereignis | Verhalten | Meldung |
|---|---|---|
| Modellblock kommt nicht bis zur Frist (Rechenzeit) | `g_b` und `g_s` laufen in 50 ms auf den klassischen Weg | Zähler `modelLate` |
| 3 Fristverletzungen in 1 s oder Rechenprozess beendet | klassischer Weg, Prozess neu starten (1, 5, 30 s), Rückkehr nach 10 s fehlerfreiem Lauf | Alarm `dialog-clarity-fallback` |
| Modelldatei fehlt oder Prüfsumme falsch | Start im klassischen Weg | Alarm, Klartext mit Ladebefehl |
| Ergebnis nicht endlich oder `ŝ` lauter als `x` + 6 dB | Block verwerfen, Zustand zurücksetzen, klassisch | Zähler |
| Stem fällt aus | auf Modell/klassisch, wenn `mode=auto`, sonst Programm unverändert | Alarm |
| Programm-Eingang fehlt | Ausgang läuft mit Stille weiter; mit beiden Stems weiter in Betrieb | `state=noInput` |
| Node fällt aus | der Flow steht; Schutz über Hot-Standby oder ein Havarie-Schalter auf den Programmton | vorhandene Überwachung |

Umschalten zwischen den Wegen immer mit 50 ms Blende auf demselben Index. Die **Kennzeichnung** bleibt beim Rückfall stehen (die Spur ist weiter die für diesen Zweck
bestimmte), `enhancing=false` und der Alarm sagen dem Betrieb, dass gerade nicht getrennt wird.

**Rechenprozess getrennt:** Das Modell läuft in einem eigenen Prozess (`omp-dialog-worker`, Blöcke über Pipe oder gemeinsamen Speicher), Vorbild ist die Spracherkennung in
`omp-subtitle-asr`. Absturz, Hänger und Speicherfehler treffen so nicht den Tonweg.

## 7. Kennzeichnung und Ausspielung

| Ebene | Norm, Stelle | Angabe | Stand in OMP **[Code]** |
|---|---|---|---|
| MPEG-TS/DVB | ETSI EN 300 468 V1.20.1 (2026-09), Tab. J.3 **[Quelle]** | fertig gemischt: `audio_type` 0x02, `mix_type` 1, `editorial_classification` 0x02 („clean audio for the hearing impaired“), dazu Sprachcode | Contribution-Ausgang hat eine Tonspur und setzt keinen dieser Deskriptoren: **Erweiterung nötig** |
| Clean Audio im Empfänger gemischt | ETSI TS 101 154 V2.10.1 (2026-05), Anhang E.4 **[Quelle]** | Steuerwerte für Center/Front/Surround | nicht vorgesehen; Unterstützung ist auch in der Norm optional |
| MPEG-DASH | ETSI TS 103 285 V1.4.1 (2023-09), Tab. 5 **[Quelle]** | `Role` = `alternate` (`urn:mpeg:dash:role:2011`), `Accessibility` = `2` (`urn:tva:metadata:cs:AudioPurposeCS:2007`) | Streaming-Ausgang hat eine Tonspur: **Erweiterung nötig** |
| HLS | Authoring-Vorgabe des HLS-Herausgebers, Regel 2.28 **[Quelle]** | `CHARACTERISTICS="public.accessibility.enhances-speech-intelligibility"` | wie DASH. RFC 8216 und der Entwurf rfc8216bis-22 nennen den Wert **nicht**; der Entwurf kennt zusätzlich `public.machine-generated` |
| ST 2110-30 | keine Kennzeichnung gefunden; Sprache über `a=lang` (RFC 8866) **[Quelle]** | Zuordnung über NMOS-Tags und Bezeichnung | eigener Sender je Spur, `a=lang` wird nicht gesetzt |
| NMOS IS-04 | Kanalsymbol `HI` in `source_audio.json` (ARCHITECTURE.md §34.1); im Tag-Register der AMWA **kein** Tag für Barrierefreiheit **[Quelle]** | Mono: Symbol `HI`. Stereo/5.1: normale Symbole plus Tag | `urn:x-omp:tags` vorhanden |
| MXF | MCA Content `HI` (ST 377-41 im Projektwortschatz) | wird schon auf `role:hi` abgebildet | `omp-mxf-mca/src/tags.rs` |

- **Eigener Tag:** `urn:x-omp:tags` am Sender. Im Projekt gibt es zwei Schreibweisen: `role.<x>` (Tonmischer-Busse) und `role:<x>` (Audio-Regeln, MCA). In K5 klären, welche
  die Regelauswertung am Sender liest, und nur diese setzen; zusätzlich `lang` und `layout`. Kein neuer Namensraum.
- **Grouphint:** gleiche Gruppe wie der Programmton, eigene Rolle „Klare Sprache“.
- **Audio-Regeln:** Zielgruppe `hi` neben `ad`, `ot` in `omp-audio-rules/src/defaults.rs` ergänzen.
- **Aufnahme:** Der Recorder kennt bis zu 8 Toneingänge mit Kanalplan (`OMP_RECORDER_AUDIO_INPUTS`); die Spur ist damit ohne Umbau aufnehmbar, die Beschriftung `HI` ist zu prüfen.
- **Benennung:** für das Publikum „Klare Sprache“, englisch „Clear speech“. „Für Hörgeschädigte“ nicht als Anzeigetext.

**Rechtlicher Rahmen:** Die Richtlinie (EU) 2018/1808 verlangt fortlaufend bessere Zugänglichkeit; Erwägungsgrund 23 nennt Gebärdensprache, Untertitel, gesprochene
Untertitel und Audiodeskription, ausdrücklich nicht abschließend **[Quelle]**. Eine Pflicht zu genau dieser Tonspur steht dort nicht. Nationales Recht und die Richtlinie (EU) 2019/882
wurden **nicht gelesen**. Die Spur ersetzt keine Untertitel.

## 8. Node-Schnittstelle

**Empfänger** (alle MXL, `audio/float32`, 48 kHz): `Programm` (1, 2 oder 6 Kanäle), `Sprache` und `Hintergrund` (optional, 1/2/6). **Sender:** `Klare Sprache` (Layout wie Programm oder
Stereo); mit `OMP_CLARITY_STEMS=1` zusätzlich `Sprache geschätzt` und `Hintergrund geschätzt` für Prüfung und Weiterverarbeitung.

| Parameter | Typ, Bereich | Vorgabe | Bedeutung |
|---|---|---|---|
| `mode` | `auto`, `stems`, `model`, `classic`, `bypass` | `auto` | `auto` nimmt den besten verfügbaren Weg |
| `stemUse` | `speechAndBackground`, `speechPlusProgramme` | `speechAndBackground` | §3.1 |
| `strength` | `light`, `clear`, `strong`, `custom` | `clear` | setzt die folgenden vier Werte |
| `targetLd` | 5…25 LU | 15 | Ziel-Abstand |
| `maxReductionDb` | 0…24 dB | 12 | |
| `maxSpeechBoostDb` | 0…6 dB | 3 | |
| `presenceDb` | 0…6 dB | 2 | EQ auf der Sprache |
| `pauseReductionDb` | 0…12 dB | 3 | Absenkung ohne Sprache |
| `centerSource` | `auto`, `center`, `front` | `auto` | nur 5.1 |
| `outputLayout` | `same`, `stereo` | `same` | |
| `loudnessMatch` | bool | true | Angleich an das Programm |
| `language` | RFC-5646-Kennung | leer | für Tags und Ausspielung |
| `monitor` | `mix`, `speech`, `background`, `original` | `mix` | **nur** auf der Vorschau, nie auf dem Ausgang |
| nur lesen: `state`, `activeMode`, `enhancing`, `modelInfo`, `latencyMs`, `marginMs`, `loadPercent`, `ldIn`, `ldOut`, `reductionDb`, `speechActive`, `ldr`, `loudnessIn`, `loudnessOut`, `truePeak`, `modelLate`, `fallbacks`, `timeOrigin`, `lastError` | | | `ldIn`/`ldOut` in LU, geschätzt |

**Methoden:** `setStrength(name)`, `setBypass(on)`, `resetMeasurement()`, `savePreset(name)`, `recallPreset(name, atTai)`, `deletePreset(name)`, `restartModel()`.
Prüfung mit `SetError::Rejected(Grund)`; `GET/POST /state` mit Parametern, Presets und Port-IDs (Sender-IDs kodiert wie in `omp-audio-matrix`). `media_ready` erst nach dem ersten
geschriebenen Block, unabhängig vom Modell.

## 9. Bedienoberfläche

`ui/modules/dialog-clarity/panel.ts` → `nodes/omp-dialog-clarity/ui/bundle.js`, Bausteine aus `ui/kit`, eckig und matt, de/en, Betrieb über http.

1. **Große Zustandszeile:** „Klare Sprache aktiv“, „Vereinfachter Weg: Modell nicht verfügbar“, „Original (Bypass)“. Farbe **und** Text.
2. **Stufe:** Leicht / Klar / Stark; „Eigene Werte“ öffnet die Regler.
3. **Anzeige:** Abstand vorher → nachher in LU, momentane Absenkung, Lautheit Programm und Spur nebeneinander, Spitzenpegel.
4. **Vorhören:** Original / Klare Sprache umschaltbar bei gleicher Lautheit, dazu Sprache allein und Hintergrund allein; Browser-Vorschau wie bei den vorhandenen Audio-Nodes.
5. **Quellen:** Programm, optionale Stems, Hinweis, wenn Stems fehlen oder im Center kaum Sprache liegt.
6. **Technik (eingeklappt):** Modell, Prüfsumme, Last, Bereitstellung, Rückfälle.

Stream Deck: Bypass, drei Stufen, Vorhören. Keine Aussage „verständlich“ oder „normgerecht“ in der Anzeige: Der Node misst Abstände, kein Verstehen.

## 10. Rechenlast und Bibliotheken

| Teil | Erwartung auf dem Entwicklungsrechner |
|---|---|
| DeepFilterNet 3, ein Kanal | rund 0,19 Kern (Veröffentlichung, gleicher Prozessortyp, ein Thread); in der VM mit laufendem Stack vermutlich mehr **[offen]** |
| Regler, EQ, Limiter, Lautheit (5.1) | 2–5 % eines Kerns **[abgeleitet]** |
| **Grenze** | p99 je 10-ms-Block unter 5 ms. Ein Kern im Betrieb frei halten. GPU nicht nötig |

Mehr als zwei Instanzen auf diesem Rechner sind neben Mischern und Encodern nicht eingeplant.

| Bibliothek | Lizenz | Anmerkung |
|---|---|---|
| `libDF` (Rust, Quelltext des Modells), Fassung `7b14b895…` | MIT oder Apache-2.0 | crates.io führt nur 0.2.5 von 2022; das Repo steht bei 0.5.7-pre. `nodes/deny.toml` verbietet Git-Quellen, also **nach `third_party/` übernehmen**, mit Lizenzdateien und Herkunftsvermerk, nur Merkmal `tract` |
| `tract` 0.21.x | MIT oder Apache-2.0 | reines Rust, keine Systembibliothek. Im virtuellen Studio scheiterte es an anderen Modellen und brachte +36 MB (ENTWURF-VIRTUELLES-STUDIO.md §2); hier ist es der Weg des Modellautors. Als eigener Prozess stört die Größe nicht |
| `ort` / ONNX Runtime | MIT oder Apache-2.0 / MIT | Ausweichlösung, falls tract zu langsam ist; bringt eine C++-Bibliothek ins Offline-Paket |
| `ebur128` 0.1.11 | MIT | schon vorhanden |

Modell: `DeepFilterNet3_onnx.tar.gz`, 7 983 136 Byte, SHA-256 `c94d91f70911001c946e0fabb4aa9adc37045f45a03b56008cb0c8244cb63616` (am 2026-12-26 geladen und gerechnet).
Laden über `deploy/dialog-clarity/fetch-model.sh` nach dem Muster `deploy/virtual-studio/fetch-model.sh`: feste Fassung, Prüfsumme, nicht in git, ins Offline-Paket aufnehmen, Eintrag in
`THIRD-PARTY-NOTICES.md` und `docs/LIZENZ-INVENTAR.md`.

## 11. Abnahme

| Größe | Werkzeug | Aussage | Grenze |
|---|---|---|---|
| SI-SDR der geschätzten Sprache | eigenes Prüfprogramm mit bekannten Stems | Trenngüte | sagt nichts über Verständlichkeit |
| LD vorher/nachher | BS.1770-Messung an den wahren Stems, mit den gleichen Verstärkungen | hält der Regler sein Ziel | braucht Stems |
| HASPI v2 mit Hörprofilen | `pyclarity` (MIT) | geschätzte Verständlichkeit **mit Hörverlust** | für Hörgeräte entwickelt, braucht Referenz; nur Offline-Test, nicht ausliefern |
| STOI/ESTOI | `pystoi` (MIT) | Vergleich zwischen Fassungen | nur normalhörend |
| Wortfehlerrate einer Spracherkennung | vorhandene `omp-subtitle-asr` | verfügbar ohne Referenzton | Erkenner ist kein Mensch; nur als Warnzeichen bei Verschlechterung |
| Programmlautheit, True Peak | `omp-scope`, unabhängig vom Node | R 128 | – |
| **Hörversuch** | Original gegen Leicht/Klar/Stark, verdeckt, lautheitsgleich; **auch Menschen mit Hörbeeinträchtigung**, mit und ohne Hörgerät | entscheidet | Aufwand; vorher organisieren |

Kein Messwert ersetzt den Hörversuch. Der Sprachübertragungsindex (IEC 60268-16) und der Speech Intelligibility Index (ANSI S3.5) werden **nicht** als Abnahmegröße
vorgeschlagen; ihre Normtexte wurden nicht gelesen, und ein zeitveränderlicher, signalabhängiger Prozess ist kein klassischer Übertragungskanal.

**Prüfmaterial:** mindestens 20 Ausschnitte zu 20–30 s: Nachricht, Reportage mit Wind und Verkehr, Stadion, Spielszene mit Musik, Gesang, mehrere Sprecher, Flüstern, Kinderstimme,
Dialekt, Fremdsprache mit Übersprechung; Deutsch zuerst. Stems selbst mischen (Abstand 0, 5, 10 LU), nur Material mit geklärten Rechten, nicht in git.

## 12. Katalogeintrag (`deploy/catalog.json`)

```json
{
  "type": "omp-dialog-clarity", "label": "Clear Speech", "runner": "process",
  "command": ["../nodes/target/release/omp-dialog-clarity"], "env": {}, "mediaKind": "audio",
  "description": "Erzeugt aus dem Programmton live eine zusätzliche Tonspur mit besser verständlicher Sprache: aus getrennten Stems oder aus dem fertigen Mix (Mono, Stereo, 5.1). Der Hintergrund wird abgesenkt, nicht entfernt. Fällt das Modell aus, läuft die Spur vereinfacht weiter. Der Ursprungs-Zeitstempel bleibt erhalten.",
  "expectedResources": "mäßig: rund ein Fünftel bis ein Drittel eines Kerns, keine GPU",
  "latency": {"audio": {"minLatencyFrames": 2400, "maxLatencyFrames": 3360}},
  "i18n": {"en": {"label": "Clear speech", "description": "Creates an additional live sound track with clearer speech from the programme sound: from separate stems or from the finished mix (mono, stereo, 5.1). The background is lowered, not removed. If the model fails, the track continues in a simplified mode. The origin timestamp is preserved.", "expectedResources": "moderate: about a fifth to a third of a core, no GPU"}}
}
```

Startoptionen: `OMP_CLARITY_MODE`, `OMP_CLARITY_STRENGTH`, `OMP_CLARITY_LANGUAGE`, `OMP_CLARITY_STEMS`, `OMP_CLARITY_MODEL_DIR`. Alarmart in `orchestrator/internal/alertsink/kinds.go`.

## 13. Umsetzungsschritte

Je Schritt eine Sitzung (UMSETZUNG.md §0). Größe: S/M/L wie in ENTWURF-RAUMHALL.md §12. Voraussetzung ab K3: dortiger Schritt R3 (`rawproc.rs`).

| Schritt | Inhalt | Größe | Fertig, wenn |
|---|---|---|---|
| **K1 Eignung (Haltepunkt)** | offline: Prüfmaterial, `deep-filter` mit `--compensate-delay` und TIGER-DnR als Maßstab, Mischung nach §2.3; kein Produktcode | M | Tabelle SI-SDR, HASPI, Wortfehlerrate je Gattung, dazu Hörbeispiele für den Nutzer. **Weiter mit dem Modell nur, wenn** bei Abstand 0–5 LU die Sprache in Atmo-Fällen ≥ 6 dB und in Musik-Fällen ≥ 4 dB SI-SDR gewinnt, HASPI in keiner Gattung sinkt und der Nutzer zustimmt (Schwellen sind Vorschläge). Sonst: nur Stems und klassischer Weg bauen, Modell neu bewerten |
| **K2 Regler-Kern** | Crate-Teil ohne Medien: Zusammensetzung, LD-Regler, Spracherkennung, EQ, Kompressor, Limiter | M | `g_s=g_b=1` ergibt das Original (Abweichung unter −120 dB); LD-Ziel ±1 LU bei bekannten Stems; −1 dBTP mit Zwischenspitzen-Prüfsignal eingehalten (±0,3 dB Messtoleranz nach R 128); keine Speicheranforderung im Block |
| **K3 Node mit Stems und klassischem Weg** | `omp-dialog-clarity`, drei Eingänge, Parameter, `/state`, Katalog | L | Impuls am Eingang n erscheint in **allen** Betriebsarten bei n (±0 Samples); Umschalten ohne Knackser (Sinus-Schwingungsgleichung wie im Lasttest des Tonmischers); `make contract` PASS; Bereitstellung gemessen |
| **K4 Lautheit** | Angleich, Anzeigen, LDR, Prüfung BS.1770-6 | S | 10 min Sprache/Musik: Programmlautheit der Spur ±0,5 LU zum Programm, unabhängig mit `omp-scope` gemessen; kein Pumpen bei Stille |
| **K5 Modellprozess** | `omp-dialog-worker`, Übernahme `libDF`, Ladeskript, Rückfall, Lizenzen, Tags | L | gleiche Eingabe = gleiches Ergebnis wie Referenzprogramm (unter −80 dB Abweichung); `SIGKILL` und `SIGSTOP` des Rechenprozesses: keine Lücke, Alarm, Rückkehr; falsche Prüfsumme → klassisch; p99 unter 5 ms über 10 min bei laufendem Mischer; `cargo deny` grün; Verifikation der Tags in der Registry |
| **K6 Ausspielwege** | zweite Tonspur in Streaming (HLS, DASH) und Contribution (TS-Deskriptoren), Spielraum in `rawmatrix`, 2110-Ausgang, Recorder | L, je Ausgang eine Sitzung | Manifest bzw. PMT mit unabhängigem Werkzeug gelesen und mit §7 verglichen; Browser-Wiedergabe schaltet Tonspuren um; Versatz Bild/Programm/klare Sprache mit Marker (Kap. 117) in −5/+15 ms (EBU R 37 je Stufe, nach `.reviews/latenz_synchronitaet_opus.md`); Matrix hinter dem Node liefert Ton statt Stille |
| **K7 Oberfläche und Abnahme** | Panel, Handbücher de/en, Hörversuch | M | Browserprüfung über http mit echter Maus; Hörversuch ausgewertet, Stufenwerte daraus festgelegt; `docs/decisions.md`, UMSETZUNG-Kapitel, DOKU-INDEX |

K2 bis K4 sind auch ohne Modell ein nutzbares Ergebnis. K6 ist der größte Brocken außerhalb des Nodes: Heute führt der Streaming-Ausgang genau **eine** Tonspur **[Code]**.

## 14. Risiken, Quellen, Ungeprüftes

| Risiko | Gegenmaßnahme |
|---|---|
| Modell hält Musik, Gesang, Jubel für Sprache oder verschluckt leise Stimmen | K1 als Haltepunkt, begrenzte Absenkung, Original als Rest |
| Artefakte sind mit Hörgerät störender als der Hintergrund | Hörversuch mit Betroffenen, Stufe „Leicht“, keine harte Vorgabe |
| Falsche Erwartung (gilt als Barrierefreiheit „erledigt“) | Handbuch: ergänzt Untertitel und Gebärdensprache, ersetzt sie nicht |
| 65 ms mehr Latenz im Programm | getrennte Ausgänge oder Modell ohne Vorausschau |
| Matrix und andere index-lesende Nodes geben Stille aus | K6 |
| Übernommener Fremdcode (`libDF`, tract 0.21) altert | feste Fassung, eigener Prozess, `cargo deny advisories`, Ausweichlösung `ort` |
| Rechner überlastet | Rückfall mit Alarm statt Aussetzern |

**Gelesen:** EBU R 128 (V5, 11/2023), R 128 s4 (11/2023), EBU Tech 3343 (V4, 11/2023, §9.4) <https://tech.ebu.ch/docs/r/r128.pdf>, <https://tech.ebu.ch/docs/r/r128s4.pdf>,
<https://tech.ebu.ch/docs/tech/tech3343.pdf> · ITU-R BS.1770-6 (12/2026, Empfehlungsteil und Beginn Anhang 1) <https://www.itu.int/rec/R-REC-BS.1770/en> · ETSI EN 300 468 V1.20.1 (§6.4.11, J.2–J.4),
TS 101 154 V2.10.1 (E.1–E.5), TS 103 285 V1.4.1 (Tab. 5) <https://www.etsi.org/deliver/> · RFC 8216, draft-pantos-hls-rfc8216bis-22, RFC 8866 (jeweils Auszüge) · HLS-Authoring-Vorgabe
des Herausgebers (Regel 2.28, über Textauszug) · AMWA-Tag-Register
<https://github.com/AMWA-TV/nmos-parameter-registers> · Richtlinie (EU) 2018/1808 (Erwägungsgrund 23, Art. 7 Abs. 1 der geänderten Richtlinie).
**Modelle:** <https://github.com/Rikorose/DeepFilterNet> (Lizenzdateien, Konfiguration, Quelltext der Verzögerung), arXiv 2305.08227 (Latenz, Echtzeitfaktor) · <https://github.com/Xiaobin-Rong/gtcrn> ·
<https://github.com/JusperLee/TIGER>, <https://huggingface.co/JusperLee/TIGER-DnR>, arXiv 2410.01469 (Anhang D) · <https://huggingface.co/JusperLee/DBS-TIGER-DnR> ·
<https://github.com/kwatcharasupat/bandit-v2>, Zenodo 12701995 · DnR: Zenodo 6949108.
**Nur Zusammenfassung oder Suchauszug:** Torcoli u. a., „Preferred Levels for Background Ducking …“, JAES 67(12), 2019; HASPI v2.
**Nicht gelesen:** IEC 60268-16, ANSI S3.5, ST 2110-30, ST 377-41, ISO/IEC 23009-1, EN 301 549, Richtlinie (EU) 2019/882 (Abruf gescheitert), nationales Medienrecht, ITU-R BS.1534/BS.1116 (Hörversuche).
**Nicht geprüft:** jede Aussage zur Klanggüte, Rechenzeit in dieser Umgebung, Verhalten bei Musik, GTCRN-Vorausschau, ob GStreamer die TS-Deskriptoren setzen kann, Lizenzkette der Trainingsdaten.

## 15. Entscheidungen für den Nutzer

1. **Haltepunkt K1:** Bestätigst du die Eignungsprüfung mit Hörbeispielen, bevor der neuronale Weg gebaut wird? *Empfehlung:* ja.
2. **Reihenfolge:** Stems und klassischer Weg zuerst (K2–K4)? *Empfehlung:* ja; das nützt sofort und enthält kein fremdes Modell.
3. **Latenz:** Darf das Hauptprogramm im gemeinsamen Ausgang rund 40 ms länger warten? *Empfehlung:* ja, mit fester `syncOutputMs` ab 100 ms.
4. **Ausspielweg zuerst:** Streaming (HLS/DASH), Contribution/TS oder ST 2110? *Empfehlung:* HLS, dort ist die Wirkung im Browser prüfbar.
5. **Modellrechte:** Reicht „Gewichte im Repo unter MIT/Apache-2.0“ trotz gemischter Trainingsdaten? Rechtliche Bewertung nötig, bevor es im Paket ausgeliefert wird.
6. **Hörversuch:** Wer kann Menschen mit Hörbeeinträchtigung einbeziehen (Verband, Redaktion Barrierefreiheit)?
7. **Kennzeichnung als maschinell erzeugt** (`public.machine-generated`)? Redaktionelle Frage; *Empfehlung:* ja, wenn der Modellweg aktiv ist.
