# Zulieferung von Sendelisten (`omp-feed/1`)

**Stand: Vorschau.** Die Plattform nimmt Abschnitte an und stellt die daraus zusammengesetzte Liste der Playout-Automation
des Kanals zu. Zwei Schalter, beide standardmäßig aus: das Modul `feed` (`OMP_MODULES_ENABLE=feed`) und je Kanal das Plugin
`schedule-feed` an der Automation (`PATCH /api/v1/nodes/{node}/plugins/schedule-feed` mit `{"enabled":true}`).

Anmeldung: Dienstzugang mit `schedule.write`/`schedule.read` ([INTEGRATION](../api/INTEGRATION.md)); Menschen brauchen
`operate` (schreiben) bzw. `view` (lesen).

## Routen

Basis: `/api/v1/playout/channels/{id}/feed`

| Route | Zweck |
|---|---|
| `PUT /parts/{part}` (`?dryRun=true`) | Abschnitt vollständig ersetzen |
| `DELETE /parts/{part}` | Abschnitt zurückziehen |
| `GET /parts`, `GET /parts/{part}` | gespeicherter Stand |

Ein **Abschnitt** (`part`, z. B. `2027-01-05`; A–Z, a–z, 0–9, `. _ -`, höchstens 64) wird immer als Ganzes ersetzt.

## Dokument

```json
{"schema":"omp-feed/1","source":"scheduling-hub","revision":42,"startAt":"2027-01-05T05:00:00Z",
 "events":[
  {"externalKey":"E-1001","type":"clip","title":"Magazin, Teil 1","mediaId":"MAG-0815",
   "start":{"mode":"fixed","at":"2027-01-05T05:00:00Z"},"durationMs":1500000,
   "marks":{"reference":"timecode","som":"10:00:00:00","eom":"10:25:00:00"},
   "audio":"stereo","aspect":"fit","transition":"cut","metadata":{"episode":"12"}},
  {"externalKey":"W-7/1","type":"clip","mediaId":"SPOT-1","durationMs":30000,"blockKey":"W-7"},
  {"externalKey":"W-7/2","type":"clip","mediaId":"SPOT-2","durationMs":30000,"blockKey":"W-7"}],
 "blocks":[{"blockKey":"W-7","kind":"commercial","replaceable":true,"lockMs":10000,"toleranceMs":500}]}
```

| Feld | Regel |
|---|---|
| `source` | Kennung des Absenders: a–z, 0–9, `-` |
| `revision` | ≥ 1, steigt je Abschnitt. Gleiche Revision mit gleichem Inhalt: 200 ohne Wirkung; sonst 409 |
| `startAt` | RFC 3339; ordnet die Abschnitte und datiert das erste Event |
| `fps` | `{"num":25,"den":1}` (Vorgabe). Timecode-Marken brauchen eine ganzzahlige Bildrate |
| `externalKey` | je Kanal eindeutig (über alle Abschnitte), höchstens 128 Zeichen |
| `type` | `clip` (`mediaId`, ein Name ohne Pfad), `live` (`liveSource`), `hold` |
| `start` | `{"mode":"sequence"}` (Vorgabe) oder `{"mode":"fixed","at":…}` |
| `durationMs` | Pflicht außer bei `hold` oder mit Marken samt EOM |
| `marks` | `reference` `timecode` (`som`/`eom` als `HH:MM:SS:FF`) oder `file` (`somMs`/`eomMs` ab Dateianfang). **EOM ist exklusiv** |
| `audio` | `stereo`, `mono-1`, `mono-2`, `surround51` |
| `aspect` | `fit`, `stretch`, `zoom` |
| `blockKey` | Events eines Blocks folgen aufeinander und stehen in `blocks` |
| `blocks[].kind` | `commercial`, `promo`, `other` |
| `blocks[].lockMs` / `toleranceMs` | für den späteren Werbetausch: 10000–300000 / 0–10000 |
| `metadata` | höchstens 4 KiB, steuert nichts |

Grenzen: 2000 Events je Kanal, 4 MiB je Anfrage.

## Antworten

`202` `{"seq":7,"delivery":"pending"}` — `seq` zählt die Änderungen des Kanals. `dryRun` und unveränderte Wiederholung: `200`.
Ob der Stand angekommen ist, zeigt `GET /parts`: `deliveredSeq`, `delivery` (`applied`/`pending`) und `lastError`.
Fehler: `{"error","code","details":[{"path","code","message","allowed"}]}` mit `feed.invalid` (422),
`feed.revision-conflict` (409), `feed.not-found` (404), `feed.too-large` (413), `feed.bad-json` (400).

## Medien-Metadaten

`PUT /api/v1/media/external/{mediaId}` (Freigabe `media.write`, Menschen `operate`), `GET` liest zurück.

```json
{"title":"Magazin","marks":{"reference":"timecode","som":"10:00:00:00","eom":"10:25:00:00"},"audio":"stereo","aspect":"fit","metadata":{"episode":"12"}}
```

