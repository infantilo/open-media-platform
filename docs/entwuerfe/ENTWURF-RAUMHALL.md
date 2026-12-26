# Entwurf: Raumhall und Raumsimulation (`omp-audio-reverb`)

Stand: 2026-12-26 · Status: **R1–R5 umgesetzt, begrenzt auf Mono bis 5.1** (UMSETZUNG.md Kapitel 130; dort stehen Messwerte und Offenes). Der Text
unten ist der ursprüngliche Entwurf; 7.1 und Höhenkanäle sind nicht gebaut. Kennzeichnung: **[Code]** im Quelltext gelesen · **[Quelle]** an der
Primärquelle gelesen (§13) · **[abgeleitet]** gerechnet oder geschlossen · **[offen]** nicht geprüft.

## 1. Ergebnis

- **Ein Rechenkern: partitionierte Faltung im Frequenzbereich**, als Matrix `Eingangskanal → Ausgangskanal`. Damit sind Mono, Stereo, True Stereo,
  5.1, 7.1 und Höhenkanäle derselbe Fall mit verschieden vielen Pfaden.
- **Zwei Herkünfte der Impulsantwort (IR):** eine hochgeladene Datei oder eine vom Node **gerechnete** (Quaderraum mit Spiegelquellen für die
  frühen Reflexionen, danach frequenzabhängig abklingendes Rauschen). „Raumsimulation“ ist also ein IR-Erzeuger, kein zweiter Echtzeitweg.
- **Keine fremden IRs im Paket.** Die Werksräume werden selbst gerechnet. Damit gibt es keine Lizenzfrage und nichts herunterzuladen.
- **Zeit:** Der Ausgang trägt den Index des Eingangs. Der Inhalt wird nicht verschoben, er liegt nur rund 20 ms plus Rechenzeit später bereit.
- **Einsatz:** Insert hinter dem Mischer oder paralleler Hallweg direkt aus der Quelle, beides zeitrichtig. Ein klassischer Aux-Send/Return
  über den Tonmischer geht auch, bekommt aber **zwangsläufig die Vorhaltezeit D des Mischers als zusätzliches Predelay** (§6.3).

## 2. Verfahren im Vergleich

| Verfahren | Klang | Echtzeitlast | Bewertung |
|---|---|---|---|
| Direkte Faltung im Zeitbereich | exakt | 3 s IR = 144 000 Multiplikationen je Sample und Pfad | ausgeschlossen |
| **Gleichmäßig partitionierte Faltung** (Overlap-Save, Partition = Block) | exakt | rund 14,4 Mio. komplexe Multiplikationen/s je Pfad bei 3 s (§8) | **gewählt**: gleichmäßige Last, keine Zusatzlatenz über den Block hinaus, einfach zu prüfen |
| Ungleichmäßig partitioniert (kleiner Kopf, großer Schwanz) | exakt | deutlich weniger bei langen IRs | erst nötig bei Blöcken unter 5 ms oder sehr vielen Pfaden; Lastspitzen brauchen einen zweiten Thread. **Option, Stufe R8** |
| Rückgekoppeltes Verzögerungsnetz (FDN) | gut, aber kein bestimmter Raum | sehr klein | Vorteil: Nachhallzeit stufenlos im Betrieb, Freeze. Kein echter Raum, viel Hörabstimmung. **Nicht in der ersten Fassung** |
| **Spiegelquellen im Quaderraum + statistischer Nachhall** | plausibel, einstellbar | einmalig beim Ändern, danach wie Faltung | **gewählt als IR-Erzeuger** |
| Strahlverfolgung mit Raumgeometrie | am genauesten für beliebige Räume | offline hoch | braucht 3D-Modelle und Materialdaten, die niemand pflegt. Nicht vorgesehen |
| Ambisonics (Raum als Kugelfunktionen, danach Dekodierung) | dreht und passt auf jedes Lautsprecherlayout | Pfade = (N+1)², dazu Dekoder | sinnvoll beim **Import** räumlicher Messungen: offline auf das Ziel-Layout dekodieren. Kein Ambisonics auf den Tonwegen der Plattform. Option R7 |
| SOFA-Dateien (AES69) | Austauschformat, kein Verfahren | – | als Import interessant, siehe §5.4. Option R7 |
| Neuronale Verfahren (Hall schätzen oder erzeugen) | Forschung | hoch oder nur offline | keine hier belegte Reife für den Sendebetrieb, schwer abnehmbar. Verworfen |

**Warum ein Kern für alles:** Die Raumsimulation liefert wie jede Datei eine IR. Umschalten, Automation, Zeitverhalten, Tests und Last sind
damit für beide Fälle gleich. Die Schwäche ist, dass eine Änderung der Raumgröße eine neue IR rechnet und überblendet; ein fließender
Reglerzug an der Nachhallzeit ist damit nicht möglich. Wird das gebraucht, ist FDN die richtige Ergänzung.

## 3. Aufbau

