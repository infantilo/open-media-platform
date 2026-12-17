# Vertrag: News Cut (Platz `newscut`)

Der Platz `newscut` füllt die Kachel und den Reiter „News Cut“ der Oberfläche. **Anbieter Nr. 0** ist das eingebaute Modul `newscut`
(Rohschnitt über mehrere Dateien, auch während der Aufnahme). `GET /api/v1/slots` zeigt den Anbieter und das Profil `basis@1`.

## 1. Was der Platz der Plattform zusagt (Profil `basis@1`)

* **Kachel** auf der Startseite („News Cut“, Symbol Schere, Bereich „Werkzeuge“, Reihenfolge 30) und **Reiter** der Hauptleiste (nach dem
  Eingang). Beschriftung und Symbol gehören dem Platz, nicht dem Anbieter (`slots.Def`); der Anbieter liefert nur das Bedienelement
  (`omp-newscut-view`, Bundle `/dist/modules/newscut.js`).
* **Rechte am Typ**: `newscut.view` (ansehen), `newscut.edit` (schneiden), `newscut.render` (ausgeben, exportieren). Die Kachel erscheint, wenn
  die Person eines davon hat (`newscut.*`). Wechselt der Anbieter, bleiben die Rechte gültig.
* **Oberflächen-Isolation**: Bedienelemente laufen im Shell-Fenster der Plattform; ein Anbieter, der eine eigene Origin braucht, setzt im Katalog
  das Merkmal `shellHost` nicht (eigene Origin) bzw. setzt es (Shell-Fenster). Keine festen Typnamen in der Shell.

## 2. Programmierschnittstelle des Anbieters Nr. 0 (`/api/v1/newscut`)

Alle Positionen sind ganzzahlige Frames, Bereiche `[in, out)`; Originale bleiben unverändert.

| Methode, Pfad | Recht | Zweck |
|---|---|---|
| `GET /sources` | view | Quellen (Dateien, laufende Aufnahmen) |
| `GET /projects`, `GET /projects/{id}` | view | Schnitt-Projekte lesen |
| `POST /projects`, `PUT /projects/{id}`, `DELETE /projects/{id}` | edit | anlegen, ändern, löschen |
| `POST /proxy` | view | Proxy einer Quelle anfordern (ffmpeg-Job, Aufrufer `newscut-proxy`) |
| `GET /media/{key}/thumb/{frame}`, `GET /media/{key}/{n}` | view | Vorschaubilder, Proxy-Teile |
| `POST /projects/{id}/voice` | edit | Sprecher-Aufnahme (Voice-over) |
| `POST /projects/{id}/preview`, `POST /projects/{id}/render/{profile}` | edit / render | Vorschau bzw. Ausgabe rendern (ffmpeg-Job, Aufrufer `newscut`) |
| `GET /media/render/{rid}`, `GET /media/voice/{vid}` | view | Ergebnisse abholen |
| `GET /projects/{id}/playout`, `GET /projects/{id}/otio` | render | Ausgabe an das Playout bzw. OpenTimelineIO-Export |

## 3. Zusammenspiel mit der Plattform

* **ffmpeg**: Aufrufe laufen über den Job-Verteiler (`jobrun`). Der **Aufrufer-Schlüssel** (`newscut`, `newscut-proxy`) ist frei wählbar; die
  Oberfläche kennt beschriftete Schlüssel und zeigt unbekannte unter ihrem Schlüssel an. Ein anderer Anbieter nutzt einen eigenen Schlüssel.
* **Medien**: Dateien kommen über den Dateizugriff der Plattform (Rechte der Person), nicht über feste Pfade.
* **Wechsel des Anbieters** (nur Dienst-Anbieter hinter dem Gateway, vgl. `CONTRACT-INTERCOM.md` §10 für Einstellungen): Projekte des
  alten Anbieters werden nicht umgezogen; das Austauschformat ist OpenTimelineIO (`/projects/{id}/otio`).
* Ein fremder Schnittdienst (Material-API, Medien über das Gateway, Handeln im Namen der Person) ist nicht Teil dieses Vertrags.
