# Vertrag: Dateiprüfung (`qc`) und Signalprüfung im MCR (`monitor`, `multiviewer`)

## 1. Platz `qc` — Funktion `file@1` (Dienst-Platz, ohne Kachel)

**Anbieter Nr. 0** ist das eingebaute Modul `review` (Eingang). Der Eingang schaltet Assets durch `awaiting_qc → qc_running → registered`;
dieser Ablauf gehört der Plattform und hängt nicht vom Anbieter ab. Der Anbieter liefert nur die Prüfung.

* **Eingabe:** Asset (Kennung, Revision) mit **Datei** (absoluter Pfad oder Lese-URL) und ein **QC-Profil** (`review.config`, Kennung
  `^[a-z0-9][a-z0-9-]{0,39}$`; Nullwerte = „nicht prüfen“). Ein Profil ist ein Schnappschuss und wird im Bericht mitgespeichert.
* **Ausgabe: Bericht** (unveränderlich, je Lauf ein neuer):
  * `overall`: `pass` | `warning` | `fail` | `incomplete` (Analyse lief, nicht alle Prüfungen auswertbar).
  * `findings[]`, je Befund: `checkId` (z. B. `video.vfr`, `container.timecode`), `category` (`container`, `video`, `audio`, `sync`, `content`,
    `delivery`), `status` (`pass` | `warning` | `fail` | `not_evaluated`), `severity` (`info` | `minor` | `major` | `critical`), `message`
    und sprachneutrale Bausteine `msg[]`, `measured` und `threshold` (frei, Zahl/Text), `startFrame`/`endFrame` (`[in, out)`),
    `stream`, `tool`, `toolVersion`, `analyzedAt`, `ruleset` (`<profil>@<version>`).
  * `counts`, `tools` (Werkzeug → Version), `streams` (technische Stream-Daten), optional Lautheit (EBU R 128 / Tech 3341:
    `integratedLufs`, `lra`, `truePeakDbtp`, `maxShortTermLufs`).
* **Pflichtteile:** Fortschritt und **Abbruch** (`POST /items/{id}/qc/cancel`); ein abgebrochener Lauf erzeugt keinen Bericht.
* **Rechte** am Typ: `review.qc.run` (Prüfung starten). Berichte lesen und exportieren nach den Rechten des Eingangs.
* **Last:** ffmpeg läuft über den Job-Verteiler (Aufrufer `qc`); ein Anbieter hinter dem Gateway braucht Dateizugang (Lese-URL), die
  Plattform übergibt keine Schreibrechte.
* **Rollen eines Dienstes** (Diensttyp `qc`, alle drei Pflicht):
  * `qc.start` — `POST`, Körper `{"file": "<absoluter Pfad oder URL>", "profile": {…QC-Profil…}}` → `202 {"id": "<Auftrag>"}`.
  * `qc.status` — `GET` mit einem Pfad-Platzhalter (Auftrag) → `{"state": "queued|running|done|failed|cancelled", "phase", "percent", "error", "result"}`.
    `result` (nur bei `done`) trägt `overall`, `findings[]`, optional `tools`, `streams`, `loudness`. Die **Zählung** (`counts`) bildet die
    Plattform aus den Befunden; ein ungültiger Gesamtstatus oder Befundstatus lässt den Lauf scheitern (Bericht wird nicht gespeichert).
  * `qc.cancel` — `DELETE` mit einem Pfad-Platzhalter. Die Plattform ruft es, wenn die Bedienung abbricht oder der Lauf endet.
  Der Eingang fragt den Zustand etwa im Sekundentakt ab und gibt Phase und Prozent an die Oberfläche weiter.
* **Wahl:** `PUT /api/v1/slots/qc/binding` mit `{"provider": "review"}` (eingebaut, Standard) oder dem Namen des Dienstes. Ohne Wahl gilt der
  eingebaute Anbieter. Ist der gewählte Dienst nicht erreichbar, scheitert der Lauf mit Meldung (kein stilles Zurückfallen auf den eingebauten).
* **Attrappe:** `cmd/fakeqc` (eigene Namen und Pfade); ihr Test lässt den Eingang über sie prüfen.
* **Naht im Code:** `review.Service.Engine` (`QCEngine`) bzw. `Service.Remote` (Gateway).
* **Nicht Teil des Vertrags:** Berichtsablage und Zustandsautomat des Eingangs bleiben bei der Plattform. Ein Anbieter darf eigene
  `checkId`-Namen mitbringen; die Oberfläche zeigt unbekannte unter ihrem Schlüssel.

## 2. Platz `monitor` — Funktion `qc-live@1` (Node, je Leitung)

Gleiche Befundsprache wie oben (Code, Schwere, Messwert), aber **laufend** an den Flows einer Leitung. Standard `omp-scope`.

* Anschlüsse: Video-Empfänger und Audio-Empfänger; je Leitung ein Messgerät, das der MCR nach dem Normalizer anhängt.
* Der Node meldet Signalalarme **strukturiert** in den globalen Alarmweg (Art, Zustand `raised`/`cleared`, Leitung). Der MCR liest nur
  diese Alarme, nicht die Messwerte selbst.
* Einstellung kommt aus `monitoring` des Events oder der Leitung (`profile`, `overrides`, `activation`, `reactions`).
* Der Standard-Node läuft im Überwachungsmodus (`OMP_SCOPE_MODE=monitor`); ein anderer Anbieter bekommt die Start-Umgebung aus seinem
  Platz-Eintrag (`env`).
* Wahl je Event und je Leitung wie beim Normalizer (Abschnitt „Funktionen“ im Formular); die genaueste Ebene gewinnt.

## 3. Platz `multiviewer` — Funktion `multiviewer@1` (Node, je Event)

Eine Wand je Event (Standard `omp-multiviewer-custom`): mehrere Video-Empfänger, Zustand und Alarm-PiP werden vom MCR gesendet.
Die Wahl gilt am Event (nicht je Leitung).
