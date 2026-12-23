# Virtuelles Studio ohne Grafikkarte (`omp-virtual-studio`)

Stand: 2026-12-23 (Nutzerauftrag). Kamera vor Farbwand oder ohne Wand, Hintergrund mit Parallaxe, nur CPU. Abschnitte 1–6 sind umgesetzt,
Abschnitt 8 nennt, was fehlt. Bedienung: Benutzerhandbuch 10c-7, Betrieb: Handbuch §9.

## 1. Ergebnis

- **Mit Farbwand** geht es gut und billig: 1080p25 kostet rund ein Fünftel eines Kerns, 1080p50 zwei Fünftel (stehende Kamera, voller Takt).
- **Ohne Wand** geht es auf einem Kern bis 1080p50, in der Güte einer Videokonferenz: gut für Moderation, schwächer bei Haaren, schnellen
  Händen und Gegenständen. Wer eine Wand hat, soll sie benutzen.
- **Studio aus Bildebenen** statt 3D: Hintergrund, Kulisse und Vordergrund mit eigener Tiefe. Das ergibt richtige Parallaxe, aber keine Drehung
  um Gegenstände.

## 2. Verglichene Wege

| Aufgabe | Weg | Bewertung |
|---|---|---|
| Stanzen | GStreamer-Elemente (`alpha`, `compositor`) | Umwandlung v210 → AYUV → v210 für jede Ebene, harte Kanten, kein Herausrechnen der Stanzfarbe. Verworfen |
| | **eigener Kern direkt auf v210** | 10 Bit bleiben, ein Durchgang je Zeile, AVX2. **Gewählt** |
| Personen | Netz PP-HumanSeg (192×192, 6 MB, Apache-2.0) mit allgemeiner Laufzeitbibliothek | gemessen 73 ms (Median) je Bild auf einem Kern, zu langsam |
| | **Selfie-Segmenter** (256×144, 250 KB, 33 Mio. Multiplikationen, Apache-2.0) | Netz samt Kantenfilter rund 10–12 ms. **Gewählt** |
| Laufzeit | `tract` 0.23 | kennt eine Schicht der Originaldatei nicht, die ONNX-Fassung scheiterte in der Analyse; +36 MB Programm |
| | **eigener kleiner Rechner** (`tflite.rs`, elf Schichtarten) | liest die Originaldatei, keine Abhängigkeit; andere Netze lehnt er mit Meldung ab. **Gewählt** |
| Studio | 3D-Szene mit Software-Rasterizer | mehrere Kerne für ein ansehnliches Bild; Inhalte müssten modelliert werden. Verworfen |
| | nur ein verschobenes Hintergrundbild | billig, wirkt aber flach |
| | **Ebenen mit Tiefe und Bodenlinie** | fast so billig, echte Parallaxe. **Gewählt** |

## 3. Bildweg

1. **Matte** in halber Breite und Höhe (`matte.quality=full`: alle Zeilen).
   - *Farbwand:* Die Farbebene wird so gedreht, dass die Stanzfarbe auf einer Achse liegt. Der Stanzanteil ist das, was übrig bleibt, wenn man
     alles abzieht, was auch zu einer anderen Farbe gehören kann. Er verläuft stetig: Haare und Bewegungsunschärfe bleiben halbdurchsichtig.
   - *Ohne Wand:* Das Netz rechnet mit 256×144; ein geführter Filter (He, Sun, Tang 2010) zieht die grobe Maske an die Bildkanten. Kleine
     Änderungen werden zeitlich geglättet, große nicht.
2. **Zusammensetzen** subtraktiv: `Bild − Anteil · Stanzfarbe + Anteil · Hintergrund`. Die Wandfarbe in halbdurchsichtigen Kanten verschwindet, statt
   durchzuscheinen. Ohne Wand ist die Raumfarbe unbekannt, dort wird überblendet und die Kante etwas nach innen gezogen.
3. **Farbstich:** Überschuss der Stanzfarbe wird entfernt, mit größerem Farbwinkel als die Stanze (Grün auf braunem Haar ist Oliv). Kräftiges
   Gelb verliert dabei etwas Farbe; `key.spill` und `key.spillRange` stellen das ein.
4. **Schatten** auf der Wand dunkeln den Hintergrund ab (`key.shadow`).
5. **Ungleiches Licht:** Die Aufnahme der leeren Wand hält Helligkeit und Sättigung in einem Raster von 32×18 Feldern fest.
6. **Vordergrund** liegt über der Person.

## 4. Parallaxe

Jede Ebene hat eine Tiefe `t` (0 = bei der Person, 1 = sehr weit weg, negativ = davor) und verschiebt sich bei einer seitlichen Fahrt um `Weg · t`. Unter
der Bodenlinie fällt `t` bis zu den Füßen auf 0; auf ebenem Boden ist das die genaue Perspektive. Steht die Kamera, kommt der fertige
Hintergrund aus dem Speicher.

| Quelle der Bewegung | Stand |
|---|---|
| Bedienung (weich nachgeführt), langsames Pendeln | umgesetzt |
| Stand der Person im Bild (Schwerpunkt der Matte) | umgesetzt, kostet nichts zusätzlich |
| Lagedaten FreeD D1 über UDP (Schwenkköpfe, Sensoren) | umgesetzt, nur mit nachgebildeten Paketen geprüft |
| Node `omp-ptz` | **gekoppelt über VISCA:** das Studio verhält sich wie eine PTZ-Kamera (UDP), der Node steuert es ohne Änderung |

Bei gefahrener echter Kamera muss die Verzögerung der Lagedaten (`tracking.delayMs`) zum Bild passen. Von Hand, pendelnd oder der Person folgend gehört die
Kamera auf ein Stativ: Die Person selbst wird nie verschoben.

