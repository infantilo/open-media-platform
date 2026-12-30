# Föderationsvertrag 1.0

Austausch zwischen zwei eigenständigen Anlagen. Umsetzung: `orchestrator/internal/modules/federation`. Stand: Kennung, Dokument und
Zustandsberechnung sind gebaut; Kopplung, Übertragung und Buchung folgen.

## Grundregeln

- Jede Seite führt je Partner **ein** Dokument mit fortlaufender Revision. Jedes Feld hat genau einen Eigentümer; der Partner
  schreibt nie in fremde Felder.
- Ein Austausch überträgt das eigene Dokument und liefert das des Partners. Wiederholungen sind unschädlich.
- Zustände werden aus beiden Dokumenten **berechnet**, nicht übertragen. Zeitangaben in UTC.
- Unbekannte Felder werden ignoriert **und erhalten**. Gleiche Hauptversion ist verträglich. Andere Hauptversion: Laufendes bleibt,
  neue Buchungen sind gesperrt.
- Eingehende Texte sind fremde Daten: nie als HTML, Pfad, Befehl oder Adresse verwenden.
- Nie im Dokument: Konten, Tokens, Dienstgeheimnisse, Passphrasen, interne Kennungen, Hostnamen, Workflownamen.

## Dokument

| Feld | Inhalt | Eigentümer |
|---|---|---|
| `contract` | `{major, minor}` | Absender |
| `site` | `id` (dauerhaft), `name`, `epoch`, `clock` (`ptp`, `ntp`, `free`, `unknown`), `capabilities` | Absender |
| `revision`, `sentAt` | Stand | Absender |
| `offers[]` | `id`, `name`, `media`, `format`, `audioTracks`, `validFrom`, `validTo`, `available` | Anbieter |
| `bookings[]` | `id`, `offerIds`, `from`, `to`, `purpose`, `transport`, `cancelled` | Abnehmer |
| `decisions[]` | `bookingId`, `accepted`, `reason`, `conditions` | Anbieter |
| `links[]` | `bookingId`, `role`, `state` (`idle`, `ready`, `running`, `fault`, `ended`), Bitrate, Verlust, Umlaufzeit, Latenz | je Ende die eigene Seite |

## Zustand einer Buchung

`requested → accepted → ready → running → ended`, dazu `rejected`, `cancelled`, `disturbed`. `diverged`: die Enden widersprechen
sich, jede Seite steuert nur ihres. `overrun`: Buchungsende erreicht, Signal läuft noch.

| Bedingung (in dieser Reihenfolge) | Zustand |
|---|---|
| storniert | `cancelled` |
| abgelehnt | `rejected` |
| ein Ende `ended` | `ended` |
| Ende der Zeit, nichts läuft | `ended` |
| keine Entscheidung | `requested` |
| ein Ende `fault` | `disturbed` |
| Empfänger läuft | `running` |
| Sender läuft, oder beide bereit | `ready` |
| sonst | `accepted` |

## Prüfung eines eingehenden Dokuments

| Befund | Bedeutung | Folge |
|---|---|---|
| `own-id` | der Partner trägt unsere Kennung | geklonte Anlage melden, nichts übernehmen |
| `wrong-site` | andere Kennung als gekoppelt | ablehnen |
| `incompatible` | andere Hauptversion | Laufendes bleibt, Neues gesperrt |
| `cloned` | eine frühere Epoche meldet sich wieder | zwei Anlagen mit einer Kennung melden |
| `restored` | neue Epoche oder kleinere Revision | nichts automatisch beenden, Verwaltung bestätigt |
| `ok` | — | Stand übernehmen |

Die Kennung liegt in der Datenbank und übersteht Neustart und Leaderwechsel. Die Epoche wechselt, wenn der Datenbankcluster neu
aufgesetzt wurde. Eine Kopie einer Anlage bekommt über `POST /api/v1/federation/identity/reset` eine neue Kennung.

## Einschalten

Das Modul ist aus. `OMP_MODULES_ENABLE=federation` schaltet es ein.

## Kopplung und Partner-Zugang

TLS 1.3 in beide Richtungen mit Client-Zertifikat; geprüft wird nicht eine Zertifizierungsstelle, sondern der SHA-256 genau dieses
Zertifikats und seine Gültigkeit. Zugang nur auf dem Leader; der Partner probiert die genannten Adressen der Reihe nach.

| Aufruf | Zulassung | Inhalt |
|---|---|---|
| `POST /federation/v1/pair` | Einladungswert (einmalig, 30 min, gespeichert als Hash) | `{token, hello}` → `hello` |
| `POST /federation/v1/hello` | Zertifikat eines Partners | `hello` ↔ `hello`, alle 10 s |

| `POST /federation/v1/sync` | aktiver Partner | Dokument ↔ Dokument, alle 10 s und bei Änderungen |
| `POST /federation/v1/media` | aktiver Partner, zugesagte Buchung | `{bookingId, uri, passphrase}`; die wartende Seite (Abnehmer) nennt sie oder wird gefragt. Nicht Teil des Dokuments |

Rückton: dieselbe `media`-Nachricht trägt zusätzlich `returnUri` und `returnPassphrase` (eigene Passphrase, nur Ton; der Abnehmer
wartet, der Anbieter ruft an). Fehlen die Felder, baut der Anbieter den Rückton ab. Der Abnehmer nennt sie nur, solange sein
Mix-minus belegt ist; die Ziel-Prüfung (`OMP_FEDERATION_MEDIA_NETS`) gilt auch hier.

Dokumentfelder `links[].onAir` (Empfänger: Signal auf Sendung) und `material[]` (`id`, `name`, `size`, `sha256`);
`GET /federation/v1/material/{id}` (mit `Range`) liefert nur dem Partner, dem die Datei übergeben wurde.

`hello`: `siteId`, `name`, `contract`, `confirmed`, `urls`, `nextFingerprint`. Einladungscode: `omp-fed1.` + Base64 von
`{u: Adressen, f: Fingerabdruck, t: Einladungswert}`. Aktiv ist eine Kopplung erst, wenn beide Seiten bestätigt haben.
