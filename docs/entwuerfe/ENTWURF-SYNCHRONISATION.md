# Entwurf: Durchgängiges Synchronisationsmodell (Ende zu Ende)

Stand 2026-12-02. **Entwurf, nichts davon ist neu gebaut.** Anlass: Das EBU White Paper „The Dynamic Media Facility:
Reference Architecture“ v2.0 (2026-04) führt „End-to-end synchronisation when DMF integrates with synchronous systems“
unter den offenen Themen. Grundlage hier: `ARCHITECTURE.md` §15.1 und §33 (M4/M5), `omp-mediaio` (`timebase`, `mxl`),
`workflows` (Latenzbudget). Angaben zum Ist-Stand stammen aus Code und Dokumenten, nicht aus neuen Messungen.

## 1. Ziel und Abgrenzung

Für jedes Bild, jeden Tonblock und jedes Datenpaket soll an jeder Stelle beantwortbar sein: **Wann ist es entstanden,
wann muss es draußen sein, und was gehört dazu?** Innen wird asynchron gearbeitet; synchron wird nur an den Rändern.
Nicht Teil: Regelung fremder Takte, verlustfreies Umschalten zwischen Clustern.

## 2. Begriffe

| Begriff | Bedeutung |
|---|---|
| Ursprungszeit `T0` | TAI-Zeit der Abtastung bzw. des Eintritts; im MXL-Verbund der Grain-/Sample-Index |
| Budget `D` | zugesagte Zeit von `T0` bis zum Ausgang eines Workflows |
| Frist | `T0 + D`: spätestens dann liegt das Grain am Ausgang bereit |
| Reserve | `T0 + D − Ankunft`; negativ = zu spät |
| Inhaltsversatz | Bild/Ton-Versatz, der schon vor dem Eintritt im Signal steckt (nur messbar, nicht aus Zeiten ableitbar) |

## 3. Modell

### 3.1 Drei Zonen

1. **Eintritt:** `T0` wird genau einmal vergeben. Rangfolge: Quellzeit mit gemeinsamer Zeitbasis (ST 2110 mit PTP),
   sonst Quellzeit auf TAI abgebildet (z. B. PTS eines Beitrags), sonst Ankunftszeit. **Die Herkunft der Zeit wird am
   Flow vermerkt** (`source` | `mapped` | `arrival`), damit Folgestufen wissen, wie belastbar sie ist.
2. **Innen:** `T0` wird unverändert durchgereicht. Jede Stufe darf so schnell arbeiten, wie sie kann.
3. **Austritt in die synchrone Welt:** Ausgabe im Raster der Zielanlage zum Zeitpunkt `T0 + D`. Früh Eingetroffenes
   wartet, zu spät Eingetroffenes wird sichtbar behandelt (letztes Bild halten bzw. Stille) **und gezählt**.

### 3.2 Regeln je Stufenart

| Art | Beispiele | Etikett am Ausgang |
|---|---|---|
| Durchreichend | Normalizer, Scaler, Verzögerung | `T0` des Eingangs; eine Verzögerung ändert das Etikett **nicht**, sondern nur den Zeitpunkt der Bereitstellung |
| Zusammenführend | Bild-/Tonmischer, Keyer, Multiviewer | neues Etikett auf dem eigenen Raster `T`; verwendet je Eingang das Grain mit `T0 ≤ T − Eingangsversatz` (Versatz = Pfadlatenz dieses Eingangs) |
| Erzeugend | Testbild, Player, Grafik | neues `T0` auf dem Raster |
| Speichernd | Recorder, TAMS, Wiedergabe | speichert `T0`; Wiedergabe vergibt neues `T0` und behält das alte als Herkunft |
| Bewusste Zeitverschiebung | Verzögerung zur Zensur, Zeitversatz | neues `T0 = alt + Verschiebung`, ausdrücklich so benannt |

**Entschieden (Nutzer, 2026-12-02) und gebaut (S0): Das Etikett bleibt unverändert; der Latenzausgleich stellt nur
später bereit** (`omp-mediaio`, Warteschlange vor dem MXL-Schreiben, höchstens 250 Bilder).

### 3.3 Bild, Ton, Daten

