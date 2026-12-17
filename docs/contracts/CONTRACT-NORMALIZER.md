# Vertrag: Normalizer, Converter, A/V-Delay (Node-Plätze des Hauptkontrollraums)

Diese Funktionen sind **Node-Plätze**: Ein Node-Typ im Katalog (`deploy/catalog.json`, Feld `provides`) füllt sie. Der Betreiber wählt
den Node-Typ je Platz (MCR → Hausformat → Austauschbare Funktionen, Einstellung `mcr.slots`); ohne Wahl gilt der Standard oder die
Funktion erledigt der Normalizer selbst (Converter, A/V-Delay: „inline“). `GET /api/v1/slots` zeigt Anbieter, Profile und Warnungen.

## 1. Plätze und Profile

| Platz | Standard | Profil (Pflicht) | Optionale Profile |
|---|---|---|---|
| `normalizer` | `omp-normalizer` | `format@1`: bringt Bild/Ton ins Hausformat | `colour@1`: rechnet Farbraum/Transfer um |
| `converter` | inline (im Normalizer) | `format@1`: Auflösung, Bildrate, Raster, Kanäle, Abtastrate | `colour@1` |
| `avdelay` | inline | `lipsync@1`: `delay.videoFrames`, `delay.audioMs` | — |

Ein Katalogeintrag meldet seine Profile: `"provides": [{"type": "converter", "profiles": {"format": 1, "colour": 1}}]`. Ein Node darf
mehrere Plätze füllen (mehrere Einträge in `provides`). Fehlt ein Pflichtprofil oder ist der Typ nicht als Anbieter eingetragen,
zeigt `GET /api/v1/slots` eine Warnung am Platz.

## 2. Anschlüsse

Je Platz ein Paar Ein-/Ausgang je Art: `video-in/out`, `audio-in/out`, `data-in/out` (die Datenspur läuft an Stufen ohne Daten
vorbei). Die Bezeichnungen sind je Slot einstellbar (`ports`), Standard „Receiver 1/2“, „Sender 1/2“.

## 3. Start-Umgebung aus dem Hausformat

Die Umgebung eines Nodes wird aus einer Vorlage (`env` der Einstellung) mit dem wirksamen Hausformat der Leitung gefüllt.
Platzhalter: Bild `{width} {height} {rate} {rateNum} {rateDen} {scan}`; Farbe `{colorspace} {transfer} {transferPolicy}`
(nur wenn das Hausformat sie setzt; sonst entfällt der Eintrag und der Node behält seinen Standard); Ton `{channels} {sampleRate}`.

## 4. Farbe: genau einmal umrechnen

* Ohne `colour` rechnet der Converter Farbe nicht um; der Normalizer bleibt zuständig (Sicherheitsnetz).
* `strict` am Converter: der Normalizer wandelt nie selbst und blockiert bei bleibender Abweichung mit Alarm. Ohne `colour` am
  Converter meldet der Platz dazu eine Warnung („streng ohne Profil colour“).
* Meldet der Converter `colour` und ist **nicht** streng, kann die Farbe doppelt umgerechnet werden; der Platz warnt davor.
* Die Güte der Umrechnung ist Sache des Anbieters; die Plattform prüft nur Metadaten (richtiger Farbraum im Flow).

## 5. A/V-Delay

Zahl-Parameter `delay.videoFrames` (ganze Bilder) und `delay.audioMs` (ms, ≥ 0). Mit getrenntem A/V-Delay schaltet der MCR den
Versatz-Ausgleich des Normalizers aus (kein doppeltes Korrigieren). Obergrenze der Bilder: Slot-Feld `maxFrames` (Standard 25).

## 6. Stufenliste und Wahl je Event

* Stufen der Verarbeitungskette: ohne Hand-Liste (`mcr.stageTypes`) der Skalierer plus alle Katalogeinträge, die `converter` oder `avdelay`
  mit `media` (`video`, `audio`, `data`) anbieten; mit Hand-Liste gilt nur sie.
* Je Event überstimmt `slots` (gleiche Form wie `mcr.slots`, nur die gesetzten Funktionen) die globale Einstellung; fehlt das Feld beim
  Ändern, bleibt die Wahl, `{}` löscht sie.
* Je Leitung überstimmt `slots` an der Leitung (gleiche Form) Event und Einstellung; je Funktion gewinnt die genaueste Ebene.
