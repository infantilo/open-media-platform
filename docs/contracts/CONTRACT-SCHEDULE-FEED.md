# Zulieferung von Sendelisten (`omp-feed/1`)

**Stand: Vorschau.** Die Plattform nimmt Abschnitte an, prüft und speichert sie. Die **Zustellung an die Playout-Automation
fehlt noch** — `delivery` steht deshalb auf `pending`, nichts davon geht auf Sendung. Modul `feed`, standardmäßig aus
(`OMP_MODULES_ENABLE=feed`).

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
Fehler: `{"error","code","details":[{"path","code","message","allowed"}]}` mit `feed.invalid` (422),
`feed.revision-conflict` (409), `feed.not-found` (404), `feed.too-large` (413), `feed.bad-json` (400).

## Noch nicht gebaut

Zustellung an die Automation, Ergebnis je Event, Ändern einzelner Events, Werbeblocktausch, Medien-Metadaten.
