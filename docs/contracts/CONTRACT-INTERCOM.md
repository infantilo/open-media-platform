# Vertrag „Intercom“ (Diensttyp `intercom`)

Stand: Kapitel 49 (2026-10-22). Dieser Vertrag beschreibt, **was die Plattform von einem Intercom erwartet** — unabhängig davon,
wer es herstellt. Unser Node `omp-intercom` ist eine Implementierung; ein Intercom einer anderen Firma kann dieselbe
Schnittstelle bedienen (direkt oder über einen kleinen Adapter-Node) und ersetzt unseres, ohne dass Orchestrator oder Shell
geändert werden. Dasselbe Muster gilt für jede weitere Fachfunktion (Bildmischer, Tonmischer, …): Typ + Rollen + Prüfwerkzeug.

## 1. Aufbau

Ein Intercom ist ein **Dienst in einem Node** (ARCHITECTURE §28.5, `docs/entwicklung/MODULE-SCHREIBEN.md` §7). Der Node meldet sich wie jeder
Node bei der NMOS-Registry und bietet zusätzlich ein **Dienst-Manifest** (`GET /service.json`, ohne Anmeldung) an. Das
Dienst-Gateway des Orchestrators (`/api/v1/ext/<dienst>/…`) prüft Anmeldung und Funktionsrecht und leitet an den Node weiter.

Pflicht im Manifest: `"kind": "intercom"`, Name (`[a-z0-9-]`, frei wählbar — er erscheint nirgends fest im Plattform-Code),
Funktionsrechte mit Präfix `<name>.` **oder `intercom.`** (Typ-Rechte: `intercom.use` gilt dann für jeden Anbieter des Typs; beim Wechsel des Anbieters müssen keine Rechtevergaben übertragen werden) und die Routen mit **Rollen** (§2).

## 2. Rollen

| Rolle | Methode, Pfad (Beispiel) | Pflicht | Bedeutung |
|---|---|---|---|
| `panels` | `GET /panels` | ja | Sprechstellen, die die anfragende Person öffnen darf |
| `status` | `GET /status` | ja | Betriebszustand (wer ist online) |
| `deck.state` | `GET /deck/{party}` | nein | Zustand **einer** Sprechstelle für Anzeigen/Stream Deck |
| `deck.command` | `POST /deck/{party}/command` | nein | Befehl an eine Sprechstelle |
| `channels` | `GET /channels` | nein | Kanäle zur Auswahl (z. B. beim Einladen einer Handy-Kamera) |
| `guest.create` | `POST /guests` | nein | befristeten Gast-Zugang ausstellen |
| `guest.revoke` | `DELETE /guests/{id}` | nein | Gast-Zugang widerrufen |
| `guest.reactivate` | `POST /guests/{id}/reactivate` | nein | neue Gültigkeit für einen (abgelaufenen) Zugang, Link bleibt; Körper `{"ttl_minutes":…}` (Kommentarplatz zusätzlich `picture`, `preview`) |
| `event.return.create` | `POST /event-returns` | nein | Rückweg zu einer Leitung eines Events anlegen (idempotent über `key`) |
| `event.return.delete` | `DELETE /event-returns/{id}` | nein | alle Rückwege eines Events abbauen (`{id}` = Event-Kennung) |
| `event.links.set` | `PUT /event-links/{id}` | nein | Sprechwege eines Events setzen (ganzer Satz, wiederholbar; `{id}` = Event-Kennung) |
| `event.links.delete` | `DELETE /event-links/{id}` | nein | alles abbauen, was das Event gebracht hat |
| `settings.apply` | `PUT /settings` | nein | Einstellungs-Kern des Platzes übernehmen (§10); Profil `settings` |
| `event.demand.put` / `.get` / `.delete` | `PUT`/`GET`/`DELETE /demands/{id}` | nein | Profil `event-links@2`: befristeten Bedarf setzen, abfragen, zurücknehmen (§9) |
| `panel.notice` | `POST /panel-notices` | nein | Textanzeige an Sprechstellen (kein Ton), z. B. ein Alarmhinweis |

