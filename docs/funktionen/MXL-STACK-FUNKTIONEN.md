# Fremdfunktionen aus mxl-stack als Container-Nodes

Das Projekt [mxl-stack](https://github.com/LeeO86/mxl-stack) (MIT) bietet eigenständige Medienfunktionen für MXL. Jede ist ein Container mit eigener
NMOS-Node (IS-04/IS-05, BCP-007-03) und eigener Weboberfläche. Sie sprechen **nicht** unseren Node-Contract; OpenMediaPlatform startet sie trotzdem
als Container-Nodes und lässt sie über NMOS verbinden. Die Funktionen bleiben unverändert; ihre Einstellungen nimmt ihre eigene Oberfläche entgegen.
Es ist ein unabhängiges Gemeinschaftsprojekt, nicht Teil von OpenMediaPlatform.

## Mitgelieferte Einträge

`deploy/mxl-stack/catalog.json` — Image-Versionen fest gepinnt (wie im Compose-Beispiel von mxl-stack):

| Typ | Funktion | Image | Lizenz |
| --- | --- | --- | --- |
| `mxl-test-player` | taktgenaue Testquelle (Bild, Ton, Timecode, Fill/Key) | `ghcr.io/leeo86/mxl-test-player:1.3.1` | MIT |
| `mxl-color-corrector` | Farbkorrektur für Bildflüsse | `ghcr.io/leeo86/mxl-color-corrector:1.2.3` | MIT |
| `mxl-srt-gateway` | SRT-Ein-/Ausgang (MPEG-TS) | `ghcr.io/leeo86/mxl-srt-gateway:1.5.1` | MIT (Image GPL-2.0+, x264/x265) |

Weitere Funktionen von mxl-stack lassen sich nach demselben Muster ergänzen. Nicht ohne Weiteres möglich sind Funktionen, die einen MediaMTX-Server
(Vorschau) oder zusätzliche Container-Grenzen (`ulimits`, `shm_size`) brauchen.

## Einrichten

Allgemeine Anleitung für beliebige Funktionen: [EIGENE-FUNKTION-EINBINDEN.md](EIGENE-FUNKTION-EINBINDEN.md).

Am einfachsten über **Administration › Funktionsverzeichnis**: die drei Funktionen stehen als Beispiele in `deploy/function-directory/functions/`
(eine dieser Dateien mit „Datei laden …“ öffnen und importieren). Von Hand:

1. Image holen: `podman pull ghcr.io/leeo86/mxl-test-player:1.3.1` (der Import prüft nur, dass es lokal vorhanden ist; fehlt es, antwortet er mit 422).
2. Eintrag importieren (Administrator): `POST /api/v1/catalog` mit dem Eintrag aus `deploy/mxl-stack/catalog.json`, **oder** die Datei per
   `OMP_CATALOG_PATH` als Katalog angeben.
3. Instanz im Node-Katalog starten (Startdialog) oder per `POST /api/v1/instances`.

## Wie der Adapter arbeitet

- Katalogfeld `foreign: true`: der Import überspringt die Contract-Aufnahmeprüfung.
- Werte in `env` dürfen Platzhalter enthalten: `{{port}}` (Weboberfläche), `{{extraPort}}` (NMOS-Port), `{{hostIP}}`, `{{registryHost}}`,
  `{{registryPort}}`, `{{domainID}}`, `{{instance}}`, `{{label}}`, `{{mxlDomain}}`. Unbekannte Platzhalter bleiben stehen.
- `{{hostIP}}`: erste Nicht-Loopback-IPv4 des Rechners (`OMP_HOST_IP` überschreibt). Die Funktionen verweigern `127.0.0.1` als NMOS-Adresse.
- `mxlAccess` + `mxlMountPath: "/Volumes/mxl"`: unsere MXL-Domain erscheint im Container unter dem Pfad, den die Funktion erwartet. Ihre Flüsse liegen
  damit in derselben Domain wie die unserer Nodes. `MXL_OUTPUT_DOMAIN_ID={{domainID}}` gibt ihr unsere `mxl_domain_id`; ohne diese Zeile
  verweigert die zweite Funktion den Start („domain_def.json … does not match“).
- `hostNetwork`, `keepId` (rootless Podman darf in die Domain schreiben), `dataDir` (Einstellungen überleben Neustarts).
- Absturz-Neustart, Stop und Entfernen laufen wie bei jedem Container-Node.

## Oberfläche in Flow Editor und Bedienplatz

Funktionen mit einbettbaren Widgets (`GET /widgets`, `GET /widget/<id>?…`; Test Player: `transport`, Colour Corrector: `controls`, `bypass`) bekommen vom
Orchestrator ein eigenes Node-UI: `ui/manifest.json` und `ui/bundle.js` werden für Fremd-Nodes selbst erzeugt (Custom Element `omp-foreign-widgets`).
Es bettet je Widget und je Ausgang/Kanal (1 bis höchstens 8) ein Fenster ein und folgt der gemeldeten Höhe (`widget-size`). Damit erscheinen sie wie
jedes Node-UI in der Eigenschaften-Leiste und in der Konsole; ein Link zur vollen Oberfläche der Funktion steht darunter.

- Erlaubnis zum Einbetten: der Katalogeintrag setzt `WIDGET_FRAME_ANCESTORS={{uiOrigins}}`. Standard ist `*`, weil unsere Oberfläche unter Namen
  erreichbar ist, die der Orchestrator nicht kennt (Rechnername, VPN, Proxy); die Seiten der Funktionen haben ohnehin keinen Login. `OMP_WIDGET_ORIGINS`
  am Orchestrator (durch Leerzeichen oder Komma getrennt, z. B. `https://omp.example`) schränkt auf diese Ursprünge ein. Die Widget-Liste holt der
  Orchestrator selbst bei der Funktion; der Browser braucht dafür keine CORS-Erlaubnis.
- Das Fenster lädt direkt vom Port der Funktion (`http://<Browser-Host>:<Port>`), nicht über den Orchestrator: die Funktion hat keinen Login. Unter
  https würde der Browser den Inhalt als gemischt blockieren.

## Zustand sichern und wiederherstellen

Snapshots, Workflow-Stop/Start und Instanz-Umzug sichern den Zustand eines Nodes über `<API>/state`. Für Fremdfunktionen bildet der Orchestrator diese Route
auf `GET /api/v1/config/export` und `POST /api/v1/config/import` der Funktion ab (`internal/foreignstate`, nur auf 127.0.0.1, nur für Ports laufender
Fremdinstanzen). Der Export enthält den Bedienzustand (Ausgänge, Presets, Playlists bzw. Kanäle, Presets, Routen), nicht Ports, Registry oder Seed.

Eingeschaltet wird das je Katalogeintrag mit `"foreignState": true`: Test Player und Colour Corrector ja, **SRT Gateway nein**. Dessen `POST /api/v1/config/import`
mit einer Kanalliste beendet die Funktion mit Exit 139 (Speicherzugriffsfehler); sein Export ist in der Spezifikation vorgesehen, ein Import nicht.
Ohne das Feld hat der Node keine `/state`-Route, wie bisher.

## Aufräumen beim Beenden: `MXL_CLEANUP_ON_EXIT=false`

Die Funktionen bekommen unsere gemeinsame MXL-Domain. Mit `MXL_CLEANUP_ON_EXIT=true` räumen sie beim Beenden das **ganze**
Domain-Verzeichnis leer, auch die Flows und die `domain_def.json` aller anderen Nodes (beobachtet: Korrektor entfernt → Quelle
schreibt ins Leere, Empfänger bleiben auf „waiting“). Die Katalogeinträge setzen deshalb `false`. Übrig bleibt höchstens der
eigene Ausgangs-Flow der Funktion; er erscheint in der MXL-Flow-Ansicht als Rest und lässt sich dort entfernen.
Bereits importierte Einträge (Katalog) bleiben bei `true`, bis sie neu importiert werden: Eintrag löschen und
`deploy/mxl-stack/catalog.json` erneut importieren (das Löschen entfernt auch das lokale Image; danach `podman pull`).

## Messung des Farbkorrektors (15.12.2026)

Mit unseren Prüfsignalen am Ausgang des Korrektors gemessen (eigene Messung, keine Normprüfung):

- **Bypass:** Ausgang an allen 8 Farbbalken bitgleich zum Eingang.
- **Neutral (Gain 100, Sättigung 100):** gleich, nur die weiße Fläche wird mit `clip: legal` auf 940/960 begrenzt.
- **Sättigung 0:** Helligkeit unverändert, Cb = Cr = 512.
- **Gain 100/75/50/25:** alle 6 Stufen der Pegeltreppe folgen 16 + (Stufe − 16) · Gain auf weniger als eine halbe Stufe.

Nicht geprüft: Farbräder, Pedestal, Helligkeit, RGB-Clip, Bewegtbild und der A/V-Versatz durch den Korrektor.
Gelesen wurde einmal mit dem Messwerkzeug im Image des Korrektors (`mxl-cc-sample`) und unabhängig mit unserem Scope.

## Entscheidungen, die wir später ändern können

Siehe `docs/decisions.md` (2026-12-09). Kurz: Die Shell erlaubt das Einbetten nur für die Web-Ports der laufenden Fremdfunktionen (nach Neustart einmal
die Seite neu laden); `WIDGET_FRAME_ANCESTORS` steht auf `*`; die Funktionen laufen im Host-Netz ohne Login; der Import prüft den Node-Contract nicht.
Alle vier lassen sich später durch einen Durchleitungsweg über den Orchestrator mit Login ersetzen.

## Grenzen

- Das Instanz-Tag `urn:x-omp:instance` setzt der Katalogeintrag über `NMOS_TAGS` (Platzhalter `{{instance}}`); Instanzen aus älteren Importen ohne dieses Tag erscheinen als manuell gestartet, bis der Eintrag neu importiert und die Instanz neu gestartet wird.
- **Auf entfernten Hosts** (seit 23.12.2026) gelten `mxlMountPath`, `keepId`, `foreign` und `gpu` wie lokal. Voraussetzungen: Host-Agent dieses Stands; früher auf dem Host installierte Bundles neu installieren (der alte Stand kennt die Felder nicht); wer `OMP_MICROSERVICE_ALLOW` gesetzt hat, ergänzt `keepId` bzw. `gpu`. Die Oberfläche der Funktion lädt der Browser direkt vom Host, er muss ihn also erreichen (über einen SSH-Tunnel zum Orchestrator allein nicht); Adresse ist `OMP_HOST` des Agents, sonst dessen erste Netzwerkadresse. `OMP_WIDGET_ORIGINS` gilt je Rechner. Antwortet der Agent beim Start nicht rechtzeitig, fehlt der Link zur Oberfläche bis zum nächsten Neustart der Instanz. Zum Verteilen auf Hosts braucht der Eintrag ein Feld `version`; die mitgelieferten haben es seit dem 23.12.2026, früher importierte Einträge ohne Version müssen dafür neu importiert werden (zusätzlich, ohne den alten zu löschen). Geprüft am 23.12.2026 über den Orchestrator mit einem simulierten zweiten Host auf demselben Rechner (Verteilen, Start, Widgets, Zustandsexport), **nicht** mit einem zweiten Rechner.
- Die Funktionen sind Proofs of Concept laut ihrer eigenen Dokumentation; im Zweifel gilt deren README.

## Verbindungen und gespeicherter Zustand

- Beim Verbinden liest der Orchestrator die MXL-Parameter des Senders (`mxl_domain_id`, `mxl_flow_id`, aus IS-05 `/active`) und sendet sie als `transport_params` an den Empfänger. Fremdfunktionen lösen den Fluss nicht selbst aus der `sender_id` auf; ohne diese Parameter blieb der Kanal auf „waiting“.
- Beim Wiederherstellen nach einem Neustart wird neu verbunden, wenn der Empfänger zwar den richtigen Sender, aber eine veraltete Flow-ID hält (der Sender bekommt nach einem Neustart einen neuen Fluss).
- Der gesicherte Zustand (`/state`) enthält bewusst **keine** `routes`: Verbindungen gehören dem Orchestrator. Sonst würde ein gespeicherter Stand die alte Flow-ID zurückspielen.
