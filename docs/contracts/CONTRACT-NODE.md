# Node-Vertrag (Version 1.0)

Ein Node beschreibt sich mit `GET /descriptor.json` (`docs/descriptor-v0.schema.json`). Zwei optionale Felder ordnen ihn
ein:

```json
{ "contractVersion": "1.0", "capabilities": ["params", "readiness", "state"], "parameters": [], "methods": [] }
```

| Fähigkeit | Zusage |
|---|---|
| `params` | `GET`/`PATCH /params/<name>` für die beschriebenen Parameter |
| `readiness` | Das Lebenszeichen (`omp.health.<id>`) enthält `media_ready` |
| `state` | `GET /state` liefert den Zustand, `POST /state` stellt ihn wieder her |

| Stufe | Voraussetzung | Was die Plattform damit tun kann |
|---|---|---|
| Basis | keine Angabe (Anmeldung, Verbindungen) | Verschalten, Starten, Stoppen |
| Gesteuert | `params` und `readiness` | zusätzlich Parameter führen, Ausfall der Medien erkennen |
| Zustandsübernahme | zusätzlich `state` | Zustand beim Umzug und beim Neustart mitnehmen |

„Zustandsübernahme“ heißt nicht „unterbrechungsfrei“: Ein Umzug bleibt ein Start der neuen und ein Stopp der alten Instanz.

Rust-Nodes mit dem Node-SDK melden die Felder selbst. Andere Nodes tragen sie ein oder lassen sie weg; ohne Angabe läuft
ein Node wie bisher. Die Umzugswarnung richtet sich nicht nach der Angabe, sondern danach, ob `GET /state` antwortet.

Prüfen: `make contract NODE_URL=http://…` (Zeile „Vertragsstufe“).

## Versionen und Abkündigung

Ergänzungen erhöhen die Nebenversion. Unverträgliche Änderungen erhöhen die Hauptversion; die bisherige wird danach
mindestens `OMP_API_STABILITY_MONTHS` Monate (Vorgabe 12) weiter unterstützt. Eine unbekannte Hauptversion wird als
Basis behandelt.