```
MXL-Eingang (float32, 48 kHz, 1–12 Kanäle)
   │ read_block(index, 480)
   ├────────────── trocken ──────────────────────────────┐
   └► Predelay ► Hoch-/Tiefpass ► FFT je Eingang          │
                                   │ Spektren-Ring        │
                    IR-Matrix  Σ über Pfade und Partitionen│
                                   │ IFFT je Ausgang      ▼
                                   └► Breite ► Wet ► Summe ► MXL-Ausgang (gleicher index)
```

| Baustein | Ort | Inhalt |
|---|---|---|
| Faltung, IR-Matrix, Überblendung, Raumrechner | neues Crate `nodes/omp-reverb-dsp` | reine Logik ohne GStreamer, MXL, HTTP; später im Tonmischer wiederverwendbar (R8) |
| Echtzeit-Rahmen „Index rein = Index raus“ | neu `nodes/omp-mediaio/src/rawproc.rs` | gemeinsam mit `omp-dialog-clarity` (ENTWURF-DIALOGVERSTAENDLICHKEIT.md) |
| Node | neu `nodes/omp-audio-reverb` | Parameter, IR-Verwaltung, IS-05, `/state`, Oberfläche |

Vorlagen: `nodes/omp-mediaio/src/rawmatrix.rs` (ein Thread, `read_block`/`open_block`, Wiederöffnen verwaister Leser, `TimeNote`,
`omp_portstat`), `nodes/omp-audio-matrix/src/main.rs` (Empfänger/Sender ohne GStreamer, `/state`), `nodes/omp-virtual-studio`
(Dateien hochladen). `omp-audio-delay` ist **keine** Vorlage für den Medienweg: Es stempelt neu.

### 3.1 Gemeinsamer Rahmen `rawproc.rs`

```rust
pub trait BlockProc: Send {
    /// Samples, um die der Inhalt des Ergebnisses hinter dem Eingangsblock liegt (Hall: 0).
    fn shift(&self) -> usize;
    /// inputs[port] = None, wenn der Port in diesem Block nichts geliefert hat. Planar, je Kanal genau BLOCK Samples.
    fn process(&mut self, inputs: &[Option<Vec<Vec<f32>>>], outputs: &mut [Vec<Vec<f32>>]);
    /// Nach einem Sprung der Zeitachse: Zustände leeren.
    fn reset(&mut self);
}
```

(Die Puffer in der Umsetzung einmal anlegen und wiederverwenden; die Signatur zeigt nur die Aufteilung.)

Regeln für den Rahmen:

1. Block 480 Samples (10 ms), Etikett immer `Block-Anfang`, Zugriff nur über `mxlsamples::ReadBlock`/`WriteBlock` (das SDK adressiert Blöcke über ihr
   Ende **[Code]**).
2. Geschrieben wird an `index − shift()`. So trägt jedes Sample am Ausgang die Entstehungszeit des Samples, aus dem es entstand.
3. **Anpassender Spielraum statt fester `MARGIN_BLOCKS`.** `rawmatrix` liest fest einen Block hinter „jetzt“ und wartet 4 ms **[Code]**. Kommt der
   Eingang selbst aus einem verarbeitenden Node, ist er dann oft noch nicht da, und die Matrix gibt Stille aus **[abgeleitet]**. Der neue Rahmen
   beginnt mit 1 Block, wächst auf den gemessenen Rückstand des langsamsten **verbundenen und liefernden** Eingangs plus 1 Block und sinkt nur beim
   Neuverbinden. Wachsen verändert keinen Index, es entsteht kein Sprung im Ton; nur nachfolgende Leser brauchen mehr Vorhalt.
   Obergrenze 500 ms, darüber gilt der Eingang als ausgefallen. **Achtung Ringpuffer:** Der MXL-Ring hält in der Vorgabe nur 200 ms
   (`OMP_MXL_HISTORY_MS`). Jeder Eingang wird deshalb sofort nach Ankunft in einen eigenen, nach Index geordneten Puffer geholt; gewartet wird dort,
   nicht im MXL-Ring. Sonst wären die Daten des schnellen Eingangs überschrieben, bis der langsame da ist.
4. Eingang ohne Daten: `None`; der Hall klingt aus, statt abzureißen. Der Ausgang läuft weiter.
5. Zeitsprung (Rückstand über 1 s oder Uhrkorrektur): Index neu setzen, `reset()`, Zähler `timeJumps`.
6. Im Echtzeitteil keine Speicheranforderung, keine Sperre, auf die gewartet wird. Neue IRs und Parameter kommen fertig vorbereitet über einen Kanal.
7. FTZ/DAZ im Thread setzen (x86) bzw. Flush-to-zero (ARM): Ausklingende Schwänze laufen sonst in denormale Zahlen, die sehr langsam rechnen.
8. `omp_portstat::register_work("reverb", 10.0)` je Block bedienen, damit Überlast an der Kachel erscheint.

## 4. Kanäle und Matrix-Faltung

Ein **Pfad** ist `{in, out, ir_kanal, gain}`. Die Eingangsspektren werden einmal je Eingang gerechnet, die Rücktransformation einmal je Ausgang.