Ein gemeinsames `D` je Workflow-Ausgang für alle drei Essenzarten; die Pfade dürfen verschieden lang sein, aufgefüllt
wird am Ende jedes Pfades. Daten-Grain N gehört zu Video-Grain N. Ton wird sampleweise ausgerichtet. Der Ausgleich des
**Inhaltsversatzes** (MCR: Testsignal, `avsync`) ist eine eigene Korrektur am Eintritt und bleibt davon getrennt.

### 3.4 Mehrere Rechner und Cluster

Voraussetzung ist eine gemeinsame Zeitbasis (PTP; Güte wird gemessen und angezeigt). Über Netzstrecken reist `T0` mit
dem Signal (RTP-Zeitstempel, PTS oder Beiwert); die Strecke zählt in `D`. Ohne gemeinsame Zeitbasis wird am
Cluster-Eintritt neu etikettiert (`mapped`) und der Bruch angezeigt.

### 3.5 Überwachung

Je Verbraucher: Reserve (kleinster Wert im Zeitfenster), Anzahl zu spät, Herkunft der Zeit, Zustand der Zeitbasis.
Alarm, wenn die Reserve unter eine Schwelle fällt, **bevor** Grains fehlen.

## 4. Ist-Stand

| Teil | Stand |
|---|---|
| Grain-Index = TAI; Zeitbasis aus Index bzw. PTS | gebaut (`omp-mediaio::timebase`, abschaltbar mit `OMP_MXL_TIMEBASE=arrival`) |
| Ursprungszeit über Stufen durchgereicht | gebaut für MXL-Ein-/Ausgänge; **ob jeder Node sie erhält, ist nicht systematisch geprüft** |
| Latenzdeklaration, Budgetprüfung, Auffüllen | gebaut (Kataloge, `workflows`: `targetLatencyFrames`, `setOutputDelay`), **nur Bild**; ausgleichsfähig: Scaler, Bildmischer, Playout-Puffer |
| Ausrichtung mehrerer Eingänge | MXL-Sync-Group vorhanden, aber **standardmäßig aus** (Messung 2026-10-05: keine Verbesserung) |
| Eintritt ST 2110 | Etikett aus RTP-Zeit mit PTP vorhanden (`ingest.labelSource`) |
| Eintritt Beiträge (SRT/RIST/WebRTC) | uneinheitlich; **zu prüfen**, je Node |
| Herkunft der Zeit am Flow | fehlt |
| Austritt zur Frist in synchrone Welt | Sendeseite 2110 setzt PTP-Zeit; **Fristhaltung gegen `T0 + D` fehlt**, Pacing auf Hardware nicht belegt |
| Reserve-/Verspätungsmessung | Messgerät zeigt Transportlatenz je Flow; **keine facilityweite Sicht** |

### 4.1 Messung S1 (2026-12-02, erster Teil: Bild)

`tools/sync-labels/measure.py`: Testbild → zwei Scaler → Prüfling auf der Entwicklungsmaschine, 25 Bilder/s. Gemessen wird
`Kopfindex − Index des letzten Schreibzeitpunkts` (Alter des Inhalts in Bildern; Median aus 6 Stichproben, je Lauf).
Am Eingang des Prüflings: −4 bis −5.

| Node | Ausgang | Läufe | Einordnung |
|---|---|---|---|
| Normalizer | −5 | 3 gleich | reicht die Ursprungszeit durch |
| Scaler | −7 | 1 | reicht durch |
| Switcher | −8 | 2 gleich | reicht durch |
| Bildmischer (PGM) | −1 | 2 gleich | etikettiert neu (zusammenführend; die Eingangszeit dient nur dem Zeitcode) |
| Multiviewer (custom) | −4 und −22 | 2 verschieden | **nicht bewertbar**: Ausgang ohne Leser geparkt |
| Multiviewer (automatisch) | – | – | hat keinen MXL-Ausgang |

**Befund zum heutigen `setOutputDelay`:** Mit 10 Bildern Verzögerung (Etiketten 400 ms in der Zukunft) bekam der
nachfolgende Normalizer kein Bild mehr („Videoquelle liefert keine Bilder mehr“, 7 Neuverbindungen); mit 0 und 3 Bildern
lief er. Das Weiterzählen des Etiketts kann Verbraucher also abhängen — ein weiterer Grund für S0.