Die Pfade wählt die Implementierung; maßgeblich sind Rolle, Methode und die Anzahl der Platzhalter (`{party}` = Teilnehmer-ID).
Clients finden die Route über `GET /api/v1/ext` (Typ `intercom`, `roles`), nie über einen festen Pfad oder Namen.

### Formen (Pflichtfelder; weitere Felder sind erlaubt)

* `panels`: `{"panels":[{"party_id":1,"name":"Regie 1","url":"https://…/panel?token=…"}]}` — `url` öffnet die Sprechstelle im
  Browser (Mikrofon: HTTPS oder `localhost`). Die Liste enthält nur Sprechstellen, die die Person öffnen darf.
* `status`: `{"parties":[{"id":1,"name":"Regie 1","online":true}]}`.
* `deck.state`: `{"me":{"id":1,"muted":false,"forced":false,"force":false,"dnd":false},"channels":[{"id":1,"name":"Regie",
  "talk_allowed":true,"talk":false,"listen":true,"listen_on":true,"level":1.0,"speakers":[2]}],"parties":[{"id":2,"name":"Kamera",
  "online":true,"speaking":false,"dnd":false}]}`.
* `deck.command`: Körper = ein Befehl als JSON-Objekt mit Feld `t`: `talk {ch,on}`, `listen {ch,on}`, `level {ch,v}` (0…1,5),
  `pan {ch,v}` (−1…1), `solo {ch,on}`, `mute {on}`, `dnd {on}`, `call {to:[id…]|"all",on}`.
* `channels`: `{"channels":[{"id":1,"name":"Regie","kind":"party"}]}` (`kind`: `party` | `ifb`).
* `guest.create`: Körper `{"name":"Kamera 2","ttl_minutes":720,"routes":[{"ch":1,"talk":true,"listen":true}]}`, Antwort
  `{"id":100000,"url":"https://…/panel?token=…","expires":"…","routes":[…]}` — die `url` öffnet eine Sprechstelle ohne Konto.
  Sie darf mit `?embed=1` kompakt eingebettet werden (iframe, `allow="microphone; autoplay"`). Rechte: `<name>.guest` oder `.admin`.
  Optional `"audio":true` (statt `routes`): Ton-Gast — der Dienst legt Rückweg- und Mikrofonkanal samt Programmeingang
  (`ret_in`) und Mix-Ausgang (`mic_out`) an und liefert beide Nummern in `audio`; Widerruf/Ablauf räumt sie wieder ab.
  Optional `"kind":"commentary"` (Kommentarplatz, seit 2026-12-27) mit `latency_ms` (10–80, Vorgabe 20), `channels`
  (Gesprächskanäle), `directors` (Teilnehmer mit Sprechweg in den Kopfhörer) und `preview` (zweites Bild, Vorschau/PST, gleiche Form; im Link als `pic2`/`pt2`), `user` (Anmeldename; diese Person bekommt
  den Platz in `GET /panels` als `commentary: [{name,url}]`) und `picture` (`{"url","token","node"}`, wird
  nur in den Gast-Link durchgereicht). Ein Dienst ohne Kommentarplätze darf diese Felder übergehen.
* `event.return.create` (Kap. 106.12, Verallgemeinerung des Ton-Gasts): Körper `{"key":"<event>/<leitung>","event":"<event>","name":"PGM",
  "mode":"mix"|"guest","ttl_minutes":1440}`. Der Dienst legt an: einen **IFB-Kanal** (Programm + Regie, Ducking 12 dB), einen
  **Programmeingang** `ret_in` (dort wird die Rückweg-Quelle, bei der der Kommentar schon abgezogen ist, hineinverbunden) und
  - `mode="mix"`: einen **Mix-Ausgang** `ret_out`, der den Rückwegkanal ausgibt (für eine SRT-/RIST-Rückleitung),
  - `mode="guest"`: Mikrofonkanal samt Anbindung `mic_out` und einen Gast-Link (`url`) für Browser/Handy.
  Antwort 201 `{"return":{"key","event","name","mode","ret_channel","ret_in","ret_out"|"mic_out",…},"guest":{…}|null}`. Gleicher `key` ein
  zweites Mal gibt den vorhandenen Rückweg zurück (kein Fehler). Rechte: `<name>.guest` oder `.admin`.