| Betriebsart | Pfade | IR-Datei |
|---|---|---|
| Mono → Mono | 1 | 1 Kanal |
| Mono → Stereo | 2 | 2 Kanäle |
| Stereo parallel | 2 (L→L, R→R) | 1 oder 2 Kanäle |
| **True Stereo** | 4 (LL, LR, RL, RR) | 4 Kanäle; Reihenfolge ist nicht genormt, darum wählbar, Vorgabe `LL, LR, RL, RR` |
| Mono/Stereo → 5.1, 7.1, 5.1.4, 7.1.4 | (1 oder 2) × (Kanäle ohne LFE) | n bzw. 2·n Kanäle |
| 5.1 → 5.1 diagonal | 5 | 5 oder 6 Kanäle |
| volle Matrix | beliebig bis zur Grenze aus §8 | über Zuordnung in der Begleitdatei |

- **Layouts:** 5.1 = System B (0+5+0), 5.1.4 = D (4+5+0), 7.1 = I (0+7+0), 7.1.4 = J (4+7+0), Winkel nach ITU-R BS.2051-3 **[Quelle]**.
- **LFE** wird nicht verhallt und trocken durchgereicht. `lfe.reverb` ist bewusst kein Parameter.
- **Falle Kanalfolge:** BS.2051 führt 7.1 als `L R C LFE Lss Rss Lrs Rrs`. Der Tonmischer nutzt die Kanalmaske `0x63f` **[Code]**, deren Bitfolge die
  hinteren Kanäle **vor** die seitlichen stellt. Zugeordnet wird deshalb nach dem Kanalsymbol (`channels[].symbol` der IS-04-Source bzw. Tag
  `urn:x-omp:tag:channels/v1.0`), erst danach nach Position. Ohne Symbol gilt die Bitfolge des Mischers, und die Oberfläche zeigt die angenommene Zuordnung.
- **Grenze des Tonmischers:** Ein mehrkanaliger Eingang wird für den normalen Kanalzug auf Stereo gefaltet; der Mehrkanalweg umgeht die Kanalbearbeitung
  **[Code]**. Ein 5.1-Hallrückweg über den Mischer ist deshalb zuerst zu prüfen (R6). Sicher ist der Insert hinter dem 5.1-Bus.

## 5. Impulsantworten

### 5.1 Gerechnete Räume (Werksausstattung)

Eingaben: Länge, Breite, Höhe (2–100 m), Nachhallzeit in 8 Oktavbändern (63 Hz–8 kHz) oder drei Regler (tief/mittel/hoch), Abstand zur Quelle,
Frühanteil, Saatwert. Ablauf:

1. **Frühe Reflexionen:** Spiegelquellen des Quaders bis zur Mischzeit, höchstens 80 ms. Pegel `1/r`, je Wandtreffer ein Dämpfungsfaktor je Band
   (aus der Nachhallzeit nach Sabine/Eyring rückgerechnet), gebrochene Verzögerung mit gefenstertem Sinc.
2. **Verteilung auf Lautsprecher** nach Einfallsrichtung mit leistungstreuer Gewichtung der nächstliegenden Lautsprecher.
3. **Später Hall:** je Ausgangskanal unabhängiges Gaußrauschen, in Bänder zerlegt, je Band mit eigener Hüllkurve, ab der Mischzeit weich eingeblendet.
   Unabhängiges Rauschen je Kanal ergibt die Umhüllung.
4. Direktschall wird **nicht** in die IR gerechnet; er ist der Dry-Weg.

Gleicher Saatwert und gleiche Eingaben ergeben dieselbe IR. Nach einem Neustart oder auf dem Reserve-Rechner klingt der Raum damit identisch.
Werksräume: Sprecherkabine, Studio, Konferenzraum, Theater, Konzertsaal, Kirche, Platte (nur später Hall, heller Verlauf), Halle.
Die Rechnung läuft in einem eigenen Thread mit niedriger Priorität; Ziel unter 1 s für 3 s × 11 Kanäle **[offen, zu messen]**.

### 5.2 Eigene Dateien

- **Formate:** WAV, PCM 16/24/32 Bit und float32, 1–24 Kanäle, 8–192 kHz. Kein FLAC, kein MP3 (Vorechos), kein RF64/BW64 in der ersten Fassung.
- **Grenzen:** 10 s Länge, 100 MB Datei; Längeres wird mit 50 ms Ausblendung gekürzt und gemeldet. Nicht endliche Werte und leere Dateien werden abgelehnt.
- **Aufbereitung beim Laden:** auf 48 kHz umrechnen, Vorlauf bis zum Einsatz abschneiden (abschaltbar: `trimOnset`), Ende unter −90 dB
  gegen das Maximum kürzen, Pegel so normieren, dass rosa Rauschen am Eingang am Hallausgang dieselbe K-bewertete Energie hat. Gemeinsamer
  Faktor für alle Kanäle, sonst kippt das Panorama.
