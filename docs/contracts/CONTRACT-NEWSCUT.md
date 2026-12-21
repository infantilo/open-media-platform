# Vertrag: News Cut (Platz `newscut`)

Der Platz `newscut` füllt die Kachel und den Reiter „News Cut“ der Oberfläche. **Anbieter Nr. 0** ist das eingebaute Modul `newscut`
(Rohschnitt über mehrere Dateien, auch während der Aufnahme). `GET /api/v1/slots` zeigt den Anbieter und das Profil `basis@1`.

## 1. Was der Platz der Plattform zusagt (Profil `basis@1`)

* **Kachel** auf der Startseite („News Cut“, Symbol Schere, Bereich „Werkzeuge“, Reihenfolge 30) und **Reiter** der Hauptleiste (nach dem
  Eingang). Beschriftung und Symbol gehören dem Platz, nicht dem Anbieter (`slots.Def`); der Anbieter liefert nur das Bedienelement
  (`omp-newscut-view`, Bundle `/dist/modules/newscut.js`).
* **Rechte am Typ**: `newscut.view` (ansehen), `newscut.edit` (schneiden), `newscut.render` (ausgeben, exportieren). Die Kachel erscheint, wenn
  die Person eines davon hat (`newscut.*`). Wechselt der Anbieter, bleiben die Rechte gültig.
* **Oberflächen-Isolation**: Ob ein Bedienelement im Shell-Fenster der Plattform läuft oder eine eigene Origin bekommt, steht im Katalog
  (Merkmal `shellHost`), nicht in festen Typnamen der Shell.

## 2. Programmierschnittstelle des Anbieters Nr. 0 (Dienst `newscut`, Adresse `/api/v1/ext/newscut`)

Anbieter Nr. 0 ist seit Kap. 121 N5–N7 der eigene Node `omp-newscut` (Go, Dateispeicher, Oberfläche als Bundle im Node) und nicht mehr Teil des Orchestrators; er nutzt nur die Schnittstellen aus §4. Ergänzungen gegenüber §4: signierte Medien-Adressen mit Pfadanfang (`{"path":"/media/","prefix":true}`), Ergebniskarte (`POST /api/v1/material/result-tickets`, 12 h, genau ein Aufruf von `POST /api/v1/material/results`) für Ausgaben, die erst nach Ablauf der Vollmacht fertig werden, und Tail-Wildcard `{name...}` in Manifest-Routen. Eigene Zusatzroute: `POST /import` (Recht `newscut.admin`, Datenübernahme aus dem früheren eingebauten Modul, wiederholbar, überschreibt nie).

Alle Positionen sind ganzzahlige Frames, Bereiche `[in, out)`; Originale bleiben unverändert.

| Methode, Pfad | Recht | Zweck |
|---|---|---|
| `GET /sources` | view | Quellen (Dateien, laufende Aufnahmen) |
| `GET /projects`, `GET /projects/{id}` | view | Schnitt-Projekte lesen |
| `POST /projects`, `PUT /projects/{id}`, `DELETE /projects/{id}` | edit | anlegen, ändern, löschen |
| `POST /proxy` | view | Proxy einer Quelle anfordern (ffmpeg lokal im Dienst, `nice 10`) |
| `GET /media/{key}/thumb/{frame}`, `GET /media/{key}/{n}` | view | Vorschaubilder, Proxy-Teile |
| `POST /projects/{id}/voice` | edit | Sprecher-Aufnahme (Voice-over) |
| `POST /projects/{id}/preview`, `POST /projects/{id}/render/{profile}` | edit / render | Vorschau bzw. Ausgabe rendern (ffmpeg lokal im Dienst) |
| `GET /media/render/{rid}`, `GET /media/voice/{vid}` | view | Ergebnisse abholen |
| `GET /projects/{id}/playout`, `GET /projects/{id}/otio` | render | Ausgabe an das Playout bzw. OpenTimelineIO-Export |

## 3. Zusammenspiel mit der Plattform

* **ffmpeg**: Aufrufe laufen über den Job-Verteiler (`jobrun`). Der **Aufrufer-Schlüssel** (`newscut`, `newscut-proxy`) ist frei wählbar; die
  Oberfläche kennt beschriftete Schlüssel und zeigt unbekannte unter ihrem Schlüssel an. Ein anderer Anbieter nutzt einen eigenen Schlüssel.
* **Medien**: Dateien kommen über den Dateizugriff der Plattform (Rechte der Person), nicht über feste Pfade.
* **Wechsel des Anbieters** (nur Dienst-Anbieter hinter dem Gateway, vgl. `CONTRACT-INTERCOM.md` §10 für Einstellungen): Projekte des
  alten Anbieters werden nicht umgezogen; das Austauschformat ist OpenTimelineIO (`/projects/{id}/otio`).