* `event.return.delete`: räumt alle Rückwege des Events samt Kanälen, Teilnehmern und Gästen ab; kein Rückweg ist kein Fehler.
* `event.links.set` (Kap. 114): Körper `{"name":"<Event>","channels":[{"key":"…","existing":<Kanal-ID>|"name":"…","program":bool,"output":bool,
  "members":[{"users":[],"groups":[],"parties":[],"talk":bool,"listen":bool}]}]}`. Antwort `{"channels":[{"key","id","ret_in","mix_out"}],"warnings":[]}`
  (`ret_in`/`mix_out` 0 = nicht verlangt oder kein Anschluss frei). **Überlagerung:** die Handkonfiguration bleibt unverändert, nichts wird
  entzogen, überlappende Events addieren sich. Personen und Gruppen wirken auf die Sprechstellen, die sie schon haben (sonst Warnung).
* `event.links.delete`: idempotent.
* `channels` liefert zusätzlich `parties` (`[{id,name}]`) zur Auswahl am Event.
  Antwort `{"ok":true,"removed":N}`.
* `panel.notice` (Kap. 106.13d): Körper `{"text":"…","severity":"info|warning|error|critical","to":[id…]|"all","event":"<optional>"}`; `text` 1–200 Zeichen. Der Dienst zeigt den Text an den verbundenen Sprechstellen an (Banner, kurzer Signalton; **kein** Audio im Mix). Antwort 200 `{"ok":true,"delivered":N}` (N = gerade verbundene Empfänger; 0 ist kein Fehler, nicht Verbundene erhalten den Hinweis nicht nachträglich). Rechte: `<name>.guest` oder `.admin`.
* Rechte: `deck.*` nur für Sprechstellen, die die Person bedienen darf (eigene bzw. mit Administrationsrecht alle).

## 3. Sicherheit (gilt für jeden Dienst)

* Der Node nimmt **Dienst-Routen nur mit dem Dienst-Token** an (`X-OMP-Service-Token`, Wert aus `OMP_SERVICE_TOKEN`, vom
  Orchestrator beim Start gesetzt); ohne Token 401/403.
* Identität kommt als Header des Gateways (`X-OMP-User`, `-Groups`, `-Features`, `-Request-Host`, `-Node-Base`) und gilt nur mit
  gültigem Token. Ein Client kann sie nie selbst setzen.
* Audit: Antwort-Header `X-OMP-Audit` (URL-kodiertes JSON `{object, action, details}`); das Gateway schreibt den Eintrag.

## 4. Oberfläche

Der Dienst bringt seine Bedienoberflächen **selbst** mit (Manifest `ui`/`tiles`, `bundle` ohne führenden `/` = Datei des Dienstes
unter `<base>/ui/<datei>`, vom Gateway als `/api/v1/ext/<name>/_ui/<datei>` ausgeliefert):

* Admin-Tab (Einrichtung), Kachel der Operator-Konsole: ESM-Bundles, die ein Custom Element registrieren und die Host-Schnittstelle
  der Shell nutzen (`globalThis.__omp`: `t`, `apiFetch`, `showToast`, …; `ui/modules/host.ts`).
* Stream Deck: das Element der Node-Oberfläche (`/ui/bundle.js`) stellt die Eigenschaft `streamDeck` bereit
  (`ui/shell/streamdeck/adapter.ts`). Unsere Implementierung: `ui/modules/intercom/panel.ts`.

## 5. Weitere Erwartungen an ein Intercom (außerhalb des Dienstmanifests)

