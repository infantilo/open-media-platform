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

Hinweis: §15.1 beschreibt den Ausgleich heute als „Ausgangs-Grain = Eingangs-Grain + D“ (`setOutputDelay`), also als
Änderung des Index. Die Trennung oben (Latenzausgleich ändert das Etikett nicht) weicht davon ab und **muss vor jedem
Bau entschieden werden** (Frage 1).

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

## 5. Schritte (Vorschlag, je einzeln abnehmbar)

| Nr. | Inhalt | Prüfung |
|---|---|---|
| S1 | Bestandsaufnahme: je Node Ein-/Ausgangsetikett messen (Marker-Signal, Kette aus 2–3 Stufen) | Tabelle „erhält / vergibt neu / verliert“ |
| S2 | Herkunft der Zeit (`source`/`mapped`/`arrival`) als Flow-Angabe und Anzeige | Test je Eintrittsart |
| S3 | Reserve und „zu spät“ je Verbraucher messen und anzeigen | künstliche Verzögerung löst Warnung aus |
| S4 | Latenzbudget auf Ton und Daten erweitern | Kette mit ungleich langen Pfaden, Versatz am Ende innerhalb eines Bildes |
| S5 | Zusammenführende Stufen wählen Eingänge nach Etikett | Messung A/B gegen heute; nur übernehmen, wenn nachweislich besser |
| S6 | Fristhaltender Austritt (2110, SDI-Karte) | **braucht echte PTP-Umgebung und Hardware** |

S1–S3 sind ohne neue Hardware machbar und sollten zuerst kommen: Ohne Messung ist jede Änderung an S4/S5 Vermutung.

## 6. Offene Fragen

1. Latenzausgleich: Etikett behalten (Vorschlag 3.2) oder wie heute um `D` weiterzählen? Berührt §15.1 und alle
   nach Etikett ausrichtenden Verbraucher.
2. Welches `D` ist im Betrieb zulässig (Studio mit Intercom und Bildschirmen gegenüber Abwicklung)?
3. Verhalten bei Verspätung je Ausgang: halten, Schwarz oder Ersatzsignal?
4. Welche Angaben zur Signalisierung eines Link-Offsets aus SMPTE/VSF übernehmen wir? Das White Paper nennt die Arbeiten
   nur; die Texte sind **noch nicht gelesen** und müssen vor einer Festlegung vorliegen.
