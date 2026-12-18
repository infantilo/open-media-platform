# Vertrag: Grafik-Renderer (Platz `graphics`) — ENTWURF

Der Platz `graphics` liefert dem Schnitt (News Cut, später Review & Conform) **Grafiken aus Vorlagen**: Auswahl einer Vorlage, Eingabe ihrer
Felder, Vorschau eines Bildes und das Rendern zu einer **Bildfolge mit Alpha**, die der Schnitt über das Video legt. Der Platz ist tauschbar:
Der Schnitt kennt nur diesen Vertrag, nicht den Renderer dahinter. Status: Entwurf, nichts gebaut.

## 1. Anbieter

| Nr. | Anbieter | Bemerkung |
|---|---|---|
| 0 | Grafik-Node der Plattform (`omp-ograf`, Live-Wiedergabe über einen eingebetteten Browser) | rendert in Echtzeit in MXL-Flüsse; für den Schnitt fehlt ein **Offline-Modus** (Bild für Bild, ohne Echtzeit) |
| 1 | externer OGraf-Render-Dienst (HTTP, Container, Chromium ohne Anzeige) | liefert genau, was der Vertrag verlangt (siehe §4); eigenes Rechte-/Token-Modell, Netzzugang der Grafiken gesperrt |

Beide verstehen OGraf-Pakete (`*.ograf.json` + Modul). Der Schnitt hält **eine** Bibliothek an Vorlagen im Anbieter; die Plattform kopiert keine.

## 2. Zusage der Plattform (Profil `basis@1`)

* **Rechte am Typ**: `graphics.view` (Vorlagen/Vorschau), `graphics.render` (Rendern). Wechselt der Anbieter, bleiben sie gültig.
* **Aufrufer-Schlüssel** für den Job-Verteiler: `graphics` (Render-Aufträge mit Fortschritt, Sperrmatrix wie bei ffmpeg).
* **Eigenschaften-Editor**: ein gemeinsames Bedienelement `omp-gfx-fields`, das aus dem **Schema** einer Vorlage ein Formular baut
  (Textfelder, Zahlen, Farben, Listen, Bilder). Er wird aus dem Editor des Grafik-Nodes herausgelöst und von Node und Schnitt gemeinsam genutzt.

## 3. Programmierschnittstelle (Plattform-Seite, `/api/v1/graphics`)

Die Plattform reicht an den gebundenen Anbieter weiter und vereinheitlicht die Antworten.

| Methode, Pfad | Recht | Zweck |
|---|---|---|
| `GET /templates` | view | Vorlagen: `ref`, `name`, `version`, `stepCount`, `mode` (`seekable` \| `emulated`), `schema` (JSON-Schema der Felder), `formats[]`, Vorschaubild-URL |
| `POST /preview` | view | **ein Bild** als PNG: `{ref, data, format, at_ms}` (synchron; für Seitenauswahl und Formularvorschau) |
| `POST /plan` | view | was ein Render täte, ohne zu rendern: Anzahl Bilder, Zeitpunkte, Aus-Marke (`outAt`), Fortsetzen-Marken (`steps`) |
| `POST /renders` | render | Render-Auftrag: `{ref, data, format, durationFrames, schedule, encodes[], metadata}` → `202 {id}` |
| `GET /renders/{id}` | view | Zustand, Fortschritt, Dateien |
| `GET /renders/{id}/frames.tar`, `GET /renders/{id}/files/{name}` | view | Bildfolge (PNG, **gerades Alpha**, sRGB) oder Datei mit Alpha (z. B. ProRes 4444) |
| `POST /renders/{id}/cancel` | render | abbrechen |

Positionen sind ganzzahlige Frames der Projektrate, `schedule` ist `"auto"` (Aus-Animation endet am letzten Bild), `{outFrame}` oder
`{steps:[…]}` für mehrstufige Grafiken. Ein Anbieter, der etwas nicht kann (z. B. keine Echtzeit-Vorlagen), meldet es je Vorlage in `mode`.

## 4. Abbildung auf den Anbieter Nr. 1 (HTTP-Render-Dienst)

| Plattform | Dienst |
|---|---|
| `GET /templates` | `GET /api/graphics` (`renderMode`, `stepCount`, `schema`, `formats`) |
| `POST /preview` | `POST /api/preview` (PNG, `at` in ms) |
| `POST /plan` | `POST /api/plan` |
| `POST /renders` … | `POST /api/renders` (`graphic`, `format`, `durationFrames`, `schedule`, `data`, `encodes`, `callbackUrl`, `metadata`) |
| Dateien | `GET /api/renders/{id}/frames.tar`, `…/files/{path}` |