- **Paare:** `name_L.wav`/`name_R.wav` werden beim Hochladen zu einer Begleitdatei zusammengefasst, nicht zu einer neuen Tondatei.
- **Speicherort:** Dateispeicher der Plattform, Unterordner `reverb-ir`, wie beim virtuellen Studio über `POST /api/v1/files/upload` (Rechte
  `files.upload`/`files.delete`). Dafür eine Regel in `orchestrator/internal/uiorigin/rules.go`. Der Node liest nur (`OMP_REVERB_IR_DIR`), keine Pfade aus
  Parametern: Eine IR wird über ihre ID gewählt, die ID darf nur `[a-z0-9-]` enthalten.

Begleitdatei `<id>.json`:

```json
{ "id": "kirche-nord", "name": "Kirche Nord", "files": ["kirche-nord.wav"], "layout": "true-stereo",
  "paths": [{"in": 0, "out": 0, "file": 0, "ch": 0}], "sha256": ["…"],
  "license": "CC-BY-4.0", "author": "…", "source": "https://…", "attribution": "…", "note": "" }
```

### 5.3 Lizenz der IRs

- Beim Hochladen ist `license` Pflicht: Auswahl „eigene Messung“, `CC0-1.0`, `CC-BY-4.0`, „gekauft, nur eigener Betrieb“, „unbekannt“. „Unbekannt“ und
  „gekauft“ werden bei Export und Paketbau ausgeschlossen; bei `CC-BY-*` sind Urheber und Quelle Pflicht.
- **Geprüfte offene Messungen** (Lizenzfeld des Archivs gelesen **[Quelle]**, Dateien nicht angehört, keine wird mitgeliefert):

| Sammlung | Lizenz | Eignung |
|---|---|---|
| Spatial Room Impulse Responses, Detmold (Zenodo 4116247) | CC BY 4.0 | Konzertsaal, Kammersaal, Theater; Mikrofon-Array und Kunstkopf, kein fertiges 5.1 |
| ChurchIR, Cremona (Zenodo 14901751) | CC BY 4.0 | Kirche; Kugelmikrofon 4. Ordnung und Rundummikrofon |
| Auditorium Arvedi (Zenodo 20098848) | CC BY 4.0 | Konzertsaal, 8 Kapseln, 48 kHz |
| 360° BRIR (Zenodo 2641166) | CC BY 4.0 | vor allem binaural, 6,5 GB |
| OperaRIR (Zenodo 8096639) | **CC BY-NC 4.0** | ausgeschlossen |
| RAVes, 5.0 (Zenodo 19809790) | **CC BY-NC-SA 4.0** | ausgeschlossen, obwohl das Format passen würde |

Brauchbar wären zuerst die Rundum- und Kunstkopfkanäle; Array-Aufnahmen müssen vorher in ein Lautsprecherlayout umgerechnet werden (R7).

### 5.4 SOFA

SOFA 2.1 entspricht AES69-2022 und normt für Räume `SingleRoomSRIR` und `SingleRoomMIMOSRIR` (Seite der SOFA-Konventionen gelesen **[Quelle]**; der
**Normtext AES69 selbst wurde nicht gelesen**). Die gefundenen Bibliotheken `libmysofa` (BSD-3-Klausel) und `sofar` (reines Rust, MIT/Apache-2.0)
beschreiben sich als Leser für Kopfübertragungsfunktionen; ob sie Raum-Konventionen lesen, ist **[offen]**. Deshalb kein SOFA im Node, sondern später ein
Umwandler nach WAV + Begleitdatei.

## 6. Zeitmodell

### 6.1 Verbindliche Regeln

1. Eingangsindex = Ausgangsindex, für Dry **und** Wet. Dry und Wet sind damit sample-genau zueinander, auch wenn der Wet-Weg in einem anderen Node
   entsteht.
2. Der Hall selbst ist kein Versatz. Predelay und Einsatzzeit sind gewollter Klang, keine Latenz, und werden nicht ausgeglichen.
3. Der Node meldet `TimeOrigin::Origin` an `TimeNote`, wie die Audio-Matrix.
4. Angegeben und gemessen wird die **Bereitstellung**: `Schreibzeitpunkt − Zeit des Block-Anfangs`.

| Anteil | Wert |
|---|---|
| Block füllen | 10 ms |
| Spielraum (1 Block, bei verspätetem Eingang mehr) | 10 ms |
| Rechnen | Ziel p99 unter 3 ms **[offen]** |
| **Summe ab Block-Anfang** | **rund 20–23 ms**; ein nachfolgender Leser mit 10-ms-Raster braucht 30 ms **[abgeleitet]** |

Deskriptor und Katalog: `latency.audio` min 480, max 960 Samples, `supports_delay_compensation: false`. Der Wert wird in R3 durch Messung ersetzt.

### 6.2 Zusammenspiel mit dem Latenzausgleich (Kap. 129)

- **Nicht in `syncMixerTypes` und nicht in `syncAlignTypes` eintragen.** Der Node wählt keine eigene Leselatenz für ein Bild-Ton-Paar und stempelt nicht neu;
  er gehört zu den reinen Durchreichern im Sinne des Kommentars in `syncdelay.go`.
