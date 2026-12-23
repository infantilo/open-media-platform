# Eigene Medienfunktion als Container-Node einbinden

Anleitung für Administratoren und Autoren: wie eine Funktion, die **nicht** unseren Node-Contract spricht (z. B. aus [mxl-stack](MXL-STACK-FUNKTIONEN.md)), in OpenMediaPlatform läuft. Die Funktion wird nicht verändert.

**Der einfachste Weg ist das Funktionsverzeichnis:** Autoren beschreiben die Funktion in einer Datei
([Anleitung](../../deploy/function-directory/CONTRIBUTING.de.md)), Administratoren importieren sie unter **Administration › Funktionsverzeichnis**
([HANDBUCH §9.5](../HANDBUCH.md)). Der unten beschriebene Weg von Hand bleibt für eigene Versuche und Sonderfälle.

English version: [ADD-YOUR-OWN-FUNCTION.md](ADD-YOUR-OWN-FUNCTION.md).

Du willst stattdessen einen eigenen Node bauen (mit oder ohne KI)? Siehe [NODE-TUTORIAL.md](../entwicklung/NODE-TUTORIAL.md).

## Was die Funktion mitbringen muss

- Eine NMOS-Node, die sich per Env-Variablen (`NMOS_REGISTRY_ADDRESS`/`_PORT`) an einer IS-04-Registry anmeldet. Ihre Receiver nehmen IS-05-Verbindungen mit
  `mxl_domain_id` und `mxl_flow_id` als Transportparametern an.
- Webport, NMOS-Port, angekündigte Adresse und Label sind per Env einstellbar, damit jede Instanz eigene Ports bekommt.
- Die MXL-Domain wird per Env-Pfad gelesen/geschrieben (`MXL_OUTPUT_DOMAIN_DIR`), die Domain-ID kommt per Env (`MXL_OUTPUT_DOMAIN_ID`), damit mehrere
  Funktionen sich eine Domain teilen.
- Ein normaler Container, rootless startbar (`--userns=keep-id`), mit einem Datenverzeichnis für die Einstellungen.
- Optional: `GET /widgets` und `GET /widget/<id>` (eingebettete Oberfläche), `GET /api/v1/config/export` und `POST /api/v1/config/import` (Zustand sichern).

## Schritte

1. **Image holen** (der Import prüft nur, dass es lokal vorhanden ist; sonst antwortet er mit 422). Offline: Archiv mit `podman load -i <datei>.tar` laden.
   ```
   podman pull ghcr.io/leeo86/mxl-color-corrector:1.2.3
   ```
2. **Katalogeintrag schreiben** (JSON, Vorlage unten). Werte in `env` dürfen Platzhalter enthalten, die OMP je Instanz einsetzt: `{{port}}` (Webport),
   `{{extraPort}}` (NMOS-Port), `{{hostIP}}`, `{{registryHost}}`, `{{registryPort}}`, `{{instance}}`, `{{label}}`, `{{mxlDomain}}`, `{{domainID}}`, `{{uiOrigins}}`.
   Ersetzt werden sie nur in `env` des Katalogs, nie in Optionen oder Startdaten.
3. **Importieren** (Administrator), mit dem Eintrag als `entry.json`:
   ```
   TOKEN=$(curl -s -X POST http://<omp-host>:8000/api/v1/auth/login \
     -H 'Content-Type: application/json' \
     -d '{"username":"<admin>","password":"<passwort>"}' | jq -r .token)
   curl -X POST http://<omp-host>:8000/api/v1/catalog \
     -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d @entry.json
   ```
   Alternativ eine Katalogdatei über `OMP_CATALOG_PATH` angeben. Entfernen: `DELETE /api/v1/catalog/<type>`.
4. **Instanz starten**: im Node-Katalog der Oberfläche (Startdialog) oder `POST /api/v1/instances`. Die Funktion erscheint im Flow Editor, meldet ihre
   NMOS-Node an und lässt sich per IS-05 verbinden. Bietet sie Widgets, erscheinen sie in der Eigenschaften-Leiste und im Bedienplatz.

## Vorlage