Der Dienst deckt die Formate 1080p25/p50, 1080i50, 2160p25/p50 sowie Hoch-/Quadratformat ab. Der Zugang läuft mit Bearer-Token; die
Plattform legt das Token als Geheimnis im Dienstprofil ab (nie im Browser): Einstellungen des Platzes `graphics` unter „Plätze und Anbieter“
(`renderer_url`, `renderer_token`, `default_provider`). Felder mit `secret` werden mit `OMP_STORAGE_SECRET_KEY` verschlüsselt getrennt
gespeichert, nur geschrieben und nie ausgeliefert (`GET …/settings` meldet nur `secretsSet`; leer = behalten, `null` = löschen). Netzzugang für Grafiken bleibt gesperrt, solange eine Vorlage keinen
braucht.

## 5. Vorrendern von Echtzeit-Grafiken

Nicht jede Vorlage kann sich selbst auf einen Zeitpunkt stellen (`mode: seekable`); Echtzeit-Vorlagen (`mode: emulated`) laufen im Dienst
auf einer **virtuellen Uhr** (Zeit, Zeitgeber, Animationsbilder werden vom Renderer getaktet) und liefern deshalb ebenfalls deterministische,
bildgenaue Folgen. Damit lässt sich eine Live-Vorlage **vorab** zu einer Alpha-Bildfolge rendern und im Schnitt wie Material behandeln:

1. Auswahl der Vorlage + Felder im Schnitt → `POST /renders` im Hintergrund, Ergebnis im Cache (Schlüssel = Hash aus Vorlage, Version, Daten, Format, Länge).
2. Gleiche Eingaben → gleicher Schlüssel → kein erneutes Rendern (auch nach Neustart).
3. Dieselbe Grafik kann danach auch an das Playout als Clip mit Alpha gegeben werden, wenn der Sender die Live-Wiedergabe nicht braucht.

Grenze: Grafiken mit Daten aus einer Live-Quelle (Uhr, Ergebnisse, Ticker) lassen sich nur mit dem Datenstand zum Renderzeitpunkt vorrendern.

## 6. Schnitt (News Cut) — Anforderungen an die Oberfläche

* **Grafikspur G1** (darüber, mehrere Spuren später): Clip = Vorlage + Daten + Länge; Anzeige mit Vorschaubild aus `POST /preview`.
* **Seitenauswahl**: bei mehrstufigen Vorlagen (`stepCount > 1`) Marken für „Fortsetzen“ auf der Zeitleiste.
* **Eigenschaften**: Auswahl eines G1-Clips öffnet `omp-gfx-fields` im Inspektor; Änderung löst Neu-Vorschau aus, Rendern erst bei Vorschau/Ausgabe.
* **Vorschau/Ausgabe**: ffmpeg legt die Bildfolge mit `overlay` (Alpha) über das Bild. Live-Vorschau zeigt die Grafik als Bild/Video über der Spur.
* **Export**: im OTIO als Clip mit `metadata.omp.graphic = {ref, version, data}`, damit die Grafik anderswo neu erzeugt werden kann.

## 7. Schritte (Vorschlag, je Schritt prüfbar)

1. **G0** Platz `graphics` anlegen (Def, Rechte, Aufrufer-Schlüssel, Vertrag in `slots`), Anbieter Nr. 1 anbinden: Vorlagenliste + Vorschau-PNG in der Oberfläche. *Prüfung:* Vorlage wählen, Bild erscheint.
2. **G1** `omp-gfx-fields` aus dem Editor des Grafik-Nodes herauslösen; Node nutzt ihn weiter (Regressionsprüfung gegen den bisherigen Editor).
3. **G2** Render-Aufträge + Cache + Fortschritt im Job-Verteiler; Test mit zwei gleichen Aufträgen (zweiter aus dem Cache).
4. **G3** News Cut: Grafikspur, Inspektor, Vorschau-Overlay; Ausgabe mit ffmpeg-`overlay`; OTIO-Metadaten.
5. **G4** Mehrstufige Vorlagen (Fortsetzen-Marken), Formate 1080i50/UHD.
6. **G5** Anbieter Nr. 0 (eigener Grafik-Node) mit Offline-Modus (Bild für Bild) — nur wenn nötig; sonst bleibt Nr. 1 die Referenz.
7. **G6** Review & Conform: Grafiken als Prüfspur (Überlagerung nur zur Ansicht).

Offene Fragen: Wo läuft der Dienst (Container neben dem Orchestrator, eigener Host)? Wer pflegt die Vorlagenbibliothek (Upload über die Plattform
oder gemountetes Verzeichnis)? Schriften und Lizenzen der Vorlagen (Netzzugang gesperrt → Schriften im Paket).