- **Vor dem Mischer:** Der Kanal kommt später an, sein Etikett stimmt. Der Mischer gibt ihn bei `T0 + D` richtig aus, solange D reicht. Reicht es
  nicht, steigt `inputOverrunMs`, und `RunSyncKeeper` warnt nach drei Prüfungen. Genau das ist gewünscht; der Node braucht dafür nichts Eigenes.
- **Kein `setInputOffset` am Hallkanal.** Der Abzug ist für falsch gestempelte externe Geräte. Hier ist das Etikett richtig, ein Abzug würde es verfälschen.
- **Hinter dem Mischer:** Der Ausgangs-Node liest Bild und Ton mit gemeinsamer Latenz (`OMP_SYNC_ALIGN=1`) und wartet für beide. `syncOutputMs`
  sollte die zusätzliche Bereitstellung enthalten, damit die Latenz nicht erst im Betrieb wächst.
- **Ohne eingeschalteten Ausgleich** wählt jeder Mischereingang seine eigene Latenz. Dann sind trockener und verhallter Weg gegeneinander versetzt. Bei
  einem parallelen Hallweg mit Dry-Anteil ergibt das einen Kammfilter. Deshalb im parallelen Betrieb **nur Wet** ausgeben (Vorgabe der Betriebsart).

### 6.3 Einsatzarten

| Art | Verbindung | Zeit | Folgen |
|---|---|---|---|
| **A. Insert nach dem Mischer** | Mischer-Bus → Reverb (Dry + Wet) → Ausgang | Etikett des Busses bleibt | einfachster Fall, auch für 5.1; Hall liegt auf dem ganzen Bus. Stem-/Gruppenbus verwenden |
| **B. Paralleler Hallweg** | Quelle → Mischerkanal **und** Quelle → Reverb (nur Wet) → zweiter Mischerkanal | beide Kanäle tragen `T0`, bei gemeinsamem D sample-genau | Fader und Mute des Quellkanals wirken nicht auf den Hall: beide Kanäle in eine Gruppe legen. **Empfohlen für Sprache/Gesang** |
| **C. Aux-Send/Return** | Kanäle → Aux-Bus → Reverb (nur Wet) → Mischerkanal | der Aux-Bus trägt bereits `T0 + D`, der Rückweg wird bei `T0 + 2·D` gemischt | gewohnte Bedienung, aber D wirkt als Predelay: bei 30 ms unauffällig, bei 80 ms deutlich, bei 200 ms unbrauchbar |
| **D. Im Mischer selbst** | Aux-Bus rechnet mit `omp-reverb-dsp` | keine Schleife über MXL | beseitigt den Nachteil von C; Eingriff in den Tonmischer, eigener Auftrag (R8) |

C lässt sich nicht wegrechnen: Der Aux-Ausgang existiert erst zur Zeit `T0 + D`. Die Oberfläche zeigt deshalb „wirksames Predelay = eingestellt + D“, sobald
der Eingang ein Mischer-Aux ist. Der Rückkanal darf nicht wieder auf denselben Aux-Bus gehen (Rückkopplung): Hinweis in Handbuch und Oberfläche.

## 7. Node-Schnittstelle

**Empfänger** `Eingang` (MXL, `audio/float32`, 48 kHz, 1–12 Kanäle). **Sender** `Ausgang`; Kanalzahl aus `layout.out`. Ändert sie sich, entsteht wie bei der
Audio-Matrix ein neuer Flow mit neuer ID, der Sender behält seine ID. Eine andere Abtastrate wird mit Klartext abgelehnt, nicht still umgerechnet.

| Parameter | Typ, Bereich | Vorgabe | Bedeutung |
|---|---|---|---|
| `mode` | `insert` \| `send` | `insert` | `send` = nur Wet; `dryDb` wird ignoriert |
| `wetDb` | −90…+12 dB | −12 | Hallanteil |
| `dryDb` | −90…+6 dB | 0 | Direktanteil; bei genau 0 dB und Wet −90 bitgleich |
| `predelayMs` | 0…250 ms | 0 | nur Wet |
| `lowCutHz` / `highCutHz` | 20…1000 / 1000…20000 Hz | 80 / 12000 | im Hallweg |
| `width` | 0…150 % | 100 | nur bei Stereo-Ausgang, M/S im Hallweg |
| `source` | `room` \| `file` | `room` | Herkunft der IR |
| `ir` | Zeichenkette (ID) | `studio` | Raum- oder Datei-ID |
| `room.config` | JSON-Text | – | Eingaben aus §5.1 |
| `layout.in` / `layout.out` | `mono, stereo, 5.1, 7.1, 5.1.4, 7.1.4` | `stereo` | |
| `irLengthS` | 0,1…10 s | 10 | kürzt die geladene IR, senkt die Last |
| `bypass` | bool | false | Eingang direkt, 20 ms überblendet; im Modus `send` Stille |
| nur lesen: `irList`, `irInfo`, `state`, `flowing`, `latencyMs`, `marginMs`, `loadPercent`, `paths`, `inputLevelDb`, `outputLevelDb`, `overs`, `timeJumps`, `timeOrigin`, `lastError` | | | `state`: `ready`, `loading`, `noInput`, `error` |