```json
{
  "type": "my-function",
  "label": "My Function",
  "vendor": "Meine Firma",
  "softwareVersion": "1.0.0",
  "license": "MIT",
  "runner": "podman",
  "image": "ghcr.io/me/my-function:1.0.0",
  "foreign": true,
  "vendor": "Example Author",
  "softwareVersion": "1.0.0",
  "license": "Apache-2.0",
  "env": {
    "NMOS_REGISTRY_ADDRESS": "{{registryHost}}",
    "NMOS_REGISTRY_PORT": "{{registryPort}}",
    "NMOS_QUERY_ADDRESS": "{{registryHost}}",
    "NMOS_QUERY_PORT": "{{registryPort}}",
    "NMOS_DNS_SD": "false",
    "NMOS_HOST_ADDRESS": "{{hostIP}}",
    "NMOS_SEED": "omp-{{instance}}",
    "NMOS_LABEL": "{{label}}",
    "NMOS_TAGS": "{\"urn:x-omp:instance\":[\"{{instance}}\"]}",
    "WEB_PORT": "{{port}}",
    "NMOS_PORT": "{{extraPort}}",
    "MXL_OUTPUT_DOMAIN_DIR": "{{mxlDomain}}",
    "MXL_OUTPUT_DOMAIN_ID": "{{domainID}}",
    "WIDGET_FRAME_ANCESTORS": "{{uiOrigins}}"
  },
  "mxlAccess": true,
  "mxlMountPath": "/Volumes/mxl",
  "hostNetwork": true,
  "extraPort": true,
  "keepId": true,
  "dataDir": "/config",
  "foreignState": false
}
```

| Feld | Wirkung |
| --- | --- |
| `vendor`, `softwareVersion`, `license` | **Pflicht** (sonst lehnt der Import ab): wer die Funktion liefert, in welcher Version, unter welcher Lizenz; wird überall angezeigt |
| `vendor`, `softwareVersion`, `license` | Herkunft der Funktion. **Pflicht** für jeden Fremd-Eintrag; ohne sie wird der Import abgelehnt |
| `foreign` | der Import überspringt die Prüfung gegen unseren Node-Contract |
| `mxlAccess`, `mxlMountPath` | die gemeinsame MXL-Domain erscheint im Container unter dem Pfad, den die Funktion erwartet |
| `hostNetwork` | Container im Host-Netz |
| `extraPort` | reserviert den NMOS-Port (`{{extraPort}}`) |
| `version` | nötig, um die Funktion auf andere Hosts zu verteilen (Buchstaben, Ziffern, `.`, `_`, `-`) |
| `keepId` | rootless Podman darf in die Domain schreiben |
| `gpu` | optional: `"nvidia"` (alle NVIDIA-Karten über CDI, braucht das NVIDIA Container Toolkit auf dem Rechner) oder `"dri"` (Intel/AMD, Render-Knoten unter `/dev/dri`). Die Platzierung berücksichtigt nicht, ob ein Host eine GPU hat. NVIDIA ist mangels Hardware nicht geprüft |
| `dataDir` | dauerhaftes Datenverzeichnis für Einstellungen |
| `foreignState` | `true`: Zustand sichern/wiederherstellen über `config/export`/`import` (nur setzen, wenn der Import der Funktion stabil läuft) |
| `NMOS_TAGS` | Tag `urn:x-omp:instance` verbindet die NMOS-Node mit der gestarteten Instanz |

Vollständige Beispiele: `deploy/mxl-stack/catalog.json`.

## Fehlersuche

- Start scheitert mit „domain_def.json … does not match“: im Eintrag fehlt `MXL_OUTPUT_DOMAIN_ID={{domainID}}`.
- NMOS-Adresse `127.0.0.1` wird von manchen Funktionen abgelehnt: `{{hostIP}}` verwenden (`OMP_HOST_IP` überschreibt).
- Eintrag geändert: löschen, neu importieren und die Instanz neu starten; bestehende Instanzen behalten die alte Umgebung.
- Receiver bleibt „waiting“: im IS-05-`active` des Receivers muss `mxl_flow_id` stehen. OMP sendet sie beim Verbinden vom Sender; siehe „Verbindungen und gespeicherter Zustand“ in [MXL-STACK-FUNKTIONEN.md](MXL-STACK-FUNKTIONEN.md).
- Widget zeigt „Inhalt blockiert“ (die Eigenschaften-Leiste weist selbst darauf hin, mit Knopf „Seite neu laden“): die Sicherheitsrichtlinie der Seite kennt nur die Ports, die beim Laden liefen; die OMP-Seite nach dem Start einer neuen Funktionsinstanz einmal neu laden.
- Nach Handtests kann `/dev/shm/omp-mxl/domain_def.json` übrig bleiben und den nächsten Start stören: löschen.

## Grenzen

Auf entfernten Hosts gelten die Felder wie lokal; Voraussetzungen stehen unter „Grenzen“ in MXL-STACK-FUNKTIONEN.md. Die Oberflächen der Funktionen haben keinen Login von OMP. Details und Entscheidungen:
[MXL-STACK-FUNKTIONEN.md](MXL-STACK-FUNKTIONEN.md), `docs/decisions.md` (2026-12-09).