* **On Air:** schreibbarer Node-Parameter `onAir` (boolean) über die generische Parameter-API; dazu optional der Tally-Bus.
* **Programmton/Anbindung:** MXL/IS-05 wie jeder Medien-Node (Sender/Receiver in der Registry).
  **Anschluss-Tags (IS-04):** Die Plattform findet Programmeingänge und Mix-Ausgänge **über Tags**, nicht über die Bezeichnung. Jeder
  Receiver für Programmton trägt `urn:x-omp:port` = `program-in`, jeder Sender eines Mix-Ausgangs `mix-out`; `urn:x-omp:port-index` ist die
  Nummer ab 1 (die Nummern `ret_in`/`mix_out` der Rollen `event.return.create` und `event.links.set` verweisen darauf). Ältere Implementierungen
  ohne Tags werden noch über das Textende der Bezeichnung („Programm N“, „Intercom Mix N“) gefunden, mit einer Warnung im Orchestrator-Log;
  dieser Rückfall entfällt in einer späteren Version.
* **Metriken:** `metrics` im Manifest (Prometheus-Textformat) — empfohlen: `omp_intercom_parties`, `omp_intercom_late_ticks_total`.
* **Daten:** der Dienst hält seine Konfiguration selbst; mit `backup`/`import` im Manifest sorgt das Gateway für Sicherungskopie
  und Wiederherstellung in der Datenbank des Orchestrators (optional).

## 6. Prüfen

```
cd orchestrator
go run ./cmd/serviceconformance -node http://<node>:<port> -token <Dienst-Token> [-party <id>] [-mutate]
```

prüft Manifest und Vertrag, die Form der Antworten, dass jede Route ohne Token gesperrt ist, dass unbekannte Routen 404 liefern
und dass die Oberfläche ausgeliefert wird. Eine Implementierung gilt als vertragstreu, wenn alle Prüfungen bestehen. Die Prüfung meldet außerdem die erfüllten **Profile** des Platzes (aus den Rollen abgeleitet: `basis`, `deck`, `guest`, `event-return`, `event-links`, `notice`); das Pflichtprofil `basis` (`panels`, `status`) muss erfüllt sein. Als Gegenprobe gibt es die Attrappe `cmd/fakeintercom` (eigene Namen, Pfade und Rechte, kein Ton): ihr Test in der CI lässt die Prüfsuite gegen sie laufen. Dieselben
Prüfungen laufen beim Entdecken im Gateway (ein Manifest, das den Vertrag verletzt, wird nicht übernommen).

## 7. Ein anderes Produkt einsetzen (Ablauf)

1. Adapter-Node (oder Produkt mit eigener Schnittstelle) implementiert Manifest und Rollen; Funktionsrechte `<name>.use`/`.admin`.
2. `serviceconformance` besteht.
3. Den Node im Katalog eintragen und unseren `omp-intercom` nicht starten (oder stoppen). Rechte, Tabs, Kacheln und Stream Deck
   folgen dem neuen Dienst; deklariert der neue Dienst Typ-Rechte (`intercom.*`), bleiben bestehende Rechtevergaben gültig; bei Namens-Rechten (`<name>.*`) müssen sie auf die neuen IDs übertragen werden.

## 8. Kennungen (Teilnehmer, Kanäle)

Kennungen von Sprechstellen (`partyId`, `stations`, `parties`) und Kanälen (`channelId`, `existing`) sind für die Plattform
undurchsichtig: Ein Dienst darf Zahlen oder Text vergeben. Gespeicherte Daten mit Zahlen bleiben gültig. Eine rein dezimale
Kennung (ohne führende Null) geht als JSON-Zahl über die Leitung, jede andere als Text; ein Dienst, der Zahlen vergibt, merkt
keinen Unterschied. Die Plattform sortiert und vergleicht Kennungen nur als Text und rechnet nie mit ihnen.
Das mitgelieferte Intercom vergibt Zahlen und lehnt Text-Kennungen ausdrücklich ab (kein stilles Umdeuten); Dienste mit Text-Kennungen sind damit austauschbar.

## 9. Profil `event-links@2` (Bedarf statt Befehl)

Der Aufrufer meldet, **wer in welcher Gruppe miteinander sprechen soll**; der Dienst entscheidet, wie er das umsetzt, und meldet,
was er erfüllt hat. Das Profil gilt, wenn der Dienst alle drei Rollen `event.demand.put`, `.get` und `.delete` meldet (auch ohne
die Rollen von Version 1). Der Aufrufer fragt das Profil ab und fällt auf `event.links.set` (Version 1) zurück, wenn es fehlt.