**Methoden:** `loadIr(id, fadeMs)`, `applyRoom(json, fadeMs)`, `savePreset(name)`, `recallPreset(name, fadeMs, atTai)`, `deletePreset(name)`,
`setBypass(on)`. `atTai` in ns wie `takeAt` der Mischer; ein vergangener Zeitpunkt wirkt sofort.

**Prüfung:** Alle Werte beim Setzen prüfen, abgelehnte mit `SetError::Rejected(Grund)` (Kap. 126). Jeder Parameter des Deskriptors liefert einen Wert aus `get`.
**Zustand:** `GET/POST /state` mit Parametern, Presets, Empfänger-/Sender-IDs; Sender-IDs wie in `omp-audio-matrix` (`enc_id`/`dec_id`) kodieren.
Fehlt eine IR nach dem Wiederherstellen, läuft der Node trocken weiter und meldet `state=error`, **nie Stille** im Insert.
**`media_ready`:** erst wenn Daten geschrieben wurden.

### 7.1 Automation und Umschalten

- Pegel, Filter und Breite: Rampe 20 ms, je Sample interpoliert.
- Neue IR: Der alte Rechner bekommt keinen Eingang mehr und **klingt aus**, der neue beginnt mit dem laufenden Eingang (`fadeMs=0` = Ausklingen lassen). Mit
  `fadeMs>0` wird überblendet. In dieser Zeit laufen zwei Rechner; das ist in der Lastgrenze enthalten. Höchstens zwei gleichzeitig, eine dritte Anforderung wartet.
- Presets sind über Orchestrator-Proxy, Prozesse, Playout-Ereignisse und Szenen aufrufbar, weil es normale Methoden sind.

## 8. Rechenlast

Je Pfad: `Partitionen × 481 Frequenzen × 100 Blöcke/s`. 3 s IR = 300 Partitionen = **14,4 Mio.** komplexe Multiplikationen/s und 1,15 MB Spektren.

| Fall (3 s) | Pfade | Mio. kompl. Mult./s | IR-Speicher | Erwartung auf dem Entwicklungsrechner **[abgeleitet, nicht gemessen]** |
|---|---|---|---|---|
| Stereo parallel | 2 | 29 | 2,3 MB | unter 2 % eines Kerns |
| True Stereo | 4 | 58 | 4,6 MB | 2–4 % |
| Stereo → 7.1.4 | 22 | 317 | 25 MB | 10–25 %, durch den Speicherzugriff begrenzt |
| 7.1.4 volle Matrix | 121 | 1746 | 140 MB | über der Grenze, wird abgelehnt |

**Grenze:** `Pfade × Partitionen ≤ 9600` (32 Pfade bei 3 s), einstellbar über `OMP_REVERB_MAX_WORK`. Darüber lehnt der Node mit Vorschlag ab („IR auf
2,1 s kürzen“). Ziel: p99 der Blockzeit unter 3 ms, auch beim Überblenden unter 5 ms. Gemessen wird kurz, mit einer Instanz und `nice`.

## 9. Fremdbibliotheken

Projektlizenz ist Apache-2.0 (`LICENSE` gelesen); erlaubte Lizenzen stehen in `nodes/deny.toml`.

| Crate | Stand | Lizenz (crates.io, LICENSE im Repo) | Zweck, Begründung (Minimal-Dependency-Regel) |
|---|---|---|---|
| `realfft` (zieht `rustfft`) | 3.5.1 / 6.4.1 | MIT / MIT oder Apache-2.0 | schnelle FFT; selbst schreiben lohnt nicht. 960 = 2⁶·3·5 geht ohne Auffüllen |
| `hound` | 3.5.1 | Apache-2.0 | WAV lesen; seit 2023 keine neue Fassung, aber klein und reicht |
| `rubato` | 5.1.1 | MIT oder Apache-2.0 | Umrechnung beim Laden; verlangt Rust 1.87. Alternative: rund 40 Zeilen gefensterter Sinc, weil nicht zeitkritisch. **Empfehlung: selbst schreiben**, dann entfällt das Crate |

Geprüft, nicht gewählt: `fft-convolver` 0.4.0 (MIT) teilt die Eingangsspektren nicht über mehrere Ausgänge, genau das spart hier. Die transitiven Lizenzen prüft
`cargo deny check licenses` beim Einbau. `THIRD-PARTY-NOTICES.md` und `docs/LIZENZ-INVENTAR.md` ergänzen.

## 10. Bedienoberfläche