**Noch nicht gemessen:** Ton, Daten, Eintritte (SRT/RIST/WebRTC/2110), Player, Grafik, Keyer, Effekte, Playout-Puffer,
A/V-Delay, Recorder, Rechner-Brücken; Multiviewer mit Leser am Ausgang.

### 4.2 S0 umgesetzt (2026-12-02)

Nachmessung mit demselben Aufbau, Verzögerung am zweiten Scaler: 10 Bilder → Eingang Prüfling −14, Normalizer −14,
Switcher −18; 40 Bilder → Normalizer −45. Keine Neuverbindungen (vorher bei 10 Bildern Ausfall). Ursache des früheren
Ausfalls: Ein Flow hält standardmäßig 200 ms Verlauf (MXL `history_duration`); bei Etiketten weiter in der Zukunft lag
der bei „jetzt“ lesende Verbraucher dauerhaft außerhalb. Etiketten in der Vergangenheit lassen ihn nur warten.

**Grenzen:** nur Bild (Ton und Daten werden nicht verzögert — wer nach Ankunft statt nach Etikett ausgibt, sieht das
Bild um die Verzögerung später als den Ton, S4); die Leser-Latenz regelt höchstens 1 s nach, ein getakteter Ausgang bei
größerer Verzögerung ist ungeprüft; Speicherbedarf je verzögertem Bild ein volles Bild.

### 4.3 S2 gebaut und Rest von S1 (2026-12-02)

**S2:** Die Schreibpfade von `omp-mediaio` (Bild, Ton, direkter Kopierer) halten die Herkunft fest
(`<Domain>/.omp-time/<Flow>`), die Ansicht „MXL-Flows“ zeigt sie. Abweichend von 3.1 sind die Werte `origin` (vom
Eingang übernommen), `pts` (neu aus dem Takt der eigenen Pipeline) und `clock`. Die Audio-Matrix meldet `origin`
(gleicher Index wie gelesen). **`pts` unterscheidet nicht**, ob der
Takt aus einer Quellzeit abgeleitet ist (`mapped`) oder aus der Ankunft. Nicht erfasst: Datenflüsse (der Aufrufer wählt den Index
selbst), Segue-Player, Niedriglatenz-Mischer.

**Messung** (`tools/sync-labels/origins.py`, Testbild mit Testton auf der Entwicklungsmaschine):

| Node | Bild | Ton |
|---|---|---|
| Normalizer (durchreichend), A/V-Delay, Playout-Puffer | übernommen | übernommen |
| Scaler, Switcher | übernommen | – |
| Audio-Delay | – | eigener Takt (bewusste Verschiebung) |
| Failover | – | eigener Takt (puffert und blendet zwischen Quellen, also zusammenführend; geprüft im Code) |
| Bildmischer, Multiviewer (custom), OGraf | eigener Takt (zusammenführend bzw. erzeugend) | – |
| Audiomischer | – | eigener Takt (zusammenführend) |

Nicht aussagekräftig: Audio-Split und Audio-Matrix (ohne Einrichtung keine Ausgänge).

**Eingänge von außen (nur aus dem Code, nicht gemessen):** 2110-, AES67-, WebRTC-, HLS-, Contribution-Eingang,
Capture-Karte, Player und Brücken hängen **keine Ursprungszeit** an ihre Puffer; ihre Etiketten entstehen aus dem
Takt der Pipeline. Ob dieser Takt die Quellzeit abbildet (etwa 2110 mit `ingest.labelSource=rtp`), ist je Node mit
echter Gegenstelle zu prüfen. Der TAMS-Reader und der Playout-Puffer setzen die Zeit selbst.

### 4.4 S4, erster Teil (2026-12-02)

`omp-avdelay` hat `setOutputDelay`: Bild und Ton behalten ihren Index und werden gemeinsam später bereitgestellt
(höchstens 10 s). Gemessen mit 25 Bildern: Bild −40 → −1040 ms, Ton −19 → −1022 ms, danach wieder zurück. Der
Orchestrator bevorzugt Rollen mit `delaysAudio` (A/V-Delay, Playout-Puffer) und warnt sonst in der Start-Vorschau.
**Offen:** getrennt laufende Tonwege (z. B. über den Audiomischer) werden nicht geplant; Daten werden nicht verzögert;
Scaler und Bildmischer verzögern weiterhin nur das Bild.