Felder: `title`, `durationMs`, `marks`, `audio`, `aspect`, `metadata` — alle freiwillig, Regeln wie beim Event. Sie sind
**Vorgaben** für Clip-Events mit dieser `mediaId`; Angaben am Event gehen vor. Timecode-Marken gelten in der Bildrate des
Abschnitts. Eine Änderung stellt die betroffenen Listen neu zu (`{"channels":[…]}`). Am besten die Metadaten **vor** der
Liste senden: ohne `durationMs` oder Marken am Event wird die Liste sonst abgelehnt. Die Kennungen gelten anlagenweit.

## Zustellung und Übernahme

- Der Orchestrator (nur der Leader) stellt binnen weniger Sekunden zu und wiederholt bei Fehlern (bis 30 s Abstand); nach
  60 s ohne Erfolg gibt es den Alarm „Sendeliste nicht zugestellt“.
- **Die Automation führt.** Die Zulieferung nimmt nichts auf Sendung und schaltet nicht um. Ein beim ersten Liefern schon
  laufendes Event wird nur gecued.
- Vergangenes wird nicht geladen. Das laufende Event bleibt unangetastet, kurz vor dem Wechsel wird nichts mehr getauscht
  (`freezeSec`, `minRecueSec`).
- Was der Bediener geändert oder entfernt hat, bleibt so (Zuordnung über `externalKey`). Lädt er eine andere Liste, kommt
  die gelieferte erst mit der nächsten Änderung des Zulieferers wieder dazu.
- Nicht zusammen mit Fremdplaylist-Mitlauf oder Parallelkanal.
- `audio`-Namen wirken nur, wenn das Plugin sie in `audioMap` einer Ton-Zuordnung zuweist; `live`-Quellen über `liveMap`
  (sonst Auswahl nach Tag).

## Kurzfristiger Tausch (z. B. Werbung)

Die gelieferte Liste enthält den **Standard** (Default-Werbeblock). Bis kurz vor Sendung kann er ersetzt werden; die Grundliste
bleibt gespeichert. Ersetzbar ist, was `"replaceable":true` trägt: ein Block (Eintrag in `blocks`) oder ein einzelnes Event.

| Route | Zweck |
|---|---|
| `GET …/feed/blocks?from&to` | ersetzbare Blöcke/Events mit `startsAt`, `replaceableUntil`, `durationMs`, `state` |
| `PUT` / `DELETE …/feed/blocks/{blockKey}/replacement` | Block ersetzen / Standard wiederherstellen |
| `PUT` / `DELETE …/feed/events/{externalKey}/replacement` | ein Event ersetzen (Schlüssel URL-kodieren, `/` = `%2F`) |

Freigabe `ads.write` (Menschen: `operate`). `?dryRun=true` prüft, ohne etwas zu ändern (die Sperre der Automation prüft erst der echte Aufruf).

```json
{"replacementId":"R-55","revision":1,"decision":{"reason":"zielgruppe-a"},
 "events":[{"externalKey":"R-55/1","type":"clip","title":"Spot","mediaId":"SPOT-9","durationMs":60000}]}
```

Antwort `200` mit `state` `armed` (bei der Automation) oder `accepted` (gespeichert, noch nicht zugestellt), dazu
`replaceableUntil` und `lengthDeltaMs`.

- **Frist:** `Beginn − lockMs` (10 s, je Block bis 300 s). Der Beginn ist aus der Liste geschätzt; maßgeblich ist am Ende die
  Automation.
- **Sperre:** `409 feed.locked`, wenn die Frist vorbei ist, der Block läuft, unmittelbar ansteht oder der Bediener eines seiner
  Events geändert hat. Dann bleibt der Block unverändert; ein Block wird nie halb getauscht. Zustand danach: `expired`.
- **Länge:** Summe wie der Standard, Abweichung höchstens `toleranceMs` (Vorgabe 500 ms), sonst `422`. Es wird nicht aufgefüllt.
- **Revision:** muss steigen; dieselbe Anfrage zu wiederholen ist gefahrlos.
- **Medien:** die Automation prüft vor dem Tausch, ob jedes Ersatzmedium jetzt spielbar ist (Datei am Player oder
  bereites Asset, Segment abgesteckt). Sonst `422` mit `media-missing` je Event; der Standard bleibt. Ist die Automation
  nicht erreichbar: `503 feed.unverified`.
- Neue Grundliste: der Tausch bleibt, solange der `blockKey`/`externalKey` vorkommt.
- Nachweis: im Sendeprotokoll steht der `externalKey` des ausgestrahlten (Ersatz-)Events.

## Asset-Zuordnung und Segmente

- `assetId` (Event oder Medien-Metadaten): fest dieses Asset der Plattform. Bis es zugeordnet ist, wird **keine**
  gleichnamige Datei an seiner Stelle gespielt.
- `segment` (ab 1, statt `marks`): das abgesteckte, freigegebene Sendesegment aus der Eingangskontrolle. Ohne Freigabe
  wird das Event nicht als ganze Datei gespielt, sondern es greift die Ausfallrichtlinie.
- Ohne beides sucht die Automation die `mediaId` als Datei am Player bzw. als Asset dieses Namens.

## Was lief

`GET …/feed/blocks` ergänzt aus dem Sendeprotokoll: `onair`, `aired` (alle Events vollständig), `partial` (eines fehlt
oder wurde gekürzt), mit `airedEvents`/`totalEvents`.

## Noch nicht gebaut

Ergebnis je Event, Ändern einzelner Events ohne Tauschregeln.
