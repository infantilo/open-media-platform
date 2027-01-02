# OpenMediaPlatform — Benutzerhandbuch

> English version: [`USER-MANUAL.md`](USER-MANUAL.md) (same section numbers). Technical manual: [`HANDBUCH.md`](HANDBUCH.md), English [`MANUAL.md`](MANUAL.md).

Anleitung für Bediener/Operatoren der Weboberfläche (Flow Editor,
Instanz-Start, Workflows, Alarme, Administration). Screenshots stammen
aus einer echten, lokal laufenden Entwicklungsinstanz (`make start`),
kein Mockup.

Für den technischen Dev-Betrieb (Installation, `make`-Targets,
Troubleshooting) siehe [`HANDBUCH.md`](HANDBUCH.md). **Bei der
Erstinstallation zuerst `make preflight` ausführen:** es prüft, ob der
Rechner alles Nötige hat, und nennt zu jedem Problem den Befehl zur
Behebung (`HANDBUCH.md` §1.1). Für Architektur-
Hintergrund siehe [`../ARCHITECTURE.md`](../ARCHITECTURE.md).

<details>
<summary><strong>Inhaltsverzeichnis</strong></summary>

- [Einrichten: Netzwerk, Zusatzfunktionen, Zertifikate](#einrichten-netzwerk-zusatzfunktionen-zertifikate)
- [1. Anmelden](#1-anmelden)
- [1a. Übersicht (Startseite für Administratoren)](#1a-übersicht-startseite-für-administratoren)
- [2. Der Flow Editor](#2-der-flow-editor)
- [3. Instanzen-Übersicht](#3-instanzen-übersicht)
- [3a. Signalweg (Quelle → Ziel nachverfolgen)](#3a-signalweg-quelle--ziel-nachverfolgen)
- [4. Workflows](#4-workflows)
- [5. Scheduler](#5-scheduler)
- [5a. Prozesse](#5a-prozesse)
- [5b. Assets](#5b-assets)
- [5c. File Eingangskontrolle (Datei-QC, Review, Conform, Metadaten)](#5c-file-eingangskontrolle-datei-qc-review-conform-metadaten)
- [5c-3. News Cut (Rohschnitt über mehrere Dateien)](#5c-3-news-cut-rohschnitt-über-mehrere-dateien)
- [5d. Stream Ingest (geplante Live-Aufnahme)](#5d-stream-ingest-geplante-live-aufnahme)
- [5d-2. Ziel-Dateiformat AVC-Intra Class 100 (1080/50p, 16 Tonspuren)](#5d-2-ziel-dateiformat-avc-intra-class-100-108050p-16-tonspuren)
- [5e. Fremdplaylist, Mitlauf (Havarie) und Sendefreigabe](#5e-fremdplaylist-mitlauf-havarie-und-sendefreigabe)
- [5e-2. Radio: Sendeverzögerung, Automation, Studio und Lautheit](#5e-2-radio-sendeverzögerung-automation-studio-und-lautheit)
- [5e-3. Grafikvorlagen (OGraf) und Child Events](#5e-3-grafikvorlagen-ograf-und-child-events)
- [5f. Kernbindung, Temperatur und Leistungsaufnahme](#5f-kernbindung-temperatur-und-leistungsaufnahme)
- [5g. Automatische Untertitel](#5g-automatische-untertitel)
- [5g-2. Gebärdensprach-Avatar](#5g-2-gebärdensprach-avatar)
- [5g-3. Zeitcode (SMPTE ST 12-2) und Versatzmessung](#5g-3-zeitcode-smpte-st-12-2-und-versatzmessung)
- [5h. Dateien (Explorer, Papierkorb, „Datei fehlt“)](#5h-dateien-explorer-papierkorb-datei-fehlt)
- [6. Alarme](#6-alarme)
- [7. Administration](#7-administration)
- [8. Hosts (Remote-Betrieb)](#8-hosts-remote-betrieb)
- [9. Operator-Konsole (Regieplatz)](#9-operator-konsole-regieplatz)
- [10. Messgerät (Scope)](#10-messgerät-scope)
- [10a. Audiomischer-Konsole](#10a-audiomischer-konsole)
- [10b. Handy-Kamera (WebRTC-Gateway)](#10b-handy-kamera-webrtc-gateway)
- [10c. Audio-Ausgabe (Ausgabegruppen, Zuordnung, Ersatzregeln)](#10c-audio-ausgabe-ausgabegruppen-zuordnung-ersatzregeln)
- [10c-2. Lokale Geräte als Quelle anbieten (Geräte-Hub)](#10c-2-lokale-geräte-als-quelle-anbieten-geräte-hub)
- [10c-2b. HLS-Eingang (Webquelle, CDN-Feed)](#10c-2b-hls-eingang-webquelle-cdn-feed)
- [10c-2c. Eigene GStreamer-Pipeline](#10c-2c-eigene-gstreamer-pipeline)
- [10c-3. X/Y-Panel (jede Quelle auf jede Senke schalten)](#10c-3-xy-panel-jede-quelle-auf-jede-senke-schalten)
- [10c-3b. Zugriff auf Quellen und Senken (wer sieht und schaltet was)](#10c-3b-zugriff-auf-quellen-und-senken-wer-sieht-und-schaltet-was)
- [10c-3c. Multiviewer: Layout, Pegel, Raster, Kacheln schalten](#10c-3c-multiviewer-layout-pegel-raster-kacheln-schalten)
- [10c-4. Video folgt Audio (Kamera schaltet auf den Sprecher)](#10c-4-video-folgt-audio-kamera-schaltet-auf-den-sprecher)
- [10c-5. Intercom (Sprechverbindungen für Regie, Technik, Kameras, Studio und Gäste)](#10c-5-intercom-sprechverbindungen-für-regie-technik-kameras-studio-und-gäste)
- [10c-6. PTZ-Kamera steuern (Schwenken, Neigen, Zoomen, Voreinstellungen)](#10c-6-ptz-kamera-steuern-schwenken-neigen-zoomen-voreinstellungen)
- [10d. Playout-Workflow „Playout MXF“ (Player, Mischer, Monitor)](#10d-playout-workflow-playout-mxf-player-mischer-monitor)
- [10d-2. Demo-Kanal „Demo-Kanal“ mit den Audioprogrammgruppen](#10d-2-demo-kanal-demo-kanal-mit-den-audioprogrammgruppen)
- [10d-3. Werbeblöcke kennzeichnen (SCTE-35 / SCTE-104)](#10d-3-werbeblöcke-kennzeichnen-scte-35--scte-104)
- [10d-4. Mehrere Playout-Channels betreuen (Mehrkanal-Übersicht)](#10d-4-mehrere-playout-channels-betreuen-mehrkanal-übersicht)
- [10e. Cloud-Ressourcen, Kosten und Autoscaling](#10e-cloud-ressourcen-kosten-und-autoscaling)
- [10f. Playout-Puffer (Ausgangs-Anker eines Workflows)](#10f-playout-puffer-ausgangs-anker-eines-workflows)
- [10g. Stream Deck als Bedienpult (Tasten, Dials, Streifen)](#10g-stream-deck-als-bedienpult-tasten-dials-streifen)
- [10g-2. MIDI-Pulte (Fahrfader-Pult am Audiomischer)](#10g-2-midi-pulte-fahrfader-pult-am-audiomischer)
- [10h. ffmpeg-Jobs: wo sie laufen und wie die Sendung geschützt wird](#10h-ffmpeg-jobs-wo-sie-laufen-und-wie-die-sendung-geschützt-wird)
- [10i. Studio-Mischer mit niedriger Latenz (Moderation, Konferenz, In-Ear)](#10i-studio-mischer-mit-niedriger-latenz-moderation-konferenz-in-ear)
- [10j. Aufnahme und Wiedergabe mit einem Medienspeicher (TAMS)](#10j-aufnahme-und-wiedergabe-mit-einem-medienspeicher-tams)
- [10k. Replay (Wiederholungen aus laufenden Aufnahmen)](#10k-replay-wiederholungen-aus-laufenden-aufnahmen)
- [10l. Streaming-Ausgang (RTMP, HLS, DASH)](#10l-streaming-ausgang-rtmp-hls-dash)
- [10m. Tally an fremde Monitore und Multiviewer (TSL-UMD)](#10m-tally-an-fremde-monitore-und-multiviewer-tsl-umd)
- [10p. Ablauf einer Übertragung im MCR: planen → testen → live → abbauen](#10p-ablauf-einer-übertragung-im-mcr-planen--testen--live--abbauen)
- [10q. Medien-Netzüberwachung: ST 2022-7, PTP, Medienflüsse](#10q-medien-netzüberwachung-st-2022-7-ptp-medienflüsse)
- [10r. Hauptkontrollraum (MCR): Leitungen ins Hausformat bringen](#10r-hauptkontrollraum-mcr-leitungen-ins-hausformat-bringen)
- [10s. Leitungseingang (SRT)](#10s-leitungseingang-srt)
- [10t. ST-2110-Empfang: Bild und Ton gleichzeitig halten](#10t-st-2110-empfang-bild-und-ton-gleichzeitig-halten)
- [10u. Rückleitung zum Veranstaltungsort](#10u-rückleitung-zum-veranstaltungsort)
- [10v. Arbeitsplatz „MCR“ (Hauptkontrollraum)](#10v-arbeitsplatz-mcr-hauptkontrollraum)
- [10w. KI-Zugang (KI-Assistenten anbinden)](#10w-ki-zugang-ki-assistenten-anbinden)
- [HDR, UHD und komprimierte Formate (Kapitel 79)](#hdr-uhd-und-komprimierte-formate-kapitel-79)
- [11. Weiterführende Dokumente](#11-weiterführende-dokumente)

</details>

## Einrichten: Netzwerk, Zusatzfunktionen, Zertifikate

- **Freischaltungen für die IT:** `make ports` (auch bei jedem `make start`, Datei `.run/netzwerk-freischaltungen.txt`).
  Handy als Kamera: `docs/INSTALLATION.md` §4a.
- **Automatische Untertitel** nachrüsten: `make subtitles`, dann `deploy/subtitle-asr/import.sh` (§4b).
- **Variablen und Zertifikate:** `deploy/dev/omp.env`; Anleitung `docs/betrieb/ABSICHERN.md`.

Eigene Handbücher für fertige Arbeitsplätze: [Radio-Moderationsplatz](HANDBUCH-RADIOPLATZ.md) · [Fernseh-Mehrkanalplatz](HANDBUCH-FERNSEHPLATZ.md).

## 1. Anmelden

Beim Öffnen von `http://localhost:8000` (bzw. der URL, unter der der
Orchestrator erreichbar ist) erscheint zuerst die Anmeldemaske:

![Anmeldemaske](screenshots/login.png)

Nutzername/Passwort vergibt der Administrator über die
Administration-Ansicht (Abschnitt 7). Auf einer Neuinstallation gibt es noch keinen Nutzer: zuerst in der
Administration selbst einen Administrator anlegen (vom Rechner des
Orchestrators aus, siehe `HANDBUCH.md` Abschnitt 3).

Nach erfolgreicher Anmeldung bleibt die Sitzung angemeldet (Token im
Browser gespeichert), bis auf „Abmelden" geklickt wird oder das Token
abläuft. Wird der Nutzer gelöscht oder sein Passwort geändert, endet die
Sitzung sofort. Neue Passwörter brauchen mindestens 10 Zeichen und dürfen den
Nutzernamen nicht enthalten.

**Zu viele Fehlversuche:** Nach 5 falschen Anmeldungen mit demselben Namen von
derselben Adresse aus (und bei sehr vielen Fehlversuchen einer Adresse) kommt
„too many failed login attempts“; nach etwa 15 Minuten geht es wieder. Von
einer anderen Adresse aus ist der Nutzer dadurch nicht gesperrt.

### 1.1 Sprache (Deutsch/English)

Oben rechts (neben der Verbindungsanzeige) und im Nutzer-Widget unten rechts
wechselt die Auswahl **DE/EN** die Oberfläche; die Seite lädt dabei neu. Die
Wahl gilt pro Browser, ohne Wahl richtet sich die Sprache nach dem Browser
(Deutsch, sonst Englisch).

**Stand:** Die gesamte Orchestrator-Oberfläche (alle Tabs, Administration,
Dialoge, Operator-Konsole) und alle Node-Oberflächen sind zweisprachig. Auch
Node-Katalog, Node-Optionen und die Betriebswerte unter Einstellungen
erscheinen in der gewählten Sprache; bekannte Meldungen des Servers
(Fehler, Platzierungsgründe, Trigger-Protokoll) werden bei Englisch
übersetzt, unbekannte bleiben deutsch. Die Handy-Seiten des WebRTC-Gateways
(Kamera/Monitor) folgen der Browsersprache (oder `?lang=en`). **Noch
deutsch:** Meldungen und Beschreibungen, die ein Node selbst erzeugt,
Workflow-Namen/-Beschreibungen und Audio-Gruppennamen aus Ihren Daten.
Die beiden Handbücher gibt es auf Deutsch und Englisch (`BENUTZERHANDBUCH.md`/`USER-MANUAL.md`, `HANDBUCH.md`/`MANUAL.md`).

### 1.2 Falsche Eingaben

Passt ein Wert nicht zum Feld (Adresse, Uhrzeit, Datum, Zahl, JSON, ffmpeg-Argument …), bekommt das Feld einen roten Rahmen
mit Begründung und der Wert wird nicht übernommen. „Speichern“ reagiert erst, wenn alle Felder stimmen. Lehnt ein Node einen
Wert ab, bleibt die Eingabe stehen, damit man sie korrigieren kann.

## 1a. Übersicht (Startseite für Administratoren)

Wer Administratorrechte hat, landet nach der Anmeldung auf dem Reiter **Übersicht**. Oben steht der Gesamtzustand
(grün: alles in Ordnung, gelb: läuft mit Hinweisen, rot: kritische Störung), darunter acht Karten:

| Karte | Inhalt | „Öffnen“ führt zu |
|---|---|---|
| Jetzt zu tun | offene, nicht quittierte Alarme | Alarme |
| Störungen der letzten Stunde | Warnungen und Fehler, gleiche zusammengefasst; „[offen]“ = besteht noch; Fehlermeldungen aus Logs je Fehlercode | Administration → Zeitleiste |
| Speicher | Ablageorte mit freiem Platz (gelb unter 10 %, rot unter 5 %), Systemplatte, Austauschspeicher | Administration → Support |
| Hosts | online, Prozessor und Arbeitsspeicher | Hosts |
| Produktionen | aktive und gestörte Workflows, nächste Starts | Workflows |
| Medienfunktionen | abgestürzte oder neu gestartete Instanzen, auffällige Nodes | Health |
| Hauptkontrollraum | Events auf Sendung, im Test, geplant | MCR |
| System | letzte Sicherung (gelb nach 48 Stunden), Befunde des Selbsttests | Administration → Support |

Die Seite aktualisiert sich alle 20 Sekunden (Selbsttest und Sicherungen jede Minute), solange sie sichtbar ist.
„nicht abrufbar“ heißt: Diese Angabe ließ sich nicht laden — es heißt nicht, dass alles in Ordnung ist.

## 2. Der Flow Editor

Der Flow Editor ist die zentrale Ansicht: links der **Node-Katalog**
(alle Node-Typen, die auf dieser Installation gestartet werden können),
rechts die **Arbeitsfläche** mit den bereits laufenden Instanzen als
Kacheln. Jeder Katalog-Eintrag zeigt zusätzlich eine kurze
Funktionsbeschreibung, eine grobe Lasteinschätzung (z. B. „~ gering,
konstant") und, sobald der Typ mindestens einmal lief, eine gemessene
CPU-/RAM-Hausnummer („typisch 47–56 % CPU · 34 MB RAM") — hilfreich, um
vor dem Start abzuschätzen, was eine weitere Instanz kostet. Das
Suchfeld über der Liste filtert nach Name/Typ, ohne die Seite neu zu
laden.

![Flow Editor mit laufenden Instanzen](screenshots/flow-editor.png)

**Hardware im Host-Kopf:** In der Host-Ansicht steht unter dem Namen jedes Hosts eine graue Zeile mit seiner Ausstattung, z. B. „8 Kerne · GPU · 2× Capture“ (Kerne, GPU – bei mehreren „2× GPU“ –, gemeldete Capture- und Ausgabekarten). Der Tooltip nennt die Kartentypen. Fehlt eine Angabe, hat der Host das nicht gemeldet.

**Legende der Verbindungen:** Unten links auf der Arbeitsfläche erklärt ein kleines, einklappbares Feld die Linienfarben: Cyan = aktiv (Medium fließt), Grau-Blau = angelegt, aber nicht aktiv, Weiß = ausgewählt, Violett gestrichelt = Domain-Brücke, Rot gestrichelt = MXL über eine Hostgrenze (Warnung). Der Zustand (auf/zu) wird im Browser gemerkt.

**Gemessener Zustand der Leitungen:** Der Orchestrator sieht alle 2 Sekunden im gemeinsamen Speicher nach, ob wirklich etwas ankommt. An einer Leitung steht dann bei Abweichung ein kurzer Text:

| Darstellung | Bedeutung | Was tun |
|---|---|---|
| Rot, lang gestrichelt „steht seit …“ | Es floss und kommt seit mindestens 5 s nichts mehr | Quelle prüfen (Signal, Prozess) |
| Rot, gepunktet „niemand schreibt“ | Der Flow ist da, aber kein Prozess schreibt | Quelle neu starten |
| Gelb, gestrichelt „5 statt 25/s“ | Es kommen weniger Bilder an als vorgesehen | Rechnerlast und Quelle prüfen; bei Nodes im Sparbetrieb gewollt |
| Gelb, gepunktet „noch keine Daten“ | Verbunden, aber noch nie etwas geschrieben | Quelle prüfen |
| Grau, fein gepunktet | Nicht gemessen (z. B. Flow auf einem anderen Rechner) | Keine Aussage — nicht als „in Ordnung“ lesen |

Der Tooltip der Leitung zeigt Soll- und Ist-Rate. Die Rate ist eine Stichprobe: dauerhafte Drosselung sieht man sicher, einzelne verlorene Bilder nur zufällig. Ton und Daten haben keine Rate. Verbindungen über das Netz oder den Bus werden nicht gemessen. Ein gemeldetes Problem des Nodes (rot mit ⚠) hat Vorrang. Für Administratoren: `GET /api/v1/diag/flows` liefert die Rohwerte.

Wenige Bilder, die ohnehin niemand liest, erscheinen als **„gedrosselt: kein Leser“** (blau) statt als Verlust. Wechsel stehen auf der **Zeitleiste**. Ein Alarm entsteht nur, wenn eine Alarmregel die Art ausdrücklich nennt: „Quelle liefert kein Signal“ (nach 15 s, einer je Quelle) und „Ablauf im Node hängt“.

Nimmt ein Empfänger eine Quelle nicht an (falsches Format), ist die Leitung rot mit **„Empfänger lehnt ab“**; der Grund steht an der Kachel. In der Legende blendet **„Messwerte an allen Leitungen“** auch die Werte der gesunden Leitungen ein. Flows auf anderen Rechnern werden über deren Host-Agent gemessen (Agent neu genug, sonst „nicht gemessen“).

**„n verloren/min“** an einer Leitung bedeutet: Der Empfänger hat in der letzten Minute so viele Bilder oder Tonblöcke nicht bekommen oder nicht weitergeben können, auch wenn die Quelle selbst läuft. Alle Zähler je Ein- und Ausgang stehen unter `/metrics` (`omp_port_…`) und in `GET /api/v1/diag/flows`.

Braucht ein Node für die Bearbeitung eines Bildes wiederholt länger als eine Bildperiode, steht an seiner Kachel **„Rechenzeit über dem Budget“** (gemessen bei Nodes mit eigener Bildbearbeitung, z. B. virtuelles Studio). Werte unter `omp_work_ms` in `/metrics`. Bei Tonbearbeitung (z. B. Raumhall) fängt der Puffer einzelne langsame Blöcke auf: gemeldet wird erst bei Ausreißern über 20 ms oder wenn der Block dauerhaft nicht in 10 ms passt.

**Recorder:** Fehlte während einer Aufnahme etwas beim Lesen der Quellen, liegt neben der Datei `<Name>.gaps.json` (Zeitpunkt ab Aufnahmebeginn, Eingang, Anzahl Bilder/Tonblöcke), und beim Stopp erscheint ein Hinweis. Ohne Lücke entsteht keine Datei.

### „Warum kommt hier nichts an?“

In der Node-Diagnose (🩺 an der Kachel) steht zuoberst die Antwort: ein Satz, die Ursache, wie sicher sie ist, und ein bis vier Handgriffe. Gesucht wird vom Node rückwärts bis zur ersten Stelle, an der etwas hineingeht, aber nicht herauskommt. Aufklappbar: die Kette, die Belege und was kurz davor geändert wurde (nie als Ursache behauptet).

**Fälle an ein anderes System melden:** Sind `OMP_INCIDENT_WEBHOOK_URL` und `OMP_INCIDENT_WEBHOOK_SECRET` gesetzt, meldet die Plattform jeden neuen und jeden von selbst beendeten Fall als `POST` mit JSON (`version`, `event` = `opened`/`closed`, `id`, `rule`, `severity`, `openedAt`, `node`, `headline`, `cause`, `affected`, `occurrences`). Der Empfänger prüft `X-OMP-Signature` = `sha256=` HMAC-SHA256 über `<X-OMP-Timestamp>.<Rumpf>`. Ohne Geheimnis wird nichts verschickt; von Hand geschlossene Fälle werden nicht gemeldet.

**KI-Zugang:** Die Werkzeuge `omp_why` und `omp_list_incidents` lesen dieselben Antworten (ohne Notizen).

**„Passt das?“** Der Startdialog des Flow-Editors vergleicht, was dieser Node-Typ auf diesem Rechner bisher an CPU gebraucht hat (Höchstwerte je Stunde, 95. Perzentil), mit der aktuellen Last: passt, wird knapp (ab 70 % Summe), passt voraussichtlich nicht (ab 90 %). Die Werte wachsen im Betrieb mit; vorher steht dort „noch keine Erfahrungswerte“. Es wird nur gewarnt, nie gesperrt. Format und Auflösung werden dabei nicht unterschieden.

### Analyse (Administration → Wartung → Analyse)

Für den 2nd Level: Node wählen (oder aus einem Störungsfall bzw. „Warum?“ → „Verlauf ansehen“ hineinspringen). Gezeigt werden der Weg von den Quellen bis zu diesem Node und darunter die Messreihen auf **einer gemeinsamen Zeitachse**: Rate und Verlust je Anschluss, Rechenzeit, CPU, Arbeitsspeicher, gemeinsamer Speicher.

- Zeitraum 15 min bis 24 h; mit der Maus einen Bereich ziehen vergrößert ihn. Der Zeitraum steht in der Adresse.
- Die graue Fläche ist der übliche Bereich dieser Tageszeit; „Gleichzeitig auffällig“ nennt die Reihen außerhalb. Das zeigt Gleichzeitigkeit, keine Ursache. Der Vergleich braucht 7 Tage Messwerte.
- Kurze Striche oben sind Ereignisse (Start, Stopp, Verbindung, Bedienung), rot und durchgezogen sind Störungen.
- Eine Lücke in der Kurve heißt „nicht gemessen“; es wird nichts ergänzt.
- **Bildgenau** zeigt aus dem Flugschreiber der Nodes die letzten 60 s Bild für Bild: an welcher Station ein Bild fehlt, ausgelassen oder abgewiesen wurde. Läuft die Kette über zwei Rechner, gelten die Zeitabstände nur bei synchroner Uhr. Beim **Einfrieren** wird der Flugschreiber der Kette mitgespeichert.
- **Hier messen** startet für 15 Minuten ein Messgerät (Scope) an einer Leitung der Kette, höchstens zwei zugleich und nicht auf einem stark ausgelasteten Rechner. Es erscheint im Flow Editor als „Messpunkt …“ und verschwindet von selbst. Achtung: Es liest mit und beendet dadurch den Sparbetrieb dieser Leitung.
- **CSV** speichert die Reihe mit Zeit in UTC. **Marke setzen** und **Einfrieren** halten den Augenblick fest.
- 10-s-Werte bleiben 2 Stunden, Minutenwerte 24 Stunden im Arbeitsspeicher; ein Neustart des Orchestrators leert sie.

**Leitungsprobe vor der Sendung** (unten in der Analyse): „Einspeisen bei“ wählt einen Node mit freien Bild- und Ton-Eingängen, „Messen am Ausgang von“ einen Node dahinter. Die Plattform startet Prüfquelle und Messgerät, prüft Ankunft, Laufzeit und Bild-Ton-Versatz, hält das Ergebnis als Marke in der Zeitleiste fest und baut alles wieder ab. Sie ist gesperrt, solange ein beteiligter Node auf Sendung ist oder der Tally-Stand noch unbekannt ist (die ersten 25 s nach einem Neustart). Ein Mischer gibt das Signal nur weiter, wenn der Eingang dort angewählt ist.

**Hinweise zu Bild und Ton:** Die Nodes sehen zweimal je Sekunde stichprobenartig ins Bild und messen den Tonpegel. „Warum?“ und die Analyse nennen dann die erste Station, ab der das Bild steht oder dunkel ist bzw. kein Ton mehr zu hören ist. Es sind **Hinweise**, keine Fehlermeldungen: Ein Testbild steht auch, und eine Stummschaltung ist Absicht. Sie alarmieren nie. Gemessen wird nur auf unkomprimierten Wegen.

Ist der gemeinsame Speicher zu 90 % belegt, nennt „Warum?“ das als Ursache; dazu gibt es die Alarmart „Gemeinsamer Speicher fast voll“ (abonnierbar).

### Störungsfälle und Übergabe an den 2nd Level

Oben in der Alarmansicht steht **ein Fall je Ursache**, auch wenn viele Stellen betroffen sind. Ein Fall entsteht, wenn die Störung 15 s anhält (bloßer Datenverlust: 30 s), zeigt „erholt sich“, sobald sie vorbei ist, und gilt 2 Minuten später als erledigt. Kommt sie binnen 10 Minuten wieder, ist es derselbe Fall („2-mal aufgetreten“).

- **Hat geholfen / Hat nicht geholfen:** ab 5 Rückmeldungen zeigt die Karte, wie oft die Handgriffe geholfen haben.
- **Notiz:** was geprüft oder beobachtet wurde.
- **An 2nd Level übergeben:** erstellt eine Datei mit Ursache, Verlauf, Messwerten, Zeitleiste und Logs (Kennwörter und Schlüssel geschwärzt). `LIESMICH.txt` fasst den Fall auf einer Seite zusammen. Es wird nichts verschickt; das Herunterladen braucht Administratorrecht.
- **Erledigt:** schließt den Fall von Hand. Er öffnet erst wieder, wenn die Störung weg war und neu auftritt.

Geschlossene Fälle werden 180 Tage aufbewahrt (einstellbar unter Administration → Einstellungen).

In diesem Beispiel sind auf der Arbeitsfläche sichtbar:

- **Source → Viewer** — eine Testquelle (Farbbalken + Testton), per
  Kante mit einem Viewer verbunden; das bunte Farbbalkenbild in der
  Viewer-Kachel ist eine **echte**, laufende MJPEG-Vorschau, kein
  Platzhalter.
- **Switcher** — noch unverbunden, zeigt aber bereits seinen
  verfügbaren Anschlusspunkt.
- **Regie 1** — ein laufender Workflow (Abschnitt 4): erscheint am
  Root immer als **eine** kollabierte Kachel, unabhängig vom Status;
  Doppelklick öffnet ihn zum Bearbeiten/Betrachten seiner Rollen.
- **omp-registry** — der Orchestrator selbst als NMOS-Node (Registry-
  Housekeeping, keine Medienfunktion).

### 2.0 Einen bestimmten Node suchen

In der Leiste oben im Flow Editor steht rechts das Feld **„Node suchen…“**. Sie tippen einen Teil des Namens (oder der ID); mehrere Wörter müssen alle passen, Groß-/Kleinschreibung ist egal. Die Trefferliste zeigt zu jedem Node, in welcher Gruppe er liegt. Mit **Pfeiltasten + Enter** oder per Klick springt der Editor in die passende Gruppe, wählt den Node aus und zentriert die Ansicht darauf. **Esc** leert die Suche. Gehört ein Node zu einem laufenden Workflow und ist auf der Hauptebene zu einer Kachel zusammengefasst, meldet ein Hinweis, dass er in dieser Ansicht ausgeblendet ist. (Das Suchfeld links in der Palette durchsucht dagegen die *Katalogeinträge*, die Sie neu starten können.)

### 2.1 Eine Instanz starten

Im Node-Katalog links steht jeder Node-Typ als Karte mit **Namen, Beschreibung und einem „Starten …"-Knopf**. Der Knopf öffnet den **Startdialog**:

- **Name (optional):** Wer einen Namen einträgt, bekommt die Instanz unter diesem Namen (statt „Typ (Kurz-ID)") — er erscheint auch als Quellen-/Senken-Name in Kreuzschienen und Mischer-Auswahllisten. Die Instanz-ID bleibt davon unberührt.
- **Zielhost** (nur, wenn es Host-Agents gibt), mit Online-Anzeige und der Profil-Ampel (typischer CPU-/RAM-Bedarf, freie Kapazität des gewählten Hosts).
- **I/O-Port** (nur DeckLink): Eingang oder Ausgang.
- **Einstellungen:** alle einstellbaren Optionen des Node-Typs (dieselben wie unter Administration → Einstellungen), nach Gruppen geordnet. Nur ausfüllen, was für **diese Instanz** abweichen soll; ein leeres Feld übernimmt den Wert des Node-Typs bzw. den Standard (steht im Feld). Ungültige Werte meldet der Dialog sofort und bleibt offen.

„Starten" startet die Instanz mit genau diesen Werten schon beim ersten Start (sie stehen danach als Instanz-Werte unter Administration → Einstellungen). Escape oder „Abbrechen" verwirft den Dialog. Die Instanz erscheint nach kurzer Zeit als neue Kachel auf der Arbeitsfläche und im Katalogeintrag mit CPU-/RAM-Werten und einem „Stop"-Knopf. Im Bearbeiten-Modus eines gestoppten Workflows heißt der Knopf stattdessen **„Als Rolle hinzufügen"** und fügt die Rolle ohne Dialog hinzu.

Fremdfunktionen aus dem Projekt mxl-stack (Test Player, Colour Corrector, SRT Gateway) lassen sich als Container-Nodes importieren und bringen ihre eigene Weboberfläche mit: siehe `docs/funktionen/MXL-STACK-FUNKTIONEN.md`. Am einfachsten geht der Import über **Administration › Funktionsverzeichnis**.

### 2.2 Verbinden (Routing)

Von einem Ausgangs-Anschlusspunkt (rechter Rand einer Kachel) auf einen
Eingangs-Anschlusspunkt (linker Rand einer anderen Kachel) ziehen. Das
erzeugt im Hintergrund eine echte NMOS-IS-05-Verbindung — die Zielnode
öffnet den entsprechenden MXL-Flow und beginnt sofort zu lesen. Eine
aktive Verbindung wird als farbige Linie zwischen den Kacheln
dargestellt (im Screenshot oben: Source → Viewer, cyan/aktiv).

**Tags der Anschlüsse bearbeiten (🏷):** Der Knopf 🏷 im Kachelkopf öffnet
einen Editor für die Tags der Ports dieser Kachel. Oben wählst du den
Port aus (→ Ausgänge/Sender, ← Eingänge/Receiver). Darunter stehen deine
eigenen Tags als Chips (mit × entfernen); neue Tags tippst du ein und
bestätigst mit Enter oder „+“ (Format `domain.name`, z. B.
`role.commentator`, Kleinbuchstaben, höchstens 32 je Port). Grau stehen
die automatischen Tags: ⓘ aus Medientyp/Kanalzahl abgeleitet, ◌ vom Node
gemeldet — sie lassen sich nicht ändern. Erst **Speichern** schreibt die
Liste (ersetzt die bisherigen eigenen Tags des Ports); **Abbrechen**, Esc
oder ein Klick daneben verwirft. Solange Änderungen ungespeichert sind,
ist die Portwahl gesperrt. Benötigt das Recht *Konfigurieren*. Die Tags
steuern tag-basierte Schaltungen (X/Y-Panel, Playout-Quelle „Live nach
Tags“). Sie gelten pro Node und Port-Name: bei Workflow-Rollen bleiben
sie über Neustarts erhalten, bei ad hoc gestarteten Instanzen gehen sie
mit der Instanz verloren.

### 2.3 Layout

**„Optimal anordnen"** räumt die aktuelle Ebene auf und passt sie ein: Verbundene Kacheln stehen nach Signalfluss
(Quellen links), unverbundene darunter als Raster (Ordner, gestörte, laufende, gestoppte zuerst). In der Host- und
Domain-Ansicht stehen je Zone die verbundenen Kacheln in Flussrichtung nebeneinander (Quellen links), die
unverbundenen darunter als Raster (bis vier Spalten, die Zone wird bei Bedarf breiter); eine Zone mit vielen Workflows wird dafür
verbreitert, ihr Bereich „Workflows" wird mehrspaltig. Wer eine Zone von Hand breiter zieht, bekommt dieselbe
Mehrspaltigkeit. „Optimal anordnen" ersetzt die früheren Knöpfe „Auto-Anordnen" und „Lücken schließen" — eine von
Hand gelegte Reihenfolge wird dabei neu bestimmt. **Beim ersten Öffnen eines Workflows oder einer Gruppe läuft „Optimal anordnen“
von selbst**; danach erscheint die Ebene so, wie du sie verlassen hast (auch nach Stoppen und Neustarten des Workflows).

**Ordner für Workflows.** Damit der Root bei vielen Workflows übersichtlich bleibt:

- **„Ordner …"** öffnet eine Liste aller Workflows; je Zeile den Ordnernamen eintragen (neuer Name = neuer Ordner,
  leeres Feld = kein Ordner) und speichern. Im freien Plan und in der Zonenansicht lässt sich ein Workflow auch
  direkt auf eine Ordner-Kachel ziehen.
- Ein Ordner sieht wie eine violette Aktenmappe mit Reiter aus: rechts oben die Anzahl, je Workflow ein Kästchen
  in seiner Zustandsfarbe (gestörte blinken; mit der Maus darüber erscheinen Name und Zustand des Workflows), darunter z. B. „2 laufend · 1 gestört"; läuft oder stört etwas, nimmt
  auch der Rahmen diese Farbe an. Doppelklick öffnet ihn; dort gibt es „Umbenennen", „Ordner auflösen"
  (die Workflows bleiben) und „Ordner verlassen". Es gibt eine Ordnerebene; ohne Workflows verschwindet ein Ordner.
- Der Umschalter **„Laufende im Root: An/Aus"** (wie Host- und Domain-Ansicht) stellt laufende und gestörte Workflows zusätzlich neben ihren Ordner.
- **Ordner aus Kategorien:** Im Auswahlfeld **„Ordner: eigene / Kategorien"** lassen sich stattdessen die
  Kategorien der Workflows als Ordner verwenden. „Zuordnen …" und das Ziehen auf einen Ordner ändern dann die
  Kategorie, „Umbenennen" benennt sie überall um, „Ordner auflösen" nimmt sie bei allen Workflows des Ordners weg.

**Kategorien pflegen** („Kategorien …", im Flow Editor und in der Workflow-Ansicht, Recht „Konfigurieren"):
Kategorien hinzufügen, umbenennen oder löschen. Umbenennen und Löschen wirken auf alle Workflows der eigenen
Organisation; zwei gleiche Namen werden zusammengeführt (z. B. „demo" und „Demo"). Gelöscht wird nie ein Workflow.

„Alle einpassen" (oben rechts) zentriert und skaliert die Ansicht auf
alle vorhandenen Kacheln. Kachel-Positionen werden pro Nutzer
gespeichert. Früher gab es unten links einen Knopf „Snapshot speichern";
er ist entfallen. Bereits vorhandene Szenen erscheinen weiterhin als
Knöpfe unten links und lassen sich per Klick anwenden. Das „×“ neben einer
Szene löscht sie nach Rückfrage endgültig (Recht „Konfigurieren“). Ohne
gespeicherte Szenen bleibt die Leiste ausgeblendet.

### 2.4 Gruppieren

Mehrere Kacheln lassen sich zu einem einklappbaren Makro-Block
zusammenfassen — praktisch für einen ganzen Regieplatz, der im Root-
Graphen dann nur noch als **eine** Kachel erscheint:

1. Erste Kachel anklicken, weitere mit **Umschalt+Klick** dazu wählen
   (mindestens zwei).
2. Taste **G** drücken, Namen der Gruppe eingeben.

![Gruppierte Kacheln als ein Makro-Block](screenshots/gruppen.png)

Im Beispiel wurden „Source" und „Switcher" zur Gruppe „Quellenblock"
zusammengefasst — deren Ein-/Ausgänge werden an der Gruppen-Kachel nach
außen durchgereicht (hier: die vier Ports der Source, unverändert
erreichbar), die übrigen, nicht gruppierten Kacheln (Viewer, Regie 1,
omp-registry) bleiben unverändert sichtbar.
Doppelklick auf eine Gruppen-Kachel „betritt" sie (Breadcrumb-Pfad oben
links); „Gruppe auflösen" dort macht die Gruppierung wieder rückgängig.
„Als Workflow speichern" innerhalb einer Gruppe legt aus ihr direkt ein
startbares Workflow-Objekt an (Abschnitt 4).

**Gruppen innerhalb eines Workflows.** Auch im geöffneten Workflow lassen sich Kacheln zusammenfassen, beliebig
ineinander (bis 16 Ebenen):

- **Umschalt + Aufziehen** wählt mindestens zwei Rollen oder Gruppen, dann **„Gruppieren"** oder Taste **G**.
- **Doppelklick** öffnet die Gruppe; der Pfad oben führt zurück. Dort gibt es **„Umbenennen"** und **„Gruppe
  auflösen"** (Rollen und Untergruppen rücken eine Ebene nach oben).
- Die Gruppen stehen in der Workflow-Definition und damit in jedem Export. Erst **„Speichern"** bzw. **„Im
  Workflow speichern"** übernimmt eine Änderung. Auf Start, Verbindungen und Einstellungen wirken sie nicht.
- Verbindungen, die aus einer geöffneten Gruppe hinausführen, sind dort nicht gezeichnet; man sieht sie eine
  Ebene höher an der Gruppen-Kachel.
- Ein neu gestarteter Node in einem laufenden Workflow lässt sich nach dem Speichern gruppieren.
- „Als Workflow speichern" nimmt die Untergruppen der Gruppe mit.

### 2.5 Host-Ansicht (Zonen für Mehr-Host-Betrieb)

Sobald mehr als ein Host registriert ist (Abschnitt 8), zeigt der Flow
Editor auf der Arbeitsfläche automatisch **Host-Zonen** an — je ein
Rechteck pro Host, mit Label, Online-Punkt und live CPU-/RAM-Anzeige im
Zonen-Kopf, dazu eine feste Zone „Orchestrator-Host (lokal)" für lokal
gestartete Instanzen und eine Zone „Unzugeordnet" für Nodes ohne
Instanz-Launcher-Zuordnung. Jede Node-Kachel liegt sichtbar in der Zone
des Hosts, auf dem sie tatsächlich läuft. Eine B5-Gruppe (Abschnitt 2.4)
bekommt ebenfalls eine Zone — eindeutig, wenn alle ihre Mitglieder auf
demselben Host laufen, sonst landet sie in einer eigenen Sammelzone
„Gruppen über mehrere Hosts":

![Host-Zonen: zwei Hosts, eine hostübergreifende Gruppe, eine über eine Zonengrenze gewarnte MXL-Verbindung](screenshots/host-zonen.png)

In diesem Beispiel läuft die Quelle „Source" auf dem entfernten Host
„Studio 2 (Remote)" (live CPU/RAM im Zonen-Kopf), während ihr Viewer
weiterhin lokal läuft. Die Gruppe „Quellenblock" aus Abschnitt 2.4
enthält Mitglieder auf unterschiedlichen Hosts und erscheint deshalb in
der Sammelzone rechts.

Der Knopf **„Host-Ansicht: An/Aus"** (oben rechts, nur im Root-Graphen
sichtbar) schaltet die Zonen manuell um; unterhalb von zwei
registrierten Hosts bleibt sie standardmäßig aus. Positionen innerhalb
einer Zone lassen sich frei verschieben — dieses Layout wird getrennt
vom normalen freien Layout gemerkt: Ausschalten stellt die Kachel-
Positionen von vor dem Einschalten unverändert wieder her. Ein ▾/▸-
Symbol im Zonen-Kopf klappt eine einzelne Zone samt ihrer Kacheln ein
(zeigt dann nur noch die Anzahl der enthaltenen Kacheln) — praktisch,
um bei vielen Hosts die Übersicht zu behalten.

**Gemerkte Ansicht:** Der Flow Editor öffnet so, wie Sie ihn verlassen haben: freie Ansicht,
Host- oder Domain-Ansicht und die zuletzt geöffnete Gruppe. Das wird wie das Kachel-Layout auf
dem Server gespeichert und gilt damit für alle, die dieselbe Installation bedienen.

**Kanten-Warnstil:** MXL ist host-lokal (gemeinsamer Shared Memory) —
eine Verbindung, deren Sender MXL-Transport nutzt und deren beide
Kacheln in unterschiedlichen Zonen liegen, funktioniert medienseitig
nicht und wird deshalb gestrichelt in Warnfarbe gezeichnet (im
Screenshot: die Verbindung zwischen „Source" auf „Studio 2" und dem
lokalen „Viewer"). Das ist ein Hinweis, keine Sperre — für echte
Hostgrenzen-Übertragung ST 2110, den SRT-Gateway oder MXL-Fabrics
(Abschnitt „Related project"/`HANDBUCH.md` §9.3) statt einer direkten
MXL-Kante verwenden.

**Begleiteter Host-Umzug per ⇄-Knopf:** an einer **eigenständigen** (nicht
zu einem Workflow gehörenden) Node-Kachel erscheint bei aktiver Host-
Ansicht der Knopf ⇄ im Kachelkopf. Er öffnet eine Liste der anderen
Hosts; nach der Wahl erscheint ein Bestätigungsdialog; nach Bestätigen wird die Instanz auf dem Zielhost
neu gestartet und ihre bestehenden Verbindungen werden automatisch neu
hergestellt (Zuordnung über Port-Rolle, nicht über die alte ID, die
sich beim Neustart ändert). Für Rollen innerhalb eines laufenden
Workflows gibt es diese Funktion in dieser Ansicht noch nicht — ein laufender
Workflow zeigt sich in der Host-Ansicht immer als eine kollabierte
Kachel (Abschnitt 2), einzelne Rollen erscheinen dort nicht individuell
zonierbar. Die kollabierte Kachel selbst liegt aber in der zu ihren
Rollen passenden Zone (bei uneinheitlichen Hosts in der Sammelzone
„Gruppen über mehrere Hosts" oben) — nur das Hineinziehen einer
einzelnen Rolle in eine andere Zone fehlt noch.

### 2.6 Welche Funktion ist welcher Node?

Die Namen sind die Kacheln im Node-Katalog. „Handbuch“ heißt: beschrieben im [Betriebshandbuch, Abschnitt 9](HANDBUCH.md#9-microservices-im-überblick).

**Quellen und Eingänge**

| Node | Wofür | Anleitung |
|---|---|---|
| Source | Testbild und Testton | [2.1](#21-eine-instanz-starten) |
| HLS Source | HLS-Strom aus dem Netz | [10c-2b](#10c-2b-hls-eingang-webquelle-cdn-feed) |
| Device Hub | Geräte am Rechner (Kamera, Soundkarte) | [10c-2](#10c-2-lokale-geräte-als-quelle-anbieten-geräte-hub) |
| Capture Card | SDI-/IP-Capture-Karten | [10c-2](#10c-2-lokale-geräte-als-quelle-anbieten-geräte-hub) |
| GStreamer-Pipeline | Eigene GStreamer-Pipeline | [10c-2c](#10c-2c-eigene-gstreamer-pipeline) |
| WebRTC Gateway (Phone Camera) | Handy als Kamera | [10b](#10b-handy-kamera-webrtc-gateway) |
| Contribution Input (SRT) | Ankommende SRT-/RIST-Leitung | [10s](#10s-leitungseingang-srt) |
| ST 2110 Gateway (Ingest), AES67 Gateway (Source) | ST 2110 / AES67 empfangen | [10t](#10t-st-2110-empfang-bild-und-ton-gleichzeitig-halten) |
| SRT Gateway (Uplink), SRT Gateway (Downlink), Fabrics/RDMA Gateway (Receiver), Fabrics/RDMA Gateway (Sender) | Transport zwischen Standorten und Hosts | Handbuch |
| MXF Player, MXF Player (Direct, No Playlist), Channel Player | Dateien abspielen | [10d](#10d-playout-workflow-playout-mxf-player-mischer-monitor) |
| OGraf Graphics | Grafiken (Bauchbinde, Laufband) | [5e-3](#5e-3-grafikvorlagen-ograf-und-child-events) |
| TAMS Playback, Replay | Wiedergabe aus dem Medienspeicher, Replay | [10k](#10k-replay-wiederholungen-aus-laufenden-aufnahmen) |

**Mischen und Verarbeiten**

| Node | Wofür | Anleitung |
|---|---|---|
| Video Mixer M/E, Switcher | Bild mischen und umschalten | [9](#9-operator-konsole-regieplatz) |
| Audio Mixer | Audiomischpult | [10a](#10a-audiomischer-konsole) |
| Studio Mixer (Low Latency) | Studio-Mischer mit niedriger Latenz | [10i](#10i-studio-mischer-mit-niedriger-latenz-moderation-konferenz-in-ear) |
| Virtual Studio | Person mit oder ohne Farbwand in ein virtuelles Studio setzen | [10c-7](#10c-7-virtuelles-studio-mit-oder-ohne-farbwand) |
| Scaler | Format und Bildrate wandeln | Handbuch |
| Normalizer (House Format), Normalizer (copy only, reference provider), A/V Delay, Audio Splitter (Multichannel), Audio Matrix | Leitungen ins Hausformat bringen | [10r](#10r-hauptkontrollraum-mcr-leitungen-ins-hausformat-bringen) |
| Playout Buffer | Ausgang gegen Aussetzer puffern | [10f](#10f-playout-puffer-ausgangs-anker-eines-workflows) |
| MXL Domain Bridge | Flows zwischen MXL-Domains | Handbuch |

**Ausgänge, Aufnahme, Überwachung**

| Node | Wofür | Anleitung |
|---|---|---|
| Viewer, Audio Monitor | Ansehen und abhören | [2.2](#22-verbinden-routing) |
| Automatic Multiviewer, Multiviewer | Mehrbild-Ansicht | [10c-3c](#10c-3c-multiviewer-layout-pegel-raster-kacheln-schalten) |
| Scope (Measurement) | Messgerät und Signalüberwachung | [10](#10-messgerät-scope) |
| Recorder | Aufnahme in eine Datei | [5d](#5d-stream-ingest-geplante-live-aufnahme) |
| TAMS Recording, TAMS Retention | Aufnahme in den Medienspeicher, Aufbewahrung | [10j](#10j-aufnahme-und-wiedergabe-mit-einem-medienspeicher-tams) |
| Streaming-Ausgang | RTMP, HLS, DASH | [10l](#10l-streaming-ausgang-rtmp-hls-dash) |
| Return Feed (SRT/RIST) | Rückleitung zum Veranstaltungsort | [10u](#10u-rückleitung-zum-veranstaltungsort) |
| ST 2110 Gateway (Output), AES67 Gateway (Sink) | ST 2110 / AES67 ausgeben | Handbuch |
| WebRTC Gateway (Phone Monitor) | Rückbild aufs Handy | [10b](#10b-handy-kamera-webrtc-gateway) |
| Tally Gateway (TSL-UMD) | Tally an fremde Monitore | [10m](#10m-tally-an-fremde-monitore-und-multiviewer-tsl-umd) |

**Bedienen und Steuern**

| Node | Wofür | Anleitung |
|---|---|---|
| X/Y Panel (Crosspoint Matrix) | Kreuzschiene als Bedienpanel | [10c-3](#10c-3-xy-panel-jede-quelle-auf-jede-senke-schalten) |
| Playout Automation, Multichannel Desk (Playout) | Playlist-Automation, Mehrkanal-Platz | [10d](#10d-playout-workflow-playout-mxf-player-mischer-monitor) |
| SCTE-35 Generator | Werbeblöcke kennzeichnen | [10d-3](#10d-3-werbeblöcke-kennzeichnen-scte-35--scte-104) |
| News Cut | Rohschnitt für Nachrichten | [5c-3](#5c-3-news-cut-rohschnitt-über-mehrere-dateien) |
| Intercom | Sprechverbindungen | [10c-5](#10c-5-intercom-sprechverbindungen-für-regie-technik-kameras-studio-und-gäste) |
| PTZ Camera | PTZ-Kameras | [10c-6](#10c-6-ptz-kamera-steuern-schwenken-neigen-zoomen-voreinstellungen) |
| MIDI Gateway | Fahrfader-Pulte | [10g-2](#10g-2-midi-pulte-fahrfader-pult-am-audiomischer) |
| Video Follows Audio, Face Detection (Video Follows Audio) | Video folgt Audio | [10c-4](#10c-4-video-folgt-audio-kamera-schaltet-auf-den-sprecher) |
| Sign Language Avatar | Gebärdensprach-Avatar | [5g-2](#5g-2-gebärdensprach-avatar) |

**Radio und Studio**

| Node | Wofür | Anleitung |
|---|---|---|
| Audio Player (Radio), Segue Player (Radio), Radio Automation | Audiodateien und Sendeablauf | [5e-2](#5e-2-radio-sendeverzögerung-automation-studio-und-lautheit) |
| Audio Delay (Radio), Failover Switch | Sendeverzögerung, Havarieumschalter | [5e-2](#5e-2-radio-sendeverzögerung-automation-studio-und-lautheit) |
| Studio Logic, GPIO | Rotlicht, Cough, Kontakte | [5e-2](#5e-2-radio-sendeverzögerung-automation-studio-und-lautheit) |

## 3. Instanzen-Übersicht

Der Reiter **Instanzen** zeigt alle laufenden Node-Prozesse tabellarisch
mit Status, **Workflow** (z. B. „Playout MXF · Tonmischer“; „–“ = von Hand gestartet, gehört zu keinem Workflow), Host, CPU-Auslastung, RAM-Verbrauch, PID und der Anzahl
automatischer Neustarts nach einem Absturz:

![Instanzen-Übersicht](screenshots/instanzen.png)

Ein Prozess, der abstürzt, wird automatisch neu gestartet (mit einer
Bremse gegen Neustart-Schleifen) — die Neustarts-Spalte macht das
sichtbar, ohne dass man die Logs durchsuchen muss.

In der Spalte **Aktionen** hat jede Zeile drei Knöpfe:

- **Umbenennen** ändert den Anzeigenamen der laufenden Instanz — ohne
  Neustart und bei gleicher Instanz-ID. Der Node meldet den neuen Namen
  (samt seinen Sendern/Empfängern) innerhalb weniger Sekunden neu an; der Name
  bleibt auch nach Neustarts erhalten. Läuft der Node noch mit einem
  älteren Programmstand ohne diese Funktion, gilt der Name erst ab dem
  nächsten Neustart (Hinweis erscheint).
- **Neustart** beendet den Node-Prozess und startet ihn neu (nach Sicherheitsabfrage;
  die Ausgabe dieser Instanz wird kurz unterbrochen). Rollen laufender Workflows
  behalten ihre IDs; von Hand gestartete Instanzen bekommen eine neue Instanz-ID,
  Name, Host und Einstellungen bleiben.
- **Verschieben …** zieht die Instanz auf einen anderen Host (oder zurück auf
  „lokal"), nach einer Rückfrage.

Alle drei sind Administratoren vorbehalten.

**„Stop vorgemerkt“** steht bei Instanzen auf einem Remote-Host, der beim Stoppen nicht erreichbar war. Ob sie dort noch
laufen, ist unbekannt; der Stop wird nachgeholt, sobald der Host sich wieder meldet. Statt der drei Knöpfe gibt es dann
**Eintrag entfernen** (nach Rückfrage) — nur für Hosts gedacht, die dauerhaft weg sind: Läuft die Instanz dort doch noch,
läuft sie unverwaltet weiter.

Nach einem **System-Update** (Abschnitt 7, „System-Update") trägt eine
Instanz das Kennzeichen **„veraltet"**, wenn ihr Programm durch das Update
ersetzt wurde, der laufende Prozess aber noch den alten Stand ausführt.
Das gilt für Instanzen auf dem Orchestrator-Host genauso wie für Instanzen
auf Remote-Hosts. Ein Update startet nie selbstständig laufende Sendungen
neu; die Instanzen werden erst mit ihrem nächsten Neustart aktuell —
gezielt über „Veraltete Instanzen jetzt neu starten" im Reiter
System-Update.

## 3a. Signalweg (Quelle → Ziel nachverfolgen)

Der Tab **Signalweg** beantwortet die Frage „Läuft Quelle X wirklich bei
Ziel Y an – und wo bricht es?". Er zeigt den **Ist-Zustand** (die aktuell
aktiven Verbindungen), ändert aber nichts.

**„Warum kommt hier nichts an?“ — Alle Ziele auf einen Blick:** über den
Suchfeldern steht für **jedes Ziel** (Viewer, Recorder, Gateway … — jede Node
mit Eingängen und ohne Ausgang) eine Karte mit Ampelrand: grün = in Ordnung,
gelb = Hinweis, rot = Fehler, grau = es ist keine Quelle angeschlossen. Bei
einem Problem steht dort die **erste Fehlerstelle stromaufwärts** — die
Ursache, alles dahinter ist Folge — und darunter **„Was tun?“** in einem
Satz. „Kette zeigen“ öffnet die Einzelansicht dieses Ziels. Geprüft wird
nicht nur die Verbindung, sondern auch der Laufzeitzustand: Node offline oder
abgestürzt, Node läuft aber **liefert kein Bild oder keinen Ton**, **Bildrate
eingebrochen** oder **keine Bilder mehr** (Raten-Kennzahlen, soweit der Node
sie meldet), **mehrfach automatisch neu gestartet**, der **Host antwortet nicht**,
ist stark ausgelastet oder hat eine **nicht synchrone Uhr**.

![Signalweg: alle Ziele auf einen Blick — Monitor Schnitt rot mit der Ursache „Kamera 2 ist abgestürzt“ und „Was tun?“, Monitor Regie in Ordnung](screenshots/signalweg-diagnose.png)

1. **Quelle** wählen (ein Ausgang einer Node) und/oder **Ziel** wählen (eine
   Node „jeder Eingang" oder ein bestimmter Eingang). Die drei Felder
   sind **Suchfelder**: Klick öffnet die ganze Liste, Tippen filtert (alle
   Suchwörter müssen im Namen vorkommen, z. B. „mixer pgm"), Pfeiltasten +
   Enter wählen, Esc bricht ab, × bzw. ein leeres Feld löscht die Auswahl. **Es genügt eine
   Seite:** nur die Quelle zeigt alle Ketten, die von ihr ausgehen (jede bis
   zu ihrem letzten Glied); nur das Ziel zeigt alle Ketten, die dort
   ankommen (jede zurück bis zu ihrem Ursprung). Sind beide gewählt, werden
   die Wege dazwischen gezeigt.
2. Optional **über Node**: nur Wege, die durch diese Node laufen (auch
   zusammen mit nur einer Seite).
3. Darunter erscheint jeder gefundene Weg als Kette aus Karten: Node mit
   Host und Online-Status, dazwischen die Verbindung mit Format und
   Transport (z. B. „Video · MXL").
   Bildmischer und Umschalter haben keine eigenen Eingangs-Verbindungen;
   ihre gerade geschaltete Programmquelle wird als Eingang ergänzt, die
   Kette läuft also bis zur eigentlichen Quelle weiter.

Die Kopfzeile jedes Wegs sagt „in Ordnung", „mit Hinweisen" oder nennt die
**erste Fehlerstelle** (rot umrandet): Node offline oder abgestürzt,
Formate passen nicht (z. B. Audio → Video), MXL über Hostgrenzen
(Gateway nötig). Orange sind Hinweise, z. B. unterschiedliche Transporte.
**Meldungen der Nodes (BCP-008):** zusätzlich liest der Signalweg den
Status jeder Node. Meldet sie „Unhealthy" (rot) oder „PartiallyHealthy"
(orange), steht ihre Begründung an dieser Stelle der Kette — z. B. beim
Handy-Gateway „keine Sendesitzung: das Handy ist nicht verbunden" bzw.
„Sitzung steht, aber es kommen keine Bilder an", beim Handy-Monitor
„Handy nicht verbunden" oder „keine Quelle verbunden". Dafür melden das
Kamera-Gateway (als Sender) und der Handy-Monitor (als Empfänger) jetzt
BCP-008; ein Gateway ohne Handy steht deshalb auch im Health-Dashboard
rot.

**Bandbreite:** Eine einzelne Verbindung wird nicht gemessen. Zwischen Nodes
auf demselben Host steht „lokal, kein Netz" (MXL läuft über Shared Memory).
Über das Netz laufen nur Gateways (2110, SRT, AES67, WebRTC): deren Karte
zeigt den **berechneten Netzbedarf** („Netz: Tx 871 Mbit/s", „~" = Annahme,
z. B. Standardformat) und die aktuelle Auslastung der Netzkarte des Hosts
(„Karte: 6 % von 10 Gbit/s"). Rot wird es, wenn der Bedarf die Karte
übersteigt oder die Karte über dem Grenzwert (Standard 85 %) belegt ist;
orange, wenn die Link-Geschwindigkeit unbekannt ist.

Grenzen: Innerhalb einer Node wird angenommen, dass jeder Ausgang aus jedem
Eingang entstehen kann (die tatsächliche Signalführung im Mischer ist nicht
sichtbar). Es werden höchstens 20 Wege gezeigt, die kürzesten zuerst. Ob
wirklich Bild/Ton fließt, prüfen die Health- und Scope-Ansichten.

## 4. Workflows

**Zustand „gestört“.** Hat ein gestarteter Workflow eine Rolle ohne laufende Instanz (gelöscht oder abgestürzt), zeigen ihn Workflow-Liste, Übersicht und Flow-Editor als **gestört**; der Tooltip in Liste und Übersicht nennt die Rollen. Es geschieht nichts von selbst: Rolle neu starten oder den Workflow stoppen. Während eines Rollen-Neustarts kann die Anzeige kurz erscheinen. **Nach einem Neustart des Hauptrechners** startet die Plattform die lokalen Nodes wieder und stellt die Verbindungen laufender Workflows neu her; auch von Hand gezogene oder umgesteckte Verbindungen zwischen Instanzen der Plattform werden wiederhergestellt (nicht die zu fremden NMOS-Geräten). Kommen Instanzen auf einem Host nach einem Neustart zurück, werden dort nur fehlende Verbindungen ergänzt, eine bestehende wird nicht umgeschaltet.

> **Sicherheitsabfrage:** Manuelles Starten, Stoppen und Löschen eines Workflows sowie das manuelle Starten eines neuen Nodes aus dem Katalog (Startdialog) fragen vor der Ausführung nach („Wirklich …?“ bzw. der Dialog). Erst „Starten“/„Stoppen“/„Löschen“ löst die Aktion aus; „Abbrechen“ oder Escape verwirft sie.

Der Reiter **Workflows** verwaltet benannte, wiederverwendbare
Kombinationen aus Node-Typen und Verbindungen — praktisch ein
Vorlagen-System für „diese Sendung braucht immer dieselben Nodes in
derselben Verkabelung":

![Workflows: „Regie 1" mit sechs Rollen, gestartet, mit vier Zeitplänen](screenshots/workflows.png)

**Aufbau der Kachel (feste Felder):** Oben stehen Titel und Status (mit Leuchtpunkt, pulsierend bei laufenden Zuständen), darunter Kennzahlen als Chips (Rollen, Hosts, Kategorie, Format, Zeitpläne, Tags), die Beschreibung und — falls vorhanden — Fehler und gehaltene Rollen. Der **Plan** (Rollen und Hosts) ist eingeklappt und öffnet sich per Klick; er streckt die Karte nicht. Unten stehen immer an derselben Stelle **Start/Fortsetzen, Stop und Pausieren** in drei gleich breiten Feldern und darunter **Bearbeiten, Grafisch, Duplizieren, Exportieren, Löschen**. Nicht mögliche Aktionen sind abgedunkelt, bleiben aber an ihrem Platz. Oben im Reiter filtern **Status-Pillen mit Zähler** (Läuft/Gestoppt/Pausiert/Fehler), die Suche und die Kategorie.

**Exportieren, Importieren, Duplizieren (mit Dialog):**
- **Exportieren** öffnet einen Dialog mit den **Rollen**, den **Rollenbindungen** (Nutzer — Rolle — Recht) und den **Alarmregeln** des Workflows. Zwei Haken entscheiden getrennt, ob Rollenbindungen und/oder Alarmregeln in die Datei mitgehen (die frühere Checkbox oben im Reiter entfällt). Rollenbindungen nennen Nutzerkonten, Alarmregeln enthalten Empfängeradressen; ohne Haken verlässt nichts davon die Datei.
- **Importieren** prüft die Datei, bevor etwas angelegt wird, und zeigt das Ergebnis im Dialog: **Fehler** (z. B. ein Node-Typ, den es im Katalog nicht gibt, oder eine ungültige Definition) sperren den Import; **Warnungen** nennen Folgen (ein Host der Datei existiert hier nicht, eine Gruppe der Rollenbindungen fehlt, die Datei stammt aus einer **neueren Version** des Orchestrators oder enthält Felder, die diese Version nicht kennt und verwirft); Hinweise erwähnen z. B. eine ältere Version. Die Rollen, Rollenbindungen (mit Gruppen- bzw. Nutzernamen) und Alarmregeln der Datei stehen darunter, mit je einem Haken, ob sie mit angelegt werden.
  - **Gibt es den Workflow schon** (gleicher Name), fragt der Dialog: **als neuen Workflow anlegen** (der Name bekommt eine Nummer) oder den **vorhandenen ersetzen**. Beim Ersetzen bleiben ID und Name; die Zeile *Ersetzen würde ändern* zählt hinzukommende, wegfallende und geänderte Rollen, Verbindungen, Einstellungen und Zeitpläne auf. Rollenbindungen aus der Datei kommen zu den vorhandenen hinzu (es wird nichts entzogen), Alarmregeln aus der Datei ersetzen die bisherigen. Ein laufender Workflow lässt sich ersetzen; die neue Definition gilt dann ab dem nächsten Start.
  - Rollenbindungen von **Gruppen** werden auf einem anderen System über den **Gruppennamen** wiedergefunden; gibt es die Gruppe dort nicht, bleibt die Bindung weg und der Import meldet es.
- **Duplizieren** fragt nach dem **Namen des neuen Workflows** und danach, ob die **Rollen (Nodes) entsprechend umbenannt** werden. Enthält ein Rollenname den alten Workflow-Namen, wird er ersetzt; alle anderen bekommen den neuen Namen angehängt. Die vorgeschlagenen Namen stehen Zeile für Zeile im Dialog und lassen sich ändern; leere oder doppelte Namen werden abgelehnt. Verbindungen und die Ein-/Ausgänge des Workflows folgen den neuen Rollennamen. Ein Duplikat erbt keine Rollenbindungen und Alarmregeln.

Jede Workflow-Kachel zeigt Namen, Status und — nach Hosts gruppiert — ihre
Rollen: je Host ein Block mit den Rollen, die dort laufen (bei einem
gestoppten Workflow: laufen würden), Node-Typ, ob der Host fest vorgegeben
oder automatisch gewählt wird, und dem erwarteten Bedarf (aus den gemessenen
Profilen). Neben dem Host steht seine aktuelle Auslastung und die Prognose
mit diesem Workflow („CPU 35 % → 96 %“). Oben in der Kachel warnt ein
gelber Kasten vor einem **Engpass beim Start** (CPU/RAM über der Grenze),
vor nicht erreichbaren Hosts und vor Node-Typen ohne Messprofil (Bedarf
unbekannt, nicht „null“). Die Plan-Vorschau startet nichts. „+ Neu" legt einen leeren Workflow
an, „Grafisch entwerfen" öffnet den Flow Editor in einem Workflow-
Entwurfsmodus, „Importieren" lädt eine zuvor exportierte Workflow-
Definition. Start/Stop/Pausieren wirken auf den ganzen Workflow;
„Bearbeiten" öffnet das Formular (Rollen, Verbindungen, Zeitpläne),
„Grafisch bearbeiten"/„Im Flow-Editor bearbeiten" den grafischen
Entwurfsmodus, „Exportieren" liefert eine importierbare
JSON-Definition. Die App-Bar-Auswahl „Workflow: Alle" (oben rechts, auf
jeder Seite sichtbar) filtert den Flow Editor auf die Instanzen eines
einzelnen Workflows.

**Rollenname = Quellen-Label:** der frei vergebbare „Rollenname" jeder
Rolle im Workflow-Formular ist zugleich das Label, unter dem diese
Quelle später überall erscheint, wo sie auswählbar ist — z. B. in den
Kreuzschienen-Dropdowns von Bild-/Audiomischer. Eine Rolle „Kamera 1"
zeigt sich dort als „Kamera 1", nicht als kryptische Instanz-ID. Direkt
über den Startdialog im Node-Katalog (Abschnitt 2.1) gestartete Instanzen
ohne Workflow-Zugehörigkeit tragen den dort unter „Name (optional)“
eingegebenen Namen, ohne Eingabe das generische „`<Typ>` (`<Kurz-ID>`)"-Label;
ändern lässt er sich jederzeit in der Instanzen-Übersicht („Umbenennen“).

**Nicht gestartete Workflows** erscheinen ebenfalls in den Zonen: Ein
gestoppter Workflow liegt als Kachel in der Zone des Hosts, auf dem er laufen
würde (voraussichtlicher Host je Rolle laut Plan-Vorschau, s. Abschnitt 4).
Verteilt er sich auf mehrere Hosts, liegt seine Kachel in „Gruppen über mehrere
Hosts“, und **jede beteiligte Host-Zone zeigt oben, direkt unter dem Zonenkopf,
einen gestrichelten Block „Geplant (nicht gestartet)“**. Jede Zeile steht für
einen Workflow (`▣ Workflow-Name: Rolle, Rolle`) und nennt nur die Rollen, die
auf diesem Host vorgesehen sind (fester Host der Rolle, sonst die automatische
Platzierung laut Plan-Vorschau). Es ist eine Vorschau: dort läuft noch nichts.
Der Block verschwindet, sobald der Workflow läuft und seine
echten Kacheln in den Zonen stehen.

### 4.0 Laufenden Workflow ändern und Startzustand speichern

Doppelklick auf einen laufenden Workflow öffnet ihn im Flow Editor. Dort
kannst du Nodes hinzufügen, verschieben und neu verbinden. **„Im Workflow
speichern"** (Breadcrumb-Leiste) wird aktiv, sobald sich etwas gegenüber
der gespeicherten Definition geändert hat — neue Nodes **oder** neue bzw.
entfernte Verbindungen. Beim Speichern gilt:

- Die Verkabelung wird als Definition übernommen und kommt bei jedem
  Neustart des Workflows wieder. Weitere Rolleneinstellungen (Format,
  Mischerebenen, Umgebung, Platzierung) bleiben erhalten.
- Der **aktuelle Bedienzustand aller Rollen** (z. B. das Testbild einer
  Quelle, Mischer-Einstellungen) wird als **Startzustand festgeschrieben**.
  Stellst du danach etwas um und stoppst den Workflow, startet er beim
  nächsten Mal trotzdem wieder mit dem **gespeicherten** Stand.
- Ein Workflow, den du nie so gespeichert hast, startet mit dem **letzten
  Stand vor dem Stoppen**.
- Wird eine einzelne Rolle neu gestartet, auf einen anderen Host verschoben
  oder übernimmt ihr Standby, geht der laufende Stand auf die neue Instanz
  über; die Festschreibung gilt für diese Rolle dann nicht mehr. Wer den
  Startzustand wieder festlegen will, speichert erneut.
- **Rolle im laufenden Workflow stoppen und speichern:** Hast du den Node
  einer Rolle im laufenden Workflow beendet (Stopp-Knopf an der Kachel) und
  drückst „Im Workflow speichern“, fragt der Editor nach, ob die gestoppte
  Rolle samt ihren Verbindungen und ihren Einträgen in der Schnittstelle aus
  dem Workflow entfernt werden soll. Nach der Bestätigung ist sie aus der
  Definition gelöscht. Ohne Bestätigung bleibt alles, wie es war.

**Zwei bearbeiten denselben Workflow:** Hat inzwischen jemand anderes
gespeichert, lehnt „Speichern“ mit einem Hinweis ab und ändert nichts. Die
eigenen Eingaben bleiben sichtbar; um sie zu übernehmen, den Workflow neu
öffnen und die Änderung erneut vornehmen.
- Wird ein **gestoppter** Workflow bearbeitet und gespeichert, wird der
  gemerkte Bedienzustand verworfen, weil sich die Verkabelung geändert
  haben kann.

Zusätzlich sichert der Orchestrator den Bedienzustand laufender Workflows
**alle 60 Sekunden** (nicht festgeschriebene Rollen), damit er auch nach
einem Absturz oder hartem Beenden der Nodes nicht verloren ist. Das
Intervall steuert die Umgebungsvariable `OMP_ROLE_STATE_BACKUP_INTERVAL`
(Go-Dauer, z. B. `30s`; `0` schaltet die Sicherung aus).

### 4.0a Schnittstelle eines Workflows: Ausgänge und Eingänge

Ein Workflow (z. B. ein Regieplatz) hat viele Sender und Empfänger in seinen
Rollen, der Bediener braucht aber nur wenige: den **Ausgang** („PGM“) und
die **Eingänge** („Zuspiel“). Diese legst du in der **Schnittstelle** fest:

1. Workflow per Doppelklick öffnen, in der Leiste oben **„Schnittstelle…“**.
2. **Ausgang bzw. Eingang anlegen**, Namen vergeben (je Seite eindeutig),
   optional einen Anzeigenamen.
3. **Mitglieder zuordnen:** Rolle wählen und den Port der Rolle eintragen
   (bei laufendem Workflow macht das Feld Vorschläge; leer heißt beim Ausgang „alle Sender der Rolle“, beim Eingang der erste Empfänger).
   Mehrere Mitglieder bündeln einen Ausgang, z. B. Bild und Ton als „PGM“.

Bei einem gestoppten Workflow wirkt die Änderung im Entwurf und wird mit
**„Speichern“** übernommen; bei einem laufenden gilt sie sofort (sie ändert
nur die Zuordnung, nicht die laufenden Prozesse). Es wird nichts
automatisch exponiert, nur was du hier festlegst. Gespeichert wird der
Port-Name, nicht die ID — die Zuordnung überlebt jeden Neustart.

Die Workflow-Kachel zeigt die Pads: Eingänge links, Ausgänge rechts (grün
= Workflow läuft). In jeder **Quellenwahl** steht oben die Sektion
**„Workflow-Ausgänge“**: je Workflow und Ausgang gebündelt („Regieplatz 1 →
PGM“ mit Bild und Ton). Die Auswahl filtert wie sonst nach Medienart, ein
Bildmischer-Eingang zeigt also nur das Bild des Ausgangs. Rechte ändern
sich nicht: Geschaltet wird am Ziel, die Rechte dort entscheiden.

**Kugeln je Schnittstellengruppe.** Jeder Pad besteht aus einer Kugel **je
Mitglied** in der Farbe der Medienart (wie bei den Ports der Nodes: Bild,
Ton, Daten). Ein Ausgang „PGM“ mit Bild, Ton und Zeitcode zeigt so drei
Kugeln; an einem Eingang erkennst du, welche Medienarten er annimmt (ein
Mischer-Eingang: Bild). Läuft der Workflow nicht, sind die Kugeln grau, weil
die Medienart erst am laufenden Node feststeht. Beim Ziehen eines Ports
werden die Kugeln der Workflow-Eingänge, die diese Medienart nicht annehmen,
blass. Der Tooltip einer Kugel nennt die Medienart und den Port.

**Verbindungslinien.** Der Editor zeichnet gestrichelte Linien zwischen den
Pads und den echten Ports bzw. anderen Pads: für echte Verbindungen zu
Mitgliedern, für dauerhafte Zuordnungen (Ausgang → Eingang) und für Quellen,
die gerade einen Eingang speisen (z. B. im Mischer angeheftet). Die Linien
liegen über den Kacheln und laufen bei untereinander liegenden Kacheln außen
herum. **Zum Trennen** klickst du die Linie an (sie wird weiß, in der Mitte
erscheint ein roter ×-Knopf) und drückst **Entf** oder klickst das ×. Bei
einer echten Verbindung wird die Kante gelöscht; endet sie an einem
Workflow-Eingang, wird zusätzlich dessen dauerhafte Zuordnung gelöst. Bei
einer Zuordnung ohne echte Kante (Quelle im Mischer angeheftet) wird die
Zuordnung gelöscht und die Quelle im Mischer abgeheftet. Die Zuordnung lässt
sich weiterhin auch im Dialog „Schnittstelle…“ lösen.

**Pads ziehen (Drag & Drop).** Die Pads der Workflow-Kachel sind echte
Anschlüsse im Flow Editor:

- **Ausgang → Empfänger:** Den rechten Pad auf einen Eingang eines Nodes
  ziehen (z. B. Viewer „Video in"). Verbunden wird der Sender des Ausgangs,
  dessen Medienart zum Ziel passt (Bild auf Bild, Ton auf Ton).
- **Sender → Workflow-Eingang:** Einen Ausgang eines Nodes (oder den Pad
  eines anderen Workflows) auf den linken Pad ziehen. Der Orchestrator
  schaltet auf die Mitglieder des Eingangs: Mitglieder mit Empfänger werden
  per IS-05 verbunden, bei **Mischer und Umschalter** wird die Quelle
  **angeheftet** — sie steht danach in dessen Quellenliste und lässt sich
  dort schalten.
- Der Workflow-Eingang muss laufen; sonst meldet der Editor, dass nichts
  geschaltet werden konnte.

**Dauerhafte Zuordnung.** Ziehst du den **Ausgang eines Workflows** auf einen
Workflow-Eingang, wird gespeichert, dass dieser Eingang von diesem Ausgang
gespeist wird (Workflow und Ausgang, nicht die wechselnde Sender-ID). Startet
einer der beiden Workflows neu, schaltet der Orchestrator die Zuordnung
selbst wieder; läuft die Quelle noch nicht, passiert es beim Start der
Quelle. Im Dialog „Schnittstelle…“ steht am Eingang „Gespeist von …“; dort
löst „Zuordnung lösen“ sie wieder. Schaltest du den Eingang von Hand auf
eine andere Quelle (Sender statt Workflow-Ausgang), entfällt die gespeicherte
Zuordnung. Eine einzelne Node-Quelle (kein Workflow-Ausgang) gilt nur für die
laufenden Instanzen.

Im **Videomixer M/E** trägt eine so gespeiste Quelle den **Namen des
Workflow-Eingangs** (z. B. „FQ1“) statt des Sender-Labels, in den Tasten, der
Quellenwahl und den PIP-/DSK-Listen.

### 4.1 Hot-Standby (Redundanz für kritische Rollen)

Im Rollen-Designer bietet jede Rolle ein zusätzliches Dropdown „Standby
für: …", das alle anderen Rollen desselben Node-Typs im Workflow
auflistet. Wird eine Rolle als Standby für eine andere eingetragen,
läuft sie ab dem Workflow-Start dauerhaft mit, aber unverbunden — im
Flow Editor gestrichelt dargestellt, solange sie nicht aktiv ist.

Fällt die begleitete Rolle endgültig aus (Prozess-Absturz jenseits der
Neustart-Bremse, oder ihr Host wird als nicht mehr erreichbar erkannt),
übernimmt die Standby-Instanz automatisch: Verkabelung und
Bedienzustand (z. B. Kreuzschienen-Stellung, Kanalpegel) werden
übertragen, ihre Kachel wechselt von gestrichelt auf normal, und eine
Toast-Meldung „Failover: … → …" erscheint. Die Übernahme selbst ist ein
kurzer sichtbarer Schnitt (kein unterbrechungsfreier Genlock-Wechsel) —
für unkritische Regieplätze meist unnötig, für 24/7-Sendeplätze mit
einer einzelnen tragenden Rolle (z. B. dem Bildmischer) empfohlen.

Die Übernahme beginnt schon beim **ersten** unerwarteten Prozessende der
Primärrolle (nicht erst nach mehreren Neustart-Versuchen); mit
`OMP_STANDBY_FIRST_EXIT=off` gilt wieder die frühere Regel (erst nach
erschöpfter Neustart-Bremse). Wählst du im Dropdown **„Live-Standby für: …“**,
bekommt der Standby dieselben Eingänge wie die Primärrolle und rendert
dauernd mit; bei der Übernahme werden nur noch die Ausgänge umgesteckt. Das
kostet die volle CPU-Last einer zweiten Instanz — je Rolle abschaltbar, indem
du „Standby für: …“ (kalter Standby) wählst.

Beim Live-Standby gehen **Bedienbefehle** (Methoden, Parameter, Zustand) an die
Primärrolle zusätzlich an den Standby, sodass dessen Bedienzustand laufend
folgt; bei der Übernahme wird der gesicherte (bis zu 5 s ältere) Stand deshalb
nicht mehr eingespielt. Kommt ein Befehl beim Standby nicht an oder startet der
Standby neu, wird er beim nächsten Takt (5 s) vollständig nachgezogen. Die
Befehle kommen nacheinander, nicht mit gemeinsamem Zeitstempel — ein Schnitt
kann beim Standby ein Bild früher oder später wirken.

### 4.2 Latenzbudget (Verzögerungsausgleich)

Das Workflow-Formular hat ein Feld „Ziel-Latenz (Frames)"
(`targetLatencyFrames`). Ist es gesetzt, muss jeder Signalpfad im
Workflow nach genau dieser Anzahl Frames beim jeweiligen Ausgang
ankommen:

- Ist das Ziel **zu knapp** für den kürzesten möglichen Pfad, lehnt
  „Start" den Workflow mit einer konkreten Fehlermeldung ab (welcher
  Pfad, wie viele Frames fehlen) — kein Teilstart.
- Ist ein Pfad **kürzer** als das Ziel, weist der Orchestrator die
  fehlende Verzögerung automatisch einem geeigneten Node entlang des
  Pfads zu (aktuell Bildmischer und Scaler) — ohne dass dafür etwas
  manuell verkabelt oder eingestellt werden muss. Steht auf einem zu
  kurzen Pfad kein geeigneter Node zur Verfügung, schlägt „Start"
  ebenso mit einer konkreten Fehlermeldung fehl.

Praktisch nützlich, um mehrere Kamerapfade unterschiedlicher Länge (z. B.
einer über einen Scaler, einer direkt) am Bildmischer wieder
bildsynchron ankommen zu lassen, ohne die Verzögerung von Hand
auszurechnen.

**Zeitstempel und Ton:** Ausgeglichene Bilder behalten ihren Zeitstempel und werden nur später bereitgestellt. Der Orchestrator wählt vorrangig eine Rolle, die Bild **und** Ton zurückhält (**A/V-Delay**, **Playout-Puffer**). Gibt es auf dem Weg nur Rollen, die allein das Bild verzögern (Scaler, Bildmischer), warnt die Start-Vorschau: Der Ton wird dort nicht mitverzögert. Tonwege, die getrennt neben dem Bildweg laufen, plant der Orchestrator nicht mit.

### 4.3 Latenzausgleich Bild/Ton (gemeinsame Latenz)

Nehmen mehrere Kameras und Mikrofone verschieden lange Wege (z. B. eine Kamera
über das virtuelle Studio), kommen ihre Signale verschieden spät an den
Mischern an. Der Latenzausgleich lässt alle gleich spät erscheinen. Er ist
**aus**, solange das Feld leer ist; dann verhält sich alles wie bisher.

Im Workflow-Formular unter **Latenzausgleich Bild/Ton**:

| Feld | Bedeutung |
|---|---|
| Gemeinsame Latenz an den Mischern (ms) | 20–800. Bild- und Tonmischer geben jede Quelle genau so spät aus (mindestens), gerechnet ab ihrem Zeitstempel. Richtwert zum Anfangen: 80 bei 50 Bildern/s; in den Mischern unter „inputDelays“ prüfen. |
| Fest halten | Ohne Haken wächst die Latenz eines zu langsamen Eingangs allein weiter (kein Ruckler, aber er läuft gegen die anderen versetzt). Mit Haken bleibt der Wert: der zu späte Eingang stockt, alle anderen bleiben richtig. |
| Mindestlatenz an den Ausgängen (ms) | optional; Untergrenze für Recorder, Streaming-, Contribution-, SDI- und 2110-Ausgang. |

Kommt ein Eingang dauerhaft später als eingestellt, erscheint nach etwa 15 s
ein Alarm (Alarmseite; Art `sync-delay-overrun` für Webhook und E-Mail).

**Was ausgeglichen wird:** Bild- und Tonmischer sowie alle Nodes des Workflows,
die Bild und Ton zusammen empfangen: Failover-Umschalter, Playout-Puffer,
Channel-Player, Viewer, Multiviewer (frei belegbar), WebRTC-Monitor, eigene
GStreamer-Funktion (`omp-gst`), Recorder, TAMS-Writer, Streaming-,
Contribution-, SDI- und ST-2110-Ausgang. Änderungen an den Mischern wirken
sofort, an den übrigen Nodes erst nach Neustart des Workflows.

**Externes Gerät (z. B. Hall außerhalb der Plattform):** Kommt Ton von dort
zurück, trägt er einen um die Laufzeit zu späten Zeitstempel. Die Laufzeit am
betroffenen Kanal des Tonmischers eintragen (**Mehr… → DELAY → Externe
Laufzeit**, 0–500 ms). Sie wird nicht selbst gemessen.

**Grenzen:** Die Lage wird über Zeitstempel bestimmt, nicht über den Inhalt.
Quellen ohne verlässlichen Zeitstempel (SDI-Karte, SRT, AES67 ohne eigene
Kennzeichnung) stimmen erst nach Eintragen ihres Versatzes. Die eigene Stimme
im Kopfhörer gehört nicht in den Programmweg, sondern auf den Studio-Mischer
mit niedriger Latenz.

**Mitgelieferte Vorlagen** (Schaltfläche **Vorlagen…** neben *Import*): Kommentarplatz, Fernsehplatz (3 Sendekanäle), Radio-Moderationsplatz,
OGraf folgt PIPs, Virtuelles Studio, Zonentrennung und Redundanter Sendeweg. „Verwenden“ läuft wie ein Datei-Import: erst die
Prüfung (fehlende Node-Typen, Domains, Namenskonflikt), dann entsteht ein gestoppter Workflow. Gespeicherte Node-Einstellungen
(z. B. Belegung der PIP-Slots, Konsolen-Layouts, Rechte) enthält eine Vorlage nicht.

## 5. Scheduler

Der Reiter **Scheduler** zeigt für jeden Workflow eine eigene Zeile auf
einer horizontalen Zeitachse — Tag- (30-Minuten-Raster), Wochen- (7 Tage,
gleiche Auflösung, nur schmaler) und Monatsansicht (Tage-Überblick ohne
Uhrzeit, Klick springt in die Tagesansicht) über die drei Knöpfe oben
umschaltbar, `◀`/`Heute`/`▶` navigiert. Der blaue senkrechte Strich
markiert „jetzt".

Unter den Workflow-Zeilen zeigt der Scheduler, **welche Ressourcen zu
welcher Zeit belegt und wo noch frei sind** (Abschnitt 5.1). Das Wissen
um verfügbare Ressourcen ist beim Planen der wichtigste Punkt: ein Zeitplan
ist nur dann verlässlich, wenn der Host zur geplanten Zeit auch genug
Reserve hat.

![Scheduler, Tagesansicht: mehrere geplante Workflows, darunter je Host die Ressourcen-Streifen; 18:00–19:00 ist Regie-Host-B überlastet](screenshots/scheduler.png)

**Zeitpläne bearbeiten** — alles per Maus, Loslassen speichert sofort (kein
separater „Speichern"-Schritt, anders als das Workflow-Formular in
Abschnitt 4):

- **Verschieben:** einen Balken in der Mitte anfassen und ziehen.
- **Verlängern/Verkürzen:** den linken oder rechten Rand des Balkens
  ziehen (Start bzw. Stop ändern sich einzeln).
- **Neu anlegen:** auf eine **leere Stelle** einer Workflow-Zeile klicken,
  gedrückt halten und über die gewünschte Dauer ziehen — beim Loslassen
  entsteht ein Start-/Stop-Paar. Die Art (**einmalig**, **täglich**,
  **wöchentlich**) wählst du oben rechts unter „Neu ziehen als". Ein
  neuer Zeitplan gilt für den Tag, auf dem du gezogen hast (bei „täglich"
  jeden Tag, bei „wöchentlich" an diesem Wochentag).
- **„+"** am rechten Zeilenrand legt alternativ ein Paar mit
  Standardzeiten an (09:00–17:00).
- **Doppelklick** auf einen Balken öffnet exakte HH:MM-Eingabefelder
  (Ziehen rastet auf 30 Minuten ein).
- **„×"** an einem Balken löscht den Zeitplan.

Ein Zeitplan löst je nach Balkenende **Start** oder **Stop** des ganzen
Workflows aus — technisch dieselbe Aktion wie ein Klick auf „Start"/„Stop"
im Workflows-Tab.

![Neuen Zeitplan aufziehen: das gestrichelte Feld in der Zeile „Sonderübertragung", darunter die Ressourcen-Vorschau](screenshots/scheduler-ziehen.png)

Während du ziehst, aktualisiert sich der Ressourcen-Block live
(„Vorschau beim Ziehen") — du siehst sofort, ob die neue Lage einen Host
überlastet. Erzeugt die Änderung beim Loslassen einen **neuen** Engpass,
erscheint zusätzlich eine Warnung mit Host, Zeit und Ressource. Gespeichert
wird trotzdem: der Scheduler informiert, entscheidet aber nicht für dich.

### 5.1 Ressourcen: Engpässe und freie Kapazität

Für jeden Host (und einen Streifen für Workflows **ohne Host-Festlegung**,
die der Orchestrator zum Startzeitpunkt selbst platziert) zeigt der
Ressourcen-Block:

- **CPU** und **RAM** als Streifen über die Zeit, dazu je **I/O-Kartentyp**
  (z. B. SDI-Eingänge) ein eigener Streifen — Bedarf gegen die Anzahl
  vorhandener Ports.
- **Farben:** dunkel = frei, grün = in Ordnung, gelb = knapp (ab 80 % des
  Grenzwerts), **rot = Engpass** (über dem Grenzwert, standardmäßig 85 % CPU
  und 90 % RAM — dieselben Werte, mit denen die Platzierung entscheidet).
  Schraffiert = **Bedarf unbekannt**: für einen Node-Typ liegt noch kein
  Messprofil vor. Das ist ausdrücklich nicht „null", sondern „nicht
  bekannt" — solche Zeiträume können mehr Last bedeuten, als angezeigt.
- Pro Host eine **Zusammenfassung**: entweder die Engpass-Zeiträume
  („⚠ Engpass: 18:00–19:00 (CPU)") oder die **freie Reserve** bis zum
  Grenzwert (Minimum im sichtbaren Ausschnitt, in Kernen und GB), oder
  „komplett frei".
- Neben dem Hostnamen die **aktuelle Auslastung** („jetzt: CPU 5 % · RAM
  19 %") — eine Momentaufnahme, nicht die Planung.
- Ein **Tooltip** an jeder Zelle nennt Zeit, Bedarf, Kapazität, die freie
  Reserve und welche Workflows/Rollen wie viel beitragen.
- Ein **Balken bekommt einen roten Rand**, wenn während seiner Laufzeit auf
  einem seiner Hosts ein Engpass liegt (Grund im Tooltip).

Wie der Bedarf entsteht: für jede Rolle eines Workflows, der zu dem
Zeitpunkt läuft, zählt das **gemessene Profil ihres Node-Typs** auf dem
festgelegten Host (fehlt es dort, das typweite Profil) — CPU als 95.
Perzentil (in Kernen), RAM als Maximum. Ein Workflow zählt als laufend,
wenn der Zeitplan ihn zu diesem Zeitpunkt gestartet hat; ein gerade von
Hand gestarteter Workflow zählt bis zu seinem nächsten geplanten Stop.
Grundlage sind die Messungen der Host-Agents; je länger ein Node-Typ schon
gelaufen ist, desto belastbarer die Werte.

![Scheduler, Wochenansicht: dieselben Workflows über sieben Tage, Engpässe täglich um 18 Uhr auf Regie-Host-B](screenshots/scheduler-woche.png)

In der **Wochenansicht** wiederholen sich tägliche Zeitpläne erkennbar; in
der **Monatsansicht** zeigt jede Tageszelle den **ungünstigsten Zeitpunkt
des Tages** — ein schneller Blick, an welchen Tagen Engpässe drohen.

![Scheduler, Monatsansicht](screenshots/scheduler-monat.png)

**Grenzen, die man kennen sollte:**

- Geplant wird nur, was **in Zeitplänen** steht. Von Hand zusätzlich
  gestartete Instanzen sieht man nur in der „jetzt"-Angabe des Hosts.
- Netz- und GPU-Auslastung erscheinen nur live, nicht in der Planung (für
  sie gibt es keine Messprofile je Node-Typ).
- Für den Streifen „ohne Host-Festlegung" gilt die Summe aller erreichbaren
  Hosts als Kapazität; ob eine einzelne Rolle dort noch auf einen Host
  passt, prüft die Anzeige nicht.
- Zeitpläne, die über Mitternacht laufen (Start 22:00, Stop 06:00), werden
  in der Ressourcenrechnung korrekt berücksichtigt; als Balken zeigt die
  Tagesansicht sie heute nur, wenn Start und Stop am selben Tag liegen.

Der Tab ist für alle Nutzer mit Lesezugriff sichtbar; Änderungen
verlangen (wie das Workflow-Formular selbst) das Konfigurationsrecht auf
den betroffenen Workflow — ohne dieses Recht schlägt das Speichern mit
einer Fehlermeldung fehl, statt die Änderung still zu verwerfen.

**Vorsicht bei eigenen Tests:** ein hier eingetragener Zeitplan startet/
stoppt den echten Workflow zur eingetragenen Uhrzeit, auch unbeaufsichtigt
— zum Ausprobieren einen eigens dafür angelegten, unwichtigen Workflow
verwenden, nicht einen produktiv genutzten Regieplatz.

## 5a. Prozesse

Der Reiter **Prozesse** ist die Business-Prozess-Engine (Ablaufgraph aus
Schritten wie Genehmigung, Service-Aufruf, ffmpeg-Skript, Bedingung) —
bewusst ein anderes Konzept als die **Workflows** aus Abschnitt 4 (dort:
Node-Verkabelung eines Regieplatzes). Links die Prozess-Definitionen,
rechts deren Versionen, Ausführungen und offene Aufgaben.

![Prozesse: Definitionsliste links, Versionen und Ausführungen rechts](screenshots/prozesse.png)

- **„+ Neu"** legt eine Definition an (nur Name/Beschreibung).
- **„Prozess löschen"** (oben im Detailbereich der gewählten Definition)
  entfernt den Prozess samt allen Versionen und der Ausführungs-Historie —
  nach einer Sicherheitsabfrage und endgültig. Solange noch Ausführungen
  laufen (auch wartende oder pausierte), lehnt der Server das Löschen ab;
  dann zuerst die Ausführungen abbrechen.
- **„+ Neue Version"** öffnet den grafischen Editor. Links stehen die
  **Bausteine**, gruppiert nach Aktionen (Node-Funktion, Web-Aufruf,
  Datei-Werkzeug ffmpeg/ffprobe, Benachrichtigung, Unterprozess),
  Menschen (Aufgabe für Person, Freigabe) und Ablauf (Wenn … dann,
  Verteiler, Parallel aufteilen/Zusammenführen, Warten, Timer).
  Bausteine, die dieser Server nicht ausführen kann, stehen eingeklappt
  unter „Nicht verfügbar“. Ein Baustein wird per Klick oder Ziehen
  hinzugefügt.

![Prozess-Editor: Datei-Werkzeug → Bedingung → Benachrichtigung/Warten, mit Ja-/Nein-Verzweigung und Auslöser](screenshots/prozess-editor.png)

- **Doppelklick auf eine Kachel** öffnet ein Formular für genau diesen
  Schritt-Typ, ohne JSON: bei „Wenn … dann“ eine Regel aus
  *Wert · Vergleich · Wert*, bei der Node-Funktion die laufenden
  Microservices und ihre Funktionen als Auswahl. Fehlt eine
  Pflichtangabe, zeigt die Kachel „⚠ … fehlt“.
  Das Formular erscheint als **Seitenleiste** rechts, der Ablauf bleibt
  sichtbar; die Breite lässt sich am linken Rand ziehen. Reiter:
  *Einstellungen*, *Wenn etwas schiefgeht*, *Erweitert (JSON)*; ein roter
  Punkt am Reiter zeigt ein leeres Pflichtfeld. Beim Datei-Werkzeug hat
  „Format/Codec wandeln“ eigene Reiter (Dateien, Bild, Ton, Filter,
  Ausgabespuren), und der **Befehl** steht dauerhaft unten, mit „Kopieren“.
  Die Hilfetexte blendet **?** ein und aus. Die Seitenleiste schließt nur
  über „Übernehmen“ oder „Abbrechen“; gespeichert wird der Ablauf wie
  bisher mit „Speichern“.
- **„{x} Variable“** neben Textfeldern setzt Werte aus dem Prozesslauf
  ein: Felder der Start-Eingabe/des auslösenden Ereignisses (z. B.
  Asset-ID), Ergebnisse vorheriger Schritte (z. B. „Ausgabe (stdout)“
  von „Metadaten lesen“) und Angaben zum Prozesslauf. Angeboten werden
  nur Schritte, die vor diesem Schritt garantiert gelaufen sind.
  Folgt ein Schritt auf **„Technische Metadaten auslesen“** (ffprobe),
  stehen dessen Messwerte einzeln zur Wahl — Dauer, Dateigröße,
  Container, Start-Timecode, Bildbreite/-höhe, Bildrate, Halbbild-
  Reihenfolge, Pixelformat, Video-/Audio-Codec, Abtastrate, Anzahl
  Tonspuren und Streams — ohne dass das Ergebnis von Hand zerlegt
  werden muss (technisch: `outputs.<Schritt>.json…`).
  **Dropdowns, Regler und Ja/Nein-Felder** haben denselben Knopf: ein
  Klick ersetzt die Auswahl durch eine Variable (z. B. Breite des
  Vorschaubilds = Breite aus der Probe); „↺ Wert wählen“ kehrt zur
  Auswahl zurück. Das gilt auch für die Argumente von Node-Funktionen.
  Im Experten-Modus (Rohargumente) erscheint unter dem Wert eines
  bekannten Flags automatisch eine Auswahlliste, ein Ja/Nein-Feld oder
  ein Regler (Bereich aus ffmpeg), die mit der Textzeile
  synchron bleiben.
- **Verbinden:** vom Kreis rechts an einer Kachel auf die nächste Kachel
  ziehen. Bei „Wenn … dann“, „Verteiler“ und „Freigabe“ fragt der
  Editor, welcher Weg dorthin führt (z. B. „Ja“/„Nein“ oder
  „freigegeben“/„abgelehnt“/„Änderungen angefordert“).
- **„Wenn etwas schiefgeht“** (im selben Formular): automatisch
  wiederholen (Anzahl, Pause, zunehmender Abstand), maximale Laufzeit und
  ein Schritt, der die Wirkung bei einem späteren Fehler rückgängig macht.
- **„⚡ Auslöser“** (Werkzeugleiste): den Prozess automatisch starten —
  **zeitgesteuert** (s. 5a.2) oder **bei einem Ereignis**, z. B. wenn ein
  Asset angelegt wird oder auf „Bereit“ wechselt. Die Daten des
  Ereignisses bzw. des Termins stehen dann als Start-Eingabe zur
  Verfügung. Auslöser wirken erst ab dem Veröffentlichen der Version.
- **„Erweitert: Einstellungen als JSON“** am Ende jedes Formulars ist
  nur noch für Sonderfälle gedacht.
- **Speichern** legt die Version als Entwurf an.
- **Einen bestehenden Prozess bearbeiten:** in der Versionstabelle
  **„Bearbeiten"** an der gewünschten Version — der Editor öffnet mit
  genau diesem Graphen, **Speichern** legt daraus eine **neue**
  Entwurfs-Version an. Eine Version selbst wird nie überschrieben:
  veröffentlichte Versionen sind unveränderlich, laufende und frühere
  Ausführungen bleiben so nachvollziehbar.
- **„Veröffentlichen"** macht einen Entwurf startbar, **„Starten"** an
  einer veröffentlichten Version startet eine Ausführung (optional mit
  JSON-Eingabe). Ausführungen lassen sich pausieren, fortsetzen und
  abbrechen; ihre Schritte und Genehmigungs-Aufgaben erscheinen darunter
  („Für mich beanspruchen" → „Genehmigen"/„Ablehnen"/„Änderungen
  anfordern").

### 5a.1 Datei-Werkzeug (ffmpeg/ffprobe): der Assistent

Oben schaltet ein Umschalter zwischen **Assistent** und **Experte (Argumente)** — beide gleichwertig. Der Assistent ist in
Abschnitte gegliedert (1 Aufgabe · 2 Einstellungen · 3 Befehl als lesbare Vorschau, ein Flag samt Wert je Zeile); das Zeitlimit liegt
unter „Weitere Einstellungen“. Im **Experten-Modus** öffnet „+ Argument“ sofort die Auswahl aller Flags und Optionen (durchsuchbar,
auch Encoder-/Format-/Filter-Optionen, mit Beschreibung); ein Klick erzeugt eine **Karte aus Flag und Wert** mit passendem Eingabefeld
(Auswahlliste, Ja/Nein, Regler oder Text mit „{x} Variable“). „Freitext-Argument“ bleibt für alles, was in der Liste fehlt.
Gespeichert wird weiterhin die flache Argumentliste.

Beim Datei-Werkzeug öffnet der Doppelklick standardmäßig den
**Assistenten** — ein Formular mit echten, von diesem Server
tatsächlich unterstützten Werten (Container, Codecs, Filter samt
Hilfetext), keine Rohargumente. Über **„Aufgabe"** stehen folgende
geführte Abläufe zur Wahl:

- **Technische Metadaten auslesen** — nur die Eingabedatei angeben,
  liefert Codec/Auflösung/Dauer als JSON im Ergebnisfeld „Ausgabe
  (stdout)“.
- **Vorschaubild erzeugen** — Eingabe-/Ausgabedatei, Zeitpunkt und
  Breite in Pixeln.
- **Format/Codec konvertieren** — Container optional erzwingen,
  Video-/Audio-Codec aus der echten Liste dieses Servers wählen; wird
  ein Codec gewählt, erscheinen seine tatsächlichen Einstellungen
  darunter — Auswahlliste bei festen Werten, Schieberegler bei
  Zahlenwerten mit bekannter Ober-/Untergrenze (z. B. `-crf`),
  Kontrollkästchen bei Ja/Nein, sonst ein Textfeld — jeweils samt
  Hilfetext, erlaubtem Wertebereich und Standardwert. Wer mehr als
  eine unabhängige Ausgabespur braucht (siehe „Ausgabespuren“ unten)
  lässt diese beiden Felder einfach leer.
- **Tonspur extrahieren** — wie Konvertieren, nur ohne Bild.
- **Clips aneinanderhängen (Schnittliste)** — mehrere Dateien in einer
  festgelegten Reihenfolge zu einer Ausgabedatei zusammenfügen, mit
  ↑/↓ umsortierbar, je Clip optional mit Start-/End-Beschnitt. Das
  Häkchen **„Verlustfrei (Stream-Copy, kein Neukodieren)“** schaltet
  auf reinen Stream-Copy um (blendet dabei Beschnitt- und Codec-Felder
  aus, da beides in diesem Modus wirkungslos wäre) — zuverlässig vor
  allem für Container wie MPEG-TS/-PS, nicht generell für MP4/MOV/MKV
  (siehe Hinweistext im Formular).
- **Overlay/Senderkennung/Abspann zeitgesteuert einblenden** — beliebig
  viele Text- (z. B. Bauchbinde, Abspann-Credits) oder Bild-Ereignisse
  (z. B. Senderlogo), jedes mit eigenem Start-/Endzeitpunkt in Sekunden
  und optionaler Position; eine schlichte Zeitleiste darüber zeigt zur
  Orientierung, wie die Ereignisse zeitlich verteilt sind (nicht
  ziehbar, nur zur Übersicht).
- **Lautheit normalisieren (EBU R128)** — Ziel-Lautheit (LUFS),
  maximaler True Peak (dBTP) und Lautheits-Schwankungsbreite (LRA)
  einstellbar, Standardwerte entsprechen EBU R128 (-23 LUFS/-2 dBTP/7
  LU); Bild wird immer unverändert übernommen. Einpass-Verfahren — für
  eine noch präzisere Zweipass-Messung den Experten-Modus nutzen.
- **Verlustfreier Passthrough/Remux (Container wechseln)** — reiner
  Container-Wechsel ohne Neukodierung, optional einen Container
  erzwingen (sonst aus der Dateiendung abgeleitet).
- **Streaming-Ausgabeleiter (Multi-Bitrate HLS)** — beliebig viele
  Renditionen (Name, Auflösung, Video-/Audio-Bitrate, per „+ weitere
  Rendition“ hinzufügbar/entfernbar), erzeugt eine Master-Playlist
  (`master.m3u8`) im gewählten Ausgabeverzeichnis plus je Rendition
  einen Unterordner mit Segmenten — für adaptives Streaming in Web-/
  App-Playern. Rendition-Namen dürfen nur Buchstaben, Zahlen und
  Bindestrich enthalten (werden als Verzeichnisnamen verwendet).

  ![Assistent bei „Streaming-Ausgabeleiter“: drei Renditionen mit Name/Auflösung/Bitrate](screenshots/prozess-ffmpeg-hls-ladder.png)

![Assistent bei „Format/Codec konvertieren“: Filter-Kette/Audio-Matrix-Knöpfe und die generische Ausgabespuren-Liste](screenshots/prozess-ffmpeg-assistent.png)

Innerhalb von „Format/Codec konvertieren“ gibt es zwei weitere
Bausteine, die zusammen abdecken, was früher eine eigene, inzwischen
wieder ausgebaute „Mehrspur-Container bauen“-Sonderfunktion war:

- **„Audio-Matrix bearbeiten …“** öffnet ein Kreuzschienen-Raster:
  Zeilen sind die Tonkanäle aller angegebenen Quelldateien (Haupt-
  Eingabedatei plus beliebig viele Zusatzquellen). Jede Zusatzquelle
  bekommt einen eigenen, benennbaren **„Auxinput“**-Abschnitt (z. B.
  „SW8-Trailer“ statt nur „Quelle 2“) — per Klick auf die Kopfzeile
  ein-/ausklappbar, damit die Liste bei vielen Zusatzquellen
  übersichtlich bleibt; der gewählte Name erscheint direkt als
  Zeilen-Beschriftung im Raster darunter.

  ![Audio-Matrix mit einem benannten, aufgeklappten Auxinput-Abschnitt („SW8-Trailer“)](screenshots/audio-matrix-auxinput.png)

  Spalten sind frei wählbare Ausgangsspuren. Je Quelldatei wählt man ein
  **Kanal-Layout** (Mono/Stereo/5.1/7.1 oder „Eigene Anzahl“ für alles
  andere) — die Zeilen zeigen dann echte Kanal-Namen (L/R/C/LFE/Ls/Rs
  statt nur „Kanal 1/2/3“). Ein Klick auf eine Zelle öffnet einen
  **Downmixer**-Dialog mit Gain-Regler (%, inklusive live berechneter
  dB-Anzeige) und Verzögerung (ms) — eine Zelle ohne Anteil trägt
  nichts bei, eine Ausgangsspur ganz ohne Beitrag wird gar nicht erst
  erzeugt. So lassen sich Kanäle beliebig routen, anteilig mischen und
  zueinander verzögern, ohne Filtersyntax zu kennen.

  ![Audio-Matrix: 5.1-Quelle mit echten Kanal-Namen, zwei Ausgangsspuren per Downmix-Vorlage befüllt](screenshots/audio-matrix.png)

  Für gängige Layout-Kombinationen bietet die Matrix eine
  **Downmix-Vorlage** als Ein-Klick-Knopf neben dem Kanal-Layout an
  (z. B. „5.1 → Stereo (ITU-Downmix, −3dB)“, „Stereo → Mono“, „Mono →
  Stereo“) — sie füllt die passenden Zellen sofort mit sinnvollen
  Vorgaben, die man danach wie jede andere Zelle per Klick nachjustieren
  kann. Der Downmixer-Dialog einer einzelnen Zelle sieht so aus:

  ![Downmixer-Dialog einer einzelnen Zelle: Gain-Regler mit Prozent- und dB-Anzeige, Verzögerung](screenshots/audio-matrix-downmixer.png)

- **„+ Ausgabespur“** (weiter unten im Formular) legt beliebig viele
  unabhängige, einzeln kodierte Ausgangsspuren an — Quelle (roher
  Stream-Spezifizierer wie `0:a:0`, oder per Knopf ein Label aus der
  Audio-Matrix/Filter-Kette wie `[mxout0]` übernehmen), Medientyp,
  Codec samt Optionen und beliebige Metadaten-Schlüssel (nicht nur
  Titel/Sprache — jeder Schlüssel, den ffmpeg versteht). Sobald
  mindestens eine Ausgabespur angelegt ist, übernimmt diese Liste die
  komplette Spurzuordnung; die einfachen Video-/Audio-Codec-Felder
  weiter oben blenden sich dafür aus, damit nie zwei widersprüchliche
  Angaben gleichzeitig sichtbar sind.

Ebenfalls bei „Format/Codec konvertieren“ öffnet **„Filter-Kette
bearbeiten …“** den Filter-Editor. Er zeigt die Filterkette als
Signalfluss von links nach rechts:

- **Links** die **Vorlagen** (auf 1920×1080 einpassen, Logo, Bild im
  Bild, Lautheit angleichen, drei Qualitätsstufen), darunter Bild- und
  Tonspur, Ausgang und alle Filter dieses Servers, nach Aufgaben
  gruppiert und durchsuchbar.
- **In der Mitte** das Netz: von einem Punkt rechts auf einen Punkt
  links ziehen. Blau ist Bild, grün ist Ton, beides lässt sich nicht
  mischen. Ein Filter-Ausgang hat genau ein Ziel (für mehrere
  *split*/*asplit*), eine Eingangsspur darf mehrfach verwendet werden.
  Eine Verbindung anklicken entfernt sie, Entf löscht den gewählten
  Baustein.
- **Rechts** die Einstellungen des angeklickten Bausteins mit
  Erklärung, gesetzte Werte zuoberst.
- **Unten** der entstehende Filtertext. Vorhandenen Text kann man dort
  einfügen und mit **„Text als Netz einlesen“** als Netz weiterbearbeiten.

**Probebild:** „Probebild …“ rechnet ein Einzelbild aus echten Dateien
durch die Kette und zeigt es vorher und nachher. Dazu je Eingabe den
Dateipfad auf dem Server und die Sekunde angeben (die Sekunde gilt für
die erste Datei); bei mehreren Bild-Ausgängen den Ausgang wählen. Es
läuft als ffmpeg-Job auf dem Orchestrator-Rechner, braucht deshalb das
Recht `jobs.run` und beachtet die dort eingestellten erlaubten Ordner.
`movie`/`amovie` sind im Probebild gesperrt. Reine Tonketten haben kein
Probebild. Variablen wie `${input.path}` werden nicht aufgelöst.

**Das Netz wird mit dem Schritt gespeichert** (mit der Anordnung der
Bausteine). Ein gespeicherter Schritt öffnet im Experten-Modus; dort
führt **„Filter-Kette bearbeiten …“** wieder ins Netz, und
„Übernehmen“ setzt Filtertext und `-map`-Zuordnungen der Ausgänge in
die Argumente ein (Zuordnungen von Datei-Spuren bleiben). Maßgeblich
sind die Argumente: Wurde der Filtertext von Hand geändert, wird er neu
eingelesen. Dauerhaft ist alles erst mit „Speichern“ des Ablaufs.

„Übernehmen“ prüft, dass nichts offen ist. Mit „Abbrechen“ wird bei
Änderungen nachgefragt. Referenziert die Kette mehr als eine Quelle
(z. B. Logo: `1:v`), gehört die Datei im Reiter „Filter“ unter **Weitere
Eingabedateien** dazu — die erste Datei ist `0`, jede weitere zählt
hoch. Audio-Matrix und Filter-Kette teilen sich dasselbe Ergebnis und
ersetzen sich daher gegenseitig.

![Visueller Filter-Graph-Builder: Eingang → scale → Ausgang, echte Filterliste + Optionen links](screenshots/filter-graph-builder.png)

Wer die rohe ffmpeg-Befehlszeile kennt, kann jederzeit auf
**„Stattdessen rohe Argumente eingeben (Experten-Modus)"** umschalten.
Auch hier muss niemand mehr Parameter auswendig kennen: bekannte Flags
werden beim Tippen eines „-“ automatisch vorgeschlagen (Name +
Hilfetext), und der eingegebene Wert wird sofort gegen die bekannte
Definition geprüft (Zahlenbereich, Auswahlliste, Ja/Nein) — ein
falscher Wert erscheint direkt als Warnung unter dem Feld. Der Knopf
**„Parameter suchen …“** öffnet einen durchsuchbaren Katalog, der
buchstäblich jeden Parameter dieses Servers umfasst: alle globalen
ffmpeg-Flags (aus `ffmpeg -h full`) plus alle AVOptions aller
installierten Encoder/Decoder/Muxer/Demuxer/Filter (typischerweise über
1.000 Parameter insgesamt) — eine Suche nach z. B. „crf“ findet direkt
`-crf` in jedem Encoder, der es kennt, ganz ohne diesen Encoder vorher
von Hand aufzuklappen. Jeder Treffer zeigt seine Kategorie als
Beschriftung (z. B. „libx264 (Encoder)“, „Filter“, „globales Flag“).
Ein Tippfehler im gesuchten Namen (z. B. „sacle“ statt „scale“, ein
Zahlendreher wie „libx265“ statt „libx264“) findet den gemeinten
Parameter trotzdem — solche Treffer sind zusätzlich mit **„≈
Tippfehler?“** markiert, damit klar bleibt, dass der eingegebene Text
nicht wörtlich vorkommt. Die Trefferliste lässt sich komplett über die
Tastatur bedienen: **Pfeiltasten** wechseln den markierten Treffer,
**Eingabetaste** fügt ihn ein (bei einem Flag mit Wert direkt gefolgt
von einer leeren, fokussierten Wertzeile), **Esc** leert die Suche.
Klick auf einen Treffer fügt ihn ebenso als neues Argument ein.

![Experten-Modus: Parameter-Explorer findet "cxf" per Tippfehler-Toleranz (Filter/Muxer/Demuxer), Kategorie-Badges statt Klartext](screenshots/prozess-ffmpeg-fuzzy-search.png)

**Filter-Editor mit mehreren Dateien:** Links unter *Eingabedateien* stehen die Dateien in der Reihenfolge der
`-i`-Argumente (Pfad oder Variable); am Eingang-Baustein wählt man Datei und Spur. *Mit ffmpeg prüfen* testet die
Kette mit Testsignalen (Syntax, Optionen, Anschlüsse – nicht die echten Dateiformate); auch beim Übernehmen.

### 5a.2 Zeitgesteuert starten

Im Dialog **„⚡ Auslöser“** unter **„Zeitgesteuert“** → **„+ Zeitplan“**. Mehrere Zeitpläne sind möglich.

| Art | Angabe |
|---|---|
| Täglich | Uhrzeit |
| Wöchentlich | Uhrzeit und Wochentage |
| Alle … | Abstand in Minuten (1–1440), gezählt ab Mitternacht |
| Einmalig | Datum und Uhrzeit |

- Es gilt die **Uhrzeit des Orchestrators**. Die Zeile „Nächster Start“ rechnet mit der Uhr dieses Rechners.
- Zeitpläne gelten für die **neueste veröffentlichte Version**; ein Termin vor dem Veröffentlichen zählt nicht.
- Ein verpasster Termin (Orchestrator aus, Neustart) wird **nicht nachgeholt**.
- Läuft der vorige Zeitplan-Lauf noch, wird der Termin ausgelassen — außer „Auch starten, wenn …“ ist angehakt.
- **Abstellen:** die Version mit **„Deprecaten“** außer Kraft setzen oder eine neue Version ohne Zeitplan veröffentlichen.
- Die Schritte können `input.date` (JJJJ-MM-TT), `input.time` (HH-MM) und `input.scheduledAt` verwenden. Auch bei Start von Hand
  gibt es `workflow.date` und `workflow.time` (Startzeitpunkt des Laufs) — z. B. für den Zielordner `archiv/${workflow.date}`.

### 5a.3 Schritt „Dateiübertragung“

Kopiert oder verschiebt Dateien zwischen den Speicherorten aus dem Reiter **Dateien** (auch zwischen Hosts) und wartet, bis alles
angekommen und per Prüfsumme bestätigt ist. Baustein **„Dateiübertragung“** unter „Aktionen“.

- **Art:** Kopieren oder Verschieben (die Quelle wandert erst nach geprüfter Kopie in den Papierkorb).
- **Was übertragen:** entweder *bestimmte Dateien oder Ordner* (eine Zeile je Eintrag, per „Durchsuchen …“ anklickbar) oder *alle
  passenden Dateien in Ordnern* mit **Namensmuster** (`*.mxf, *.mov`; Groß/klein egal, ohne Unterordner). Beim Muster bleiben
  Dateien, die jünger als das **Mindestalter** sind (Vorgabe 30 s), bis zum nächsten Lauf liegen, weil sie vielleicht noch
  geschrieben werden. Passt nichts, ist der Schritt erfolgreich mit 0 Dateien. Je Lauf höchstens 500 Dateien, die ältesten zuerst.
- **Zielordner** wird bei Bedarf angelegt; Variablen sind möglich.
- **Vorhandene Datei am Ziel:** neuen Namen vergeben, überspringen oder überschreiben.
- **Ergebnis** für Folgeschritte: Anzahl übertragen/übersprungen, Bytes, Zielpfade, voller Pfad der ersten Zieldatei.
- **Sperren** (Sendung, Aufnahme, QC, Assets) gelten wie bei der Übertragung von Hand und werden nie umgangen. Mit Muster bleiben
  gesperrte Dateien liegen (sie stehen in der Übertragung als „ausgelassen“), bei bestimmten Dateien schlägt der Schritt fehl.
- **Rechte:** Veröffentlichen (und ein Testlauf eines Entwurfs) verlangt „Dateien übertragen“, beim Verschieben zusätzlich
  „Dateien löschen und wiederherstellen“.
- Der Lauf erscheint auch in **Dateien → Übertragungen**. Wird die Prozess-Ausführung abgebrochen, bricht die Übertragung ab.
  Ein Neustart des Orchestrators unterbricht eine laufende Übertragung; der Schritt schlägt dann fehl (mit „Wenn etwas
  schiefgeht → wiederholen“ startet er neu).

Beispiel „nachts Eingang ins Archiv“: Zeitplan *täglich 02:00*, ein Schritt *Verschieben*, Muster `*.mxf`, Zielordner
`archiv/${workflow.date}`.

## 5b. Assets

Der Reiter **Assets** verwaltet Medien-Assets samt Metadaten,
Versionen und technischen Dateien (Representations):

![Assets: Liste links, Detail rechts mit Status-Knöpfen und Versionen](screenshots/assets.png)

- Links die Asset-Liste mit Suche (Titel/Beschreibung/Typ) und Filtern
  nach Typ und Status; gelöschte Assets sind ausgeblendet, bis
  „Gelöschte anzeigen" aktiv ist. **„+ Neu"** legt ein Asset an (Titel,
  frei wählbarer Typ wie `video`/`audio`, Beschreibung) — es startet im
  Status „Eingang".
- **Status ändern:** die Knöpfe unter dem Titel bieten nur die Übergänge
  an, die der Lebenszyklus vom aktuellen Status aus erlaubt (Eingang →
  Registriert → In Verarbeitung → Bereit → In Prüfung → Freigegeben →
  Veröffentlicht → Archiviert, plus Rückwege, „Abgelaufen" und
  „Gelöscht"). „Gelöscht" ist ein Endzustand und fragt vorher nach. Als gelöscht markierte Assets bleiben zunächst erhalten; der Knopf **„Gelöschte aufräumen (n)"** (nur Administratoren, erscheint, sobald es welche gibt) entfernt sie **endgültig** samt Versionen, Darstellungen, QC-Berichten, Prüfverlauf und Proxys. Die Quelldateien auf der Platte bleiben unberührt; Aufnahme-Aufträge behalten ihren Verlaufseintrag und verlieren nur den Verweis auf das Asset. Das lässt sich nicht rückgängig machen.
- **Metadaten → „Bearbeiten"** öffnet ein Formular mit Feldname/Wert je
  Kategorie (Beschreibend, Redaktionell, Technisch, Eigene Felder,
  KI-generiert, System). Strukturierte Werte (Zahlen, Listen) erscheinen
  als JSON in Monospace-Schrift und bleiben beim Speichern Zahl bzw.
  Liste. Hat jemand anderes das Asset währenddessen geändert, lehnt der
  Server das Speichern ab, das Formular schließt sich mit Hinweis — neu
  öffnen, damit nichts Fremdes überschrieben wird.
- **Metadatenfelder (Typ, Pflicht, Auswahlliste):** Der Knopf **„Felder…"** öffnet die Feldverwaltung. Dort stehen die
  mitgelieferten Felder (Alternativtitel, Schlagworte, Sprache, Genre, Urheber, Mitwirkende, Herausgeber, Inhaltsangabe,
  externe Kennung) und die selbst angelegten. Ein Administrator legt neue Felder ohne Neustart an: Kategorie, Schlüssel,
  Beschriftung, **Datentyp** (Text, langer Text, Ganzzahl, Zahl, Ja/Nein, Datum, Zeitpunkt, Auswahl, URL, **Tabelle**), optional
  Auswahlwerte (bei *Tabelle*: die Spaltennamen, z. B. „Titel, Komponist, Interpret, Dauer“ für eine Musikliste), **Pflicht**, **Mehrfachwerte**, Geltung für einen Asset-Typ oder alle, und das **EBUCore-Ziel**. Beim
  Speichern der Metadaten prüft der Server die Werte registrierter Felder (falscher Typ, Wert außerhalb der Auswahlliste,
  fehlendes Pflichtfeld); die Meldung nennt jedes Feld. Schlüssel ohne Eintrag bleiben als **freie Felder** erlaubt und
  werden nicht geprüft. Im Bearbeiten-Formular schlägt die Schlüssel-Eingabe die registrierten Felder vor und wandelt
  Zahlen und Ja/Nein automatisch in den richtigen Typ. Das Löschen eines Felds löscht keine gespeicherten Werte.
- **Austausch mit anderen Systemen (EBUCore, EBU Tech 3293):** **„EBUCore ↓"** lädt die Metadaten des Assets samt
  Representations der aktuellen Version als EBUCore-XML (Version 1.10, schemagültig gegen `ebucore.xsd` 1.10.1).
  **„EBUCore ↑"** liest eine solche Datei ein, zeigt vorher, wie viele Werte übernommen werden, und mischt sie in die
  Metadaten (gleiche Schlüssel werden überschrieben, Titel und Beschreibung bleiben). Felder mit EBUCore-Ziel landen im
  passenden Standardelement (z. B. Schlagworte → `subject`); alle übrigen Werte gehen als beschriftete Zusatzfelder
  (`typeLabel`, Tech 3293 §3.19) mit und kommen beim Wiedereinlesen zurück. API: `GET`/`POST /api/v1/assets/{id}/ebucore`
  (`?dryRun=1` für die Vorschau). Mehr: `docs/entwuerfe/ENTWURF-NORMEN-EBUCORE-R103-R143.md`.
- **Versionen:** „+ Neue Version" legt einen Entwurf an (optional auf
  Basis einer früheren Version, mit Änderungsgrund). Eine Zeile anklicken
  zeigt deren **Representations** (z. B. Master, Proxy, Thumbnail mit
  Speicherort und Technik wie 1920×1080 · 25 fps). Representations lassen
  sich nur an einem **Entwurf** hinzufügen oder entfernen;
  **„Veröffentlichen"** macht die Version unveränderlich und zur
  aktuellen Version des Assets (★, „veröffentlicht und damit
  unveränderlich" im Representations-Panel, ohne „Entfernen"-Knöpfe).
  Für geänderte Dateien danach eine
  neue Version anlegen.

![Asset-Versionen: Entwurf v2 mit editierbarer Representation neben veröffentlichtem, unveränderlichem v1](screenshots/asset-versionen.png)

### 5b.1 Dateien von lokalen Hosts oder einem Netzlaufwerk (z. B. Isilon) hinzufügen

„+ Representation" trägt **keine Datei hoch** — Feld „Speicher"
(`filesystem`/`s3`/`http`, frei wählbar) plus „Pfad/URI" registrieren
nur einen **Verweis** darauf, wo die Datei bereits liegt (reine
Katalog-/Such-Metadaten, es werden keine Bytes bewegt). Ein echter
Browser-Datei-Upload über die konfigurierten S3-Speicher-Backends (Entwicklung: `make s3-up`, SeaweedFS)
(Administration → Storage) ist backend-seitig vorbereitet, aber noch
nicht an dieses Formular angebunden.

**Ab Kapitel 86 gibt es dafür den Reiter „Dateien“** (§5h): Dateien eines Ortes ansehen, per Klick als Asset anlegen oder einem Asset zuordnen, in den
Orchestrator-Rechner hochladen und mit Papierkorb löschen; der Asset-Liste fehlt dann nichts mehr — Assets, deren Datei verschwunden ist, lassen sich dort filtern.

Was eine Mediendatei tatsächlich **abspielbar** macht, ist davon
unabhängig: Playout-Nodes (Kanal-Player, MXF-Player, …) lesen ihre
Datei direkt vom Dateisystem des Hosts, auf dem ihr Prozess läuft —
über `OMP_MEDIA_DIR` (Vorgabe `data/media`, relative Pfade bleiben
darauf beschränkt) oder einen absoluten Pfad ohne Einschränkung.
Daraus ergibt sich:

- **Datei liegt auf demselben Rechner wie dieser Node** (z. B. euer
  Laptop, wenn Node und Browser dort laufen): ein ganz normaler
  absoluter Pfad reicht, auch außerhalb des Projektverzeichnisses.
- **Netzlaufwerk/NAS wie eine Isilon:** muss auf dem Host, der den
  Node-Prozess ausführt, selbst gemountet sein (NFS/SMB, außerhalb von
  OMPs Verantwortung) — danach ist es für den Node ein ganz normaler
  lokaler Pfad.
- Ein Verzeichnis oder Netzlaufwerk als durchsuchbare Bibliothek einbinden: Im Tab **File Eingangskontrolle** importiert „Import“ Dateien aus dem Medienverzeichnis (Einstellung `importDir`) als Assets; dort lesen QC und Review die technischen Metadaten per `ffprobe`. Die Player zeigen ihre eigene Medienliste aus dem Verzeichnis `OMP_MEDIA_DIR`.
- Bietet eure Isilon (neuere OneFS-Versionen) ein S3-kompatibles
  Protokoll an, lässt sie sich wie MinIO im Administration-Tab unter
  „Storage" als eigenes Backend eintragen — auch das aktuell nur als
  Backend, noch ohne Browser-Upload-Knopf im Assets-Tab.

## 5c. File Eingangskontrolle (Datei-QC, Review, Conform, Metadaten)

Der Tab **File Eingangskontrolle** ist die Arbeitsliste für neu eingegangene Medien-Assets. Jede Datei durchläuft automatisch eine technische **QC-Analyse**;
danach übernimmt eine Person sie, prüft sie im Player, legt **Segmente** an, erfasst **Metadaten** und reicht sie zur **Freigabe** ein. Die
Originaldatei wird dabei nie verändert.

![File Eingangskontrolle: Arbeitsliste mit Zustand, QC-Ergebnis, Dauer und Format](screenshots/file-eingangskontrolle-liste.png)

- **Liste:** Ansichten „Zu prüfen (frei)“, „Meine“, „QC wartet/läuft/fehlgeschlagen“, „In Bearbeitung“, „Zur Freigabe“, „Freigegeben“, „Archiviert“.
  Doppelklick oder „Öffnen“ zeigt die Detailansicht. Mit dem Funktionsrecht *Dateien importieren* gibt es **Datei importieren** (Dateien aus dem Importverzeichnis
  der Einstellungen); neu eingehende Assets mit lokaler Datei erscheinen automatisch. Bereits importierte Dateien stehen in der Auswahl mit „bereits importiert“
  und lassen sich nicht ein zweites Mal importieren — bei geändertem Inhalt am vorhandenen Eintrag „QC wiederholen“. Während des Imports zeigt der Knopf
  „Wird importiert …“; **Abbrechen** beendet den Import, ohne einen Eintrag zu hinterlassen. „Meine Aufgaben“ zeigt, was einem selbst oder der eigenen Gruppe zugewiesen ist.
  Wer das Recht *Alle Dateien sehen* nicht hat, sieht in der Liste nur Dateien, die ihm oder seiner Gruppe zugewiesen sind oder die er bearbeitet (bei *Freigeben und ablehnen* zusätzlich die zur Freigabe eingereichten).
- **QC-Bericht:** Gesamtstatus (Bestanden / Warnungen / Fehler / **Unvollständig**), Zähler, Regelsatz, Werkzeugversionen. Befunde lassen sich nach
  Kategorie, Ergebnis, Schwere und Text filtern und aufklappen (Messwert gegen Grenzwert, Werkzeug, Zeitpunkt). „▶ Timecode“ springt im Player an die Stelle.
  „QC wiederholen“ (optional mit anderem Profil) erzeugt einen neuen Bericht — die früheren bleiben im Auswahlfeld „Berichte“. Export als JSON (vollständig) oder CSV.
  Eine wartende oder laufende QC lässt sich mit **QC abbrechen** beenden (etwa bei sehr großen Dateien); der Eintrag hat dann kein Prüfergebnis
  und steht auf „QC nicht ausführbar“, bis „QC wiederholen“ die Prüfung neu startet. Befunde, Fehlergründe und der Vergleich
  Original ↔ Aufnahme erscheinen in der Sprache der Oberfläche (Berichte von vor dieser Version nur deutsch; der CSV-/JSON-Export enthält die deutsche Fassung).
  Technische Stream-Metadaten stehen unten aufklappbar.

  ![QC-Bericht einer Datei: ein Fehler (Lautheit), zwei Warnungen, 17 bestanden; Filter, Wiederholen und Export](screenshots/file-eingangskontrolle-qc.png)

- **Wichtig zu verstehen:** „**QC nicht ausführbar**“ (rot, mit Grund) heißt, dass die Analyse nicht laufen konnte — es gibt dann *kein* Urteil über die Datei.
  Ein Befund „Fehler“ dagegen heißt, dass die Analyse lief und ein Problem in der Datei fand. Die Analyse ist eine Probe plus Inhaltsprüfung mit ffmpeg/ffprobe,
  **keine** Strukturvalidierung nach MXF-Standards.
- **Übernehmen:** schließt gleichzeitige Bearbeitung aus (wer zuerst kommt). „Zurückgeben“ gibt frei (der Entwurf bleibt), mit dem Recht *Aufgaben zuweisen* auch
  „Zuweisen …“ (Person und/oder Gruppe, mit **Frist**), „Neu zuweisen“ und „Zwangsfreigabe“. Eine einer Person zugewiesene Datei übernimmt nur diese Person, eine einer Gruppe
  zugewiesene jedes Mitglied (nach „Zurückgeben“ liegt sie wieder im Pool der Gruppe); *Aufgaben zuweisen* darf immer übernehmen. Ist die QC noch nicht fertig, kann je nach Einstellung nicht übernommen werden.
- **Review & Conform:** Links der Player mit dem **Review-Proxy** (Kennzeichnung „PROXY“ — nicht die Originaldatei; Bild n des Proxys ist Bild n der Datei).
  Bedienung: ←/→ ein Bild (Umschalt ±10, Strg ±1 s), Leertaste Wiedergabe/Pause, **Stopp** = anhalten und zum Startpunkt zurück, **Jog** (Ziehen oder Mausrad:
  Einzelbilder) und **Shuttle** (Regler oder J/K/L: −8× … +8×; rückwärts über Einzelbild-Sprünge, nicht jedes Bild wird gezeigt), Timecode-Feld (Taste G),
  I/O setzen In/Out (**Out ist exklusiv**: das aktuelle Bild ist das letzte enthaltene), Alt+I/Alt+O springen hin, `[` `]` springen zu Segmentgrenzen, N legt ein Segment aus
  den Marken an. Befunde der QC erscheinen als rote/orange Marker auf der Zeitleiste.
  **Zoom der Zeitleiste und der Wellenform:** Unter der Zeitleiste stehen **−**, **＋**, **⤢** (ganze Länge), **I–O** (auf die Marken zoomen, ohne Marken um den Spielkopf) und die
  Zoomstufe. Mausrad auf der Zeitleiste zoomt um den Zeiger, Umschalt + Mausrad verschiebt; der Übersichtsstreifen daneben zeigt den gezeigten Ausschnitt und lässt sich ziehen.
  Segmente, Marken und QC-Befunde folgen dem Ausschnitt, ein Klick springt auf das Bild darunter, und in der Wiedergabe wandert der Ausschnitt mit dem Spielkopf mit.
  Die Wellenform hat einen Spitzenwert je Bild — weiter als auf einzelne Bilder (mindestens 10 Bilder im Ausschnitt) lässt sich also nicht hineinzoomen.
  **Proxy wird erzeugt:** Solange der Review-Proxy noch entsteht, zeigt ein **Fortschrittsbalken** den Anteil der erzeugten Bilder (zuerst „wartet“, dann Prozent); danach erscheint der Player von selbst.
  Rechts: **Nutzbarer Bereich**, **Segmente** (Name, In, Out exklusiv, Reihenfolge, Beschreibung; „▶“ spielt den Bereich), danach die **Metadaten** (Pflichtfelder mit *;
  Felder und Auswahllisten stellt der Administrator ein). Überlappungen/Lücken meldet die Oberfläche sofort, wenn die Einstellungen sie verbieten.
- **Speichern/Einreichen:** „Entwurf speichern“ sichert den Stand jederzeit (auch unvollständig). „Einreichen“ prüft vollständig (Pflichtfelder, mindestens ein Segment).
  Je nach Freigabemodus (Einstellung: keiner / eine Person / Vier-Augen) entscheidet danach jemand mit dem Recht *Freigeben und ablehnen* mit **Freigeben** oder **Ablehnen** (Begründung Pflicht).
  Erst mit der Freigabe gehen die redaktionellen Metadaten ins Asset. Abgelehnte oder freigegebene Assets lassen sich mit „Neue Revision“ erneut bearbeiten.
- **Änderungen anderer:** Hat jemand anderes zwischenzeitlich gespeichert oder ist die Quelldatei neu, erscheint ein Hinweis: „Aktuellen Stand laden“ oder
  „trotzdem speichern“ (überschreibt ausdrücklich). Ungespeicherte Änderungen werden beim Verlassen nachgefragt.
- **Verlauf:** Alle Aktionen (wer, was, wann, Zustand von → nach) und die Conform-Revisionen.
- **QC-Profile** (Administratoren, *Administration → Plattform → QC-Profile*): Liste aller Profile mit Kennung und Version (`broadcast-default@1`), dem Standard-Zeichen und einer Kurzfassung der Erwartungen und der Lautheit. **+ Neues Profil** beginnt mit den Werten des mitgelieferten Rundfunkprofils; **Bearbeiten**, **Kopieren**, **Zum Standard machen** und **Löschen** (das Standardprofil und das letzte Profil bleiben). Der Editor enthält die Schwellen für Schwarzbild, Standbild, Stille und **Gamut (EBU R 103 v3.0)** (Flächengrenze, Stichproben je Sekunde, Mindestdauer, Warn-/Fehlerschwelle; die Prüfung tastet die Datei stichprobenweise ab und meldet zusammenhängende Abschnitte; neue Profile haben sie an, bestehende gespeicherte Profile erst nach dem Aktivieren), die Lautheit (EBU R128), Übersteuerung, Bild/Ton-Versatz, die Zeitgrenze und die Erwartungen an die Datei (Auflösung, Bildrate, Halbbilder, Codec, Container, Tonspuren, Abtastrate, Bittiefe, Untertitel). Die Kennung eines neuen Profils folgt dem Namen und lässt sich danach nicht mehr ändern, weil sie in jedem Prüfbericht steht. **Ändern sich die Regeln, steigt die Version automatisch** (reine Umbenennung lässt sie stehen), damit jeder Befund einem Regelstand zuordenbar bleibt. Unsinnige Werte (Warnschwelle über der Fehlerschwelle, negative Zeiten, Pegel über 0 dB …) lehnt der Server mit einer Meldung ab. Ein Profil wird je Datei beim Prüfen gewählt; ohne Wahl gilt das Standardprofil.
- **Einstellungen** (Administratoren): Formular mit den Abschnitten *Freigabe und Prüfung* (Modus, Selbstfreigabe), *Segmentregeln*, *Qualitätskontrolle* (Standardprofil, parallele Prüfungen; die Profile selbst bearbeiten Sie unter *Administration → Plattform → QC-Profile*, s. unten), *Prüfkopie*, *Metadatenformular* (Felder anlegen, sortieren, Typ, Pflicht, erlaubte Werte) und *Import*. Eingaben werden vor dem Speichern geprüft; der Server prüft zusätzlich.
  Das Modul lässt sich mit `OMP_MODULES_DISABLE=review` abschalten; Proxys liegen unter `OMP_REVIEW_DIR` (Standard `data/review`).

**Stream Deck (Review & Conform):** Solange ein Auftrag im Review-Player offen ist, erscheint **Review** als Reiter am Gerät: ◀ 1 / ▶ / 1 ▶, IN, OUT, ＋ Segment, ▶ Bereich, ■ (zurück zum Cue-Punkt), ◀◀ 10 / 10 ▶▶, Anfang/Ende, ◀◀ −2× / ▶▶ 2×, IN/OUT löschen sowie je Tonspur A1… (an/aus) und S1… (Solo). Am Stream Deck + sucht der erste Drehregler bildweise (Druck = Abspielen/Halt), der zweite schaltet das Tempo (−4× … +4×).

## 5c-3. News Cut (Rohschnitt über mehrere Dateien)

Reiter **News Cut**. Ein Schnittprojekt hat eine Bildspur (V), O-Ton (A1) und Voice-over/Atmo (A2). Die Originale
bleiben unverändert. Rechte: *News Cut ansehen*, *Schneiden*, *Ausgeben*; wer schneiden darf, sieht damit das
Material des Eingangs und laufender Aufnahmen.

News Cut läuft als eigener Dienst (Node *News Cut* unter Instanzen; er muss laufen, damit der Reiter erscheint). Er arbeitet immer im Namen der angemeldeten Person und hat selbst keine Rechte. Seine ffmpeg-Läufe erscheinen nicht unter „ffmpeg-Jobs“. Daten eines früheren eingebauten News Cut übernimmt der Administrator einmalig mit `go run ./cmd/newscutexport` und `POST /api/v1/ext/newscut/import` (Recht *Daten übernehmen*).

1. Projekt anlegen (Titel, Format). Material mit abweichender Bildrate wird abgelehnt.
2. Links Material wählen. Laufende Aufnahmen sind mit „● Aufnahme läuft“ markiert und wachsen im Player mit; ein
   Stück von rund 2 s ist schneidbar, sobald es fertig ist.
3. Marken mit **I** und **O** (Pfeiltasten = 1 Bild, mit Umschalt 10, Leertaste = Wiedergabe der Quelle; nach einem
   Klick in die Zeitleiste spielt die Leertaste die Zeitleiste ab). In der Zeitleiste löscht **Entf** den gewählten
   Clip (Umschalt+Entf schließt die Lücke); **Strg+Z** macht Änderungen rückgängig, **Strg+Umschalt+Z** bzw. **Strg+Y**
   wiederholt sie (bis 100 Schritte, auch über Speichern hinweg). Das angezeigte Bild
   gehört zur Out-Marke dazu.
4. Einfügemarke durch Klick oder Ziehen im Lineal über den Spuren setzen, oder Klick auf eine freie Stelle (der kleine Monitor rechts zeigt das Bild an dieser Stelle), dann *Einfügen* (alles dahinter rückt), *Überschreiben*,
   *Nur Bild darüber* (B-Bilder über laufenden O-Ton) oder *Ton auf A2*.
5. Clip anklicken: In, Out, Position, Pegel, Blenden; *Bild/Ton lösen* für J-/L-Schnitt; entfernen mit oder ohne
   Aufrücken.
   **Mit der Maus:** An der linken oder rechten Kante ziehen ändert In bzw. Out, die folgenden Clips rücken mit.
   Während des Ziehens zeigt ein kleines Fenster das Bild an der Kante (bei Out das letzte Bild des Clips).
   Den Clip selbst ziehen sortiert um (eingefügt an der nächsten Schnittkante). Mit Umschalt rückt nichts mit bzw.
   der Clip wird frei auf eine leere Stelle gelegt. B-Bilder über O-Ton und Spur A2 verschieben nie andere Clips.
6. **Voice-over:** *aufnehmen* beginnt an der Einfügemarke; die Zeitleiste läuft dabei stumm live mit (ohne vorher
   zu rendern). Neben dem Knopf zeigt eine Pegelanzeige den Mikrofonpegel (Spitze in dBFS; Sprache etwa −18 bis
   −6 dB, rot = übersteuert). Die Aufnahme wird danach zweistufig (erst messen, dann angleichen) auf −23 LUFS (EBU R 128, True Peak −2 dBTP) gebracht, ältere
   Aufnahmen beim nächsten Zugriff. Unter einem Voice-over senkt das Rendern den O-Ton auf A1 um 12 dB ab (Rampen
   0,25 s); Atmo auf A2 senkt nichts. Die *Mikrofon-Verzögerung* wird am Anfang der Aufnahme abgeschnitten (Wert
   selbst ermitteln). Das Mikrofon geht nur über HTTPS oder auf dem Rechner selbst.
   *▶ Zeitleiste abspielen* (Eingabetaste, Esc stoppt; auch auf dem Stream Deck) spielt die Zeitleiste ab der
   Einfügemarke live aus den Proxys ab, mit Pegeln, Blenden und Absenkung wie beim Rendern. An Clipgrenzen kann es
   kurz haken; maßgeblich bleibt die gerenderte Vorschau.
7. **Speichern** ist ein eigener Knopf.
8. In der Zeitleiste zeigen Video-Clips an In und Out ein kleines Vorschaubild (bei schmalen Clips nur an In), sobald der Proxy der Quelle fertig ist.

**Grafikspur G1:** Über der Bildspur liegt die Spur „G1 Grafik“. **＋ Grafik** legt an der Einfügemarke einen Platzhalter (5 s) an und öffnet das Grafikfenster; dort wird oben die Vorlage gewählt (gruppiert: eingebaut / Renderdienst). Ein Klick auf eine Grafik öffnet das Fenster wieder. **Speichern** bzw. **Speichern und Vorschau rendern** sichern das Projekt; **Abbrechen**, ✕ oder Esc verwerfen die Änderungen an dieser Grafik seit dem Öffnen (eine eben angelegte verschwindet). Wählt man etwas anderes aus, schließt das Fenster und behält die Änderungen. Überlappende Grafiken liegen auf G1 untereinander. Vorlagen, deren Code in der Oberfläche nicht läuft, kann ein externer OGraf-Renderdienst zeichnen: Adresse, Token (verschlüsselt, braucht `OMP_STORAGE_SECRET_KEY`) und Vorgabe unter *Plätze und Anbieter → Grafik-Renderer*; ohne Adresse bleibt alles eingebaut. Die Vorlagen liest der Orchestrator aus dem Vorlagenverzeichnis des Grafik-Nodes (`OMP_OGRAF_TEMPLATES`, Standard `data/ograf-templates`); es muss kein Grafik-Node laufen. Anklicken zeigt im Inspektor Beginn, Länge, bei mehrstufigen Vorlagen die „Fortsetzen“-Marken (Bilder ab Beginn, durch Komma getrennt) und das Formular der Felder; Ziehen verschiebt die Grafik. Der Monitor neben der Zeitleiste zeigt die Grafik über dem Bild, auch beim Abspielen der Zeitleiste. Vorschau und Ausgabe (MP4, MXF) rechnen die Grafik ein: Der Orchestrator zeichnet sie mit einem headless Chromium (`OMP_CHROMIUM`, sonst `chromium` im Pfad) bildgenau mit Alpha und legt sie per ffmpeg über das Bild; nur bewegte Bilder werden einzeln aufgenommen. Im OpenTimelineIO-Export steht sie als Spur „G1“ mit den Vorlagenangaben. Vorlagen aus dem Leinwand-Editor werden bildgenau gezeichnet. Vorlagen mit eigenem Code (z. B. Billboard, Bauchbinden aus der Bibliothek) lädt der Monitor wie das Rendern als Webkomponente: Die Werte aus dem Dialog erscheinen, die Web-Animationen (CSS, `animate`) werden auf die Zeit der Zeitleiste gestellt. Vorlagen mit eigenen Zeitgebern (Uhr, Ticker, `setTimeout`) laufen dabei nicht zeitgenau; solche ohne Nicht-Echtzeit-Unterstützung sind eine Näherung. Fehlt das Modul, erscheint im Monitor eine Markierung, und das Rendern meldet die Vorlage als unbekannt. Ins Playout direkt geht ein Schnitt mit Grafik nicht (erst rendern). Der Knopf **Vorlagen bearbeiten …** neben „＋ Grafik“ öffnet denselben Vorlagen-Editor wie das Panel des Grafik-Nodes (Importieren, Anlegen, Leinwand, Parameter) als großes Fenster; er braucht einen laufenden Grafik-Node, schreibt in die eine Bibliothek, und beim Schließen wird die Vorlagenliste neu gelesen.

**Wiedergabe:** Es läuft immer nur ein Player (Quelle, Zeitleiste oder Ausgabe); wer startet, hält die anderen an, und der laufende ist am farbigen Rahmen zu erkennen.

**Fokus und Tasten:** Die Tasten wirken auf den zuletzt angeklickten Bereich (Quelle, Ausgabe oder Zeitleiste); er trägt die Marke **⌨ Tastatur** und einen farbigen Rand. **Leertaste** Wiedergabe/Pause · **L** Wiedergabe (bei Quelle und Ausgabe erneut: 2×, 4×) · **K** oder **Esc** Stopp · **J** 1 s zurück (kein Rückwärtslauf) · **←/→** 1 Bild, mit Umschalt 10 · **↑/↓** vorherige/nächste Schnittkante (Zeitleiste; sonst 1 s) · **Pos1/Ende** Anfang/Ende · **I/O** Marken der Quelle · **Enter** Zeitleiste abspielen/stoppen · **Entf** Clip löschen (mit Umschalt Lücke schließen) · **Strg+Z / Strg+Y** rückgängig/wiederholen · **Strg+S** speichern. Medientasten der Tastatur (Play/Pause, Stopp) wirken, sofern der Browser sie an die Seite weitergibt.

**Stream Deck:** Ist ein Stream Deck verbunden, erscheint **News Cut** als eigener Reiter am Gerät, solange ein Projekt offen ist. Tasten: ◀ 1 / ▶ (Wiedergabe) /
1 ▶, IN, OUT (mit Timecode), EINFÜGEN, ÜBERSCHR., B-ROLL, ATMO, ◀◀ 10 / 10 ▶▶, ANS ENDE, SPEICHERN, VORSCHAU, MXF, MP4 (Ausgabe mit Fortschritt in %).
Kleine Geräte blättern mit der letzten Taste. Am Stream Deck + sucht der erste Drehregler bildweise in der Quelle (Drücken = Wiedergabe/Halt), der zweite
verschiebt die Einfügemarke.

**Stream Deck als Navigation (nur Administratoren):** Ist ein Stream Deck verbunden, zeigt dessen **Kopfzeile** die App-Reiter (Übersicht, Flow-Editor, Workflows, Alarme, Health …, bei vielen mit Blättertaste). Eine Taste schaltet den Bildschirm um und hebt den aktiven Reiter hervor; klickst du am Bildschirm, zieht das Deck nach. Die bisherigen Deck-Tabs (Node-Panels, News Cut, Review, MCR) stehen dann auf **Home** (⌂); Split gibt es in diesem Modus nicht. **Alarme** und **Health** haben eine eigene Belegung: Links oben stehen Zusammenfassung und eine Sammeltaste, danach folgt je Eintrag eine Taste. Bei den Alarmen färbt die Schwere (rot kritisch, gelb Warnung); ein Druck quittiert (mit dem Kommentar „Stream Deck“), „ALLE“ quittiert alle offenen, quittierte stehen gedimmt dahinter. Bei Health färbt der Gesamtzustand des Nodes; ein Druck setzt dessen Zähler zurück, „ZÄHLER“ alle. Die **Übersicht** zeigt links oben den Gesamtzustand (ALLES OK / HINWEIS / STÖRUNG), dann je Bereich eine Kachel (Alarme, Hosts, Produktion, Medien, Speicher, Netz, System, MCR) und dahinter die einzelnen Probleme (offene Alarme, Hosts offline, gestörte Produktionen, abgestürzte Instanzen, knapper Speicher); ein Druck öffnet die zuständige Ansicht. Ganz rechts in der Kopfzeile steht auf jedem Reiter die **Alarm-Dauertaste** (rot/gelb/grün mit Anzahl); ein Druck öffnet die Alarme. Die Seite der Reiterzeile bleibt beim Umschalten stehen.

**Ausgabe** (immer vom gespeicherten Stand; Fortschritt in % unter der Vorschau):
- *An Playlist anhängen* – nur bei direkt sendbaren Schnitten: hängt die Clips mit Start-/Endmarken an die Playlist
  einer laufenden Playout-Automation an (die bestehende Liste bleibt). Freigabepflicht des Eingangs gilt auch hier.
- *Vorschau rendern* – kleine Fassung mit Ton, Blenden und Voice-over. Abspielen oder Springen in der Vorschau führt
  die Einfügemarke der Zeitleiste mit. Nach jeder Schnittänderung liegt über der Ausgabe der Hinweis, dass sie den
  alten Stand zeigt, mit *Vorschau neu rendern* (nach dem Speichern); solange folgt die Marke der Vorschau nicht.
- *Als MXF/MP4 ausgeben* – aus den Originalen, progressiv; neues Asset, das der Eingang prüft. Erst nach
  Aufnahmeende möglich.
- *OpenTimelineIO exportieren* – für den Schnittplatz; Pegel und Blenden stehen nur in den Zusatzdaten.
- *Playout-Liste exportieren* – Dateien mit Start-/Endmarken, nur bei Schnitten ohne Lücke, Pegel, Blende,
  Voice-over und J-/L-Schnitt. Die Liste wird noch nicht selbst ins Playout geladen, und ob der Player die
  Übergänge ohne Schwarzbild spielt, ist nicht nachgemessen.

Ton einer Quelle: die ersten zwei Monospuren als Stereo, sonst die erste Tonspur.

## 5d. Stream Ingest (geplante Live-Aufnahme)

Der Tab **Stream Ingest** plant Aufnahmen von Live-Quellen (MXL-Sender): einmalig oder wiederkehrend, mit Zeitzone, Priorität und Richtlinien. Eine fertige Aufnahme wird als Asset registriert und erscheint im Tab
**File Eingangskontrolle** (QC, Review). Das System prüft **vorher**, ob die Aufnahme machbar ist — nicht erst beim Start.

![Stream Ingest: Zeitleiste je Host, Kapazität je Ressourcenart, Aufträge und Zeitpläne](screenshots/stream-ingest.png)

- **＋ Zeitplan / ＋ Einzelaufnahme:** Name, Quelle (Auswahl wie im Videomischer: nach Workflow und Node gruppiert, mit Suchfeld; je Node alle Ströme, bei mehr als zwei Sendern auch einzelne), Aufnahmeprofil, **Zeitzone** und Beginn als Ortszeit, Dauer (h:mm), Wiederholung (täglich/wöchentlich mit Wochentagen/monatlich, bis/Anzahl),
  Priorität 0–9, „Wenn die Quelle fehlt“ (warten / begrenzt warten / sofort fehlschlagen — die Aufnahme endet immer zur geplanten Zeit), Versuche bei Abbruch, bevorzugter Host, Zielordner und Dateiname.
  Unter dem Formular zeigt die **Live-Prüfung** bei jeder Eingabe, ob die Aufnahme zugelassen würde — samt Gründen und frühestem möglichem Start, ohne etwas zu speichern.

  ![Dialog „Zeitplan“: Live-Prüfung unten meldet „Machbar auf Host local“ samt Hinweis auf unsichere Bedarfsschätzung](screenshots/stream-ingest-zeitplan.png)
- **Verantwortliche:** Jeder Zeitplan und jede Einzelaufnahme hat eine verantwortliche Person und/oder Gruppe (Standard: wer sie anlegt; ändern darf nur, wer das Recht *Verantwortliche
  festlegen* hat). Aufträge erben sie. Verantwortliche sehen die Aufnahme in ihrer Aufgabenliste und dürfen sie bearbeiten bzw. steuern; Fremde nur mit *Fremde Aufnahmen bearbeiten*.
  Wer *Alle Aufnahmen sehen* nicht hat, sieht in Listen, Zeitleiste und Problemen nur die eigenen (die Auslastung der Hosts bleibt sichtbar). Filter „Meine“ in der Auftragsliste.
- **Probleme** (oben): *VORHERGESAGT* = ein Engpass, der noch nicht eingetreten ist (mit Ursache, Zeitraum, beteiligten Aufträgen und empfohlener Maßnahme); *AKTUELL* = wartet gerade auf Quelle/Host;
  *FEHLGESCHLAGEN* = tatsächlich gescheitert (Stufe und Grund; „Aufnahme gesichert“, wenn eine Datei erhalten blieb). Gründe: Quellenkonflikt, harter Ressourcenmangel, vorübergehend belegt, Funktion fehlt,
  Speicher/Durchsatz reicht nicht, Kapazitätswarnung, unsichere Schätzung.
- **Zeitleiste:** **−** / **＋** oder **Strg + Mausrad** zoomen (bis eine Stunde die ganze Breite füllt, Marken bis 5 Minuten), seitlich blättern mit dem Balken darunter, **Jetzt** springt zum aktuellen Zeitpunkt; die Rechnernamen bleiben dabei stehen. Je Host eine Spur, Aufträge nach Zustand gefärbt, überlappende gestapelt; nicht zugelassene in der gestreiften Spur „Nicht zugelassen“. Klick öffnet Verlauf und Gründe; ⏱ in der Liste kennzeichnet eine
  Zeitumstellung (Uhrzeit existiert nicht → Start danach; Uhrzeit doppelt → die erste zählt).
- **Kapazität je Ressourcenart:** Rekorder, Konverter, CPU, Speicher, Schreibdurchsatz, Speicherplatz, Netz, MXL-Speicher — jede mit eigener Grenze (bewusst keine Gesamtprozentzahl). Balken = bereits reservierte Nutzung im Zeitraum,
  gestrichelt = Warnschwelle, rechts Spitze/Grenze.
- **Laufende Aufnahmen werden nie automatisch unterbrochen.** Eine Zeitplanänderung ersetzt nur künftige Aufträge. „Abbrechen (laufend)“ beendet bewusst; die bisherige Aufnahme wird gesichert und als Asset registriert.
  Stürzt ein Rekorder ab, wird die Teilaufnahme gesichert und (je nach Versuchen) der Rest der Zeit neu aufgenommen. Der Orchestrator darf währenddessen neu starten — die Aufnahme läuft weiter und wird übernommen.
- **Audio-Kanäle neu zuordnen (Kanalplan):** Im Formular unten schaltet „Audio-Kanäle neu zuordnen“ den Plan ein. Jede Zeile ist ein **Ausgabekanal** der Datei und nimmt einen **Kanal einer Quelle** auf — beliebige Reihenfolge
  (↑/↓), mit Gain (−96…+24 dB), Bezeichnung oder **Stille**. „Weitere Quelle“ fügt bis zu sieben Quellen hinzu, von denen **nur der Ton** aufgenommen wird (Bild und Standardton kommen von der Hauptquelle); die Kanalzahl
  jeder Quelle steht dabei. „Hauptquelle 1:1“ setzt alle Kanäle der Hauptquelle als Ausgangspunkt. Grenzen: MXF bis 32 Kanäle (PCM 24 Bit), andere Formate bis 8. Die Zulassung behandelt jede weitere Quelle wie die
  Hauptquelle (Quellenkonflikt und Limit gelten auch für sie); fehlt eine beim Start, wartet die Aufnahme nach der Verspätungsrichtlinie. Die Kanalbelegung steht danach in den Asset-Metadaten (`audioChannels`). Ohne Plan wird der Ton der
  Hauptquelle unverändert aufgenommen. Hinweis: Die Quellen werden über die gemeinsame MXL-Zeitbasis zusammengeführt; Latenzunterschiede zwischen verschiedenen Quellen werden nicht ausgeglichen.
- **Grenzen:** MCA-Labels (Profil `mcaPlan`) beziehen sich auf die Ausgabekanäle der Datei; ein Kanalplan erzeugt sie nicht selbst. Eine Aufnahme hat genau ein Bild.
- **Einstellungen** (Administratoren): Formular mit fünf Abschnitten — *Allgemein* (Vorwärmzeit, Ziel der Startabweichung, Planungshorizont, Zielordner), *Standard-Richtlinien* (Verhalten bei fehlender Quelle, Versuche, Pausen), *Zulassungsregeln* (Quellenlimit, Reserve je Ressource ab Priorität, Verdrängungsvorschlag), *Grenzen je Rechner* (Standard und Abweichungen je Rechner, Warnschwelle, Funktionen) und *Aufnahmeprofile* (Dateiformat per Auswahl, erwarteter Bedarf je Ressource — leer = gemessen/Standard —, optionale Konvertierung mit ffmpeg-Argumenten). Eingaben werden vor dem Speichern geprüft; der Server prüft zusätzlich.
  Messwerte aus abgeschlossenen Aufnahmen ersetzen Standardwerte automatisch („gemessen“ vor „konfiguriert“ vor „Standard“).

## 5d-2. Ziel-Dateiformat AVC-Intra Class 100 (1080/50p, 16 Tonspuren)

Das künftige Dateiformat der Produktion ist **AVC-Intra Class 100** in **1080/50p** mit **16 Tonspuren**. Was die Plattform dafür kann und was nicht:

- **Aufnahme (Recorder):** Das Aufnahmeprofil `avci100` (Node-Option *Aufnahmeprofil* bzw. Parameter `record.profile`; auch `avci50` und `avci200`) schreibt **reine Intra-Bilder in 10 Bit 4:2:2** (x264 mit `avcintra-class`) in eine **MXF**-Datei und **jeden Tonkanal als eigene Mono-Spur** (24 Bit PCM, 48 kHz). Ohne Kanalplan nimmt er die Kanäle der Hauptquelle auf Spur 1 bis 16 und füllt fehlende Spuren mit Stille; mit Kanalplan bestimmt dieser die Spuren. Voraussetzung: Zieldatei auf `.mxf`; die Klasse prüft x264 gegen Auflösung und Bildrate (Class 100: 1080 und 720, Class 200 für die doppelte Rate). Ein ausgewähltes Profil gilt auch für die geplante Aufnahme im Stream Ingest dieses Recorders.
- **Wiedergabe (Player):** Die MXF-Player lesen die Datei mit beliebig vielen Mono-Spuren (die 16 werden eingesammelt; die Standard-Presets sprechen Spur 1–8 an, das mitgelieferte Schema `mxf-16` benennt alle 16 als `pos:1` … `pos:16` für eigene Zuordnungen). **Neu:** Die Bildrate des Player-Ausgangs folgt jetzt der Formatwahl des Workflows (`OMP_FRAMERATE_NUM/DEN`, z. B. 1080p50 → 50/1); bisher war sie fest 25/1. Für 50p-Material **Workflow-Format auf 1080p50 stellen**.
- **Asset / QC:** Das mitgelieferte QC-Profil **„AVC-Intra Class 100 (1080/50p, 16 Tonspuren)“** (`avc-intra-100-1080p50`) prüft das Format: MXF, 1920×1080, 50 Bilder/s progressiv, Codec H.264 mit Profil *High 4:2:2 Intra*, Chroma 4:2:2, mindestens 10 Bit, **genau 16** Tonspuren, 48 kHz, mindestens 24 Bit. Die Lautheit ist in diesem Profil aus (sie gehört zum Programm, nicht zur Einzelspur). Review-Proxys tragen jetzt bis zu 16 Tonspuren (Standard bisher 8; bereits gespeicherte Einstellungen behalten ihren Wert).
- **Grenzen, die man kennen muss:**
  - **Rechenleistung:** Software-Kodierung von Class 100 in 1080/50p schafft auf der 8-Kern-Entwicklungsmaschine rund **28 Bilder/s** (Echtzeit braucht 50, also grob 14 Kerne). Dekodieren ist unkritisch (rund 90 Bilder/s je Kern). Hardware-Encoder (NVENC, QSV, VAAPI) beherrschen AVC-Intra nicht.
  - **Datenrate:** Class 100 in 1080/50p braucht rund **230 Mbit/s** (≈ 29 MB/s, **≈ 100 GB je Stunde**) plus 16 × 1,15 Mbit/s Ton.
  - **MXF-Konformität nicht belegt:** Der Recorder schreibt mit GStreamers `mxfmux` (H.264-Mapping, ffprobe erkennt *High 4:2:2 Intra*, 1920×1080, 50 fps, 16 Mono-Spuren). Ob Fremdsysteme (z. B. Schnittsysteme, Archiv) die Datei als echtes **AVC-Intra-MXF nach SMPTE RDD 9 / ST 381-3** annehmen, ist ohne deren Prüfwerkzeug nicht festgestellt; auch fehlen MCA-Labels und eine Timecode-Spur nach Lieferspezifikation, solange sie nicht über den Kanalplan bzw. `mcaPlan` ergänzt werden. Vor Produktivbetrieb mit der Zielplattform gegenprüfen.

## 5e. Fremdplaylist, Mitlauf (Havarie) und Sendefreigabe

**Aufbau des Panels.** Die Playout-Automation hat Reiter: **Sendung** (Steuerung und Playlist — das Wichtigste, öffnet immer zuerst), **Carts**, **Trigger & Werbung** und **Konfiguration** (Ziele, Preflight-Vorlauf, Standard-Filler, Sendefreigabe, Fremdliste). Der zuletzt gewählte Reiter wird im Browser gemerkt.

**Carts.** Ein Cart ist ein Knopf, der die Sendung sofort unterbricht (Blackclip, Standby, Pausenbild, Hinweis) und danach zum unterbrochenen Event zurückkehrt. Unter „Assets / Carts verwalten“ legst du Carts an und bearbeitest sie im selben Editor wie ein Playlist-Event: **Quelle** (Testmuster, Datei aus der Medienbibliothek, Bild, feste Live-Quelle oder Live-Quelle per Tag), **Dauer** (0 = bleibt stehen, bis RETURN gedrückt wird), **Ton**, **Children** (Grafiken, Node-Befehle usw., wie bei Events) und **Block**: Nach dem Cart laufen weitere Carts der Reihe nach automatisch ab, jedes mit seinen eigenen Children. So lässt sich zum Beispiel „Pausenbild → Hinweisgrafik → Sprecher live“ als ein Knopf bauen. Jeder Schritt braucht eine Dauer, sonst bleibt der Block dort stehen; RETURN beendet den ganzen Block. Das **Symbol** wählst du in einem Dialog (Wiedergabe, Sendung, Ton, Hinweise …) oder gibst ein eigenes Zeichen ein. Läuft ein **Cart-Block** (Cart mit Folge-Carts), schaltet die Dauer jedes Carts automatisch weiter; ein Cart mit **Dauer 0** läuft endlos und bleibt, bis der Operator den Block weiterschaltet: Das Banner „CART ON AIR“ zeigt dann **NÄCHSTES** (Methode `cart.next`), solange Folge-Carts ausstehen; **RETURN** beendet den ganzen Block.

**Neustart ohne Datenverlust.** Playlist, Carts, Zähler und **alle Einstellungen** (Ziele, Audiomischer-Ziel, Werbung, Preflight, Standard-Filler, Sendefreigabe, Cue-Hold) überstehen einen Neustart der Instanz. Ist ein **Channel** gebunden (Workflow-Rolle), liegt der Zustand beim Orchestrator. Läuft die Instanz **freistehend ohne Channel**, sichert sie sich selbst als Datei `.run/playout-automation/state-<Zustandsschlüssel>.json` (Rechte 0600, anpassbar mit `OMP_PLAYOUT_STATE_DIR`); der Zustandsschlüssel bleibt bei einem manuellen Neustart mit neuer Instanz-ID gleich. Der Parameter **persistence** zeigt, welcher Weg aktiv ist. Eine unlesbare Datei wird nie überschrieben, sondern als `.bad` beiseitegelegt.

**Channel verknüpfen.** Im Reiter **Konfiguration** gibt es den Abschnitt **Channel (Speicherung)**: einen vorhandenen Channel auswählen und **Verknüpfen**, **Lösen** oder über **＋** einen neuen Channel anlegen und gleich verknüpfen (Rechte wie in der Playout-Verwaltung). Der Chip „Channel: …“ bzw. „kein Channel“ oben führt direkt dorthin. Ist der Channel schon an eine andere Instanz gebunden, fragt das Panel nach; hat er bereits gespeicherten Inhalt, ersetzt der aktuelle Inhalt der Automation ihn. Beim manuellen Neustart einer freistehenden Instanz zieht der Channel auf die neue Instanz-ID um (erfordert den aktualisierten Orchestrator); Channels, die an eine Workflow-Rolle gebunden sind, löst man im Workflow.

**Mischer einrichten.** Unter **Ziele** gibt es **Mischer jetzt einrichten** und die Option **Mischer automatisch einrichten, sobald verbunden** (Standard aus). Die Automation liest dann die Programme des Channels (Audio-Ausgabe des Channels) und legt im verbundenen **Tonmischer** für jeden Player und jedes Programm (Programmton, Hörfilm, Originalton, Dolby E, 5.1 …) einen Kanal an: Quelle ist der passende Sender des Players, „Ton folgt Bild“ steht auf diesem Player. Im **Bildmischer** werden beide Player angeheftet. Es wird nur hinzugefügt, was fehlt; vorhandene Kanäle und Quellen bleiben, nichts wird gelöscht, ein zweiter Lauf ändert nichts. Auf die **Summe** kommt dabei nur der Programmton; Hörfilm, Originalton, Dolby E und 5.1 werden als Kanäle angelegt, aber nicht in die Summe gemischt (bei Bedarf im Mischer auf einen Gruppenbus legen). Früher eingerichtete Mischer bleiben unverändert: dort bei diesen Kanälen das Routing auf die Summe von Hand abschalten. Wer einen eigenen Mischer baut, findet die Schnittstelle in `docs/contracts/CONTRACT-MIXER-SETUP.md`.

**Audio-Ausgabe je Channel.** Im Reiter **Konfiguration** der Automation gibt es den (aufklappbaren) Abschnitt **Audio-Ausgabe (dieser Channel)** mit demselben Editor wie unter *Admin → Playout → Audio-Ausgabe* (Ausgabegruppen, Spurschemata, Zuordnungsvorlagen, Ersatzregeln, Simulator), aber für das Dokument **dieses Channels**. Ein Channel ohne eigenes Dokument **erbt den Plattform-Standard** (der Admin-Untertab bleibt als Vorlage dafür); erst **Speichern** legt ein eigenes Dokument an, **Eigenes Dokument verwerfen** geht zurück zum Standard. Voraussetzung: die Automation ist mit einem Channel verknüpft. Player und Mischer **in einem Workflow** bekommen automatisch das Dokument des Channels dieses Workflows (beim nächsten Start der Instanz); außerdem bekommen **alle Ziele der Automation** (Player A/B, Audio-Mixer) das Dokument automatisch — die Automation meldet dem Orchestrator ihre Ziel-Labels, die Zuordnung läuft über das Label des Nodes. Player, die keine Automation führt und die in keinem Workflow stehen, bleiben **standalone** (Plattform-Standard); sie können den Channel mit der Umgebungsvariable `OMP_AUDIO_RULES_CHANNEL` (Channel-ID) von Hand wählen. Änderungen wirken erst nach einem Neustart der Player (die Ausgabegruppen sind ihre Sender). Schreibzugriff: Admin.

**Optik, Zähler, Timeline.** Das Panel hat die dunkle **Konsole-2-Optik** der Mischer. Die angehakten **Zähler** (nächstes Live-, Fix-, manuelles Event, Event ohne Quelle) bleiben sichtbar, auch wenn es kein passendes Event gibt — dann steht „… : —“ abgedunkelt da. Über **▤ Timeline** über der Playlist blendest du eine **Zeitleiste** ein (Fenster 5–120 min, im Browser gemerkt): die Events als Blöcke ab der Sendeposition (roter Strich = jetzt; grün = On Air, gelb = Cued, magenta = Live), darunter ihre **Child Events** als violette Balken (grün = aktiv, rot = fehlgeschlagen). Klick wählt das Event bzw. öffnet das Child im Editor. Child Events mit absoluter Zeit stehen nicht auf der Achse.

Diese Funktionen gehören zum Node **Playout-Automation** (Panel-Abschnitt **Fremdliste / Mitlauf**, Einstellung **Sendefreigabe** unter *Ziele*).

**Mehrere Kanäle in einem Workflow.** Jede Playout-Automation steuert die Player und den Bildmischer, deren Rollenname mit ihrem eigenen beginnt, z. B. `channel-a` → `channel-a-player-1`, `channel-a-player-2`, `channel-a-mixer`.

**Playlist laden, anhängen, speichern.** Über der Playlist: **Speichern** lädt die komplette Liste als Datei `<Channel>-<Datum>-<Zeit>.omp-playlist.json` in den Download-Ordner des Browsers (mit allen Eigenschaften: Startarten, Übergänge, Child Events, Audio, Asset-Bezug, Sprungziele). **Laden …** ersetzt die aktuelle Playlist durch eine solche Datei (Rückfrage, wenn die Liste nicht leer ist; die Player werden nicht angefasst, ein laufendes Event wird im As-Run als unterbrochen vermerkt). **Anhängen …** hängt die Events der Datei hinten an. Eine fehlerhafte Datei wird vollständig abgelehnt. Beispiele: `docs/examples/playlists/`.

**Fremdlisten importieren.** *Liste importieren …* öffnet eine Sendeliste eines anderen Automationssystems (Adapter `mpl3`, XML-Sendeliste). Vor dem Übernehmen zeigt eine **Vorschau**, wie viele Sendeevents entstehen, wie viele schon gelaufen sind (werden ausgelassen), was nur *angenähert* (z. B. Überblendung „Fade Cut“ wird zu „Mix“) und was *nicht übernommen* wird (z. B. Logo-/Grafik-Kinder ohne Zuordnung). Dann: **Anhängen** oder **Playlist ersetzen**. Zuordnungen stehen in der Plugin-Konfiguration `foreign-mpl3` (`mediaTemplate`, `liveMap`, `childMap`, `skipDone`, `requireRelease`). Die Liste wird nur gelesen — das Fremdformat ist kein internes Format.

**Mitlauf als Havarie-Playout.** Im Abschnitt *Fremdliste / Mitlauf* Ordner (Watchfolder mit den automatisch gesicherten Listen) und Kanalkennung (z. B. `5000`) eintragen und **Speichern & aktivieren**. OMP liest die jeweils **neueste vollständige** Datei (halb geschriebene werden nie geladen), gleicht sie mit dem letzten Stand ab (neu/entfallen/geändert/umsortiert ⇅) und zeigt, welches Event laut Liste läuft. Die Player werden dabei **nicht angefasst**. **⚠ VERALTET** erscheint, wenn die neueste gültige Datei älter als `maxAgeSec` ist (Standard 900 s) oder ein darin angekündigter Wechsel seit mehr als `graceSec` (Standard 30 s) fällig ist und keine neuere Datei kam (nicht bei Events mit „Hold“). Bereits gespeicherte Einstellungen behalten ihren Wert. Events mit „Hold“ werden mit *Manual Hold* übernommen: sie schalten nicht selbst weiter, die Dauer ist nur Planwert. Alles, was noch nicht abgebildet wird (z. B. Untertitel, VPS, AFD, SOM, Segmente, Makro-Trigger, Audio-Preset), steht im Importbericht. **Havarie ziehen …** ersetzt die Playlist durch die Schattenliste ab dem Event nach dem laufenden; das erste Event bekommt seine geplante Fixzeit. Das laufende Event selbst wird nicht mitgenommen (kein Einsprung mitten in eine Datei).

**Mitspielen (Sync).** In der Betriebsart **mitspielen (Sync)** (Plugin-Konfiguration `mode: "sync"`) spielt OMP die Fremdliste selbst, parallel zum führenden System:

* Jede neue Datei wird als **Einzeländerungen** übernommen (einfügen, ändern, entfernen, umsortieren) — die Playlist wird nie neu geladen.
* Geschaltet wird **nach eigener Uhr**. Läuft dasselbe Event wie laut Liste, wird dessen Beginn übernommen (bis `deviationSec`, Standard 10 s), damit sich Schaltverzögerungen nicht aufsummieren.
* Das **laufende Event** wird nie neu geladen: nur Dauer, Ende, Titel ändern sich, Grafiken kommen dazu oder fallen weg. Nennt die Liste dafür ein anderes Medium, erscheint ein Alarm.
* Das **nächste Event** wird in den letzten `freezeSec` (10 s) vor dem Wechsel nur noch angefasst, wenn mindestens `minRecueSec` (3 s) bleiben, sonst Alarm.
* **Hold / manuelles Weiterschalten:** OMP folgt, sobald die Liste das Folge-Event als `Preroll`/`Running` meldet.
* **Eigene Eingriffe bleiben:** hier geänderte, entfernte oder eingefügte Events werden nicht überschrieben; die Reihenfolge folgt der Liste erst, wenn diese selbst umsortiert.
* Fehlen auf einmal mehr als die Hälfte der Events (unplausible Datei), wird nichts geändert.
* Beim ersten Einschalten bei **stehender** Sendung steigt OMP mitten in das laufende Event ein (Datei ab der passenden Stelle).
* *Havarie ziehen* entfällt in dieser Betriebsart.

**Medien aus der Fremdliste.** Im Mitspielen sucht OMP zu jeder Medienkennung ein **Asset** (Dateiname ohne Endung, sonst Titel; Mehrdeutiges wird nicht geraten). Danach greifen Preflight und automatisches Bereitstellen am Player (Vorlauf: *Preflight-Fenster*). Start-Timecode (SOM) und **Sendesegmente** werden aus der Eingangskontrolle gelöst: Segment *n* der Liste = *n*-tes Segment der **freigegebenen** Revision. Fehlt es, wird das Event **nicht** als ganze Datei gespielt, sondern es greift die Ausfallrichtlinie.

**Grafik, Logos, Audio zuordnen** (Plugin-Konfiguration `childMap`, je Fremd-Art):

* `{"LogoHD": {"type": "LOGO"}, "<Grafikart>": {"type": "GRAPHIC"}}` — Vorlagen-ID = Medienkennung der Liste, Felder mit gleichen Namen; Textwerte (`"1"`) wandelt der Grafik-Node nach dem Vorlagenschema um.
* `"target": "<Label>"` schickt eine Art an einen eigenen Grafik-Node (z. B. je Ausgang); `null` ignoriert sie bewusst (z. B. `"LogoSD": null`). Kennungen, die mit einem Eintrag aus `offMedia` (Standard `transparent`) beginnen, zeigen nichts.
* Audio-Presets bzw. Voiceover: `{"type": "AUDIO", "target": "<Tonmischer>", "method": "…", "params": {"…": "{preset}"}}`; Platzhalter `{media}`, `{preset}`, `{title}`, `{cg.<Feld>}`.
* Jede Grafik belegt eine **Ebene** (Vorlagen-ID, oder `params.layerId`); ihr Ende blendet nur diese Ebene aus, und dasselbe Logo bleibt beim Wechsel zum nächsten Event stehen.

**Regional-Fenster (Trigger an einen zweiten Channel).** `featureMap` macht aus einem Merkmal der Liste ein Kind-Event, z. B. `{"<Merkmal> START": {"type": "CHANNEL_TRIGGER", "delayMs": 0, "params": {"event": "TRIGGER", "target": {"channel": "<Regional-Channel>"}, "args": {"action": "start"}}}}` und entsprechend `"stop"`. Der Ziel-Channel startet sein nächstes noch nicht gesendetes Event bzw. stoppt (Schwarz/Idle-Quelle) zum Sollzeitpunkt; die Berechtigung regeln die Channel-Trigger-Regeln. Platzhalter `{value}`, `{title}`.

**Seitenverhältnis (4:3 in 16:9).** Der Kanal-Player gibt abweichendes Material standardmäßig **mit Balken** aus (`fit`). Je Event wählbar über die Eigenschaft `aspect` (`updateItem`: `fit`, `stretch` = auf volle Breite ziehen, für anamorphes Material ohne Kennzeichnung, `zoom` = Mitte bildfüllend). Aus der Fremdliste über `aspectMap` (AFD-Angabe → Wert, z. B. `{"4:3": "fit"}`). Ein AFD-Signal wird am Ausgang **nicht** erzeugt.

**Ton und weitere Merkmale.** `audioMap` ordnet die Audio-Shuffle-Vorlage der Liste einer OMP-Audio-Zuordnung zu (`{"ST-AD": "<ID>"}`). Loudness, VPS und andere Merkmale lassen sich über `featureMap` als Befehl an einen Node schicken (`{"Loudness": {"type": "NODE_COMMAND", "target": "…", "method": "…", "params": {"preset": "{value}"}}}`). OMP selbst fügt **keine VPS-Datenzeile** ein.

**Aufräumen nach Playlist-Bedarf.** *Dateien → Einstellungen*: Frist in Tagen und die Orte (Medienverzeichnisse der Player) eintragen; Standard **aus**. In den Papierkorb wandern nur **Kopien**, die ein Asset an anderer Stelle mit gleichem Namen und gleicher Größe führt, die seit der Frist unverändert sind und die keine Playlist mehr braucht (verplant, auf Sendung, Cart, unbekannte Zeit oder kürzlich gesendet = bleibt). Ohne Papierkorb-Frist wird nicht aufgeräumt.

**Pullliste.** Abschnitt *Pullliste (fehlende Inhalte)*: je fehlendem Medium, Segment oder fehlender Grafikvorlage ein Eintrag mit erster Sendezeit und Anzahl; jede Minute neu, *Neu prüfen* sofort, *CSV speichern*. Per API: Parameter `pullList` des Nodes (`GET /api/v1/nodes/<id>/params/pullList` über den Orchestrator), Methode `pull.refresh`. Der Reiter **Pullliste** grenzt auf einen *Zeitraum* ein, zeigt mit *Noch* die verbleibende Zeit (*überfällig* rot) und stößt mit *Holen* bzw. *Alles Holbare holen* die Übertragung an; Ersatzfassungen des Parallelkanals stehen mit in der Liste. Andere Systeme lesen sie über `GET /api/v1/playout/channels/{id}/pull-list?hours=24&format=csv` (ohne `format` als JSON).

**Wiedergabebereich (SOM/EOM).** Im Event-Editor (Reiter Allgemein, Datei bzw. Asset) legt *Wiedergabebereich* fest, welcher Teil der Datei gesendet wird: **Media** = ganzer Clip vom ersten bis zum letzten Bild; **Segment** = ein Segment der **freigegebenen** Revision aus der Eingangskontrolle (5c), gewählt nach Nummer mit Name, SOM, EOM und Länge; **User** = SOM und wahlweise EOM oder Dauer von Hand (Format HH:MM:SS.FF, gezählt ab dem ersten Bild der Datei, nicht im Datei-Timecode; EOM 00:00:00.00 = bis Dateiende). Die Event-Dauer folgt daraus (EOM − SOM bzw. Dateilänge). Geprüft wird auf Plausibilität: EOM nach SOM, mindestens ein Bild lang, SOM und EOM innerhalb der Datei — die Länge kommt aus der Eingangskontrolle; ist die Datei dort nicht analysiert, wird nur die Reihenfolge geprüft. Fehler zeigt der Editor sofort an, und der Node lehnt unplausible Werte ab. Beim laufenden Event ist der Bereich gesperrt.

**Zulieferung von Sendelisten (Planungssystem, Datendrehscheibe, Werbetausch).** Statt Dateien zu importieren kann ein fremdes System die Sendeliste direkt liefern. Einschalten: Modul `feed` in der Installation (`OMP_MODULES_ENABLE=feed`), an der Automation des Kanals das Plugin **Zulieferung von Sendelisten** (`schedule-feed`) und unter *Administration → Dienstzugänge* ein Zugang für das fremde System. Die gelieferten Events erscheinen in der Playlist; **auf Sendung nimmt weiterhin nur die Automation bzw. der Bediener**, und was Sie ändern oder entfernen, bleibt so. Nicht zusammen mit Mitlauf oder Parallelkanal.

Werbeblöcke und Events, die kurzfristig getauscht werden dürfen, tragen am ersten Event ein Kennzeichen: **Standard** (es läuft die gelieferte Vorgabe; in der letzten Minute mit Countdown bis zur Frist), **ersetzt ↩** (ein Klick stellt nach Rückfrage den Standard wieder her, solange die Frist läuft), **gesperrt** oder **Ersatz zu spät**; danach **läuft**, **gesendet** oder **teilweise n/m** (laut Sendeprotokoll). Ein Tausch, dessen Medium nicht bereit ist, wird gar nicht erst angenommen. Ein Block wird nie halb getauscht: läuft er, steht er unmittelbar an oder haben Sie eines seiner Events geändert, bleibt er ganz. Technik und Format: `docs/contracts/CONTRACT-SCHEDULE-FEED.md`, Testwerkzeug `tools/feed-probe/`.

**Parallelkanal (barrierefreie oder rechtlich abweichende Fassung).** Ein zweiter Channel sendet das Programm eines Hauptkanals und weicht nur dort ab, wo Ersatz vorgesehen ist oder Rechte fehlen. Einrichten im Reiter **Parallelkanal** der zweiten Playout-Automation:

* *Als Parallelkanal betreiben* einschalten, bei *Ablauf kommt von* die Automation des Hauptkanals (oder die Fremdliste des eigenen Mitlaufs) wählen, dazu *Programmsignal* und *Programmton* des Hauptkanals (Ton: *automatisch* nimmt den Tonmischer des Hauptkanals).
* **Was abweicht**, bestimmen die Marke *Parallelkanal* im Event-Editor des Hauptkanals, *Wiederkehrende Zuordnungen* (Muster auf Titel oder Kennung) und der Knopf *Ersatz …* je Event; dort lassen sich auch einzelne Abschnitte (von/bis) ersetzen. Das *Dateimuster* findet die Ersatzfassung selbst, z. B. `{name}_B.mxf`.
* **Fehlt der Ersatz**, läuft die *Hinweistafel* oder *Evergreen*, nie das Hauptprogramm. Der Reiter warnt vorher (*Vorwarnung*).
* **Handbetrieb:** *Hauptprogramm*, *Hinweistafel*, *Evergreen*, wahlweise nur bis zum Ende des laufenden Events; *Automatik* schaltet zurück.

Gut zu wissen: Der Parallelkanal liegt rund 0,6 s hinter dem Hauptkanal, damit ein gesperrter Beitrag nie auch nur ein Bild lang erscheint. Bild- und Tonmischer sperren dafür unbekannte Quellen; nach dem Neustart eines Players oder Mischers bleibt der Ausgang deshalb meist 1–4 s, auf ausgelasteten Rechnern bis rund 9 s schwarz bzw. still, statt Falsches zu zeigen. Wird direkt am Bildmischer des Hauptkanals von Hand geschaltet, kann der Parallelkanal das nicht erkennen: Eingriffe immer über die Automation des Hauptkanals. Startet die Hauptautomation neu, während ein Event endet, wartet der Hauptkanal auf den Bediener, der Parallelkanal zeigt die Tafel.

Kommt der Ablauf aus einer **Fremdliste**, kennt der Parallelkanal nur die Zeiten der Liste, nicht den wirklichen Stand des Hauptkanals. Er schaltet deshalb mindestens 1 s früher weg und 1 s später zurück (*Sicherheitsabstand*); läuft der Hauptkanal weiter als das hinter seiner Liste her, kann Gesperrtes zu sehen sein. Wo es geht, die Automation des Hauptkanals als Quelle wählen. *Programmton* muss dort von Hand gewählt werden, sonst warnt der Reiter. Findet der Mitlauf Dateien, die nicht zu Kanalkennung oder Dateimuster passen, steht das im Hinweis.

**Beispiel: Hauptkanal und Europa-Fassung (ORF2 / ORF2E).** ORF2E sendet dasselbe wie ORF2, außer dort, wo für Europa die Rechte fehlen. **ORF2E bekommt keine eigene Playlist** — sein Ablauf ist der von ORF2, eingetragen werden nur die Abweichungen. Im Reiter *Sendung* von ORF2E steht deshalb der ganze Ablauf von ORF2 in Playlist-Form: Spalte *Hier läuft* (blau = Abweichung), Chip *Marke*, je Zeile **Ersatz …** (oder Doppelklick); Gelaufenes ist abgeblendet.

![Der Workflow im Flow Editor: je Kanal Automation, zwei Player, Bild- und Tonmischer, Viewer; verbunden ist nur Bildmischer → Viewer](screenshots/workflow-orf2e.png)

*So sieht der fertige Aufbau im Flow Editor aus (Workflow gestoppt, nach **Optimal anordnen**). Jede Kachel ist eine Rolle: Name oben, Node-Typ darunter. Player und Mischer brauchen keine Leitungen, die Automation steuert sie über den Rollennamen.*

1. **Workflow** mit zwei Automationen. Die Rollennamen beginnen mit dem Namen ihrer Automation: `ORF2`, `ORF2-player-1`, `ORF2-player-2`, `ORF2-mixer`, `ORF2-audio` und ebenso `ORF2E`, `ORF2E-player-1` … Je Bildmischer ein Viewer oder Ausgang; die Verbindung nennt den Ausgang `PGM`.
2. **Channels** `ORF2` und `ORF2E` anlegen (*Admin → Playout → Channels*) und an die gleichnamige Rolle binden.
3. Workflow starten; in beiden Automationen unter *Ziele* **Mischer jetzt einrichten** (Ton folgt Bild).
4. In **ORF2E**, Reiter **Parallelkanal**: *Als Parallelkanal betreiben*; *Ablauf kommt von*: Automation `ORF2`; *Programmsignal*: `ORF2-mixer · PGM`; *Programmton*: automatisch; *Hinweistafel*: die Datei, die ohne Ersatz laufen soll; *Ersatz, wenn nichts zugeordnet ist*: Hinweistafel. Speichern.
5. **Wann wird abgewichen?** Je Event im Event-Editor von ORF2 die Marke *Parallelkanal* (Beginn, Ende, beides). Kommen die Listen aus einem anderen System, trägt man in der Plugin-Konfiguration `foreign-mpl3` der ORF2-Automation `"parallelStart": "ORF2E START"` und `"parallelStop": "ORF2E STOP"` ein; dann entstehen die Marken beim Import bzw. Mitlauf von selbst.
6. **Was läuft stattdessen?** In ORF2E im Reiter *Sendung* (oder *Parallelkanal*): **Ersatz …** beim Event. Zur Wahl stehen Live-Quelle, Datei, Bild, Hinweistafel, Evergreen oder Hauptprogramm, für das ganze Event oder für Abschnitte (*von/bis* in Sekunden). Das geht auch bei Events ohne Marke. Ohne Eintrag gelten die *Wiederkehrenden Zuordnungen*, dann das *Dateimuster* (z. B. `{name}_E.mxf`), dann der Standardersatz.
7. **Senden:** TAKE nur in ORF2. ORF2E läuft mit; *Am Ausgang* zeigt, ob Hauptprogramm oder Ersatz läuft.

Zum Ausprobieren legt `python3 tools/orf2e-demo/setup.py --start` diesen Aufbau mit Testclips an (Workflow „Demo ORF2 / ORF2E“): Magazin, ein Spielfilm ohne Europa-Rechte (markiert, in ORF2E kommt die Tafel), Sport. Der Aufbau braucht zwölf Nodes; auf kleinen Rechnern nach dem Test stoppen.

**Metadaten des Clips im As-Run (Regie, Musikliste für AKM …).**

1. Unter **Assets → Felder…** die gewünschten Felder anlegen, z. B. „Regie“ (Text) und „Musikliste“ (Datentyp *Tabelle* mit den Spalten Titel, Komponist, Verlag, Dauer). Am Asset trägt man sie über *Bearbeiten* ein; Tabellen haben je Eintrag eine Zeile (*Zeile hinzufügen*).
2. Unter **Admin → Playout → As-Run** den Channel wählen, **Metadaten …** öffnen, die Felder ankreuzen und *Auswahl speichern*. Die Auswahl gilt je Channel.
3. Ab dem nächsten Start hält jeder gesendete Clip (auch ein Cart) die Werte fest, so wie sie **zum Sendezeitpunkt** am Asset stehen. Spätere Änderungen am Asset ändern den Ausstrahlungsnachweis nicht; frühere Einträge werden nicht nachgefüllt.
4. **CSV exportieren** gibt je Feld eine Spalte aus. Bei Tabellen kann man neben dem Knopf wählen, dass es **je Tabellenzeile eine CSV-Zeile** gibt (z. B. je Musiktitel eine Meldezeile).

Das Asset wird über den Asset-Bezug des Events gefunden, sonst über den Dateinamen, wenn genau ein Asset diese Datei hat; andernfalls bleibt der Eintrag ohne Metadaten. Gilt für den Fernseh-As-Run, nicht für das Radio-Protokoll.

**Haupt- und Nebenchannel im As-Run nebeneinander.** Unter *Admin → Playout → As-Run* den Haken **Verknüpfte Channels parallel** setzen. Vorgewählt sind die Channels desselben Workflows und jene, die über eine Trigger-Regel verbunden sind; weitere wählt man dazu. Die Tabelle zeigt je Channel eine Spalte (Gleichzeitiges in einer Zeile, Klick auf den Eintrag öffnet den Rückblick), die **Timeline** je Channel eine Zeilengruppe auf gemeinsamer Zeitachse. *CSV exportieren* bleibt beim oben ausgewählten Channel.

**Sendefreigabe.** *Sendefreigabe verlangen* (Ziele; Node-Option `OMP_REQUIRE_RELEASE`) bzw. je Event *Sendefreigabe* (Event-Editor, Datei): Das Event geht nur auf Sendung, wenn die Datei im Eingang (5c) **QC grün** hat **oder manuell freigegeben** wurde; eine Ablehnung im Eingang gilt immer. Gesperrte Events zeigen 🔒 mit Begründung, werden nicht gecued/getaket, und es greift die Ausfallrichtlinie des Events (halten, überspringen, Ersatzdatei …). Ist der Eingang nicht erreichbar, gilt die Datei als **nicht freigegeben**. Eine Datei, die noch nicht angekommen ist, bleibt als nicht verfügbar markiert, bis sie im Medienverzeichnis liegt.

**Secondary Record und Überschreibschutz.** `record.start` des Recorders hat das Argument `overwrite` (Standard **aus**): Liegt die Medien-ID schon als Clip vor (im Aufnahmeverzeichnis oder im Verzeichnis der Option *Clip-Verzeichnis*), wird die Aufnahme abgelehnt. Mit `overwrite=true` wird bewusst überschrieben.

**Durchlauf-Test.** `python3 tools/durchlauf-e2e/e2e.py` legt dauerhaft den Workflow „Durchlauf Playout“, den Channel „Durchlauf“ und den Prozess „Durchlauf Eingang“ an (nichts wird aufgeräumt, zum Weitertesten im Reiter *Workflows* starten) und fährt den ganzen Weg von der neuen Datei bis zum Vergleich.

**Aufnahme gegen Original vergleichen.** Im Eingang gibt es im Detail den Reiter **Aufnahme-Vergleich**: Aufnahme wählen (zweiter Eintrag im Eingang), dann *Vergleichen*. Geprüft werden Dauer (±1 Bild, einstellbar), Bildrate (exakt), Auflösung/Codec (Hinweis), Ton und Bildqualität (SSIM ≥ 0,98 auf einer 10-s-Stichprobe, einstellbar). Der **Vorlauf der Aufnahme** wird standardmäßig aus den Bildern bestimmt (die Aufnahme beginnt meist etwas vor oder nach dem Event); ist das Bild dafür zu ruhig, gilt der eingetragene Wert. Dieselbe Funktion gibt es als `POST /api/v1/review/items/{id}/compare`.

## 5e-2. Radio: Sendeverzögerung, Automation, Studio und Lautheit

**Radio: Sendeverzögerung (Audio-Verzögerung).** Der Node *Audio-Verzögerung (Radio)* hält das Programm um die eingestellte Zeit zurück (Standard 8 Sekunden) — so lässt sich ein Versprecher oder ein unerwünschter Anrufer per **Dump** noch vor der Sendung wegwerfen. Programm an den Eingang „Programm“ legen, den Ausgang „Programm verzögert“ zur Sendung/Aufnahme führen. *Dump* (Methode `dump`, Wert in Millisekunden) springt sofort nach vorn; die Verzögerung baut sich danach von selbst wieder auf, indem der Ton unmerklich um 1 % langsamer läuft (einstellbar). Fällt das Programm aus, läuft die Verzögerung erst leer, dann springt die „Notquelle“ (zweiter Eingang, z. B. ein Notprogramm) ein; kommt das Programm zurück, füllt sich die Verzögerung neu, ohne dass der Sender abreißt.

**Radio: Sendebetrieb (Radio-Automation).** Das Bedienfeld der Radio-Automation (Node *Radio-Automation*, Ziel ist der *Segue-Player*) zeigt im Reiter *Sendebetrieb* die Uhr, die geladene Sendung und die **Playlist**: je Zeile Startzeit, Art (Titel, Jingle, Gesprochenes), Dateiname, die Marken *Intro* und *Outro* (Segue-Punkt) und die Dauer; die nächste Zeile ist grün markiert („bereit“). Rechts stehen *Start*, *Stopp*, *Laden*, *Cue*, *Reset*, *Übergang*, die Hilfsfenster *Navigator*, *Bearbeiten*, *Planung*, *Modtext*, *Teleprompter* und *Protokoll* sowie der Vorhörbereich (PFL) und die frei belegbaren *Hotkeys*. Unten laufen die beiden Abspielkarten **M1** und **M2** (jeweils mit Wellenform und Restzeit) und in der Mitte der Zähler „Nächstes in …“. Die weiteren Reiter: *Planung* (Sendungen vorbereiten und importieren), *Playlist*, *Übergänge* (Übergangs-Editor mit Wellenformen und verschiebbaren Marken), *Moderation* (Moderationskarten und Notizen zur Sendung) und *Protokoll* (As-Run). Die Automation plant aus den Marken die Übergänge (Titel→Titel als Kreuzblende am Segue-Punkt, Jingle über dem Ausklang) und schickt die Stimmen mit Vorlauf (Standard 30 s) an den Segue-Player. Eine fertige Vorlage mit allen Radio-Nodes ist der Workflow *Radio-Moderationsplatz* (`orchestrator/internal/workflows/templates/radio-moderationsplatz.json`).

**Ton am Moderationsplatz.** Zum Platz gehören ein **Mikrofon** (Node *WebRTC Gateway (Phone Camera)*: im Panel einen Einladungslink erzeugen und auf dem Handy oder im Browser öffnen) und ein **Audio Monitor**, der die Programmsumme des Mischers abhört. Der Mischer legt beim Start je einen Kanal für den Segue-Player (offen) und das Mikrofon (stumm) an. Welche reinen Ton-Rollen er selbst anlegt, steht in der Rollen-Einstellung `OMP_AUDIO_MIXER_AUTO_AUDIO_ROLES` (Rollennamen, durch Komma getrennt). Ein Kanal ohne Quelle spielt einen Prüfton: solche Kanäle entfernen oder stumm schalten.

![Radio-Automation, Reiter Sendebetrieb: Playlist mit Marken, feste Zeiten, Werbeblock, Steuerknöpfe, Moderationskarte, Abspielkarten M1/M2](screenshots/radio-sendebetrieb.png)

**Reiter Planung** — Wochenplan mit den Sendungen des Tages und das Formular der Sendung (Titel, Zeitfenster, Moderation, Freigeben, *Auf Sendung laden*, Versionen):

![Radio-Automation, Reiter Planung: Wochenplan und Sendung](screenshots/radio-planung.png)

**Reiter Playlist** — der Log als Tabelle: Intro, Segue-Punkt, Start in der Datei, Pegel, harte Uhrzeitmarken, Werbeblock mit Soll-Länge und Prüfung „passt“. *Log laden* übergibt den Stand an den Segue-Player:

![Radio-Automation, Reiter Playlist](screenshots/radio-playlist.png)

**Reiter Übergänge und Übergangs-Editor** — jedes Titelpaar mit seiner Blende; *Bearbeiten* (oder Doppelklick auf die Zeit in der Playlist) öffnet den Editor mit den Wellenformen beider Titel, verschiebbaren Marken (Segue-Punkt, Einsatz, Ende der Blende, Intro-Ende, Beginn), Kurven, Vorhören des Übergangs und der Sendequalitäts-Prüfung:

![Radio-Automation, Reiter Übergänge](screenshots/radio-uebergaenge.png)
![Übergangs-Editor mit Wellenformen und Marken](screenshots/radio-segue-editor.png)

**Reiter Moderation** — Karten mit Lesezeit-Schätzung, an einen Titel oder den Sendungsbeginn gehängt, und Notizen zur Sendung:

![Radio-Automation, Reiter Moderation](screenshots/radio-moderation.png)

**Radio: Meldungen (Verkehr, Gefahr, Nachrichten).** Im Reiter *Sendebetrieb* liegt der Bereich *Meldungen*. Eine Taste löst die Meldung aus: *Sofort*, *Zum nächsten Musikende* oder *Um* einer Uhrzeit; Gefahrenmeldungen starten immer sofort und verdrängen andere Meldungen. Je Meldung sind Jingle, Quelle, Höchstdauer, Programm stumm oder leiser und die Rückkehr (gleiche Stelle, nach der Uhr, nächstes Element) einstellbar (*Meldungen bearbeiten*). *Ende* schließt regulär ab, *Abbrechen* kehrt sofort zurück. Fehlt ein Jingle, startet die Meldung ohne ihn.

**Studio-Logik und Kontakte.** Die *Studio-Logik* (Mikrofongruppen mit Sendelampe und Cough-Haltetaste, Studio-Übergabe, Regeln für Rotlicht und Lautsprecher-Stummschaltung) und der *GPIO*-Node (Ein- und Ausgänge, Simulator) haben eigene Bedienfelder:

![Studio-Logik: Mikrofongruppen, Studio-Übergabe, Regeln](screenshots/radio-studio-logik.png)
![GPIO: Eingänge und Ausgänge mit Namen und Fail-Safe](screenshots/radio-gpio.png)

**Radio: Lautheitsprüfung (Eingang).** Im Eingang (Datei-Prüfung) gibt es zwei mitgelieferte Profile für Tondateien: *Radio Produktion (EBU R 128)* prüft −23,0 LUFS mit ±0,2 LU Toleranz und True Peak bis −0,7 dBTP; *Radio Kurzform (EBU R 128 s1)* gilt für Spots und Jingles und verlangt zusätzlich, dass die höchste Short-term-Lautheit −18,0 LUFS nicht überschreitet. Nach jeder Prüfung steht die gemessene Lautheit am Asset (Integrated, Lautheitsumfang, True Peak, höchster Short-term-Wert); sie dient später der automatischen Pegelanpassung beim Abspielen. Dateien unter 3 Sekunden haben keinen Short-term-Wert.

## 5e-2a. Raumhall (Node „Reverb / Room“)

Der Node legt Hall auf einen Ton: **Mono, Stereo oder 5.1**, mit einem
**gerechneten Raum** (Sprecherkabine, Studio, Konferenzraum, Theater,
Konzertsaal, Kirche, Platte, Halle oder eigene Maße) oder mit einer **eigenen
Impulsantwort** (WAV-Datei).

**Zwei übliche Arten, ihn zu verschalten**

- **Insert:** Mischer-Bus → Hall → Ausgang. Betriebsart „Insert (Original +
  Hall)“; „Direktanteil“ 0 dB lässt das Original unverändert.
- **Paralleler Hallweg** (für Sprache und Gesang): Die Quelle geht an einen
  Mischerkanal **und** zusätzlich direkt an den Hall; dessen Ausgang belegt
  einen zweiten Kanal. Betriebsart „Nur Hall“. Beide Kanäle in eine Gruppe
  legen, damit Fader und Stummschaltung gemeinsam wirken, und im Workflow den
  Latenzausgleich (§4.3) einschalten.

Über einen Aux-Bus des Tonmischers geht es auch, dann kommt die Vorhaltezeit
des Mischers als zusätzliche Vorverzögerung dazu.

**Bedienfeld:** Raum anklicken (mit „Überblenden“ 0 s klingt der alte Raum
aus), Hallanteil, Vorverzögerung, Filter und Breite einstellen. „Raum rechnen“
wirkt erst mit **Anwenden**. **Presets** speichern alle Einstellungen; sie
lassen sich auch aus Prozessen und Playout-Ereignissen abrufen. Oben stehen
Zustand, Bereitstellung in Millisekunden, mittlere Last und Pegel.

**Eigene Dateien:** im Kasten „Datei hochladen“ WAV wählen, eine **Kategorie**
eintragen (frei, vorhandene werden vorgeschlagen; darf leer bleiben) und die
**Lizenz** angeben (bei CC BY auch Urheber und Quelle). Aufgerufen wird die Datei
im Kasten „Räume“ unter „Eigene Impulsantworten“: nach Kategorie gruppiert und
filterbar, ein Klick auf den Namen lädt sie. *Bearbeiten* ändert Kategorie und
Lizenz nachträglich (auch für Dateien, die über den Reiter „Dateien“ kamen). 1, 2 oder 4 Kanäle für Stereo
(4 = True Stereo: LL, LR, RL, RR), 5 oder 6 für 5.1, höchstens 10 s. Die
Dateien liegen im Medienordner unter `reverb-ir`.

Der Ton behält seinen Zeitstempel; der Hall liegt nur rund 15 ms später
bereit. Sehr lange Räume mit vielen Kanälen lehnt der Node ab und nennt die
passende „Höchste Halllänge“.

## 5e-2b. Klare Sprache (Node „Clear Speech“)

Erzeugt aus dem Programmton eine **zweite Tonspur** mit besser verständlicher Sprache, zum Beispiel für Menschen mit Hörbeeinträchtigung.
Das Programm selbst wird nicht verändert. Die neue Spur behält den Zeitstempel des Originals und steht nach rund 15 ms bereit, mit
installiertem Sprachmodell nach rund 55 ms.

**Anschließen.** Drei Eingänge: **Programm**, **Sprache**, **Hintergrund**. Am besten liefert der Tonmischer Sprache und Hintergrund als zwei
eigene Busse (alle Mikrofone der Sprecher auf den einen, alles andere auf den anderen). Ohne diese Spuren genügt „Programm“; dann arbeitet der
einfache Filterweg. Der Ausgang heißt „Klare Sprache“.

**Sprachmodell.** Es trennt die Sprache aus dem fertigen Mix und muss einmal geladen werden (`make clarity-model`, 8 MB; im Offline-Paket
enthalten). „Automatisch“ nimmt getrennte Spuren, sonst das Modell, sonst den Filterweg. Bei Geräuschen und Applaus arbeitet es gut, bei
Musik deutlich schwächer: auch Teile der Musik hält es für Sprache. Kommt das Modell nicht nach (Last) oder fällt es aus, läuft der Node auf
dem Filterweg weiter, meldet das und kehrt selbst zurück. Die Zeile „Sprachmodell“ im Bedienfeld zeigt Zustand und verspätete Blöcke.

**Bedienfeld.** Oben steht, was gerade läuft: getrennte Spuren (grün), Sprachmodell (grün), einfacher Filterweg (grün) oder Original (gelb). Darunter die Stufe:

| Stufe | Ziel-Abstand Sprache – Hintergrund | größte Absenkung des Hintergrunds |
|---|---|---|
| Leicht | 10 LU | 6 dB |
| Klar (Vorgabe) | 15 LU | 12 dB |
| Stark | 20 LU | 18 dB |

Die Werte sind Startwerte, keine Norm. Eigene Werte stellen Sie mit den Reglern ein (die Stufe heißt dann „Eigene Werte“). Der Hintergrund wird
nur dann abgesenkt, wenn gesprochen wird, und nie ganz entfernt. „Bypass“ gibt das Original aus. Die Messwerte zeigen den Abstand vorher und
nachher sowie die Lautheit beider Spuren; die neue Spur wird an die Lautheit des Programms angeglichen. Alle Einstellungen und Presets bleiben
über Stop und Start des Workflows erhalten.

**Grenzen.** Ohne Modell und ohne Spuren gilt: Der Filterweg trennt nicht: bei Stereo betont er die Mitte, in der oft auch Musik liegt. Bei 5.1 wirkt er besser, weil die Sprache
meist im Center liegt. Fällt die Sprachspur im Betrieb aus, läuft der Node mit Modell oder Filterweg weiter und meldet das. Die Spur ersetzt keine Audiodeskription und keine Untertitel.

## 5e-2c. Audio-Plugins (Node „Plugin Host“)

Der Node lädt Effekte in den Formaten **CLAP, LV2 und VST3** als Kette von bis
zu acht Plugins, Mono bis 7.1.4. Plugins sind **nicht** mitgeliefert. Ihre
Lizenz prüft, wer sie einsetzt. Eigene Plugin-Fenster gibt es nicht.

**Einrichten (Administrator, je Rechner)**

1. Plugin ablegen: CLAP nach `~/.clap` oder `/usr/lib/clap`, LV2 nach `~/.lv2`
   oder `/usr/lib/lv2`, VST3 nach `~/.vst3` oder `/usr/lib/vst3` (auch
   `/usr/local/lib/…`, oder ein Ordner aus `OMP_PLUGIN_PATH`). Bei LV2 und
   VST3 zählt der ganze Ordner `*.lv2` bzw. `*.vst3`. LV2 aus der
   Distribution braucht außerdem die Bibliothek `lilv`.
2. Freigeben: im Bedienfeld unter **Freigaben (Administrator)**, oder auf dem
   Rechner mit `omp-plugin-host approve <Datei>` (`list`, `revoke <Datei>`).
   Die Freigabe gilt für genau diesen Inhalt; nach einem Update des Plugins ist
   sie neu zu erteilen. Freigeben heißt: dieser Code wird ausgeführt.

Ohne Freigabe wird die Datei nicht geöffnet. Plugins laufen in einem eigenen
Prozess ohne Netz und ohne Zugriff auf Benutzerdateien (Paket `bubblewrap`).
Plugins mit Lizenzserver, Netzzugriff oder Kopierschutz im Benutzerordner
funktionieren darin deshalb nicht.

**Bedienfeld:** Plugin suchen, wählen und *Plugin hinzufügen*. Je Plugin:
Reihenfolge, *Umgehen*, *Entfernen*, *Preset-Datei laden* und die
Parameterliste (angezeigt werden höchstens 120, die Suche grenzt ein).
**Presets** speichern Kette und Einstellungen. Kette und Werte bleiben beim
Stop/Start des Workflows erhalten.

**Werkspreset:** Bringt ein Plugin eigene Presets mit, steht an seiner Zeile
eine Auswahlliste. Die Wahl ersetzt die Einstellungen dieses Plugins. Nicht
jedes Plugin hat welche. Bei VST3 erscheinen auch `.vstpreset`-Dateien aus
`~/.vst3/presets/<Hersteller>/<Plugin>/` bzw. `/usr/share/vst3/presets/…`.

**Preset-Datei laden:** Damit lässt sich an einem Arbeitsplatzrechner
eingestellt und hier übernommen werden: VST3 `.vstpreset`, LV2 die
Zustandsdatei (`.ttl`), die ein anderer Host speichert, CLAP die Presetdatei
des Plugins. Höchstens 6 MiB; Verweise auf weitere Dateien (z. B.
Impulsantworten) werden nicht mitgenommen.

**Kanäle:** Ein Plugin, das weniger Kanäle kann als eingestellt, läuft je
Kanalpaar oder je Kanal (steht an seiner Zeile); bei Mono-Plugins bleibt der
LFE unbearbeitet. Im Workflow gibt `OMP_PLUGIN_LAYOUT` das Layout vor.

**Verzögerung:** Der Ton kommt immer um die **Reserve** später heraus
(Vorgabe 2400 Samples = 50 ms) und behält seinen Zeitstempel. Plugins, die
mehr Verzögerung brauchen als die Reserve, meldet der Node; dann die Reserve
erhöhen (kurze Tonunterbrechung). Bei Bildbezug den Latenzausgleich (§4.3)
einschalten.

**Störungen:** Stürzt ein Plugin ab oder hängt es, läuft der Ton unbearbeitet
weiter und der Prozess startet neu. Nach fünf Ausfällen in zehn Minuten bleibt
die Kette aus, bis jemand *Wieder zulassen* drückt. Ein fehlendes oder nicht
freigegebenes Plugin behält seine gespeicherten Einstellungen. Steigt
„verpasst“ laufend, ist der Rechner zu langsam für die Kette.

VST ist eine eingetragene Marke der Steinberg Media Technologies GmbH.

## 5e-3. Grafikvorlagen (OGraf) und Child Events

**Eigene Grafikvorlagen (OGraf-Editor, Anfang).** Im Panel des Grafik-Nodes öffnet „Vorlagen bearbeiten…“ die Bibliothek: Vorlagen suchen, neu anlegen, duplizieren, umbenennen (ID ändern), löschen sowie als ZIP ein- und ausführen. Im Reiter *Allgemein* stehen Name, Version, Autor, Schritte und gewünschte Auflösung, im Reiter *Parameter* die Eingabefelder der Vorlage (Text, Mehrzeilig, Zahl, Ja/Nein, Farbe, Auswahl mit Vorgabe und Pflicht), im Reiter *Quelltext* alle Dateien samt Bildern und Schriften. Das Fenster zeigt, ob die Vorlage dem OGraf-Standard entspricht; Fehler verhindern das Speichern. Eine bearbeitete Vorlage erscheint beim nächsten Einblenden neu; eine laufende Grafik bleibt unverändert. Im Editor speichert Strg+S, *Verwerfen* stellt den zuletzt gespeicherten Stand wieder her. Das Panel zeigt vor dem Einblenden eine Vorschau mit den eingegebenen Werten; Vorlagen mit eigenem Programm zeigen stattdessen ihr Vorschaubild oder einen Hinweis. Ersetzt ein Update eine mitgelieferte Vorlage, liegt die bisherige Fassung unter `.vorherige/` im Vorlagenordner. Eine Vorlage kann ein „Fenster“ (`data-ograf-zone`) markieren: Der Bildmischer legt dann ein Bild (z. B. Programm oder Preset) genau dort ein (Squeeze-back) oder fährt im Fenster den Paternoster-Übergang. Die Kopplung stellst du im Panel des Grafik-Nodes im Abschnitt *Layout-Kopplung (Bildmischer)* ein: Sobald eine Grafik mit Fenster auf Sendung steht, erscheint dort je Fenster eine Karte. Wähle *Bild im Fenster (PIP)*, den Mischer, die Quelle (zum Beispiel den Preset-Bus oder eine Kamera) und den PIP-Slot und klicke *Koppeln*; das Bild folgt dem Fenster, auch während die Grafik einfährt. Für den **Paternoster** wählst du *Fenster für Paternoster* (z. B. mit der mitgelieferten Vorlage „Paternoster-Rahmen“) und stellst am Mischer den Übergang „PATERNOSTER“ (▼/▲) ein: PGM und Preset laufen dann im Fenster der Grafik aneinander vorbei. **PIP-Wand (umgekehrte Richtung):** Die mitgelieferte Vorlage „PIP-Wand“ zeichnet ein Hintergrundbild mit drei durchsichtigen Fenstern (`pip1`–`pip3`), Rahmen und je einer Beschriftung (Schriften, Farben, Hintergrundbild-URL sind Parameter). Hier führt nicht die Grafik die Bilder, sondern der Mischer die Grafik: Wähle je Fenster *Fenster folgt PIP-Slot*, den Mischer und den Slot (Fenster 1 = Slot 1 usw.). Rahmen, Schrift und Ausschnitt folgen dann der Pose des Slots aus der PIP-Szene (z. B. „PIP 1“). Klickst du im PGM-Monitor des Mischers ein PIP an, vergrößert es der Mischer wie bisher, die Grafik fährt mit; die anderen Fenster und ihre Rahmen werden ausgeblendet, ein zweiter Klick fährt zurück. Der Grafik-Key (DSK) liegt im Mischer **über** den PIPs; die Grafik schneidet die Fenster aus, deshalb sind auch runde Ecken möglich (Parameter *Eckenradius*) und beim Vergrößern verschwinden die übrigen PIPs hinter dem Hintergrund. Beschriftungen sitzen als Reiter über dem Rahmen. Nach einem Neustart des Grafik-Nodes blendet er seine Ebenen wieder ein, und der Mischer findet die Grafik als DSK-Quelle über ihren Namen wieder (die Sender-ID ändert sich bei jedem Start). Die Grafik muss auf Sendung stehen; die Fahrzeit (Parameter *Fahrzeit der Fenster*, Standard 500 ms) soll der Fokusfahrt des Mischers entsprechen. **Gleichlauf mit dem Video:** Der Mischer meldet jede PIP-Fahrt mit absoluter Startzeit, die Grafik rechnet sie mit derselben Kurve nach. Weil das Grafikbild einige hundert Millisekunden bis zum Mischerausgang braucht, beginnt der Mischer eine gekoppelte Fahrt um den Vorlauf plus 150 ms später (Methode `pip.setAnimDelay` am Mischer, setzt der Grafik-Node selbst), und die Seite zeigt die Pose von „jetzt + Vorlauf“ (`leadMs`). Standard-Vorlauf 250 ms, unter Last gemessen (Lücke im Fenster ab etwa 300 ms, gemessen mit weißer Quelle); auf einem unbelasteten Rechner passten 150 ms besser. Beim **Zurückfahren** (schrumpfende Fenster) liegt das Video weiter vorn als beim Vergrößern; dafür addiert die Seite einen Zusatz-Vorlauf (Standard 200 ms, `OMP_OGRAF_FOLLOW_RETURN_EXTRA_MS` oder `layout.setLead` mit `returnMs`), und die Startverzögerung des Mischers wächst um denselben Betrag. Einstellbar zur Laufzeit mit der Methode `layout.setLead` (`ms`) am Grafik-Node oder mit `OMP_OGRAF_FOLLOW_LEAD_MS`; auf dem Sendehost nachmessen. Folge: Ein Klick auf ein PIP setzt sich erst nach Vorlauf plus 150 ms (Standard 400 ms) in Bewegung, solange eine Kopplung besteht. *Lösen* hebt die Kopplung auf; sie bleibt auch nach einem Neustart erhalten. **Mehrstufige Vorlagen, Zeitleiste, Aktionen:** Der Reiter *Leinwand* (Vorlage „＋ Designer“) kennt Schritte (Element sichtbar von/bis Schritt, Weiter-Taste), eine Zeitleiste mit Wiedergabekopf für Ein- und Ausblenden, eigene Schriften, Bilder, Mehrfachauswahl und Drehung sowie *Aktionen* (z. B. „Hervorheben“: Puls, Blinken, Wackeln, Hüpfen auf ausgewählten Elementen), die im Panel des Grafik-Nodes als eigene Knöpfe erscheinen. Der Knopf „▶ Sendetest“ im Editor blendet die gespeicherte Vorlage auf dem Grafik-Node ein.

**OGraf-Pakete importieren (ZIP mit mehreren Vorlagen, Unterordnern).** Der Import im Editor nimmt mehrere Dateien auf einmal und ZIP-Archive mit beliebig vielen Paketen, auch in Unterordnern (jedes `*.ograf.json` ist ein Paket). Unterordner wie `resources/` oder `lib/` bleiben erhalten (bis 6 Ebenen, 24 MB je Paket). Liegen mehrere Manifeste im selben Ordner (SPX-Pack), bekommt jedes Paket sein Hauptmodul und nur die Unterordner, auf die es verweist. Nicht übernommen werden versteckte Dateien, verschachtelte ZIPs und unbekannte Dateitypen; sie stehen in der Meldung. **Grenzen:** Vorlagen, deren Code `eval` oder `new Function` braucht (z. B. Lottie-Ausdrücke wie bei der Streamshapers-Bauchbinde), blockt die Sicherheitsrichtlinie; der Import warnt, die Vorlage läuft dann evtl. nicht. SPX-Vorlagen laufen mit eigenen Zeitgebern (Scrubben in News Cut nur ungefähr); `TICKER_RSS` bleibt leer, weil seine Daten von einem SPX-Server kommen. Das Textfeld der EBU-Vorlage „Minimal“ ist im Manifest fälschlich als Farbe (`color-rrggbb`) gekennzeichnet; der Dialog zeigt es als Text, weil der Vorgabewert keine Farbe ist. Die Vorlage „OGraf-Logo“ hat keine Felder. Im Reiter *Dateien* lassen sich mehrere Dateien auf einmal hochladen.

![Bildmischer mit PGM-Monitor: Die Grafik „PIP-Wand“ legt Rahmen und Beschriftungen genau auf die drei PIP-Fenster](screenshots/pip-ograf-folgt-wand.png)

![Nach einem Klick auf ein PIP im PGM-Monitor: Das PIP ist vergrößert, Rahmen und Beschriftung der Grafik fahren mit, die anderen Fenster sind ausgeblendet](screenshots/pip-ograf-folgt-fokus.png)


**Layout-Kopplung je Vorlage, Fensterliste und Fokus-Verhalten.** *Zuordnung je Vorlage:* Die Kopplung (Mischer, Slot, Art) gilt für die Vorlage, die die Ebene gerade zeigt. Wechselt die Ebene zu einer anderen Vorlage, ruht die Zuordnung und erscheint wieder, sobald du zur ersten Vorlage zurückkehrst; im Abschnitt *Layout-Kopplung* siehst du immer nur die Karten der aktuellen Vorlage. Ein zuletzt gesetzter PIP-Slot am Mischer bleibt beim Wechsel stehen (er wird nicht von selbst ausgeschaltet). Ältere Zuordnungen aus gespeicherten Workflows gelten unverändert für jede Vorlage der Ebene. *Fensterliste:* Eine Vorlage kann ihre Fenster im Manifest benennen (Zusatzfeld `v_omp_zones`: Kennung, Name, optional ein Slot-Vorschlag). Das Panel zeigt dann den Namen („Fenster 1“) statt der Kennung und belegt bei einem Vorschlag Art und Slot vor; du klickst nur noch *Koppeln*. Zusatzfelder in OGraf-Manifesten müssen nach dem Standard mit `v_` beginnen; die mitgelieferten Vorlagen halten sich daran, ältere importierte Vorlagen mit Feldern wie `designWidth` bleiben nutzbar, der Editor meldet dazu eine Warnung. *Runde Ecken (PIP-Wand):* Mit *Eckenradius* und *Eckenform* formt die Grafik die PIP-Fenster. *alle* rundet alle vier Ecken, *diagonal* nur rechts oben und links unten (zeigt, dass die Form von der Grafik kommt). Das Video im Mischer bleibt rechteckig; der Grafikhintergrund schneidet die Ecken ab, deshalb gilt die Form nur, solange die Grafik auf Sendung steht. Die Eckenform erscheint im Eingabeformular, sobald der Grafik-Node neu gestartet wurde. *Vergrößertes Fenster (PIP-Wand):* Die Vorlage hat die Option **„Vergrößertes Fenster verdeckt die anderen“** (`focusCover`, Standard an). Klickst du im PGM-Monitor ein PIP an, liegt dessen Video wie am Mischer über den anderen Fenstern: Rahmen und Beschriftung der anderen werden überall dort ausgespart, wo das vergrößerte Fenster liegt, auch während es zurückfährt. Ist die Option aus, bleiben die Beschriftungen der anderen Fenster über dem vergrößerten Bild stehen (nur der Rahmen wird ausgespart). Mitgelieferte Vorlagen („PIP-Wand“, „Paternoster-Rahmen“) aktualisiert der Grafik-Node beim Start selbst, wenn das Programm eine höhere Version mitbringt; eine von dir umgebaute Vorlage (ohne lesbare Version) bleibt unberührt. Die Option erscheint im Eingabeformular der Vorlage, sobald der Grafik-Node neu gestartet wurde.

**Mitgelieferte Sendevorlagen (Kapitel 94).** Der Grafik-Node bringt zwölf fertige Vorlagen mit (Kennung `omp-…`, Anzeigename `OMP_…`; ebenso heißen die älteren mitgelieferten Vorlagen jetzt `OMP_Untertitel`, `OMP_PIP-Wand`, `OMP_Paternoster-Rahmen`, ihre Kennungen blieben unverändert), die beim Start installiert werden (und mit einer höheren Programmversion aktualisiert werden; eine von dir umgebaute Vorlage bleibt unberührt): *Bauchbinde*, *Schlagzeile/Eilmeldung*, *Newsticker*, *Senderlogo (Bug)*, *Uhr/Countdown/Stoppuhr*, *Ergebnis-Tafel*, *Titelkarte*, *Gleich/Danach*, *Ortsmarke*, *Zitat* sowie *Trenner Wipe* und *Abspann*. Alle haben Farben, Texte und Größen als Parameter, sind in Prozent der Bildhöhe/-breite gebaut (jede Auflösung) und lassen sich als ZIP weitergeben (Editor → Export). **Bauchbinde, Schlagzeile, Titelkarte, Danach, Ortsmarke, Zitat und Ergebnis-Tafel sind Designer-Vorlagen: im Editor öffnen und im Reiter *Leinwand* grafisch bearbeiten** (Elemente verschieben, Farben, Schriften, Animation). Die übrigen (Ticker, Logo, Uhr, Trenner, Abspann) rechnen oder animieren per Code und sind im Reiter *Quelltext* änderbar. Wichtig: Beim Update des Programms wird eine mitgelieferte Vorlage nur ersetzt, wenn ihre Version höher ist — willst du eine eigene Fassung behalten, nutze *Duplizieren*. **Trenner Wipe:** ein roter Verlaufsbalken fährt über die linke Bildhälfte von oben nach unten, einer über die rechte von unten nach oben; bei der Hälfte der Dauer ist das Bild voll verdeckt (Parameter *Volle Deckung* gibt etwas Spielraum), dann fahren sie weiter hinaus. Als Child Event am Ende eines Events: Beginn = Wechselzeitpunkt minus halbe Dauer (Standard 1800 ms → 900 ms vor dem Ende, Dauer 1800 ms); die Vorlage beendet sich selbst. **Abspann:** am Beginn des Events (Verzug 0, Dauer = Parameter *Dauer bis Vollbild*, Standard 10 s) beginnt das Video gesqueezt rechts, links erscheinen Titel, Regie, Redaktion, Produktionsjahr, Zusatzzeilen und optional Sponsor-Logos; am Ende zieht das Video wieder auf Vollbild. Dafür im Panel unter *Layout-Kopplung* das Fenster „Video“ als *Bild im Fenster* mit einer zweiten Mischerebene (die das Programm der ersten zeigt) koppeln; ohne Kopplung bleibt das Fenster durchsichtig.

**Grafik- und Child-Editoren ohne JSON.** Im Event-Editor der Playout-Automation (Reiter *Child Events*) und im Panel des Grafik-Nodes (ograf) gibt es keine JSON-Textfelder mehr: Grafikvorlagen zeigen ihre Felder samt Listen und Gruppen als Formular, Vorlagen ohne Schema und Webhooks nutzen freie Felder (Name, Typ Text/Zahl/Ja-Nein/Liste/Gruppe, Wert), und bei Node-Befehlen schlägt der Editor Methoden und Argumente des Ziel-Nodes vor.

**Werte aus der Playlist in Child Events (Kapitel 95).** In jedem Textfeld eines Child Events (Grafik-Felder, Parameter eines Node-Befehls, Webhook-URL und -Inhalt) steht rechts der Knopf **{ }**. Er öffnet einen Assistenten, mit dem du Werte aus der Playlist einsetzt — etwa „Gleich: *Titel des nächsten Events* um *20:15*“ oder die Restzeit bis zum Ende. Drei Schritte: **① Von welchem Event?** Voriges, aktuelles (das, zu dem das Child gehört), nächstes, übernächstes (N-tes davor/danach), das gerade laufende, erstes/letztes, an einer Position, ein bestimmtes — oder **suchen**: „erstes Event danach, dessen Titel *Wetter* enthält und das länger als 1 Minute ist“ (Bedingungszeilen mit Feld, Operator und Wert; gesucht werden kann nach allem, auch nach Medien-Metadaten). **② Welche Angabe?** Titel, Dateiname, Typ, Startzeit, Endzeit, Dauer, Zeit bis zum Start, Zeit bis zum Ende, seit dem Start vergangen, Notiz oder ein Medien-Metadatum (z. B. Interpret, Genre). **③ Wie soll sie aussehen?** Eine Liste aller passenden Darstellungen, jede mit dem Ergebnis, das du bekämst, wenn das Child *jetzt* startet — Uhrzeit (20:15 / 20:15:00), „heute 20:15“ / „morgen“ / Wochentag, Datum, Timecode, Bilder, Sekunden, hh:mm:ss, „in 5 Min“ und weitere; bei Texten Groß-/Kleinschreibung, Kürzen, Ersatztext, wenn nichts da ist. Ein Klick auf die Zeile wählt sie, **Einfügen** setzt den fertigen Platzhalter (z. B. `{{next.start|short}}`) an die Cursor-Stelle. Unter einem Feld mit Platzhalter siehst du live, was daraus wird. Der Platzhalter wird erst **beim Start des Childs** eingesetzt, mit den dann gültigen Zeiten. Gibt es das Gewünschte nicht (kein nächstes Event, Metadatum fehlt), bleibt das Feld leer statt den Platzhalter zu zeigen. Zahlenfelder einer Vorlage nehmen über **{ }** ebenfalls einen Platzhalter auf (der Assistent liefert dort Sekunden/Bilder als Zahl). Die vollständige Schreibweise steht in `docs/funktionen/PLAYOUT-AUTOMATION.md` §4a.

## 5f. Kernbindung, Temperatur und Leistungsaufnahme

**Kernbindung (CPU-Pinning).** Jede Instanz hat die Option **CPU-Kerne (Bindung)** (Gruppe *Leistung*, `OMP_CPU_AFFINITY`; je Instanz oder je Typ setzbar). Leer = keine Bindung (Standard). Eintrag als Liste, z. B. `2-3` oder `0,2,4`: der Node läuft dann nur auf diesen Kernen (`taskset`, auch auf entfernten Hosts über den Host-Agent). Sinnvoll nur auf Produktions-Hosts, um zeitkritische Nodes (Ausgang, Playout, Geräte-Gateways) vor Batch-Arbeit wie QC oder Transcodes zu schützen; eine falsche Liste kostet nur Leistung. Ungültige oder auf dem Host nicht vorhandene Kerne werden mit einer Warnung im Log ignoriert, der Node startet dann ungebunden. Die Option überlagert eine im Katalog festgelegte Bindung (`realtime.cpus`).

**Laststeuerung (Playout).** Ein gecuetes Event hält den Standby-Player am ersten Bild an (Option *Gecuetes Event am Preroll anhalten*, Standard an) und dekodiert erst beim Take. Der Bildmischer rechnet seine Programm-/Preset-Ebenen in einem YUV-Format mit Alpha (AYUV) statt RGBA und braucht dadurch im Sendebetrieb rund ein Fünftel weniger CPU.

**Wie die CPU-Werte zu lesen sind.** Es gibt drei verschiedene Zahlen: (1) die **Host-CPU** im Hosts-Reiter (aus dem Gast-Betriebssystem, Prozent *aller* Kerne), (2) die **Instanz-CPU** (nur die vom System gestarteten Nodes, Prozent *eines* Kerns, daneben der Anteil am Host) und (3) bei virtuellen Maschinen (z. B. Crostini) die Anzeige des **Gastgebers** (Task-Manager des Browsers). Die Instanz-Summe enthält *nicht* die Infrastruktur (Datenbank, etcd, NATS, Registry, den Orchestrator selbst, Browser, Compiler). In einer VM kann die Gast-Gesamtauslastung zu niedrig ausfallen, weil sie die Zeit des Hypervisors nicht sieht; die Summe der Prozesszeiten und die Anzeige des Gastgebers liegen dann näher an der Wahrheit.

**Temperatur und Leistung.** Im Reiter *Hosts* zeigt die Spalte **Temp. / Leistung** die CPU-/Plattformtemperatur (gelb ab 75 °C, rot ab 85 °C; der Tooltip listet alle Sensoren) und die Leistungsaufnahme: das CPU-Paket aus dem RAPL-Energiezähler oder — bei Geräten mit Akku — die Gesamtleistung. **Ohne Sensor steht „–“, nie 0**: virtuelle Maschinen und Container liefern oft keine Werte, RAPL ist auf neueren Kerneln nur mit Rechten lesbar. Der externe Alarm meldet einen Host, dessen Temperatur länger als `OMP_ALERT_LOAD_SECONDS` über `OMP_ALERT_TEMP_C` liegt (Standard 85 °C, 0 = aus), und die Erholung. Im Verlauf der Hosts (Reiter *Hosts → Verlauf*) gibt es die Reihen **Temperatur** (°C) und **Leistung** (W) für 1 h bis 30 Tage (Stundenwerte in der Datenbank); ohne Sensor bleibt die Reihe leer (*nicht gemessen*). Für Prometheus liefert `/metrics` `omp_host_temperature_celsius{host=…}` und `omp_host_power_watts{host=…,source=rapl|battery}` — nur für Hosts mit frischer Telemetrie und gemessenem Wert. Die Werte stammen aus `/sys` (hwmon, thermal, powercap, power_supply) und kosten nur wenige kleine Dateilesungen je Messung.

**Workflows in der Host-Ansicht.** Jede Host-Kachel hat unter dem Kopf einen eigenen Unterbereich „Workflows“: dort stehen die Workflow-Kacheln dieses Hosts, egal ob gestoppt oder gestartet, fest untereinander. Node-Kacheln beginnen darunter; neu gestartete oder verschobene Nodes überlappen die Workflows nicht mehr. Workflow-Kacheln lassen sich nicht frei verschieben, ein Doppelklick öffnet den Workflow wie bisher.

**Alarm-Symbol im Flow-Editor.** Auf der Kachel einer Instanz erscheint ein ⚠, wenn sie abgestürzt ist, schon neu gestartet wurde oder offline ist; ein Klick öffnet die Diagnose.

**Nodes als Container-Pakete.** Auto-Untertitel, Grafik (OGraf) und Intercom lassen sich als Container-Image mit allem Zubehör paketieren (`deploy/container/build.sh <Typ>`, Import `import.sh`, Entfernen `uninstall.sh`). Das Entfernen löscht Image und – bei der letzten Version – das Datenvolumen des Nodes. Der Intercom-Container nutzt das Host-Netz, damit WebRTC erreichbar bleibt. Die Standard-Installation startet Grafik und Intercom weiterhin als normale Programme. Die Container-Pakete stehen daneben im Katalog als „OGraf Grafik (Container)“ und „Intercom (Container)“ (Typen `omp-ograf-pkg`, `omp-intercom-pkg`; Import mit `OMP_IMPORT_TYPE=omp-ograf-pkg sh deploy/container/import.sh omp-ograf`, Entfernen mit `uninstall.sh omp-ograf-pkg`). Ist `OMP_OGRAF_TEMPLATES` beim Orchestrator als absoluter Pfad gesetzt, hängt „OGraf Grafik (Container)“ diese Vorlagenbibliothek ein (Katalogfeld `templateLibrary`); News Cut und Container sehen dann dieselben Vorlagen. Ohne die Angabe bleiben die Vorlagen im Datenvolumen des Containers. Distributionen ohne WPE (z. B. Ubuntu 26.04) nutzen für Grafik dieses Paket. Ist der Host neuer als die Image-Basis (glibc) oder liegt kein Programm vom Host vor, baut `build.sh` libmxl und den Node selbst im Container (`deploy/container/build-inside.sh`; erzwingen mit `OMP_BUILD_IN_CONTAINER=1`, Parallelität mit `OMP_BUILD_JOBS`). Der erste Lauf dauert lange und braucht rund 8 GB Platz; der Zwischenstand bleibt im Volume `omp-node-builder`. Auto-Untertitel ist davon ausgenommen: Seine Engine wird weiterhin auf dem Host gebaut.

## 5g. Automatische Untertitel

Der Node **Auto-Untertitel** erkennt gesprochene Sprache aus einem Audiostream und erzeugt daraus Untertitel: live in der Untertitel-Ebene eines Grafik-Nodes und als fortlaufende SRT-Spur. Quelle, Sprache, Grafik-Node und Spurname stellst du in der Kachel ein; „Spur starten“ beginnt eine neue Datei in `data/subtitles`. Der Text erscheint mit einigen Sekunden Verzug nach dem Sprechen, die Spur enthält die echten Sprechzeiten. Die Erkennung läuft lokal (whisper.cpp) und braucht mehrere Rechenkerne. Einrichtung, Grenzen und Zeitverhalten: `docs/funktionen/ASR-UNTERTITEL.md`.

**SRT aus einer Datei (mit Sprechern).** Im **Eingang** öffnest du eine Datei und wählst den Reiter **Untertitel**: Tonspur, Sprache, Sprecheranzahl (**1 = ohne Sprechererkennung, Standard**; automatisch / 2 … schaltet die rechenintensive Sprechererkennung ein), Namen in der Reihenfolge des ersten Auftretens und die Schreibweise (`Alice: …`) einstellen, **SRT erzeugen**. Der Auftrag läuft auf einem **dedizierten Datei-Node** (Auto-Untertitel mit Aufgabe `file`, zusätzlich zur Live-Instanz gestartet) — Live-Nodes nehmen keine Dateiaufträge an, damit die Live-Untertitelung nie gestört wird; Fortschritt, Abbrechen, Download und Löschen stehen in der Liste. Dasselbe gibt es als Prozess-Schritt **Untertitel (SRT)**. Das Ergebnis hängt am Asset und liegt als Spur in `data/subtitles`; den dort angezeigten Namen trägst du im Kind-Event **SUBTITLE** der Playout-Automation ein. Spielt der Grafik-Node am Ausgang so eine Datei, **pausiert** die Live-Untertitelung des Auto-Untertitel-Nodes von selbst. Damit die Untertitel auch bei Halt, Pause und Sprung bildgenau laufen, den Sender „Zeitcode (ANC)" des Kanal-Players auf den Empfänger „Zeitcode" des Grafik-Nodes ziehen (zeigt zugleich Viewer und Messgerät an). Die Sprechererkennung muss einmal per `sh tools/asr-engine/install-diarization.sh` eingerichtet werden (ohne sie entsteht SRT ohne Sprecher). Details und Grenzen: `docs/funktionen/ASR-UNTERTITEL.md`.

Der Viewer zeigt die Untertitel auch, wenn sein Untertitel-Eingang am CEA-608-Ausgang hängt (er liest Text und CEA-608). Ist ein Untertitel-Eingang vorhanden, steht sein Zustand (Wiedergabe/Bereit/Aus) in der Diagnose des Nodes.

## 5g-2. Gebärdensprach-Avatar

Der Node **Gebärdensprach-Avatar** setzt Untertitel in Deutsche Gebärdensprache (DGS) um und liefert einen animierten Avatar als Fill+Key-Ausgang für das Bild-in-Bild im Bildmischer. Er rechnet selbst (Software, keine Grafikkarte) und nur, solange jemand das Bild liest.

**Verdrahten:** den Untertitel-Ausgang von *Auto-Untertitel* (Text-Strom oder CEA-608) auf den Eingang „Untertitel“ des Avatars legen; Fill und Key wie bei einer Grafik an den Mischer (PIP-Ebene oder DSK). **Größe und Lage auf dem Sendebild** stellst du im Mischer ein (PIP-Box oder PIP-Preset). Die **Bildgröße des Avatars** selbst (klein 360×405, mittel 480×540, groß 600×675) und die **Hintergrundkarte** (besser lesbar im kleinen Bild) sind Optionen der Instanz.

**Was er tut:** Der Text wird in Sätze zerlegt, Wörter werden auf Gebärden abgebildet (Füllwörter entfallen, Zeitangaben stehen vorn, das Verb hinten, die Verneinung dahinter mit Kopfschütteln, das Fragewort am Ende mit Frage-Kopfhaltung). **Unbekannte Wörter** werden buchstabiert (Fingeralphabet), Zahlen als Zahlgebärde. Ist ein Satz **überwiegend unbekannt**, wird er nicht geraten, sondern als **Text im Bild** gezeigt. Die Option **Rückfall bei unbekannten Wörtern** (`OMP_SIGN_FALLBACK`, live als Parameter `fallback`) wählt, ob der Satz **buchstabiert** wird (`spell`, Standard — der Text bleibt zur Kontrolle sichtbar) oder nur der Text erscheint (`text`, ohne Bewegung). Solange kein freigegebenes Lexikon vorhanden ist, ist jeder Satz ein Rückfall — der Avatar bewegt sich dann im Standardmodus `spell` (Fingeralphabet), im Modus `text` gar nicht. Läuft der Avatar dem Untertitel hinterher, gebärdet er schneller; bei großem Rückstand werden ältere Sätze verworfen (Zähler „verworfen“ im Zustand).

**Freigabe:** Gebärden kommen aus dem **Lexikon** (`data/sign/lexicon.json`, Beispiel `deploy/sign/lexicon.example.json`). Nur Einträge mit `"verified": true` — von Gebärdenden am Kontaktbogen geprüft — kommen auf Sendung; alles andere behandelt der Node wie unbekannt. Prüfen: `omp-sign-avatar --lexicon-check data/sign/lexicon.json --sheet bogen.png` meldet Fehler mit Pfad ins Lexikon und erzeugt ein Bild mit allen Gebärden Schlüssel für Schlüssel. Die Regeln (Füllwörter, Zeit-, Verneinungs-, Fragewörter, Rückfall-Schwelle) liegen als Datei (`OMP_SIGN_RULES`, Vorlage `deploy/sign/rules.example.json`); die eingebauten Standardregeln sind ein **Entwurf**, den Fachleute prüfen müssen. **Das Fingeralphabet ist eine Näherung** und gehört vor produktivem Einsatz von Gebärdenden geprüft.

**Im Panel:** `auto` (Untertitel automatisch gebärden), `speed`, Zustand (Warteschlange, Verzug, verworfen, gebärdet, als Text, letzte Glossen, Anteil unbekannt), Lexikon-Stand. Methoden: `translate` (Text wie einen Untertitel behandeln — zum Ausprobieren der Regeln), `speak` (nur buchstabieren), `stop`.

## 5g-3. Zeitcode (SMPTE ST 12-2) und Versatzmessung

Der **Kanal-Player** liefert neben Bild und Ton einen Ausgang **„Zeitcode (ANC)“**: die Medienposition des laufenden Clips (00:00:00:00 = Clipanfang) als ST-12-2-Zeitcode, ein Wert je Bild und **auf demselben Bild-Takt wie das Bild** (Zeitcode und Bild können nicht auseinanderlaufen). Bei Pause und Halt bleibt der Wert stehen; ohne Clip mit Medienzeit (Testbild, Live, Standbild) bleibt er leer.

**Bildmischer:** Jede Ebene hat einen Ausgang **„PGM Zeitcode (ANC)“** mit dem Zeitcode der Quelle, die gerade auf Programm liegt. Quellen mit Zeitcode-Ausgang am selben Gerät erkennt der Mischer selbst; liegt eine Quelle ohne Zeitcode auf Programm (Testbild, Freeze), ist der Zeitcode leer — kein falscher Wert.

**Anzeigen und Verbraucher:** Viewer (Eingang „Zeitcode“, Overlay) und Messgerät (große Anzeige, Sprungzähler) zeigen ihn an. Der **Grafik-Node** folgt ihm beim Abspielen einer Untertiteldatei (SRT): Der Parameter `clock` von `subtitle.start` (`auto` | `timecode` | `free`) wählt, ob die Untertitel dem Zeitcode folgen (bildgenau, auch bei Halt und Suchen) oder frei laufen; `auto` folgt dem Zeitcode, wenn einer anliegt.

**Zeitcode im Messgerät gegen Medientakt und Bild:** Im Reiter ANC zeigt das Messgerät unter dem Zeitcode zwei Prüfungen. **Drift zum Medientakt:** Der Abstand zwischen Zeitcode und dem Ursprungszeitpunkt des Grains (MXL-Zeit) darf konstant sein (Startwert, Clip-Position), aber sich nicht ändern; ändert er sich um ein Bild oder mehr, steht die Drift in Rot und der Fehler „Zeitcode läuft dem Medientakt davon“ im Verlauf. Bei Sprung oder stehendem Zeitcode (Halt, Pause) beginnt der Bezug neu, das gibt keinen Fehlalarm. **Bild zum Daten-Grain:** Zu jedem Zeitcode-Grain muss ein Videobild mit demselben Ursprungszeitstempel angekommen sein (Toleranz ein Viertel Bildabstand); die Zähler „Bild zum Daten-Grain ✓“ und „ohne Bild“ zeigen, ob Zeitcode und Bild zusammengehören. Dazu muss auch der Video-Empfänger des Messgeräts verbunden sein; ohne Video bleibt die zweite Prüfung leer. Bei Drop-Frame-Zeitcode gilt eine Toleranz von zwei Bildern (Minutenwechsel). Die Genauigkeit entspricht der MXL-Zeit, nicht einer Hardware-Messung.

**Versatz zum Bild messen:** `tools/tc-offset/make-clip.sh` erzeugt einen Testclip mit eingebranntem Bildzähler (16 Balken in der obersten Zeile), `tools/tc-offset/measure.py --clip <Datei>` startet eigene Test-Instanzen (Player, Mischer), vergleicht je Bild den Zähler im Bild mit dem Zeitcode und gibt den Versatz in Bildern aus (positiv = Zeitcode eilt dem Bild voraus). Gemessen: **0 Bilder** am Player und am Mischer-Programmausgang. Grenzen: Überblendungen zwischen zwei Quellen, mehrere Ebenen und das Multiviewer-Overlay sind nicht gemessen.

## 5h. Dateien (Explorer, Papierkorb, „Datei fehlt“)

Der Reiter **Dateien** (Einstellungen: Administration → Plattform → Betrieb → Dateien) zeigt die Mediendateien der **Orte** (Medienordner, Proxys, Untertitel, Aufnahmen …) auf dem Orchestrator-Rechner und auf den Hosts und
verwaltet sie: ansehen, einem Asset zuordnen, hochladen, löschen und wiederherstellen. Er braucht die Funktionsrechte *Dateien ansehen* (`files.view`),
*Dateien löschen und wiederherstellen* (`files.delete`), *Gesperrte Dateien löschen (Erzwingen)* (`files.force`), *Dateien hochladen* (`files.upload`) und
*Orte und Dateieinstellungen verwalten* (`files.admin`). Hintergrund und Entscheidungen: `docs/entwuerfe/ENTWURF-DATEIVERWALTUNG.md`.

- **Nach Ort:** links die Orte (Host, Rolle, freier Platz, Anzahl im Papierkorb), rechts der Ordnerinhalt. Je Datei stehen **Rolle** (Master, Proxy, Untertitel,
  Aufnahme …), **Gehört zu** (das Asset), der **Dateizustand** und ein Schloss-/Warnsymbol (🔒 gesperrt oder in Verwendung, ⚠ Hinweise). Das Häkchen
  **„nur verwaiste Dateien“** durchsucht den ganzen Ort (bis 3000 Dateien) nach Dateien, auf die kein Asset, kein Untertitel und keine Aufnahme verweist.
- **Als Asset anlegen / Zu Asset hinzufügen:** gewählte Dateien werden je ein neues Asset (veröffentlichte Version, Status „Registriert“, erscheint im Eingang) bzw. als
  Representation an einem Entwurf eines vorhandenen Assets angehängt (erst „Veröffentlichen“ macht die Version gültig). Dateien, die schon zu einem Asset gehören, werden nicht doppelt angelegt.
- **Hochladen** (`files.upload`): Datei aus dem Browser in den geöffneten Ordner eines Ortes **auf dem Orchestrator-Rechner**; Orte auf Hosts nehmen keinen Upload an.
- **Löschen:** Die Vorschau zeigt die gewählten Dateien und für jede, warum sie gesperrt ist oder wovor gewarnt wird. **„Zugehörige Dateien mitnehmen“** nimmt die Familie
  (weitere Representations, Untertitel, Review-Proxys) dazu; der Master wird nie stillschweigend mitgelöscht. Danach liegen die Dateien im **Papierkorb** desselben Ortes
  (gleiche Platte, kein Kopieren) und lassen sich wiederherstellen.
  - **Absolut gesperrt** (nicht umgehbar): die Datei läuft gerade auf Sendung, wird aufgenommen, geprüft (QC) oder von einem ffmpeg-Job gelesen/geschrieben, oder der Ort ist schreibgeschützt.
  - **Gesperrt** (nur mit **Erzwingen**, Recht `files.force`, Begründung mindestens 5 Zeichen, wird protokolliert und löst einen Alarm aus): die Datei liegt im **Sperrfenster** um eine Sendung
    (Beginn minus „vorher“ bis Ende plus „nachher“) oder ist noch **verplant**.
  - **Hinweis** (Bestätigung genügt): Teil einer veröffentlichten Version, Asset freigegeben/veröffentlicht oder im Eingang in Bearbeitung.
- **Kopieren und Verschieben** (Recht `files.transfer`; Verschieben braucht zusätzlich `files.delete`): Dateien und **ganze Ordner** lassen sich zwischen **Orten, Ordnern und Hosts** übertragen. Dateien ankreuzen und **Kopieren nach …** bzw. **Verschieben nach …** wählen, oder die Auswahl per **Ziehen und Ablegen** auf einen Ort (links) oder einen Ordner der Liste ziehen (mit gedrückter Umschalttaste wird verschoben, sonst kopiert). Der Dialog zeigt vorab, was geschieht: Zahl und Größe der Dateien, freier Platz am Ziel, **Konflikte** und Sperren.
  - **Konflikte** (gleicher Name am Ziel): *neben der vorhandenen ablegen* („name (2)“), *überspringen* oder *überschreiben* (die alte Fassung kommt in den Papierkorb des Ziels).
  - **Verschieben innerhalb eines Ortes** ist ein Umbenennen (sofort). **Zwischen Orten** wird kopiert, geprüft und die Quelle danach in den **Papierkorb** gelegt (wiederherstellbar). Gehört die Datei zu einem **Asset**, ist Verschieben gesperrt (der Verweis des Assets würde brechen) — kopieren geht. Dieselben Sperren wie beim Löschen gelten für das Verschieben (läuft auf Sendung, wird aufgenommen/geprüft, Sperrfenster mit *Erzwingen*); beim Kopieren sperren nur Dateien, die gerade noch geschrieben werden.
  - **Sicherheit der Daten:** Jeder Block wird mit einer SHA-256-Prüfsumme gegengelesen; die Zieldatei entsteht unter dem Namen `…​.omp-part` und erhält ihren endgültigen Namen erst nach Größenprüfung und `fsync` (ein Hotfolder sieht nie eine halbe Datei). Wird die Quelle während der Übertragung verändert, bricht die Übertragung ab.
  - **Reiter Übertragungen:** Fortschritt in Prozent, Geschwindigkeit, Restzeit, aktuelle Datei, Ergebnis je Datei; **Abbrechen** entfernt halbe Dateien am Ziel. Es laufen höchstens zwei Übertragungen zugleich; nach einem Neustart des Orchestrators gelten laufende als *unterbrochen*.
  - **Wege:** Alle Hosts bewegen die Daten in Blöcken (384 KiB) über die vorhandene Host-Verbindung, gesteuert vom Orchestrator — die Hosts müssen einander nicht erreichen. Das ist für Dutzende MB/s ausgelegt, nicht für Leitungsgeschwindigkeit; sehr große Bestände gehören auf gemeinsamen Speicher. **Host-Agenten müssen auf die neue Version aktualisiert sein** (sie brauchen die Blockoperationen); ein älterer Agent meldet „unbekannte Operation“.

- **Nach Asset:** die Assets mit dem Dateizustand und Filter (alle vorhanden, Datei fehlt, teilweise fehlend, nicht erreichbar, nie geprüft, ohne Datei). Ein Klick zeigt je Representation Zustand, Größe
  und Prüfzeit sowie zugehörige Untertitel und Proxys; **„Jetzt prüfen“** prüft sofort. Derselbe Filter steht in der Asset-Liste (Reiter *Assets*, Auswahlfeld „Dateien“, ⚠ an Assets mit fehlender Datei,
  Spalte „Datei“ in der Representation-Tabelle).
- **Papierkorb:** je Ort die gelöschten Dateien mit Restzeit; **Wiederherstellen** (überschreibt nie eine vorhandene Datei), **Endgültig löschen** und **Papierkorb leeren** (Recht `files.admin`).
- **Einstellungen** (`files.admin`) liegen in der **Administration → Plattform → Betrieb → Dateien**: Aufbewahrung im Papierkorb (Tage, 0 = sofort endgültig), **Notfallgrenze** (freier Platz in GB oder Prozent),
  Schutzfrist für frisch Gelöschtes, **Sperrfenster** vor und nach der Sendung, „solange verplant, bleibt gesperrt“ sowie die Prüf- und Pflegeintervalle; je Ort lassen sich Papierkorb-Tage, Sperrfenster und
  Notfallgrenze überschreiben, dazu Rolle und Schreibschutz. **Ort hinzufügen:** Name, Host (leer = Orchestrator-Rechner), absoluter Pfad, Rolle. Ein Host-Agent bedient nur Verzeichnisse, die an ihm freigegeben sind:
  `OMP_FILE_ROOTS` (Doppelpunkt-getrennt, absolute Pfade), ersatzweise `OMP_MEDIA_MOUNTS`. Ist beides nicht gesetzt oder liegt ein Ort außerhalb, meldet er „nicht erreichbar … nicht freigegeben“.
  Verzeichnisse mit der Zustandsdatei oder dem Katalog des Agents sind immer gesperrt.
- **Gemeinsamer Speicher (z. B. Isilon):** Beim Anlegen „Gemeinsamer Speicher“ ankreuzen und die Hosts wählen, die ihn unter **demselben Pfad** eingehängt haben (der Orchestrator-Rechner zählt als Host). Die
  Reihenfolge der Häkchen ist die Vorzugsreihenfolge: der erste wird zuerst befragt, fällt er aus oder hängt sein Mount, übernimmt der nächste (der zuletzt erfolgreiche bleibt vorn). Der Ort erscheint **einmal**
  im Explorer, mit dem gerade bedienenden Host. „Hosts …“ ändert die Liste später. Upload geht nur, wenn der Orchestrator-Rechner einer der Hosts ist.

**Hängende Mounts blockieren nichts:** Jede Dateioperation hat eine Frist (lesend 3,5 s, ändernd 25 s) und läuft in einem eigenen Strang; ein NFS-/SMB-Mount, der nicht antwortet, bringt die Oberfläche, den
Orchestrator, den Host-Agent und andere Orte nie zum Stehen. Der Ort meldet dann sofort „Mount hängt“ (rote Zeile an der Karte, Marke in der Administration); weitere Operationen darauf werden ohne Wartezeit abgewiesen,
höchstens ein hängender Strang je Ort bleibt zurück und erledigt sich, sobald der Mount wieder antwortet. Ein Takt-Test (alle 30 s) prüft jeden Ort auch ohne Bedienung. **Zwei Fehlschläge in Folge** lösen den Alarm aus:
`file-mount-hung` (kritisch: Mount hängt), `file-root-unreachable` (Warnung: Host offline, Pfad fehlt, nicht freigegeben) und bei Erholung `file-mount-recovered`; dazu Audit und Ereignis (`omp.files.mount-hung` …).
Dateizustände auf einem solchen Ort werden „nicht erreichbar“, nie „fehlt“.

**Dateizustand („Datei fehlt“):** Je Representation merkt sich der Orchestrator, ob die Datei da ist (*vorhanden*, *fehlt*, *nicht erreichbar*, *nicht prüfbar*). Geprüft wird im Hintergrund (Standard alle 6 Stunden, in Stapeln),
beim Öffnen/„Jetzt prüfen“ sofort und nach Löschen/Wiederherstellen. **„Fehlt“ gilt erst nach der zweiten Prüfung hintereinander** (ein kurz getrennter Netzmount löst keinen Alarm aus); ein nicht erreichbarer Host
ist **nie** „fehlt“. Bei bestätigtem „fehlt“ gehen ein Alarm (Webhook, E-Mail — Art `file-missing`), das Domänen-Audit und ein Ereignis (`omp.files.missing`) hinaus; ist die Datei im Sperrfenster oder verplant, ist der
Alarm **kritisch**, sonst eine Warnung. Kommt die Datei zurück, meldet `file-recovered` das. Dateien ohne Ort (kein Speicherort für den Pfad angelegt) werden auf dem Orchestrator-Rechner gesucht.

**Speicher knapp:** Unterschreitet der freie Platz eines Ortes die Notfallgrenze, leert die Pflege den Papierkorb **früher** — älteste Einträge zuerst, nur bis die Grenze wieder erreicht ist, nie Frischgelöschtes innerhalb der
Schutzfrist und nie Dateien außerhalb des Papierkorbs; der Alarm `file-trash-emergency` nennt, was entfernt wurde (oder dass der Papierkorb nichts Löschbares enthält).

## 6. Alarme

Der Reiter **Alarme** sammelt an einer Stelle, was operative
Aufmerksamkeit braucht: abgestürzte oder instabile (flappende)
Instanzen, überlastete Hosts und fehlgeschlagene Workflow-Starts. Im
Normalbetrieb bleibt er leer:

![Alarme (keine aktiven)](screenshots/alarme.png)

### Administration → Einstellungen: Reiter und Suche

Die Einstellungen sind in drei Reiter gegliedert: **Node-Optionen** (je Node-Typ und Instanz), **Betriebswerte** (Aufbewahrung, Backups, Platzierungs-Schwellen des Orchestrators) und **E-Mail-Alarmierung**. Das **Suchfeld** darüber durchsucht alle drei Reiter zugleich — Bezeichnung, Name der Umgebungsvariable, Beschreibung und Gruppe; mehrere Wörter müssen alle vorkommen („audit tage“). Die Reiter zeigen die Trefferzahl; ein Reiter ohne Treffer ist abgeblendet, und die Ansicht springt von allein zum ersten Reiter mit Treffern (bei Node-Optionen zum ersten Node-Typ mit Treffern, die Typ-Auswahl nennt die Zahl je Typ). Leeres Suchfeld zeigt wieder alles. Nicht gespeicherte Eingaben bleiben beim Suchen und Wechseln der Reiter erhalten.

**Arbeitsspeicher der MXL-Flüsse.** Unter *Betriebswerte → MXL (Arbeitsspeicher)* legt **Puffer je MXL-Fluss** fest,
wie lange jeder MXL-Fluss rückwirkend vorhält (MXL-Domänenoption `history_duration`, Standard 200 ms, erlaubt
100–2000 ms). Davon hängt der Speicher ab: ein 1080p-Bildfluss mit 50 Bildern/s hält bei 200 ms zehn Bilder à etwa
5,5 MB (rund 55 MB), bei 100 ms die Hälfte; Tonflüsse halten das Doppelte der Zeit, sind aber klein. Weniger spart
Speicher, doch ein Leser, der weiter zurückliegt als der Puffer, verliert Bilder — nur schrittweise verkleinern und den
Betrieb beobachten. Der Wert gilt sofort für alle Flüsse, die danach angelegt werden: Workflows neu starten, ein
Neustart des Orchestrators ist nicht nötig. Die Plattform schreibt ihn beim Start jeder Instanz als `options.json` in
das Domänenverzeichnis des jeweiligen Rechners (auch auf Host-Agents).

### Alarme per E-Mail und Webhook

Wer nicht auf die Oberfläche schaut, erfährt von einem ausgefallenen Host oder einer gerissenen Pipeline sonst nichts. Der Orchestrator kann Alarme deshalb nach außen schicken: Node-Alarme, Host online/offline, Medien-Gesundheit (Sendeweg liefert keine Medien mehr) und hohe Last. Gleiche Meldungen werden eine Minute lang zusammengefasst; ein nicht erreichbares Ziel bremst nichts (3 Wiederholungen nach 2/10/30 s, danach Warnung im Log). Gesendet wird nur vom führenden Orchestrator im Cluster.

**E-Mail einrichten:** *Administration → Einstellungen*, Abschnitt **E-Mail-Alarmierung**. Eintragen: SMTP-Server, Port (leer = 587 bei STARTTLS, 465 bei TLS), Verschlüsselung (*STARTTLS* empfohlen, *TLS* oder nur im vertrauenswürdigen LAN *keine*), optional Benutzer und Kennwort, Absender und Empfänger (mehrere mit Komma). **Testmail senden** prüft die eingegebenen Werte sofort, noch ohne zu speichern; ein Fehler (Server nicht erreichbar, Anmeldung abgelehnt, kein STARTTLS) steht direkt darunter. **Speichern** wirkt nach wenigen Sekunden, ohne Neustart. Bei *STARTTLS* sendet die Plattform nie im Klartext weiter, wenn der Server keine Verschlüsselung anbietet. Das Kennwort wird verschlüsselt in der Datenbank abgelegt (AES-256-GCM, Schlüssel `OMP_STORAGE_SECRET_KEY`) und nie wieder angezeigt; ist der Schlüssel nicht gesetzt, lässt sich kein Kennwort speichern (Zugang ohne Anmeldung geht trotzdem). *Einstellung entfernen* geht zurück auf die Umgebungsvariablen.

**Empfänger nach Alarmart und Schweregrad.** Jeder Alarm hat eine **Art** und einen **Schweregrad**: *kritisch* (Node-Alarm, Host offline, Sendeweg liefert keine Medien, Node ohne Lebenszeichen), *Warnung* (Last zu hoch) und *Info* (Entwarnungen: Host wieder online, Node meldet sich wieder, Medien wieder da, Last wieder normal). Ein Node kann seinem Alarm einen eigenen Schweregrad mitgeben (Feld `severity` im Alarm); sonst gilt der Standard der Art. Im Panel legen Sie unter **Empfängerregeln** beliebig viele Regeln an: je Regel Schweregrade (Haken), Alarmarten (Haken; nichts angehakt = alle) und Empfänger. Ein Alarm geht an die **Vereinigung der Empfänger aller passenden Regeln** (Art *und* Schweregrad müssen passen, Doppelte entfallen). Passt **keine** Regel, erhalten ihn die **Standard-Empfänger**. Eine passende Regel **ohne Empfänger unterdrückt** die Mail — so lassen sich z. B. alle Entwarnungen stummschalten. Beispiel: *Regel „Technik“*: Art „Sendeweg liefert keine Medien“ → technik@…; *Regel „Leitung“*: Schweregrad kritisch → leitung@…; *Regel „Ruhe“*: Schweregrad Info, ohne Empfänger. **Regeln je Workflow.** Jede Regel kann zusätzlich auf einzelne **Workflows** begrenzt werden (Haken; nichts angehakt = alle, auch Alarme ohne Workflow). Ein Node-Alarm (Node-Alarm, Medien weg, Node still, Entwarnung) gehört zu dem Workflow, dessen Rolle der Node erfüllt. Ein **Host-Alarm** (Host offline/online, Last) gehört zu **allen laufenden Workflows, die eine Rolle auf diesem Host haben** — fällt ein Host aus, auf dem Studio A und Studio B laufen, greifen also die Regeln beider. Alarme ohne Workflow (manuell gestartete Instanz, Host ohne Rolle) treffen keine auf Workflows begrenzte Regel und gehen an die übrigen passenden Regeln bzw. die Standard-Empfänger. Art, Schweregrad und Workflow müssen **alle** passen. Beispiel: Regel „Studio A“ = Workflow *Studio A*, kritisch → regie-a@…; Regel „Studio B“ = Workflow *Studio B*, alle Schweregrade → regie-b@…. Die Mail nennt den Workflow (`Workflow: Studio A`). Wird ein Workflow gelöscht, bleibt die Regel stehen und zeigt ihn als „nicht mehr vorhanden“ — sie trifft dann nichts mehr, bis Sie sie anpassen. **Statusbeilage.** Jede Regel hat ein Feld *Statusbeilage*: *keine*, *Status als Text* oder *Status als Text + Node-Grafik* (als PNG direkt im Mailtext oder als SVG-Anhang — entweder oder; Mailprogramme zeigen SVG meist nicht inline, dafür ist es scharf und zoombar). Der Status wird erst beim Versand zusammengestellt und nennt: Orchestrator (Name, Version, Leader/Folger, weitere Cluster-Mitglieder), alle Hosts (Medienserver) mit Online-Zustand und Last — betroffene Hosts sind markiert —, die beteiligten Workflows (Zustand, Nodes, davon nicht erreichbar) und den **Signalweg vom Alarm-Node aufwärts bis zur Wurzel** (Quelle ohne Eingang) mit Ausfällen rot. Passen mehrere Regeln, gilt für die ganze Mail der größte Wunsch; bei mehreren Grafik-Wünschen bestimmt die erste Regel das Format. Der Webhook bekommt die Beilage nicht. Bei Host-Alarmen gibt es keinen einzelnen Alarm-Node, daher keine Grafik, nur den Textblock. **Marker und Freeze:** Die Alarmarten *Marker „Problem jetzt“ gesetzt* und *Momentaufnahme (Freeze) erstellt* sind Opt-in (nur Regeln, die sie ausdrücklich nennen); ihr Status listet alle laufenden Workflows, ohne Grafik. Der Aufwand ist gering: Zeichnen nur beim Versand einer passenden Mail, wenige Millisekunden, kein Dauerbetrieb. **Ansehen ohne Mailserver:** Der Knopf *Statusvorschau* zeigt die Beilage mit dem aktuellen Zustand (Text und Grafik des Nodes mit dem längsten Signalweg) direkt im Panel — es wird nichts gesendet. Die Testmail trägt die Beilage ebenfalls: Feld daneben wählt das Format (*Wie die Regeln* bei einer Testmail mit Alarmart, sonst ausdrücklich).

![Signalweg bis zur Wurzel in der Alarm-Mail (Beispiel: Encoder fällt aus, Kamera und Monitor speisen den Mischer)](screenshots/alarm-mail-signalweg.png)


**Alarme der Prozesse.** Schlägt eine Ausführung der Prozess-Engine endgültig fehl (auch nach einer Kompensation), entsteht der Alarm **„Prozess fehlgeschlagen“** (`process-failed`, kritisch): Betreff und Text nennen Prozess und Fehlermeldung. Regeln lassen sich zusätzlich auf einzelne **Prozesse** begrenzen (Haken, wie bei den Workflows). Sind bei einer Regel Workflows **und** Prozesse angehakt, genügt ein Treffer in einer der beiden Listen (*Studio A oder Prozess Nachtkopie*); Art und Schweregrad müssen weiterhin passen.

**Eingang (Dateien).** Drei Alarmarten kommen aus dem Eingang: **„Datei hat die QC nicht bestanden“** (`qc-failed`, Warnung; mit Zahl der Fehler/Warnungen), **„QC konnte nicht ausgeführt werden“** (`qc-error`, Warnung; z. B. Datei unlesbar) und **„Datei im Eingang abgelehnt“** (`file-rejected`, Warnung; nennt, wer abgelehnt hat, und die Begründung). Name der Mail ist der Titel der Datei.

**Manuelle Benutzeraktionen.** Jede Bedienung eines Nutzers, die im Domänen-Audit steht (Datei freigeben/ablehnen, Workflow löschen, Einstellung ändern …), kann einen Alarm der Art **„Manuelle Benutzeraktion“** (`user-action`) auslösen. Weil das sonst bei jeder Bedienung eine Mail wäre, ist diese Art **Opt-in**: Sie kommt **nur**, wenn eine Regel sie **ausdrücklich** anhakt — „alle Arten“ schließt sie nicht ein, die Standard-Empfänger bekommen sie nie, und der Webhook erhält sie nicht. In der Regel schränkt das Feld **Benutzeraktionen** auf bestimmte Aktionen ein (`objektart.aktion`, z. B. `review.rejected`; `workflow.*` = alle Aktionen der Objektart; leer = alle). Das Eingabefeld schlägt die Aktionen vor, die bisher im Audit vorkamen — die Liste ist also immer aktuell. Aktionen des Systems selbst (Akteur „system“) zählen nicht. Die Mail nennt Nutzer, Aktion und Objekt (und den Hinweistext, falls die Aktion einen trägt).

**Alles dynamisch.** Die Liste der Alarmarten ist nicht fest: Jede Quelle (Kern, Module) meldet ihre Arten an, die Oberfläche liest sie bei jedem Öffnen vom Server und gruppiert sie (Nodes, Hosts, Prozesse, Eingang, Benutzeraktionen). Eine neue Art erscheint ohne Neustart der Oberfläche in den Regeln; eine Regel, die eine gerade nicht angemeldete Art nennt (Modul aus), bleibt erhalten. Workflows, Prozesse und Benutzeraktionen in den Regeln werden ebenfalls live gelesen, und gespeicherte Änderungen wirken nach wenigen Sekunden.

**Aufräumen und Mitnehmen.** Wird ein **Workflow** gelöscht, verschwindet er aus allen Regeln; eine Regel, die nur für ihn (und keinen anderen Workflow oder Prozess) galt, wird mit entfernt — sie würde sonst plötzlich für alle Alarme gelten. Dasselbe passiert beim Löschen eines **Prozesses**. Beim **Export** eines Workflows (Haken *Rollenbindungen und Alarmregeln mit exportieren*) gehen seine Alarmregeln mit in die Datei, der **Import** legt sie für den neuen Workflow wieder an; ohne den Haken (und beim Duplizieren) bleiben Rechte und Alarmregeln zu Hause, weil sie Nutzerkonten und Empfängeradressen des Systems enthalten. Ist auf dem Zielsystem keine E-Mail-Alarmierung eingerichtet, wird der Workflow trotzdem importiert und ein Hinweis nennt die nicht übernommenen Regeln. Prozesse haben keinen Export; ihre Regeln werden nur beim Löschen aufgeräumt.

Mit **Testmail wie Alarm** prüfen Sie die Regeln, ohne einen echten Alarm auszulösen: Sie wählen Art, Schweregrad und (optional) Workflow oder Prozess, die Testmail geht genau an die Empfänger, die ein echter Alarm bekäme, und das Panel nennt sie (oder sagt, dass die Mail unterdrückt würde). Ohne Auswahl geht die Testmail direkt an alle Empfänger. Der Betreff trägt den Schweregrad (`[OpenMediaPlatform] CRITICAL media-lost: …`), damit sich Mails im Postfach filtern lassen; die Umgebungsvariablen kennen nur Standard-Empfänger, Regeln gibt es nur in der Oberfläche.

**Alternativ per Umgebung** (Orchestrator-Start, gilt, solange in der Oberfläche nichts gespeichert ist): `OMP_ALERT_SMTP_HOST`, `OMP_ALERT_SMTP_TO` (Pflicht), `OMP_ALERT_SMTP_PORT`, `OMP_ALERT_SMTP_SECURITY` (`starttls`|`tls`|`none`), `OMP_ALERT_SMTP_USER`, `OMP_ALERT_SMTP_PASSWORD`, `OMP_ALERT_SMTP_FROM`.

**Webhook:** `OMP_ALERT_WEBHOOK_URL` (optional `OMP_ALERT_WEBHOOK_TOKEN` als Bearer). Jeder Alarm geht als JSON hinaus (`kind`, `subject`, `name`, `message`, `time`) mit einem Kurztext `text`, den Slack-, Teams- und Mattermost-kompatible Eingänge unmittelbar anzeigen. Webhook und E-Mail laufen unabhängig voneinander. Schwellen der Lastalarme: `OMP_ALERT_CPU_PERCENT`, `OMP_ALERT_MEM_PERCENT` (je 95), `OMP_ALERT_TEMP_C` (85), `OMP_ALERT_LOAD_SECONDS` (120).

**Zustellung und Lebensmeldung.** Jeder Alarm liegt in der Datenbank, bis Webhook und E-Mail ihn angenommen haben. Ist ein Ziel nicht erreichbar, versucht es der Orchestrator weiter (nach wenigen Sekunden, dann jede Minute, höchstens 24 Stunden), auch nach einem Neustart oder Leaderwechsel; dringende Alarme gehen zuerst. Fällt ein Host zusammen mit dem Leader aus, meldet ihn der neue Leader nach etwa 20 Sekunden. Gingen bei Überlast Node-Alarme verloren, kommt der Alarm „Alarme verloren“. Den Ausfall des Orchestrators selbst kann er nicht melden: Dafür lässt sich mit `OMP_ALERT_HEARTBEAT_URL` eine Lebensmeldung an ein System außerhalb der Anlage einschalten (Abstand `OMP_ALERT_HEARTBEAT_SECONDS`, Standard 60); bleibt sie dort aus, schlägt dieses System Alarm.

## 7. Administration

Der Reiter **Administration** (nur sichtbar für Nutzer mit
Administrationsrecht) verwaltet Nutzerkonten, Organisationen, Gruppen,
Rechte, den Node-Katalog-Import/Export, Storage-Backends, zeigt
ein Audit-Log aller schreibenden API-Zugriffe und Diagnose-Angaben,
erstellt/restauriert Datenbank-Sicherungen, spielt **System-Updates** ein
und verwaltet den Orchestrator-Cluster selbst. Die Bereiche liegen als
eigene Unter-Reiter nebeneinander (Nutzer, Verbundene Clients, Organisationen, Gruppen,
Rechte, Node-Katalog, Storage, Audit-Log, Diagnose,
Backup/Restore, System-Update, Cluster, ffmpeg-Jobs) statt untereinander.
Innerhalb von **Plattform** sind die Unter-Reiter in **umrahmten Gruppen mit
Überschrift** zusammengefasst („Zugang & Rechte“, „Betrieb“, „Wartung“); die
Überschrift ist kein Knopf, die Reiter darin sind es. (Der
Screenshot unten zeigt noch den älteren Stand, die ersten vier Abschnitte
untereinander):

![Administration: Nutzer, Rollenbindungen, Node-Katalog, Audit-Log](screenshots/administration.png)

- **Nutzer** — anlegen, Passwort zurücksetzen, löschen.
- **MXL-Flows** (in „Wartung“) — zeigt die Flows der MXL-Domain des Rechners, auf
  dem der Orchestrator läuft (`OMP_MXL_DOMAIN`, Standard `/dev/shm/omp-mxl`):
  Name, Format, Zustand, **Schreiber** und belegten Speicher. Der Schreiber ist der
  Prozess, der den Flow beschreibt (Programmname, PID, bei Containern die
  Container-Kennung); stammt er von einer Instanz, die der Orchestrator gestartet
  hat, steht deren Name davor. Ein Flow ohne Schreiber ist ein **Rest** (orange):
  Das Verzeichnis liegt noch im Arbeitsspeicher, obwohl der Node beendet wurde oder
  abgestürzt ist. Die Ansicht hilft bei „Bild bleibt stehen“, bei vollem
  `/dev/shm` und bei Flows, die kein Node der Plattform beschreibt. Sie liest nur;
  entfernt wird nichts. Das Suchfeld filtert nach Name, Flow-ID, Node, Programm,
  PID und Container. Entfernte Hosts haben eine eigene Domain und erscheinen hier
  nicht.
  **Getrennte MXL-Domains (Option):** Über der Tabelle wählen Sie die Domain. „Neue
  Domain“ legt eine zusätzliche an (Name: Kleinbuchstaben, Ziffern, Bindestrich;
  Verzeichnis `/dev/shm/omp-mxl-<Name>`), „Domain löschen“ entfernt sie — nur, wenn
  keine Instanz sie nutzt und kein Schreiber aktiv ist; Reste werden mitentfernt.
  Beim Starten einer Instanz (Flow Editor → Start …) wählen Sie die **MXL-Domain**;
  ohne Auswahl bleibt alles in der Standarddomain. Flows sind nur innerhalb einer
  Domain sichtbar: verbinden Sie im Flow Editor über eine Domain-Grenze, bietet er eine
  Domain-Brücke an (s. u.); andere Wege lehnen die Verbindung mit einer Meldung ab. Gilt nur
  für Instanzen auf dem Orchestrator-Rechner und nicht für Container-Nodes; die
  Trennung erfolgt nach Pfad, nicht als Sicherheitsgrenze.
  Die Spalte **Zeit** zeigt, woher die Zeitstempel eines Flows stammen: *übernommen* (vom Eingang durchgereicht), *eigener Takt* (neu aus dem Bild- bzw. Sampletakt des Nodes) oder *Uhr* (Zeitpunkt des Schreibens). „–“ heißt unbekannt; nicht jeder Schreibweg hält die Angabe fest.
  Die Spalte **Leser-Reserve** zeigt, wie viel Zeit den Lesern eines Flows bleibt, bis sie ein Bild oder einen Tonblock ausgeben müssen (kleinster Wert der letzten Sekunden). Negativ (gelb) heißt zu spät; „verpasst“ zählt Inhalte, die nicht mehr lesbar waren. Es melden die Leser der Medienbibliothek mit eigener Zeitbasis; direkte Kopierer (z. B. A/V-Delay, Audio-Matrix) melden nicht. Bleibt ein Leser etwa 30 Sekunden lang zu spät, geht eine Warnung „MXL-Leser anhaltend zu spät“ an die eingerichteten Alarmempfänger (nur Leser auf dem Orchestrator-Rechner).

  **Rechner und Hosts:** Gibt es Host-Agents, erscheint über der Tabelle eine Auswahl „Rechner“:
  jeder Host hat seine eigenen Domains in seinem Arbeitsspeicher; die Tabelle zeigt dann
  die Flows dieses Hosts (der Agent liest sie selbst).

  **Empfehlung (Best Practice):** Eine Domain genügt, bis es einen Grund gibt (Test neben Live, Mandanten, Fremd-Nodes); Zuordnung je Workflow, Brücken nur zwischen gleichen Formaten, Abschotten nur mit Grund. Einzelheiten im Betriebshandbuch (`HANDBUCH.md` §9.3a).

  **Domain abschotten:** Beim Anlegen („Neue Domain“) fragt die Plattform, ob die Domain
  abgeschottet werden soll (nachträglich nicht änderbar). Nodes einer abgeschotteten Domain
  laufen in einer Sandbox und sehen von allen MXL-Domains nur ihre eigene (bei einer Brücke
  zusätzlich die Zieldomain) — die Flows anderer Domains sind für sie weder sichtbar noch
  lesbar; das erzwingt der Betriebssystem-Kern, nicht ein Dateirecht. Kein Root nötig. Ein
  🔒 kennzeichnet solche Domains in der Auswahl, im Zonenkopf und am Domain-Reiter der Kachel.
  Ist die Sandbox auf dem Rechner nicht möglich (`unshare` fehlt oder User-Namespaces sind
  gesperrt), startet der Node nicht, statt ohne Abschottung zu laufen. Gilt für Prozess-Nodes
  (Container-Nodes sehen ohnehin nur ihre eigene Domain). Im Namespace erscheint der Node als
  Benutzer 0 (ohne echte Rechte).

  ![Administration → MXL-Flows mit Domain-Auswahl, „Neue Domain“ und „Domain löschen“; Reste ohne Schreiber orange](screenshots/admin-mxl-domains.png)

  **Domains im Workflow:** In den Workflow-Einstellungen („MXL-Domain“) legen Sie fest,
  in welcher Domain alle Rollen laufen; im Rollen-Designer kann eine einzelne Rolle
  eine andere wählen (Auswahl neben dem Host, „⬡ (Workflow)“ = die des Workflows).
  Die Domain gilt auch auf entfernten Hosts und für Container-Nodes — der Host legt
  das Verzeichnis selbst an. Der Start wird abgelehnt, wenn eine Domain nicht angelegt
  ist oder eine Verbindung des Workflows über eine Domain-Grenze läuft.

  ![Workflow-Formular mit „MXL-Domain“-Auswahl](screenshots/workflow-domain.png)

  **Workflow abschotten (ohne Domains von Hand):** Der Haken **„abgeschottet“** im Workflow-Formular
  (standardmäßig aus) gibt dem Workflow eine eigene, abgeschottete Domain. Sie wird beim Start angelegt,
  beim Stoppen werden ihre Flow-Reste entfernt, beim Löschen des Workflows verschwindet sie.
  Einstellungen und Verbindungen bleiben beim Stoppen erhalten. Rollen mit ausdrücklich gesetzter Domain
  behalten diese. Signale von oder nach außen laufen nur über eine Rolle **Domain-Brücke**: für „herein“
  Eingang `default`, Ziel `workflow`; für „hinaus“ Eingang leer, Ziel `default`. Der Schalter lässt sich
  nur am gestoppten Workflow ändern.
  Optional: **Grenze MB**. Das ist eine weiche Grenze: Wird sie überschritten, kommt ein Alarm; blockiert
  wird nichts. Gemessen wird nur auf dem Orchestrator-Rechner. Eine harte Grenze bräuchte je Domain einen
  eigenen tmpfs-Mount mit Root-Rechten. Die Sandbox verbirgt nur die Flows anderer Domains;
  Benutzerkennung und übriges Dateisystem bleiben gemeinsam. Die Domain-Ansicht des Flow Editors
  ordnet einen solchen Workflow noch nicht seiner eigenen Zone zu.

  **Energie je Workflow (Schätzung):** Laufende Workflows zeigen in der Workflow-Ansicht „⚡ ≈ … W“, wenn
  ihr Rechner eine Leistung meldet (RAPL = nur CPU-Paket; Batterie = ganzes Gerät). Die gemessene
  Rechnerleistung wird nach dem Anteil an der belegten CPU-Zeit verteilt, samt Leerlaufanteil; GPU, Netz und
  Speicher zählen nicht gesondert. „(2/3)“ heißt: nur zwei von drei Instanzen waren messbar. Ohne
  Messwert (viele virtuelle Maschinen) erscheint nichts.

  **Im Flow Editor:** Sobald es benannte Domains gibt, erscheint neben „Host-Ansicht“
  der Umschalter **„Domain-Ansicht“**: der Editor gruppiert die Kacheln dann in
  Zonen je Domain (Standarddomain zuerst, farbiger Streifen und Name in der Domain-Farbe,
  Kachelzahl im Kopf); „Optimal anordnen“ und „Alle einpassen“ wirken wie in der
  Host-Ansicht. Ein Klick auf die aktive Ansicht schaltet die Zonen aus, ein Klick auf
  die andere wechselt direkt. Unabhängig von der Ansicht trägt jede Kachel in einer
  benannten Domain einen farbigen **Domain-Reiter** über dem Kopf. In der Domain-Ansicht
  verschiebt der Knopf **⇄** an der Kachel die Instanz in eine andere Domain (Neustart,
  neue Instanz-ID); das geht nur für freistehende Instanzen ohne Verbindungen — Workflow-Rollen
  ändern ihre Domain im Workflow. In der Domain-Ansicht
  zeigt zusätzlich ein **Host-Reiter** („@ Regie-Host-A“, „@ Orchestrator“), auf welchem
  Rechner der Node läuft; im Zonenkopf steht, auf wie vielen Hosts die Domain-Kacheln
  laufen (Tooltip: welche). Die Zonen sind in der Farbe der Domain getönt, die Kacheln
  stehen in der Lane zentriert („Optimal anordnen“, s. 2.3). Eine Kante über die Zonengrenze ist nur
  über eine Domain-Brücke möglich und wird lila dargestellt.

  ![Flow Editor, Domain-Ansicht: Zonen je Domain, Domain- und Host-Reiter, Brücke „studio → test“](screenshots/domain-ansicht.png)

  **Demo „Zone Separation Demo“:** Die mitgelieferte Vorlage (Workflows → **Vorlagen…** → „Zonentrennung“) zeigt die Zonentrennung. Er braucht die Domains
  `demo-studio` (Studio-Zone) und `demo-external` (**abgeschottet**, 🔒) — beide vorher anlegen (Administration → MXL-Domains).
  In `demo-studio` laufen *Studio Source* und *Studio Monitor*, in `demo-external` der *External Monitor*; die *Zone Bridge*
  ist der einzige Weg dazwischen und kopiert Bild und Ton bitgleich. Zum Vorführen: Workflow starten, im Flow Editor die
  **Domain-Ansicht** einschalten (ein laufender Workflow, dessen Nodes in verschiedenen Domains laufen, wird in dieser Ansicht automatisch aufgeklappt:
  seine Nodes stehen einzeln in den Zonen ihrer Domain, mit Domain-Reitern; in der Host-Ansicht bleibt er eine Sammelkachel). Drei Dinge lassen sich zeigen: (1) Eine **direkte Verbindung** von der Studio Source
  zum External Monitor wird abgelehnt („sender and receiver are in different MXL domains … a bridge between the domains is
  needed“). (2) Der *External Monitor* sieht in seinem Dateisystem (`/proc/<pid>/root/dev/shm`) **nur** `omp-mxl-demo-external`,
  die Brücke sieht beide Zonen, Nodes ohne Abschottung sehen alle Domains. (3) Die Brücke zeigt „direkt kopiert“ für Bild und
  Ton. Die Demo startet mit „Start“ im Workflow-Kachel-Menü und lässt sich jederzeit stoppen; sie hängt nicht an Hardware.

  **Domain-Brücke:** Der Node **„MXL Domain Bridge“** verbindet zwei Domains auf dem
  Orchestrator-Rechner. Er läuft in der Domain seiner Eingänge, die **Zieldomain** wählen
  Sie beim Start (Start-Dialog bzw. in der Workflow-Rolle neben der Domain: „→ Ziel“).
  Die Brücke läuft auch auf einem Host-Agent, dann aber zusammen mit ihrer Quelle auf
  demselben Rechner. Verbinden Sie im Flow Editor Video und Ton der Quelle mit den Eingängen der Brücke und
  deren Ausgänge mit den Empfängern in der Zieldomain. **Die Brücke wandelt nicht:** sie
  kopiert Bild und Ton unverändert (kaum CPU, Bild/Ton-Bezug bleibt erhalten). Das Format
  der Brücke (Standard 640×480 bei 25 Bildern, 48 kHz, 2 Kanäle; einstellbar wie bei der
  Quelle) muss dem der Quelle entsprechen, sonst lehnt sie die Verbindung mit einer
  Meldung ab — dann einen Scaler vor die Brücke schalten. Der Parameter `videoMode` /
  `audioMode` zeigt „direkt kopiert“ oder den Ablehnungsgrund. Nur optional
  (`OMP_BRIDGE_CONVERT=1`) wandelt die Brücke selbst, was viel CPU kostet.

  ![Start-Dialog der Domain-Brücke: Domain des Eingangs und Zieldomain](screenshots/start-dialog-bruecke.png)

  **Brücke automatisch:** Ziehen Sie im Flow Editor eine Verbindung von einem Sender zu einem
  Empfänger in einer anderen Domain, fragt der Editor nach. Nach **„Brücke und verbinden“**
  wird eine passende laufende Brücke genutzt oder eine neue im Format der Quelle gestartet,
  und beide Verbindungen (Quelle → Brücke, Brücke → Empfänger) werden geschaltet. Bild und
  Ton derselben Quelle teilen sich eine Brücke, ebenso mehrere Empfänger in derselben
  Zieldomain. Nötig ist die Administrator-Berechtigung (es wird eine Instanz gestartet);
  Quelle und Empfänger müssen auf demselben Rechner laufen. Die so angelegte Brücke ist eine
  gewöhnliche Instanz und nicht Teil einer Workflow-Definition. Für Verbindungen, die einen Workflow-Neustart überstehen sollen, legen Sie die
  Brücke als Rolle im Workflow an. Eine nicht mehr benötigte Brücke stoppen Sie wie jede Instanz.

  **IS-05:** `mxl_domain_id` ist nach BCP-007-03 eine UUID. Jede Instanz trägt die ID ihrer
  Domain (stabile UUIDv5 aus dem Domainnamen, in der Domain-Liste als `id`), die
  Constraints nennen genau diese; eine fremde Domain-ID wird mit 400 abgelehnt. Eine
  Brücke zeigt an ihren Empfängern die Eingangs-, an ihren Sendern die Ziel-Domain-ID.


- **Verbundene Clients** (in „Zugang & Rechte“) — zeigt, wer gerade mit einem
  Browser an der Oberfläche hängt: je offener Verbindung **Benutzer**,
  **Adresse** (hinter einem Reverse-Proxy auf demselben Rechner die Adresse des
  Aufrufers; Loopback steht als „localhost“), **Verbunden seit** und den
  **Browser** in Kurzform (z. B. „Chrome 150 · ChromeOS“; der volle
  User-Agent steht im Tooltip). Über der Tabelle steht die Zahl der
  Verbindungen und der angemeldeten Benutzer; die Liste aktualisiert sich alle
  5 Sekunden, solange der Reiter offen ist. Ein Benutzer mit mehreren offenen
  Tabs erscheint mehrfach. Reine API-Aufrufe mit Token ohne offenen
  Ereignis-Strom und die internen Abonnenten des Orchestrators (Alarm-Mail,
  Zeitleiste) zählen nicht mit.

  Die Spalte **Geräte** zeigt, welche Bedien-Geräte der Browser gerade nutzt:
  ein **MIDI-Pult** (laufende MIDI-Sitzung, mit dem Namen der Anschlüsse) und/oder
  ein **Stream Deck** (mit Modellname); Bildschirm-Simulatoren sind als
  „simulator“ gekennzeichnet. Der Browser meldet das selbst, sobald sich etwas
  ändert und nach jedem Neuaufbau der Verbindung; ein Browser, der gar nichts
  meldet (ältere Version, API-Skript), zeigt „–“.

  Das **Suchfeld** über der Tabelle filtert, während Sie tippen. Leerzeichen
  trennen Begriffe, alle müssen vorkommen (Groß-/Kleinschreibung egal), gesucht
  wird in Benutzer, Adresse, Browser und Gerätenamen. Die Stichworte `midi`,
  `streamdeck` (auch `stream deck`) und `simulator` finden alle Clients mit so
  einem Gerät — z. B. `anna midi` für Annas Pult-Browser. Die Zusammenfassung
  nennt dann zusätzlich, wie viele Zeilen angezeigt werden.

  ![Verbundene Clients: Benutzer, Adresse, Dauer, Browser, Trennen/Abmelden](screenshots/admin-clients.png)

  Je Zeile gibt es zwei Knöpfe, beide mit Rückfrage:
  - **Disconnect / Trennen** schließt nur diese eine Verbindung. Der Browser
    baut sie nach wenigen Sekunden von selbst wieder auf, solange seine
    Anmeldung gültig ist — gedacht für hängende Verbindungen.
  - **Sign out / Abmelden** beendet **alle** Anmeldungen dieses Benutzers (wie
    „Sitzungen beenden“) und trennt dessen Verbindungen sofort. Danach kommt
    der Browser nicht zurück, bis sich der Benutzer neu anmeldet. Das gilt auch
    für die eigene Zeile: Wer sich selbst abmeldet, muss sich neu anmelden.

  Beide Aktionen stehen im Audit-Log („Client getrennt“, „Sitzungen von … beendet“).
  Für die Überwachung liefert `/metrics` `omp_sse_clients_identified`,
  `omp_sse_clients_by_user{user="…"}`, `omp_sse_clients_with_midi`,
  `omp_sse_clients_with_streamdeck` und `omp_sse_client_kicks_total`
  (HANDBUCH §7).
- **Rechte** (früher „Rollenbindungen") — ein Editor mit Suche, in zwei
  Blickrichtungen:
  - **Wer?** — links Nutzer und Gruppen wählen, rechts steht, worauf sie
    dürfen (nach Art gruppiert), mit den über Gruppen geerbten Rechten.
  - **Worauf?** — links einen Bereich wählen (global, Workflow, einzelne
    Workflow-Rolle, Node, Prozess), rechts steht, wer darauf darf.
  Das Suchfeld oben findet Nutzer, Gruppen, Nodes, Workflows, Rollen und
  Prozesse; ein Nutzer taucht auch dann auf, wenn der Suchbegriff nur in
  einem seiner Bereiche vorkommt. Unten „Recht hinzufügen": Art filtern,
  im Suchfeld wählen, Recht (`Ansehen` < `Bedienen` < `Konfigurieren` <
  `Administrieren`) einstellen, „Hinzufügen". Pro Nutzer/Gruppe und
  Bereich gibt es genau ein Recht; Ändern, Hinzufügen und Entfernen
  wirken sofort. Darunter stehen die **Funktionsrechte**: je Modul einzelne Funktionen
  (z. B. *Zeitpläne anlegen*, *QC durchführen*, *Freigeben und ablehnen*) als Schalter für Nutzer **und** Gruppen; „Alle Rechte des Moduls“ vergibt sie gebündelt,
  über Gruppen geerbte stehen ausgegraut. Wer global *Konfigurieren* hat, darf alle Funktionen ohnehin. Ohne Vergabe darf ein Operator
  weder Aufnahmen anlegen noch Dateien prüfen — auch nicht mit dem Recht *Bedienen*. Ein Prozess-Recht erlaubt Start, Abbruch, Pause und
  Veröffentlichung nur dieses einen Prozesses (bzw. dessen Bearbeiten
  mit `Konfigurieren`), ohne globale Rechte. Die kryptischen
  Nutzernamen in den Service-Token-Bindungen legt der Orchestrator
  automatisch für Control-Plane-Nodes wie `omp-playout-automation` an
  (dessen Instanz-ID als Subject) — keine echten Personenkonten.
- **Herkunft** — jede Karte (hier und links im Flow Editor) zeigt **Nativ** (eigener Node von OpenMediaPlatform) oder
  **Drittanbieter** sowie **Anbieter, Version und Lizenz**. Beim Import sind diese drei Angaben Pflicht; fehlen sie bei einem
  früher importierten Eintrag, steht rot „unbekannt“ (denselben Eintrag mit den Angaben noch einmal importieren: er wird nur ergänzt).
- **Node-Katalog: Import/Export** — jeder eingebaute Node-Typ ist hier
  als Referenz exportierbar; „+ Node/Microservice importieren"
  (Abschnitt „Related project"/`HANDBUCH.md`) nimmt zusätzlich
  containerisierte Drittanbieter-Microservices auf, nach demselben
  Contract-Check wie eingebaute Nodes. Auf der Karte eines importierten Typs
  verteilt **„Auf Hosts verteilen …“** ihn auf Remote-Hosts (signiertes Bundle, jeder
  Host prüft und entscheidet über Erweiterungen selbst); der Block **Hosts** zeigt je Host
  „bereit“, „wird installiert …“, „Host offline – wird nachgezogen“ oder den Fehlertext mit
  „Erneut versuchen“. Starten lässt sich der Typ nur auf Hosts, auf denen er bereit ist;
  „Entfernen“ räumt dort auf (HANDBUCH §9.5).
- **Funktionsverzeichnis** — Medienfunktionen anderer Autoren finden und mit wenigen Klicks importieren. Zuerst eine Quelle einrichten:
  **„Adresse hinzufügen …“** oder **„Datei laden …“**. Danach nach Name, Autor oder Art suchen und **„Importieren …“** wählen. Der Dialog zeigt Autor, Lizenz,
  Version, Bedarf und Ports und vor allem, **welche Rechte Sie gewähren** (▲ = wirkt über den eigenen Container hinaus, z. B. alle Medienflüsse lesen und
  schreiben). Erst Ihr Klick auf „Rechte gewähren und importieren“ startet etwas; der Fortschritt steht über der Liste. Danach liegt die Funktion
  im Node-Katalog. Gibt es eine neue Version, heißt der Knopf **„Aktualisieren …“**; laufende Instanzen behalten die alte bis zu ihrem Neustart.
  **Gelistet heißt nicht geprüft:** importieren Sie nur Funktionen, deren Autor Sie vertrauen (HANDBUCH §9.5).
- **Hosts › Software-Stand der Hosts** — zeigt je Host (auch den Orchestrator-Rechner), mit
  welchem Stand er läuft: Build-Stempel des Orchestrators bzw. Host-Agents (Release, Commit, Bauzeit),
  je Node-Typ Version, Commit, Bauzeit (sonst die Dateizeit, in Grau) und die Zahl laufender Instanzen,
  davon veraltete. **Hosts mit älterem Stand sind orange markiert** (Hinweis über der Liste, Badge „⚠ Host-Agent älter“ /
  „⚠ N Node-Typ(en) älter“ in der Host-Tabelle und im Software-Block, betroffene Zeilen getönt mit „neuer auf <Host>: <Stand>“):
  der Agent ist älter als der Orchestrator, oder ein Node-Typ steht älter als der neueste Stand desselben Typs auf irgendeinem
  Host. Die Reihenfolge ergibt sich aus echten Versionsnummern, sonst aus Commit und Bauzeit (gleicher Commit = gleich),
  bei Dev-Builds ohne Bauzeit aus Dateigröße (gleich) und zuletzt der Dateizeit (Anhaltspunkt, 5 min Toleranz). Lässt sich
  die Reihenfolge nicht bestimmen, bleibt es bei „weicht vom Orchestrator ab“. Container-Typen werden nicht verglichen.
  Ein Hinweis nennt außerdem Node-Typen, die auf verschiedenen Hosts verschieden stehen. Container-Typen
  tragen 🐳 und zeigen die verteilte Version. Die Angaben werden live bei den Host-Agents abgefragt (alle
  8 s zwischengespeichert, „Aktualisieren“ erzwingt neu); ein zu alter Agent meldet das ausdrücklich.
- **Audit-Log** — zeigt in Klartext, wer wann was geändert hat („anna
  Workflow Studio gestartet“, „admin Recht vergeben“), nach Tagen
  gruppiert. Protokolliert wird jede schreibende Anfrage, auch
  fehlgeschlagene (rotes Etikett mit Grund, z. B. „keine Berechtigung“);
  ein Klick auf eine Zeile zeigt Methode, Pfad und Status. Filter, die der
  Server anwendet: Suche (findet Nutzer sowie Namen von Nodes, Workflows,
  Prozessen und Gruppen), Nutzer, Ergebnis (alle/erfolgreich/Fehlschläge),
  Zeitraum (Stunde bis Alles) und Bereiche als Schaltflächen (Anmeldungen,
  Nutzer, Rechte & Gruppen, Workflows, Instanzen & Hosts, Verbindungen,
  Prozesse, Medien, System). „Bedienung“ (Schnitte, Fader, Parameter) und
  das automatische Speichern des Ansichts-Layouts sind standardmäßig
  ausgeblendet, weil sie das Log sonst fluten; „Alle“ blendet sie ein.
  „Ältere laden“ blättert innerhalb des Filters, „Als CSV exportieren“
  speichert die geladenen Zeilen.
- **Diagnose** — „Was läuft schief, und wo?“ in zwei Ansichten.
  *Probleme* fasst gleichartige Meldungen zusammen (Anzahl, zuletzt,
  betroffene Nodes); bekannte Meldungen tragen eine Erklärung und einen
  Hinweis, ob sie harmlos sind (z. B. „Sender-Seite nicht ansprechbar
  (404)“). „Einzelmeldungen anzeigen“ springt mit dem passenden Filter in
  die Ansicht *Meldungen* (jede Zeile, ein Klick zeigt Quelle, Host und
  „Alle Schritte dieses Vorgangs“). Filter: Suche im Meldungstext, Stufe
  (Fehler/Warnungen/Info), Node, Zeitraum; aktive Eingrenzungen stehen
  als Chips zum Entfernen unter der Leiste. Aus dem Flow Editor führt ein
  fehlgeschlagener Verbindungsversuch direkt auf die Schritte seines
  Vorgangs.
- **Support** — „Ist mein System gesund?“ als Ampel und das
  Support-Paket. Oben steht der Gesamtstatus in einem Satz (grün, gelb,
  rot) und aktualisiert sich alle 30 Sekunden. Darunter stehen nur die
  Punkte, die Aufmerksamkeit brauchen, jeweils mit Befund und einem
  Absatz **„Was tun?“**; alles, was in Ordnung ist, ist eingeklappt.
  Geprüft werden Speicherplatz, Arbeitsspeicher, `/dev/shm` (der Platz,
  über den die Nodes Videobilder austauschen), offene Dateien, Last,
  Datenbank, Cluster-Mehrheit, jeder Host (meldet er sich, CPU/RAM, Uhr),
  nicht erreichbare Nodes, abgestürzte oder dauernd neu startende
  Instanzen und die Befunde des Betriebsprofils. „Support-Paket
  erstellen“ lädt eine ZIP-Datei mit Zustand, Fehlermeldungen des
  gewählten Zeitraums (30 Minuten, 2 oder 24 Stunden) und Systemdaten
  herunter, die unverändert an den Support geht. Sie enthält keine
  Medien, keine Passwörter, Tokens oder Schlüssel (Werte werden durch
  `[entfernt]` ersetzt) und kein Audit-Log. Teile, die sich nicht
  einsammeln ließen, stehen in der `manifest.json` im Paket. Beide
  Funktionen verlangen das Admin-Recht (`GET /api/v1/admin/selftest`,
  `GET /api/v1/admin/support-bundle?minutes=N`).

  ![Support: Ampel mit Befunden, Fehlercode und „Was tun?“, darunter das Support-Paket](screenshots/support-ampel.png)
- **Support-Zugang (befristet, nur lesen)** — wenn der Support selbst ins
  System sehen soll, ohne dass Sie ein Konto anlegen oder ein Passwort
  weitergeben: im Support-Tab unter **„Support-Zugang für externe Hilfe“**
  Gültigkeit (1 Stunde bis 3 Tage) und eine Notiz (z. B. Ticket-Nummer)
  wählen und **„Support-Zugang erzeugen“**. Der **Link** erscheint **nur
  jetzt** — das Token wird nirgends gespeichert, nur sein Fingerabdruck —
  und geht per Mail oder Chat an den Support. Wer ihn öffnet, ist ohne
  Anmeldung als „support:…“ eingeloggt und sieht oben einen gelben Streifen
  („Support-Zugang — nur lesen, gültig bis …“). Er sieht Diagnose, Support,
  Zeitleiste, Instanzen, Hosts, Graph, Workflows und kann das Support-Paket
  herunterladen — er **kann nichts ändern**, und er sieht keine Nutzer,
  Rechte, Einstellungen, Sicherungen und keine Audit-Daten; jeder Versuch
  zu schreiben wird mit OMP-6003 abgewiesen und im Audit-Log vermerkt. Die
  Liste darunter zeigt alle Zugänge (aktiv, abgelaufen, widerrufen), wie
  oft und wann zuletzt sich jemand angemeldet hat, und **„Widerrufen“**
  beendet einen Zugang **sofort**. Erzeugen, Anmeldung und Widerruf stehen
  im Domänen-Audit, höchstens 10 Zugänge sind gleichzeitig aktiv.

  ![Support-Zugang erzeugen: Link mit Ablaufzeit, darunter die bisherigen Zugänge](screenshots/support-zugang.png)

  ![Was der Support sieht: gelber Streifen „nur lesen“, die Zeitleiste ohne Bedienelemente mit Schreibwirkung](screenshots/support-zugang-lesesicht.png)

- **Baseline und Trends** — „Das ist nicht normal für dieses System.“ Das
  System lernt, was bei Ihnen üblich ist, und meldet Abweichungen, bevor
  daraus ein Ausfall wird. Zwei Dinge werden geprüft: **(1) Abweichung vom
  Üblichen** — Prozessor-, Speicher- und Netzlast der Hosts und die
  Prozessorlast langlaufender Prozesse werden mit dem verglichen, was zur
  **selben Tageszeit** an den Tagen davor üblich war (Werktage und
  Wochenende getrennt); liegen die letzten beiden Stunden deutlich darüber,
  steht im Support-Tab ein Befund „… ungewöhnlich hoch — jetzt 92 %, zu
  dieser Tageszeit üblich sind 20 %“ (OMP-1013). Das braucht mindestens
  **3 Tage Verlauf**; bis dahin sagt der Hinweis „Baseline und Trends“, wie
  weit der Aufbau ist. **(2) Stetiges Wachstum** — Speicher, offene Dateien
  und Threads von Instanzen und des Orchestrators selbst: steigt ein Wert
  seit Stunden gleichmäßig an, ohne zu fallen, ist das ein Leck (OMP-1014).
  Der Befund nennt den Anstieg je Stunde und **rechnet hoch, wann die Grenze
  erreicht wäre**; das genügt schon nach 8 Stunden. Jeder Befund hat ein
  kleines Diagramm (der Verlauf, gestrichelt das Übliche bzw. der
  Anfangswert) und erscheint in der Zeitleiste (📈, einmal je Auffälligkeit,
  nach 6 Stunden erneut). Stundenwerte werden 35 Tage aufbewahrt und
  überstehen einen Neustart; Instanzen werden nach Typ und Name geführt,
  damit der Verlauf einen Neustart der Instanz überlebt. Die Erkennung
  nimmt bewusst nur auffällig hohe Werte und stetigen Anstieg ernst —
  einzelne Spitzen und kleine Änderungen lösen nichts aus.

  ![Trend-Befunde: Prozessorlast ungewöhnlich hoch für diese Tageszeit und Speicher wächst stetig, jeweils mit Verlauf und Lösungsschritten](screenshots/trends.png)

- **Letzte Minuten einfrieren (❄)** — der „Flugschreiber“. Das System hält
  die letzten 15 Minuten der **Kennzahlen je Node** (Medien bereit, Bildrate)
  und der **Prozesswerte** (CPU, Speicher je Instanz) alle ca. 5 Sekunden im
  Arbeitsspeicher. Der Knopf **❄ Einfrieren** in der oberen Leiste (oder im
  Fenster der Node-Diagnose nur für diesen Node, im Support-Tab mit
  Notiz) sichert die letzten 10 Minuten als **Paket**: Zeitleiste und
  Meldungen des Fensters, die Messreihen, CPU/RAM je Host, den Zustand von
  Nodes, Instanzen, Hosts und Graph und den **Pipeline-Zustand** der
  Nodes. Das Paket bleibt **30 Tage** erhalten (höchstens 30, davon 10
  automatische) — lange nachdem Puffer und Log-Aufbewahrung die Daten
  überschrieben haben. Es wird auch **automatisch** angelegt, wenn etwas
  ausfällt: ein Prozess stürzt ab und startet neu oder gibt auf, Medien
  fallen weg, ein Host verstummt, eine Ausfallumschaltung läuft (höchstens
  alle 5 Minuten, 10 Sekunden nach der Störung, damit der Auslöser selbst
  mit drin ist; abschaltbar mit `OMP_AUTO_FREEZE=0`). Jede Momentaufnahme
  steht in der Zeitleiste (❄). Im Support-Tab unter „Eingefrorene
  Momentaufnahmen“ lassen sich die Pakete **herunterladen** und löschen;
  ein Support-Zugang darf sie laden. Wie das Support-Paket enthält es
  keine Medien, Passwörter, Tokens oder Schlüssel. Grenze: der Flugschreiber
  liegt im Arbeitsspeicher — nach einem Neustart des Orchestrators beginnt er
  neu.

  ![Eingefrorene Momentaufnahmen im Support-Tab: von Hand mit Notiz und automatisch nach einem Absturz, jeweils mit Download](screenshots/einfrieren.png)

- **Paket auswerten** — Support-Paket oder Momentaufnahme (ZIP) lassen sich im
  Support-Tab direkt lesen: unter „Paket auswerten“ die ZIP wählen, oder bei
  einer gespeicherten Momentaufnahme **„Analyse“** drücken. Oben steht ein
  Satz („2 Fehler und 3 Warnungen gefunden“), darunter die **Befunde** mit
  „Nächster Schritt“, die **Ausfälle** (Zeiträume ohne bereite Medien), die
  **Zeitleiste**, **auffällige Messreihen** als Kurven (Host dauerhaft über
  90 %, Speicher wächst, Kennzahl auf 0 gefallen) und gleichartige
  Meldungen gruppiert mit Anzahl. **„Bericht für KI kopieren“** legt dieselbe
  Auswertung als Text in die Zwischenablage — in ein Gespräch mit einer KI
  einfügen; die Anleitung dafür steht in `docs/berichte/PAKET-AUSWERTUNG-KI.md`.
  Die Datei wird nur ausgewertet, nicht gespeichert.

- **Zeitleiste** — „Was hat sich um 14:02 geändert?“ auf einer einzigen
  Achse. Oben ein Balkenbild des gewählten Zeitraums (letzte Stunde bis 7
  Tage): rot = Störung, gelb = Hinweis, blau = Information. **In die Balken
  klicken oder den Regler ziehen** (oder eine Zeile anklicken) wählt einen
  Zeitpunkt; darunter steht dann **„Zustand um …“** — was zu diesem
  Zeitpunkt gestört war (z. B. „Host Regie-A meldet sich nicht mehr, seit
  14:02“) — und **„Das hat sich in den 5 Minuten davor geändert“**. Die Liste
  darunter zeigt chronologisch: *Störungen* (Absturz, Medien weg, Host
  verstummt, Ausfallumschaltung), *Marker*, *Änderungen* (Bedienungen aus
  dem Audit-Log, Workflow gestartet/gestoppt, Verbindungen, Hosts),
  *Betrieb* (automatische Neustarts, Uhr, Orchestrator gestartet) und
  optional *Fehler-Logs* und die *Bedienung* mit Reglern und Schnitten
  (standardmäßig aus, sie wären tausende Zeilen). Aufgezeichnet wird ab dem
  Start dieser Version (14 Tage, wie das Audit-Log); der Zustand vor dem
  letzten Neustart des Orchestrators ist nicht bekannt.
  **Marker „Problem jetzt“:** der Knopf **⚑ Marker** in der oberen Leiste
  (auf jedem Tab) setzt einen Marker auf die Zeitleiste — der Support findet
  später genau diese Minute. Ein Fenster fragt nach einer **optionalen Notiz**
  (was ist passiert, warum der Marker; höchstens 200 Zeichen); Enter ohne Text
  setzt den Marker trotzdem sofort, Abbrechen setzt keinen. Dasselbe gilt für
  **❄ Einfrieren** (obere Leiste und Diagnose an der Kachel). Die Notiz steht
  in der Zeitleiste neben dem Eintrag und im Support-Paket. Ein Doppelklick
  zählt einmal. Lesen der Zeitleiste verlangt das Admin-Recht, der Marker
  das Bedienrecht (`GET /api/v1/timeline`, `POST /api/v1/timeline/marker`).

  ![Zeitleiste: Balkenbild, „Zustand um …“ mit gestörter Kamera und die Änderungen der 5 Minuten davor](screenshots/zeitleiste.png)
- **Diagnose an der Kachel (🩺)** — „Was ist mit diesem Node los?“ Der
  Knopf **🩺** im Kopf jeder Node-Kachel im Flow Editor (oder ein
  **Rechtsklick** auf die Kachel) öffnet ein Fenster nur für diesen einen
  Node: oben die **Ampel** mit einem Satz, darunter die **Befunde** mit
  **„Was tun?“** (Node meldet sich nicht, Prozess abgestürzt, automatisch
  neu gestartet, läuft mit alter Version, liefert kein Bild/keine Bilder
  mehr, Bildrate eingebrochen, Prozessor voll ausgelastet, viel Speicher,
  fast alle erlaubten Dateien offen, Fehlermeldungen der letzten 15
  Minuten). Dann **Prozess und Medien** (Neustarts, Prozessor, Speicher,
  Threads, offene Dateien, Bild und Ton, Bilder pro Sekunde) und die
  **Pipeline als Bild**: von der Quelle (links) zum Ausgang (rechts) jeder
  Baustein mit Zustand; **rot umrandet** = Baustein im falschen Zustand,
  **gelb** = Puffer voll (der Baustein dahinter nimmt zu langsam ab), ein
  Balken zeigt den Füllstand; ein Zeiger auf eine Verbindung zeigt das
  ausgehandelte Format. Zum Schluss die **Ereignisse** (Abstürze,
  Neustarts, Bedienungen an diesem Node, 24 Stunden) und die **Meldungen**
  (Fehler und Warnungen). Das Fenster aktualisiert sich alle 8 Sekunden;
  Scrollstand und aufgeklappte Bereiche bleiben dabei erhalten. Die
  Pipeline melden die Nodes mit GStreamer-Pipeline (Quelle, Switcher,
  Viewer, Mischer, Player, Audio-Monitor, Multiviewer, Recorder, Scaler);
  andere Typen zeigen dort eine Erklärung statt eines Bildes. Das Fenster
  verlangt das Recht, den Node zu sehen (`GET /api/v1/nodes/{id}/diagnosis`).

  ![Diagnose an der Kachel: Befunde, Prozess und Medien und die Pipeline als Bild](screenshots/node-diagnose.png)
- **Fehlercodes (OMP-nnnn)** — jeder bekannte Fehler hat einen stabilen
  Code mit **Ursache** und nummerierten **Lösungsschritten**. Die
  Oberfläche zeigt ihn dort, wo Fehler auftauchen: im Diagnose-Tab (je
  Problemgruppe und Meldung), im Support-Tab und in der Node-Diagnose 🩺
  (Plakette am Befund, aufklappbar „Ursache und Lösungsschritte“) und im
  Startdialog, wenn ein Start scheitert (z. B. **OMP-2002**, Container-Image
  fehlt). Die vollständige Liste steht in `docs/FEHLERCODES.md` (aus dem
  Katalog erzeugt, mit Anker je Code), dieselbe Liste liegt im Support-Paket
  (`api/errorcodes.json`). Nummernkreise: 1xxx Plattform und Rechner, 2xxx
  Nodes und Instanzen, 3xxx Medien und Pipeline, 4xxx Verbindungen, 5xxx
  Hosts, 6xxx Zugriff, 7xxx Update. Meldungen werden am Wortlaut erkannt;
  trägt eine Meldung selbst einen Code (`[OMP-3001] …`), gilt dieser —
  die Nodes setzen ihn bei Pipeline-Fehlern (fehlendes GStreamer-Plugin,
  Format nicht aushandelbar, Gerät nicht verfügbar …) selbst davor.
  Fehlerantworten der API tragen den Code im Header `X-Omp-Error-Code`,
  Fehlermeldungen (Toasts) hängen ihn als „(OMP-nnnn)“ an.

  ![Diagnose-Tab: Problemgruppen mit Fehlercode, Ursache und nummerierten Lösungsschritten](screenshots/diagnose-fehlercodes.png)
- **Backup/Restore** — „Backup jetzt erstellen“ erstellt sofort einen
  Download; Restore verlangt, den gewählten Dateinamen exakt
  einzutippen (Bestätigung), ersetzt danach den kompletten
  Datenbankinhalt und lädt die Seite nach einigen Sekunden automatisch
  neu, sobald der Orchestrator wieder erreichbar ist (Details:
  `docs/HANDBUCH.md` §5, inkl. des dafür nötigen Supervisor-Prozesses).
- **Versionen von ffmpeg und GStreamer**: unter *System-Update* steht je
  Rechner (Server und Hosts), welche Version installiert ist. „unbekannt“
  heißt: Host nicht erreichbar oder Agent zu alt. Container-Nodes bringen
  eigene Versionen mit.
- **System-Update** — spielt eine neue Version des Servers per
  Browser-Upload ein (Firmware-artig, ohne Zugriff auf die Maschine):

  ![System-Update: hochgeladenes, signiertes Paket mit Inhalt, Backup-Häkchen und Versionsbestätigung](screenshots/system-update.png)

  > Pakete ab Dezember 2026: Wurde der Server noch nicht mit einem solchen aktualisiert, zuerst das **Basispaket**
  > (`…-basis-…`) einspielen, danach das volle. Nodes, die im Katalog des Servers fehlen, werden ausgelassen und im
  > Verlauf genannt.

  1. Ein **Update-Paket** (`.tar.gz`, vom Betreiber mit `make update-bundle`
     gebaut und **signiert**) über „Update-Paket hochladen" auswählen. Der
     Server prüft sofort Aufbau, Prüfsummen und die Signatur gegen die
     hinterlegten Schlüssel (oben unter „Vertrauenswürdige
     Signaturschlüssel" angezeigt). Ein unsigniertes, verändertes oder
     beschädigtes Paket wird abgelehnt und nicht abgelegt.
  2. Das Paket erscheint in der Liste; „Auswählen" zeigt Version,
     Architektur, Commit, Prüfsumme, Hinweistext, **Voraussetzung**
     (Mindestversion), die enthaltenen Komponenten (Orchestrator,
     Supervisor, Host-Agent, Oberfläche, Node-Programme) und ob das Update
     die **Datenbank ändert**.
  3. **„Jetzt installieren"** wird erst aktiv, wenn du die Versionsnummer
     exakt eintippst. Ein Datenbank-Backup vorher ist voreingestellt (bei
     Datenbank-Änderungen Pflicht). „Downgrade" erlaubt ausdrücklich eine
     ältere oder gleiche Version.
  4. Der Server sichert, wird angehalten, aktualisiert und neu gestartet
     (Sekunden bis wenige Minuten; die Seite lädt danach von selbst neu).
     **Kommt die neue Version nicht gesund hoch, stellt der Supervisor den
     vorherigen Stand automatisch wieder her.** Das Ergebnis steht unter
     „Verlauf" (erfolgreich / fehlgeschlagen, zurückgerollt, mit Grund).
  5. **Laufende Nodes bleiben in Betrieb.** Instanzen, deren Programm
     ersetzt wurde, sind als **„veraltet"** gekennzeichnet (Reiter
     Instanzen); oben im Update-Reiter zeigt eine Warnung ihre Anzahl mit
     dem Knopf **„Veraltete Instanzen jetzt neu starten"** (mit
     Sicherheitsabfrage; Workflow-Rollen behalten dabei Node-IDs und
     Bedienzustand).
  6. **„An Remote-Hosts verteilen"** schickt das Paket an alle
     erreichbaren Host-Agents; jeder prüft es mit seinem eigenen
     Schlüssel und ersetzt sein Agent-Programm und die Node-Programme aus
     seinem lokalen Katalog. Das Ergebnis je Host erscheint live in der
     Liste (ok / fehlgeschlagen / offline). Ein neues Host-Agent-Programm
     wird erst nach dem Neustart des Agents aktiv.

  7. **Mehrere Orchestratoren (Cluster).** „Jetzt installieren" wirkt nur
     auf dem Orchestrator, mit dem du verbunden bist. Für einen Cluster gibt
     es die Karte **„Cluster-Rollout"** im selben Reiter: **„Rollierend auf
     alle Mitglieder einspielen"** (ausgewähltes Paket, Version eintippen)
     aktualisiert die Mitglieder nacheinander, **der Leader zuletzt** – er
     gibt vorher die Führung ab, die Steuerung fällt nicht aus.
     **„Cluster rollierend neu starten"** startet ebenso alle Mitglieder
     nacheinander neu (zentraler Neustart, ohne Paket). Voraussetzungen, die
     vorab geprüft werden: mindestens **3 stimmberechtigte Mitglieder**
     (zwei reichen nicht – beim Neustart eines Mitglieds gäbe es keine
     Mehrheit; ggf. dritten Orchestrator oder Zeugen ergänzen), alle
     Mitglieder erreichbar und aufgeholt, und das Paket muss als
     **„rollingSafe"** gebaut sein (Datenbank-Änderungen nur additiv, altes
     Programm läuft gegen das neue Schema). Ein Paket ohne diese
     Kennzeichnung wird für den Cluster-Rollout verweigert. Die Tabelle zeigt
     je Mitglied Version und Schritt. **Bei einem Fehler hält der Rollout
     an**, die übrigen Mitglieder bleiben unberührt, bereits aktualisierte
     werden nicht automatisch zurückgerollt; nach der Ursachenbehebung
     **„Rollout fortsetzen"** (oder „Rollout abbrechen"). Das fehlgeschlagene
     Mitglied hat sich selbst zurückgerollt. Mit dem Haken **„Host-Agents zuerst verteilen“** (Standard an) wird das Paket vor dem Cluster an alle erreichbaren Host-Agents verteilt (Zeile „Host-Agents“ in der Tabelle); schlägt das bei einem Host fehl, bleibt der Cluster unberührt. Der Rollout läuft auch weiter,
     wenn sich währenddessen der Leader ändert (Zustand liegt in der
     Datenbank). Laufende Sendungen werden nie neu gestartet.

  Wichtig: Ein Update-Paket ist ausführbarer Code. Deshalb ist der Reiter
  nur für Administratoren, jedes Hochladen/Installieren steht im Audit-Log,
  und ohne hinterlegten Signaturschlüssel wird **jedes** Paket abgelehnt.
  Einrichtung, Paket bauen und Fehlerbehebung: `docs/HANDBUCH.md` §5b.
- **Cluster** — Redundanz des Orchestrators selbst (Raft-Konsens,
  `ARCHITECTURE.md` §19.3): eine Statuskarte zeigt die eigene Node-ID,
  Zustand (Leader/Follower), Term und angewandten Log-Index dieser
  Instanz sowie den aktuellen Leader; darunter die Mitgliederliste mit
  Leader-Kennzeichnung und „Entfernen“ (mit Sicherheitsabfrage) je
  Mitglied. „+ Weiteren Orchestrator hinzufügen“ öffnet ein Formular
  (Node-ID, Raft-Adresse, optional die HTTP-Adresse der neuen Instanz),
  das darunter live ein fertiges Start-Skript mit allen nötigen
  Umgebungsvariablen erzeugt — auf der neuen Maschine ausführen, warten
  bis sie läuft, dann hier „Jetzt beitreten lassen“ klicken:

  ![Cluster-Reiter: Status dieser Instanz, Mitgliederliste, ausgefülltes Beitritts-Formular mit generiertem Start-Skript](screenshots/cluster.png)

  Beitritt/Entfernen laufen serverseitig immer auf dem tatsächlichen
  Leader (eine Anfrage an eine Follower-Instanz wird automatisch
  dorthin weitergeleitet) — welcher Orchestrator gerade befragt wird,
  spielt für die Bedienung keine Rolle.

  **Eine Adresse für den Browser (virtuelle IP).** Der Browser bleibt bei der eingegebenen Adresse. Fällt genau dieser
  Orchestrator aus, erreicht er die anderen nicht von selbst. Dafür gibt es eine virtuelle IP (keepalived, VRRP): eine
  freie Adresse im selben Subnetz, die immer auf einem Rechner mit antwortendem Orchestrator liegt. Auf **jedem**
  Orchestrator-Rechner einmal ausführen, mit demselben Passwort (1–8 Zeichen) und derselben Liste **aller** Orchestratoren:

  ```sh
  OMP_VIP_PASSWORD=geheim1 deploy/keepalived/setup-vip.sh --vip 192.168.0.100/24 --peers 192.168.0.60,192.168.0.61
  ```

  (`--dry-run` zeigt nur die Konfiguration, `--remove` nimmt sie zurück; `install.sh` und `install-offline.sh` kennen
  dafür `--vip` und `--vip-peers`.) Danach im Browser und bei den Host-Agents (`OMP_ORCHESTRATOR_URL`) die virtuelle IP
  verwenden. **Bei den Orchestratoren selbst bleibt `OMP_ORCHESTRATOR_URL` die eigene Adresse.**

  - Geprüft wird alle 2 s `/healthz`. Nach drei Fehlversuchen oder beim Ausfall des Rechners wandert die Adresse
    (im Test mit zwei Containern: etwa 7 s bzw. 4 s). Die Seite lädt dann neu vom anderen Orchestrator.
  - Kommt der ausgefallene Rechner zurück, bleibt die Adresse, wo sie ist (kein zweiter Unterbruch).
  - **Nur die Adresse ist damit gesichert.** Datenbank, NATS und NMOS-Registry müssen den Ausfall des Rechners selbst
    überstehen; liegen sie nur auf dem Hauptrechner (wie in der Vorlage `omp-orchestrator-peer.service`), hilft die
    virtuelle IP bei dessen Totalausfall nicht.
  - `/healthz` meldet nur, dass der Orchestrator antwortet, nicht ob er die Datenbank oder die Cluster-Mehrheit erreicht.
  - Alle Orchestratoren müssen im selben Subnetz sein. Eine Firewall muss VRRP (IP-Protokoll 112) zwischen ihnen
    durchlassen (das Skript richtet das bei aktivem firewalld nach Rückfrage ein). Das VRRP-Passwort geht unverschlüsselt
    über das Netz; es schützt vor Verwechslungen, nicht vor Angreifern.

## 8. Hosts (Remote-Betrieb)

Der Reiter **Hosts** zeigt entfernte Maschinen, auf denen ein
Host-Agent läuft und die sich beim Orchestrator registriert haben —
Instanzen lassen sich dann auch auf diesen entfernten Hosts starten,
nicht nur lokal:

![Hosts: ein registrierter Remote-Host mit live CPU/RAM und Verlauf](screenshots/hosts.png)

Neben dem aktuellen CPU-/RAM-Stand zeigt die Tabelle eine Ein-Stunden-
Verlaufs-Sparkline sowie Minimum/Durchschnitt/Maximum CPU — hilfreich,
um vor dem Start einer weiteren Instanz abzuschätzen, ob auf diesem
Host noch Luft ist.

Ein Host-Agent führt ausschließlich Node-Typen aus seinem eigenen,
lokal konfigurierten Katalog aus — der Orchestrator kann keinen
beliebigen Befehl auf einem entfernten Host ausführen, das ist eine
bewusste Sicherheitsgrenze.

### 8.1 Neuen Host hinzufügen (Wizard)

„+ Neuen Host hinzufügen“ (nur für Admins sichtbar) führt durch vier
Schritte statt den Bootstrap-Token-Flow von Hand per API zu bedienen:
Zielumgebung (Bare-Metal, VM im lokalen Cluster, oder Cloud/AWS EC2)
plus ein Label wählen; ein einmaliges, eine Stunde gültiges
Bootstrap-Token wird automatisch erzeugt; ein fertiges,
kopierbares Provisionierungs-Skript erscheint — je nach gewählter
Zielumgebung ein einfacher Shell-Befehl oder ein EC2-User-Data-Skript,
mit editierbaren Feldern für Orchestrator-/Registry-/NATS-Adresse
(vorbelegt, aber Vermutungen, die auf einer anderen Maschine ggf.
angepasst werden müssen):

![Host-Wizard: Schritt „Provisionierung" mit generiertem Skript für eine Cloud-Zielumgebung](screenshots/host-wizard.png)

Nach dem Übertragen des Skripts auf den neuen Host wartet der Wizard
live (per SSE, mit Poll als Fallback) auf die Anmeldung des Host-Agents
und zeigt seine gemeldeten Capabilities (Betriebssystem, Architektur,
CPU-Zahl), sobald sie eintrifft — kein manuelles Nachschauen im
Hosts-Tab nötig. Der Wizard kann jederzeit im Hintergrund
weiterlaufen gelassen und geschlossen werden: das Token bleibt bis zum
Ablauf gültig, der Host erscheint bei erfolgreicher Anmeldung ohnehin
in der Tabelle oben. Bare-Metal, VM und Cloud unterscheiden sich für
den Host-Agent selbst nicht — die Auswahl bestimmt nur den Wortlaut des
erzeugten Skripts (`ARCHITECTURE.md` §18.8). Ein tatsächliches
automatisches Hochfahren einer Cloud-Instanz gehört bewusst nicht dazu
(kein Cloud-SDK im Orchestrator-Kern, `ARCHITECTURE.md` §18.9 Punkt 5)
— das Anlegen der Maschine selbst bleibt Sache des Betreibers.

Sobald mindestens zwei Hosts registriert sind, zeigt der Flow Editor
zusätzlich eine **Host-Ansicht** mit Zonen pro Host direkt auf der
Arbeitsfläche (Abschnitt 2.5) — die Hosts-Tabelle hier bleibt die
Detailsicht (Registrierung, Ressourcenverlauf), die Zonen im Flow
Editor zeigen, welche laufende Instanz auf welchem Host sitzt, und
warnen vor host-lokalen MXL-Kanten über eine Zonengrenze hinweg.

**Uhr-Hinweis.** Zeigt die Hosts-Tabelle neben dem Status ein **⏱ Uhr**, ist die Systemuhr dieses Hosts nicht synchronisiert und/oder sein TAI-Versatz nicht gesetzt — MXL-Zeitstempel und Schaltzeitpunkte (Playout-Automation) weichen dann von anderen Hosts ab. Der Tooltip nennt die Ursache; Abhilfe steht im Handbuch (Abschnitt 8, Troubleshooting).

**Sicherer Kommandokanal.** Der Orchestrator signiert jedes Kommando an einen Host (Start, Stopp, Update, ffmpeg-Auftrag); der Host führt nur Kommandos mit gültiger Signatur aus. Den Schlüssel bekommt der Host bei der Registrierung, ältere Hosts erhalten ihn automatisch, sobald sie online sind. Für den Betrieb heißt das: nichts einrichten — und nach einem neu aufgesetzten Orchestrator-Datenbestand notfalls `cmdKey` in der `state.json` des Hosts entfernen und den Agent neu starten (Handbuch, Abschnitt 8 „Befehle an einen Host scheitern“). Ein Administrator kann den Schlüssel eines Hosts wechseln (`POST /api/v1/admin/hosts/<id>/rotate-key`).

### 8.2 ffmpeg-Jobs auf einem Host erlauben (`tools.json`)

Ein Host führt ffmpeg-/ffprobe-Jobs der Plattform nur aus, wenn **sein Betreiber es am Host erlaubt** — der Orchestrator kann das nicht von außen einschalten. Dazu legt man neben dem Katalog des Host-Agents (`catalog.json`) eine Datei `tools.json` an (Vorlage: `deploy/tools.example.json`; anderer Ort über `OMP_HOST_AGENT_TOOLS`):

| Feld | Bedeutung |
|---|---|
| `tools` | erlaubte Programme (`ffmpeg`, `ffprobe`) mit absolutem `path`, optional `maxJobs`, `nice` (Standard 10), `threads` |
| `jobRoots` | Verzeichnisse, in denen Ein- und Ausgaben liegen dürfen. Pfade außerhalb (auch über Symlinks) werden abgelehnt |
| `allowNet` | `true` erlaubt Netz-Ein-/Ausgänge (RTMP, SRT, HTTP …). Standard aus: nur Dateien |
| `maxJobs` | gleichzeitige Jobs auf diesem Host insgesamt (Standard 2) |
| `cpuQuota` | optional, z. B. `"200%"`: Jobs laufen in einem systemd-Scope mit dieser CPU-Grenze (wenn `systemd-run` vorhanden ist) |

Nach dem Neustart des Host-Agents meldet er Version, Encoder und Hardware-Beschleuniger seines ffmpeg an den Orchestrator. Jobs laufen immer mit niedriger CPU- und Platten-Priorität (`nice`, `ionice`) und werden bei Speichermangel zuerst beendet. **Pfadprüfung:** Argumente mit `..` werden immer abgelehnt (auch lokal). Lokal lassen sich absolute Pfade zusätzlich mit `local.roots` in den Job-Einstellungen auf Wurzelverzeichnisse beschränken (leer = keine Einschränkung). **Medien müssen auf dem Host sichtbar sein:** entweder unter demselben Pfad (gemeinsamer Speicher) oder über die *Pfadzuordnung* in den Job-Einstellungen (Abschnitt 10h).

**Platzierung von Verbünden.** Rollen eines Workflows, die direkt über MXL verbunden sind, werden bevorzugt gemeinsam auf **einem** Host gestartet (MXL ist host-lokal, Verkehr über Hosts braucht Fabrics/RDMA). Passt der Verbund unter den Schwellen auf keinen Host, wird er so aufgeteilt, dass möglichst wenig Verbindungen Hosts überqueren; die Begründung nennt diese Verbindungen, und die Start-Vorschau warnt dann, dass dafür ein Fabrics/RDMA-Gateway-Paar im Workflow nötig ist. Passt auch keine Aufteilung, läuft er ungeteilt auf dem am wenigsten belasteten Host (Überlast steht in der Begründung). Dieselbe Bewertung gilt beim Umzug: Wartungsmodus und Überlast-Umzug planen den ganzen Verbund neu, ziehen aber nie in die Überlast; bleibt der aktuelle Host der beste Platz, passiert nichts.

### 8.3 Topologie und Verlauf (grafische Ansicht der Hosts)

Im Reiter **Hosts** zeigt oberhalb der Tabelle ein Diagramm die **Topologie**: jeder Host ist ein Kasten mit Statuspunkt (grün online, gelb Wartung, rot offline), Auslastungsbalken (CPU, RAM, GPU, Netz — nur gemessene Größen), der Zahl laufender ffmpeg-Jobs und seinen Nodes. Der senkrechte Strich im CPU-Balken ist die **Live-Reserve-Grenze**: darüber starten keine Jobs mehr. Pfeile zeigen die **Verbindungen zwischen Hosts** (Zahl = Anzahl der Verbindungen, Dicke wächst mit ihr, gegenläufige Verbindungen laufen getrennt). Liegt ein anderer Kasten zwischen zwei Hosts, läuft die Linie **um ihn herum** (rechtwinklig durch die Gassen oder außen um das Raster) statt durch ihn hindurch; Verbindungen innerhalb eines Hosts stehen als Zahl im Kasten. Nodes ohne Instanz (z. B. eine Handy-Kamera, die sich selbst anmeldet) liegen im Kasten „Ohne Instanz (extern)“. Ein Klick auf einen Kasten wählt ihn für das Verlaufsdiagramm darunter.

Das **Verlaufsdiagramm** zeigt für den gewählten Host **CPU, RAM, den CPU-Anteil der Live-Nodes (ohne ffmpeg-Jobs), GPU und Netz** über 1 h, 6 h, 24 h, 7 Tage oder 30 Tage (Linie = Mittelwert, Band = bis zur Spitze, Mausover zeigt die Werte). Bei CPU ist die Job-Grenze eingezeichnet. Die Rohwerte der letzten Stunde und die Minutenwerte der letzten 24 Stunden liegen im Speicher des Orchestrators; **Stundenwerte werden 30 Tage lang in der Datenbank gehalten** und überstehen Neustarts. Größen, die ein Host nicht misst (GPU ohne `OMP_HOST_AGENT_GPU_INDEX`, Netz ohne bekannte Link-Geschwindigkeit), erscheinen als „nicht gemessen“, nicht als flache Linie. Für langfristige Auswertung außerhalb der Plattform steht weiterhin `/metrics` (Prometheus) bereit.

### 8.4 Vorwarnung aus dem Trend (rechtzeitig umziehen)

Bisher warnt die Plattform erst, wenn ein Host die Schwelle **schon überschritten** hat (CPU 85 %, RAM 90 %, …). Zusätzlich beobachtet sie jetzt die **Tendenz**: Aus den Messwerten der letzten 45 Minuten legt sie eine Gerade durch CPU und RAM jedes Hosts mit laufenden Instanzen. Steigt die Last deutlich (mindestens 4 Prozentpunkte je Stunde), liegt sie schon bei mindestens 60 % der Schwelle, ist der Verlauf belastbar (kein Rauschen, mindestens 20 Minuten Daten) und trifft die Gerade die Schwelle voraussichtlich innerhalb der nächsten **60 Minuten**, entsteht eine **Vorwarnung**: im Reiter *Alarme* und als orangefarbener Block im Reiter *Hosts* mit der geschätzten Restzeit („erreicht voraussichtlich in ca. 25 min die Grenze“) und dem Vorschlag, wohin die Instanzen ziehen könnten. Ein echter Alarm ersetzt die Vorwarnung, sobald die Schwelle erreicht ist.

Ob die Plattform auf eine Vorwarnung auch **handelt**, steuert `OMP_PLACEMENT_PREDICT`: `off` (keine Vorwarnung), `warn` (**Standard**: nur Alarm und Vorschlag — niemand zieht ungefragt eine Live-Instanz um) oder `act` (die Vorwarnung wird wie ein echter Alarm behandelt, also greift die eingestellte Eskalation der Rolle — nur melden oder Umzug mit Bestätigungsfenster — schon *vor* dem Überschreiten). `OMP_PLACEMENT_PREDICT_HORIZON_MIN` stellt den Vorlauf ein (5–480 Minuten, Standard 60). Auto-Umzüge bleiben dadurch eine bewusste Entscheidung; der Orchestrator-Rechner selbst ist ausgenommen (er hat kein Ziel, auf das er ausweichen könnte).

### 8.x Host entfernen und Wartungsmodus

**Entfernen:** Ein nicht mehr erreichbarer Host (rote Zeile) lässt sich als Admin mit „Entfernen“ aus der Registry löschen. Ein Host mit laufender Telemetrie wird abgelehnt (409). Der Host-Agent muss sich danach mit einem neuen Token registrieren.

**Wartung:** „Wartung“ (nur Admin) sperrt den Host für neue Platzierungen und zieht alle Workflow-Rollen nacheinander per Make-before-break auf andere Hosts um: Die neue Instanz startet und wird verkabelt; die alte stoppt erst, wenn Viewer, Bildmischer und der umgezogene Node selbst nachweislich auf die neue Quelle umgeschaltet haben (Parameter `handoverPending`, Wartezeit höchstens 25 s). Der Bildmischer fügt die neue Quelle als zusätzlichen Zweig in die laufende Pipeline ein (kein Neuaufbau) und übernimmt Programm und Preset der alten Quelle, sobald die neue Bilder liefert.
Der Status steht neben dem Host: „wird geleert (n/m)“, „leer“ oder „n nicht verschiebbar“ (Mouseover nennt die Reste). **Nicht ausfallfrei verschiebbar** und deshalb nur gemeldet, nie angefasst: eigenständige Instanzen ohne Workflow, Rollen ohne Zielhost oder ohne freien I/O-Port. Ein Wartungshost nimmt keine neuen Instanzen und keine Umzüge an (409).
**Eigenständige Instanzen verschieben:** Unter dem Status listet die Hosts-Ansicht jede verbleibende eigenständige Instanz mit Grund („eigenständige Instanz, kein unterbrechungsfreier Umzug möglich“) und dem Knopf **„Verschieben …“** (nur Admin). Ein Popup lässt dich den Zielhost wählen (andere Hosts, die online und nicht in Wartung sind, sowie den Orchestrator-Host). Die Instanz wird gestoppt und dort neu gestartet — das Signal fällt kurz aus; Verbindungen, Einstellungen (z. B. Testbild) und die Quellenbezüge der Mischer werden übernommen.
**Hardware-gebundene Nodes:** Nodes, die besondere Hardware ihres Hosts brauchen (DeckLink-Karte, USB-Geräte), dürfen nie automatisch umziehen. Sie werden im Wartungsmodus und bei der Überlast-Eskalation übersprungen; es bleibt der Hinweis „an Hardware dieses Hosts gebunden, wird nie automatisch umgezogen“, und es gibt keinen „Verschieben …“-Knopf. Festlegen kannst du das auf zwei Wegen: (1) **je Rolle** im Rollen-Designer im Placement-Dropdown mit „Placement: an Host gebunden (nie automatisch umziehen)“; (2) **je Node-Typ** im Katalog (`deploy/catalog.json`) mit `"hostBound": true` — gesetzt bei `omp-capture-card`, `omp-device-hub`, `omp-gpio`, `omp-midi-gateway` und `omp-lowlat-mixer`. Rollen mit exklusivem I/O-Port (`requiredIoPort`) gelten immer als gebunden. Bewusst nicht gesperrt bleiben das manuelle Verschieben (Ziehen im Flow-Editor, API) und der Wechsel auf eine ausdrücklich eingerichtete Standby-Rolle.
**Flow-Editor:** Ein Host im Wartungsmodus hat in seiner Zone einen gestrichelten gelben Rahmen, den Status im Kopf (Tooltip mit den Resten und Gründen) und das Banner „WARTUNG“. Die Sperre überlebt einen Orchestrator-Neustart; der Leader setzt die Evakuierung nach etwa 45 Sekunden von selbst fort (Rollen, die noch auf dem Host stehen; eigenständige Instanzen bleiben Handarbeit). „Wartung beenden“ hebt die Sperre auf.
**Ausfälle (Kap. 100):** Fällt ein Host aus, ziehen Rollen ohne Standby nach 45 Sekunden ohne Telemetrie auf einen anderen Host um (abschaltbar mit `OMP_HOST_FAILURE_RELOCATE=off` oder je Rolle `placement.onHostFailure`). Nach einer Standby-Übernahme wird die alte Instanz gestoppt, sobald ihr Host wieder erreichbar ist; ein neuer Standby entsteht per `POST /api/v1/workflows/{id}/roles/{role}/rearm-standby`. Nach einem Absturz-Neustart einer Rolle bleibt ihr zuletzt gesicherter Zustand erhalten und wird **nicht** automatisch eingespielt (Ausnahme: `omp-ograf` — Ebenen und PIP-Kopplung kommen selbsttätig zurück; stürzt der Node binnen 5 Minuten erneut ab, bleibt der Stand gehalten). In der Ansicht **Workflows** erscheint dazu unter dem Workflow ein Hinweis je Rolle mit den Knöpfen **Gesicherten Stand einspielen** und **Verwerfen** (Verwerfen fragt nach). Per API: `GET /api/v1/workflows/{id}/state-holds` listet die Rollen, `POST .../roles/{role}/state-hold` mit `{"action":"restore"}` oder `{"action":"discard"}` entscheidet. Ein Node, dessen Health veraltet ist und dessen Node-API nicht mehr antwortet, wird nach 30 Sekunden übernommen oder hart neu gestartet (höchstens 3 Anstöße je 30 Minuten, `OMP_HANG_ACTION=off` schaltet ab). **Eigenständige Instanzen** (ohne Workflow-Rolle) auf einem ausgefallenen Host ziehen nach derselben Frist und mit demselben Schalter (`OMP_HOST_FAILURE_RELOCATE=off` gilt für Rollen und Instanzen; `OMP_HOST_FAILURE_RELOCATE_AFTER` ändert die Frist) auf einen anderen Host um; Eingänge/Ausgänge werden neu verkabelt, Instanz-Optionen wandern mit, der eigene Zustand der Instanz geht verloren (Standardwerte). Hardware-gebundene Typen (`hostBound`: Capture-Karte, Geräte-Hub, GPIO, MIDI-Gateway, ALSA-Mischer), Instanzen mit MXL-Gegenstelle auf einem anderen Host und Hosts, die sich abgemeldet haben oder in Wartung sind, bleiben stehen (Ereignis `instance.migration` meldet gescheiterte Versuche). Die alte Instanz wird beendet, sobald der Host wieder erreichbar ist. Der Einzelumzug einer eigenständigen Instanz lehnt Workflow-Rollen (dafür den Rollen-Umzug nutzen) und MXL-Gegenstellen auf anderen Hosts ab und wartet auf die Übergabe bei Viewer und Misch-Nodes.

Der Tonmischer überblendet beim Quell-Umzug (120 ms, linear): Die neue Quelle läuft zuerst an einer Haltesenke mit; dann wird sie zusammen mit der alten in einen kleinen Überblend-Mischer am Kanaleingang geführt und die alte ausgeblendet (Verarbeitung, Fader, PFL, Sends bleiben unberührt). Der Überblend-Mischer bleibt danach im Kanal (15 ms Latenz, Zeitstempel bleiben erhalten). Mehrkanal-Quellen (z. B. 5.1) werden ebenso umgehängt, solange alte und neue Quelle dieselbe Kanalzahl haben; sonst und bei internen Testtönen wird der Kanal klassisch neu aufgebaut (kurze Lücke statt Dauerstille). Grenze: weitere Empfänger-Nodes haben noch keinen weichen Quellenwechsel. Der Host „Orchestrator (lokal)“ kennt keinen Wartungsmodus.

### 8.5 Orchestrator oder Host neu starten

In der Hosts-Ansicht hat jede erreichbare Zeile den Knopf **„Neu starten…“** (nur Admin). Vor dem Neustart zeigt ein Dialog, was er auslöst. Fällt dabei etwas aus, muss das angehakt werden („Ich nehme die Unterbrechung in Kauf“); sonst bleibt der Knopf gesperrt.

**Orchestrator** (Zeile „Orchestrator (lokal)“; im Cluster wählt man im Dialog das Mitglied):

| Aufbau | Was passiert |
|---|---|
| 3 oder mehr Mitglieder | Geordneter Neustart ohne Ausfall: Alle Mitglieder werden geprüft; ist das gewählte Mitglied führend, gibt es die Führung zuerst ab. Fortschritt unter Admin → System-Update. |
| 2 Mitglieder | Während des Neustarts gibt es keine Mehrheit, die Steuerung steht kurz. Nur mit Bestätigung. |
| 1 Orchestrator | Etwa eine Minute keine Oberfläche, keine Bedienpanels und keine API; kein automatisches Failover, keine Zeitpläne und Trigger. Laufende Nodes und ihre Signale laufen weiter und werden danach wieder übernommen. Nur mit Bestätigung. |

Voraussetzung ist der Supervisor (im Offline-Paket eingerichtet). Ein Neustart des Orchestrator-**Dienstes** ist kein Reboot seines Rechners.

**Host:** Zur Wahl stehen „Nur den Host-Agent-Dienst“ und „Den ganzen Rechner (Reboot)“. Ablauf: Wartungsmodus → Workflow-Rollen ziehen nacheinander um (§8.x) → Befehl an den Host → warten, bis er wieder da ist (höchstens 10 Minuten) → Wartungsmodus beenden. War der Host schon vorher in Wartung, bleibt er es.

- Eigenständige und hardwaregebundene Instanzen ziehen nicht um. Der Dialog nennt sie; sie fallen beim Neustart aus und starten **nicht** von selbst wieder (auch beim Neustart nur des Agent-Dienstes).
- Lässt sich eine Rolle nicht umziehen (etwa weil kein anderer Host Platz hat), hält der Ablauf **vor** dem Neustart an. Der Host bleibt in Wartung: entweder „Neu starten…“ erneut wählen und die Unterbrechung hinnehmen, oder „Wartung beenden“.
- Läuft auf dem Rechner auch der Orchestrator, trennt ein Reboot die Oberfläche. Bei einem einzelnen Orchestrator bleibt der Host danach in Wartung und ist von Hand freizugeben.

**Reboot freigeben:** Der Host-Agent läuft ohne Administratorrechte. Die Installation legt dafür die polkit-Regel `/etc/polkit-1/rules.d/50-omp-reboot.rules` an, die seinem Benutzer ausschließlich den Neustart erlaubt. Datei löschen = Funktion aus. Auf bereits installierten Hosts (auch nach einem System-Update) wird sie einmal von Hand angelegt:

```bash
sed "s#@USER@#$(id -un)#g" deploy/systemd/50-omp-reboot.rules | sudo tee /etc/polkit-1/rules.d/50-omp-reboot.rules >/dev/null
```

Ein älterer Host-Agent kennt die Funktion nicht; der Dialog meldet das („erst aktualisieren“).

## 9. Operator-Konsole (Regieplatz)

Ein Nutzer ohne Konfigurationsrecht, aber mit `Bedienen`-Rechten auf
einen Workflow oder einzelne seiner Rollen (Abschnitt 7:
Rollenbindungen), landet nach dem Anmelden nicht im Flow Editor,
sondern direkt auf einer **Operator-Konsole** — einer reinen
Bedienoberfläche ohne Graph, Katalog oder Verkabelungsmöglichkeit. Sind
einem Nutzer mehrere Workflows zugewiesen, wählt er zunächst aus einer
Kachel-Liste den gewünschten Workflow — jede Kachel nennt den
Workflow-Namen und die Anzahl der darin zugewiesenen Rollen:

![Workflow wählen: drei laufende, zugewiesene Workflows als Kacheln](screenshots/regieplatz-auswahl.png)

**Arbeitsplatz:** Hat ein Operator (ohne Konfigurationsrecht) Funktionsrechte der Module *Stream Ingest* oder *File Eingangskontrolle*, ist seine Startseite der **Arbeitsplatz**: oben die
Workflows zum Wechseln bzw. der Countdown bis zum nächsten Start, darunter die **Werkzeuge** (Kacheln „Stream Ingest“ und „File Eingangskontrolle“ — jede nur mit passendem Recht;
je Kachel die Zahl offener Aufgaben und Probleme) und die **Aufgabenliste**: zugewiesene QC-Dateien, eigene und Gruppen-Aufgaben („übernehmbar“) sowie die eigenen Aufnahmen mit
Stand, Zuständigen und Frist; Überfälliges und Fehlgeschlagenes steht oben in Rot. Ein Klick auf eine Aufgabe öffnet die Datei bzw. Aufnahme direkt. Im Benutzer-Widget unten rechts
zeigt ein rotes „⚠ n Aufgaben“, solange etwas Aufmerksamkeit braucht — in jeder Ansicht, auch in der Konsole; „🏠 Arbeitsplatz“ führt zurück. Auch ein Operator
ohne jeden Workflow (nur mit solchen Rechten) landet hier statt im Flow Editor.

Sobald einem Operator **mehr als eine** Rolle in einem Workflow zusteht,
zeigt die Konsole alle zugewiesenen Node-Oberflächen gleichzeitig als
frei verschieb- und skalierbare Kacheln (bei genau einer Rolle erscheint
stattdessen deren Oberfläche vollflächig, ohne Kachel-Rahmen):

![Operator-Konsole „MINI REGIEPLATZ": Audiomischer, Bildmischer, Grafik, zwei Quellen (ohne eigene Oberfläche) und Programmvorschau](screenshots/operator-konsole.png)

In diesem Beispiel ist der Operator per Workflow-weiter Bindung
(„Regie 1 (ganzer Workflow)", Abschnitt 7) auf allen sechs Rollen
bedienberechtigt:

- **Audiomischer** (oben links) — Kanalzüge mit Gain/EQ (LO/MID/HIGH);
  „+ Kanal" legt einen neuen Eingang an.
- **Bildmischer** — echtes M/E-Bedienpult: PGM-/PST-Kreuzschienen-
  Tasten, CUT/AUTO für harte bzw. weiche Umschaltung, DSK
  (Downstream-Keyer, hier aktiv/rot, mit der Grafik als Fill+Key-Quelle
  über das KEY-Dropdown) und PIP (Bild-im-Bild als eigener Layer).
  Die Anzahl der Mischerebenen (M/E-Bänke, 1–8, Standard 1) stellt man
  im Workflow-Editor an der Rolle ein („Mischerebenen“) oder als
  Node-Option „Mix/Effekt-Ebenen“ (`OMP_ME_LEVELS`). Jede Ebene hat
  eigenen Programm-/Preset-Bus und eigenen Ausgang; alle Ebenen teilen
  sich einen Quellen-Pool, und die Ausgänge der anderen Ebenen stehen
  als feste Quellen-Tasten zur Verfügung. Die Änderung wirkt beim
  (Neu-)Start des Nodes.
  Die Hauptebene (Ebene 1) steht unten, weitere Ebenen aufsteigend
  darüber. Der Schalter **⇄ PGM/PST** im Übergangsblock (je Ebene,
  Parameter `crosspoint.swapOnTransition`) tauscht nach CUT, AUTO und
  abgeschlossenem T-Bar-Zug PGM und PST: das bisherige Programm wird
  zum Preset. Ein Hot-Take auf dem PGM-Bus und zeitgeplante Wechsel
  (`takeAt`) lassen das Preset unverändert. Der Tausch ist bei neuen Mischern **eingeschaltet** (gespeicherte Stände behalten ihre Einstellung). Ist der Flow der gewählten Quelle noch nicht lesbar, trägt ihre Taste **⊘** und CUT, AUTO und T-Bar lassen das Programm stehen, statt auf Schwarz zu schalten (Automation kann mit `force` trotzdem schalten).
  **Aufbau einer Ebene:** links die Busse PGM und PST (BLK zuerst, dann
  die angehefteten Quellen); darunter eine Leiste in drei Gruppen —
  **Quellen** (Dialog „Quellen & DSK" zum Anheften/Verwalten), **DSK**
  und **PIP-Szenen**. DSK und jede PIP-Szene sehen aus wie
  Quellentasten (mit „Thumbnails“ als Karte, sonst als Pille); bei einer
  PIP-Szene zeigt die Karte eine Miniatur: Rahmen = Bild, grüne Fläche =
  Haltposition, gestrichelt = Start/Ende der Fahrt. „Neue Szene" legt
  eine weitere an, ✎ bearbeitet. Rechts die Übergangseinheit: CUT/AUTO,
  darunter die **Rampendauer** (6/12/25/50 Bilder), T-Bar,
  Übergangsart, ⇄ PGM/PST und ❄ FREEZE.
  **Nächster Übergang (NEXT TRANSITION):** Unter der Rampendauer wählen die
  drei Tasten **BKGD**, **KEY 1** und **DSK**, was CUT, AUTO und der T-Bar
  gemeinsam umschalten. BKGD (Standard an) wechselt den Hintergrund von PGM
  zu PST. **KEY 1** ist das PIP-Fenster 1, **DSK** der Keyer; eine gewählte
  Key-Ebene *kippt* ihren Zustand mit dem Übergang: war sie aus, blendet sie
  mit derselben Rampe ein, war sie an, blendet sie aus (CUT: sofort, T-Bar:
  folgt dem Zug, zurück auf 0 lässt sie unverändert). Ist BKGD abgewählt,
  ändern sich nur die gewählten Key-Ebenen, PGM und PST bleiben stehen. Die
  Wahl gilt je Mischerebene und steckt in den Mischer-Sicherungen
  (`crosspoint.nextTransition`, Methode `crosspoint.setNextTransition`).
  **▶ MUSTER DIREKT:** Ist die Taste an (merkt sich der Browser je Ebene),
  startet ein Klick auf Mix, V-FD, F→C, C→F, Slide, Push oder Paternoster
  den Übergang sofort wie AUTO, statt nur die Art zu wählen.

  ![Übergangseinheit des Bildmischers mit NEXT TRANSITION (BKGD, KEY 1, DSK) und „Muster direkt“](screenshots/videomixer-next-transition.png)

  **Quellen mit Problem:** meldet die Node einer Quelle über ihren
  Status (BCP-008) „Unhealthy", trägt ihre Taste ein ⛔ und einen roten
  Rand (PartiallyHealthy: ⚠, gelb); der Tooltip nennt den Grund (z. B.
  „keine Sendesitzung: das Handy ist nicht verbunden"). Ein Take einer
  solchen Quelle auf PGM fragt per Dialog nach.
  **Freeze:** „❄ FREEZE" nimmt das aktuelle Programmbild der Ebene als
  Standbild auf. Beliebig viele Freezes sind möglich; jeder erscheint
  sofort als angeheftete Quelle („Freeze: Freeze 1") auf PGM/PST und in
  der PIP-/Keyer-Auswahl und bleibt über einen Neustart erhalten
  (Ablage unter `~/.local/share/omp/mixer-freezes/<Label>/`, anderes
  Verzeichnis per `OMP_FREEZE_DIR`). Umbenennen und Löschen im Dialog
  „Quellen & DSK" unter „Freezes". Ändert sich die Mischer-Auflösung,
  werden alte Freezes übersprungen (bleiben aber auf der Platte).
  **PIP-Quelle:** wird live umgeschaltet (kein Neuaufbau, das
  Programmbild läuft ungestört weiter). Neben den Quellen und den
  PGM-Ausgängen der *anderen* Ebenen steht der Preset-Bus jeder Ebene
  (auch der eigenen) als „PST Ebene N" zur Verfügung — das PIP folgt
  dann dem, was dort gerade vorgewählt ist. Schleifen (eine Quelle, die
  direkt oder über andere Ebenen das eigene Ausgangsbild enthält)
  schaltet der Mischer im PIP auf Schwarz.
  **Mehrere PIPs, Drehung, Trapez (Kapitel 87):** jede Ebene hat eine feste
  Reserve von **PIP-Slots** (Node-Option „PIP-Slots je Ebene", Standard 4,
  `OMP_PIP_SLOTS`). Jeder Slot zeigt eine beliebige Quelle; ungenutzte
  Slots kosten fast nichts. Eine **PIP-Szene** umfasst mehrere Slots und
  fährt sie gemeinsam ein und aus. Im Szenen-Editor wählst du oben den Slot
  (Reiter „Slot 1 … n", „+" fügt einen weiteren hinzu, „×" nimmt ihn aus der
  Szene), dann Quelle, **Ebene (z)** (höhere Zahl liegt weiter vorn) und die
  Positionen **Start → Halten → Ende** sowie optional **Fokus** (Ziel, wenn
  das PIP angeklickt wird; ohne Angabe 94 % des Bildes, mittig). Ziehen auf
  der Fläche verschiebt, das Quadrat unten rechts skaliert. **Drehung und
  Trapez** gibt es in den **2D-Slots** (die ersten `OMP_PIP_2D_SLOTS`
  Slots, Standard 2): dort lassen sich die vier Eckkreise einzeln ziehen
  (Trapez/Perspektive), und das Feld „Drehung" dreht das Viereck um seine
  Mitte; „Ecken zurücksetzen" macht daraus wieder ein gerades Rechteck. Die
  übrigen Slots können nur gerade Rechtecke (beim Speichern wird dann der
  umschließende Rahmen genommen). Ein 2D-Slot rechnet jedes Bild auf
  Vollbildgröße (rund 3 ms je 360p-Bild, ab 1080p in halber Auflösung) — nur
  so viele 2D-Slots einstellen wie gebraucht (0 = nur Rechtecke). Die
  Koordinaten gelten in der **echten Mischer-Auflösung**.
  **PGM-Monitor und Klick-Fokus:** die Taste „PGM-Monitor" (Gruppe
  „Monitor") blendet ein kleines Programmbild der Ebene ein (Option
  `OMP_ME_PGM_MONITOR=0` schaltet es ab; es wird nur gerechnet, solange jemand
  zuschaut). Der Monitor läuft mit der **Bildrate des Mischerausgangs**
  (25 Bilder/s): der Node codiert jedes neue Ausgangsbild genau einmal, das
  Panel holt es im 40-ms-Takt ab (bis zu vier Abrufe gleichzeitig; überholte
  Antworten werden verworfen). Gemessen am Wegwerf-Mischer: etwa 23 verschiedene
  Bilder/s am Node, im Browser rund 19 Bildwechsel/s — begrenzt durch die
  Antwortzeit des Abrufs über den Orchestrator (vorher 5 bzw. 4 Bilder/s); der
  Mehraufwand beträgt etwa 7 % eines Prozessorkerns und nur bei geöffnetem
  Monitor. Ein **Klick auf ein PIP** im Bild fährt es auf seine
  Fokusposition (z. B. fast Vollbild, ganz nach vorn); ein **erneuter Klick**
  fährt es zurück an die Haltposition. Mit der Maus über dem Bild
  hebt sich das PIP unter dem Zeiger gelb hervor (bei mehreren
  übereinanderliegenden gilt das oberste); ein Klick ins Leere ändert
  nichts. Den Treffer rechnet der Node (Methode `pip.clickAt`), der Fokus
  gilt daher für alle Bediener und das Stream Deck gleich. Am **Stream
  Deck** gibt es für jedes eingeschaltete PIP eine Taste „PIP n / Fokus".
  Wird eine andere PIP-Szene gewählt oder PIP ausgeschaltet, endet der
  Fokus.
  **DSK und Grafik je PIP-Szene:** Im Szenen-Editor lassen sich zusätzlich
  die **DSK-Quelle** (per Name, bleibt über Neustarts gültig; „aus" schaltet
  den Keyer mit der Szene ab) und eine **Grafik-Ebene** (Grafik-Node, Vorlage,
  Ebene) hinterlegen. Beim Anwenden blendet der Mischer die Grafik zuerst ein
  und lässt der Seite 700 ms Vorlauf (`OMP_SCENE_GRAPHIC_PREROLL_MS`; entfällt,
  wenn die Grafik schon steht), dann starten die PIP-Fahrten. Beim Ausschalten
  bleibt die Grafik bis zum Ende der Ausfahrt (Verzögerung + Ausfahrtzeit) auf
  Sendung, ihre Rahmen fahren mit hinaus, danach wird sie ausgeblendet. Einen
  Bereich „Presets" mit Momentaufnahmen gibt es im Bildmischer nicht mehr.

  **Quellennamen und Vorschau:** Im Dialog „Quellen & DSK" gibt **✎** einer
  angehefteten Quelle einen eigenen Namen (bis 40 Zeichen); er steht auf den
  Tasten, in PiP-Auswahl und Stream Deck. **↺** stellt den Originalnamen wieder
  her. Die Namen hängen am Namen der Quelle, überstehen also deren Neustart, und
  werden mit dem Mischerzustand (Workflow Stopp/Start, Momentaufnahme)
  gesichert. Automationen erkennen Quellen weiter am Originalnamen. Freezes
  werden in diesem Dialog mit Vorschaubild gezeigt.

  **Monitore und PIP-Editor:** Die Monitore stehen über den Quellentasten. Links
  daneben lässt sich mit „PST-Monitor“ das Bild der gewählten PST-Quelle
  einblenden (Rahmen grün, PGM rot). Er zeigt die Quelle selbst, ohne DSK und
  PIP. Der Dialog für PIP-Szenen ist zweispaltig: links die Zeichenfläche, rechts
  Name, Slot, Quelle, Fahrtpunkte, DSK und Grafik.
- **Grafik** — Vorlage auswählen (Suchfeld + Dropdown), Formularfelder
  befüllen, „▶ Ein"/„■ Aus" schaltet die Grafik auf Sendung (im
  Screenshot bereits aktiv: „On Air: Hello Lower Third").
- **Kamera 1** / **Kamera 2** — beide zeigen hier bewusst „UI-Bundle …
  konnte nicht geladen werden": nicht jeder Node-Typ bringt eine eigene
  Bedienoberfläche mit (`omp-source` hat keine, außer den generischen
  Parametern nichts zu bedienen) — die Konsole meldet das ehrlich statt
  eine leere Kachel ohne Erklärung zu zeigen. Welche Quelle welches
  Testmuster zeigt, stellt man über deren `pattern`-Parameter im
  Flow-Editor ein (Parameter-Panel bei Doppelklick auf die Kachel).
- **Programmvorschau** — zeigt das tatsächliche PGM-Ausgangsbild des
  Bildmischers als Live-Vorschau.

Läuft mehr als ein Host (Abschnitt 8), zeigt die Titelleiste jeder
Kachel zusätzlich ein kleines Host-Label (z. B. „Studio 2 (Remote)")
— welcher Host eine Rolle gerade ausführt, ist damit auch im
Regieplatz sichtbar, nicht nur im Flow Editor (Abschnitt 2.5). Der
Screenshot oben stammt aus einem Single-Host-Setup und zeigt deshalb
kein Host-Label.

Jede Kachel verhält sich wie ein echtes Fenster: Titelleiste zum
Verschieben (Ziehen), ein Anfasser unten rechts zum Skalieren, sowie in
der Titelleiste zwei Knöpfe zum **Minimieren** (die Kachel verschwindet und
liegt als Chip in der **Taskleiste** am unteren Rand der Konsole — Klick
auf den Chip stellt sie wieder her; die Leiste lässt rechts Platz für
Abmelden/Sprache) und **Maximieren** (füllt den
gesamten sichtbaren Konsolenbereich; Maximieren einer anderen Kachel
stellt die vorherige automatisch wieder her, es ist stets höchstens eine
Kachel gleichzeitig maximiert). Ein Klick auf eine Kachel holt sie vor
alle anderen. In einem eigenen **Knopfstreifen** oberhalb der Kacheln (er
überdeckt keine Fensterknöpfe) sorgt **„⊞ Alle anordnen"** dafür, dass alle
Kacheln wieder in einem übersichtlichen Raster erscheinen und
minimierte Kacheln dabei wieder aufklappen; daneben öffnet **„Stream Deck"**
das Stream-Deck-Panel (Abschnitt 10g). Position, Größe,
Minimiert-Zustand und Reihenfolge werden pro Regieplatz im Browser
gespeichert und bleiben über einen Seiten-Reload hinweg erhalten —
passend zu einem fest installierten Regieplatz-Bildschirm, an dem stets
derselbe Browser läuft (maximiert startet dagegen nie automatisch wieder
— das ist eine vorübergehende Fokus-Aktion, keine dauerhafte
Layout-Entscheidung).

### 9.0 Eigener Browser-Tab, neue Quellen

**Fenster im eigenen Tab (⧉):** Jede Kachel lässt sich über ⧉ in der
Titelleiste als eigener Browser-Tab öffnen, z. B. für einen zweiten
Bildschirm. Beim Bildmischer öffnet **„PVW/PGM“** einen Tab, der nur den
PST- und den PGM-Monitor zeigt. Oben links führt **„← Arbeitsplatz“** bzw.
„← Workflow wechseln“ zurück, sofern es ein Ziel gibt.

**Neue Quellen im Workflow:** Ein im geöffneten, laufenden Workflow
gestarteter Dienst gehört zu diesem Workflow; der Automatic Multiviewer
zeigt seine Bilder von selbst. Der Audiomischer legt für jede neue Quelle
mit Bild und Ton einen **stummgeschalteten** Kanal an (Schalter
„Auto-Kanäle“ in der Kopfzeile). Ein entfernter Kanal kommt nicht wieder.
Reine Tonquellen legt man weiter mit „+ Kanal“ an.
Laufen mehrere Sender in einem Workflow (Rollen `<Sender>-audio`, `<Sender>-player-1` …),
bekommt jeder Tonmischer die Quellen der anderen Sender nicht.
Jeder neu angelegte Kanal hat den **Fader geschlossen** (−∞) und ist erst zu hören,
wenn man ihn aufzieht. Ausnahmen: die offen vorgesehenen Ton-Quellen einer
Workflow-Vorlage (z. B. der Segue-Player am Moderationsplatz) und die Kanäle, die die
Playout-Automation anlegt — dort schaltet allein das Tally. Der Bildmischer zeigt die
Videoquellen des eigenen Workflows ohne Anheften („Workflow-Quellen
automatisch“; abgeschaltet gilt wieder nur die angeheftete Auswahl).

**Regieplatz-Anordnung:** Beim ersten Aufruf und mit „⊞ Alle anordnen“
füllen die Fenster den Bildschirm: Bilder oben, Bild- und Tonmischer unten,
Werkzeuge in einer Spalte rechts; Dienste ohne Oberfläche liegen in der
Taskleiste. **„Anpassen“** (Standard an) verkleinert zu große Inhalte, bis
sie ins Fenster passen. **„Einrasten“** (Standard aus) lässt Fenster beim
Verschieben und Größenändern aneinander und am Rand einrasten.

**Vorschau (👁):** Nodes mit Vorschaubild (z. B. Quelle) zeigen es in der
Kachel nur auf Wunsch — der Schalter 👁 in der Titelleiste blendet die
Live-Vorschau ein oder aus (Standard: aus, wird je Kachel gespeichert).
Nodes ohne eigene Bedienoberfläche (z. B. Quelle) zeigen den Hinweis
„Dieser Node hat keine eigene Bedienoberfläche."

**Layouts speichern:** Im Knopfstreifen speichert **💾** die aktuelle
Fensteranordnung (Position, Größe, offen/minimiert, Vorschau) unter einem
Namen; das Auswahlfeld **„Layouts …"** wendet ein gespeichertes Layout an,
**🗑** löscht eines (Namensabfrage). Layouts gelten je Benutzer und
Workflow und liegen im Browser (nicht auf dem Server).

Ohne eine zugewiesene Playout-Automation-Rolle steuert ein Operator rein
manuell (Cut/Auto, Kreuzschiene, DSK/PIP) statt über eine Playlist —
passend für einen reinen Live-Schaltplatz ohne Bandmaterial; ist eine
`omp-playout-automation`-Rolle Teil des Workflows und dem Operator
zugewiesen, erscheint zusätzlich deren Playlist-Oberfläche als eigene
Kachel.

### 9.1 Workflow wechseln (Home-Button)

Ist ein Operator mehreren Workflows zugewiesen, zeigt das
Nutzer-Widget unten rechts (neben „Abmelden") zusätzlich einen
**„🏠 Workflow wechseln"**-Button, solange man sich innerhalb einer
einzelnen Konsole befindet — ein Klick führt zurück zur Kachel-Auswahl
von oben, ohne sich neu anmelden zu müssen. Bewusst „Workflow" statt
„Regieplatz" im Button: das trifft auch dann, wenn ein zugewiesener
Workflow kein klassischer Live-Schaltplatz ist.

![Konsole mit "🏠 Workflow wechseln"-Button im Nutzer-Widget unten rechts](screenshots/regieplatz-wechseln.png)

Der Button erscheint gezielt nur dort, wo es tatsächlich etwas zum
Zurückspringen gibt: ein Operator mit nur einem zugewiesenen Workflow
bekommt ihn nicht (es gäbe keine Kachel-Auswahl, zu der man wechseln
könnte), ein Nutzer mit Konfigurations-/Admin-Recht ebenfalls nicht (er
arbeitet im Flow Editor, nicht auf einem Regieplatz).

## 10. Messgerät (Scope)

Der Node-Typ **Messgerät (Scope)** (`omp-scope`) ist ein passives
Messgerät: er hängt sich an einen Video- und/oder einen Audio-Flow, ohne
selbst etwas zu senden. Sie starten ihn wie jeden anderen Node aus dem
Katalog und ziehen im Flow Editor eine Verbindung von der Quelle auf
seinen Video-, Audio- bzw. ANC-/SCTE-Eingang — die drei Eingänge sind
unabhängig, einer allein reicht. Ein Klick auf die Kachel öffnet das
Messpanel.

**Aufbau des Panels (Tabs):** *Übersicht* (Quellen mit Status, Alarme für
Schwarzbild/Standbild/Stille, Kurzurteile zu Lipsync, Lautheit, ANC und SCTE —
ein Klick auf eine Karte springt in den passenden Tab), *Video* (Waveform und
Vektorskop), *Audio* (Pegel und EBU-R-128-Lautheit), *Timing* (Lipsync und
MXL-Transport), *Flow* (Deklaration des Schreibers, gemessene Werte), *ANC*
(alle Pakettypen) und *SCTE* (Marker). Ein roter oder gelber Punkt am Tab zeigt
einen Alarm bzw. Fehler, auch wenn ein anderer Tab offen ist. Fehlt eine
Verbindung, steht im Tab ein Hinweis, was zu verbinden ist. Der zuletzt offene
Tab wird gemerkt; das Messbild wird nur geholt, solange der Tab *Video* offen ist.

**ANC und SCTE:** Der Eingang „ANC / SCTE“ nimmt einen MXL-Daten-Flow
(`video/smpte291`), z. B. den Text- oder CEA-608-Ausgang des Auto-Untertitel-
Nodes oder den SCTE-104-Ausgang des SCTE-Nodes. Der Tab *ANC* listet **jeden**
Pakettyp (DID/SDID) mit Name und Norm, Anzahl, Rate, Zeile/Offset,
Nutzdatenlänge sowie Paritäts-, Prüfsummen- und Folgefehlern; ein Klick auf eine
Zeile zeigt die letzten Nutzdaten, bei bekannten Typen entschlüsselt
(CEA-708-CDP mit Kopf, Prüfsumme und Untertiteltext, AFD, OMP-Text), bei
unbekannten als Rohdaten. Fehlerhafte Pakete und Strukturfehler werden gezählt
und aufgelistet, statt den Rest zu verwerfen. Der Tab *SCTE* zeigt den
Ablauf: **SCTE 104** aus ANC (über mehrere Pakete zusammengesetzt, Duplikate
gekennzeichnet, jede Operation entschlüsselt: Splice mit Typ, Event-ID,
Pre-Roll, Dauer und Auto-Return, Time-Signal, Segmentierungsdescriptor mit UPID
und Typ) und **SCTE 35** (`splice_info_section` mit CRC-Prüfung, `splice_insert`,
`time_signal`, Descriptoren). SCTE-35-Abschnitte kommen aus einem UDP-Eingang
(Option *SCTE-35-Eingang (UDP)*, z. B. die UDP-Ausgabe des SCTE-Nodes) oder
werden im Tab von Hand als Hex oder Base64 eingegeben. Ältere Einträge sind
eingeklappt und zeigen eine Kurzzeile; ein Filter trennt SCTE 104 und 35.
*Grenzen:* Der Decoder ist nur gegen selbst erzeugte Nachrichten geprüft, nicht
gegen Aufzeichnungen fremder Geräte; Zeitcode-Pakete (ATC) und die Details von
SCTE-104-Spezialoperationen erscheinen als Rohdaten; verschlüsseltes SCTE 35
wird erkannt, aber nicht entschlüsselt.

![Messgerät: Waveform/Vektorskop, A/V-Timing (Lipsync) und die Signalüberwachung](screenshots/scope-messgeraet.png)

Von oben nach unten:

- **Messbild** — Luma-Waveform (links) und Cb/Cr-Vektorskop (rechts).
- **A/V-Timing (Lipsync)** — der Versatz zwischen Bild und Ton in
  Millisekunden und in Bildern, **am Inhalt gemessen**: *Versatz am Inhalt
  messen* wertet 10 s lang Weißbild und Tonimpuls aus (die Quelle muss Marker
  senden). Der grüne Bereich der Skala ist das nach **EBU R 37** zulässige
  Fenster: der Ton darf dem Bild höchstens 40 ms vorauseilen und höchstens
  60 ms nachhinken. Ein positiver Wert heißt „Ton eilt vor", ein negativer
  „Ton hinkt nach". Der Wert verfällt, sobald andere Flows verbunden werden.
  Die Zeile *Transportversatz* darunter zeigt, wie viel später das Bild
  bereitsteht als der Ton; das ist eine Laufzeit und kein Lipsync-Fehler,
  weil Empfänger nach Zeitstempeln ausrichten können.
- **Signalüberwachung** — Schwarzbild, Standbild und Stille. Alle drei
  schlagen erst an, wenn der Zustand ununterbrochen anhält (1 s bzw.
  2 s); ein einzelnes schwarzes Bild zwischen zwei Schnitten ist kein
  Alarm. Die Kachel zeigt zusätzlich, seit wann der Zustand anliegt.
- **Gamut (EBU R 103 v3.0)** — meldet, wenn R, G, B oder Y auf mehr als 1 %
  der Bildfläche außerhalb des bevorzugten Bereichs liegen (8 Bit: 5 bis 246;
  bei 10 Bit entsprechend 20 bis 984). Gemessen wird nach der Norm mit dem
  dort vorgeschriebenen Vorfilter; die YCbCr→RGB-Umrechnung richtet sich nach
  dem Farbraum der Flow-Deklaration (BT.601/709/2020). Der Alarm hält 1 s
  (OMP-Wert, die Norm nennt keine Dauer). Der Chip zeigt die betroffene Fläche
  mit Anteil Spitzen (↑) und Tiefen (↓). **Grenzen:** gemessen wird auf dem
  herunterskalierten Analysebild, der Flächenanteil ist daher eine Näherung;
  der Scope korrigiert nichts (R 103 rät vom automatischen Begrenzen ab).
  Messwerte: `videoGamutAlarm`, `videoGamutSeconds`, `videoGamutAreaPercent`,
  `videoGamutHighPercent`, `videoGamutLowPercent`.
- **Audio-Pegel und Lautheit** — Peak/RMS sowie EBU R 128
  (Momentary/Short-term/Integrated/Range), True Peak in dBTP nach
  ITU-R BS.1770 und eine Ampel, ob das Programm die R-128-Vorgaben
  einhält (−23 ±0,5 LUFS, True Peak höchstens −1 dBTP).

- **Zielprofil, Messfenster und Verlauf (Tab *Audio*)** — Das **Zielprofil** wählt Ziel, Toleranz und True-Peak-Grenze: *EBU R 128* (−23 ±0,5 LUFS, ≤ −1 dBTP), *EBU R 128 (Live)* (±1,0 LU), *ATSC A/85* (−24 ±2 LUFS, ≤ −2 dBTP) und *ARIB TR-B32* (−24 ±1 LUFS, ≤ −1 dBTP). Die Werte sind die Zielwerte der jeweiligen Norm; vor einer Abnahme gegen die gültige Fassung prüfen, die Plattform behauptet keine Konformität. *Messfenster neu starten* beginnt Integrated, Range und True Peak von vorn und löscht den Verlauf; *Pause* friert die Messung ein (ein Programmstück endet, ohne dass die Pausenmusik den Mittelwert verschiebt), *Weiter* setzt fort. **Während der Pause ruhen auch die Alarme für Lautheit, Stille und Übersteuerung.** Eine neue Verbindung beginnt ein neues Fenster; das Profil bleibt. Die Kurve zeigt Momentary (blau), Short-term (orange) und Integrated (grün) über die Messzeit (je Sekunde ein Punkt, höchstens eine Stunde) mit dem Zielband; *Verlauf als CSV* lädt die Werte (`time_s;momentary_lufs;shortterm_lufs;integrated_lufs`). Parameter: `loudnessProfile`, `loudnessWindowState`, `loudnessElapsedSeconds`; Methoden `loudness.reset`, `loudness.pause`, `loudness.resume`. Die Kanalgewichtung (Mehrkanal) übernimmt die Messbibliothek `ebur128` mit ihrer Standardbelegung; sie ist hier nicht gegen Referenzmaterial geprüft.

![Messgerät: MXL-Transportmessung und die Flow-Deklaration des Schreibers](screenshots/scope-mxl-timing.png)

- **MXL-Transport** — je Flow die gemessene Latenz (aktuell, Mittel,
  Min/Max), der Jitter als Spitze-zu-Spitze-Schwankung dieser Latenz,
  die gemessene Kadenz gegen den Sollwert sowie Zähler für ausgelassene
  Grains und für Neuaufsetzer des Lesers. **Ein negativer Latenzwert ist
  kein Anzeigefehler:** er bedeutet, dass die Quelle ihre Grains mit
  einem Zeitstempel in der Zukunft versieht.
- **MXL-Flow** — was der Schreiber über seinen Flow *deklariert*
  (Media-Type, Rate, Bittiefe, Farbraum, Abtastraster, Grain-Größe,
  Datenrate, NMOS-Grouphint). Bewusst getrennt von den gemessenen
  Werten darunter: erst der Vergleich beider deckt einen falsch
  deklarierten Flow auf.
- **Gemessene Werte** — Quelle, Auflösung, Soll- und Ist-Bildrate,
  mittleres Luma, Bilddifferenz, Abtastrate, Kanalzahl.

Schlägt die Signalüberwachung an, färbt sich die betroffene Kachel rot
und nennt die Dauer:

![Messgerät: Schwarzbild- und Standbild-Alarm nach Ablauf der Haltezeit](screenshots/scope-qc-alarme.png)

### Überwachung mit Alarmen (Profile)

Im Überwachungsbetrieb meldet das Messgerät Signalfehler als **Alarm bei Eintritt** und **Entwarnung bei Ende**. Es prüft Schwarzbild, Standbild, Stille, Übersteuerung (Clipping), zu hohe Lautheit, Phasenfehler, Mono-Ausfall (ein Kanal still), Signalverlust und Abweichung vom erwarteten Format. Die Grenzwerte sind **OMP-Voreinstellungen**, keine Normwerte; sie stehen in Profilen und sind zur Laufzeit änderbar:

| Parameter | Bedeutung |
|---|---|
| `qc.profile` | `standard`, `strict` (kürzere Haltezeiten) oder `off`; ein Wechsel verwirft eigene Abweichungen |
| `qc.<Prüfung>.enabled` / `.threshold` / `.holdSeconds` / `.severity` | je Prüfung ein-/ausschalten, Schwelle, Haltezeit, Schweregrad |
| `qc.expectedFormat` | erwartetes Format als JSON, z. B. `{"video":{"width":1920,"height":1080,"rate":"25/1"}}` |
| `qc.line` | Name der Leitung im Alarmtext |
| `qc.status` | Zustand aller Prüfungen (aktiv, angepasst, Dauer) |

Ein Ereignis kürzer als die Haltezeit löst keinen Alarm aus; die Entwarnung kommt erst nach zwei Sekunden Ruhe, damit Flackern keine Alarmflut macht. Die Alarme erscheinen als Alarmarten `signal-black`, `signal-freeze` usw. in der Gruppe „signal“ und lassen sich wie alle Alarme an Empfänger leiten.

**Latenz und A/V-Versatz messen (Prüfsignale).** Die Quelle (`omp-source`) hat zwei Schalter in ihrem Bedienpanel:

- **testSignalTimestamp** schreibt die Erzeugungszeit als Streifen in die obersten Bildzeilen. Jedes Messgerät, dessen
  Bild diesen Streifen trägt (auch hinter Mischer, Scaler oder Videokompression, solange der Streifen oben, über die
  volle Breite und unverdeckt bleibt), zeigt im Tab *Timing* **Latenz (Zeitstempel im Bild)** mit Mittelwert und
  Maximum der letzten 50 Bilder (Parameter `testSignalLatencyMs`, `testSignalLatencyMaxMs`). Dasselbe gilt für das Bild
  einer Handy- oder Remote-Kamera, wenn dort „Latenz messen“ angehakt ist.
- **testSignalAvMarker** setzt je Sekunde ein weißes Bild und gleichzeitig einen Tonimpuls (Ton sonst unverändert nach
  dem Ausschalten). Damit misst der Normalizer-Node den A/V-Versatz am Inhalt (`avsync.measure`).
- **Prüfton** (zur Laufzeit, auch ohne Prüfsignale): `toneWave` (Sinus, Rechteck, Sägezahn, Dreieck, weißes oder rosa
  Rauschen, Ticks, Stille), `toneFreq` (20 bis 20000 Hz) und `toneVolume` (0 bis 1, Vorgabe 0,3). So lassen sich zwei
  Quellen am Ton unterscheiden. Bei mehr als zwei Kanälen gilt `toneFreq` für Kanal 1, Kanal k bekommt k-mal die
  Frequenz (Vorgabe 220 Hz). Der A/V-Marker schaltet den Ton, solange er an ist, auf Ticks; danach gilt wieder `toneWave`.

**Verzögerung bis in den Browser.** Auf der Zuschauerseite des WebRTC-Gateways (Monitor) „Latenz messen“ anhaken und starten; die Quelle braucht **testSignalTimestamp**. Die Seite zeigt die Gesamtzeit und darunter die Aufteilung: **bis Encoder** (Quelle → MXL → Gateway samt Wandlung), **Encoder** und **Netz, Puffer, Dekoder, Anzeige** (der Rest). Der Rest ist aus zwei Mittelwerten errechnet, also ein Richtwert. Messen mehrere Zuschauer zugleich, mitteln die beiden Serveranteile über alle.

Gemessen wird mit der Systemuhr: Liegen Quelle und Messgerät auf verschiedenen Rechnern, müssen deren Uhren
synchronisiert sein. Der Handy-Weg enthält Verpackung, Netz und Dekodierung, **nicht** Kamerasensor und Mikrofon, weil
die Seite den Streifen erst nach der Aufnahme einzeichnet.

**Versatz am Inhalt und Bildqualität (Scope, Tab *Timing*).**

- **Versatz am Inhalt messen** misst 10 s lang Weißbild und Tonimpuls in den verbundenen Flows und zeigt den Median
  (positiv = Ton eilt dem Bild voraus). Er braucht Marker im Signal (`testSignalAvMarker` oder die Prüftafel unten). Nur
  dieser Wert wird nach EBU R 37 bewertet.
- Mit Zeitstempel im Bild zählt das Scope **doppelte und fehlende Bilder**.
- `testSignalLevels` an der Quelle legt eine **Pegeltreppe** (6 Stufen: 16, 60, 104, 148, 192, 235) ins Bild; das Scope
  zeigt alle sechs Stufen (`testSignalBlackLevel`, `testSignalLevel2` bis `testSignalLevel5`, `testSignalWhiteLevel`) und
  die größte Abweichung in 8-Bit-Stufen. Beides sind eigene Messungen, keine Normprüfung.
- **Messprotokoll speichern** lädt alle aktuellen Messwerte mit Zeitpunkt als JSON-Datei herunter.

**Grenzen und Messerfahrungen (Stand 15.12.2026, eigene Messungen, keine Normprüfung).**

- **Marker und Zeitstempel nie zusammen einschalten.** `testSignalAvMarker` und `testSignalTimestamp` im selben Bild
  stören sich: der Versatz am Inhalt streute dann um bis zu 160 ms, ohne Zeitstempel war er über 6 bis 10 Messungen
  identisch. Für den A/V-Versatz nur den Marker, für Latenz und fehlende Bilder nur den Zeitstempel verwenden.
- **Auflösung und Wiederholbarkeit:** Der Versatz am Inhalt kommt in Schritten von 10 ms; von Lauf zu Lauf lagen die Werte
  bis etwa 20 ms auseinander. Bekannte Verschiebungen (Tonverzögerung im Tonmischer) wurden auf etwa 10 ms genau
  wiedergegeben.
- **Die Testquelle hat nach jedem Start einen eigenen Versatz** (zwei Quellen lagen direkt am Scope einmal 2 ms, einmal 26 ms
  auseinander). Als Referenz daher immer zuerst direkt messen (Scope unmittelbar an der Quelle) und die Kette dagegen
  vergleichen; absolute Werte nicht als Urteil nach R 37 verwenden.
- **Hinter dem Bildmischer** (Mischerformat 1280×720, Quellen 640×480) wurden Zeitstempel und Pegeltreppe nicht erkannt;
  der Versatz am Inhalt lässt sich dort messen.
- **Mischerkette:** Der Bildmischer verzögerte das Bild in der Messung um 120 ms (3 Bilder bei 25 Hz), der Tonmischer
  den Ton um etwa 60 bis 70 ms, ohne dass der Ton den Rest ausgleicht. Der Versatz der Kette war nach dem Start der
  Mischer **nicht stabil** (er wanderte über Minuten um bis zu 20 ms je Wiederholung; frisch gestartet lagen die Werte
  weit außerhalb des späteren). Vor einem Ausgleich daher die Kette im eingeschwungenen Zustand messen. Die Verzögerung
  eines Tonkanals (`channel.<id>.setDelay`) wirkt im 10-ms-Raster fast 1:1.
- Eine Messung über zwei Rechner (SRT) lieferte 1369 Bilder, keines doppelt, eines fehlend; die Latenz enthielt den
  Uhrenversatz der beiden Rechner (hier etwa 640 ms), solange sie nicht synchronisiert sind.

**Kamera einschließlich Sensor und Mikrofon prüfen (Prüftafel).** Öffnen Sie auf einem **zweiten** Gerät mit Bildschirm
und Lautsprecher die Adresse der Handy-Sendeseite mit `testsignal.html` am Ende und tippen Sie auf *Start*. Der
Bildschirm blitzt und piept zu jeder vollen Sekunde. Filmen Sie ihn bildfüllend mit der Kamera, die an das Gateway
sendet. Das Gateway zeigt `camTestVideoLatencyMs` und `camTestAudioLatencyMs`; für den Bild-Ton-Versatz das Scope an die
Ausgänge des Gateways hängen und **Versatz am Inhalt messen**. Grenzen: Latenz nur unter 1 s eindeutig; Verzögerung von
Bildschirm und Lautsprecher des Prüfgeräts steckt im Wert.

**Handy hochkant.** Das Ergebnis ist immer 16:9. Auf der Sendeseite wählen Sie unter *Hochformat*: Balken (Standard),
unscharfer Rand oder Ausschnitt (oben und unten abgeschnitten). Auch Sender ohne diese Seite bekommen Balken statt eines
verzerrten Bildes.

## 10a. Audiomischer-Konsole

Die Konsole des Audiomischers zeigt Kanäle als **Kanalzüge** (Name, Pegel,
Pan, Mute, Fader, Solo) und oben die wichtigsten Details des gewählten Kanals;
alle weiteren liegen unter **Mehr…** (Tabs IN, EQ, COMP, GATE, DELAY, PAN, AUX,
AUTOMIX, DUCK, AUTOMATION). Alles, was nicht an einen Kanal gebunden ist, liegt
im Dialog **Global** der Kopfleiste.

Knackst der Ton auf einem stark belasteten Rechner, kommen Tonblöcke zu spät an:
Last senken oder die Wartezeit des Mischers erhöhen (Instanz-Option
`OMP_AUDIO_MIX_LATENCY_MS`, Vorgabe 40).

### Aufbau der Oberfläche

Die Oberfläche ist wie ein Hardware-Pult aufgebaut: Kopfzeile, Details des
gewählten Kanals, darunter die Kanalzüge.

![Audiomischer Konsole 2: Detailansicht des gewählten Kanals über den Kanalzügen](screenshots/audiomischer-konsole2.png)

- **Oben** die Details des gewählten Kanals (Namensfahne anklicken oder ◀ ▶):
  Input (Quelle, Ø, PFL, Eingangsverstärkung mit **Einpegeln**), Pegelautomatik, Dynamik (GATE/COMP mit Drehreglern und
  Gain-Reduction-Anzeige), **EQ-Graph** (Punkte ziehen: waagerecht Frequenz,
  senkrecht Gain, Mausrad = Güte; Hochpass „H“ ebenfalls ziehbar; darunter Felder
  für F/G/Q) sowie Aux/N-1-Sends (Ein/Aus, Pegel) und Programm-/Gruppen-Routing.
- **Unten** die Kanalzüge: Pan-Drehregler, MUTE, Gain- und Peak-Anzeige, vertikaler
  Fader mit Pegelbalken (Doppelklick = 0 dB), Nummer mit On-Air-Punkt, SOLO;
  rechts Gruppen, Ausgangs-Busse und Master. Drehregler und Zahlenfelder:
  senkrecht ziehen, Shift = fein, Mausrad, Doppelklick = Standardwert.
- **Kompakt** blendet die Detailansicht sowie Pan, Peak und Statuszeile aus:

  ![Konsole 2 im Kompaktmodus](screenshots/audiomischer-konsole2-kompakt.png)

- **Gewählter Kanal:** dicker cyanfarbener Rahmen, weiße Namensfahne.
- **Kurven** (Kopfzeile, merkt sich der Browser) zeigt in jedem Kanalzug eine
  Mini-Ansicht von EQ-Frequenzgang und Dynamik-Kennlinie (Gate + Kompressor,
  grau = ausgeschaltet). Antippen wählt den Kanal.

  ![Konsole 2 mit eingeschalteten Kurven: je Kanalzug Mini-EQ und Mini-Dynamikkennlinie](screenshots/audiomischer-konsole2-kurven.png)

- **AFV-Taste** im Zug (nur bei Kanälen mit „Ton folgt Bild“): orange = aktiv.
  Ausgeschaltet bleibt der Kanal offen mit seinem Fader, die Zuordnung bleibt
  erhalten; beim Einschalten folgt er sofort wieder dem Bild.

- **Mehr…** (oder Doppelklick auf die Namensfahne) öffnet das Center
  Control mit den selteneren Einstellungen (Delay, Pan, AutoMix, Ducking,
  Automation, Quelle, Reihenfolge).

Der **Bildmischer** (Video Mixer M/E) zeigt **nur noch diese Optik** (die klassische
Ansicht und der Umschalter sind entfernt): PGM rot, PST grün, CUT/AUTO farbig,
flache, eckige Tasten ohne Glanz und Leuchtschein; Bedienung und Kommandos bleiben gleich.

![Bildmischer in der Konsole-2-Optik](screenshots/videomixer-konsole2.png)

![Bildmischer mit Vorschaubildern neben dem Grafik-Node: PST- und PGM-Monitor, PIP-Szene, DSK mit Grafik, NÄCHSTER ÜBERGANG und Muster direkt](screenshots/bildmischer-grafik-vorschau.png)

- **On-Air-Punkt** an der Kanalnummer: wirklich hörbar im Programm (nicht stumm,
  auf Programm geroutet, nicht weggeregelt) — nicht bloß „nicht stumm“.
- **Statuszeile**: **AUTO −x** = Absenkung in dB durch AutoMix, **DUCK** =
  Ducking greift, **MAN** = Automation wirkt nicht auf diesen Kanal. Der eigene
  Fader bleibt davon getrennt und wird nie von der Automation überschrieben.
- **Fader**: ziehen, Doppelklick = 0 dB, Tastatur Pfeile/Bild/Pos1.
- **Tastatur**: Pfeile wechseln den Kanal, M = Mute, S = Solo, Esc schließt.
- **Gruppen-Busse**: Unter AUX → „Busse verwalten“ legt **+ Gruppen-Bus** einen
  eigenen Ausgangsbus an: Gruppenname (z. B. `pt`, `ad`) und Layout
  (mono, stereo, 5.1, 7.1 oder custom mit 1–16 Kanälen) sind frei wählbar. Jeder Bus ist ein eigener
  MXL-Audio-Sender mit der passenden Kanalzahl und den Tags `role.<Gruppe>` /
  `layout.<Layout>` (im Audio-Monitor als Quelle wählbar). Stereo-Kanäle werden
  per Send auf den Bus abgebildet (Mono: Mischung, 5.1/7.1 und custom: L/R auf Kanal 1/2, der Rest bleibt still). **Aus
  Ausgabeprofil** übernimmt die Gruppen der Audio-Regeln als Vorlage (Layouts
  Dolby E wird übersprungen) — nie automatisch. Je Gruppe nur ein
  Bus; ein einmal gebauter Slot behält seine Kanalzahl.
- **Quellen-Streifen → Gruppen-Bus (Tag-Zuordnung)**: Hat ein Kanal die Erwartung
  `role.<Gruppe>` (Routing), speist er den Gruppen-Bus dieser Gruppe automatisch
  (Post-Fader, 0 dB; ein ausdrücklich gesetzter Send hat Vorrang). Liefert die Quelle
  mehr als 2 Kanäle (z. B. ein 5.1-Gruppen-Sender eines Players) und hat der Bus
  dieselbe Kanalzahl, läuft das Signal **nativ** (alle Kanäle, unverändert) auf den
  Bus; Fader, Mute, AFV und AutoMix wirken auf alle Kanäle. Der Kanalzug selbst
  (Pegel, EQ, Programm) arbeitet weiter in Stereo (Mehrkanal wird heruntergemischt).
  Die Regel-Engine (Ersatzspur, Up-/Downmix) bleibt in den Playern.
- **Audio folgt Video (Tor)**: Ein Kanal mit Folge-Modus Cut/Crossfade öffnet und schließt
  sein Tor, wenn seine Videoquelle ins Programm geht bzw. verschwindet. Ohne festes Ziel ist
  das Ziel automatisch die Node der gewählten Audioquelle. Das Tor ist eine eigene Stufe im
  Audio-Thread: Rampe sample-genau und linear (Crossfade 500 ms, Cut hart), unabhängig von
  Fader, Mute, AutoMix; Kanäle im Manual-Override bleiben unberührt. Es wirkt auf Programm
  und auf Post-Fader-Sends (Gruppen-Busse, auch Mehrkanal), nicht auf PFL und Pre-Sends.
  Die Methode `setVideoContext` löst dasselbe aus wie eine Tally-Meldung (Probe/Notfall).
- **AUX**: Aux- und N-1-Busse (max. 10) anlegen; N-1 enthält alle Kanäle außer
  dem ausgeschlossenen — dessen Signal ist technisch nicht enthalten. Sends
  Pre- oder Post-Fader.
- **Global** (Kopfleiste, unabhängig vom gewählten Kanal): Reiter **Szenen**
  (speichern, abrufen, umbenennen ✎, aktualisieren, löschen, Auslöser „Videoquelle → Szene“, Presets des
  ganzen Mixers), **Ducking** (alle Regeln), **Video → Audio** (freie Zuordnungen) und **Ton folgt Bild**.
  Im Center Control bleibt bei DUCK nur der Kanalbezug (duckbar, Live-Wert, „als Auslöser“).
- **Kopfzeile**: Szenen, **+ Kanal**, **Ausgabegruppen** (legt je Ausgabegruppe
  der Audio-Regeln einen Kanal mit Zuordnung an), **Ausgänge**, **AFV**,
  **Global**, **Kurven**, **Kompakt**, **Mehr…** und der Limiter (Ein/Aus,
  Schwelle, Verhältnis, Aufholverstärkung).
- **Ausgänge**: Gruppen-Busse, Aux und N-1 stehen als eigene Züge rechts neben den
  Kanälen (Fader, Mute, Pegel), ganz rechts der Master.
- **Routing**: Die Wege des gewählten Kanals (Programm, Gruppen, Aux/N-1) stehen
  in den Details; automatisch per Tag zugeordnete Wege sind gesperrt.
- **Reihenfolge der Kanalzüge ändern**: Kanal wählen und **Alt+◀ / Alt+▶**
  drücken, oder unter **Mehr…** (Reiter IN, Bereich „Reihenfolge“). Die
  Reihenfolge gilt für alle Bediener und steckt in Presets und Szenen-Sicherungen.
- **Neuen Ausgang anlegen**: Kopfzeile **Ausgänge**, Namen eingeben, Vorlage
  wählen (Stereo, 5.1, 7.1, Mono, Eigene Kanalzahl), anlegen. Der Gruppen-Tag
  (`role.<name>`) wird aus dem Namen gebildet.
- **Routing-Matrix**: Der Dialog **Ausgänge** zeigt jeden Kanal gegen „Programm“
  und alle Ausgänge; ein Klick schaltet den Send an/aus, ein Kanal kann beliebig
  viele Ausgänge speisen. Automatisch (per Tag) zugeordnete Zellen sind gesperrt,
  in der Spaltenüberschrift benennt ✎ einen Ausgang um und ✕ entfernt ihn.
- **Surround-Panner (Kap. 32)**: Geht ein Kanal auf einen 5.1- oder 7.1-Ausgang, erscheint neben der
  aktiven Zelle ein **⌖**-Knopf. Er öffnet den Joystick (vorn oben, hinten unten; Doppelklick oder Pos1 =
  vorn Mitte; Pfeiltasten feinfühlig, Umschalt = grob) sowie **Center-Anteil** und **LFE-Pegel**
  (Standard aus). Links/Rechts ist eine Balance des Stereobilds, vorn/hinten verteilt mit konstanter
  Leistung (bei 7.1 auf Rear und Side). Ohne Eingriff bleibt die frühere Abbildung (L→Front links,
  R→Front rechts). Der Panner wirkt nur auf Sends zu Surround-Bussen und wird mit Szenen/Presets gesichert.
- **AFV-Anzeige (Kap. 31.6)**: Folgt ein Kanal dem Bild, zeigt sein Zug
  **AFV●** (Quelle im Programm, Tor offen) bzw. **AFV○** (Tor zu).
- **Ton folgt Bild – einfach (Kap. 46.5)**: Der Knopf **AFV** in der Kopfzeile öffnet
  eine Karte je Videoquelle: „Wenn **Kamera A** im Bild ist, sind offen: …“. Die Kanäle der Quelle
  sind als Schaltflächen aufgeführt (✓ = gehört dazu); ein Klick fügt hinzu oder nimmt weg. **Hart**
  oder **Weich** (Crossfade) gilt für die ganze Karte, der Punkt vor „Wenn“ leuchtet, solange die
  Quelle im Programm des Bildmischers ist. **Automatisch aus den Quellen** ordnet in einem Klick
  jeden Kanal der Videoquelle zu, aus der sein Ton kommt; weitere Quellen kommen über **Videoquelle
  hinzufügen …**. Pegel, Stumm-Variante und Override bleiben unter **Center Control → AUTOMATION →
  Audio folgt Video (AFV)** (eingeklappt) einstellbar. Ein Kanal gehört zu genau einer Karte.
  **Folgt Bildmischer:** Oben im Dialog legst du fest, welchen Bildmischern/Switchern der Tonmischer folgt
  (**Alle** = jeder, wie bisher; sonst nur die angehakten). Angeboten werden die Geber, die schon Tally
  gesendet haben. Jede Karte kann das überschreiben (**wie oben** / **Alle** / bestimmte Geber) — wichtig,
  sobald mehrere Workflows mit eigenen Bildmischern laufen. Die Auswahl wird mit dem Mischer-Zustand
  (Presets) gesichert. Der Filter gilt auch für den gemeinsamen Schaltzeitpunkt (`setVideoContext`/`takeAt`): die Playout-Automation meldet dabei den Bildmischer, den sie bedient, als `giver`; ein nicht gewählter Geber wird ignoriert. Manuelle Aufrufe ohne `giver` (Probe-Knopf, Bediener) werden nie gefiltert.
- **Gemeinsamer Schaltzeitpunkt (`takeAt`, Kap. 31.4/31.5)**: Die Playout-Automation gibt bei jedem
  Take einen absoluten TAI-Zeitpunkt (ns, auf das Bildraster gerundet) an Bildmischer
  (`crosspoint.cut/take/autoTrans`), Tonmischer (`setVideoContext`) und Kanal-Player (`playAt`) weiter.
  Bild schaltet auf genau dem Frame, Ton am Sample; der Kanal-Player gibt das vorgeladene Datei-Item
  (`load` mit `hold`) so frei, dass erstes Bild und erster Ton exakt dort anliegen. `somMs`/`eomMs`
  im `load` begrenzen die Wiedergabe auf Start-/Endmarke. Einstellungen der Automation:
  `OMP_PLAYOUT_TAKE_LEAD_MS` (Vorlauf, Standard 300, 0 = aus; unter 250 ms kommt das erste Bild einer frisch gestarteten Quelle zu spät), `OMP_PLAYOUT_FRAMERATE` (Bildrate des Schaltrasters als `30000/1001`, `29.97`, `59.94` oder ganze Rate; Standard: Format des Workflows, sonst 25 — bei NTSC-Raten bildgenau).

### Einpegeln und Pegelautomatik

![Eingang mit „Einpegeln“ und die Spalte Pegelautomatik](screenshots/audiomischer-pegelautomatik.png)

**Eingang** (INPUT-Bereich, −20 bis +40 dB) gleicht leise oder laute Quellen aus, bevor EQ und Dynamik wirken.
Der Fader bleibt davon unberührt. Frühere Versionen hatten hier den Regler „Trim“, der den Fader bewegte.

**Einpegeln:** Die Person spricht normal, du tippst **EINPEGELN 5 s**. Der Mischer misst und stellt den Eingang so
ein, dass die Sprache bei −23 LUFS liegt (bzw. beim Ziel der Pegelautomatik), höchstens aber bis zu einer Spitze von
−6 dBFS.

- Ist der Kanal **auf Sendung**, wird nichts verstellt: Es erscheint ein Vorschlag, den du mit **Übernehmen** setzt.
- **Rückgängig** stellt den vorherigen Wert wieder her.
- Verstellst du den Eingang während der Messung selbst, bricht sie ab.
- Ohne mindestens 2 s Sprache gibt es kein Ergebnis (Brummen oder Raumgeräusch zählen nicht).

**Pegelautomatik** (eigene Spalte, Standard **AUS**) führt die Lautheit während der Sendung langsam nach.

| Vorlage | Hub nach oben / unten | Tempo anheben / absenken |
|---|---|---|
| Mikrofon | 3 / 3 dB | 1 / 2 dB/s |
| Telefon | 9 / 12 dB | 2 / 4 dB/s |
| Fremd | 6 / 6 dB | 1 / 2 dB/s |

**Ziel**, **max. +** und **max. −** lassen sich einzeln verstellen. Darunter stehen die aktuelle Verstärkung und die
gemessene Lautheit. Die Automatik bleibt stehen, solange der Kanal stumm, der Fader zu oder „Ton folgt Bild“
geschlossen ist, in Sprechpausen und mit **HALTEN**. Nimmt der Kanal an einer aktiven AutoMix-Gruppe teil, regelt sie
höchstens ±3 dB. Sie wirkt ohne zusätzliche Verzögerung; Automix und Ducking entscheiden weiter nach dem ungeregelten
Pegel. Für Musik und fertig abgemischte Beiträge ist sie nicht geeignet, und sie sollte nicht zusätzlich zum
Lautheits-Normalizer eines Players laufen.

Alle Werte werden mit dem Mischer gespeichert. Szenen mit Bearbeitung enthalten die Pegelautomatik, die
Eingangsverstärkung aber nie.

### Touch-Pult

![Touch-Pult auf 800×480: sechs Fader mit PFL und EIN, Summe rechts](screenshots/audiomischer-touchpult.png)

Für kleine Touchdisplays (7 bis 10 Zoll) gibt es eine eigene Ansicht des Audiomischers. Sie öffnet sich in der
Bedienansicht über **Touch-Pult** bzw. im Fensterbrett über **TOUCH**, oder direkt über die Adresse
`/console/<Workflow>/<Rolle>?view=desk`. Der Pfeil oben links führt zurück.

- **Fader** bewegen sich von dort aus, wo du sie anfasst; ein Antippen lässt sie stehen. Mehrere Finger bewegen
  mehrere Fader. Ein Doppeltipp auf die dB-Zahl setzt 0 dB. **FEIN** viertelt den Weg.
- **EIN** öffnet den Kanal (hell), **AUS** ist stumm. **PFL** hört vor, **PFL LÖSCHEN** hebt alle auf.
- **Rot** heißt: auf Sendung. Ein Seitenreiter mit rotem Rand hat einen Kanal auf Sendung, der gerade nicht zu sehen ist.
- **SPERRE** friert alle Regler ein (Anzeige läuft weiter); zum Lösen 1 s halten.
- **Seiten:** Ohne Belegung entstehen sie aus den Mischgruppen bzw. der Reihe nach. Mit **✎** legst du Namen und Kanäle
  je Seite fest; erst **Speichern** übernimmt sie, für alle Bediener. Höchstens 12 Seiten zu 16 Kanälen.
- **Kanalblatt:** Ein Tipp auf den Kanalnamen zeigt Eingang, Einpegeln, Pegelautomatik, Pan sowie Gate, Kompressor, EQ
  und AutoMix. Der gewählte Zug bleibt sichtbar.

![Kanalblatt neben dem gewählten Zug](screenshots/audiomischer-touchpult-kanal.png)

**Am Gerät einstellen:** Browser im Kiosk- oder Vollbildmodus starten (oder die Adresse als Startbildschirm-Verknüpfung
ablegen), das automatische Abschalten des Bildschirms am Gerät deaktivieren.

## 10a-2. Externes Tonpult anbinden

![Bedienfeld „Externes Tonpult“ mit Kanälen, Szenen, AES67-Strömen und Zuordnung (Simulator)](screenshots/externes-tonpult.png)

Der Node **Externes Tonpult** verbindet ein Hardware-Pult bzw. einen Audio-DSP-Core mit JSON-Steuerschnittstelle über
WebSocket. Er spiegelt Fader, Ein/Aus, PFL, „auf Sendung“, Szenen und Logik-Ausgänge; **Ton überträgt er nicht** (dafür
je eine Rolle „AES67 Gateway“). **Stand: nur gegen den Simulator geprüft, noch an keinem Gerät.** Vor dem Einsatz im
Sendebetrieb in einer Testumgebung erproben.

**Ohne Gerät ausprobieren:** der Katalogeintrag **Externes Tonpult (Simulator)** verhält sich gleich, hat aber eine
feste, eingebaute Gegenstelle.

1. Node in den Workflow ziehen, im Bedienfeld die **Adresse** (Host[:Port]) eintragen, für `wss` „verschlüsselt“ anhaken,
   **Übernehmen**. Verlangt das Gerät einen Token, muss er vorher als Datei hinterlegt sein
   (`OMP_CONSOLE_LINK_TOKEN_FILE`, durch die Administration).
2. Nach dem Verbinden ist der Node auf **Nur lesen**. Erst **Steuern** erlaubt Fernbedienung; **Szenen laden** und
   **Logik schalten** sind eigene Freigaben. Dafür braucht es das Konfigurationsrecht.
3. Unter **Zuordnung** festlegen, was „auf Sendung“ bedeutet (Faderstart, „Ein und Fader offen“ oder ein Logik-Eintrag wie
   das Rotlicht) und welche Logik-Einträge schaltbar sein sollen; dann **Speichern**.
4. Für Rotlicht und Cough die **Studio-Logik** auf diesen Node richten (Parameter `mixer` = Name des Nodes). MIDI-Pult und
   Stream Deck wählen ihn ebenso wie den Audiomischer.
5. Ton: unter **AES67-Sendeströme** die Modulnummer angeben, **Auslesen**, **SDP kopieren** und der Gateway-Rolle mitgeben.

**Verhalten:** Wer am Pult einen Fader anfasst, gewinnt gegen eine laufende Fernbewegung. Beim Starten eines Workflows
wird nichts ins Pult geschrieben. Ein Kanal gehört zur Quelle, nicht zum Faderplatz: Wechselt die Quelle den Fader, wandert
das Rotlicht mit. Bei Verbindungsverlust zeigt das Bedienfeld „Stand unbekannt“, meldet einen Alarm, und die Studio-Logik
behält den letzten Zustand — ein brennendes Rotlicht bleibt an.

## 10b. Handy-Kamera (WebRTC-Gateway)

> **Ohne Einladungslink (optional):** Die Instanz-Option **Zugang ohne Einladung** (Kamera- und Monitor-Gateway, ab Werk aus; beim Start der Instanz wählen) lässt Verbindungen ohne Token zu. Die Seite ist dann direkt unter der Adresse des Nodes erreichbar; Adresse und QR-Code stehen im Bedienfeld. Achtung: Jeder, der den Node im Netz erreicht, kann dann die Kamera übernehmen bzw. Bild und Ton ansehen. Nur in abgeschlossenen Netzen einschalten.

Mit dem Node **WebRTC-Gateway (Handy-Kamera)** kann ein gewöhnliches Handy
per Browser als Kamera in OMP einspeisen — ohne App-Installation. Der
Node liefert die Sendeseite selbst aus (eigener Port, nicht über den
Orchestrator). Ein zweiter Node-Typ, **WebRTC-Gateway (Monitor)**, schickt
ein beliebiges Bild aus dem Flow Editor als **Retourbild** zurück aufs Handy.

**Einrichten**

1. Instanz „WebRTC-Gateway (Handy-Kamera)“ starten (Flow Editor, Abschnitt 2.1).
2. In der Bedienoberfläche des Nodes eine **Einladung** erzeugen: Das ergibt
   einen Link und einen QR-Code. Ohne gültige Einladung nimmt der Node
   keine Verbindung an; Einladungen lassen sich einzeln widerrufen
   (laufende Verbindung optional gleich trennen). Einladungen (Link, QR-Code, Liste)
   sieht nur, wer den Node bedienen darf.
3. Optional im Feld **Retourbild-Node** einen Monitor-Node wählen: Dann
   enthält derselbe Link/QR-Code auch das Retourbild, und die Quelle wird per
   Drag & Drop im Flow Editor am Monitor-Node ausgewählt.
4. Das Handy öffnet den Link, erlaubt Kamera/Mikrofon und tippt
   **Verbinden**.

**HTTPS:** Handy-Browser erlauben Kamera und Mikrofon nur über HTTPS. Die
Gateway-Nodes starten deshalb zusätzlich einen HTTPS-Port mit einem selbst
signierten Zertifikat (`OMP_HTTPS=1`, im Katalog gesetzt; das Zertifikat liegt
unter `.run/https/` und wird wiederverwendet). Das Feld **Basis-URL** im
Einladungs-Panel ist automatisch auf diese `https://…`-Adresse vorbelegt,
Link und QR-Code zeigen darauf. Das Handy zeigt **einmal** eine
Zertifikatswarnung (bestätigen). Die TCP-Ports der Instanz müssen im LAN
erreichbar sein; bei einem Retourbild nutzt der Link ebenfalls die HTTPS-Adresse
des Monitor-Nodes.

**Die Handy-Seite**

- Im Look der Anmeldeseite (dunkles Navy, Cyan→Violett-Verlauf, Glas-Karte),
  für Hoch- und Querformat ausgelegt.
- **Vorausgewählte Auflösung und Bildrate:** Die Auswahlfelder sind schon auf
  die Werte eingestellt, mit denen das Gateway betrieben wird (Workflow-
  Format bzw. `OMP_WIDTH`, `OMP_HEIGHT`, `OMP_FRAMERATE_NUM/DEN`; ohne
  Angabe 1280×720 bei 25 fps). Der Nutzer kann abweichen, muss es aber nicht.
  Die Vorauswahl wird beim Laden der Seite gesetzt; eine bereits offene Seite
  muss nach geänderten Gateway-Werten neu geladen werden.
- Nach dem Verbinden: Kamerabild (und ggf. Retourbild; Antippen vergrößert),
  Anzeige „Live“, **Verbindung trennen** und ein aufklappbares **Status**-Feld
  mit Verbindungszustand und Latenz. Reißt die Verbindung ab, wechselt der
  Knopf sofort auf **Verbindung wiederherstellen** (ein Tipp verbindet mit
  denselben Einstellungen neu; heilt ein kurzer WLAN-Hänger von selbst, steht
  wieder „Verbindung trennen“). Ist der Einladungslink mit einer Sprechstelle
  gepaart (Intercom, Abschnitt 10c-5), steht unter dem Bild das kompakte
  Intercom-Panel; die Seite passt dann genau in den Bildschirm, das Bild wird
  entsprechend kleiner, und die Seite scrollt nicht.
- **Kamera wechseln:** Hat das Gerät mehr als eine Kamera, steht neben
  „Verbindung trennen“ der Knopf **Kamera wechseln** (vorne/hinten). Die
  Verbindung bleibt bestehen, Ton und Retourbild laufen weiter; beim
  Umschalten steht das Bild kurz. Bei der Quelle „Bildschirm“ fehlt der Knopf.

  ![Handy-Kamera-Seite im Hochformat: Kamerabild oben, darunter das Intercom-Panel mit Kanälen](screenshots/handy-kamera-intercom.png) Die optionale **Latenzmessung**
  blendet einen Zeitstempel-Streifen ins Bild ein.
- **Monitor-Seite (Retourbild einzeln):** Ein Tipp auf das Videobild schaltet
  **Vollbild** um — nur das Video, randlos, ohne Overlays, Badge oder Texte
  (Seitenverhältnis bleibt erhalten, ggf. schwarze Balken). Erneuter Tipp oder
  die Zurück-Geste beendet das Vollbild. Auf Geräten ohne Fullscreen-API
  (z. B. iOS) füllt das Bild die ganze Seite; die Browserleiste kann dort
  sichtbar bleiben.
- Fehler beim Verbinden (Kamera nicht erlaubt, Einladung ungültig, Server
  nicht erreichbar) erscheinen als gut sichtbarer Hinweis im Startbildschirm.

**Feste HTTPS-Ports (Portweiterleitung, z. B. Crostini/ChromeOS):** Im Katalog
ist der HTTPS-Port fest auf **9443** (Handy-Kamera) bzw. **9444** (Handy-Monitor)
gesetzt (`OMP_HTTPS_PORT`). So bleibt eine einmal eingerichtete Weiterleitung
gültig. Ist der Port belegt (zweite Instanz), nimmt der Node einen freien Port
und schreibt das ins Log. Zusätzlich muss der WebRTC-UDP-Port erreichbar sein
(`OMP_WEBRTC_ICE_PORTS`, `OMP_WEBRTC_PUBLIC_IP`).

**Gültigkeit:** Beim Anlegen lässt sich eine Einladung befristen (8 Stunden, 24 Stunden, 7 Tage); abgelaufene Sitzungen
werden beendet. Ohne Auswahl gilt sie bis zum Widerruf. Alle Zuschauer eines Monitor-Gateways teilen sich einen
Video-Encoder (Standard höchstens 8, `OMP_WEBRTC_GATEWAY_MAX_VIEWERS`).

**Tally (ON AIR):** Wird die Kamera von einem Auslöser auf Sendung geschaltet,
zeigt die Handy-Seite einen roten Rahmen mit „ON AIR“ und dem Namen des
Auslösers; das Handy vibriert beim Wechsel. Auslöser sind Bildmischer
(Programm), Switcher (aktiver Eingang) und Nodes mit Receivern, die als
**Tally-Geber** arbeiten (Option „Als Tally-Geber arbeiten“,
`OMP_TALLY_GIVER=1`, derzeit ST-2110-Ausgangs-Gateway): jede darauf
aufgeschaltete Quelle gilt als „auf Sendung“, solange die Verbindung besteht.
An der Kamera lässt sich mit der Option **Tally-Auslöser**
(`OMP_TALLY_SOURCES`, Node-Namen oder -IDs, kommagetrennt) einschränken,
wessen Tally zählt; leer = jeder. Das Tally bleibt an, solange mindestens ein
zugelassener Auslöser „an“ meldet. Die Seite fragt es per `GET /tally`
(mit Einladungstoken) ab; im Flow-Editor färbt dasselbe Ereignis die Kachel.

**CPU-Last und Empfehlung:** Das Gateway dekodiert das Handy-Bild in
Software. Wähle deshalb nach Möglichkeit **1280×720 bei 25–30 fps**;
1080p oder 50/60 fps verdoppeln den Aufwand. Der Viewer rechnet seine
Vorschau nur mit der eingestellten Vorschau-Bildrate (`previewFps`) und
legt die Quellenbezeichnung als HTML-Overlay über das Bild.

**Betriebshinweise:** Läuft das Handy übers Internet hinter NAT, die
Startumgebung `OMP_WEBRTC_PUBLIC_IP` und `OMP_WEBRTC_ICE_PORTS` setzen.
`OMP_WEBRTC_LATENCY_MS` (Standard 40) steuert den Jitterbuffer,
`OMP_WEBRTC_BITRATE_KBPS` (Standard 4000) die Bitrate des Retourbilds.

### Kommentarplatz (Kommentar und Moderation von außen)

Ein Kommentator oder Präsentator sitzt zu Hause oder am Veranstaltungsort, sieht und hört das Programm und spricht dazu.
Er braucht nur einen Browser, einen Link und am besten ein kabelgebundenes Headset.

![Kommentarplatz im Browser: Programmbild, Vorschau, Stumm- und Räuspertaste, Mikrofone, Intercom und Messwerte](screenshots/kommentatorplatz.png)

**Voraussetzungen:** ein laufendes **Intercom**, für das Bild ein **WebRTC-Gateway (Monitor)**, beide mit HTTPS (im Katalog
gesetzt). Gäste von außen brauchen ein **vertrauenswürdiges Zertifikat** (siehe Installation, 4a): Eine selbst signierte
Warnung müssten sie für zwei Ports bestätigen, und das Bild scheitert dann ohne Rückfrage.

**Der Workflow „Kommentarplatz“ wird mitgeliefert:** *Workflows → Vorlagen… → Kommentarplatz → Verwenden*, dann
importieren. Er bringt alle Nodes und Verbindungen mit, auch den Ton des Kommentators:

| Rolle | Aufgabe | schon verbunden |
|---|---|---|
| Kamera 1, Kamera 2 | Testquellen | (am Bildmischer wählbar) |
| Bildmischer | Video Mixer M/E mit **Vorschau-Ausgang (PST)** | PGM → Programmverzoegerung, → Kommentator-Bild; PST → Kommentator-Vorschau |
| Programmton | Testton; steht für Programm- und Retourtöne aus der Regie | (Kanal offen im Regieton) |
| Regieton | Tonmischer für alles, was der Kommentator hören soll, **ohne** seinen Kommentar (sein N-1) | → Programmverzoegerung, → Intercom „Programm 1“ |
| Programmverzoegerung | A/V Delay: verzögert das Programm auf Sendung | → Sendebild |
| Endmischung | Tonmischer: „Programmverzoegerung“ und „Intercom“ offen, alle anderen Kanäle stumm | |
| Kommentator-Bild | Monitor-Gateway, PGM zum Kommentator (unverzögert), HTTPS 9444 | |
| Kommentator-Vorschau | Monitor-Gateway, PST zum Kommentator, HTTPS 9446 | |
| Intercom | Ton in beide Richtungen, Verwaltung des Platzes | |
| Sendebild | Viewer zur Kontrolle | |

#### Einmal einrichten

1. *Workflows → Kommentarplatz → Start*. Warten, bis alle Kacheln laufen. Im **Bildmischer** eine Kamera auf Sendung und
   eine auf Vorschau legen (beim allerersten Start ist PGM schwarz; danach bleibt die Wahl über Stopp/Start erhalten).
2. *Administration → Produktion → Intercom → Gäste*. Oben **Name** und **Gültigkeit in Minuten** eintragen (die Gültigkeit muss
   die ganze Sendung samt Vorlauf abdecken).
3. Abschnitt **Kommentarplatz**:
   * **Programmbild von:** „Kommentator-Bild“.
   * **Vorschaubild (PST) von:** „Kommentator-Vorschau“ (oder „ohne Bild“).
   * **Für Benutzer (optional):** Anmeldename. Diese Person findet nach dem Anmelden in ihrem **Intercom** den Knopf
     **„Kommentarplatz öffnen“** (braucht das Recht „Intercom benutzen“ und das Bedienrecht am Node „Intercom“ des Workflows);
     der Link ist dann nicht nötig. Die Seite öffnet in einem neuen Tab, weil der Browser das Mikrofon nur über HTTPS freigibt.
   * **Puffer im Node:** 20 ms (bei Knacksen oder Aussetzern 40 ms).
   * **Darf in den Kopfhörer sprechen:** die Teilnehmer der Regie (dabei wird das Programm abgesenkt).
   * **Gesprächskanäle:** vorbelegt mit allen; je Kanal bekommt der Kommentator eine Halten-Taste.
4. **Kommentarplatz anlegen.** Der Link liegt in der Zwischenablage. In der Zeile des Gastes stehen **Link kopieren**,
   **QR-Code** und **Sperren**, außerdem die Nummern seines Programmeingangs und Mikrofonausgangs.

**Abgelaufen?** Ein Kommentarplatz gilt höchstens 7 Tage. Danach ist er gesperrt, bleibt aber samt Link, Kanälen und
Verkabelung gespeichert. Man sieht es an drei Stellen: Der Benutzer liest in seiner Intercom-Kachel „Ihr Kommentarplatz …
ist abgelaufen“; der Node „Intercom“ zeigt das Problem im Flow-Editor und in den Alarmen; in der Gäste-Liste steht
„abgelaufen seit …“. Dort **Reaktivieren** wählen, Gültigkeit (und bei Bedarf Programm- und Vorschaubild) prüfen und
**Gültigkeit setzen**. Ein noch gültiger Platz lässt sich ebenso **Verlängern**. Wer den Platz nicht mehr braucht,
wählt **Sperren**; das entfernt ihn.

**QR-Codes** (Gäste-Liste und Handy-Gateway): Ein Klick zeigt den Code groß, mit **Bild kopieren**, **Link kopieren** und
**Als Datei speichern**. Wird die Oberfläche über `http://` aufgerufen, lässt sich das Bild nur in Programme mit
formatiertem Text einfügen (Mail, Textverarbeitung); sonst die Datei speichern.

Der **erste** Kommentarplatz bekommt „Programm 1“ und „Intercom Mix 1“ und ist damit fertig verdrahtet. Für weitere Plätze
(Nummer aus Schritt 4) im Flow-Editor den Programmton an „Programm _n_“ legen und im Tonmischer mit **+ Kanal** „Intercom
Mix _n_“ hinzufügen.

#### Vor jeder Sendung

1. Der Kommentator öffnet den Link (Chrome, Edge, Firefox oder Safari), steckt ein **kabelgebundenes Headset** an, erlaubt
   das Mikrofon und drückt **Platz einnehmen**. Oben müssen „Ton: verbunden“ und „Bild: verbunden“ stehen. Unter
   **Mikrofone** das richtige wählen (eingebaut oder USB), bei Bedarf ein zweites dazu (eigener Pegel und eigene Stummtaste).
2. Sprechprobe: Pegel im Tonmischer prüfen, Zuruf aus der Regie in den Kopfhörer prüfen.
3. Der Kommentator drückt **Einmessen** (etwa 15 Sekunden still sein; er hört Prüftöne).
4. In der Verwaltung erscheint beim Gast „Gemessen: …“: als Node **Programmverzoegerung** wählen und **Übernehmen**.
5. Nach Netzwechsel (WLAN ↔ Kabel, anderer Ort) neu einmessen.

#### Während und nach der Sendung

* **Mikrofon stumm** (Taste **M**) schaltet dauerhaft stumm, **Räuspern** (halten, auch Leertaste) nur solange gedrückt; die **Halten-Taste** eines Gesprächskanals spricht zur
  Regie statt auf Sendung.
* Bleibt das Bild stehen oder der Ton weg: Seite neu laden und **Platz einnehmen**. Der Link bleibt gültig.
* Danach den Gast **Sperren** und den Workflow stoppen.

**Retourton:** Alles, was der Kommentator hören soll (Programmton, Zuspieler, andere Gäste), gehört als Kanal in den
**Regieton**. Er darf den Kommentar selbst nicht enthalten und muss vor der Verzögerung abgegriffen werden, sonst hört der
Kommentator das Programm später, als er das Bild sieht.

Für die echte Sendung die Testquellen durch die echten Kameras und Tonquellen ersetzen (oder den vorhandenen Bildmischer an beide Gateways). Ton zum Kommentator immer **ohne seine eigene Stimme** abgreifen.

#### Wenn etwas nicht geht

| Beobachtung | Ursache und Abhilfe |
|---|---|
| Seite lädt nicht | Adresse im Link vom Gast aus nicht erreichbar, TCP 9445 gesperrt |
| Ton geht, Bild fehlt | Zertifikat der Bild-Ports (9444, Vorschau 9446) nicht vertraut oder Port gesperrt; kein Bild am Monitor-Gateway aufgelegt |
| PGM schwarz | Im Bildmischer liegt nichts auf Sendung |
| „Zugang ungültig oder abgelaufen“ | Gültigkeit vorbei oder gesperrt: neuen Platz anlegen |
| Verbindet, aber kein Ton und Bild | UDP gesperrt: `OMP_WEBRTC_ICE_PORTS` freischalten oder TURN einrichten |
| Kommentator hört sich selbst | Er steckt im Programmton, den er bekommt, oder hört über Lautsprecher (Häkchen setzen, besser Headset) |
| Kein Mikrofon im Mischer | Falscher Mix gewählt: Nummer „Mikrofonausgang“ beim Gast vergleichen |

**Sperren** beendet Ton und Bild sofort (Gast und Bild-Einladung). Nach Ablauf der Gültigkeit endet beides von selbst.

**Die Seite:** oben das Programmbild (PGM), darunter die Vorschau (PST), falls gewählt. „Platz einnehmen“ öffnet Mikrofon
und Sendeweg. **Mikrofon stumm** (Taste M) schaltet dauerhaft stumm, **Räuspern** (halten, auch Leertaste) solange
gedrückt; beides wirkt im Intercom-Dienst, also auch auf den Sendeweg. Unter **Mikrofone** ein oder zwei Geräte wählen
(die Wahl merkt sich der Browser), je mit eigener Stummtaste, bei zwei Mikrofonen auch mit Pegel. Unter **Intercom** je
Gesprächskanal eine Halten-Taste. Sind **zwei Mikrofone** eingerichtet, hat jedes seine eigene
Räuspertaste („Räuspern Mikro 1/2“): nur dieses Mikrofon verstummt, solange sie gedrückt ist; die Leertaste räuspert beide.
**Eigene Stimme** (unter den Mikrofonen, anfangs null) mischt das eigene Mikrofon direkt
im Browser in den Kopfhörer, ohne Umweg über das Netz; folgt Stumm und Räuspern, bei Lautsprecherbetrieb aus. Echounterdrückung und Rauschfilter sind aus (kürzere Verzögerung, natürlicher Klang); wer über
Lautsprecher hört, setzt das Häkchen dafür. Tippen auf das Bild schaltet Vollbild. Unten stehen Umlaufzeit, Puffer,
verlorene Pakete und ob direkt oder über ein Relais verbunden ist.

**Einmessen und Ausgleich:** Damit der Kommentar auf Sendung zum Bild passt, muss das Programm vor der Endmischung
verzögert werden (Node **AV Delay**). Der Gast drückt **vor der Sendung** auf **Einmessen**: Sein Mikrofon wird kurz durch
Prüftöne ersetzt, die nur an seinen Kopfhörer zurückgehen (nichts davon geht irgendwohin), und das Bild wird mit einem
Zeitstempel gemessen. In der Verwaltung erscheint beim Gast „Gemessen: …“ mit einem Vorschlag; **Übernehmen** setzt Bild
und Ton des gewählten AV-Delay-Nodes. Der Wert ist eine Näherung (ohne Audiogeräte; der Tonweg zurück gilt als halbe
Schleife). Während „On Air“ ist Einmessen gesperrt, und nachgeregelt wird nie automatisch. Ein Präsentator, der zugleich
per Kamera **im Bild** ist, ist damit nicht lippensynchron.

**Netz:** Hat der Server eine öffentliche Adresse oder weitergeleitete UDP-Ports (`OMP_WEBRTC_ICE_PORTS`,
`OMP_WEBRTC_PUBLIC_IP`), genügt das meist. Für Netze, die UDP sperren, einen TURN-Server eintragen (`OMP_TURN_URLS`,
`OMP_TURN_SECRET`, Node-Optionen von Intercom und Gateway).

**Grenzen des Browser-Wegs:** Die Verzögerung hängt von Gerät, Kopfhörer (Funk kostet oft über 100 ms) und Leitung ab.
Eigenhören läuft nie über das Netz; dafür ein Headset mit direktem Mithören verwenden. Den Tab im Vordergrund lassen.

## 10c. Audio-Ausgabe (Ausgabegruppen, Zuordnung, Ersatzregeln)

Unter **Administration → Playout → Audio-Ausgabe** legst du fest, wie die Kanal-Player ihren Ton ausgeben.
Gilt für den Kanal-Player, den MXF-Player und den MXF-Player direkt (deren frühere eigene Editoren für Programmgruppen und Presets entfallen; der MXF-Player direkt übernimmt Änderungen live per „Einstellungen neu laden“). Alles ist Konfiguration, nichts ist fest im Programm — andere Gruppen, mehr Spuren (z. B. 16 bei
XAVC) oder neue Ersatzregeln brauchen keine Programmänderung. Gespeichert wird das ganze Dokument
mit **Speichern**; **Auf Standard zurücksetzen** lädt die mitgelieferten Standardwerte in den Editor
(erst Speichern übernimmt sie).

**MXF-Audiolabels (MCA):** Trägt eine MXF-Datei Labels nach SMPTE ST 377-4/-41 (Sprache, Inhalt wie PRM/DV, Soundfield-Gruppe), übernehmen die Player sie automatisch als Tags (`lang:`, `role:pt`/`role:ad`, `ch:`); im MXF-Player zeigt das Panel „MXF-Audiolabels“ sie je Playlist-Datei an.

**MXF-Aufnahme mit Labels:** Der Recorder schreibt MXF (H.264 + PCM 24 Bit), wenn der Dateiname auf `.mxf` endet. Setzt man vor `record.start` den Parameter `record.mcaPlan` (JSON: `channels` mit `index`/`label`/`soundfieldGroup`, `soundfieldGroups` und `groups` mit `items` wie `content`, `useClass`, `spokenLanguage`), trägt der Recorder die Labels nach dem Stopp in die Datei ein; ein fehlerhafter Plan wird beim Start abgelehnt. Prüfen lässt sich das Ergebnis mit `mxf-mca dump <datei>`.

1. **Ausgabegruppen** — jede Gruppe wird ein eigener Audio-Sender der Player (Standard:
   Programmton, Hörfilm/AD, Originalton, Dolby E, 5.1). Je Gruppe: ID, Name, Layout (Mono, Stereo,
   5.1, 7.1 oder eigene Kanalnamen), Tags (z. B. `role:pt`), „bit-exakt“ (nur reine 1:1-Auswahl,
   für Dolby E) und eine Vorgabe, falls ein Event nichts anderes sagt. Die erste Gruppe behält den
   Sendernamen „… Audio“. Änderungen an den Gruppen wirken nach einem Neustart der Player-Instanz.
2. **Spurschemata** — was die Spuren einer Quelle bedeuten (Spurnummer, Layout, Tags). Das passende
   Schema wird je Datei automatisch nach Format, Spurzahl und Pfadmuster gewählt. Mit „Als
   Mono-Spuren“ entsteht schnell ein Schema für N Spuren. Ein Tag `ch:L`, `ch:R`, … weist einer
   Spur einen Zielkanal zu.
3. **Zuordnungsvorlagen** — pro Vorlage und Gruppe eine **Klick-Matrix**: Zeilen sind die
   Quellspuren, Spalten die Kanäle der Gruppe. Ein Klick weist die Spur dem Kanal zu, ein zweiter
   macht ihn still. Alternativ „Tags statt Spuren“ (Tag-Ausdruck wie `role:ad AND layout:stereo`)
   und ein Prozessor (z. B. Upmix Stereo → 5.1). Je Zuordnung lassen sich **Gain (dB)**,
   **Verzögerung (ms)** (z. B. Laufzeitausgleich für den Hörfilmton) und ein **Loudness-Ziel (LUFS)** einstellen.
   Das Loudness-Ziel schaltet einen dynamischen EBU-R128-Normalizer ein (z. B. −23 LUFS); leer = aus.
   Verarbeitung führt bisher nur der Kanal-Player aus. Die 13 Standard-Presets sind als Vorlagen enthalten.
4. **Ersatzregeln** — greifen, wenn die Zuordnung einer Gruppe nicht erfüllbar ist. Von oben nach
   unten gewinnt die erste Regel, die eine Quelle findet; in einer Regel die erste Aktion, die
   klappt: *Quelle nehmen* (Tag-Ausdruck, optional über Upmix/Downmix), *Stille* oder *Event nicht
   senden (Alarm)*, jeweils mit optionalem Hinweistext. Beispiel: 5.1 → „nimm `role:pt AND
   layout:stereo` über Upmix, sonst Stille“.
   Der Upmix verteilt das Stereosignal auf 5.1: Mitte und Surround entstehen aus L/R, und L/R werden um diesen Anteil
   abgesenkt. Ein späterer Downmix auf Stereo ergibt dadurch wieder den ursprünglichen Pegel und Klang.

5. **Testen** — unten im Editor beschreibst du eine Quelle (Datei laut Spurschema, N Mono-Spuren oder
   Live mit Stereo/Mono/5.1), wählst optional eine Zuordnung und klickst **Berechnen**: Du siehst je
   Gruppe, aus welchen Spuren sie entsteht, welche Ersatzregel greift oder ob sie still bleibt —
   ohne Medien und mit dem aktuellen, auch ungespeicherten Stand des Editors. (Der Orchestrator
   ruft dafür das Programm `audio-sim` auf; es entsteht mit `make nodes`.)

**Pro Event:** Im Event-Editor der Playout-Automation wählst du im Reiter **Audio** die Zuordnung.
Ohne Wahl gilt für MXF-Dateien die Vorlage „Stereo“, sonst der Programmton der Quelle. Sobald das
Event gecued oder auf Sendung ist, zeigt der Reiter den aufgelösten Plan (je Gruppe: welche Spuren,
oder Ersatzregel, oder still); die Playlist-Spalte „Audio“ markiert Ersatz und Warnungen mit ⚠.

## 10c-2. Lokale Geräte als Quelle anbieten (Geräte-Hub)

Der Node **Geräte-Hub** (Katalog: „Geräte-Hub“) erkennt die Kameras, Capture-Sticks und Audio-Schnittstellen, die direkt an diesem Rechner hängen (USB, aber auch eingebaute). Starte je Host eine Instanz; das Panel zeigt jedes Gerät mit Art, Anschluss, Fähigkeiten (z. B. „1920×1080 @ 30 YUY2“ oder „2 Kanäle, 48 kHz“) und einem Schalter **Anbieten**.

![Geräte-Hub: eine Soundkarte als Quelle und als Ausgang, im Flow-Editor mit den Ports der Kachel](screenshots/geraete-hub.png)

- **Anbieten einschalten:** Das Gerät erscheint als Quelle (MXL-Flow + NMOS-Sender) in der Kreuzschiene und kann wie jede andere Quelle verbunden werden. Der Status wechselt von *Aus* über *Startet …* auf *Sendet*.
- **Standard ist aus.** Nichts wird ohne dein Zutun angeboten. Die Auswahl bleibt nach einem Neustart erhalten.
- **Gerät abziehen:** Der Eintrag bleibt als *Nicht angesteckt* stehen; beim Wiederanstecken wird es automatisch wieder angeboten, mit derselben Sender-ID — Verbindungen in der Kreuzschiene bleiben gültig.
- **Fehler:** Fällt eine Quelle aus (z. B. von einer anderen Anwendung belegt), steht *Fehler* mit der Meldung als Tooltip. Mit erneutem Schalten oder **Neu suchen** gibt es einen frischen Versuch.
- **Audio-Ausgänge:** Hat eine Soundkarte einen Wiedergabeausgang (Kopfhörer, Lautsprecher, USB-Headset), steht sie zusätzlich als **Audio-Ausgang** in der Liste. Mit „Als Ausgang bereitstellen“ erscheint ein Empfänger in der Kreuzschiene; verbindest du eine Audioquelle damit, spielt sie über die Karte (Status *Wartet auf Verbindung* → *Sendet*). Trennst du die Verbindung, endet die Wiedergabe. Hat die Quelle mehr Kanäle als die Karte, wird heruntergemischt.
- **Format:** Video bis höchstens 1080p mit 25 Bildern/s (wenn das Gerät es kann), Audio mit der höchsten Kanalzahl des Geräts (bis 8) bei 48 kHz.

### Capture-Sticks, Capture-Karten und SDK-Karten

- **Magewell (Pro Capture, USB Capture) und Elgato (Cam Link):** Der Geräte-Hub erkennt sie am Hersteller und zeigt „Magewell …“ bzw. „Elgato …“. Sie sind **Capture-Geräte**: Die Bildrate bestimmt das Eingangssignal (z. B. 50 oder 59,94 Hz), der Hub zwingt keine 25 Bilder/s auf. Voraussetzung ist der Treiber des Herstellers (bei Magewell der Pro-Capture-Treiber; der Cam Link läuft als Standard-USB-Kamera).
- **Capture Card (SDI-/IP-Karte, SDK-Karte mit Betreiber-Plugin):** Ein Katalogeintrag **Capture Card**, eine Instanz je Karte. Im Start-Dialog zuerst den **Host** wählen, an dem die Karte steckt: der Assistent erkennt die Karten dieses Hosts und zeigt je Anschluss **Eingang** und **Ausgang** mit dem Zustand **frei** oder **belegt (von …)**. Häkchen setzen, was die Instanz bedienen soll („Alle freien wählen“ nimmt die ganze Karte). Jeder gewählte Eingang wird zu einem Video- und einem Audio-Sender (Karte → MXL), jeder Ausgang zu drei Empfängern (Video, Audio, ANC/Untertitel; MXL → Karte). **Duplex-Anschlüsse** (DeckLink IP, SDI mit Duplex-Profil) liefern Eingang und Ausgang gleichzeitig in derselben Instanz, wie beim Geräte-Hub. Belegte Anschlüsse sind nicht wählbar und werden beim Stoppen der Instanz wieder frei. Im Workflow belegt eine Rolle einen Anschluss (Hersteller + Richtung im Dropdown der Rolle) oder mit **Ein- und Ausgang (Duplex)** beide Richtungen desselben Geräts gemeinsam; die Planung zählt dann einen Eingang und einen Ausgang. Für Karten ohne öffentliches GStreamer-Plugin braucht der Host ein auf dem Hersteller-SDK gebautes Plugin mit den vier Elementnamen in „GStreamer-Elemente“ (**SDK-Karte mit Betreiber-Plugin:** das Plugin meldet keine Geräte, deshalb legen Sie die Anschlüsse im Assistenten selbst an — „Karte ohne automatische Erkennung hinzufügen“: Name, Anzahl der Anschlüsse, Duplex/nur Eingang/nur Ausgang; mit „Entfernen“ nehmen Sie ein Gerät wieder heraus, solange nichts darauf läuft. Wählen Sie dann Anschlüsse dieser Karte, erscheint das Feld für die vier Elementnamen des Plugins; ohne sie lässt sich nicht starten. Alternativ steht die Karte in der Inventardatei des Host-Agents, Port-IDs `<Kartentyp>-<N>-in|out`). Fehlt Karte oder Plugin, startet die Instanz mit Fehler. Die Erkennung und alle Karten-Pfade sind noch nicht an echter Hardware geprüft.

  > **Hinweis: DeckLink-Karte wird nicht angezeigt?** Der Host muss dafür nicht neu angelegt werden. Prüfen Sie der Reihe nach:
  > 1. Auf dem Host ist Blackmagic **Desktop Video** (Treiber des Herstellers) installiert.
  > 2. `gst-inspect-1.0 decklink` findet das GStreamer-Plugin. Rocky 10 liefert es nicht mit; es steckt im Paket `omp-gst-plugins` eines Offline-Pakets ab dem Stand mit DeckLink-Unterstützung.
  > 3. Der Rechner mit der Karte ist als Host angemeldet (Host-Agent), auch wenn es der Hauptrechner ist. Mit der Auswahl „lokal“ werden keine Karten erkannt.
  > 4. Öffnen Sie den Start-Dialog der **Capture Card** und wählen Sie den Host. Erst dabei werden die Karten eingelesen; danach stehen sie auch in der Hardware-Zeile der Host-Ansicht.

- **Videomodi der Capture Card:** Progressiv 720p50/5994/60, 1080p23,98/24/25/29,97/30/50/59,94/60 und 576p50 sowie **Halbbild (interlaced) 1080i50, 1080i59,94 und 1080i60**. Bei Halbbildmodi bleibt ein MXL-Grain das ganze Bild mit verschränkten Zeilen; der Flow meldet `interlaced_tff` (oberes Halbbild zuerst) und ist so auch in der NMOS-Ressource sichtbar. Am Karten-Ausgang setzt der Node die Halbbild-Kennzeichnung (TFF) selbst. Bottom-Field-First-Normen (SD 576i) werden nicht angeboten. Ein Weiterverarbeiter, der Halbbilder nicht kennt (z. B. der Bildmischer), behandelt das Bild als Vollbild; Kammartefakte bei Bewegung sind dann zu erwarten.
- **ST-2110-Gateway: Bittiefe, Redundanz, Zeitbezug.**
  - **Bittiefe:** Der Draht führt standardmäßig **10 Bit** (4:2:2), wie es Broadcast-Geräte erwarten; `OMP_2110_GATEWAY_DEPTH=8` stellt 8 Bit ein. Beim Empfang bestimmt `depth=` im gereichten SDP die Tiefe.
  - **Halbbild (1080i):** `OMP_2110_GATEWAY_INTERLACED=1` (oder das Token `interlace` im SDP) schaltet auf Halbbild, oberes Halbbild zuerst; die Bildrate ist die Bildrate (1080i50 = 25/1). Der MXL-Flow und die NMOS-Ressource melden `interlaced_tff`. GStreamers eigener Entpacker kann Halbbild nicht, deshalb setzt der Node die Halbbilder selbst zusammen (gegen die Pakete des Payloaders bytegenau getestet); beim Senden korrigiert er dessen Zeilennummern auf die RFC-4175-Zählung innerhalb des Halbbilds.
  - **Audio-Format:** `OMP_2110_GATEWAY_AUDIO_BITS` (16 oder 24) und `OMP_2110_GATEWAY_AUDIO_PTIME_US` (125, 250, 333, 1000 oder 4000; Standard 1000 = AES67-Stufe A). Das SDP trägt `L16`/`L24` und `a=ptime`.
  - **Video-Pacing:** Der Sender verteilt die Pakete eines Bildes über rund 90 % der Bildperiode statt als Stoß (`OMP_2110_PACING=off` schaltet es ab). Das ist eine Software-Näherung, kein ST-2110-21-Hardware-Pacing.
  - **ST 2022-7 (zwei Netzschenkel) in Software:** Beim Senden einen zweiten Zielschenkel angeben (`..._DEST_B_HOST`/`..._DEST_B_PORT`, Audio mit `AUDIO_`); das SDP nennt dann beide Schenkel (Gruppe DUP, `primary`/`secondary`). Beim Empfang den zweiten Port bzw. die zweite Gruppe angeben (`..._LISTEN_B_PORT`/`..._LISTEN_B_GROUP`): doppelt ankommende Pakete werden verworfen, ein ausgefallener Schenkel unterbricht den Strom nicht. **Grenzen:** Kernel-UDP ohne Hardware-Zeitstempel und ohne ST-2110-21-Pacing; der Laufzeitunterschied der Schenkel darf die Jitterbuffer-Latenz (200 ms) nicht überschreiten; die zwei Schenkel müssen verschiedene Netze sein.
  - **Zeitbezug:** Mit synchroner PTP-Uhr (`OMP_PTP_DOMAIN`) tragen die RTP-Zeitstempel der Ausgänge die PTP-Zeit (ST 2059-1), die Logzeile *RTP-Zeitstempel an PTP-Zeit gebunden* zeigt es an. Das SDP nennt `a=ts-refclk:ptp=…:traceable` (die Großmeister-ID kennt der Node nicht), ohne PTP die MAC der Sendeschnittstelle. Die Kennung des Senders ist **TP=2110TPW** (breites Pacing); ein schmales Pacing nach ST 2110-21 liefert der Software-Pfad nicht.
- **Karten im ST-2110-Betrieb (z. B. AJA KONA IP):** Die Karte meldet sich per NMOS im Netz; ihre Sender und Empfänger erscheinen in der Kreuzschiene und werden über das **ST-2110-Gateway** angebunden. Dafür ist kein eigener Node nötig.
- **Netzwerkkarten (NVIDIA Mellanox ConnectX, Intel):** Der Host-Agent meldet je Karte Hersteller, Treiber, Link, PTP-Hardware-Uhr, RDMA und die möglichen Beschleunigungswege. Der ST-2110-Pfad nutzt den Kernel-Socket; `OMP_2110_TRANSPORT=mtl` ist für Intel MTL vorbereitet (noch nicht verdrahtet, die Logzeile nennt den Rückfall).

## 10c-2b. HLS-Eingang (Webquelle, CDN-Feed)

Der Node **HLS Source** (`omp-hls-source`) holt einen HTTP-Live-Streaming-Strom
(RFC 8216, Adresse auf `.m3u8`) und macht ihn zu einer normalen Live-Quelle:
Video und Ton erscheinen als MXL-Flows und lassen sich wie jede Kamera in
Mischer, Switcher, Viewer oder Aufnahme verdrahten.

1. **Instanz anlegen** (Flow Editor, Katalog „HLS Source“).
2. **Adresse eintragen:** Administration → Einstellungen → Node-Typ „HLS Source“ →
   *HLS-Adresse* (`http://` oder `https://`). Andere Schemata lehnt der Node ab.
   Instanz neu starten, die Adresse wirkt erst dann.
3. **Format:** Der Node schreibt in das Format des Workflows (oder der Optionen
   Breite/Höhe/Bildrate, Standard 1280×720 bei 25 Bildern). Der Stream wird darauf
   skaliert und angepasst — er wird nicht aus dem Stream erkannt.
4. Optional: *Höchste Bitrate* (Obergrenze für die Variantenwahl einer
   Master-Playlist) und *Stillstandszeit* (Sekunden ohne neues Bild, nach denen
   neu verbunden wird, Standard 15, 0 = nie).

Der Node **verbindet selbst neu**, wenn das Netz ausfällt, der Server den Stream
beendet oder keine Bilder mehr kommen. Die Wartezeit wächst von 2 s auf höchstens
30 s und beginnt nach dem ersten wieder gelieferten Bild von vorn. Der Zustand
(`connecting`, `playing`, `reconnecting`), die Anzahl der Wiederverbindungen und
die letzte Fehlermeldung stehen in den Parametern des Nodes. Bei einem Fehler
kommt außerdem ein Alarm. Hat der Stream **keinen Ton**, trägt der Audio-Flow
Stille (Parameter `hasAudio` = nein), damit nachgeschaltete Mischer einen gültigen
Flow finden. Kein Zugangsdaten-Schutz in den Einstellungen: Wer eine Adresse mit
Anmeldedaten oder Token einträgt, sieht sie dort im Klartext; die Anzeige am
Node blendet Benutzer, Passwort und Query aus.

## 10c-2c. Eigene GStreamer-Pipeline

Der Node **GStreamer-Pipeline** (`omp-gst`) macht aus einer **Vorlage** eine Medienfunktion. Eine Vorlage hat eine von drei Arten:
**Quelle** (erzeugt Bild/Ton), **Verarbeitung** (MXL ein, MXL aus) oder **Ausgabe** (nimmt MXL an).

Mitgeliefert:

| Vorlage | Art | Parameter |
|---|---|---|
| `test-pattern` (Standard) | Quelle: Testbild mit Uhr und Sinuston | Muster, Tonfrequenz |
| `colour` | Verarbeitung: Farbe und Pegel | Helligkeit, Kontrast, Sättigung, Pegel |
| `rtp-audio-out` | Ausgabe: Ton als RTP (L16), **kein AES67** (ohne PTP und SDP) | Zieladresse, Zielport |

**Auswählen.** In einem Workflow stehen an der Rolle zwei Felder: **Vorlage** (Kennung) und **Startwerte** als JSON-Objekt, z. B.
`{"port": 6000}`. Außerhalb eines Workflows: Administration → Einstellungen → Node-Typ „GStreamer-Pipeline“ (nur Administratoren) oder
im Start-Dialog. Leere Felder = Voreinstellung. Eine neue Vorlage wirkt nach einem Neustart der Instanz.

**Bedienen.** Die Parameter der Vorlage stehen im Parameter-Panel und sind im Betrieb änderbar; manche bauen die Pipeline dafür kurz neu
auf (die Ausgänge bleiben dieselben). Workflow-Stop/-Start stellt die Werte wieder her. Verarbeitung und Ausgabe laufen erst, wenn **alle**
Eingänge der Vorlage verbunden sind (Zustand `waiting`). Zustände: `playing`, `restarting` (Fehler oder keine Daten, neuer Versuch),
`blocked` (ein nicht erlaubtes Element; kein neuer Versuch). Gemessene Verzögerung der Vorlage `colour` bei 640×360p25: Bild etwa 3
Bilder, Ton wenige Millisekunden (eine Messung).

**Eigene Vorlagen** legt der Administrator des Rechners als Datei ab (siehe `docs/HANDBUCH.md` §9.1); eine Verwaltung in der Oberfläche
gibt es nicht. Beispiel (`meinton.json`):

```json
{"id":"meinton","label":"Mein Ton","kind":"source","audio":true,
 "pipeline":"audiotestsrc name=t is-live=true ! audioconvert ! identity name=omp_aout",
 "params":[{"name":"frequency","target":"t.freq","type":"number","min":20,"max":2000,"default":300}]}
```

**Web-Overlay (Container-Paket).** Das Paket „GStreamer-Pipeline (Container)“ bringt zusätzlich die Vorlage `web-overlay` mit: Eine
Webseite mit durchsichtigem Hintergrund wird zu zwei Ausgängen, **Fill** (Bild) und **Key** (Transparenz als Graubild), für den
Keyer des Bildmischers. Startwert `{"url": "https://…"}` (`http`, `https` oder `data:`; keine Dateien). Das Fill trägt die **unverrechneten**
Farben (gerade Alpha), wie sie der Keyer erwartet; allein betrachtet erscheinen halbdurchsichtige Flächen deshalb in voller Farbe. Dasselbe
gilt für das Fill von „OGraf Graphics“. Fill und Key werden getrennt etikettiert;
ein Versatz um einzelne Bilder ist nicht ausgeschlossen. Für OGraf-Vorlagen mit Ein-/Ausblenden bleibt der Node „OGraf Graphics“.

Die Pipeline verbindet sich mit der Plattform über `identity`-Elemente namens `omp_vin`/`omp_ain` (Eingang) und `omp_vout`/`omp_aout`
(Ausgang). Parameterarten: `string`, `uri` (mit erlaubten `schemes`), `int`, `number` (mit `min`/`max`), `bool`, `enum` (mit `values`).
**Grenzen:** nur Elemente der Positivliste; kein Dateizugriff; keine Passwörter (SRT-Verschlüsselung geht damit noch nicht); kein
`decodebin`/`uridecodebin`.

## 10c-3. X/Y-Panel (jede Quelle auf jede Senke schalten)

Der Node **X/Y-Panel (Kreuzschiene)** ist ein Bedienpanel ohne eigene Ports: Er zeigt links alle **Quellen** (Sender), rechts alle **Ziele** (Empfänger) und schaltet zwischen beliebigen kompatiblen Punkten. Starte eine Instanz und öffne ihre Kachel bzw. weise sie einer Operator-Rolle zu. Auf dem Smartphone und Tablet ordnet sich das Panel nach der Breite der Kachel an: Quellen und Ziele wechseln über zwei große Reiter, die Take-Leiste bleibt unten sichtbar.

- **Navigation (je Seite getrennt):** Die **Home**-Taste (⌂) zeigt Menütasten für alle **Workflows**, **Gruppen** (wie im Flow-Editor angelegt) und **Nicht zugewiesen** (Nodes ohne Workflow und Gruppe). Ein Klick öffnet die Ebene: darin Untergruppen als Tasten und die Punkte der Nodes dieser Ebene. **↑** geht eine Ebene hoch; die Brotkrumen zeigen den Pfad. Leere Ebenen werden ausgeblendet.
- **Filter:** Reiter *Alle/Video/Audio/Daten* und ein Suchfeld (Name, Node, Tag).
- **Matrix-Ansicht (Kreuzschiene):** Der Umschalter **☰ Listen / ▦ Matrix** oben links wechselt zur klassischen Kreuzpunkt-Matrix: **Spalten = Quellen**, **Zeilen = Ziele**, beide nach Node gruppiert. Ein Klick auf einen Kreuzpunkt schaltet, ein Klick auf einen grün gefüllten (aktiven) Kreuzpunkt trennt wieder; Kreuzpunkte mit unpassendem Medientyp sind schraffiert und gesperrt. Beim Überfahren werden Zeile und Spalte hervorgehoben. Ein Klick auf einen Node-Kopf (▾/▸) klappt dessen Punkte zu einer Sammelzeile bzw. -spalte zusammen (**Alle zu / Alle auf** für alle Nodes); der Filter *Alle/Video/Audio/Daten* und die Suche gelten auch hier. Ist **Sofort schalten** aus, markiert der Klick nur den Kreuzpunkt und **Take** schaltet. Rückgängig, Bouquet-Aufzeichnung und Workflow-Eingänge funktionieren wie in der Listenansicht; die Wahl merkt sich der Browser.
- **Router-Ansicht (Kachelraster):** Der Umschalter **☰ Listen / ▦ Matrix / ▤ Router** wechselt zur Optik eines Hardware-Router-Panels. Oben die **Quellen-Bank**, in der Mitte die **Ebenen**, unten die **Ziele-Bank**. Die Reiter über jeder Bank sind *Home* und die Ordner (Workflows, Gruppen); Unterordner erscheinen als gelbe Kacheln. **Eine Kachel je Node:** eine Quelle bzw. ein Ziel mit allen seinen Anschlüssen (z. B. „1V · 2A · 1D“); eine Ziel-Kachel zeigt, woher sie gespeist wird. **Ebenen:** In der Mitte stehen die einzelnen Anschlüsse des Gewählten, nach *Video*, *Audio* und *Daten* gruppiert. Ist ein Ziel gewählt, zeigt jede Ebene oben den Ziel-Anschluss, in der Mitte die geplante Quelle (**◄ Name**) und unten im schwarzen Streifen die heute geschaltete. Ein Klick nimmt eine Ebene aus der Schaltung (blass), ein Klick auf die Überschrift die ganze Gruppe; *Alle Ebenen* schaltet alle wieder ein. So lässt sich z. B. nur der Ton von einer anderen Quelle holen. Die Zuordnung folgt der Einstellung der Port-Zuordnung (Tags, sonst Reihenfolge). **Take** und **Trennen** wirken nur auf die eingeschalteten Ebenen. Mit „Sofort schalten“ genügt die zweite Wahl.
- **MXL-Domains:** Gibt es mehr als eine Domain (abgeschottete Workflows), trägt jede Quelle und jedes Ziel ein Schild **⬡ Name**. Paare aus verschiedenen Domains sind ausgegraut und nicht schaltbar (dafür braucht es eine Domain-Brücke). Oben lässt sich auf eine Domain filtern; ein Panel, das selbst in einem abgeschotteten Workflow läuft, zeigt zunächst nur dessen Domain. Das ist eine Bedienhilfe, kein Zugriffsschutz.
- **Schalten:** Quelle antippen, Ziel antippen — fertig (Standard **Sofort schalten**). Ist die Option aus, schaltet erst **Take**. Die Quelle bleibt gewählt, so lässt sich eine Quelle schnell auf mehrere Ziele schalten. Nicht passende Ziele (anderer Medientyp) sind abgedunkelt. Ein geschaltetes Ziel zeigt „von …“; **Trennen** löst die Verbindung.
- **Ganzer Node (Video + Audio zusammen):** Bei Nodes mit mehreren Ports steht in der Kopfzeile der Taste **⇉ Alle Ports**. Wähle sie bei einer Quelle und bei einem Ziel (z. B. Quelle mit Video- und Audio-Sender auf Viewer mit Video- und Audio-Empfänger): Das Panel schaltet alle Ports gleichen Medientyps in einem Schritt — zuerst nach gemeinsamen Tags, übrige der Reihe nach 1:1 (Video→Video, erstes Audio→erster Audio-Eingang …). Mit **Sofort schalten** geschieht das direkt, sonst über **Take**; die Meldung nennt Anzahl und Art der Paarung, **Rückgängig** nimmt alles zurück. Dieselbe Paarung wie bei *Tag-Schaltung* (unten), nur ohne Dialog. Sobald ein Node gewählt ist, erscheint in der Leiste unten die Auswahl **Zuordnung der Ports**: *Nach Tags, sonst 1:1* (Standard), *Nur nach Tags* (Ports ohne gemeinsamen Tag bleiben unverbunden) oder *Nur 1:1 (Reihenfolge)* (Tags werden ignoriert). Die Wahl wird im Browser gemerkt und gilt auch bei **Sofort schalten**.
- **Bouquets (Bündel):** Ein Bouquet ist ein Bündel von Quellen, z. B. Video von Quelle X, Audio von Quelle Y, Daten von Quelle Z. *Bouquets → Bouquet zusammenstellen*: Quellen links anklicken (nochmal klicken entfernt sie, ↑/↓ ändert die Reihenfolge der Kanäle), Namen und Zuordnung wählen, **Speichern**. Im Dialog *Bouquets* wählst du beim Bündel den **Ziel-Node** (z. B. den Monitor-Eingang) und die **Zuordnung**: *1:1* (Video→Video, erstes Audio→erster Audio-Eingang, zweites Audio→zweiter …, Daten→Daten) oder *per Tag* (Audio-Sender mit Tag X → Audio-Empfänger mit Tag X). Die Vorschau zeigt vorab, was wohin geschaltet wird und was keinen Partner hat (fehlende oder offline Quellen, zu wenige Eingänge); **Schalten** führt aus. Fällt eine Quelle aus, behalten die übrigen ihren Platz.
- **Bouquets (feste Schaltungen):** Mehrere Schaltungen mit einem Klick. *Bouquets → Feste Schaltungen aufzeichnen*: Quellen/Ziele wie gewohnt wählen (es wird nichts geschaltet, sondern gesammelt), Namen vergeben, **Speichern**. Im Dialog *Bouquets* schaltet **Schalten** alle Einträge; nicht mehr auffindbare Punkte werden namentlich gemeldet. Bouquets gelten für alle Nutzer und überstehen Neustarts (Bezug über Node und Portname, nicht über wechselnde IDs).
- **Tag-Schaltung:** Quelle und Ziel tragen Tags (z. B. `role.commentator`). Im Dialog *Tag-Schaltung* wählst du einen Quell-Node und einen Ziel-Node; die **Vorschau** zeigt, welcher Sender zu welchem Empfänger passt (gemeinsamer Tag, gleicher Medientyp, die allgemeinen `media.*`-Tags zählen nicht). Optional „Rest nach Reihenfolge verbinden“. **Schalten** führt aus, **Als Bouquet speichern** merkt sich die Regel und wertet die Tags erst beim Schalten aus. Tags setzt du im Flow-Editor über den Knopf 🏷 im Kachelkopf (Abschnitt 2.2) oder per API: für Quellen über `PUT /api/v1/sources/{senderId}/tags`, für Ziele über `PUT /api/v1/sinks/{receiverId}/tags` (Recht *Konfigurieren*); ein Node kann sie auch selbst melden (IS-04-Tag `urn:x-omp:tags` am Sender bzw. Empfänger).

- **Kacheln eines Multiviewers:** Empfänger mit dem Tag `group.<Name>` bilden ein eigenes Ziel „Node · Name“ (beim Multiviewer je schaltbarer Kachel „PiP *n*“ mit Bild und Ton, s. 10c-3c).
- **Optik:** Das Panel hat dieselbe dunkle **Konsole-2-Optik** wie Audio- und Bildmischer (Quellen cyan, Ziele magenta, Take rot). Umschalten mit **„Konsole 2 ▸“** bzw. **„◂ Klassisch“** oben rechts; die Browser-Einstellung gilt für alle drei Panels (`?skin=classic` erzwingt die alte Optik). Nur die Darstellung ändert sich.

![X/Y-Panel in der Konsole-2-Optik](screenshots/xy-panel-konsole2.png)

## 10c-3b. Zugriff auf Quellen und Senken (wer sieht und schaltet was)

Unter **Administration → Zugriff → Quellen und Senken** legen Sie fest, welche Quellen (Sender) und Senken (Empfänger) ein Nutzer **sehen** und **schalten** darf — für **alle**, für eine **Gruppe** oder für einen einzelnen **Nutzer**. Ohne Regeln bleibt alles wie bisher offen.

- **Eine Regel** besteht aus: *Wer* (alle, Gruppe, Nutzer), *Art* (Quellen oder Senken), *Handlung* (Sehen oder Schalten), *Wirkung* (**Sperren** oder **Erlauben**) und einem *Ziel*. Als Ziel lassen sich alles, ein **Node**, ein einzelner **Endpunkt**, ein **Workflow**, ein **Tag**, ein **Medientyp** (Video/Audio/Daten) oder ein **Name mit Platzhalter** (`Kamera*`, `*/ Video*` für Node / Port) wählen. Beim Anlegen lassen sich *Sehen* und *Schalten* zugleich ankreuzen (es entstehen zwei Regeln).
- **Sperren = Blacklist.** Eine Sperre gewinnt immer. **Erlauben = Freigabeliste:** Sobald es für Art und Handlung mindestens eine Erlauben-Regel gibt, ist nur noch erlaubt, was eine Erlauben-Regel trifft. Freigabelisten verschiedener Bereiche (alle, Gruppe, Nutzer) **vereinigen** sich — eine globale Liste plus eine Gruppenliste ergibt die Summe. Die Chips über der Tabelle zeigen je Art und Handlung, ob sie *offen*, *nur Sperren* oder *Freigabeliste* ist.
- **Schalten setzt Sehen voraus:** Was ein Nutzer nicht sieht, schaltet er nicht. Umgekehrt lässt sich Schalten sperren, obwohl Sehen erlaubt bleibt (der Nutzer sieht die Senke, kann aber nichts darauf schalten).
- **Wo es wirkt:** in den Listen der Quellen und Senken (X/Y-Panel, Kreuzschiene, Bouquets, Tag-Schaltung), im Graph des Flow-Editors (nicht sichtbare Ein- und Ausgänge und deren Kanten fehlen) und beim Schalten und Trennen selbst (die Antwort ist *403 forbidden* mit Begründung) — auch beim Schalten auf einen Workflow-Eingang.
- **Wer ausgenommen ist:** Konten mit dem Recht *configure* (Engineering), die Dienst-Konten der Nodes und der Support-Zugang unterliegen den Regeln nicht — sonst könnte man sich aussperren oder Nodes in ihrer Arbeit behindern.
- **Wirkung prüfen:** Unten im Reiter zeigt die Vorschau für einen gewählten Nutzer, welche Quellen und Senken er sieht und schaltet, **mit der Regel, die entscheidet**. Das ist der schnellste Weg, eine neue Regel zu kontrollieren.
- Löscht man einen Nutzer oder eine Gruppe, verschwinden ihre Regeln mit. Änderungen an den Regeln stehen im Änderungsprotokoll.
- **Grenzen:** Die Regeln gelten für die Listen der Quellen/Senken, den Graph und das Schalten. Andere Ansichten, die Nodes direkt auflisten (z. B. die Instanzen-Übersicht), blenden nichts aus. Ein Nutzer mit direktem Zugriff auf die Node-Oberfläche (Panel eines Nodes) wird davon nicht gebremst — dafür bleiben die Rollenbindungen zuständig.

## 10c-3c. Multiviewer: Layout, Pegel, Raster, Kacheln schalten

Der Node **Multiviewer** stellt Quellen als Kacheln auf einem Bild zusammen (Vorschau im Panel und MXL-Programmausgang). Alles wird im Panel eingestellt und gilt nach **Speichern**. (Der **Automatic Multiviewer** zeigt dagegen ohne Einstellungen alle Quellen und hat die folgenden Funktionen nicht. Seine **Bildrate** (1, 2, 5, 10, 15, 25 Bilder/s, Standard 5) wird im Panel unter dem Bild gewählt; mehr Bilder brauchen mehr CPU.)

![Multiviewer-Editor im Raster mit Pegeln in den Kacheln und an der Unterkante](screenshots/multiviewer-editor.png)

- **Anordnung:** *Frei* (Kacheln ziehen und in der Größe ändern) oder *Raster* mit 1 bis 36 gleich großen Kacheln. Im Raster wird eine Kachel nur angeklickt, nicht gezogen.
- **Pegel an den Kanten:** **+ Pegel** legt eine Anzeige an der linken, rechten, oberen oder unteren Kante an (bis 64). Je Pegel: Audioquelle, Beschriftung, Kante, Kanäle. Die Balkenrichtung (senkrecht oder waagrecht) wird unter **⚙ Einstellungen** je Kante gewählt. Die Videofläche und das Raster rechnen den Platz der Pegel heraus; ein freies Layout wird passend verkleinert.
- **Pegel in der Kachel:** Haken **Pegel in der Kachel**. Das Bild wird seitenrichtig verkleinert, der Pegel steht links oder rechts daneben. Als Ton gilt automatisch der Ton **derselben Quelle** wie das Bild; alternativ eine fest gewählte Audioquelle.
- **Ton nach Tag/Name** (z. B. `ST-PT`): Der Pegel nimmt den Audio-Sender, dessen Name den Begriff enthält oder der ihn als Tag selbst meldet (`ST-PT` entspricht dem Tag `role.st-pt`). Mehrere Begriffe mit Komma, alle müssen passen. Bei einer Kachel hat der passende Ton der Bildquelle Vorrang, sonst gilt der erste passende im System. **Hinweis:** Tags, die nur im Flow-Editor oder in der Verwaltung vergeben wurden (auch die automatischen wie `audio.stereo`), sieht der Multiviewer hier nicht; sie wirken aber beim Schalten über das X/Y-Panel.
- **Mehrkanalton:** Pegel an den Kanten zeigen alle Kanäle (höchstens 16). In der Kachel sind es 2; wählbar sind 1, 2, 4, 6, 8 oder 16. Mit **Ab Kanal** wird ein Ausschnitt gewählt (z. B. Kanal 3–4).
- **Über X/Y-Panel schaltbar:** Die Kachel erscheint im X/Y-Panel (und im Flow-Editor als Eingang) als eigenes Ziel „Multiviewer · PiP *n*“ mit Bild und, mit Pegel in der Kachel, Ton. Eine Kachel mit **Pegel in der Kachel** ist immer schaltbar: Beim Speichern legt der Node ihre Eingänge (Bild und Ton) an. Ein Take von einer Quelle auf diese Kachel schaltet beides. **Für alle Kacheln übernehmen** überträgt die Einstellungen der gewählten Kachel auf alle.
- **Low Latency:** Das Bild folgt der Quelle schneller (gemessen auf dem Entwicklungsrechner etwa 0,2 s statt 0,3 s vom Quellwechsel bis zum Programmausgang), die Vorschau läuft mit 25 statt 5 Bildern/s; kostet mehr Rechenleistung.
- **Pegelskala:** Spitzenwert der Abtastwerte in dBFS von −60 bis 0 (grün unter −18, gelb bis −9, darüber rot) mit Spitzenwerthalter. Es ist keine True-Peak-, PPM- oder Lautheitsmessung.

![X/Y-Panel: jede Kachel ist ein eigenes Ziel, Take schaltet Bild und Ton](screenshots/multiviewer-xy-kacheln.png)

## 10c-4. Video folgt Audio (Kamera schaltet auf den Sprecher)

Für Studios mit mehreren Kameras und mehreren Personen: Wer spricht, wird im Bild gezeigt. Dazu gehören zwei Dienste, die Sie über den Katalog starten: **Video folgt Audio** (Bedienung und Schaltlogik) und **Gesichtserkennung (Video folgt Audio)** (zählt Gesichter je Kamera, erkennt keine Personen). Beide gehören in denselben Workflow wie Bild- und Tonmischer. Erscheint eine Kachel nicht im Flow-Editor, hilft ein Neustart der Instanz (löschen und neu aus dem Katalog starten); beide Dienste wählen ihren Port beim Start selbst.

**Einrichtung in drei Schritten (Kachel „Video folgt Audio“):**

1. **Geräte:** Bildmischer und Tonmischer wählen, **+ Kamera hinzufügen** und je Kamera den Kamera-Node wählen. Optional eine **Totale bei Stille** (springt nach einigen Sekunden ohne Sprecher dorthin).
2. **Personen:** **+ Person**, Namen eintragen, das **Mikrofon** (Kanal des Tonmischers) wählen und **Einrichten** drücken. Die Person spricht jetzt ca. 5 Sekunden. Danach zeigt die Kachel je Kamera ein Vorschaubild mit gelben Rahmen um die gesehenen Gesichter; der wahrscheinlichste Treffer ist grün vorgewählt. Ein Klick auf ein anderes Gesicht ändert die Wahl, eine Kamera ohne die Person lässt sich abwählen. **Übernehmen** speichert („✓ bereit: Kamera 1, Kamera 2“).
3. **Schalter:** Der große Schalter **Video folgt Audio: AN** startet den Automatismus.

**Was passiert:** Spricht eine Person länger als die Reaktionszeit (Standard 0,7 s), schaltet der Bildmischer hart auf die erste Kamera, die sie an ihrem Platz zeigt. Kurze Sprechpausen, Husten oder ein Klopfen zählen nicht. Ein Bild bleibt mindestens 2,5 s stehen, und solange dieselbe Person redet, bleibt ihre Kamera; gewechselt wird erst, wenn ihr Gesicht dort länger als 2 s fehlt und eine andere Kamera sie zeigt. Oben steht jederzeit, welche Kamera auf Sendung ist, wer spricht und was der Automat tut.

- **Übersprechen:** Ein Mikrofon, das deutlich leiser ist als das lauteste (Standard 8 dB), gilt als Übersprechen und wird ignoriert. Ein kurzer Einwurf eines anderen unterbricht das Bild nicht.
- **Mehrere reden durcheinander:** Nach 1,5 s kommt die Totale (sofern gewählt), bis wieder einer allein spricht. Ohne Totale bleibt das Bild stehen.
- **Kanal zu:** Ein stummer Kanal oder geschlossener Fader schaltet kein Bild; bei der Person steht dann **Kanal zu**. Neue Kanäle des Tonmischers sind anfangs geschlossen. Einrichten geht trotzdem.
- **Person ohne nutzbare Kamera:** Es kommt die Totale.

**Von Hand eingreifen:** Der Bildmischer bleibt frei bedienbar. Wählen Sie dort selbst eine Kamera, bleibt sie stehen, bis jemand anderes das Wort nimmt (**Handwahl bleibt stehen**). Liegt ein anderes Bild auf Sendung (Zuspieler, Grafik) oder haben Sie auf Schwarz geschaltet, wartet der Automat, bis wieder eine seiner Kameras auf Sendung ist. **Fortsetzen** übergibt sofort wieder; auch das Einschalten übernimmt das gerade laufende Bild. Die Vorschau (PST) des Mischers bleibt vom Automaten unberührt.

**Bei Ausfällen:** Liefert der Tonmischer keine Pegel, bleibt das Bild stehen (das ist keine Stille). Fällt die Kamera auf Sendung aus, kommt eine andere Kamera der Person oder die Totale. Ohne Gesichtserkennung entscheidet die Reihenfolge der Kameras. Ein misslungener Schnitt wird nach 2 s wiederholt. Störungen stehen in Rot unter dem Schalter.

**Feineinstellungen:** Sprechschwelle (dBFS), Reaktionszeit, Mindestdauer, Zeit bis zur Totalen bei Stille, Zeit bis zur Totalen bei mehreren Sprechern (0 = nie), Abstand zum Übersprechen und bei Mischern mit mehreren Ebenen die Ebene. **Test: jetzt schalten** neben jeder Kamera prüft die Verbindung zum Mischer: Achtung, das geht auf Sendung.

**Hinweise:** Die Gesichtserkennung liest die Vorschaubilder der Kamera-Nodes und braucht dafür keine Einstellung (die Kachel gibt die Kameras vor). Sie arbeitet auf CPU (zwei Bilder je Sekunde und Kamera, wenige Prozent eines Kerns je Kamera; bei ausgeschaltetem Automaten eines je Sekunde). Eine Gesichtserkennung bedient auch mehrere Automaten. Jede Instanz hat ihre eigene Einrichtung; sie bleibt über Neustart und Workflow-Stopp erhalten. Die Schaltlogik braucht – wie die Playout-Automation – ein Service-Token; beim ersten Einsatz nach einem Update den Orchestrator einmal neu starten. Der Bildmischer muss die Kameras als Eingänge haben (Verbindungen im Flow-Editor).

## 10c-5. Intercom (Sprechverbindungen für Regie, Technik, Kameras, Studio und Gäste)

Das Intercom verbindet Menschen untereinander: **Kanäle** sind gemeinsame Sprechleitungen (z. B. „Regie“, „Technik“, „Kamera“), jede **Sprechstelle** hört und spricht in den Kanälen, die ihr zugeteilt sind. Niemand hört sich selbst. Bedient wird im Browser – am Rechner wie am Handy, ohne zusätzliche Software.

Die Oberfläche kommt vom laufenden Intercom-Node. Läuft keine Instanz, meldet der Reiter das; nach dem Start der Instanz genügt **Erneut laden** bzw. ein erneuter Klick auf den Reiter.

**Einmal einrichten (Administration → Produktion → Intercom):**

1. Dienst **Intercom** über den Katalog starten (Reiter Instanzen). Er ist ein eigener Dienst: er speichert Kanäle, Teilnehmer und Gäste selbst (Datei `data/omp-intercom.json`, Pfad per `OMP_INTERCOM_DATA` änderbar) und läuft unabhängig vom Orchestrator weiter; eine Sicherungskopie liegt in der Datenbank des Orchestrators (Datensicherung) und wird automatisch zurückgespielt, falls der Dienst einmal leer startet. Ohne laufenden Dienst ist die Einrichtung nicht erreichbar (Meldung in der Oberfläche). Er braucht keine weitere Einstellung; für das Mikrofon im Browser läuft er mit HTTPS (selbst signiertes Zertifikat, einmal bestätigen). Öffnen Sie die Oberfläche über `localhost` auf demselben Rechner, nutzt das Panel einfaches HTTP – `localhost` gilt für das Mikrofon als sicher, die Zertifikats-Rückfrage entfällt.
2. **Kanäle** anlegen. Ein Kanal der Art **IFB** führt Programmton, der um einen einstellbaren Wert gedämpft wird, sobald jemand hineinspricht.
3. Die Einrichtung hat fünf Reiter. Am besten in dieser Reihenfolge: erst **Kanäle**, dann **Teilnehmer**, dann **Zuteilung**; **Panel-Vorlagen** und **Gäste** bei Bedarf. Oben stehen immer **Speichern**, **Verwerfen** und der Betriebsstatus (wie viele Teilnehmer online sind).
   - **Teilnehmer:** links die Liste (grüner Punkt = online, Punkt mit Ring = spricht gerade), rechts die Einstellungen des gewählten Teilnehmers. Art: eine **Person** (öffnet ihr Panel mit dem eigenen Konto), ein **Rollenplatz** (z. B. „Kamera 2“, an dem sich jeder mit dem Recht „Intercom nutzen“ anmelden darf), eine **Programmquelle** oder eine **Anbindung** (Hardware/MXL, s. u.). Unter **Wer sitzt hier? (Zugang)** stehen Benutzernamen und Gruppen sowie **Neuer Zugangslink**; unter **Besonderheiten** **Priorität** (0–9: Spricht jemand mit höherer Priorität, werden niedrigere im selben Kanal um 12 dB gedämpft), **Darf andere stumm schalten und Alle-Ruf auslösen** (nur Regieplätze) und **Mikrofon gesperrt, solange On Air** (Studiolautsprecher und ähnliche Plätze). Das **Panel-Layout** ist unter „erweitert“ eingeklappt: **Standard**, eine **Vorlage** (ein Layout, das mehrere Teilnehmer teilen, z. B. „Kamera“; unter **Panel-Vorlagen** anlegen) oder ein **eigenes Layout** (Seiten und Tasten anordnen, Vorschau darüber; **Aus Zuteilung neu erzeugen** liefert einen Startpunkt).
   - **Zuteilung:** eine Tabelle Teilnehmer × Kanäle. Je Zelle schaltet ein Klick **Sprechen** (🎤) oder **Hören** (🎧) um; ein Klick auf einen Namen öffnet dessen Einstellungen. So sieht man auf einen Blick, wer wo zu hören ist.

   ![Intercom-Einrichtung, Reiter Zuteilung: Teilnehmer × Kanäle mit Sprechen und Hören](screenshots/intercom-zuteilung.png)

   ![Intercom-Einrichtung, Reiter Teilnehmer: Liste links, Zugang, Besonderheiten und zugeteilte Kanäle rechts](screenshots/intercom-teilnehmer.png)
4. **Speichern** – erst damit gilt die Änderung (**Verwerfen** stellt den gespeicherten Stand her). Mit dem Recht „Intercom nutzen“ (Administration → Rechte) öffnet jede Person ihr Panel über die Kachel **Intercom** der Operator-Konsole.

**Das Panel:**

- Je Kanal eine Karte mit großer Sprechtaste: **Halten** = sprechen, **nur solange gedrückt** — Loslassen beendet es sofort; auf dem Handy öffnet ein langer Druck kein System-Menü. Wer lieber rasten möchte, schaltet oben **Rasten** ein: dann schaltet ein kurzer Tipp das Sprechen an und der nächste aus. Am Rechner: Ziffern 1–9 halten = Kanal sprechen, **M** = Mikrofon stumm.
- **Hören** schaltet einen Kanal weg, **Solo** hört nur diesen Kanal, **Pegel** und **Lage** (links/rechts) stellen die Mischung für Kopfhörer ein. Unter dem Kanal steht, wer gerade spricht.
- **Mikrofon** (oben rechts) schaltet stumm. Ist das Mikrofon gesperrt (On Air oder durch die Regie), steht das ausdrücklich dort – ein Mikrofon ist nie heimlich stumm. **Nicht stören** hält Rufe fern (Regieplätze dürfen trotzdem durch).
- **Rufen**: Beim Teilnehmer gedrückt halten, um ihn direkt anzusprechen – auch ohne gemeinsamen Kanal. Der Angerufene hört einen Rufton, sieht den Namen und kann mit **Antworten** zurückrufen. Ist er auf „Nicht stören“, meldet das Panel „nicht erreichbar“. **Alle rufen** (nur Regieplätze) spricht jeden Teilnehmer an.
- **Layout:** Wer es einrichtet, bestimmt, welche Tasten das Panel zeigt: Seiten (Reiter) mit Kanalkarten (mit Reglern), kompakten Kanaltasten, Rufen-Tasten, Alle rufen, Antworten, Mikrofon stumm und Nicht stören – mit eigener Beschriftung. Ohne Layout zeigt das Panel alle zugeteilten Kanäle der Reihe nach. Eingehende Rufe erscheinen immer oben, auch wenn der Kanal im Layout fehlt. Die Ziffern 1–9 gelten für die Kanäle der aktuellen Seite.
- Bricht die Verbindung ab, verbindet das Panel selbständig neu; eine neu geöffnete Sprechstelle startet immer ohne hängende Sprechtaste.

**Gäste:** Unter **Gäste** Namen, Gültigkeit und Kanäle wählen und **Gast-Link erzeugen**. Der Link funktioniert ohne Konto, endet von selbst und lässt sich vorher **sperren**. Abgelaufene Gäste bleiben in der Liste und lassen sich **reaktivieren** (derselbe Link). Für Gäste außerhalb des Hauses muss der Intercom-Port (HTTPS, Standard 9445) von außen erreichbar sein (Portweiterleitung, wie bei der Handy-Kamera). **Ton-Gast:** **Ton-Gast anlegen** erzeugt in einem Schritt einen Gast nur mit Ton samt Rückweg (Programmeingang) und Mikrofon (Mix-Ausgang); die Liste zeigt „Rückweg-Eingang n, Mikrofon-Ausgang m“. Danach im Flow-Editor den N-1-Ausgang des Tonmischers mit dem genannten Programmeingang und den Mix-Ausgang mit einem Mischerkanal verbinden. Dann hört der Gast das Programm und die anderen, aber nicht sich selbst.

**Gruppenruf:** Auf jeder Kanalkarte ruft **Gruppe rufen** (gedrückt halten) alle Teilnehmer dieses Kanals, ohne dass sie ihn gerade hören müssen. Nötig ist das Sprechrecht in dem Kanal. Dieselbe Funktion gibt es als Taste **Gruppenruf** im Layout-Editor und auf dem Stream Deck. In der Voreinstellung hat der Dienst je 4 Programmeingänge und Mix-Ausgänge (einstellbar).

**Programmton und Studiolautsprecher (MXL):** Der Dienst bietet **Programm n**-Eingänge (IS-05-Receiver, im Flow-Editor verbinden) und **Intercom Mix n**-Ausgänge (MXL-Sender). Ein Teilnehmer der Art **Programmquelle** mit „Programmeingang Nr.“ speist den verbundenen Programmton in seine Kanäle (mit einem IFB-Kanal wird er gedämpft, sobald jemand spricht). Ein Teilnehmer der Art **Anbindung** mit „Mix-Ausgang Nr.“ gibt aus, was er hört – z. B. an einen Studiolautsprecher oder eine Aufnahme. Anzahl der Ein-/Ausgänge: Start-Optionen des Dienstes.

**On Air:** Der Parameter **onAir** des Dienstes (von Hand oder von der Automation) und die Start-Option **On-Air-Auslöser** (Namen von Nodes, z. B. der Bildmischer: sobald einer eine Quelle im Programm hat) sperren die Mikrofone aller Teilnehmer mit „Mikrofon gesperrt, solange On Air“.

**Stream Deck:** Im Dienst-Panel der Konsole fernbedient ein Stream Deck die eigene Sprechstelle: Tasten für Mikrofon, Nicht stören, Rasten, Kanäle (halten = sprechen), Rufe und Hören; Drehgeber stellen Pegel. Das Mikrofon bleibt im Browser-Panel – dieses muss geöffnet und verbunden sein.

**Hinweise:** Auslastung: Kodiert wird je *verschiedenem* Hörsignal, nicht je Hörer (alle Zuhörer einer Partyline teilen einen Encoder), Stille wird nicht gesendet. Gemessen auf einem 1,8-GHz-Laptop unter Last: etwa 7 % eines Kerns je angemeldetem Teilnehmer; ein Server ist deutlich schneller. Die Verzögerung im Haus hängt vor allem von Browser und Audiogerät ab (Kopfhörer am Gerät, kein Lautsprecher). Gespräche werden **nicht aufgezeichnet**. Kennzahlen unter `GET /metrics` (`omp_intercom_*`); bei überlastetem Rechner meldet der Dienst einen Alarm.

**Sprechstelle lädt nicht:** Bleibt die eingebettete Sprechstelle aus, erscheint nach wenigen Sekunden an ihrer Stelle eine Erklärung mit den möglichen Ursachen (Zertifikat noch nicht bestätigt, Adresse nicht erreichbar, vom Browser blockiert) und den Knöpfen **In neuem Tab öffnen**, **Erneut versuchen** und **Trotzdem anzeigen**.

## 10c-6. PTZ-Kamera steuern (Schwenken, Neigen, Zoomen, Voreinstellungen)

Der Node **PTZ-Kamera** (`omp-ptz`) führt eine Kamera mit Fernsteuerung über das Netz (VISCA über IP, UDP-Port 52381). Je Kamera eine Instanz starten; die Kamera-Adresse steht im Feld **Ziel** (Adresse oder Name, optional `:Port`) und wird mit **Übernehmen** gesetzt. Das Feld **Kamera** zeigt oben, ob die Kamera antwortet; ohne Antwort (rot) sind alle Bedienelemente wirkungslos außer **STOPP**. Der Hinweis **Simulator** (gelb) bedeutet: es ist keine echte Kamera angeschlossen.

![PTZ-Bedienfeld: Joystick, Zoom, Geschwindigkeit, Voreinstellungen 1 bis 16 (Simulator)](screenshots/ptz-bedienfeld.png)

- **Joystick:** Maus oder Finger auf die Kreisfläche drücken und halten; je weiter außen, desto schneller. Loslassen (oder das Fenster verlassen) hält die Kamera an. Der Regler **Geschwindigkeit** begrenzt den Randwert.
- **Zoom:** **Tele +** / **Weit −** gedrückt halten.
- **Haltezeit:** Eine Fahrt gilt nur kurz und wird vom Bedienfeld laufend erneuert. Bricht die Verbindung zum Bedienfeld ab (Browser zu, Netz weg), hält der Node die Kamera nach der Haltezeit (Einstellungen, Standard 1000 ms) von selbst an.
- **Voreinstellungen:** Raster mit den Nummern 1 bis 16. Unter **Beim Klick auf eine Voreinstellung** wählen: **Abrufen** (fährt die gespeicherte Lage an), **Speichern** (speichert die *aktuelle* Lage der Kamera unter dieser Nummer, mit dem Namen aus dem Feld daneben), **Löschen**. Leere Nummern sind gestrichelt. Die Lage selbst liegt in der Kamera, der Name im Node.
- **Grundstellung** fährt die Kamera in ihre Ausgangslage; **STOPP** hält alles an.
- **Position:** Zeigt Rohwerte der Kamera (Pan, Tilt, Zoom) und die Zahl der Fehlermeldungen der Kamera, z. B. beim Abruf einer nicht gespeicherten Nummer.

**Grenzen:** nur VISCA über IP; kein Fokus, keine Blende, keine Tally-Kopplung. Die Kamera nimmt Befehle von jedem Rechner im Netz an: das Kameranetz gehört vom übrigen Netz getrennt. Mit echter Kamera noch nicht geprüft; Wertebereiche und Höchststufen sind je Modell verschieden (Einstellungen **Pan/Tilt, höchste Stufe**). Vertrag und Einzelheiten: `docs/contracts/CONTRACT-PTZ.md`.

## 10c-7. Virtuelles Studio (mit oder ohne Farbwand)

**Demo-Studios.** Zwei gezeichnete Studios (Sport am Tisch, Wetter im Stehen) erzeugt
`deno run -A docs/examples/virtual-studio/demo-studios.mjs data/media/studio` (braucht Chromium). Die Videowand ist eine grüne
Fläche: die gewünschte Quelle mit **Monitor 1** verbinden.

| Einstellung | Sport | Wetter |
|---|---|---|
| Hintergrund | `demo-sport-hintergrund.png` | `demo-wetter-hintergrund.png` |
| Kulisse | leer | leer |
| Vordergrund | `demo-sport-tisch.png` | leer |
| Hintergrund: Unschärfe / Bodenlinie | 0 % / 100 % | 0 % / 68 % |
| Monitorflächen → Erkennen | Grün | Grün |

**Weitere Sets** (Nachrichten, Talk, Wahl/Debatte, Kultur) erzeugt
`deno run -A docs/examples/virtual-studio/broadcast-sets.mjs data/media/studio`. Kulisse jeweils **leer**, Monitorflächen → **Grün**.
Im Bedienfeld stehen Bilder aus diesem Ordner mit Vorsatz, z. B. `studio/news-hintergrund.png`.

| Set | Hintergrund | Vordergrund | Monitorflächen |
|---|---|---|---|
| Nachrichten (sitzend) | `news-hintergrund.png` | `news-tisch.png` | 2 |
| Talk | `talk-hintergrund.png` | `talk-tisch.png` (Beistelltisch rechts) | keine |
| Wahl / Debatte (stehend) | `wahl-hintergrund.png` | `wahl-pult.png` | 1 |
| Kultur / Magazin | `kultur-hintergrund.png` | leer | 1 |

**Eigene Sets aus Blender.** Das Skript `docs/examples/virtual-studio/blender/omp_export.py` rendert aus einer `.blend`-Datei je
Kamera Hintergrund, Vordergrund und die passenden Werte (gerechnet auf der CPU, keine Grafikkarte nötig):

```
blender -b set.blend -P docs/examples/virtual-studio/blender/omp_export.py -- --out data/media/studio --name news --size 1920x1080
```

Im Set gilt: Was vor der Person steht (Tisch, Pult), liegt in der Sammlung **Vordergrund**. Objekte, deren Name mit **Monitor**
beginnt, werden grüne Monitorflächen (der Node nutzt zwei). Ein Leerobjekt **Person** am Standort der Füße bestimmt die Bodenlinie.
Für jede Kamera entstehen `<name>-<kamera>-hintergrund.png`, gegebenenfalls `…-vordergrund.png` und eine `.json` mit den Werten,
die im Bedienfeld einzustellen sind (Bodenlinie, Monitorflächen, Rand 20 %). `--size` ist das Format der Kamera, `--samples` die
Güte, `--camera` wählt einzelne Kameras. Die Bilder gelten für den Standort der Blender-Kamera: Schwenk und Zoom im Rand gehen,
echte Kamerafahrten nicht. Ein Beispielset baut `blender -b -P …/blender/demo_set.py -- demo.blend`.

**3D-Sets: echter Ort (Gaussian Splatting) oder glTF.** Im Bedienfeld unten **3D-Set aus Splat-Datei → Editor öffnen**. Eine
Splat-Datei (`.ply`, wie sie Aufnahmeprogramme für Gaussian Splatting ausgeben) oder ein glTF-Set (`.glb`, z. B. aus
Blender) mit **Hochladen …** ablegen oder aus der Liste **Laden**.

1. **Umsehen:** in der Vorschau ziehen dreht den Blick; W/S vor und zurück, A/D seitlich, Q/E auf und ab, Mausrad vor und
   zurück (vorher einmal in die Vorschau klicken). Steht die Szene auf dem Kopf: **Kopfüber drehen**.
2. **Boden ausrichten:** drei Punkte auf dem Boden anklicken, weit auseinander. Damit stehen Wände senkrecht.
3. **Person hinstellen:** auf den Boden klicken, wo die Person stehen soll. Was näher an der Kamera und höher als der Boden
   ist, kommt vor die Person (**Nur zeigen, was vor die Person kommt** prüft das); daraus folgt auch die Bodenlinie.
   Ist der Boden ausgerichtet, darf die Stelle hinter einem Tisch liegen; sonst eine sichtbare Stelle Boden anklicken.
4. Bei Bedarf **Bildwinkel**, **Ausblenden bis Abstand** (Störendes dicht vor der Kamera) und **Sichtweite** einstellen.
5. Namen eingeben, **Speichern und verwenden**. Unter **Gespeicherte Sets → Bearbeiten** lässt sich ein Set wieder ändern.

Gerechnet wird auf der CPU, einmal je Kamerastellung; die Sendung läuft währenddessen weiter. Eine Szene mit 1,1 Millionen
Splats braucht je Vorschaubild etwa eine halbe Sekunde. Schwenk und Zoom gehen danach im Rand wie bei Bildern, eine echte
Kamerafahrt noch nicht. Bereiche, die bei der Aufnahme kaum zu sehen waren, erscheinen verschmiert oder leer. Für
Monitorflächen nach dem Speichern eine **Freie Fläche** wählen und die Ecken ziehen.

**glTF-Sets (`.glb`)** haben y oben und bringen ihre Kamera mit; Boden ausrichten ist meist nicht nötig. Licht wird in
Blender eingebacken und das Material als **unlit** exportiert, dann erscheint es unverändert. Andere Materialien bekommen
eine schlichte Richtungsschattierung; Lampen, Spiegelungen und Normalenkarten der Datei wirken nicht. Halbdurchsichtiges
wird entweder ganz gezeigt oder ganz weggelassen. In Blender beim Export **Kameras** einschalten.

Ohne Bedienfeld geht dasselbe (nur `.ply`) mit dem Werkzeug `splatset` (aus `nodes/`, braucht `ffmpeg`):
`cargo run --release -p omp-virtual-studio --example splatset -- raum.ply out=…/data/media/studio name=raum`.
`python3 docs/examples/virtual-studio/splat-demo.py demo.ply` erzeugt einen künstlichen Raum zum Ausprobieren.

`demo-inhalt-stadion.png` und `demo-inhalt-wetterkarte.png` sind Beispielbilder für die Videowand. Mit **Speichern** unter
„Voreinstellungen“ lässt sich jeder Stand unter einem Namen ablegen.

**Die virtuelle Kamera folgt der echten.** Wähle unter „Kamerabewegung“ **Aus dem Bild**. Das Studio verfolgt Stellen im echten
Hintergrund (die Person zählt nicht) und bewegt die virtuellen Ebenen bei Schwenk und Zoom mit. Halte die Kamera ruhig in der
Ausgangsstellung und drücke **Nullstellung setzen**. Das klappt am besten mit Stativ und einem Raum mit Struktur; in der Hand stimmt es
nur ungefähr. Eine einfarbige grüne Wand bietet nichts zum Verfolgen: klebe Markierungen in einem zweiten Grünton auf. Steht im
Bedienfeld „Zu wenig Struktur“, bleibt die letzte Lage stehen.

**Kamera mit dem PTZ-Node fahren.** Unter „Kamerabewegung“ zeigt das Bedienfeld eine Adresse (zum Beispiel `127.0.0.1:52381`). Trage
sie im Bedienfeld eines Nodes **PTZ-Kamera** als Ziel ein. Joystick, Zoom, Voreinstellungen und Stream Deck bewegen dann die virtuelle
Kamera.

**Kein Bild?** Passt das Kamerabild nicht zum Studio (Größe oder Bildrate), steht das an der Leitung im Flow-Editor (rot mit ⚠), an der
Kachel, in der Alarmleiste und in der Diagnose des Nodes. Ein Klick auf das ⚠ öffnet die Diagnose.

Der Node **Virtual Studio** (`omp-virtual-studio`) setzt die Person vor der Kamera in ein gerechnetes Studio, ohne Grafikkarte. Je Kamera eine Instanz starten, im Format der Kamera; Kamerabild und Ton wie bei jedem Node verbinden, den Ausgang in Mischer oder Viewer legen.

**Rechenleistung:** Die Bildberechnung verteilt sich auf mehrere CPU-Kerne (Instanz-Option **Threads für das Bild**, leer = die Hälfte der Kerne, höchstens 4). Mit Personenerkennung rechnet der Node ohne Vorgabe auf einem Kern. Die Zeile im Panel („… ms je Bild · … % der Bildzeit · … Bilder ausgelassen“) zeigt, ob es reicht; die Prozentzahl unter **Instanzen** ist der Anteil am ganzen Rechner und sagt darüber nichts.

**Mit Farbwand einrichten**

1. **Automatisch** drücken, oder **Farbe aus dem Bild wählen** und im Bild auf die Wand klicken.
2. Ansicht **Matte** wählen: Die Person muss ganz weiß sein, die Wand ganz schwarz. Graue Wand: **Toleranz** erhöhen. Löcher in der Person: Toleranz senken.
3. Ist die Wand ungleich beleuchtet: Person aus dem Bild gehen lassen und **Leere Wand aufnehmen**. Nach einer Änderung an Licht oder Kamera neu aufnehmen.
4. Stehen Stative oder die Studiodecke im Bild: **Rand abdecken**.

Die Ansichten **Programm / Kamera / Matte** gelten nur für das Kontrollbild. Auf dem Ausgang liegt immer das Programm. Liest niemand am Ausgang (kein Mischer, Viewer o. Ä.), rechnet der Node zum Sparen nur jedes 5. Bild; das Kontrollbild zeigt dann unten „Reduzierte Bildrate — am Ausgang liest niemand“.

**Ohne Wand:** Betriebsart **Ohne Wand** trennt Person und Raum per Bilderkennung. Das reicht für Moderation und Gespräch bei ruhigem Bild. Haare und schnelle Hände werden weicher und ungenauer als mit Farbwand, und was die Person in der Hand hält, kann verschwinden. Fehlt die Modelldatei, ist die Taste gesperrt; die Technik holt sie einmal mit `make studio-model`.

**Studio:** **Hintergrund** (ganz hinten), **Kulisse** (dazwischen) und **Vordergrund** (vor der Person) haben je eine Tiefe; dadurch verschieben sie sich bei Kamerafahrten verschieden stark. Eigene Bilder (PNG, JPEG) kommen mit **Hochladen …** unter der jeweiligen Auswahl dazu (Ablage im Dateispeicher unter `studio/`, sie stehen dann auch im Reiter **Dateien**); Kulisse und Vordergrund als PNG mit Transparenz. **Entfernen** legt das gewählte Bild in den Papierkorb, die betroffene Ebene springt auf die Vorgabe. Auch im Reiter Dateien abgelegte oder ersetzte Bilder übernimmt der laufende Node nach wenigen Sekunden. Nötig sind die Rechte „Dateien hochladen“ bzw. „Dateien löschen“. Liegt der Medienordner der Instanz in keinem beschreibbaren Ort auf dem Orchestrator-Rechner, sind die Knöpfe gesperrt. **Kamerabild, unscharf** zeigt den echten Raum weichgezeichnet. Die Person selbst wird nie verschoben oder skaliert.

**Monitorflächen (Studiomonitor, Rückprojektion)**

Grüne oder blaue Flächen **im Hintergrundbild** können ein weiteres Live-Bild zeigen.

1. Im Flow-Editor die Quelle mit dem Eingang **Monitor 1** (bzw. **Monitor 2**) des Studios verbinden. Größe und Bildrate der Quelle sind frei.
2. Im Kasten **Monitorflächen** bei **Erkennen** die Farbe der Fläche wählen (**Grün** oder **Blau**). Die Ecken werden gefunden; das Bild sitzt
   perspektivisch darin. Zum Ausprobieren gibt es den Hintergrund **Studiowand mit Monitoren** (Kulisse auf **leer** stellen).
3. Passt es nicht: **Ecken bearbeiten**, die vier Punkte im Bild ziehen und **Speichern** (**Abbrechen** verwirft, **Automatisch** sucht neu).
4. **Freie Fläche** braucht keine Farbe: nur die vier Ecken setzen.

Person, Kulisse und Vordergrund verdecken die Fläche; auch Dinge, die im Hintergrundbild vor dem Monitor stehen, bleiben stehen. Schwenk und
Zoom der Kamera nehmen den Monitor mit. **Bild** wählt zwischen **Füllend beschneiden** und **Auf die Ecken strecken**. Ohne Quelle bleibt die
Fläche dunkel wie ein ausgeschalteter Monitor. Hinweis: Die Fensterwand (Kulisse ab Werk) verdeckt große Teile des Hintergrunds.

**Kamera**

- **Von Hand:** im Feld ziehen oder Regler nutzen; **Fahrzeit** bestimmt, wie weich die Fahrt ist.
- **Langsam pendeln:** ruhige Eigenbewegung.
- **Folgt der Person:** Geht die Person zur Seite, bewegt sich der Hintergrund leicht dagegen.
- **Kameradaten (UDP):** für Schwenkköpfe und Sensoren, die FreeD D1 senden. Bildwinkel und Zoomwerte eintragen, dann **Jetzige Lage als Bezug**. Noch nicht mit echten Geräten geprüft.

**Voreinstellungen** speichern den ganzen Stand unter einem Namen (**Speichern**). Regler wirken sofort und bleiben über Stopp und Start des Workflows erhalten.

**Rechenlast:** Unter dem Bild stehen Rechenzeit je Bild und ausgelassene Bilder. Steigt die Zahl der ausgelassenen Bilder, ein kleineres Format wählen, die Kamera stehen lassen oder **Erkennung jedes n-te Bild** auf 2 stellen. Sieht niemand zu, geht der Node in den Sparbetrieb.

## 10d. Playout-Workflow „Playout MXF“ (Player, Mischer, Monitor)

Der Workflow **Playout MXF** (Reiter Workflows, nach dem Anlegen im Zustand „gestoppt“) enthält:
zwei **Kanal-Player** (A/B), eine **Live-Quelle** (Testbild mit Ton), **Bildmischer**, **Tonmischer**,
**Audio-Monitor**, **Viewer** und die **Playout-Automation** — ohne Grafik. Programmformat 720p25; der
Bildmischer ist mit dem Viewer verbunden. Die Playlist ist als Beispiel mit sechs Events belegt: MXF-Clip und
Live-Quelle im Wechsel, mit den Übergängen Cut, Fade-Cut und Cut-Fade. Sie bleibt über Neustarts erhalten
(der Workflow hat dafür einen Channel „Playout MXF“, der an die Rolle gebunden ist).

**Starten und abspielen**

1. Workflow **starten**. Die Automation belegt ihre Ziele selbst anhand der Rollen (erster Kanal-Player =
   Kanal A, zweiter = Kanal B, Bildmischer, Tonmischer, Grafik falls vorhanden; Panel-Bereich „Ziele“,
   dort weiter änderbar).
2. In der Operator-Konsole (oder im Panel der Automation) im Bereich **Playlist** mit **＋** ein Event
   anlegen, als Medium die MXF-Datei wählen (Dateiliste des Kanal-Players, `OMP_MEDIA_DIR`), und im Reiter
   **Audio** bei Bedarf die Zuordnung wählen (Standard für MXF: „Stereo“).
3. **TAKE** bzw. ▶ beim Event drücken. Der Viewer zeigt das Programmbild.

**Übergänge** (Reiter Inhalt/Timing des Events, Auswahl „Übergang“, gilt beim Auftakt des jeweiligen Events):

| Übergang | Wirkung |
|---|---|
| Cut | harter Schnitt |
| Mix | Überblendung (Dauer in Frames einstellbar) |
| V-Fade | das bisherige Bild blendet über Schwarz aus, danach blendet das neue auf (Dauer in Frames einstellbar) |
| Fade-Cut | das bisherige Bild blendet über die Dauer auf Schwarz, danach steht das neue hart da |
| Cut-Fade | hart auf Schwarz, das neue Bild blendet über die Dauer auf |

**Quellenwahl im Live-Event:** Der Typ **Live-Quelle** listet **alle** sichtbaren Videoquellen des Systems als „Node · Sender“ — auch Ausgänge anderer Workflows/Regieplätze und Geräte-Gateways (z. B. DeckLink, ST 2110); Offline-Quellen sind gekennzeichnet. **Live nach Tags** wählt dagegen per Tag; die Felder bieten dazu ein Dropdown „+ bekanntes Tag …“. Quellen auf anderen Hosts sind nur wählbar, wenn ihr Signal dort über ein Gateway im lokalen MXL-Bereich des Players ankommt.

**Grafik-Children:** Bei den Typen Grafik/Logo/Branding wählt das Dropdown die Vorlage des Ziel-Grafikknotens (Ziel „Grafik“); die Daten werden mit den Vorgabewerten der Vorlage vorbelegt. Unter den Auswahlfeldern erscheint der **Editor zur Vorlage**: ein Feld je Eintrag des Vorlagen-Schemas (Text, Zahl, Ja/Nein-Schalter, Auswahlliste, Farbwähler; Listen/Objekte als JSON), Pflichtfelder mit *. Beim Zeigen einer Grafik stellt die Automation den **Downstream-Keyer des Ziel-Bildmischers** selbst auf Fill+Key des Ziel-Grafikknotens und schaltet ihn ein (bereits passende Einstellungen bleiben unverändert). Ein von Hand gewählter anderer Keyer-Eingang wird dabei überschrieben.

**Zeitangaben:** Dauer, Verzögerung und „Vor Ende“ werden als **HH:MM:SS.FF** eingegeben (auch „MM:SS.FF“ oder „SS.FF“; Bilder 00–24 bei 25 fps) und so auch in der Playlist angezeigt.

**Live-Quelle in der Playlist:** Die Quelle wird per Tag (`source.live`) gewählt, nicht per Sender-ID; die
Playlist funktioniert deshalb auch nach einem Neustart der Live-Quelle.

**Dateiende:** Der Kanal-Player wiederholt eine Datei nach ihrem Ende **nicht** mehr, sondern zeigt das leere Bild, bis die Automation das nächste Event lädt (Loop nur mit `OMP_LOOP=1`).

**Optik:** Das Panel des Audio-Monitors (Quellwahl, Abhör-Knopf, Poti, Pegel, Schnellwahl, Kanalmodus, Kopfhörer-Ausgleich, A/V-Sync) ist kompakt in derselben **Konsole-2-Optik** wie die Mischer gehalten; die **klassische** Oberfläche des Audiomischers ist farblich und in den Bedienelementen daran angeglichen.

**Ausgangsgruppen hören:** Im Panel des **Audio-Monitors** über das Dropdown **Gruppenwahl** die gewünschte
Quelle wählen — jeder Kanal-Player bietet dort seine Audio-Gruppen an („… Audio“ = Programmton, danach
„… Audio Hörfilm/AD“, „… Originalton“, „… Dolby E“, „… Audio 5.1 Diskret“). Das Audio wird direkt im
Browser abgespielt. Mehr Kanäle gleichzeitig mischt der Tonmischer (Kanäle dort hinzufügen und die
Gruppen als Quelle wählen); er folgt dem Bildmischer nur, wenn die Quelle als Gruppe (Video + Audio) bekannt
ist — Kanal-Player melden dafür ihre Audio-Gruppen als zusammengehörig.

**Wo werden die Ausgabegruppen festgelegt?** Welche Gruppen es gibt (Programmton, Hörfilm/AD, …), definiert
**Admin → Audio-Ausgabe**; pro Event wählt der Reiter **Audio** die Zuordnung der Quellspuren. Der **Tonmischer**
startet **leer und frei konfigurierbar** (z. B. nur Stereo, ohne Playout-Automation). Über den Knopf
**Ausgabegruppen** in der Kopfleiste legst du bei Bedarf **je Ausgabegruppe einen Kanal** an (Erwartung
`role.<Gruppe>`); bestehende Kanäle bleiben unberührt. Es wird nichts automatisch angelegt.

**Szenen und Automatik (Tonmischer):** Mix einstellen → in der Kopfleiste **● Szene speichern** → im Dialog
**Global → Szenen** pro Szene im Feld **automatisch bei** eine Videoquelle wählen: Sobald diese im Programm ist, wird die
Szene aktiv (**— nur manuell —** schaltet das ab). Freie Mehrfach-Zuordnungen stehen im Reiter „Video → Audio“.

**Hinweise**

- Die Automation sucht ihre Ziele jetzt in der Node-Liste des Orchestrators, nicht nur in der lokalen
  Registry: Player und Mischer auf einem **anderen Host** erscheinen dadurch in der Zielauswahl.
- Für Workflows auf Remote-Hosts lässt der Host-Agent jetzt auch die Bildraten-Variablen (`OMP_FRAMERATE_NUM/DEN`), die Mischer-Ebenen und die Ziel-Variablen der Automation durch; vorher scheiterte der Start eines Workflows mit Programmformat auf einem Remote-Host mit „extraEnv key … not allowed“. Host-Agents nach dem Update neu starten (`make hosts`).
- **Leistung:** Die Medien-Nodes laufen als Release-Build (`make nodes`), das Programmformat ist 720p25. Gemessen beim Kanal-Player mit einer 1080i-MPEG-2-Datei: Release spart nur etwa 5 % gegenüber Debug, weil die Arbeit in GStreamers C-Code läuft; 720p statt 1080p etwa 15 %. Den größten Teil kostet die Dekodierung des 1080i-Materials samt Deinterlacing. Mit der Einstellung **Deinterlacing-Verfahren** (Gruppe *Leistung*, Kanal-Player, MXF-Player direct und Normalizer; `OMP_DEINTERLACE_METHOD`) lässt sich die Methode ändern: `greedyh` (Standard) ist der teuerste Schritt — bei 1080i-MPEG-2 etwa doppelt so viel Rechenzeit wie das Dekodieren —, `linear` oder `vfir` kosten nur einen Bruchteil davon. Seit 07.12. verteilen die MXF-Player Dekodieren, Deinterlacen und Wandeln auf eigene Threads.
- Läuft die Automation auf einem anderen Host als der Player, liest die Dateiauswahl die Dateien des
  Players (Kanal A); die Datei muss dort unter `OMP_MEDIA_DIR` liegen.

## 10d-2. Demo-Kanal „Demo-Kanal“ mit den Audioprogrammgruppen

`python3 tools/demo-playout/setup.py --start` (bei vorhandener Demo zusätzlich `--recreate`) legt den Workflow **Demo Playout**, den Channel **Kanal 1** und eine Beispiel-Playlist an (Sendungskennung mit Uhr, Magazin-Clip, Live-Schalte mit Lower Third, zwei Werbeblöcke, Trailer).

Am **Tonmischer** entstehen vier Ausgänge (Gruppen-Busse, je ein eigener Sender): **Stereo Programmton**, **5.1 Programmton**, **Stereo Originalton**, **Stereo Audiodescription**. Je Gruppe und Kanal-Player gibt es einen Kanalzug (Quelle = Gruppen-Sender des Players, folgt dem Bild, nicht auf dem Master) — im Programm hörbar ist immer nur der Player, der gerade sendet. Der Magazin-Clip `Demo-12ch.mxf` hat 12 Spuren (je Spur ein eigener Ton) und nutzt die Zuordnung **„komplett“**: Spuren 1–2 Stereo-PT, 3–8 5.1-PT, 9–10 Stereo-OT, 11–12 Stereo-AD.

Die Gruppennamen und die Zuordnung „komplett“ stehen in **Admin → Audio-Ausgabe** (globale Einstellung; die Gruppen „Dolby E“ bleibt unverändert vorhanden, wird im Demo-Mischer aber nicht verwendet).

## 10d-3. Werbeblöcke kennzeichnen (SCTE-35 / SCTE-104)

Wenn der Sendeweg wissen muss, wo ein Werbeblock beginnt und endet, leitet die Playout-Automation die Marker aus der Playlist ab.

1. **Events klassifizieren:** Im Event-Editor (Reiter Allgemein) bei **Werbe-Klasse** *Spot (commercial)* oder *Promo* wählen — aufeinanderfolgende Spots/Promos bilden **einen Block**. Mit *Block-Anfang* / *Block-Ende* legst du Grenzen ausdrücklich fest; ein Event ohne Klasse beendet den Block. In der Playlist sind Block-Events am rechten Rand orange markiert; der Hinweistext nennt Position und Gesamtdauer (z. B. „Werbeblock 2/3 · 00:00:30:00“).
2. **SCTE-Node starten:** den *SCTE-35 Generator* als Rolle in **denselben Workflow** wie die Playout-Automation aufnehmen (die Automation darf nur Nodes ihres Workflows steuern; sonst melden die Marker „403“). Unter **Admin → Einstellungen → omp-scte35** wählst du die Ausgabe: *SCTE 104 als ANC-Flow* (erscheint als NMOS-Sender „… ANC (SCTE 104)“ und lässt sich wie ein Videosignal verbinden, die Bildrate muss zum Video passen), *Transportstrom-Ziel* (`udp://host:port` oder `srt://…`) und/oder ein UDP-Ziel für den rohen Abschnitt.
3. **Kennzeichnung einschalten:** Im Panel der Playout-Automation den Bereich **Werbeblöcke (SCTE)** öffnen, *Werbeblöcke automatisch kennzeichnen* anhaken, den SCTE-Node wählen und den **Vorlauf** einstellen (Standard 4000 ms, mindestens 1000 ms). Standard ist *aus*.

**Was gesendet wird:** Das Event **vor** dem Block sendet das *Out* (mit Gesamtdauer und Auto-Return) um den Vorlauf vor dem Schnitt, das **letzte Block-Event** das *In* um den Vorlauf vor dem Ende. Beginnt der Block ohne Vorgänger (erstes Event, Sprung), kommt das *Out* sofort. Wird ein laufender Block verlassen (Skip, Take, Stop), nimmt die Automation ihn zurück. Bei eingeschalteter Kennzeichnung schneidet jedes Event genau an seinem nominalen Ende (kein Taktverzug). Die Marker erscheinen als Child Events `ad-pre-…`, `ad-out-…`, `ad-in-…`, `ad-close-…` und im Verlauf des SCTE-Nodes. Zum Ausprobieren kann man am SCTE-Node die Methoden `splice.out` / `splice.in` direkt aufrufen.

**Grenzen:** Eine Gegenprüfung mit einem realen Inserter/Injector steht aus. Verschlüsselung, Komponenten-Splices und der Empfang von SCTE als Auslöser gibt es nicht. Test-Muster-Events erscheinen im Programmbild bis zu ~0,3 s nach dem Schnitt (bekannte Eigenschaft der Testmuster, Dateien sind bildgenau).

## 10d-4. Mehrere Playout-Channels betreuen (Mehrkanal-Übersicht)

Sind Ihnen mehrere Playout-Channels zugewiesen, weist der Techniker Ihnen den Dienst **Mehrkanal-Platz** (Katalog: `omp-channel-desk`) wie jede andere Konsole zu. Er zeigt nur die Channels, die Sie bedienen dürfen. Jeder Channel hat eine Kachel mit Sendestand, Restzeit, Zeitleiste (10/30/60 Minuten) und Kennzahlen; die Ampel zeigt, ob er läuft, auf Bedienung wartet oder Aufmerksamkeit braucht.

- **Gesamt-Timeline:** Der Knopf *Gesamt-Timeline* legt alle Channels als Spuren untereinander auf eine gemeinsame Uhrzeit-Achse; die rote Linie ist „jetzt“. So sieht man, welche Events gleichzeitig laufen oder enden.
- **Zähler und „Nächste Handlung“:** Jede Kachel zeigt *Next Live*, *Next Manual* und *Next Missing* mit Restzeit. Die Leiste „Nächste Handlung“ (und die Pille oben rechts, auch beim Bearbeiten) nennt über alle Channels, wann als Nächstes etwas von Hand zu tun ist — etwa einen externen Regieplatz zu starten. Gelb unter einer Minute, rot unter 15 Sekunden oder wenn der Channel bereits wartet.
- **Optionen:** *Warnungen* färbt Events mit Sendeplan-Warnungen oder fehlgeschlagenen Child Events orange; *Child Events* zeigt Grafiken, Trigger und Audio als Spuren unter den Events.
- **Gruppen-Start:** Channels ankreuzen, dann *Next*, *Take*, *Next Live*, *Hold* oder *Auto* — wirkt auf alle gewählten Channels, bei mehr als einem nach Rückfrage.
- **Bearbeiten und Wechseln:** *Bearbeiten* öffnet die volle Playlist des Channels; die Leiste oben schaltet mit einem Klick (oder **Alt+←/→**, **Alt+1…9**) zu einem anderen Channel, **Alt+0** zurück zur Übersicht. Die Restzeit der anderen Channels bleibt dort sichtbar.

## 10e. Cloud-Ressourcen, Kosten und Autoscaling

Der Tab **Cloud** zeigt, ob zusätzliche Rechenleistung in einer Cloud gemietet werden kann, was das kostet und wann das passiert. Ohne konfigurierten Anbieter zeigt der Tab eine **Demo-Seite mit Beispieldaten** (deutlich als „DEMO“ gekennzeichnet, nur lesend, nichts wird gemietet oder abgerechnet); alles läuft wie bisher lokal. Ein Anbieter wird vom Betreiber über Umgebungsvariablen eingerichtet (`docs/betrieb/CLOUD-AWS.md`); zum Ausprobieren gibt es einen **Simulations-Anbieter** (`OMP_CLOUD_PROVIDER=mock`), der nichts mietet und nichts kostet.

**Wichtig:** Alle Beträge sind **Schätzungen** aus Preisliste × Laufzeit — nicht die Abrechnung des Anbieters. Datentransfer und Speicher sind nicht enthalten.

![Cloud-Tab: geschätzte Kosten gegen den Deckel, Vorschlag zur Bestätigung, gemietete Hosts, Reservierung, Aktionsprotokoll und Autoscaling-Regeln (Simulations-Anbieter)](screenshots/cloud.png)

- **Kosten (geschätzt):** je Pool heute und im Monat: angefallen, Hochrechnung (laufende Hosts bis zum Ende der Periode) und der **Budgetdeckel**. Ist die Hochrechnung über dem Deckel, wird der Balken rot.
- **Gemietete Hosts:** Zustand (startet → wartet auf Host-Agent → bereit → wird geleert → beendet). **Abbauen** sperrt neue Platzierungen auf dem Host und beendet ihn, sobald nichts mehr auf ihm läuft.
- **Kapazität reservieren:** Pool, Anzahl und Zeitraum wählen; **Kosten vorab** zeigt die Schätzung (inklusive Boot-Vorlauf und Abbau). Der Cloud-Host wird rechtzeitig vor dem Beginn hochgefahren und nach dem Ende geordnet abgebaut. Eine Reservierung ist eine Zusage, Geld auszugeben: es erscheint eine Rückfrage.
- **Im Scheduler:** Läuft die Planung in einen Engpass (CPU/RAM/GPU), zeigt der Scheduler eine Zeile „☁ Cloud-Vorschlag … ca. X €“ mit **Reservieren**.
- **Autoscaling-Regeln (je Pool):** Standard **Aus**. *Nur vorschlagen* erzeugt bei anhaltend hoher Auslastung einen Vorschlag, den du **annimmst oder verwirfst**. *Automatisch* fährt selbst hoch — dafür ist ein **Tages- oder Monatsdeckel Pflicht**. Hochgefahren wird erst nach anhaltender Überschreitung (Zeitangabe), mit Mindestabstand zwischen zwei Schritten und höchstens so vielen Zusatzhosts wie eingestellt. Abgebaut wird nach anhaltend niedriger Last, und nur Hosts, auf denen nichts mehr läuft.
- **Der Budgetdeckel ist hart:** Er verhindert jedes weitere Hochfahren (auch Reservierungen), **schaltet aber nie eine laufende Sendung wegen Kosten ab**. Eine Blockade steht im Aktionsprotokoll. Der Deckel rechnet einen neuen Host bis zum Ende der Periode; ein Monatsdeckel am Monatsanfang kann deshalb früh greifen.
- **Aktionsprotokoll:** jede Aktion des Controllers (hochfahren, abbauen, vorgeschlagen, Budget blockiert) mit Begründung; zusätzlich im Audit-Log.

## 10f. Playout-Puffer (Ausgangs-Anker eines Workflows)

Der **Playout-Puffer** steht am Ende eines Workflows (vor Gateway, Aufzeichnung oder Viewer). Er hält Bild und Ton um eine
einstellbare Zeit zurück und schreibt sie als eigene Flows weiter. Der Zweck: **Ausfälle davor sollen den Ausgang nicht
abreißen** — ein abgestürzter oder umgeschalteter Node, eine Standby-Übernahme, ein Neustart.

**Einbauen:** im Workflow-Designer „+ Playout-Puffer“ hinzufügen und die letzte Rolle auf ihn verbinden (eine Verbindung
genügt, sie verbindet Bild **und** Ton). Die Rolle ist fest verankert (Schloss statt „×“) und nicht löschbar; im Feld
**Puffer (ms)** steht die Tiefe dieses Workflows (leer = 2500). Fehlt der Puffer in einem Workflow, warnt die Start-Vorschau.
Das Rollen-Format legt die Auflösung/Bildrate des Ausgangs fest wie bei Scaler und Quelle.

**Das Panel** zeigt:

* **Zustand:** *Vorlauf* (der Puffer füllt sich, der Ausgang zeigt Schwarz/Standbild), *Läuft* (Normalbetrieb, der Ausgang ist um die
  Puffertiefe verzögert), *Überbrückung* (der Eingang liefert nichts mehr und der Puffer ist aufgebraucht — der Ausgang hält Standbild oder
  Schwarz und sendet Stille, bis wieder genug neues Material da ist).
* **Balken Bild/Ton/Speicher:** Füllstand gegen die Zieltiefe, belegter Speicher gegen die Obergrenze (orange ab 80 %, rot ab 95 %).
* **Einstellungen** (mit „Übernehmen“): *Puffertiefe* (ms), *Wiederaufnahme nach* (ms; nach einem Ausfall, der länger als der Puffer
  dauerte, wird erst nach so viel neuem Material wieder gesendet; leer = Puffertiefe), *Wiederauffüllen* (‰ der Abspielgeschwindigkeit),
  *Bei Ausfall zeigen* (letztes Bild / Schwarz).
* **Zähler:** Ausfälle, Wiederaufnahmen, Haltebilder, verworfene/übersprungene Bilder, neu ausgerichteter Ton, Zeitsprünge im Eingang, Eingang neu aufgebaut.

**Was bei einem Ausfall passiert:** Ein Ausfall, der kürzer ist als die Puffertiefe, bleibt **unsichtbar** (das bereits gepufferte
Material wird weitergesendet; danach springt das Bild über die Lücke). Dabei schrumpft die Verzögerung um die Ausfalldauer; der Puffer
baut sie anschließend mit der *Wiederauffüll-Rate* (Standard 1 %: ein Bild doppelt je 100 Bilder, der Ton unmerklich gedehnt) wieder auf.
Ein längerer Ausfall führt in die *Überbrückung*; der Ausgang bleibt dabei durchgehend am Leben (Bild- und Ton-Takt laufen weiter).
Der Puffer baut einen still gewordenen Eingang selbst neu auf (nach 3 s ohne Daten, mit wachsender Wartezeit bis 4 s).

**Mehrere Spuren:** Mit *Bildspuren* (1–8) und *Tonspuren* (1–16) — Startwert `OMP_VIDEO_TRACKS`/`OMP_AUDIO_TRACKS`, zur Laufzeit im Panel
änderbar — bekommt der Puffer je Spur einen eigenen Empfänger und Sender („Video“, „Video 2“, …; „Audio“, „Audio 2“, …). Alle Spuren laufen
im selben Takt und mit derselben Tiefe, Bild und Ton bleiben zueinander ausgerichtet; jede Spur hat ihren eigenen Ring (Speicher wächst mit der
Bildspurzahl). Eine unverbundene Spur zeigt Haltebild/Schwarz bzw. Stille, ohne die anderen zu stören; fällt die Quelle einer Spur aus, läuft nur
diese aus ihrem Puffer. Das Panel listet alle Spuren (Verbindung, Füllstand, Speicher). Beim Verkleinern der Spurzahl wird der Speicher der
entfernten Spuren sofort frei; Spur 1 bleibt immer.

**Delay-Ausgleich:** Setzt ein Workflow ein Ziel-Latenzbudget, weist der Orchestrator den Ausgleich dem Puffer zu (er sitzt am Pfadende);
der Ausgleich wird zur Tiefe addiert, Bild und Ton verschieben sich gemeinsam.

**Grenzen:** Der Puffer arbeitet auf unkomprimierten MXL-Frames; eine Variante auf komprimierten Paketen (SRT/WebRTC-Ausgang, Schnitt an
Schlüsselbildern) ist nicht umgesetzt. Speicherbedarf ≈ Tiefe × Bildgröße (1080p25 bei 2,5 s ≈ 0,45 GiB), begrenzt durch die
*Speichergrenze*. Die im Katalog hinterlegte Latenz (63 Bilder) gilt für 25 Bilder/s und die Standardtiefe. Ton-Kanalzahl und -Abtastrate
sind pro Workflow fest (Standard 2 Kanäle, 48 kHz).

## 10g. Stream Deck als Bedienpult (Tasten, Dials, Streifen)

Ein angeschlossenes **Stream Deck** bedient dieselben Node-Oberflächen wie die Maus — jede Taste ruft genau den Befehl auf, den auch der
Bildschirmknopf auslöst, und zeigt denselben Zustand (on-air rot, Preset grün, Cue orange). Unterstützt sind **XL** (8×4 Tasten), **„+“**
(4×2 Tasten, 4 Dials, Touch-Streifen), **„+ XL“** (9×4 Tasten, 6 Dials, Touch-Streifen) und die 15-Tasten-Modelle. Die Screenshots
unten stammen aus dem **Simulator** mit dem Workflow „MINI REGIEPLATZ“ (Bildmischer, Audiomischer, Grafik, Quellen, Viewer, Audio-Monitor,
Kamera-Gateway) — die Tasten zeigen, was ein echtes Gerät zeigt.

![Operator-Konsole mit dem Workflow MINI REGIEPLATZ: acht Kacheln, oben rechts „Alle anordnen“ und „Stream Deck“](screenshots/operator-konsole-mini.png)

**Voraussetzungen:** Chrome oder Edge am Desktop (Firefox/Safari bieten kein WebHID), die Seite über `https://` oder `localhost`,
die Herstellersoftware des Geräts **geschlossen** (sie hält das Gerät exklusiv). Unter Linux einmalig am Bedienplatz-Rechner
(dort, wo das Gerät steckt und der Browser läuft — nicht zwingend der OMP-Server):
`make streamdeck-udev` (oder `./install.sh --streamdeck-udev`), danach das Gerät einmal abziehen und wieder anstecken.

**Gerät gedreht aufgestellt:** Steht das Gerät auf dem Kopf (z. B. beim Stream Deck + / + XL mit den Drehreglern oben), schalte im Stream-Deck-Panel **Gerät um 180° gedreht** ein. Der Browser merkt sich die Wahl; ein verbundenes Gerät wird dabei neu geöffnet. Bilder, Tastenreihenfolge, Dials und Touch-Streifen drehen sich mit, Tasten und Regler behalten ihre Funktion.

**Geteiltes Deck (Split, nur XL und + XL):** Hast du mehrere Node-Oberflächen als Tabs offen, kannst du das Deck teilen und so zwei Dienste gleichzeitig bedienen. Die Taste **Split** (◫) ist die letzte Taste der Kopfzeile; bei kleineren Geräten (+, 15 Tasten) gibt es sie nicht.

- **Links (Bernstein) = fixiert:** Dieser Dienst bleibt stehen, egal welchen Tab du wählst. **Rechts (Blau) = folgt** dem aktiven Tab/Fenster. Am XL sind es 4 + 4 Spalten, am + XL 4 + 5 Spalten; die Dials werden geteilt (+ XL: 1–3 links, 4–6 rechts, mit Farbleiste im Streifen).
- **Einschalten:** **Split** drücken — der gerade aktive Tab wird links fixiert, rechts folgt der nächste Tab, den du wählst. **Ausschalten:** **Split** erneut; es bleibt der rechte (aktive) Tab in voller Breite.
- **Tab wechseln:** in der Kopfzeile kurz drücken = rechts anzeigen; **lange halten (ca. ½ s)** = links fixieren. Den fixierten Tab kurz zu wählen tauscht die Seiten. Die Tabs der Kopfzeile tragen die Seitenfarbe (fixiert Bernstein, folgend Blau).
- **Farben:** Jede Taste der Seite hat einen Rahmen und eine leichte Tönung in der Seitenfarbe, auch leere und gedimmte; Zustandsfarben (on-air rot, Preset grün, Cue orange) bleiben unverändert. Hat eine Seite mehrere Seiten, blättert die **⇄**-Taste unten in der jeweiligen Hälfte.
- Der Browser merkt sich Split und den fixierten Tab (solange der Tab geöffnet ist).

**Verbinden:** in der Operator-Konsole auf **Stream Deck** klicken (Kachel-Ansicht: im Knopfstreifen oben rechts neben „Alle anordnen“;
Einzelansicht mit einer Rolle: unten links) → **Echtes Gerät verbinden**, im Browser-Dialog das Gerät wählen. Nach dem ersten Freigeben
verbindet sich das Gerät beim Wiederanstecken selbst. Fehler (Berechtigung abgelehnt, Browser ohne WebHID, Modell nicht unterstützt, Gerät
belegt) erscheinen im Panel. **Simulator starten** zeigt ein virtuelles Gerät im Browser (zum Ausprobieren ohne Hardware; Modell im Menü wählen,
das Bild passt sich der Fensterbreite an); **Testraster senden** (Pfeil nach oben + Nummer je Taste — damit sieht man, ob die Bilder richtig herum
stehen) und **Render-Test** prüfen das Gerät.

![Stream-Deck-Panel (Simulator, XL) über der Konsole; der Tab „video-mixer-me“ ist aktiv](screenshots/streamdeck-konsole.png)

**Aufbau:** Die oberste Tastenreihe ist immer gleich: Taste 1 **Home** (Startseite; die Tabs stehen nur in dieser Reihe, bei Überlauf
zusätzlich darunter), danach je geöffneter Kachel ein **Tab** (aktiver Tab grün; mehr Tabs als Tasten → letzte Taste „⇄“ blättert). Ein
Tabwechsel am Gerät holt die Kachel am Bildschirm nach vorn und umgekehrt. Alles darunter gehört dem aktiven Tab. Ist eine Seite zu klein,
belegt die **letzte Taste unten rechts** „⇄ n/m“ zum Blättern (am „+“ / „+ XL“ auch Wischen am Streifen). Tastentexte brechen um und
werden bei langen Namen kleiner; nur wenn auch die kleinste Schrift nicht reicht, wird mit „…“ gekürzt.

![Startseite (Home) am XL: alle geöffneten Node-Oberflächen als Tabs in der obersten Reihe](screenshots/streamdeck-xl-home.png)

### Video-Mixer M/E

Zeile 1 = **PGM** (direkt auf Sendung, rot), Zeile 2 = **PRE** (Vorschau, grün), Zeile 3 = **CUT**, **AUTO**, **DSK**, Übergangstyp (weiter),
Rate (weiter), **FREEZE** (nimmt das aktuelle Programmbild als Standbild auf; es erscheint danach als eigene Quellentaste in PGM/PRE) und die PIP-Voreinstellungen (Umschalter) sowie je eingeschaltetem PIP eine Fokus-Taste „PIP n“ (Fokus an/aus). Quellen, deren Node einen Fehler meldet, sind rot (Untertitel „✖“); bei einer Warnung steht „!“ im Untertitel; liegt die Quelle gerade auf dem Bus, bleibt dessen Farbe. Die Tasten sperren nicht — wer eine rote Quelle drückt, schaltet sie (am Bildschirm fragt der Mischer dagegen nach). Kleinere Geräte zeigen PGM/PRE/Steuerung nacheinander als Seiten. Nur die Master-Ebene.

![Video-Mixer am XL: PGM, PRE und die Steuerzeile](screenshots/streamdeck-xl-videomixer.png)

**Bedienung per Tastatur.** Der Mischer lässt sich am Bildschirm mit der Tastatur fahren. Die Tasten wirken nur, solange das
Mischerfenster angewählt ist (einmal hineinklicken; oben steht dann „Tasten wirken“). In Textfeldern und offenen Dialogen wirken sie nicht.

| Taste | Wirkung |
|---|---|
| **A S D F G H J K L** | PGM-Reihe, Tasten 1–9 von links (BLK zählt mit) |
| **Y X C V B N M , .** | PST-Reihe, Tasten 1–9 von links |
| **Leertaste** | CUT |
| **Ziffernblock Enter** | AUTO |
| Ziffernblock **5** / **7** / **9** / **1** | Übergang MIX / V-FD / F→C / C→F |
| Ziffernblock **4** / **6** / **8** / **2** | SLIDE nach links / rechts / oben / unten |
| Ziffernblock **+** / **−** | Übergangsdauer länger / kürzer |
| **Q** | DSK ein/aus |
| **1**–**9** (obere Ziffernreihe) | PIP-Szene 1–9 ein/aus |

Die Kürzel stehen oben rechts auf den Tasten. **Tastatur an/aus** schaltet die Bedienung ab (je Browser gemerkt). Unter
**Belegung…** lässt sich jede Funktion, auch PUSH und PATERNOSTER, auf eine andere Taste legen: Funktion anklicken, Taste drücken
(Entf löscht die Zuordnung), **Speichern**. Die Belegung gilt für diesen Mischer und bleibt beim Stoppen und Starten des Workflows erhalten.

### Audio-Mixer

Je Kanal eine Spalte mit **MUTE**, **PFL** und **SELECT** (Pegel in dB auf der SELECT-Taste). SELECT öffnet mit **einem Druck** die Detailseiten
des Kanals: **EQ** (4 Bänder, Bypass), **Dynamik** (Kompressor, Gate) und **Pan** (Phase, Hauptmix); „◀ Mix“ führt zurück. Parameter anwählen und mit
−/+/−−/++ ändern. Am „+“ und „+ XL“ stellen die **Dials** den Pegel bzw. den Detail-Parameter, Drücken = Mute bzw. Schalter.

![Audio-Mixer am XL, Mix-Seite: MUTE, PFL und SELECT je Kanal](screenshots/streamdeck-xl-audiomixer.png)

Rechts neben den Bedientasten (XL, + XL) bzw. auf dem Touch-Streifen („+“, + XL) zeigt eine **Kurve** den EQ-Frequenzgang (Punkte = Bänder,
das fokussierte Band ist ausgefüllt, bei Bypass grau) bzw. die Dynamik-Kennlinie (Kompressor mit Schwelle, Verhältnis, Knie und Makeup; die
Gate-Schwelle gestrichelt). Die Kurve folgt den Werten live.

![EQ-Seite am XL: Kurve über 3×3 Tasten](screenshots/streamdeck-xl-audio-eq.png)
![Dynamik-Seite am XL: Kompressor-Kennlinie](screenshots/streamdeck-xl-audio-dyn.png)
![EQ-Seite am + XL: Kurve über 4×3 Tasten und zusätzlich auf dem Touch-Streifen mit den Dial-Werten](screenshots/streamdeck-plusxl-audio-eq.png)
![EQ-Seite am „+“: Kurve hinter den vier Dial-Anzeigen](screenshots/streamdeck-plus-audio-eq.png)

### Studio-Mischer (niedrige Latenz)

Mix-Seite wie beim Audio-Mixer, aber mit den Zeilen **MUTE**, **SEND** (schaltet den Streifen auf den gewählten Bus: an = 0 dB, aus = −∞; die Taste nennt den Bus) und **SELECT** (Pegel; **ein Druck** öffnet die Detailseiten, „◀ Mix“ führt zurück). Die Detailseiten **EQ** (vier Band-Pegel, Bypass, Hochpass), **Dynamik** (Kompressor-Schwelle/-Verhältnis/Makeup, Gate-Schwelle, Schalter) und **Bus** zeigen wie beim Audio-Mixer die Kurven rechts neben den Tasten bzw. auf dem Touch-Streifen. Die **Bus-Seite**: erste Taste wählt den Bus (weiter), danach *Send* des Streifens zu diesem Bus, *Bus Pegel*, *Limiter*-Obergrenze, Schalter *Bus Mute* und *Limiter an* sowie **Mix-minus** (der Bus bekommt alle Streifen außer dem gewählten). Dials: Pegel bzw. Detail-Parameter, Drücken = Mute bzw. Schalter. Schreibweg ist die Methode `setParam` des Nodes.

### Grafik (OGraf)

Die Vorlagen („Presets“) stehen als Tasten oben — Drücken wählt die Vorlage (grün); **on air stehende Grafiken sind rot** und tragen „ON AIR“
(bei mehrstufigen Vorlagen mit Schritt „2/3“). Untere Zeile: **TAKE** (zeigt die gewählte Vorlage mit ihren Standardwerten), **TAKE OUT**
(blendet die gewählte aus), **CONTINUE** (nächster Schritt, zeigt „2/3“) und **ALLE AUS** (blendet alles aus, zeigt die Anzahl on air).
Viele Vorlagen blättern über „⇄ n/m“. Am „+“ / „+ XL“ liegen die Steuertasten auf der ersten Seite, danach die Presets; Dial 1 wählt die
Vorlage, Drücken auf Dial 2 = TAKE bzw. TAKE OUT, Dial 3 = CONTINUE, Dial 5 = ALLE AUS; die Anzeigen zeigen Auswahl und die Namen der laufenden
Grafiken. Feldwerte (Texte der Grafik) lassen sich am Gerät nicht bearbeiten — TAKE nimmt die Standardwerte der Vorlage.

![OGraf am XL: eine Grafik steht on air (rot), TAKE OUT und ALLE AUS sind scharf](screenshots/streamdeck-xl-ograf-onair.png)
![OGraf am + XL: Presets, Steuerzeile und Dial-Anzeigen](screenshots/streamdeck-plusxl-ograf.png)

### Geräte-Hub (Ein-/Ausgangsgeräte)

Je erkanntem Ein- oder Ausgangsgerät (Kamera, Capture-Karte, Audio-Ein-/Ausgang) eine Taste: **grün = EIN** (Gerät wird angeboten bzw. als
Ausgang bereitgestellt), **grau = AUS**, **rot** bei einem Gerätefehler, gedimmt wenn das Gerät gerade fehlt. Die Beschriftung zeigt Name sowie
„Video/Audio Ein/Aus · EIN/AUS“; Drücken schaltet um (wie der Schalter im Panel, das Ergebnis bestätigt der Hub nach wenigen Sekunden). Die erste
Taste **NEU SUCHEN** startet die Geräteerkennung. Viele Geräte blättern über „⇄ n/m“; die Dials am „+“ zeigen die Zahl der angebotenen
Geräte, Ein- und Ausgänge sowie Fehler.

### X/Y-Panel (Kreuzschiene)

**Große Decks** (XL, „+ XL“, ab 5 Spalten und 3 Zeilen): Quellen **links**, Ziele **rechts**, die Bedientasten in der **mittleren Spalte**
(von oben: **TAKE**, **Trennen**, **AUTO**, **Medium**).

- **Kategorien:** Die oberste Zeile jeder Seite zeigt **Alle** und je einen Node als Kategorie. Ein Druck filtert die Punkte darunter auf diesen
  Node, die gewählte Kategorie ist hervorgehoben. Passen nicht alle Kategorien in die Zeile, blättert **mehr ▶** weiter.
- **Punkte:** Darunter stehen die Quellen bzw. Ziele der Kategorie. Hat ein Node nur einen Punkt, trägt die Taste den **Node-Namen** (z. B.
  „viewer“), sonst den Punktnamen mit dem Node als Zusatzzeile. Ziele zeigen die aktuell geschaltete Quelle; die zur gewählten Quelle passenden
  Ziele sind hell, unpassende Medien gedimmt, ein Ziel an der gewählten Quelle rot. Reicht der Platz nicht, blättert **mehr ▶** (letzte Taste
  der Seite, mit Zähler).
- **Schalten:** Quelle drücken, Ziel drücken — bei **AUTO an** (Standard) wird sofort geschaltet, sonst erst mit **TAKE**. **Trennen** löst das
  gewählte Ziel. **Medium** wechselt Alle/Video/Audio/Daten und setzt beide Kategorien auf „Alle“ zurück.
- **Dials („+“, „+ XL“):** Dial 1 wählt die Quelle, Dial 2 das Ziel (jeweils innerhalb der gewählten Kategorie), Dial 3 das Medium; Drücken auf
  Dial 2 schaltet (TAKE), Drücken auf Dial 4 wechselt AUTO.

**Kleine Decks** (z. B. „+“ mit einer Tastenzeile) haben keine Spalten: Seiten **Quellen**, **Ziele** und **Steuerung** (TAKE, AUTO, Medium,
Trennen, Blättern), ohne Kategorien.

**Rechte:** Schalten und Trennen verlangt wie am Bildschirm mindestens **operate** auf dem Node des Ziels (Node-Bindung oder Workflow-Rolle,
z. B. der eigene Workflow) oder global **configure**; sonst meldet das Panel „forbidden“.

### Mehrkanal-Platz

Der Mehrkanal-Platz (mehrere Playout-Channels, Abschnitt 9) hat eine eigene Belegung:

- **Übersicht (Standard):** Oben je eine Taste pro Channel — Name, Restzeit, Farbe nach Zustand (grün läuft, orange wartet auf Bedienung, rot Achtung, grau keine Verbindung). Ein Druck **öffnet den Channel** am Bildschirm. Darunter: **Nächste Handlung** (Channel und Countdown der nächsten manuellen oder Live-Aktion; grau/orange/rot nach Dringlichkeit, Druck öffnet den Channel) und **GANG ROLL ▸** (Untermenü; zeigt, wie viele Channels im Gang sind). Ein ✓ an einer Channel-Taste heißt: gehört zum Gang.
- **Untermenü GANG ROLL:** **◀ ÜBERSICHT** führt zurück. Die Channel-Tasten **fügen Channels dem Gang hinzu bzw. entfernen sie** (✓). Darunter **NEXT, TAKE, N.LIVE, HOLD, AUTO** auf alle Channels im Gang sowie **Alle / Keine**.
- **Sicherheit:** Trifft eine Aktion **mehrere** Channels, merkt sich die Taste sie erst vor (Zusatz „nochmal“, 3 Sekunden) — erst der zweite Druck führt sie aus. Bei genau einem Channel läuft sie sofort.
- **Channel-Ansicht:** Ist ein Channel geöffnet, zeigt das Gerät **◀ ÜBERSICHT**, die Channel-Tasten zum **Wechseln** (der offene mit ▶), die Aktionstasten **nur für diesen Channel** und **GANG +/−**, um genau diesen Channel dem Gang hinzuzufügen oder daraus zu entfernen.
- **Dials („+“, „+ XL“):** Dial 1 zeigt die nächste Handlung mit Countdown.
- Kleine Decks blättern (letzte Taste), die Belegung richtet sich nach der Gerätegröße. **Nicht am echten Gerät geprüft** (Logik-Tests und Simulator-Layout).

### Alle anderen Nodes

Ein **Auto-Raster** aus dem Descriptor — jeder schreibbare Ein/Aus-Parameter und jede Auswahl wird eine Taste, Methoden ohne Argumente eine
Starttaste, Zahlen mit Bereich werden am „+“ / „+ XL“ zu Dials. Eigene Nodes bekommen mit wenig Aufwand eine richtige Belegung:
[`NODE-TUTORIAL.md`](entwicklung/NODE-TUTORIAL.md), Abschnitt „Stream-Deck-Belegung für einen eigenen Node“.

**Grenzen:** ein Gerät je Browser-Sitzung; Neo, Mini und Ur-Modell sind nicht eingebaut. Pegelanzeigen gibt es nicht auf den Tasten. Das Gerät
wird nur im geöffneten Browser-Tab bedient (kein Hintergrunddienst). **Noch nicht am echten Gerät geprüft** (nur Simulator und echter Stack): Drehung
der Bilder beim „+“ und „+ XL“, USB-Dauer, Wiederverbinden, Dial-Drehsinn — Prüfliste am Ende von `UMSETZUNG.md`.

### Hauptkontrollraum (MCR)

Die MCR-Ansicht (Arbeitsplatz „Hauptkontrollraum“) meldet sich, solange sie geöffnet ist, als Tab **MCR** am Gerät an. **Eventliste:** eine Taste je
Event (Zustand, Anzahl offener Alarme; LIVE rot, Test gelb, Fehler rot hinterlegt); Druck öffnet das Event. **Event-Seite:** **ZURÜCK**, der nächste
Schritt im Ablauf (z. B. „→ TEST“, „→ LIVE“), weitere erlaubte Schritte (zurück in die Planung, Abbrechen), **QUITT. ALLE** und die
**Leitungstasten** (Ampelfarbe, Anzahl Alarme). Was auf Sendung wirkt oder etwas abbaut (nach LIVE, Abbau, Beenden, Abbrechen, alles aus LIVE heraus) braucht
**zwei Drücke**: der erste färbt die Taste rot („NOCHMAL“, 4 s), erst der zweite schaltet — dieselbe Absicherung wie der Bestätigungsdialog am Bildschirm.
Passt die Kapazität für den Test nicht, verlangt auch „→ TEST“ den zweiten Druck. Die Taste **Leitungstaste** (HÖREN / MESSGERÄT / QUITTIEREN / PIP HALTEN)
legt fest, was ein Druck auf eine Leitung bewirkt. Fehlendes Recht (Test bzw. Sendung am Event) sperrt die Taste gedimmt; der Server prüft ohnehin.

## 10g-2. MIDI-Pulte (Fahrfader-Pult am Audiomischer)

Ein MIDI-Pult mit **Mackie-Control**-Betrieb (z. B. **iCON V1-M** oder **P1-M**, mit Erweiterung **V1-X/P1-X** für 16 Fader) bedient den Audiomischer: **Fader** (mit Motor, folgt dem Bildschirm und anderen Bedienern),
**Mute**, **Solo** (= Vorhören/PFL), **Select**, **Drehgeber** (= Pan; Druck = Mitte), **Bank/Kanal** links/rechts, die Anzeige zeigt Kanalnamen und Pegel in dB, die **Rec**-Lampe leuchtet, wenn der Kanal **auf Sendung** ist.
Der **Master-Fader** führt auf Wunsch einen Aux-Bus (der Audiomischer hat keinen Hauptpegel).

**Am Arbeitsplatz (USB):** Chrome oder Edge, Knopf **MIDI** in der App-Leiste (bzw. im Benutzer-Widget): „MIDI-Geräte suchen“, Hauptpult und Erweiterungen wählen, Audiomischer wählen, „Starten“. Der Browser fragt nach der
SysEx-Erlaubnis. Die Verbindung bleibt beim Wechsel der Ansicht bestehen; beim Schließen der Seite endet sie.

**Am Server oder im Netzwerk:** Node **MIDI-Gateway** starten (läuft ohne Browser). Im Bedienfeld Einheiten hinzufügen — USB-Gerät aus der Liste „Erkannte USB-MIDI-Geräte“, oder **Netzwerk-MIDI** (das Gerät lädt uns ein: Port; wir laden
ein: Host:Port) —, den Audiomischer (Anzeigename) eintragen, „Speichern und neu starten“. Der Prozess braucht Zugriff auf `/dev/snd/midi…` (Gruppe `audio`). Nicht belegte Pult-Tasten (Play, F1 …) melden sich als Ereignis
`omp.midi.<node>.button.<name>` und können einen Workflow auslösen.

**iCON P1-M/P1-X einrichten (nach dem Handbuch des Geräts):** Das Pult zeigt dem Rechner **vier USB-MIDI-Anschlüsse**. Anschluss 1 („iCON P1-M …“), 2 („MIDIIN2/OUT2“) und 3 („MIDIIN3/OUT3“) gehören den Tasten **DAW 1, 2, 3**; **Anschluss 4 („MIDIIN4/OUT4“) gehört der Software iMAP** und wird von OMP nicht geöffnet (die Auswahl nennt ihn „iMAP“). Wähle den Anschluss, dessen DAW-Taste am Gerät gedrückt ist. Der **Touchscreen** (16 Felder, 5 Farbebenen) wird in iMAP (Windows/macOS) belegt und sendet normale Mackie-Tasten — belege dort die Felder mit den Tasten, die OMP braucht, und beschrifte sie passend; die Beschriftung kann OMP nicht ändern. Felder, die in iMAP **eigene MIDI-Nachrichten** senden, kommen auf anderen MIDI-Kanälen an und lassen sich im JSON-Feld unter `profile` (Zusatzprofil) auf Methoden legen. Tasten, die OMP nicht kennt (z. B. Navi, Shuttle, Focus), melden sich als `note<Nummer>` und können wie jede Taste belegt werden.

**Rechter Teil des Pults (Jog, feste Tasten, Funktionsfeld):** Ohne Einstellung gilt eine Standardbelegung: **F1–F8** wirken auf den **gewählten Kanal** (Select-Taste; F1 Mute, F2 PFL, F3 Phase, F4 EQ-Bypass, F5 Comp, F6 Gate, F7 Main, F8 alle Mute aus; die Lampen zeigen den Zustand), **Pfeile links/rechts** wählen den Kanal, **hoch/runter** ändern den Pegel um 1 dB, **Solo** (global) löscht das Vorhören, **Cancel** hebt die Wahl auf. Das **Jog-Rad** stellt den Pegel des gewählten Kanals (0,5 dB je Raste, mit **Shift** zehnmal gröber); **Scrub** schaltet es auf Kanalwahl um (und weiter). Die **acht Ansichtstasten** (MIDI Tracks … User) wählen Seiten des Funktionsfelds, beim Drücken zeigt das Pult kurz Taste und Funktion. Eigene Belegungen (auch Aufrufe an andere Nodes, z. B. Play/Stop eines Players, Jog auf einem beliebigen Parameter) trägt man im Feld „Tasten, Funktionsfeld und Jog“ als JSON ein („Beispiel einfügen“ zeigt den Aufbau). Nicht belegte Tasten (Play, Stop …) meldet das Gateway als Ereignis.

**Andere MIDI-Geräte:** Betriebsart „Generisches Profil“: ein JSON ordnet Regler und Tasten Methoden zu (absolut, Taste, Umschalter, relativer Drehgeber). Im Browser findet „Lernen“ den nächsten Regler am Gerät.

**Ohne Gerät ausprobieren:** „Simulator starten“ (Browser) bzw. Einheit „Simulator“ (Gateway): ein virtuelles Pult mit Fadern (wie die Fader im Audiomischer: ziehen, Shift/seitlich = fein, Doppelklick = 0 dB), Tasten, Funktionsfeld, Jog-Rad und Anzeige. Die Fader des Pults und die Bildschirm-Fader des Mischers haben dieselbe Kennlinie. **Hinweis:** getestet ist alles mit dem Simulator; an einem echten Pult ist es noch nicht erprobt
(Betriebsart am Gerät auf „Mackie Control“ stellen; Auffälligkeiten bitte melden).

## 10h. ffmpeg-Jobs: wo sie laufen und wie die Sendung geschützt wird

Alle ffmpeg-/ffprobe-Läufe der Plattform — der Workflow-Schritt **Script**, die **File-QC**, **Review-Proxys** und Einzelbilder, die **Nachbearbeitung der Aufnahmen** — laufen als *Jobs*. Unter **Administration → Plattform → ffmpeg-Jobs** sehen Sie Hosts, Jobs und Einstellungen. (Für die Ansicht genügt das Recht „Jobs ansehen“, zum Ändern „Job-Verteilung einstellen“, zum Abbrechen „Jobs starten und abbrechen“.)

**News Cut, Hosts/Instanzen und Sperren.** Auch der **News Cut** startet ffmpeg als Job: Rendern (Vorschau, MXF, MP4) und
Voice-over unter dem Aufrufer *News Cut: Rendern und Voice-over*, Schnitt-Proxys unter *News Cut: Schnitt-Proxys*. Proxys
einer noch wachsenden Aufnahme lesen die Datei laufend über die Standardeingabe; das geht nur auf dem Orchestrator-Rechner,
sie erscheinen trotzdem in der Liste und lassen sich abbrechen. Sehr kurze Aufrufe des News Cut (ffprobe, einzelne
Vorschaubilder) laufen ohne Eintrag auf dem Orchestrator-Rechner. Für Betrieb und Support (1st/2nd Level) zeigen die
Reiter **Instanzen** und **Hosts** die ffmpeg-Prozesse, sofern das Recht *Jobs ansehen* vorhanden ist (sonst fehlt der
Abschnitt): unter *Instanzen* alle laufenden und wartenden Prozesse mit Aufrufer, Bezeichnung, Rechner, Laufzeit und
Fortschritt bzw. Wartegrund, abbrechbar mit *Jobs starten und abbrechen*; unter *Hosts* die laufenden Prozesse je
Rechner. Die Einstellungen stehen nur unter Administration. In den Einstellungen legt die Matrix **„Wo darf was laufen?“** je Aufrufer und Rechner fest, ob dort ffmpeg starten
darf. Ohne Haken läuft dort nichts davon, auch nicht als Ausweichen auf den Orchestrator-Rechner; ein Job, für den
kein erlaubter Rechner frei ist, wartet mit Begründung („für newscut gesperrt“).

**Wo ein Job läuft (Ziel).** Jeder Job hat ein Ziel: `local` (der Orchestrator-Rechner), `auto` (automatisch nach Last auf dem besten geeigneten Host), `host:<id>` (ein bestimmter Host) oder `pool:<name>` (der beste Host einer benannten Gruppe, z. B. alle Hosts mit Grafikkarte). Welches Ziel gilt, wird in dieser Reihenfolge bestimmt: das Ziel am Job (beim Script-Schritt im Dialog unter „Weitere Einstellungen → Ausführungsort“) → das Standardziel des Aufrufers (QC, Proxy, Nachbearbeitung, Script) → das **Standardziel** des Systems. Ausgeliefert ist `local`: nach einem Update läuft alles wie bisher, bis Sie umstellen.

**Automatische Zuweisung.** Bei `auto` (und `pool:`) prüft die Plattform zuerst, welche Hosts überhaupt geeignet sind: online, nicht in Wartung, Jobs erlaubt, Programm und benötigter Encoder vorhanden, die Dateien sichtbar, noch ein freier Job-Platz, und die **Live-Reserve** bleibt frei. Unter den geeigneten gewinnt der mit der niedrigsten Bewertung aus CPU-Last, GPU-Last (nur wenn der Job die GPU nutzt, z. B. `h264_nvenc`; fehlt die Messung, gilt der Wert als „unbekannt“, nicht als „leer“), Anzahl laufender Jobs, Live-Nodes auf dem Host, Datennähe und Netzlast. Gleich schlechte Hosts bekommen abwechselnd Jobs; zugewiesene, aber noch nicht gestartete Jobs zählen schon mit. Ist gerade kein Host frei, **wartet** der Job in der Warteschlange (wichtigste Klasse zuerst) und zeigt den Grund; wartet er länger als eingestellt, gibt es eine Warnung im Protokoll. Klicken Sie auf einen Job und dann auf **„Warum dort?“**: Sie sehen alle Kandidaten mit Bewertung bzw. Ablehnungsgrund. Unter **Testjob** können Sie ein Ziel ausprobieren (`ffmpeg -version`), ohne Medien anzufassen.

**Sendeschutz (hat Vorrang vor allem anderen).**
- **Live-Reserve:** Je Host bleibt ein Anteil für die Sendung frei (Standard CPU 30 %, Speicher 25 %, GPU 30 %, Netz 25 %). Jobs starten nur unterhalb der Restkapazität; Batch-Arbeit (QC, Script) erst unter 80 % davon, damit immer Luft bleibt.
- **Gebuchte Aufnahmen:** Ein Job startet nicht auf einem Host, wenn dort in seiner geschätzten Laufzeit (Standard: nächste 30 min) eine Aufnahme gebucht ist.
- **Wächter:** Alle paar Sekunden prüft die Plattform die Auslastung. Nähert sich ein Host der Grenze, werden Jobs **gedrosselt**; ist sie erreicht, werden Batch-Jobs **pausiert** (danach automatisch fortgesetzt); wird sie deutlich überschritten, oder meldet ein Live-Node Aussetzer, werden Jobs **abgebrochen und neu eingeplant** — zuerst die zuletzt gestartete Batch-Arbeit. Interaktive Jobs (Review-Proxy, auf den jemand wartet) werden wegen reiner Last nie abgebrochen. Jobs mit Live-Quelle werden nicht pausiert (die Quelle läuft weiter), nur gedrosselt. Jeder Eingriff steht im Job-Verlauf und im Metrikzähler `omp_job_protect_total`.
- **Hosts markieren:** Je Host lässt sich einstellen, ob er überhaupt Jobs bekommt, ob nur Batch (`nur Batch`: dedizierter Rechenhost, Live-Last zählt nicht gegen ihn) oder kein Batch, und zu welchen Pools er gehört. Mit „Hosts mit Live-Nodes: nur interaktive Jobs zulassen“ sperren Sie Hosts mit laufenden Live-Nodes ganz für Batch.

**Live-Reserve automatisch kalibrieren.** Die feste Reserve (Standard 30/25/30/25 %) ist nur ein Startwert. Die Plattform misst je Host, was die **Live-Nodes** tatsächlich brauchen — CPU-Kerne, Arbeitsspeicher und GPU der gestarteten Instanzen, **ohne** die Last der ffmpeg-Jobs selbst (sonst schaukelte sich die Reserve an den Jobs hoch). Die Messwerte stehen in Stundenwerten 30 Tage in der Datenbank, die Kalibrierung betrachtet standardmäßig 7 Tage. Daraus entsteht je Host ein Vorschlag: **Bedarf = das Größere aus dem 95-%-Wert und 75 % der Spitze, plus Sicherheitsabstand** (Standard 10 Punkte), begrenzt auf 10–60 %. Die Karte **„Live-Reserve und Kalibrierung“** zeigt je Host jetzt / typisch (P95) / Spitze, den Vorschlag und die tatsächlich geltende Reserve samt Herkunft; ein Klick auf die Zeile zeigt die **typische Last je Node-Typ auf diesem Host** (CPU Ø/P95/max, RAM), damit man abschätzen kann, was ein weiterer Node braucht. Zwei Betriebsarten in den Einstellungen: **manuell** (Standard) zeigt nur Vorschläge — „Vorschlag übernehmen“ macht ihn zur festen Vorgabe des Hosts, „Vorgabe entfernen“ nimmt sie zurück; **automatisch** verwendet den Vorschlag selbst: Steigt der Bedarf, steigt die Reserve sofort, sinkt er, geht sie höchstens um 1 Punkt je 5 Minuten zurück. Reihenfolge der Quellen: feste Vorgabe des Hosts → automatischer Wert (erst nach mindestens 2 h Messdauer) → Wert aus den Einstellungen. Netz wird nicht kalibriert (die Karte trägt auch den Verkehr der Jobs).

**Wenn ein Host ausfällt**, läuft der Job auf einem anderen Host neu (bis zur eingestellten Zahl von Versuchen); Ausgabedateien entstehen als `<name>.part.<ext>` und werden erst nach Erfolg umbenannt, eine halbe Datei bleibt nie liegen. Ein Programmfehler (Exit-Code ≠ 0) ist ein Ergebnis und wird nicht wiederholt; ein Zeitlimit ebenfalls nicht. Wird der Orchestrator neu gestartet, gelten laufende Jobs als unterbrochen (Verlauf bleibt sichtbar); die Aufrufer wiederholen über ihre eigene Logik.

**Pfadprüfung.** Argumente mit `..` (auch eingebettet, z. B. `movie=../x.mp4`) und Nullzeichen werden immer abgelehnt — auf Hosts und lokal; ein abgelehnter Auftrag scheitert sofort ohne Wiederholung. Auf einem Host begrenzt `jobRoots` der `tools.json` die absoluten Pfade; für Aufträge **am Orchestrator-Rechner selbst** lässt sich dasselbe mit `local.roots` in den Job-Einstellungen (`ffmpeg.config`) einschalten (leer = keine Einschränkung außer dem `..`-Verbot).

**Medien auf anderen Hosts (Pfadzuordnung).** Ein Job auf einem anderen Host braucht Zugriff auf dieselben Dateien: gemeinsamer Speicher (NFS/SMB/Isilon …), der dort eingehängt ist. Tragen Sie unter *Pfadzuordnung* ein, wie der Pfad am Orchestrator (z. B. `/data/media`) auf dem Host heißt (z. B. `/mnt/media`). Fehlt der Zugriff, ist der Host für diesen Job „nicht geeignet“ (steht unter „Warum dort?“). Dateien werden nicht kopiert.

## 10i. Studio-Mischer mit niedriger Latenz (Moderation, Konferenz, In-Ear)

Der **Studio-Mischer** (`omp-lowlat-mixer`) ist für Wege gedacht, bei denen jede Millisekunde zählt: die eigene Stimme im Kopfhörer des Moderators, Rückwege für Gäste (Mix-minus), In-Ear-Mischungen. Er ist **kein Ersatz** für den Audiomischer (keine Aux-/Gruppen-Logik, kein AutoMix, keine Szenen), bringt aber die Klangbearbeitung mit, die Moderations- und Konferenzwege brauchen — und zwar **ohne zusätzliche Latenz**: Alle Stufen arbeiten ohne Vorausschau.

**Aufbau:** Eingangsstreifen (Standard 8) → Sends → Busse (Standard 4, Bus 1 = Hauptmix). Jeder Bus wird auch als MXL-Ton-Flow bereitgestellt; für die übrige Plattform gelten dort die normalen Latenzen.

**Quellen eines Streifens** (Feld *Quelle*): `mxl` (über den NMOS-Empfänger des Streifens oder `strip.N.setFlow`), `alsa:3` (Kartenkanal 3) bzw. `alsa:3-4` (Paar), `aes:1` / `aes:1-2` (AES67-Strom), `off`.

**Ausgänge:** MXL-Flow je Bus; ALSA: im Busfeld den ersten Kanal des Paares eintragen; AES67: Bus *N* liegt auf den Kanälen 2*N*−1/2*N*, die SDP-Beschreibung steht im Parameter `aesTxSdp`.

**EQ und Dynamik (je Streifen):** Taste *EQ / Dynamik* am Streifen öffnet unter den Streifen den Detailbereich: **Phase drehen**, **Hochpass** (20–400 Hz) und **4-Band-EQ** (Tief-Regal, zwei Glocken, Hoch-Regal; Frequenz, Güte, Pegel; Bypass) mit Frequenzgang-Kurve, **Kompressor** (Schwelle, Verhältnis, Attack, Release, Knie, Makeup, RMS/Spitze) mit Kennlinie und **Gate/Expander** (Schwelle, Bereich, Verhältnis, Attack, Halten, Release, Hysterese). Die Streifenanzeige nennt die aktuelle Absenkung von Gate/Kompressor.

**Limiter (je Bus):** Taste *Limiter* und Obergrenze im Busfeld (Standard −3 dBFS, Release 100 ms). Er greift im selben Rahmen mit sofortigem Anstieg der Absenkung und hält den Ausgang sicher unter der Obergrenze — gedacht als **Gehörschutz** für In-Ear- und Kopfhörerwege; ein sehr schneller Impuls klingt dafür etwas härter als bei einem Limiter mit Vorausschau (der würde Millisekunden kosten).

**Mix-minus für einen Gast:** im Busfeld *Mix-minus für …* den Streifen des Gastes wählen — der Bus enthält dann alle Streifen außer dem Gast.

**Einstellungen** (Instanz-Optionen): Blockgröße (Standard 1 ms), ALSA-Geräte und Kanalzahlen, AES67-Adressen, Eingangs-Reserve, Echtzeit-Priorität. Mit `omp-lowlat-mixer --alsa-test hw:0,0 48 2` lässt sich vor dem Einsatz prüfen, welche Periodengröße die Karte schafft (die virtuelle Karte einer VM nimmt nur ≥ 2 ms an).

**Wichtig für verlässliche Zeiten:** Der Mischer braucht Echtzeit-Rechte (`RLIMIT_RTPRIO`, z. B. `@audio - rtprio 95` in `limits.d`) und am besten feste CPU-Kerne (`OMP_CPU_AFFINITY`). Ohne diese Rechte läuft er mit normaler Priorität; die Kennzahl *Echtzeit* zeigt das. Aussetzer des Rechners fängt er dann mit einer größeren Eingangs-Reserve ab (*Reserve gewachsen*) — die Latenz steigt entsprechend. Die Zielwerte (2–15 ms Rundlauf) sind auf einem echten Host zu messen: `tools/lowlat-mixer/measure.py`, Karte mit Schleifenkabel.

## 10j. Aufnahme und Wiedergabe mit einem Medienspeicher (TAMS)

Ein **TAMS-Speicher** (Time-addressable Media Store, API 8.2) legt Aufnahmen nach der **Uhrzeit** ab, nicht nach Dateinamen. Daraus lässt sich jeder Zeitbereich abspielen oder die laufende Aufnahme zeitverschoben wiedergeben. OMP ist dabei nur Nutzer eines Speichers, den Sie bereitstellen. Beide Nodes haben ein **Bedienfeld** (Start/Stopp, Zähler; bei der Wiedergabe Eingabe von Flow-IDs, „Vor N Sekunden“, Zeitbereich oder Mitlaufen mit Verzögerung; Eingaben bleiben im Browser erhalten). Noch an keinem echten Speicher geprüft.

**Einrichten (beide Nodes):** Adresse des Speichers `OMP_TAMS_URL` (mit Versionspfad, https; http nur lokal), Anmeldung `OMP_TAMS_AUTH` (`none`, `bearer`, `basic`, `url_token`). Das Passwort bzw. Token steht **nur** in einer Datei (`OMP_TAMS_TOKEN_FILE`, Rechte höchstens 0600) oder in `OMP_TAMS_TOKEN`, nie in den Einstellungen im Browser. Fehlt die Einrichtung, startet der Node trotzdem und zeigt den Grund bei **tams.lastError**.

**Aufnehmen (TAMS-Aufnahme):** Quelle in der Kreuzschiene mit den Eingängen **Video** und **Audio** verbinden, dann **tams.start**. Fällt der Speicher aus, sammelt der Node die Segmente auf der Platte und lädt sie später nach; ist die Warteschlange voll (Standard 2 GB), gehen die ältesten Segmente verloren (Lücke, sichtbar in **tams.droppedOverflow** und als Alarm). **tams.lagMs** zeigt, wie weit die Registrierung hinter live liegt.

**Container:** Standard sind MPEG-TS-Segmente. Mit `OMP_TAMS_CONTAINER=mp4` am Aufnahme-Node (oder `container: mp4` im Profil „TAMS-Speicher“) entsteht **fragmentiertes MP4** mit einem gemeinsamen Init-Segment je Flow — wie es manche Speicher und Player erwarten. Wiedergabe, Export und Metadaten-Kopie erkennen das Format selbst. Strikte CMAF-Marken prüft OMP nicht.

**Abspielen (TAMS-Wiedergabe):** **tams.play** mit den Flow-IDs von Video und/oder Ton (Flow-IDs der Aufnahme, siehe Speicher) und entweder **start**/**end** als Zeitstempel `Sekunden:Nanosekunden` oder **agoSeconds** („vor N Sekunden“) mit **durationSeconds**. Der Anfang erscheint nach etwa 2 s Vorlauf an den Ausgängen **Video**/**Audio** (zum Mischer oder Viewer verbinden). **tams.follow** gibt die Aufnahme mit **delayMs** Verzögerung wieder (mindestens 1000, praktisch Segmentlänge plus einige Sekunden). **tams.stop** beendet. Fehlt ein Stück Aufnahme, bleibt das letzte Bild stehen (oder Schwarz mit `OMP_TAMS_GAP=black`), der Ton schweigt.

**Als Datei exportieren:** Im Dialog „Im TAMS-Leser abspielen“ der Asset-Ansicht (oder per `tams.export` am Wiedergabe-Node) einen Dateinamen eingeben und **Als Datei exportieren** wählen. Standard ist schnell und verlustfrei, der Ausschnitt reicht dann auf ganze Segmente (etwa 2 s) hinaus; mit **Bildgenau schneiden** wird neu kodiert. Das Ergebnis liegt im Export-Ordner des Wiedergabe-Nodes (`OMP_TAMS_EXPORT_DIR`, Standard `data/tams-export`); fehlt ein Stück der Aufnahme, ist die Datei dort kürzer (die Zahl der Lücken steht im Ergebnis).

**Aufbewahrung:** Mit `OMP_TAMS_RETENTION_HOURS` (am Aufnahme-Node, z. B. 168 für eine Woche) löscht der Node Segmente seiner eigenen Aufnahmen automatisch, sobald sie älter sind. Ohne den Wert bleibt alles erhalten. Soll die Aufbewahrung dauerhaft laufen (auch wenn der Aufnahme-Node nach der Sendung endet), einen Node **TAMS-Aufbewahrung** starten: er räumt alle Flows mit Aufbewahrungs-Tag nach dem Wert des jeweiligen Flows auf. Über den Aufnahme-Zeitplan herausgelöste Sendungen (Profil „TAMS-Speicher“, Metadaten-Kopie) behalten ihre Medien auch dann.

Einzelheiten und Grenzen: `docs/contracts/CONTRACT-TAMS.md`.

### Ausschnitt in die Media-Library übernehmen

Im Tab **Assets** öffnet **Aus Medienspeicher …** die Liste der Aufnahmen eines TAMS-Lesers (Bild und Ton derselben Aufnahme stehen in einer Zeile). Aufnahme suchen und wählen, **Von** und **Bis** als Versatz ab Aufnahmebeginn eingeben (Sekunden, mm:ss oder hh:mm:ss), Titel und Schlagworte vergeben, **Als Asset übernehmen**. Kopiert wird nichts: das Asset verweist auf den Speicher. Es ist über die Suche (Titel, Schlagworte) zu finden, im Leser abspielbar und in der Playlist wählbar. Läuft die Aufbewahrungsfrist im Speicher ab, zeigt der Verweis ins Leere.

### Aufnahme als Playlist-Eintrag

Eine Aufnahme aus dem Speicher lässt sich direkt in der Playlist senden, ohne sie als Datei zu exportieren: im Event-Editor den Typ **Medienspeicher (TAMS)** wählen.

- **TAMS-Leser:** Name eines Leser-Nodes, der im selben Workflow läuft wie die Automation.
- **Video-Flow / Ton-Flow, Anfang, Ende:** Flow-IDs im Speicher und Zeitbereich (`Sekunden:Nanosekunden`, TAI). Liegt in der Media-Library ein Asset mit TAMS-Verweis, füllt die Auswahl **Aus der Media-Library** diese Felder.
- Die Dauer folgt aus Anfang und Ende. Ohne Ende läuft der Eintrag bis zum nächsten TAKE bzw. für die eingetragene Dauer.

Beim TAKE startet der Leser den Ausschnitt, der Schnitt folgt etwa 1,5 s später. Zwei Speicher-Einträge direkt hintereinander mit demselben Leser zeigen an der Nahtstelle kurz ein stehendes Bild. Geprüft ist das nur gegen den Test-Speicher, nicht gegen einen echten.

## 10k. Replay (Wiederholungen aus laufenden Aufnahmen)

Der Node **Replay** spielt Ausschnitte aus Aufnahmen im Medienspeicher (TAMS) ab, auch in Zeitlupe. Voraussetzung: je Kamera läuft eine **TAMS-Aufnahme** (Abschnitt 10j), und der Replay-Node hat dieselbe Speicher-Adresse (`OMP_TAMS_URL`, Anmeldung wie dort).

1. **Kameras einrichten:** im Bedienfeld unten **Kameras** öffnen, **Kamera hinzufügen**, Name sowie Video- und Ton-Aufnahme wählen, **Kameras speichern**.
2. **Ausgänge verbinden:** **Video** und **Audio** des Replay-Nodes wie jede Quelle zum Mischer schalten. Sie bestehen dauerhaft: vor dem ersten Abspielen Schwarz, danach bleibt das letzte Bild stehen.
3. **Ereignis markieren:** **In** und **Out** drücken (Tasten `I`, `O`) oder **Letzte 5/10/20/30 s**. Ein Ereignis ist ein Zeitbereich und gilt für alle Kameras.
4. **Abspielen:** Kamera wählen (Tasten `1`–`9`), Tempo wählen, **▶ Abspielen**. Vorwärts 25/33/50/100 %, rückwärts −25/−50/−100 %, Regler −200 bis 200 %. **Standbild** (Leertaste), **Stopp**. Tasten: `J` rückwärts, `K` Standbild, `L` vorwärts. Bei negativem Tempo beginnt die Wiedergabe am **Ende** des Ereignisses.
   **Jog (bildweise):** am **Jog**-Streifen ziehen oder das Mausrad darüber drehen, **◀ Bild** / **Bild ▶** oder `←` `→` (mit Umschalt zehn Bilder). Jog hält die Wiedergabe an; nach ihrem Ende öffnet er die letzte Stelle wieder. Er bleibt innerhalb der gewählten Ereignisse.
5. **Nacharbeiten:** Ereignisse umbenennen, In/Out um 1 s verschieben, löschen (zweiter Klick bestätigt). Mehrere ankreuzen und **Auswahl nacheinander** abspielen.

**Grenzen:** Ton läuft nur bei 100 % vorwärts. Zeitlupe wiederholt Bilder (keine Zwischenbildberechnung), Zeitraffer lässt Bilder aus. Jog gibt es im Bedienfeld, nicht als eigenes Hardware-Rad. Der Dauerausgang verzögert um rund 0,1 s. Für Rückwärtslauf und Jog liegen bis zu drei dekodierte Segmente im Arbeitsspeicher (1080p25, 2-s-Segmente: etwa 0,5 GB); in 1080p nicht gemessen. Die Aufnahme liegt je nach Segmentlänge einige Sekunden hinter live; ganz frische Sekunden sind noch nicht abspielbar. Ein Ereignis ist nur abspielbar, solange die Aufnahme im Speicher aufbewahrt wird. Geprüft am Testspeicher, **nicht an einem echten Speicher**.

## 10l. Streaming-Ausgang (RTMP, HLS, DASH)

Der Node **Streaming-Ausgang** gibt ein Signal als Netzstream aus. Video und Ton im Flow Editor verbinden, im Bedienfeld **Art**, Bitraten und Höhe wählen, **Übernehmen**, **Senden starten**. Jede Änderung startet den Ausgang neu.

- **RTMP/RTMPS:** Zieladresse eintragen (ohne Schlüssel und ohne Zugangsdaten). Der Stream-Schlüssel kommt **nur** aus der Datei `OMP_STREAM_KEY_FILE` (Rechte 0600) und wird nie angezeigt.
- **HLS / DASH:** Der Node liefert selbst aus; die **Wiedergabeadresse** steht im Bedienfeld. Sie hat **keine Anmeldung** – für die Verteilung nach außen gehört ein Webserver oder CDN davor. DASH braucht `ffmpeg` auf dem Rechner.
- Bricht das Ziel weg oder kommen 10 s keine Daten, baut der Node die Verbindung neu auf (Zähler „Neustarts“).
- **Grenzen:** H.264 in Software (etwa ein Prozessorkern bei 1080p25), ein Ziel und eine Qualitätsstufe je Node, keine Untertitel, keine Verschlüsselung der HLS-/DASH-Segmente.

## 10m. Tally an fremde Monitore und Multiviewer (TSL-UMD)

Der Node **Tally Gateway (TSL-UMD)** meldet „auf Sendung“ an Anzeigen anderer Hersteller.

1. **Anzeigen:** je Zeile die **Adresse** (laut Anzeige), die **Quelle** (Name des OMP-Nodes) und optional eine Beschriftung. **Alle Quellen ohne Adresse ergänzen** füllt die Liste.
2. **Ziele:** Host, Port, Protokollversion (V3.1, V4.0, V5.0), Transport (UDP; TCP nur V5.0), bei V5.0 Bildschirmnummer, Helligkeit, Lampen. Bis zu 16 Ziele.
3. **Speichern** (vorher gilt nichts). Die Spalte **Live** zeigt den gesendeten Zustand, **Zustand** die Pakete bzw. den Fehler.

**Grenzen:** nur Programm-Tally (rot), kein Vorschau-Tally (grün). Die Zuordnung hängt am Node-Namen: nach Umbenennen anpassen. Fällt der Mischer aus, erlischt die Anzeige nach etwa einer Minute. Keine Rückmeldung der Anzeigen. Noch an keiner echten Anzeige geprüft.

## 10p. Ablauf einer Übertragung im MCR: planen → testen → live → abbauen

1. **Planen.** Im Tab MCR → Events ein Event aus einer Vorlage anlegen (Beginn, Verantwortliche, Mitglieder mit Rolle). Leitungen hinzufügen: je Leitung die Art (SRT, RIST, ST 2110, HLS oder ein vorhandener Node), Adresse, bei Bedarf Rückweg. Passphrasen werden nie eingetippt, sondern nur als Schlüsselname hinterlegt. Zustand: **Geplant**; nichts läuft, nichts kostet Rechenzeit.
2. **Testen.** Mit **Test starten** (vorher zeigt eine Vorprüfung, ob die Rechner genug Reserve haben – nur eine Warnung). Das System startet je Leitung Eingang und Normalizer. Die Leitungskarten zeigen: grün = Format passt, wird unverändert durchgereicht; cyan = wird gewandelt. Mit einem Marker-Testsignal der Gegenstelle misst **Messen** den A/V-Versatz; **Übernehmen** gleicht aus. In der Station **Abhören/Messgerät** (Wand) hören Sie eine Leitung ab. **Prüfprofil:** im Event-Dialog unter „Überwachung“ Voreinstellung/Standard/Streng/Aus wählen und je Schwarzbild, Standbild und Stille die Dauer bis zum Alarm setzen; weicht sie vom Profil ab, steht „angepasst“ dabei; alles Weitere (Schwellen) unter „Erweitert“. Gespeichert wird erst mit **Speichern**.
3. **Auf Sendung.** **Auf Sendung** schaltet die Leitungsstruktur fest (Einstellungen bleiben änderbar) und das Stoppen verlangt eine Bestätigung. Alarme erscheinen in der Wand, als Hinweis und im Reiter Alarme; Quittieren genügt einmal je Alarm.
4. **Abbauen.** **Abbau** stoppt alles nach Bestätigung, danach **Beendet**. Aufzeichnungen und die Alarm-Historie bleiben erhalten; Rechte und Bindungen des Events fallen weg.

**Alarme im Blick behalten:**

- **Drei Zustände.** Ein neuer Alarm ist kräftig hinterlegt, ein quittierter nur noch umrandet und trägt den Namen, ein beendeter verschwindet aus der Wand. Fehler sind rot, Warnungen gelb. Events mit neuen Alarmen stehen vor vollständig quittierten.
- **Quittieren** geht mit einem Knopf direkt am Alarm in der Kachel, für alle Alarme einer Leitung oder eines Events, und in der Alarmliste je Zeile oder für alle angezeigten.
- **Zähler** „neu / offen“ an den Reitern **Überwachung** und **Alarme**. Hinweise der Reaktionsregeln erscheinen in jedem Reiter der Seite; mehrere gleichzeitige werden zusammengefasst.
- **Signalton** bei neuen Alarmen: Schalter **Ton** rechts oben, gilt nur für diesen Arbeitsplatz. Nach dem Neuladen der Seite braucht der Browser oft erst einen Klick, bevor er Ton ausgibt.
- **Veraltete Anzeige.** Erreicht der Browser den Server nicht, wird die Wand grau mit „Keine aktuellen Daten seit …“; Event-Ansicht und Alarmliste nennen den Stand. Eine Alarmliste, die sich nicht laden lässt, behauptet nie „keine Alarme“. Die Liste zeigt höchstens die neuesten 300 Einträge und sagt es, wenn sie dort abgeschnitten ist.
- **Meldungen** unten: Erfolg in Blau (verschwindet), Fehler in Rot bis zum Schließen.
- **Abgleich.** Geht eine Alarmmeldung verloren, holt das System den Stand beim Messgerät nach (alle paar Sekunden). Eine verlorene Entwarnung wird nach etwa 15 Sekunden Ruhe (bei Prüfungen mit längerer Haltezeit entsprechend später) nachgezogen.

**Speichern und Ändern im laufenden Betrieb:**

- Hat jemand anderes (oder eine übernommene A/V-Messung) das Event geändert, seit dein Dialog offen ist, wird nicht gespeichert: Dialog schließen und neu öffnen.
- Änderst du in Test oder auf Sendung Art, Adresse oder andere Verbindungsdaten einer Leitung oder das Ziel der Rückleitung, fragt das System nach und startet dann genau diesen Eingang bzw. diese Rückleitung neu. Für diese Nodes gilt immer der Stand im Event; in ihrem Bedienfeld geänderte Werte bleiben nach einem Neustart nicht erhalten.
- Ein Dialog mit Eingaben schließt nicht durch einen Klick daneben; **Escape** und **Abbrechen** fragen nach.
- Ist das Intercom beim Abbau nicht erreichbar, läuft der Abbau trotzdem durch. Das Event trägt eine Warnung, und die Rückwege werden nachträglich abgebaut.

**Was „unverändert“ heißt:** Passt eine Leitung zum Hausformat, wird sie bitgleich weitergereicht; es gibt keine Bildverschlechterung und kaum Rechenlast. Nur bei Abweichung werden die in der Karte genannten Stufen angewendet.

**Rückwege:** Der Rückweg zum Veranstaltungsort (Mix ohne die eigene Leitung, „N-1“) wird je Leitung festgelegt; fehlt die nötige Quelle, warnt das Event, statt still zu schweigen.

**Intercom am Event (Sprechwege):** Im Dialog **Bearbeiten** eines Events oder einer Vorlage gibt es den Abschnitt **Intercom**. Je **Sprechweg** wählst du einen eigenen Kanal des Events, einen vorhandenen Kanal oder einen Kanal zu einer Leitung (auf Wunsch mit dem Ton der Leitung darin und dem Kanal-Mix auf ihrer Rückleitung) und trägst ein, wer **spricht, hört oder beides**: eine Event-Rolle, eine Person, eine Gruppe, eine feste Sprechstelle oder den **sendenden Workflow** (dessen Sprechstellen stehen im Dialog **Schnittstelle** am Ausgang, bei „Rückweg für Leitungen“). Die Sprechwege gelten in Test und Sendung, auf Wunsch schon einige Minuten vor dem geplanten Beginn, und verschwinden mit dem Ende. Sie kommen **zusätzlich** zur Einrichtung unter Administration → Intercom: dort wird nichts überschrieben oder entzogen. Personen und Gruppen brauchen eine vorhandene Sprechstelle, sonst warnt das Event. Ohne erreichbares Intercom läuft das Event weiter und trägt eine Warnung. Für Leitungston und Rückleitung braucht der Intercom-Node freie Programmeingänge und Mix-Ausgänge (Voreinstellung je 2).

**Grenzen:** je Leitung ein Tonfluss; keine bewegungskompensierte Normwandlung; Qualität von HDR-Abbildung nur Mindestumfang; die inhaltsbasierte A/V-Messung (Sprecher im Bild) ist noch nicht verfügbar.

## 10q. Medien-Netzüberwachung: ST 2022-7, PTP, Medienflüsse

**Redundanz je Weg (ST 2022-7).** ST-2110- und AES67-Empfang mit zweitem Weg messen jeden Weg einzeln. Im Flow Editor zeigt das Panel des Gateways den Block **Redundanz (ST 2022-7)**: je Weg Pakete pro Sekunde und Verlust, dazu der Laufzeitunterschied der Wege und der Zustand: **geschützt**, **ein Weg verliert Pakete**, **nur noch Weg A**, **nur noch Weg B** oder **kein Weg liefert**. Fehlt ein Weg, meldet der BCP-008-Status „teilweise gesund“ und ein Alarm nennt Essenz und Weg; kommt er zurück, endet der Alarm nach der Haltezeit. Das Bild läuft dabei über den zweiten Weg weiter. Auch einzelne verlorene Pakete eines Weges werden aus dem anderen ergänzt, solange dieser höchstens 150 ms hinterherläuft. Für den Video-Empfang muss der Host große UDP-Empfangspuffer erlauben (HANDBUCH, „UDP-Empfangspuffer“), sonst gehen schon ohne Netzfehler Pakete verloren. Beim 2110-Gateway lassen sich in den Node-Einstellungen je Weg eine Netzkarte (der Link-Zustand erscheint im Status) und getrennte Monitore für Bild und Ton wählen; die Messung ist abschaltbar. Das AES67-Gateway nimmt den zweiten Weg beim Empfang und beim Senden an, das 2110-Gateway auch für ANC-Daten. Das SDP der AES67-Sendung und der ANC-Daten beschreibt nur Weg A: dem Gegenüber den zweiten Weg gesondert mitteilen.

**Takt (PTP).** Gateways mit PTP-Uhr zeigen im Panel den Block **PTP** (Domain, Grandmaster, Master, Nachführung, Laufzeit) und melden den Grandmaster auch über NMOS. Die Host-Ansicht hat die Spalte **Takt**: synchron, nicht synchron oder verschiedene Grandmaster; „–“ heißt, auf diesem Host nutzt kein Node PTP und es wird kein PTP-Dienst abgefragt. Alarme: nicht synchron, Grandmaster gewechselt, verschiedene Grandmaster in einer Domain. „Nicht synchron“ gilt auch, wenn der Master länger als 10 Sekunden keine Messung mehr liefert (die Uhr selbst bleibt dann im Holdover „synchron“); der Parameter `ptp.state` nennt den Zustand im Klartext.

**PTP-Dienst des Rechners (optional, Standard aus).** Läuft auf einem Host `ptp4l` (linuxptp), kann der Host-Agent dessen Stand mit abfragen: `OMP_HOST_AGENT_PTP_SERVICE=on`, dazu bei Bedarf `OMP_HOST_AGENT_PTP_SOCKET` (Standard `/var/run/ptp4l`) und `OMP_HOST_AGENT_PTP_DOMAIN` (Standard 0). Es werden nur Werte gelesen (Werkzeug `pmc`). Der Dienst zählt in der Spalte **Takt** wie ein Node mit: synchron ist er, wenn er einem Master folgt oder selbst Grandmaster ist, und ein abweichender Grandmaster in derselben Domain gilt als Uneinigkeit. Der Tooltip zeigt Port-Zustand, Grandmaster und Abweichung. Ein gelber Punkt ohne Text heißt: Dienst antwortet nicht oder `pmc` fehlt. Der Socket gehört bei linuxptp 3.1.1 dem Benutzer des Dienstes (Rechte 0660); der Host-Agent braucht dafür dieselbe Gruppe oder entsprechende Rechte. Ist der Dienst länger als 5 Sekunden nicht synchron oder antwortet er nicht, kommt der Alarm **Takt: PTP-Dienst des Hosts nicht synchron**; er endet, sobald der Dienst wieder synchron ist oder die Abfrage abgeschaltet wird. Noch nicht gegen einen laufenden `ptp4l` geprüft.

**Medienflüsse (nur Administratoren).** Der Reiter **Medienflüsse** listet jede Verbindung mit Quelle, Ziel, Hosts, Weg (MXL, RTP, SRT, RIST) und Zustand, gestörte zuerst; Netzeingänge mit zwei Wegen stehen als eigene Zeile. Filtern nach Weg, Zustand oder Text. Ein Klick auf eine Zeile zeigt die Wechsel der letzten 24 Stunden und führt zum Signalweg; dort ist das Ziel der Zeile vorgewählt (bei Netzeingängen der Ausgang des Gateways als Quelle). **„keine Messung“ heißt nicht „in Ordnung“**: der Empfänger misst nichts. Die Liste wird alle 10 Sekunden neu erhoben; die Übersicht fasst sie in der Karte **Medienflüsse** zusammen, die Zeitleiste hält Wechsel fest. Bei **MXL**-Verbindungen zählt zusätzlich die Meldung des lesenden Nodes: Reserve negativ oder neue Verspätungen = **eingeschränkt**, neu verlorene Bilder oder Tonblöcke = **gestört**; der Tooltip zeigt die Werte. Ohne Meldung bleibt es bei „keine Messung“ — das gilt für Nodes in Containern (eigene Prozessnummern), nicht von der Plattform gestartete Nodes und Leser, die nichts melden (z. B. bei `OMP_MXL_TIMEBASE=arrival` oder wenn seit 15 s nichts ankommt). Liest ein Node dieselbe Quelle mehrfach, gilt der schlechteste Wert. Auf entfernten Hosts braucht es einen Host-Agent dieses Stands.

**Grenzen.** Die Schwellen sind Vorgaben dieser Plattform; eine Konformität zu ST 2022-7 oder ST 2059 wird nicht behauptet. Gemessen wird in Software ohne Hardware-Zeitstempel. PTP-Anzeigen und die zweite Netzkarte sind noch nicht an echter Hardware geprüft. Für Prometheus gibt es `omp_net_*`, `omp_ptp_*` und `omp_host_clock_*`.

## 10r. Hauptkontrollraum (MCR): Leitungen ins Hausformat bringen

Der **Normalizer** (Node „Normalizer (Hausformat)“) ist der erste Baustein des Hauptkontrollraums. Er nimmt eine ankommende Leitung entgegen und prüft, ob sie dem **Hausformat** entspricht (Bildgröße, Bildrate, Raster, Farbmatrix; beim Ton Abtastrate und Kanalzahl).

- **Passt das Format**, wird **nichts bearbeitet**: Bild und Ton werden bitgleich weitergereicht (Zustand **copy**, Stufenliste leer). Das kostet kaum Rechenleistung und verändert kein Bild.
- **Weicht es ab**, wandelt der Node nur die nötigen Stufen (Zustand **convert**). Umgesetzt sind Größe, Bildrate, Halbbild auflösen und erzeugen, Farbmatrix (BT.601/709/2020) sowie beim Ton Kanalzuordnung und Abtastrate. Die Übertragungsfunktion (SDR/HDR) wird nicht umgebogen, sondern gemeldet.
- **Hausformat einstellen:** Parameter `normalize.houseFormat` (Video und Ton getrennt, jederzeit änderbar). Beispiel: `{"video":{"width":1920,"height":1080,"rate":"25/1","scan":"progressive"},"audio":{"sampleRate":48000,"channels":2}}`. Fehlt ein Teil, gilt für diesen Teil keine Anforderung (durchreichen). Die Einstellung bleibt bei Stop/Start erhalten.
- **Modus** `normalize.mode`: `auto` (Standard) wandelt bei Abweichung; `copyOnly` wandelt nie, sondern meldet die Abweichung als Alarm (Zustand **blocked**).
- **Anzeige:** `normalize.state`, `normalize.inputFormat` (was ankommt), `normalize.deviations` (was abweicht), `normalize.stages` (was gewandelt wird), `normalize.formatChanges` (Rasterwechsel der Leitung seit dem Start).
- **Kanalzuordnung (Ton):** Parameter `normalize.audioMap`, z. B. `{"outputs":[{"out":1,"in":3}]}` = Eingangskanal 3 wird Hauskanal 1, nicht genannte Hauskanäle bleiben still. Ohne Angabe gilt Kanal i → Kanal i. Kanäle mit Datenkennung (`dataChannels`) werden nur 1:1 durchgereicht, nie gemischt oder umgerechnet.
- **Übertragungsfunktion (SDR/HLG/PQ):** Parameter `normalize.transferPolicy`: `house` (Regel aus dem Hausformat), `warn` (Standard: unverändert durchreichen, mit Warnung), `block` (Leitung sperren) oder `map` (abbilden). Die eingebaute Abbildung ist eine **feste Mindest-Kennlinie nur auf der Helligkeit, ohne Qualitätsversprechen** (Farbigkeit bleibt unberührt). Mit `normalize.mapBackend` lässt sie sich durch einen externen Wandlungsdienst ersetzen (Vertrag: `docs/entwuerfe/ENTWURF-MCR.md` §6); fällt der Dienst aus, läuft das Bild unverändert weiter und es gibt einen Alarm.
- **A/V-Versatz messen:** Methode `avsync.measure` (Dauer in Sekunden, Standard 10) misst am Eingang mit einem Marker-Testsignal (ein helles Bild und gleichzeitig ein Tonimpuls, etwa einmal je Sekunde, wie in EBU R 37 beschrieben). Ergebnis: `avsync.measuredMs` (**positiv = Ton eilt dem Bild voraus**, negativ = Ton hinkt nach), `avsync.confidence` (0 bis 1) und `avsync.method` (`marker` oder `none`). Ohne erkannten Marker bleibt der Messwert leer, es wird nichts erfunden. Eindeutig nur bis ± halbe Impulsperiode (bei einem Impuls je Sekunde ± 500 ms).
- **A/V-Ausgleich:** Nach `avsync.measure` übernimmt `avsync.apply` den Messwert und hält ihn (`avsync.mode` = `once`, Standard). Ist der Ton zu früh, verzögert der Node den Ton Sample-genau; ist er zu spät, verzögert er das Bild um ganze Bilder und gleicht den Rest im Ton aus. Mit `avsync.mode` = `manual` und `avsync.manualMs` legst du den Wert selbst fest (überstimmt die Messung), mit `off` ist der Ausgleich aus. Innerhalb des Totbands (`avsync.deadbandMs`, Standard 10 ms) wird nichts verändert; die Kopie bleibt dann bitgleich. Änderungen im Betrieb gleiten höchstens mit `avsync.maxSlewPermille` (Standard 5 ‰), damit der Ton nicht springt. Der Ausgleich wirkt nur, solange der Node kopiert (Zustand `copy`); beim Wandeln wird nicht verzögert. `tracking` (Live-Nachführung) ist noch nicht umgesetzt.
- **Halbbild und Bittiefe:** Das Auflösen und Erzeugen von Halbbildern läuft über 8-Bit-4:2:2; solche Wandlungen kosten Bittiefe. Reine Größen- und Ratenwandlung bleibt bei 10 Bit. Eine hochwertige Wandlung kommt später als austauschbarer Dienst.
- **Grenze:** Halten nachgeschaltete Nodes den Ausgang offen, kann ein geändertes Hausformat den Ausgangs-Flow nicht ersetzen. Der Node zeigt dann `error` mit dem Hinweis, die Verbraucher kurz zu trennen und neu zu verbinden.


**Austauschbare Funktionen (Normalizer, Converter, A/V-Delay).** Welcher Node-Typ diese Aufgaben im MCR übernimmt, ist eine Einstellung (Reiter *Hausformat*, Block „Austauschbare Funktionen“, nur Administratoren), nichts ist fest verdrahtet. So lässt sich später ein besserer Node eintragen, ohne etwas umzubauen. *Normalizer* ist der Hauptknoten je Leitung (Standard `omp-normalizer`). *Up-/Down-Converter* und *A/V-Delay* sind leer, solange der Normalizer die Aufgabe selbst erledigt; trägst du einen Node-Typ ein, setzt der MCR ihn bei jeder Leitung automatisch **vor** (Converter) bzw. **hinter** (A/V-Delay) den Normalizer. Der Haken *Bild*/*Ton*/*Daten* sagt, welche Art der Node trägt; Stufen ohne *Daten* (auch der mitgelieferte Skalierer und der A/V-Delay) lassen die Datenspur (ANC, Zeitcode, Untertitel) unverändert und unverzögert an sich vorbei laufen, sie geht dann mit dem Normalizer in den Ausgang der Leitung. Hat die Leitung eine Datenquelle, gehört die Datenspur zum Ausgang der Leitung. Weicht der Node von den Port-Namen „Receiver 1/2“ und „Sender 1/2“ ab, trägst du sie unter *Ports* ein. Beim **A/V-Delay** schaltet der MCR den eigenen Versatz-Ausgleich des Normalizers aus (kein doppeltes Korrigieren); beim Converter mit Haken *Strikt* wandelt der Normalizer nie selbst und blockiert mit Alarm, wenn noch eine Abweichung bleibt. Das Zielformat von Skalierer und `omp-avdelay` kommt aus dem Hausformat der Leitung (Start-Umgebung aus Vorlage; eigene Vorlage über das Feld `env` der Einstellung). Start-Parameter eines Nodes (z. B. Tonverzögerung des A/V-Delays `delay.audioMs`) gehen über das Feld `params` der Einstellung (`PUT /api/v1/mcr/settings`). Die Vorlage kennt auch die Farb-Platzhalter `{colorspace}`, `{transfer}` und `{transferPolicy}` (nur wenn das Hausformat sie setzt). Unter Administration → Plattform → *Plätze und Anbieter* warnt die Tabelle, wenn der gewählte Node-Typ im Katalog nicht als Anbieter des Platzes steht, ein Pflichtprofil fehlt oder die Farbe nicht genau einmal umgerechnet wird (Vertrag: `docs/contracts/CONTRACT-NORMALIZER.md`). Ohne eigene Liste *Zugelassene Node-Typen* gelten als Stufen der Verarbeitungskette der Skalierer und alle Katalog-Node-Typen, die den Platz Converter oder A/V-Delay erfüllen (`provides` mit `media` im Katalog); sobald du eine Liste einträgst, gilt nur sie. **Pro Leitung wählbar:** Im Leitungsformular steht *Funktionen dieser Leitung*; die genaueste Ebene gewinnt je Funktion (Leitung vor Event vor Einstellung). Der Katalog bringt mit `omp-normalizer-copy` einen zweiten Normalizer-Anbieter mit (nur kopieren, nie wandeln), z. B. für Leitungen, die garantiert unverändert durchlaufen müssen. **Pro Event wählbar:** Im Dialog „Event bearbeiten“ steht der Abschnitt *Funktionen dieses Events*. Je Funktion (Normalizer, Converter, A/V-Delay, Ton-Teiler, Ton-Matrix) wählst du einen Node-Typ aus dem Katalog; „Global“ behält die Einstellung oben. Gewählte Funktionen überstimmen die globale nur in diesem Event (`slots` am Event, per API `PUT /api/v1/mcr/events/{id}`; fehlt das Feld, bleibt die Wahl unverändert, `{}` löscht sie). Änderungen gelten ab dem nächsten Aufbau eines Events, laufende Events bleiben unberührt. Der mitgelieferte Node **A/V-Delay** (`omp-avdelay`) verzögert das Bild um ganze Bilder und den Ton auf das Sample genau; beides lässt sich im Betrieb ändern. Mit einem getrennten A/V-Delay wirken **Messen** und **Übernehmen** wie gewohnt: Der MCR rechnet den gemessenen (oder manuell vorgegebenen) Versatz in Bilder und Millisekunden um und stellt sie am Delay-Node ein, *Zurücksetzen* bringt den Node auf 0; die Anzeige der Leitung zeigt den Ausgleich des Delay-Nodes. Ein eigener Node an dieser Stelle muss die Zahl-Parameter `delay.videoFrames` (ganze Bilder) und `delay.audioMs` (ms) anbieten; seine Bildobergrenze trägt der Slot (`maxFrames`, Standard 25).

**Plätze und Anbieter (Administration → Plattform → Plätze und Anbieter).** Fachfunktionen wie Intercom, News Cut oder der Hauptkontrollraum sind austauschbar: Jede ist ein *Platz*, den ein *Anbieter* füllt (eingebautes Modul, Dienst oder Node-Typ im Katalog). Die Tabelle zeigt je Platz die vorhandenen Anbieter, ihre erfüllten Profile und den wirksamen Anbieter. Gibt es bei einem Dienst-Platz mehrere laufende Anbieter, wählst du ihn in der Auswahlliste und speicherst mit „Wahl speichern“; ohne Wahl wirkt der erste laufende in alphabetischer Reihenfolge. Ein gewählter Dienst, der nicht läuft, wird nicht ersetzt — Aufrufe melden einen Fehler. Rechte hängen am Typ (z. B. `intercom.use`) und bleiben beim Wechsel des Anbieters gültig. Die Node-Plätze des Hauptkontrollraums stellst du wie oben beschrieben ein.

**Einstellungen eines Platzes.** Hat ein Platz Einstellungen (beim Intercom: längste Gültigkeit eines Gast-Zugangs), zeigt die Tabelle darunter ein Formular. Mit „Einstellungen speichern“ prüft die Plattform die Werte und gibt sie an den wirksamen Anbieter weiter; abgelehnte Felder werden rot markiert und nichts wird gespeichert.


**Mehrkanalton in einzelne Ausgänge teilen (Ton-Teiler).** Liefert eine Quelle Mehrkanalton, zum Beispiel 16 Spuren mit dem Stereo-Programm auf 1/2 und dem internationalen Ton auf 3/4, kannst du ihn je Leitung in einzelne Ausgänge teilen, damit der Audiomischer jeden Ausgang einzeln bekommt. Im Leitungsformular steht dafür der Block *Ton-Teiler*: **Je Tonspur** macht aus jeder in der Matrix oder im Formular gewählten Tonspur einen Ausgang (Name der Spur, sonst „Spur n“), **Je Paar** teilt den Haus-Ton in Paare (1/2, 3/4, …), **Eigene** nimmt eine Liste mit Name und Kanälen, zum Beispiel `[{"name":"Programm","channels":[1,2]},{"name":"IT","channels":[3,4]}]`; ein Kanal darf in mehreren Ausgängen stehen. Alle Kanalnummern sind **Hauskanäle** der Leitung (nach dem Normalizer); der Haus-Ton muss also genug Kanäle haben (Hausformat, Ton). Jeder Ausgang erscheint als eigener Ausgang des Events („Leitung · Name“) und wird im Flow Editor oder am Audiomischer wie jeder andere Sender verbunden. Der Teiler kopiert bitgleich und lässt Sample-Zeitbezug und nicht-PCM-Datenkanäle unverändert. Auch dieser Node ist austauschbar (Abschnitt „Austauschbare Funktionen“, Zeile *Ton-Teiler*); ein eigener Node braucht einen Audio-Empfänger und je Ausgang einen Audio-Sender, **bezeichnet mit dem Ausgangsnamen**, und liest die Ausgänge beim Start aus `OMP_SPLIT_OUTPUTS`. Als eigenständiger Node (Katalog „Ton-Teiler (Mehrkanal)“) lässt er sich auch außerhalb des MCR einsetzen.

**Freie Ausgänge und Kreuzschiene (Ton-Matrix).** Reicht der Ton-Teiler nicht (andere Ausgangsform, Mono neben Mehrkanal, Kanäle mehrerer Quellen zu einem 16-Kanal-Flow zusammensetzen, Pegel), wählst du im Leitungsformular im Block *Ton-Teiler* die Art **Matrix**. Das Feld nimmt entweder `{"mode":"pairs"}` bzw. `{"mode":"tracks"}` (wie der Teiler, aber als Matrix, die du danach ändern kannst) oder die volle Konfiguration mit `inputs`, `outputs` und `routes`, zum Beispiel einen Eingang „Programm“ mit den Kanälen `L`, `R`, einen Mono-Ausgang „Kommentar“ und einen 16-Kanal-Ausgang. Der **erste Eingang** bekommt den Ton der Leitung; weitere Eingänge (zum Beispiel ein Kommentator aus einer anderen Quelle) verbindest du im Flow Editor wie jeden Empfänger, bis dahin zeigen sie „kein Signal“. Jeder Ausgang erscheint als eigener Ausgang des Events („Leitung · Name“), mit Namen und Kanal-Labels (Symbole nach VSF TR-03: L, R, C, LFE, Ls, Rs …). Im **Fenster des Matrix-Nodes** bearbeitest du alles zur Laufzeit: Zeilen sind Eingangskanäle, Spalten Ausgangskanäle; **Klick** setzt eine bitgleiche Kopie (ersetzt andere Quellen des Kanals), **Strg/Alt-Klick** fügt eine Quelle zur Summe hinzu, **Rechtsklick** wählt den Kreuzpunkt für den Gain (−120…+24 dB; mit Gain oder mehreren Quellen wird gemischt, sonst nur kopiert). Ein- und Ausgänge legst du mit „+ Eingang“/„+ Ausgang“ an, benennst sie und stellst Kanalzahl und Labels ein; die Schnellaktionen verdrahten 1:1, legen Mono auf alle Kanäle, teilen einen Eingang in Einzelkanäle oder Paare oder setzen alle Eingänge zu einem Ausgang zusammen. Änderungen gelten erst nach **Speichern**; Löschen verlangt einen zweiten Klick. Routing, Gain, Labels und Namen wirken ohne Unterbrechung; ändert sich die Kanalzahl eines Ausgangs, entsteht ein neuer Flow, und der Orchestrator schaltet angeschlossene Empfänger selbst neu. Was du im Fenster einstellst, bleibt beim Stoppen und Starten des Events erhalten (gesicherter Zustand des Nodes); das Leitungsformular ist nur die Startvorgabe und wirkt erst wieder, wenn der gesicherte Zustand verworfen wird. Grenzen: 16 Eingänge, 32 Ausgänge, 64 Kanäle, 16 Quellen je Kanal; Quellen müssen `audio/float32` mit 48 kHz sein. Austauschbar über die Zeile *Ton-Matrix* (Abschnitt „Austauschbare Funktionen“); ein eigener Node liest die Konfiguration beim Start aus `OMP_MATRIX_CONFIG` und bezeichnet jeden Ausgangssender mit dem Ausgangsnamen. Neben dem Ton-Teiler an derselben Leitung geht die Matrix nicht.


**Datenspur überwachen.** Hat eine Leitung eine Datenquelle (ANC, Zeitcode, Untertitel), meldet der MCR den Alarm *Signal: Datenspur fehlt* (`signal-dataLoss`), wenn die Daten nicht mit dem Normalizer verbunden sind oder etwa 12 Sekunden lang ausbleiben; kommen sie wieder, endet der Alarm. Der Alarm verhält sich wie die Bild- und Tonalarme: Alarmliste des Events, Reaktionen, globaler Alarmweg mit E-Mail und Webhook. Mit dem Überwachungsprofil „aus“ wird er nicht geprüft. **MCR-Alarme als globale Alarme und E-Mail.** Signalalarme der Überwachung (Schwarzbild, Standbild, Stille, Signalverlust …) laufen wie alle anderen Alarme in den globalen Alarmweg: Sie stehen im Reiter *Alarme* und in der Alarmleiste unten (Quelle „MCR“, Titel „Event / Leitung“), lassen sich dort quittieren und maskieren und lösen E-Mail und Webhook aus. Unter *Administration → E-Mail-Alarmierung* wählst du in den Regeln die Alarmarten (*Signal: Schwarzbild* usw.) und den Schweregrad; mit der Workflow-Auswahl kannst du eine Regel auf **ein Event** beschränken (der Workflow des Events heißt `mcr-<Eventname>-<Kennung>`). Mail und Webhook nennen Event und Leitung („Fußball A gegen B / PGM“); der Webhook trägt sie zusätzlich im Feld `mcr`. Jeder Alarm ist außerdem ein Ereignis `omp.alarm.<Art>` und damit als Auslöser für Prozesse wählbar. Endet ein Event oder wird es gelöscht, schließen seine offenen Alarme; die Historie im Reiter *Alarme* des MCR bleibt. Quittiert wird gemeinsam: Wer einen MCR-Alarm in der Wand, in der MCR-Alarmliste, im Reiter *Alarme* oder in der Alarmleiste quittiert, quittiert ihn für alle Ansichten (nötig ist das Recht, das Event zu bedienen). Die erste Quittierung bleibt mit Namen stehen und lässt sich nicht zurücknehmen. Maskieren gilt weiterhin nur im globalen Alarmweg.

## 10s. Leitungseingang (SRT)

Der Node **Leitungseingang (SRT)** nimmt eine ankommende Leitung entgegen (zum Beispiel ein Mobilfunk-Bündelgerät oder einen Zuspielstrom) und macht daraus MXL-Flows im **Format der Leitung**: Bildgröße und Bildrate werden aus dem Strom erkannt, nichts wird umgerechnet. Das Hausformat stellt danach der Normalizer her (siehe 10r).

- **Einstellungen im Betrieb:** `contrib.uri` (zum Beispiel `srt://10.0.0.5:9000`; bei Listener `srt://:9000`), `contrib.mode` (`caller`, `listener`, `rendezvous`), `contrib.latencyMs` (Standard 200), `contrib.streamId`, `contrib.audioPids` (zum Beispiel `0x101,0x102`; leer = alle in PID-Reihenfolge, höchstens 8). Jede Änderung baut die Verbindung neu auf, die Flow-IDs bleiben gleich.
- **Ton:** Jede Ton-PID wird als Stereo geführt und alle zusammen als **ein** Tonfluss (zwei PIDs ergeben vier Kanäle).
- **Passphrase:** Sie steht nie in der Adresse. Sie wird aus der Datei gelesen, die in `OMP_CONTRIB_PASSPHRASE_FILE` steht (Rechte 0600, 10 bis 79 Zeichen). Eine Adresse mit `passphrase=` wird abgelehnt. Bei falscher Passphrase zeigt `contrib.state` den Wert `error`, der Node bleibt am Laufen und versucht es mit wachsendem Abstand erneut.
- **Anzeige:** `contrib.state`, `contrib.bitrateKbps`, `contrib.rttMs`, `contrib.lossPermille`, `contrib.retransmits`, `contrib.inputFormat`, `contrib.audioChannels`.
- **RIST:** Statt `srt://…` kann `contrib.uri` eine Adresse `rist://adresse:port` sein (Simple Profile; der Port muss gerade sein). Mehrere Adressen, durch Komma getrennt (`rist://10.0.0.1:5004,10.0.1.1:5006`), bündeln mehrere Verbindungen, höchstens 4. Fällt eine aus, läuft das Bild über die anderen weiter.
- **Relay:** `contrib.relayUri` (`srt://ziel:port` oder `rist://ziel:port`, leer = aus) gibt den ankommenden Transportstrom **unverändert** weiter, ohne ihn anzufassen. Das kostet etwas Rechenzeit (gemessen 4 bis 9 Prozent eines Kerns).
- **Mitschnitt:** Eine Leitung wird über den vorhandenen Ingest aufgenommen, und zwar als **dekodierter MXL-Fluss** des Eingangs. Ein Mitschnitt des **Original-Transportstroms** ist damit **nicht** möglich; dafür dient das Relay an ein externes Aufnahmegerät.
- **Grenzen:** Von RIST ist nur das Simple Profile umgesetzt (kein Main Profile, keine Verschlüsselung). SRT ist ein Internet-Draft, keine Norm. In der NMOS-Registry steht das beim Start deklarierte Format (`OMP_WIDTH` u. a.), der MXL-Fluss trägt das erkannte. Die Quelle muss regelmäßig Parametersätze (SPS/PPS) und Schlüsselbilder senden; ein Strom, der sie nur einmal am Anfang sendet, ist für spät zugeschaltete Empfänger nicht dekodierbar.

## 10t. ST-2110-Empfang: Bild und Ton gleichzeitig halten

Kommt eine Leitung als ST 2110 (zum Beispiel von einem Gastgeber-Sender), trägt jeder RTP-Zeitstempel die Zeit der Abtastung. Der Ingest des 2110-Gateways nutzt sie, wenn eine **synchrone PTP-Uhr** da ist (`OMP_PTP_DOMAIN`): Bild und Ton bekommen ihre Etiketten aus dem Strom und nicht aus dem Zeitpunkt, zu dem das Paket ankam. Dann bleibt der A/V-Versatz erhalten, auch wenn Bild und Ton unterschiedlich lange unterwegs waren.

- `ingest.labelSource`: `rtp` (Standard, wenn eine Uhr da ist) oder `arrival` (wie bisher). `rtp` ohne Uhr wird abgelehnt.
- `ingest.labelClock`: `ptp`, `none` oder `system` (nur Test ohne PTP-Karte, nicht für den Betrieb).
- `ingest.labelFallbacks` zählt Pakete, die auf die Ankunft zurückfielen (Uhr nicht synchron oder Zeitstempel passt nicht zur Uhr); `ingest.labelMessage` nennt den Grund; `ingest.labelJumps` zählt Zeitsprünge.
- **Grenze:** Mit echter PTP-Strecke ist das noch nicht geprüft; es wurde nur lokal mit der Systemuhr als Ersatz belegt.

## 10u. Rückleitung zum Veranstaltungsort

**Programmaustausch:** Die Rückleitung kann mehr als den Rückweg. `contrib.videoQuality` wählt die Bildqualität (`fast` wie
bisher, `balanced`, `high`; bei 1080p50 etwa 1, 2 und 2,5 Rechenkerne allein für das Kodieren; der ganze Sende-Node braucht etwa 4 Kerne, der Empfänger etwa 3). Mit `OMP_CONTRIB_AUDIO_TRACKS=4` (bis 8, beim Start)
bekommt der Node je Tonspur einen Eingang; `contrib.audioEnabled` aus sendet nur das Bild.

Der Node **Rückleitung (SRT/RIST)** schickt eine Quelle zurück zu dem, der die Leitung liefert, zum Beispiel den Kommentar oder das Programm. Verbinde in der Graph-Ansicht den Ton (und, wenn gewünscht, das Bild) der Quelle mit den Empfängern des Nodes.

- **Ziel:** `contrib.uri` (`srt://host:port` oder `rist://host:port`), `contrib.mode` (Standard `caller`), `contrib.latencyMs`, `contrib.streamId`. Die Passphrase steht wie beim Eingang nur in der Datei `OMP_CONTRIB_PASSPHRASE_FILE`.
- **Ton und Bild:** Ton wird als AAC gesendet (`contrib.audioBitrateKbps`, Standard 128). Das Bild ist aus, solange `contrib.videoEnabled` nicht gesetzt ist; dann hat der Transportstrom **keine** Bildspur. Mit Bild: H.264 (`contrib.videoBitrateKbps`).
- **Anzeige:** `contrib.state`, `contrib.bitrateKbps`, `contrib.rttMs`, `contrib.lossPermille`, `contrib.retransmits`.
- **Latenz:** Gemessen auf einem Rechner (Rückleitung → Leitungseingang) etwa **0,46 s**, davon 0,2 s SRT-Latenz. Über ein echtes Netz kommt die Laufzeit dazu.
- **Grenzen:** Getestet mit Stereo-Ton und einem Bild von 640×480. Der Node verbindet sich nach einem Abbruch selbst neu.

## 10v. Arbeitsplatz „MCR“ (Hauptkontrollraum)

**Wand mit Multiviewer:** Sobald ein Event ein Bild zeigt (Fehler, Warnung oder angeheftet), füllen die Bilder die Fläche; alle anderen Events stehen in einer schmalen Spalte daneben mit eigenem Rollbalken. Bei drei Bildern bekommt das dringendste die volle Breite. Leitungen und Befunde stehen neben bzw. unter dem Bild in einem Feld fester Größe, das bei viel Inhalt selbst rollt. Auf schmalen Fenstern steht alles untereinander.

Der Tab **MCR** ist der Arbeitsplatz des Hauptkontrollraums. Er hat fünf Seiten: **Überwachung**, **Events**, **Alarme**, **Vorlagen** und **Hausformat**.

**Events.** Links stehen alle Events als Karten mit Zustandsstreifen und der Zeit bis zum Beginn. Oben lässt sich filtern. Wähle ein Event, dann siehst du rechts:

- Oben den **Ablauf** Geplant → Test → Auf Sendung → Abbau → Beendet. Genau ein farbiger Knopf führt zum nächsten Schritt. Alles, was auf Sendung wirkt oder abbaut, fragt vorher nach.
- Darunter eine **Karte je Leitung**. Die Lampe zeigt den Zustand: grün = unverändert durchgereicht, cyan = wird gewandelt, orange = gesperrt, rot = Fehler. Der Signalweg zeigt das Format des Eingangs, die nötigen Wandlungsstufen und das Hausformat. Passt die Leitung schon, steht dort „unverändert durchgereicht“.
- Das **Messgerät** zeigt den A/V-Versatz. Grün ist innerhalb der Toleranz je Stufe (+5 / −15 ms), gelb innerhalb der Sendegrenze (+40 / −60 ms), rot darüber. Positiv heißt: Der Ton eilt dem Bild voraus. **Messen** startet eine Messung von 10 Sekunden, **Übernehmen** hält den Wert und gleicht aus. **Aus / Einmal / Manuell** wählt den Modus; bei Manuell tippst du den Wert selbst ein.
- Jede Karte hat feste Zeilen: Name, **Alarm mit Dauer**, Signalweg, Transportwerte, A/V-Versatz, Aufzeichnung und Rückweg.
- Der Betriebszustand steht als Marke (AUF SENDUNG rot gefüllt, TEST umrandet); Farbe und Zeichen der Lampe (✓ ! ✕) zeigen die Gesundheit.
- Mit **+ Leitung hinzufügen** und **Matrix** oben neben den Knöpfen sowie dem Menü ⋯ an der Karte änderst du die Leitungen. Auf Sendung bleibt die Struktur gesperrt, Einstellungen lassen sich weiter ändern.

**Abschlussbericht.** Der Knopf **Bericht** an einem Event zeigt geplante und tatsächliche Zeiten (Test, auf Sendung, Ende), die Leitungen, die Alarme je Leitung (Anzahl, Dauer, nicht quittiert) und den Verlauf (wer wann was getan hat); **Als Datei speichern** erzeugt eine druckbare HTML-Datei. Der Bericht wird auf Abruf erstellt: Nach Ablauf der Aufbewahrung (Alarme standardmäßig 30 Tage) oder nach dem Löschen des Events fehlen die Angaben, also rechtzeitig speichern. Verbrauch an Rechenleistung enthält er nicht.

**Vorlagen.** Eine Vorlage ist ein Gerüst aus Leitungen. Aus ihr legst du mit einem Klick ein Event an. Gespeichert wird erst mit **Speichern**.

![MCR, Events: Liste mit Zustand, daneben die Leitungskarten des gewählten Events](screenshots/mcr-events.png)

![MCR, Event-Dialog: Prüfzeiten, Reaktionsregeln und Sprechwege des Intercoms](screenshots/mcr-event-dialog.png)

**Hausformat.** Das Format, auf das alle Leitungen gebracht werden. Ein Event und jede Leitung dürfen es überstimmen. Die gängigen Formate füllen nur die Felder aus, gespeichert wird, was darunter steht. Passphrasen stehen nie in diesen Einstellungen.


**Quelle einer Leitung.** Beim Hinzufügen einer Leitung wählen Sie „Neu starten“ (OMP startet den passenden Eingang) oder „Vorhandener Node“: dann erscheinen die laufenden Nodes mit Sendern, etwa dedizierte SRT- oder ST-2110-Nodes. Bild- und Ton-Flow wählen Sie einzeln oder lassen sie automatisch bestimmen. Der Normalizer wird beim Start des Events mit dem gewählten Node verbunden.

**Vor dem Senden und während der Sendung.** Die Nachfrage vor **Auf Sendung** zeigt ein Lagebild: Leitungen ohne Signal,
offene Alarme, nicht gemessener A/V-Versatz, fehlendes Aufzeichnungsprofil und die Warnungen des Events. Es sind Hinweise,
keine Sperre. **Event absagen** liegt im Menü ⋯ neben dem Hauptknopf. Die Kopfzeile zeigt Restzeit oder Überziehung und, falls der Start
noch läuft oder gescheitert ist, den Stand mit **Erneut versuchen**. Jede Karte zeigt die Aufzeichnung: *REC aus*, *bereit*,
*läuft* mit Zeit oder *Fehler* (Grund als Tooltip, zusätzlich als Alarm der Plattform). Das Aufzeichnungsprofil wählst du aus der
Liste des Ingest.

**Gemeinsamer Abhörplatz.** Über der Wand steht, wer gerade welche Leitung abhört und welche auf dem Messgerät liegt. Wer eine
fremde Belegung ablöst, muss das bestätigen. **Freigeben** macht den Platz frei; ohne Nutzung wird er nach 15 Minuten
abgebaut. Nach einem Neustart des Orchestrators ist die Anzeige leer.

**Viele Events.** Die Liste steht auf **Offen** und ist nach Auf Sendung, Test, Abbau, Heute, Später und Beendet gruppiert; die
Suche findet Event- und Leitungsnamen, auch Beendetes. Im Menü ⋯ eines Events: **Duplizieren** und **Als Vorlage speichern**
(mit Überwachung, Reaktionsregeln, Kette, Funktionswahl und Sprechwegen). Ab zwei Leitungen schaltet **Tabelle** auf eine
Zeile je Leitung um. Der Leitungsdialog zeigt Name, Art, Adresse, Rückweg und Aufzeichnung; alles Weitere ist eingeklappt,
die Kopfzeile nennt den Stand. In der Matrix heißt ◐ „alle Kanäle“; auf Sendung ist sie nur zum Ansehen.

**Tasten.** 1–6 Reiter, / Suche, Q ältesten neuen Alarm quittieren, A/M Leitung im Bild abhören bzw. auf das Messgerät
(Fokus auf der Leitung), ? Übersicht. Zustandswechsel haben bewusst keine Taste.

**Überwachung (Multiview-Wand).** Die erste Seite des Tabs zeigt alle laufenden Events, Tests und die nächsten geplanten Events (nächste 24 Stunden). Events mit Fehlern oder Warnungen erscheinen automatisch zuerst und größer, mit Bild des Multiviewers; ruhige Events bleiben klein und kosten kaum Rechenleistung. Der Knopf „▣“ blendet das Bild eines Events ein und wieder aus, auch ein automatisch erschienenes (höchstens drei Bilder gleichzeitig, jedes Bild hält einen Multiviewer am Laufen). Das Event bleibt dabei an seinem Platz. Ein ausgeblendetes Bild erscheint wieder, sobald ein neuer Alarm dazukommt oder aus der Warnung ein Fehler wird; die Auswahl gilt bis zum Neuladen der Seite. Ist kein Bild zu sehen (anderer Reiter, verdeckter Browser-Tab, kleine Kachel), endet der Multiviewer nach etwa 45 Sekunden und gibt die Rechenleistung frei; die Prüfungen und Alarme laufen weiter. Beim erneuten Anzeigen startet er wieder, das Bild erscheint nach wenigen Sekunden. Ein Klick auf eine Leitung öffnet ein Menü: **Abhören** legt den Ton der Leitung auf den Abhörplatz, **Auf Messgerät** öffnet das vollständige Messgerät der Leitung (dieselbe Oberfläche wie beim Node `omp-scope`: Übersicht, Video, Audio, Timing, Flow, ANC, SCTE). ANC und SCTE zeigen nur dann Werte, wenn an den Messgerät-Eingang „ANC / SCTE“ ein Datensender angeschlossen ist. Lässt sich die Oberfläche nicht laden (fehlendes Recht auf den Node), erscheint nur Waveform und Vektorskop. Die Abhör- und Messstation startet beim ersten Gebrauch und endet nach 15 Minuten ohne Nutzung.

![MCR, Überwachung: ein Event im Test mit Multiviewer-Bild, eine Leitung mit Schwarzbild samt Befund; daneben ein geplantes Event](screenshots/mcr-ueberwachung.png)

**Rechte und Rollen je Event.** Wer ein Event sieht und was die Person daran tun darf, hängt von zwei Dingen ab. Global: „Alle Events ansehen“ (`mcr.view`, nur lesen), „Event bedienen“ (`mcr.live`, alle Events testen, auf Sendung schalten, Ausgleich) und „Events und Leitungen verwalten“ (`mcr.manage`, alles, auch Mitglieder eintragen); jedes Recht schließt das davor ein. Je Event: **Mitglieder** mit einer Rolle — **Leitung** (alles am Event außer den Mitgliedern; die Verantwortlichen gelten als Leitung), **Technik** (Geplant ↔ Test, Messen, A/V-Ausgleich, Alarme quittieren, Alarm-PiP, Abhören und Messgerät), **Ansicht** (nur ansehen) und **Kommentator** (nur die eigene Sprechstelle im Intercom, in der Verwaltung kein Zugriff). Wer ein Event nicht sehen darf, bekommt es gar nicht angezeigt; wer es sieht, aber eine Handlung nicht darf, bekommt eine Fehlermeldung. Mitglieder tragen Administratoren im Event-Dialog ein. Leitung und Technik dürfen außerdem die Nodes des Event-Workflows bedienen, Ansicht darf sie ansehen; diese Freigabe endet mit dem Event. Die Zugriffsregeln für Quellen werden dabei nicht verändert.

**Alarme, Reaktionen, Aufzeichnung.** Die Signalprüfung jeder Leitung (Schwarz, Standbild, Stille, Übersteuerung …) meldet Beginn und Ende; jeder Alarm erscheint in der Wand und in der Seite **Alarme** mit Beginn, Dauer und Quittierung (Aufbewahrung standardmäßig 30 Tage). Im Event-Dialog stellen Sie unter **Überwachung** das Prüfprofil (z. B. „off“ = Prüfung abgeschaltet) und Abweichungen ein, in der Leitung das Profil dieser Leitung. **Reaktionsregeln** (nur am Event) legen fest, was bei Alarmen geschieht: Rahmen, **Alarm-PiP** (eine zusätzliche Kachel im Multiviewer, die automatisch die Leitung mit dem schwersten Alarm zeigt, mit Haltezeit nach dem Ende und Rückfall), Hinweis (Meldung in der Wand) und Kontaktausgang. In der Wand lässt sich eine Leitung im Alarm-PiP festhalten. In der Leitung schaltet **Aufzeichnung** die Aufnahme im Hausformat ein (Profil des Ingest nötig); sie läuft, solange das Event auf Sendung ist. Ein Mitschnitt des Originalstroms ist nicht möglich.

**Ursache und Handlung beim Alarm.** Steht bei einer Leitung etwas an, zeigt die Wand direkt unter dem Event einen Befund: **was** (Leitung, seit wann), **warum** (mit dem Vermerk *belegt*, *wahrscheinlich* oder *Ursache unklar*), **was tun**, den **Beleg** (Messwerte, letzte Meldung) und unter „Deshalb auch“ die Folgemeldungen; die Kurzfassung steht zusätzlich in der Unterschrift der Multiviewer-Kachel. Die Analyse folgt dem Signalweg: Ein ausgefallener Eingang oder Paketverlust erklärt Schwarzbild und Stille. Eigene Handlungsschritte je Regel stehen in der Überwachung des Events bzw. der Leitung, z. B. `{"runbook": {"input-loss": ["Leitungstechnik anrufen"]}}` (Regeln: `input-down`, `input-disconnected`, `input-waiting`, `input-no-data`, `input-loss`, `normalizer-down`, `normalizer-error`, `format-blocked`, `no-signal`, `signal-loss`, `content-black`, `content-black-silent`, `content-freeze`, `content-silence`, `content-quality`, `data-loss`, `unknown`). Die Verlustschwellen (5 ‰ mit Störung, 20 ‰) sind OMP-Vorgaben.

Der Text, der in das Multiviewer-Bild eingebrannt wird, folgt der Einstellung **Sprache der Bildbeschriftung** (Seite *Hausformat*, nur Administratoren; Standard Deutsch). Sie gilt für alle Betrachter.

**Dynamischer Rückweg („wer mich sendet, bekommt mich zurück“).** In der Leitung als Quelle des Rückwegs **Dynamisch** wählen; eine feste Quelle muss beim Anlegen nicht feststehen. Jeder Workflow, der Leitungen sendet, bietet seinen Rückweg im Dialog **Schnittstelle** an einem Ausgang an: „enthält die Leitung nicht“ oder „über N-1-Bus“ (Mischer-Rolle, Aux-Bus, herauszunehmender Kanal). Nur so belegte Angebote werden verwendet, damit sich niemand selbst hört. Gewählt wird: Handschaltung, dann der Workflow, der die Leitung laut **Tally** auf Sendung hat (bei mehreren: *Erster bleibt*, *Neuester gewinnt* oder *Rangfolge*), ohne Sender wird der letzte Rückweg die Haltezeit (10 s) gehalten, danach Rangfolge bzw. Ersatzleitung; taugt nichts, wird getrennt. Nach einem Neustart wird erst umgeschaltet, wenn der Sendestatus vollständig ist (ca. 25 s). Die Wand zeigt je Leitung „Rückweg: …“ mit Zeit und Grund. Grenzen: Umschalten ohne Blende; hat die Leitung eine Rückleitung, folgt auch das **Rückbild** dem Anbieter (wenn dessen Ausgang ein Bild enthält); eine Vorschau-Vorbereitung und einen Sprech-Vorrang im Intercom gibt es noch nicht; gezählt wird das Tally der Bildmischer.

**Mehrere Quellen je Leitung und Versatz je Spur.** Im Leitungsdialog unter Ton **Patch (mehrere Quellen)** wählen: Quellen anlegen (Verbindung: Platzhalter, vorhandener Node oder neue Leitung), in der Kreuzschiene verbinden (Zeilen = Eingangskanäle, Spalten = Ausgänge; mehrere Punkte je Spalte = Summe), je Ausgang **Versatz ms**, „1:1“ aus einem Eingang, ⇄ tauscht Kanal 1/2, „Bild kommt von“. Im Einzelnen: Neben der Hauptquelle kann eine Leitung weitere Quellen haben (`normalize.sources`: `id`, `name`, Art und Verbindung; ohne Verbindung = Platzhalter). Jede bekommt einen eigenen Normalizer. Ihr Ton speist den **gleichnamigen Eingang** der Ton-Matrix (erster Matrix-Eingang = Hauptquelle); dort wird gekreuzt, summiert und je Ausgang `offsetMs` gesetzt („Ton gegenüber dem Bild verzögern“, auch negativ; je Quelle zusätzlich `baseOffsetMs`). Ist ein Wert negativ, wartet das Bild um ganze Bilder (braucht die Stufe **A/V-Delay** in der Kette) und alle Matrix-Ausgänge werden entsprechend nachgezogen — dann nur die Matrix-Ausgänge verwenden, der unveränderte Tonausgang der Leitung wäre zum Bild versetzt. `normalize.videoSource` nimmt das Bild aus einer weiteren Quelle.

**Fehlererkennung nur wenn auf Sendung.** Unter **Überwachung → Fehlererkennung aktiv** lässt sich je Event „Nur wenn auf Sendung (Tally)“ wählen (Voreinstellung: „Immer“). Dann ruht die Signalprüfung, bis irgendein Bildmischer, Umschalter oder Ausgang außerhalb des Hauptkontrollraums eine Leitung des Events auf Sendung meldet; sie läuft dann für **alle** Leitungen des Events und endet 10 s, nachdem keine mehr auf Sendung ist. Beim Abschalten werden die offenen Signalalarme beendet. Die Wand zeigt „Fehlererkennung aktiv (on air)“ bzw. „Fehlererkennung wartet auf on air“. Voraussetzung: Das Event ist im Test oder auf Sendung. Meldungen des Normalizers und der Datenspur laufen immer. In den ersten 25 s nach einem Neustart des Orchestrators ist die Prüfung vorsorglich aktiv.

**Hinweis an Sprechstellen.** Eine Reaktionsregel kann den Alarmtext an Sprechstellen des Intercoms zeigen („Sprechstellen“ in der Regel, Kennungen der Sprechstellen, leer = alle). Der Text erscheint als Banner mit kurzem Signalton; im Mix ist nichts zu hören. Er kommt nur beim Eintritt eines Alarms und nur bei Sprechstellen, die gerade verbunden sind.

**Verarbeitungskette.** Welche Nodes eine Leitung verarbeiten, ist einstellbar: auf der Seite **Hausformat** global, im Event und in der Leitung jeweils als „Erben“ oder „Eigene Kette“. Die nächstbesondere vorhandene Kette gilt ganz. Eine Stufe steht **vor** oder **nach** dem Normalizer; der Normalizer selbst steht immer in der Kette. Welche Node-Typen als Stufe erlaubt sind, tragen Administratoren unter „Zugelassene Node-Typen“ ein (mit Angabe, ob der Typ Bild und/oder Ton trägt); so lassen sich neue Microservices, etwa ein Filter, ohne Programmänderung einhängen. Parameter einer Stufe werden nach dem Start gesetzt. Änderungen an der Kette wirken beim nächsten Start des Events (Geplant → Test). Leitungen lassen sich einem Event im Test jederzeit zufügen oder entfernen; die übrigen Leitungen laufen dabei ununterbrochen weiter. Auf Sendung sind Leitungen und Kette gesperrt.

**Rechte und Bedienansicht.** Wer ein MCR-Recht hat (z. B. die Gruppe „hkr“), findet die Kachel „Hauptkontrollraum“ in der Bedienansicht – nicht als Verwaltungs-Tab. „Event bedienen“ (`mcr.live`) erlaubt Zustandswechsel sowie das Messen und Übernehmen des A/V-Versatzes; „Events und Leitungen verwalten“ (`mcr.manage`) erlaubt zusätzlich Anlegen, Ändern, Löschen und die Reiter Vorlagen und Hausformat. Knöpfe ohne Recht werden nicht angezeigt; der Server prüft sie ohnehin.

**Tonspuren.** Bei „Vorhandener Node“ wählen Sie, welche Tonspuren die Leitung nimmt: eine Tonspur ist ein Name und eine Gruppe von Kanälen des Ton-Flows der Quelle (Kanalknöpfe, „Stereo-Paare“ legt sie automatisch an). Die Hauskanäle werden der Reihe nach mit den Spuren belegt. Ohne Auswahl laufen alle Kanäle unverändert. Dieselbe Quelle darf in mehreren Leitungen vorkommen, jede mit demselben Bild und anderen Tonspuren (z. B. Leitung „PGM Deutsch“: Spur 1–2, Leitung „International“: Spur 3–4). Die Zuordnung wird auch bei Stop/Start wiederhergestellt. Grenze: Tonspuren stammen aus **einem** Ton-Flow je Leitung; Spuren aus mehreren getrennten Ton-Flows in einer Leitung sind noch nicht möglich.

**Leitungen als Quelle überall.** Sobald ein Event im Test oder auf Sendung läuft, erscheint jede Leitung in allen Quellenauswahlen (X/Y-Panel, Mischer, Playout …) unter dem Namen **MCR/Eventname/Leitung** (der Ton mit dem Zusatz „(Ton)“). Wird das Event oder die Leitung umbenannt, folgt der Name nach wenigen Sekunden.

## 10w. KI-Zugang (KI-Assistenten anbinden)

Ein KI-Programm (MCP-Client) kann die Anlage **lesen**, **Entwürfe vorschlagen** und **einzelne Änderungen beantragen**.
Es ändert nie selbst etwas: gespeichert und freigegeben wird immer von einem Menschen. Die Funktion ist ab Werk
ausgeschaltet; die Administration schaltet sie ein (HANDBUCH.md §12).

**Was du brauchst:** vom Administrator die Funktionsrechte „KI-Zugang nutzen“ (`agent.use`), je nach Bedarf Stufe 2
(`agent.stage2`), Stufe 3 (`agent.stage3`), „Anträge freigeben“ (`agent.approve`) und „KI: Protokolle lesen“
(`agent.logs`). Die KI darf nie mehr als du selbst.

**Zugang anlegen:** Kopfzeile **KI** → **Zugang anlegen**. Wähle die Stufe (1 nur lesen, 2 zusätzlich vorschlagen,
3 zusätzlich beantragen), die Laufzeit (1 Stunde bis unbegrenzt, Vorgabe 8 Stunden), auf Wunsch ein Netz und eine
Begrenzung auf einzelne Workflows oder Nodes. Das Token wird **nur einmal** angezeigt: in eine Datei mit Rechten 600
speichern. Der Dialog zeigt den Eintrag für den MCP-Client. Vor Ablauf wirst du benachrichtigt; **Widerrufen** sperrt
sofort.

**Vorschläge (Stufe 2):** Sie erscheinen unter **KI**. „Prüfen und speichern …“ öffnet den Workflow-Entwurf im
gewohnten Import mit Prüfung; erst dein „Importieren“ legt ihn an (gestoppt). Playlisten-Vorschläge hängst du mit „An
Playlist anhängen“ an.

**Anträge (Stufe 3):** Der Knopf zeigt die Zahl der wartenden Anträge, z. B. „KI (1)“. Jeder Antrag zeigt Node,
Parameter bzw. Methode, **bisher → neu** und ob er **ON AIR** wirkt. Die Begründung stammt von der KI und ist
ungeprüft. **Freigeben** führt genau das Gezeigte aus, **Ablehnen** verwirft. Ein Antrag verfällt nach 10 Minuten; hat
sich der Zustand inzwischen geändert, wird er nicht ausgeführt. On-Air-Anträge aus deinem eigenen Zugang muss
standardmäßig eine zweite Person freigeben. Take, Cut, Auto, Play und ähnliche zeitkritische Schaltungen kann eine KI
nicht beantragen.

**Verwaltung:** Unter **Administration → KI-Zugang** (nur Administration) stehen Not-Aus, Einstellungen, alle aktiven
Zugänge und die Auswahl der Aktionen, die als Einstellung statt On Air gelten: Node-Typ wählen (es muss eine Instanz
laufen), Parameter und Methoden anhaken, **Speichern**.

**Datenschutz:** Was die KI liest, geht an das Sprachmodell — bei einem Modell in der Cloud verlässt es die Anlage.
OMP gibt nur ausgewählte Felder heraus; Passwörter, Adressen, Benutzernamen und Freitexte werden entfernt oder durch
Platzhalter ersetzt. Vertrauliches in einer Node- oder Workflow-Bezeichnung erkennt der Filter nicht. Verbinde den
KI-Client nicht in derselben Sitzung mit Internet-Werkzeugen. Jede Anfrage steht im Audit-Log („via“).

## HDR, UHD und komprimierte Formate (Kapitel 79)

**Kennzeichnung (HDR).** Jeder Video-Flow trägt `colorspace` und `transfer_characteristic` nach NMOS IS-04 v1.3 (`BT601`, `BT709`, `BT2020`, `BT2100` und `SDR`, `HLG`, `PQ`). Je Node-Prozess legt `OMP_COLORIMETRY` fest, wie seine **ausgehenden** Flows gekennzeichnet werden: `sdr` (Standard, BT709/SDR), `hlg` (BT2100/HLG), `pq` (BT2100/PQ) oder ausdrücklich `<Farbraum>/<Übertragung>`. Das Messgerät zeigt Farbraum und Übertragung des angeschlossenen Flows an, wählt danach die Farbmatrix für den Gamut-Alarm und die Datei-QC meldet die Kennzeichnung einer Datei (`video.colorimetry`; HDR braucht mindestens 10 Bit und BT.2020-Primärfarben; ein QC-Profil kann `expect.transfer` = `sdr`, `hlg`, `pq` oder `any` verlangen).

**Grenze, bitte beachten:** OMP **kennzeichnet** HDR und reicht die Kennzeichnung durch, es **wandelt nicht** zwischen SDR und HDR (kein Tone-Mapping) und mischt nicht farbmetrisch. Ein Mischer, der HDR- und SDR-Quellen zusammenführt, liefert falsche Bilder; beim Verbinden steht dazu eine Warnung im Protokoll des Nodes. Viewer und Vorschau zeigen HDR unverändert (flau). Richtig ist ein Arbeitsablauf, in dem alle Nodes gleich gekennzeichnet sind.

**UHD.** Gemessen mit einem einzelnen Schreiber und einem Leser auf dem Entwicklungsrechner (3840×2160, 25 Bilder/s, 3 s, Testbild): 78 Bilder beim Leser, 104 % eines Kerns, 385 MiB Spitzenspeicher, 21 MiB je v210-Bild (527 MiB/s). Zum Vergleich 1920×1080: 54 % eines Kerns, 102 MiB. Das ist **nur der MXL-Pfad**; Mischer, Scaler, Aufnahme und Vorschau kosten zusätzlich und wurden bei UHD nicht gemessen. Zwischen Hosts braucht ein UHD-Flow rund 4,4 Gbit/s (unkomprimiert).

**SRT mit komprimiertem Video.** Das SRT-Gateway kann Rohvideo oder H.264/HEVC (MPEG-TS über SRT), mit beliebiger Auflösung und Rate; Einstellungen im Handbuch (`docs/HANDBUCH.md`, Eintrag `omp-srt-gateway`).

## 11. Weiterführende Dokumente

- [`HANDBUCH.md`](HANDBUCH.md) — Installation, `make`-Targets,
  Troubleshooting, mTLS/Backup/Soak-Betrieb.
- [`NODE-TUTORIAL.md`](entwicklung/NODE-TUTORIAL.md) — eigene Node-Typen
  entwickeln (Node-Contract, SDK).
- [`../ARCHITECTURE.md`](../ARCHITECTURE.md) — Architekturentscheidungen
  und Standard-Basis (EBU DMF, MXL, NMOS/ST2110).
- [`../UMSETZUNG.md`](../UMSETZUNG.md) — Umsetzungsstand, Status-
  Checkliste aller Kapitel.

## Aufräumen (Administration → Aufräumen)

Alles rund um Speicherplatz an einer Stelle. Übersicht und „Datenbank & Logs“ verlangen Administratorrechte, die
Medien-Regeln das Recht „Orte und Dateieinstellungen verwalten“.

**Übersicht.** Größe der Datenbank, fällige Einträge, Laufzeit- und Backup-Verzeichnis, Belegung und Papierkorb je
Medienort, Befunde (Platz wird knapp, Autovacuum aus) und die größten Tabellen.

**Datenbank & Logs.** Je Bereich die Frist, der Bestand, was fällig ist und der letzte Lauf. Fristen ändern und *Speichern*
(0 = nie löschen, leeres Feld = Standard; wirkt ohne Neustart). *Jetzt aufräumen* löscht sofort, sonst stündlich.
Workflows, Assets, Layouts und Definitionen werden nie angefasst. Darunter die Logdateien: Höchstgröße, Zahl der
komprimierten Archive, *Jetzt rotieren*, dazu die Zahl der Datenbank-Backups.

**Medien-Regeln.** Eine Regel beschreibt, welche Dateien weg dürfen. Alle gesetzten Kriterien gelten **gemeinsam**:

| Abschnitt | Kriterien |
|---|---|
| Wo | Rechner, Orte, Unterordner, mit oder ohne Unterordner |
| Welche Dateien | Dateiart (Video, Audio, Bild, Untertitel, Dokument, Sonstige), weitere Endungen, Namensmuster (nur / ausgenommen), Mindest- und Höchstgröße |
| Alter und Nutzung | liegt auf Platte seit, unverändert seit, Ausspielung (egal / nie / seit N Tagen nicht / gespielt, aber länger nicht) |
| Schutz | Bezug zu Assets (nur Arbeitskopien = Standard, ohne Asset, nur Fassungen, alle), Asset-Typ und -Status, je Ordner die neuesten N behalten |
| Platz und Umfang | nur wenn frei unter % oder GB, Reihenfolge, höchstens Dateien bzw. GB je Lauf, endgültig statt Papierkorb |
| Zeitplan | von Hand, täglich zur Uhrzeit, alle N Stunden |

Ablauf: Regel ausfüllen → *Speichern* → *Vorschau* (löscht nichts; geschützte Dateien stehen mit Grund dabei) → Haken
prüfen → *Ausgewählte löschen*. Gelöschtes liegt im Papierkorb und lässt sich unter *Dateien* wiederherstellen.
Immer geschützt sind laufende Aufnahmen, Prüfungen und Jobs, verplante Dateien und das Sperrfenster um eine Sendung.
Ein **Zeitplan** löscht ohne Rückfrage; er verlangt ein Alters-, Ausspiel- oder Platzkriterium und ist aus, bis man
*Zeitplan aktiv* anhakt.

Zu beachten: „Ausspielung“ kennt nur, was die **Playout-Automation** gesendet hat; was anders abgespielt wird, gilt als
nie gespielt. „Liegt auf Platte seit“ braucht auf entfernten Rechnern einen aktuellen Host-Agent, sonst trifft das
Kriterium dort nichts. Im Papierkorb belegt eine Datei weiter Platz, bis dessen Frist abläuft.

## Rückblick: Was war los?

Alles rund um ein Sendeereignis, eine Störung oder einen Zeitpunkt auf einer Seite, ohne in Zeitleiste, Audit-Log, Logs
und Sendeprotokoll denselben Zeitraum suchen zu müssen. Braucht Administratorrecht (auch der Support-Zugang genügt).

Öffnen:
- **Administration → Playout → As-Run:** *Rückblick* in der Zeile des Ereignisses.
- **Radio-Automation, Reiter *Protokoll*:** *Rückblick* in der Zeile des Eintrags.
- **Timeline** (beide As-Runs): Eintrag anklicken, dann *Rückblick*.
- **Störungsfall** (oben bei den Alarmen): *Rückblick*.
- **Zeitleiste:** Zeitpunkt wählen, dann *Alles rund um diesen Zeitpunkt*.
- **Support → Was war los?** beginnt bei „jetzt“; oben lässt sich jeder andere Zeitpunkt eingeben.

Angezeigt werden 5 Minuten davor bis 2 Minuten danach, in 5-Minuten-Schritten erweiterbar (höchstens 6 Stunden).
*Auf einen Blick* nennt Störungsfälle, was beim Beginn schon gestört war, Fehler und Warnungen (gleiche zusammengefasst)
und die letzten Eingriffe von Personen davor. Darunter der *Ablauf* in zeitlicher Folge mit Abstand zum Ereignis
(−02:10, +00:05); er lässt sich filtern und durchsuchen, ein Klick auf eine Zeile zeigt die Rohdaten.
*Als Textdatei speichern* legt alles für ein Ticket ab.

Das zentrale Log wird standardmäßig nur 72 Stunden aufbewahrt. Liegt der Zeitraum weiter zurück, steht ein Hinweis da;
die Frist stellt man unter *Aufräumen → Datenbank & Logs* ein. As-Run-Einträge gibt es für Sendungen der
Playout- und der Radio-Automation.

## 10w. Sendewege überwachen (MCR)

Die MCR überwacht neben ankommenden auch **abgehende Leitungen** bis zum letzten Übergabepunkt.

1. **Events → Neues Event → Art: Sendeweg.** Ein Sendeweg braucht kein Ende und bleibt dauerhaft auf Sendung; er steht
   in der Liste oben unter **Sendewege**.
2. Je Weg eine **Leitung** anlegen. Unter **Verbindung** steht das **Rückholsignal**: so, wie es am Übergabepunkt
   ankommt (SRT, RIST, ST 2110, HLS vom CDN, MXL oder ein vorhandener Node). Gibt es kein Rückholsignal, wählt man den
   letzten erreichbaren Abgriff als vorhandenen Node.
3. Unter **Übergabepunkt** Ort, Gegenstelle, Kontakt und Notiz eintragen; bei Bedarf den **sendenden Node** wählen.
4. **Test** bzw. **Auf Sendung**. Bildschirmwand, Signalprüfung, Alarme, Quittierung und Bericht gelten wie bei Events.

Zum sendenden Node gibt es zwei Alarme: **Sender sendet nicht** (nicht gestartet, offline oder Ausgang nicht in
Übertragung) und **Paketverlust beim Senden** (Grenze je Leitung, Vorgabe 20 ‰). Ein Befund wird erst beim zweiten
Abgleich zum Alarm. Überwachung „aus“ an der Leitung schaltet auch diese Alarme ab.

## 10x. Abrechnung: Kostenstellen, Produktionsnummern, Kosten

Unter **Administration → Abrechnung** (nur Administration).

**Was erfasst wird**
- Laufzeit, CPU-Zeit und Energie von Events, Workflows, einzelnen Nodes, Aufnahmen und dem Leerlauf je Rechner
- ffmpeg-Jobs (Qualitätsprüfung, Proxy, Konvertierung, Prozess-Schritte, von Hand) mit Laufzeit und CPU-Zeit
- Prozessläufe, Transkription (nach Länge des Materials), Dateiübertragungen (GB), Speicherplatz (GB-Monate, täglich)

**Welche Nummer gilt** (der erste Treffer)
1. beim Start oder im Zeitplan gewählt
2. bei Vorgängen an einem Asset: das Asset, dann seine Sammlungen, dann die Aufnahme, aus der es stammt
3. der Prozess, dann die Jobart; bei Speicher der Speicherort

**Nummer wählen:** optional beim Start von Workflows, Nodes und Prozessen, in Scheduler- und Prozess-Zeitplänen, bei
Aufnahmen, Dateiübertragungen, beim Import in den Eingang und beim Anlegen eines MCR-Events. Wer starten darf, darf
wählen. Am Asset und an der Sammlung setzt die Administration die Nummer im Asset-Bereich.

**Kostenstellen & Tarife**
- Nummern anlegen (Kostenstelle oder Produktionsnummer). Bebuchte Nummern kann man nur deaktivieren.
- **Tarife** gelten ab einem Datum: je kWh, Laufstunde, CPU-Kern-Stunde, Prozesslauf, Job-Stunde, Transkriptionsstunde,
  GB Übertragung, GB-Monat Speicher; 0 = kostet nichts. Die Preise addieren sich: Wer Strom im Stundensatz einrechnet,
  setzt den Strompreis auf 0. Optional ein Watt-Schätzwert je CPU-Kern für Rechner ohne Leistungsmessung, und den
  Leerlauf nach CPU-Stunden auf die Nutzer umlegen.
- **Allgemeinkosten** (Miete, Hardware, Lizenzen): einmalig oder monatlich. Entweder auf eine Nummer buchen oder
  **umlegen** nach Laufstunden, CPU-Kern-Stunden oder Energie. Mit **Bezugsgröße** je Monat (z. B. 730 Stunden) trägt
  jeder nur seinen Anteil daran; der ungenutzte Rest bleibt auf der Nummer des Postens.

**Zuordnung:** jedem Event, Workflow, Prozess, Node, Aufnahme-Zeitplan, Sammlung, Speicherort, jeder Jobart und dem
Leerlauf eine Nummer und wahlweise einen **eigenen Preis** (je Stunde, bei Speicher je GB-Monat) geben. „rückwirkend ab“
bucht Erfasstes um. **Umbuchen** verschiebt auch beim Start fest Gewähltes.

**Auswertung:** Zeitraum wählen; je Nummer Mengen, Umlageanteil und Betrag (Aufschlüsselung als Hinweis am Betrag).
**CSV herunterladen** für die Buchhaltung. **Monat abschließen** hält den Bericht fest; danach sind Änderungen in diesem
Zeitraum gesperrt. Nur der letzte Abschluss lässt sich mit Begründung wieder öffnen.

**Grenzen:** erfasst wird einmal je Minute, ab Inbetriebnahme und nur während der Orchestrator läuft. Energie je Node
und Job ist ein Anteil an der gemessenen Rechnerleistung. CPU-Zeit von Jobs im Container und auf Hosts mit älterem
Agent wird geschätzt. Die CPU-Last der Transkription steckt im Untertitel-Node. Speicher zählt nur Dateien, die als
Asset-Darstellung mit bekannter Größe geführt werden (nicht TAMS-Bestände, Proxys, Papierkorb). Netzverkehr der
Live-Signale, RAM und GPU werden nicht berechnet.

## As-Run als Timeline

*Timeline* neben dem As-Run (Fernsehen: Administration → Playout → As-Run; Radio: Reiter *Protokoll*) zeigt einen Tag auf
einer Zeitachse, in Zeilen für Sendungen, Einschübe, Warnungen, Hinweise und Bedienung. Tag oben wählen (Vorgabe: der
neueste); zu Beginn füllt die letzte Stunde die Breite, *Vergrößern*, *Verkleinern*, *Ganzer Tag* und *Zum Ende* ändern
den Ausschnitt. Die Farbe links zeigt den Ausgang (grün erledigt, gelb abgebrochen oder Warnung, rot Fehler), eine dünne
Linie darunter die geplante Zeit (nur Fernsehen). Die Radio-Timeline zeigt, was im Protokoll steht: Titel gelten als
gesendet, wenn sie an den Segue-Player geschickt und nicht durch *Stopp* oder Neuplanung überholt wurden. Das
Radio-Protokoll wird zusätzlich zentral gespeichert (für den Rückblick, Frist wie beim Fernseh-As-Run); die Ansicht im
Bedienfeld zeigt die letzten 2000 Einträge der laufenden Automation.

## Föderation: Partneranlagen (Modul, standardmäßig aus)

Verbindet eigenständige OMP-Anlagen. Jede bleibt für sich; geteilt wird nur, was ausdrücklich freigegeben ist. Einschalten:
`OMP_MODULES_ENABLE=federation` und die Variablen aus `docs/betrieb/ABSICHERN.md`. Danach gibt es den Reiter **Föderation**.

1. **Diese Anlage:** Name und Takt eintragen, die Partner sehen beides.
2. **Koppeln:** „Partner einladen“ erzeugt einen Code (einmal, 30 Minuten); der Partner löst ihn ein. Beide vergleichen am
   Telefon die Fingerabdrücke und bestätigen. „Trennen“ wirkt sofort.
3. **Angebote:** „Angebot anlegen“ gibt einen benannten Workflow-Ausgang für ausgewählte Partner frei. Workflow- und
   Ausgangsnamen sehen die Partner nicht.

4. **Buchen:** Bei Stufe „buchen“ fragt der Partner ein Angebot für einen Zeitraum an; wer das Recht „Buchungen zustimmen“ hat, sagt zu
   oder lehnt ab (je Angebot auch ohne Rückfrage, Vorgabe nein).

5. **Strecke:** Zwei Minuten vor Beginn bauen beide Seiten sie auf (SRT, verschlüsselt); beim Abnehmer erscheint eine Quelle
   „partner-…“, die in Mischer, MCR („vorhandener Node“) usw. wählbar ist. Fünf Minuten nach dem Ende wird abgebaut.
6. **Tally:** Nimmt der Abnehmer das Signal auf Sendung, steht beim Anbieter an der Buchung „auf Sendung“ („Tally unbekannt“, wenn
   der Partner 25 s schweigt), und die Quellen des gebuchten Ausgangs leuchten rot wie bei einem eigenen Mischer.
7. **Material:** Datei in den Ausgangsordner legen, unter **Material → Datei übergeben** an einen Partner geben. Der Partner wählt
   **Holen**: fortsetzbar, mit Prüfsumme, in seinen Eingangsordner. **Zurücknehmen** beendet den Zugriff.
8. **Rückton (Mix-minus):** Soll der Partner Ton zurückbekommen (Kommentar, Gast), braucht der Abnehmer einen Workflow mit
   Tonmischer, dessen Ausgang in der **Schnittstelle** als „über N-1-Bus“ angegeben ist. Den Partnerton (Quelle „partner-…“) auf
   den herauszunehmenden Kanal legen, dann an der Buchung **Rückton** diesen Ausgang wählen. Die Anlage misst am Mischer: Der
   Partnerton liegt direkt auf diesem Kanal und auf keinem anderen, und der Bus lässt den Kanal weg. Erst dann wird gesendet.
   Stimmt das nicht mehr, ist der Rückton nach wenigen Sekunden getrennt (Alarm „Strecke gestört“); das Programm läuft weiter.
   Ein „sauberer“ Ausgang zählt hier nicht. **Nicht erkennbar:** Umwege, auf denen der Partnerton in anderer Gestalt in den Mix
   kommt (Lautsprecher ins Mikrofon, ein zweiter Mischer davor). Beim Anbieter erscheint der Rückton als Quelle „partner-…“,
   die er wie jede andere auf Kommentar-, Regie- oder Gastwege legt.
9. **Alarme:** Partner nicht erreichbar, Strecke gestört und wartende Anfrage lassen sich im Reiter „Alarme“ Empfängern zuordnen.