Quelle `ui/modules/reverb/panel.ts`, gebaut nach `nodes/omp-audio-reverb/ui/bundle.js` (Zeile im `Makefile` neben der Audio-Matrix). Eckig und matt, Bausteine
aus `ui/kit` (`omp-fader`, `omp-knob`, `omp-meter`, `omp-toast`, `omp-confirm`), Texte de/en, Eingabeprüfung über `min`/`max` und `setRule`. Keine
JS-Dialoge, kein `crypto.randomUUID` ohne Ersatz (Betrieb über http).

1. **Kopf:** Eingang, Status, Bereitstellung in ms, Last, Bypass.
2. **Raum:** Liste mit Suche (Werksräume, eigene Dateien, Lizenzkennzeichen), Vorschau der Hüllkurve, Nachhallzeit je Band.
3. **Klang:** Wet, Dry, Predelay, Filter, Breite. Im Modus `send` ist Dry ausgegraut mit Begründung.
4. **Raum rechnen:** Maße, Nachhall, Abstand; „Anwenden“ mit ausdrücklichem Speichern, kein Senden je Reglerzug.
5. **Dateien:** Hochladen mit Pflichtfeldern der Lizenz, Kanalzuordnung als Tabelle, Löschen über Dialog.
6. **Einsatz:** Auswahl Insert / paralleler Hallweg / Aux mit je einem Satz aus §6.3 und dem wirksamen Predelay.

Stream Deck: Bypass, Preset 1–8, Drehregler Wet. Meldungen sprechen von „Raum“ und „Hallanteil“, nicht von Pfaden und Partitionen.

## 11. Katalogeintrag (`deploy/catalog.json`)

```json
{
  "type": "omp-audio-reverb", "label": "Reverb / Room", "runner": "process",
  "command": ["../nodes/target/release/omp-audio-reverb"], "env": {}, "mediaKind": "audio",
  "provides": [{"type": "reverb", "profiles": {"convolution": 1, "room": 1}}],
  "description": "Raumhall aus gerechneten Räumen oder eigenen Impulsantworten, Mono bis 7.1.4 und True Stereo. Als Insert hinter einem Mischer-Bus oder als paralleler Hallweg. Der Ursprungs-Zeitstempel bleibt erhalten.",
  "expectedResources": "gering bei Stereo, mäßig bei Mehrkanal; wächst mit Halllänge und Kanalzahl",
  "latency": {"audio": {"minLatencyFrames": 480, "maxLatencyFrames": 960}},
  "i18n": {"en": {"label": "Reverb / room", "description": "Room reverb from computed rooms or your own impulse responses, mono to 7.1.4 and true stereo. Use it as an insert after a mixer bus or as a parallel reverb path. The origin timestamp is preserved.", "expectedResources": "low for stereo, moderate for multichannel; grows with reverb length and channel count"}}
}
```

`provides` nur setzen, wenn `orchestrator/internal/slots/defs.go` einen Platz `reverb` bekommt; sonst weglassen (Test `catalog_provides_test.go` ansehen).
Startoptionen in `deploy/node-options.json`: `OMP_REVERB_LAYOUT_IN`, `OMP_REVERB_LAYOUT_OUT`, `OMP_REVERB_MODE`, `OMP_REVERB_MAX_WORK`.

## 12. Umsetzungsschritte

Je Schritt eine Sitzung, Regeln aus UMSETZUNG.md §0. Größe: S = wenige Stellen, M = ein Baustein, L = mehrere Teile. Tests nur mit `-p`, gedrosselt.

| Schritt | Inhalt | Größe | Fertig, wenn |
|---|---|---|---|
| **R1 Faltung** | Crate `omp-reverb-dsp`: Matrix-Faltung, Überblendung, FTZ | M | Vergleich mit direkter Faltung (Zufalls-IR 1, 479, 480, 481, 4800 Samples, 1–4 Pfade): Abweichung unter −110 dB; Dirac = Eingang an derselben Stelle; Test mit zählendem Allokator: keine Anforderung in `process`; Umschalten auf Sinus ohne Sprung |
| **R2 Raum und Dateien** | IR-Rechner, WAV-Lader, Umrechnung, Normierung, Begleitdatei | M | Nachhallzeit je Band aus der Schröder-Rückwärtsintegration innerhalb ±10 % der Vorgabe; gleicher Saatwert = gleiche Bytes; 44,1 kHz-IR landet bei 48 kHz auf richtiger Zeit (±1 Sample); kaputte, leere, zu lange Dateien und fremde Pfade abgelehnt |
| **R3 Rahmen** | `omp-mediaio/src/rawproc.rs`, anpassender Spielraum, Portzähler | L | Live-Test nach Muster `rawmatrix` (eigene Domain, `#[ignore]`): Impuls bei Index n erscheint bei n; mit `shift=1440` ebenfalls bei n; Eingang mit 70 ms und mit 300 ms Rückstand neben einem sofort eintreffenden: beide vollständig, keine Stille; Ausfall und Neustart der Quelle überstanden; Bereitstellung als p50/p99 gemessen und in §6.1 eingetragen |
| **R4 Node** | Parameter, IS-05, `/state`, Presets, Alarme, Katalog, Startoptionen | L | `make contract` PASS; Neustart über den Workflow stellt Raum, Presets und Verbindungen wieder her; jeder falsche Wert ergibt 400 mit Grund; ohne IR bleibt der Insert trocken hörbar |
| **R5 Oberfläche** | Panel, Dateien, Handbücher de/en, Stream Deck | M | im Browser über **http und fremde Adresse** mit echter Maus geprüft; keine Layoutsprünge; Hochladen, Umschalten, Löschen; beide Sprachen |
| **R6 Betrieb** | Einsatzarten A, B, C mit Latenzausgleich, Last | M | A: Markerbild gegen Ton vor/nach dem Insert unverändert (±1 Sample am Index). B: trockener Weg und Reverb mit Dirac-IR im Mischer gegenphasig: Auslöschung besser als 60 dB bei gleichem festem D. C: gemessenes Predelay = Vorgabe + D. D zu klein → Warnung erscheint. Last je Fall aus §8, 60 s ohne Aussetzer |
| **R7 Import (Option)** | SOFA/Ambisonics offline nach WAV + Begleitdatei | M | eine CC-BY-Messung mit Nennung umgewandelt; Nachhallzeit vor und nach der Umwandlung gleich (±5 %) |
| **R8 Ausbau (Option)** | Hall im Tonmischer-Aux (Art D), ungleichmäßige Partitionen, FDN | L | eigener Auftrag |