`PUT /demands/{id}` (`{id}` = Schlüssel des Aufrufers, z. B. die Event-Kennung):

```json
{"profile":"intercom/event-links@2","owner":"mcr","label":"Derby","lease_s":60,
 "groups":[{"key":"produktion","label":"Produktion","existing":3,
   "members":[{"ref":"user:anna","talk":true,"listen":true},{"ref":"group:regie","listen":true},{"ref":"station:7","talk":true}],
   "program_in":{"want":true},"mix_out":{"want":true},"hints":{"duck_db":12}}]}
```

* `ref`: Text mit Präfix `user:`, `group:` (Identitäten der Plattform) oder `station:` (Kennung des Dienstes, nicht übertragbar).
  `role:` löst der Aufrufer selbst auf; ein Dienst darf es mit `unsupported_ref` ablehnen. Unbekanntes wird **je Teilnehmer**
  abgelehnt (`rejected` mit `reason`), die Gruppe bleibt `partial`.
* `existing` (optional): bestehender Kanal des Dienstes; ohne entsteht ein eigener Kanal mit `label`.
* `program_in`/`mix_out`: Wunsch nach einem Programmeingang (Ton in die Gruppe) bzw. Mix-Ausgang (Mix der Gruppe heraus).
* `hints`: Wünsche ohne Zusage; was der Dienst nicht umsetzt, steht in `hints_ignored`.
* `lease_s` (Standard 60, höchstens 3600): ohne Erneuerung räumt der Dienst den Bedarf selbst ab. Der Aufrufer erneuert wiederholt.

Antwort 200: `{"state":"applied|partial","groups":[{"key","state":"applied|partial|failed","provider_ref","program_in":{"port":N},
"mix_out":{"port":N},"members":[{"ref","state":"rejected","reason"}],"hints_ignored":[…]}],"warnings":[…],"expires_in_s":N}`.
Anschlüsse werden als **Nummer des Anschlusses** gemeldet (Tag `urn:x-omp:port-index`, Rollen `program-in` bzw. `mix-out`, §5);
die Plattform findet den Anschluss über das Tag. `GET` liefert die letzte Antwort mit Restlaufzeit (404 ohne Bedarf), `DELETE` ist
wiederholbar. Rechte wie `event.links.set`.

## 10. Einstellungen (Kern und Anbieter-Schicht)

Die Plattform definiert den **Kern** je Platz (Felder mit Typ, Grenzen, Vorgabe und Beschriftung de/en; eine Teilmenge von JSON
Schema ohne zusätzliche Bibliothek) und zeigt ihn als Standardformular unter Administration → Plattform → Plätze und Anbieter.
Kern Intercom: `guest_max_minutes` (ganze Zahl 5–10080, Vorgabe 10080: längste Gültigkeit eines Gast-Zugangs).

* `GET /api/v1/slots/{type}/settings` liefert `fields`, gespeicherte (`stored`) und wirksame (`values`) Werte.
* `PUT /api/v1/slots/{type}/settings` `{"values":{…}}` (Recht Administrator): Die Plattform prüft den Kern und lehnt unbekannte Felder und
  Bereichsverletzungen **je Feld** ab (400 `{"error","fields":{"<feld>":"<grund>"}}`). Felder mit Präfix `x-` gehören dem Anbieter.
* Meldet der wirksame Dienst die Rolle `settings.apply` (`PUT /settings`), bekommt er das **zusammengesetzte Dokument** (Vorgaben plus
  gespeicherte Werte plus `x-`-Felder). Er antwortet 200 oder lehnt feldgenau ab (400 `{"fields":{…}}`); Abgelehntes wird nicht
  gespeichert. Ohne die Rolle speichert die Plattform nur (`applied:false`).
* Der Dienst behält die Einstellungen selbst (hier in seiner Konfigurationsdatei), sie überstehen also einen Neustart des Dienstes.