### 4.5 S3 gebaut (2026-12-02)

Die Leser von `omp-mediaio` (Bild, Ton) melden alle 2 s die kleinste Reserve (Leser-Latenz − Alter beim Lesen), die Zahl
der verspäteten und der verpassten Grains (`<Domain>/.omp-read/`); „MXL-Flows“ zeigt sie je Flow. **Grenzen:** kein Alarm
(nur Anzeige), kein Verlauf; direkte Kopierer und Nodes mit eigenem Leseweg melden nicht; Zustand der Zeitbasis (PTP)
wird nicht mit angezeigt; die Leser-Latenz regelt selbst nach, eine negative Reserve ist darum meist kurz sichtbar.

## 5. Schritte (Vorschlag, je einzeln abnehmbar)

| Nr. | Inhalt | Prüfung |
|---|---|---|
| S0 | `setOutputDelay`: Etikett behalten, Bereitstellung verzögern (samt §15.1 und Verbrauchern, die „jetzt“ lesen) | Etikett am Ausgang = Eingang, Ankunft um D später |
| S1 | Bestandsaufnahme: je Node Ein-/Ausgangsetikett messen (Marker-Signal, Kette aus 2–3 Stufen) | Tabelle „erhält / vergibt neu / verliert“ |
| S2 | Herkunft der Zeit (`source`/`mapped`/`arrival`) als Flow-Angabe und Anzeige | Test je Eintrittsart |
| S3 | Reserve und „zu spät“ je Verbraucher messen und anzeigen | künstliche Verzögerung löst Warnung aus |
| S4 | Latenzbudget auf Ton und Daten erweitern | Kette mit ungleich langen Pfaden, Versatz am Ende innerhalb eines Bildes |
| S5 | Zusammenführende Stufen wählen Eingänge nach Etikett | Messung A/B gegen heute; nur übernehmen, wenn nachweislich besser |
| S6 | Fristhaltender Austritt (2110, SDI-Karte) | **braucht echte PTP-Umgebung und Hardware** |

S0–S3 sind ohne neue Hardware machbar und sollten zuerst kommen: Ohne Messung ist jede Änderung an S4/S5 Vermutung.

## 6. Stand der gemeinsamen Normungsarbeit (nachgesehen 2026-12-02)

- Die Joint Task Force von EBU und AMWA (JT-DMF) hat eine Arbeitsgruppe **End-to-End Synchronisation** mit dem Ziel eines
  einheitlichen Zeit- und Synchronisationsmodells (<https://www.amwa.tv/jtdmf>). Die EBU-Gruppenseite führt sie als
  teilweise erledigt (<https://tech.ebu.ch/groups/dynamic-media-facility>). **Ein veröffentlichtes Ergebnisdokument
  haben wir nicht gefunden**; die Arbeitsunterlagen sind nicht öffentlich.
- Öffentlich und anwendbar ist **AMWA MS-04 „ID & Timing Model“** (<https://specs.amwa.tv/ms-04/latest/>, Status „AMWA
  Specification“), auf die auch das White Paper verweist: gemeinsamer Nullpunkt („Time Context“, z. B. PTP mit
  SMPTE-Epoche), Zeitwerte mit ausreichender Genauigkeit, Übertragung mit oder neben den Medien. Gelesen wurden bisher
  nur Überblick, Begriffe und die Zeit-Erläuterung, **nicht** die Praxisleitfäden (3.x).
- Folge für uns: Kein Regelwerk abwarten, aber nichts bauen, was einem gemeinsamen Zeitnullpunkt widerspricht, und die
  Begriffe an MS-04 ausrichten. Vor S4/S5 erneut nachsehen.

## 7. Offene Fragen

2. Welches `D` ist im Betrieb zulässig (Studio mit Intercom und Bildschirmen gegenüber Abwicklung)?
3. Verhalten bei Verspätung je Ausgang: halten, Schwarz oder Ersatzsignal?
4. Welche Angaben zur Signalisierung eines Link-Offsets aus SMPTE/VSF übernehmen wir? Das White Paper nennt die Arbeiten
   nur; die Texte sind **noch nicht gelesen** und müssen vor einer Festlegung vorliegen.