## 4. Plattform-Schnittstelle für einen fremden Schnittdienst

Ein anderer Schnittdienst läuft als Node mit Manifest hinter dem Dienst-Gateway (Typ `newscut`, vgl. `CONTRACT-INTERCOM.md`). Was die
Plattform ihm bietet — dieselben Wege nutzt der eingebaute News Cut intern:

**4.1 Material lesen** (Recht `material.read`)

| Methode, Pfad | Zweck |
|---|---|
| `GET /api/v1/material/sources?q=` | schnittfähiges Material: fertige Dateien des Eingangs und laufende Aufnahmen (`ref`, Titel, Länge in Bildern, Bildrate, Anfangs-Zeitcode, Tonspuren, Auflösung, `growing`) |
| `GET /api/v1/material/sources/{ref}` | eine Quelle mit Zugang (`access.path` und `access.host`: Pfad auf dem Rechner des Orchestrators für Dienste mit demselben Dateizugriff; `access.growing` bei laufender Aufnahme, dann ist die Länge 0) |

`ref` ist undurchsichtig: `asset:<id>`, `rec:<Aufnahmeauftrag>`; weitere Arten kann die Plattform hinzufügen. Nicht schnittfähige Quellen
antworten `409`, unbekannte `422`.

**4.2 Medien über das Gateway** (Manifest-Felder, `docs/entwicklung/MODULE-SCHREIBEN.md`)

* **Teilabrufe:** `Range`, `If-Range`, `If-None-Match`, `If-Modified-Since` gehen zum Dienst; `Content-Range`, `Accept-Ranges`, `ETag`,
  `Last-Modified`, `Content-Length`, `Content-Disposition` kommen zurück (`206`).
* **Große Uploads:** `routes[].maxBody` (Bytes, höchstens 2 GiB) schaltet eine POST/PUT/PATCH-Route auf Durchreichen statt Puffern (Standard
  1 MiB, gepuffert). Zu große Anfragen antworten `413`. Bei GET-Routen schaltet `maxBody: -1` die Antwort ohne Gesamtzeitgrenze.
* **Signierte Adressen** für `<video>`/`<img>`, die keinen Header senden können: `POST /api/v1/ext/{dienst}/_media-url`
  `{"path":"/media/x/1","ttlSeconds":300}` → `{"url","expiresAt"}`. Die Person braucht das Recht der GET-Route. Die Adresse
  `/api/v1/ext/{dienst}/_m/{token}/{name}` gilt ohne Anmeldung, nur für **diese eine** Route, höchstens eine Stunde (Standard 5 Minuten);
  Teilabrufe laufen durch. Das Token trägt Person und deren Rechte zum Zeitpunkt des Ausstellens, nicht mehr.

**4.3 Handeln im Namen der Person (Vollmacht)**

* Der Dienst beantragt im Manifest `delegate`: die Plattform-Routen, die er im Namen der Person aufrufen will. Zulässig ist nur, was die
  Plattform freigibt: `GET /api/v1/material/**`, `GET /api/v1/assets/{id}`, `POST /api/v1/assets`, `POST /api/v1/review/register`,
  `POST /api/v1/material/results`, `GET|POST|DELETE /api/v1/jobs…`. Ein Manifest mit anderen Routen wird abgelehnt.
* Mit jeder Anfrage des Gateways kommt `X-OMP-Delegation: s1.deleg.…` (zwei Minuten gültig, nur für diesen Dienst). Der Dienst sendet es
  als `Authorization: Bearer …` an die Plattform. Die Plattform behandelt den Aufruf **als die Person**: deren Rechte entscheiden. Der
  Dienst kann also nie mehr, als die Person darf, und nie mehr, als er beantragt hat. Jeder schreibende Aufruf steht im Audit mit Person
  und Dienst (`via:<dienst>`).
* Ein Job (`POST /api/v1/jobs`) trägt als Aufrufer den Dienstnamen (Anzeige unter „ffmpeg-Jobs“, Sperren je Aufrufer).

**4.4 Ergebnis ausgeben** (Recht `material.write`)

`POST /api/v1/material/results` `{"title","path","rate":{"num","den"},"sources":[{"ref","title","track","in","out","at"}],"externalRef"}`
legt ein Asset mit **Herkunftsliste** an (Version, Darstellung, Metadaten, Status „registriert“); der Eingang nimmt es von dort in QC
und Freigabe. Die Datei muss eine reguläre Datei **im Ausgabeverzeichnis für Ergebnisse** sein (`OMP_MATERIAL_OUT_DIR`, Standard
`data/material-out`; Symlinks werden aufgelöst, alles außerhalb antwortet `422`). Der Erzeuger in den Metadaten ist der Dienst.