R1 und R2 sind ohne laufenden Stack prüfbar. R3 ist Voraussetzung für `omp-dialog-clarity`.
Nach R6: UMSETZUNG-Kapitel, `ARCHITECTURE.md`, Handbuch §9, Benutzerhandbuch, `docs/decisions.md`, DOKU-INDEX.

**Folgearbeit außerhalb dieses Nodes:** `rawmatrix` braucht denselben anpassenden Spielraum, sonst kann eine Audio-Matrix **hinter** Reverb oder Dialog-Node Stille
liefern (§3.1 Punkt 3). Erst mit einem Test belegen, dann beheben. `omp-lowlat-mixer` liest nach Ankunft statt nach Index und eignet sich nicht für
Weg B.

## 13. Risiken und Quellen

| Risiko | Gegenmaßnahme |
|---|---|
| Speicherzugriff statt Rechnen begrenzt viele Pfade | Grenze aus §8, Messung in R6, danach R8 |
| Gerechnete Räume klingen künstlich (Flatterecho, metallisch) | Hörabnahme durch den Nutzer nach R2 als Haltepunkt, bevor Oberfläche gebaut wird; ungleiche Raummaße, leicht verwürfelte Spiegelquellen |
| Aux-Weg wird trotz D benutzt und als Fehler gemeldet | Anzeige des wirksamen Predelays, Handbuch |
| Hallfahne beim Schnitt auf stumme Szene | gewolltes Verhalten; `bypass` mit kurzer Blende für harten Schluss |
| Fremde IR ohne Rechte im Paket | Pflichtfeld Lizenz, Ausschluss beim Paketbau |
| Etikett stimmt, Bereitstellung wächst mit jedem Node in Reihe | Anzeige `latencyMs`; D und `syncOutputMs` einplanen |

**Gelesen:** ITU-R BS.2051-3 (05/2022), Layout-Tabellen: <https://www.itu.int/rec/R-REC-BS.2051/en> · SOFA-Konventionen:
<https://www.sofaconventions.org/mediawiki/index.php/SOFA_conventions> · Lizenzdateien von `realfft`, `rustfft` (nur crates.io), `hound`, `rubato`, `libmysofa`,
`fft-convolver` (nur crates.io) · Zenodo-Einträge aus §5.3 · Projektcode: `rawmatrix.rs`, `mxlsamples.rs`, `syncdelay.go`, Tonmischer-Pipeline.
**Nicht gelesen:** AES69-2022, ISO 3382 (Messung der Nachhallzeit), ITU-R BS.775. Spiegelquellen, Sabine/Eyring und
Schröder-Integration sind Lehrbuchverfahren; hier ohne Normbezug verwendet, Originalarbeiten nicht nachgelesen.

## 14. Entscheidungen für den Nutzer

1. **Einsatz:** Reichen Insert und paralleler Hallweg, oder soll der Hall von Anfang an in den Aux-Bus des Tonmischers (Art D)?
   *Empfehlung:* eigener Node zuerst; der Kern ist so gebaut, dass D später ohne Neubau geht.
2. **Raumsimulation:** Genügen gerechnete Quaderräume? *Empfehlung:* ja, mit Hörabnahme nach R2.
3. **IRs mitliefern?** *Empfehlung:* nur gerechnete. CC-BY-Messungen allenfalls als Ladeskript mit Quellenangabe.
4. **Mehrkanal:** Wird 5.1.4/7.1.4 wirklich gebraucht? *Empfehlung:* im Kern vorsehen (kostet nichts), in Abnahme und Oberfläche erst Stereo und 5.1.
5. **Nachhallzeit stufenlos im Betrieb?** Nur dann lohnt ein FDN (R8).
