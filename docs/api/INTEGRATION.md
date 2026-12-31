# Externe Systeme anbinden

Für Programme, die Daten mit der Plattform austauschen (z. B. ein Planungs- oder Datensammelsystem). Feldbeschreibungen:
`GET /api/v1/openapi.json` (mit Anmeldung oder Dienstzugang); alle Routen mit Recht und Stufe: [REFERENZ.md](REFERENZ.md).
Die hier genannten Routen sind noch **Vorschau** (`x-stability: preview`): sie können sich ändern.

## Zugang

Ein Admin legt unter Administration → Dienstzugänge einen Zugang an: Name, Freigaben, Sendekanäle, freiwillig Netze (CIDR),
Laufzeit bis 24 Monate. Jede Anfrage trägt `Authorization: Bearer ompsv_…`. Der Token gehört in eine geschützte Datei oder
einen Secret-Speicher, nie in eine URL. Außerhalb eines vertrauenswürdigen Netzes nur über HTTPS senden.

| Freigabe | Heute nutzbar |
|---|---|
| `schedule.read` | `GET /api/v1/playout/channels/{id}`, `GET …/{id}/feed/parts` |
| `asrun.read` | `GET …/{id}/as-run`, `GET …/{id}/pull-list` |
| `schedule.write` | `PUT`/`DELETE …/{id}/feed/parts/{part}` — [Format](../contracts/CONTRACT-SCHEDULE-FEED.md); Zustellung an die Automation: `GET …/feed/parts` (`delivery`) |
| `media.write` | `PUT`/`GET /api/v1/media/external/{mediaId}` |
| `ads.write` | noch keine Route |

```sh
curl -H "Authorization: Bearer $(cat token)" \
  "https://<host>/api/v1/playout/channels/<kanal>/as-run?from=2027-01-05T00:00:00Z&limit=500"
```

## Antworten und Fehler

| Status | Bedeutung |
|---|---|
| 401 | Token falsch, abgelaufen, gesperrt oder Absender nicht in den Netzen |
| 403 | `code` nennt den Grund: `service.route-not-allowed`, `service.scope-missing`, `service.channel-not-allowed` |
| 404 | Kanal unbekannt |
| 409 | z. B. für den Kanal läuft keine Automation (`pull-list`) |
| 429 | mehr als 120 Anfragen je Minute; `Retry-After` beachten |
| 503 | vorübergehend nicht verfügbar; wiederholen |

Fehler der Schranke sind JSON (`{"error","code","details"}`); ältere Routen antworten mit Text. Unbekannte Felder in
Antworten übergehen.

## Sendeprotokoll abholen

Die Liste kommt neueste zuerst. `key` kennzeichnet einen Eintrag dauerhaft; ein Eintrag erscheint erneut, wenn sein Ende
nachgetragen wird — Empfänger ersetzen ihn anhand von `key`. Bis es einen Abruf mit Fortsetzungsmarke gibt, mit `from`
überlappend abfragen (z. B. die letzte Stunde).