## 5. Latenz und Lippensynchronität

Der Node rechnet, sobald ein Bild vollständig in MXL liegt, und schreibt es unter **demselben Grain-Index**. Der Ton behält seinen Sample-Index. Der Zeitbezug
von Bild und Ton ändert sich dadurch nicht. Fertig ist das Bild im Median 17–30 ms nach Bildbeginn, unter Last bis rund 100 ms. Kommt das
Rechnen nicht nach, fallen ganze Bilder aus, statt dass die Verzögerung wächst.

## 6. Messwerte

Notebook-CPU von 2017 (i5-8250U, AVX2) in einer VM, neben laufendem OMP-Stack, ein Thread, `nice 19`.

**Rechenzeit je Bild bei voller Last** (`examples/pruefbild`, 150 Bilder, Median; Anteil eines Kerns daraus gerechnet):

| Fall | 720p | 25/s | 50/s | 1080p | 25/s | 50/s |
|---|---|---|---|---|---|---|
| Umgehen | 0,1 ms | 0 % | 1 % | 0,3 ms | 1 % | 2 % |
| Farbwand, Kamera steht | 3,3 ms | 8 % | 16 % | 7,6 ms | 19 % | 38 % |
| Farbwand, Matte in voller Auflösung | 3,7 ms | 9 % | 18 % | 8,7 ms | 22 % | 43 % |
| Farbwand, Kamera fährt | 5,5 ms | 14 % | 27 % | 13,6 ms | 34 % | 68 % |
| Farbwand, Fahrt mit Zoom 130 % | 10,0 ms | 25 % | 50 % | 22,3 ms | 56 % | **112 %** |
| Ohne Wand, jedes Bild erkannt | 11,0 ms | 27 % | 55 % | 17,7 ms | 44 % | 89 % |
| Ohne Wand, jedes zweite Bild erkannt, Fahrt (Mittelwert) | 10,9 ms | 27 % | 54 % | 16,4 ms | 41 % | 82 % |
| Ohne Wand, Raum unscharf | 19,8 ms | 49 % | 99 % | 24,3 ms | 61 % | **121 %** |

Fett = auf dieser CPU nicht in Echtzeit; dann fallen Bilder aus und es gibt einen Alarm.

**Im Betrieb mit MXL** (Quelle, Node, Messung; je 5 s, kein Bild fehlte am Ausgang während der Messung):

| Fall | Prozess gesamt | Bild fertig nach (Median / 95 %) |
|---|---|---|
| Umgehen, 720p25 | 7 % | 3 / 24 ms |
| Farbwand, 720p25 | 47 % | 20 / 36 ms |
| Farbwand, 1080p25 | 51 % | 17 / 68 ms |
| Farbwand, Kamera pendelt, 1080p50 | 83 % | 17 / 34 ms |
| Ohne Wand, 720p25 | 67 % | 30 / 79 ms |
| Ohne Wand, 1080p25 | 60 % | 22 / 54 ms |
| Ohne Wand, 1080p50 (jedes zweite Bild erkannt) | 79 % | 20 / 59 ms |

Die Prozentwerte im Betrieb liegen höher, weil der Prozessor bei halber Auslastung heruntertaktet (gemessen 0,7–1,3 GHz) und die VM Rechenzeit abgibt; die
Taktzyklen je Bild stimmen mit der ersten Tabelle überein. Die Streuung zwischen Läufen ist groß. Verbindliche Zahlen nur vom Zielrechner.

**Sparen:** Die Matte rechnet in Viertelauflösung, stehende Hintergründe liegen fertig im Speicher, das Kontrollbild entsteht nur, wenn es jemand abruft. Liest
niemand den Ausgang, rechnet der Node nach 10 s nur jedes fünfte Bild.

## 7. Sicherheit auf Sendung

- Der Ausgang zeigt nie Matte oder Kontrollansicht.
- Fehlt ein Bild, erscheint Schwarz statt der Wand; fehlt das Modell, nur der Hintergrund statt des Raums. Bis die Ebenen geladen sind (einige
  Sekunden nach dem Start), gibt der Node kein Bild aus.
- Das Modell kommt nur in fester Fassung mit Prüfsumme (`deploy/virtual-studio/fetch-model.sh`), wird nie in git abgelegt und liegt im Offline-Paket.
- Der UDP-Port der Kameradaten kennt keine Anmeldung (FreeD sieht keine vor): nur im Kameranetz verwenden.

## 8. Offen und bewusst weggelassen

| Punkt | Grund / nächster Schritt |
|---|---|
| Kamerabewegung aus dem Bild | **umgesetzt** (`motion.rs`, Kamerabewegung „aus dem Bild“): Stellen im Hintergrund gegen Referenzbilder, Verschiebung + Zoom; kein Rollen, keine echte 3D-Lage; mit echter Kamera noch nicht geprüft |
| Lageübernahme von einer echten PTZ-Kamera | braucht Lagewerte im Bildtakt mit Zeitstempel und Winkeleichung je Kameramodell |
| Zweites Livebild als Hintergrund | braucht einen zweiten, zeitlich ausgerichteten MXL-Eingang; bis dahin Mischer mit Keyer |
| Ausgabe als Fill und Key | sinnvoll, sobald jemand die Person im Mischer weiterverwenden will |
| UHD, mehrere Threads | ein Kern je Kamera ist die Vorgabe; Zeilenblöcke ließen sich aufteilen |
| Halbbilder | Quelle vorher in Vollbilder wandeln |
| Person verkleinern oder verschieben | nicht gebaut; Bildausschnitt der Kamera wählen |
| Prüfung mit echter Kamera, echtem Sensor, Dauerlauf | steht aus |
