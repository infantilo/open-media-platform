# Eine Funktion eintragen

*[English](CONTRIBUTING.md)*

Sie brauchen: ein Container-Image in einer Registry, die ohne Anmeldung lesbar ist, und Go 1.26 für das Prüfwerkzeug (oder Sie lassen den Pull Request prüfen).
Niemand muss einen Server betreiben, und Ihre Funktion muss keinen OMP-Code enthalten.

## 1. Passt die Funktion?

- **Mit eigener NMOS-Node** (`"contract": "nmos"`): Sie meldet sich an einer IS-04-Registry an, nimmt IS-05-Verbindungen mit MXL-Transportparametern an, und
  Ports, Adressen, Label und MXL-Pfad lassen sich per Umgebungsvariablen setzen. Einzelheiten:
  [Eigene Medienfunktion einbinden](https://github.com/infantilo/open-media-platform/blob/main/docs/funktionen/EIGENE-FUNKTION-EINBINDEN.md).
- **Mit dem OMP-Node-Vertrag** (`"contract": "omp"`): Sie benutzt das Node-SDK von OMP. OMP startet sie beim Import einmal probeweise.

## 2. Eintrag schreiben

```
alias omp-directory='go run github.com/infantilo/open-media-platform/functiondirectory/cmd/omp-directory@main'
omp-directory new my-function                       # schreibt my-function.json
omp-directory digest ghcr.io/me/my-function:1.0.0   # Digest, Architekturen und Größe für den Block "image"
```

Füllen Sie die Datei aus. Editoren mit JSON-Schema-Unterstützung erklären jedes Feld. Wichtige Felder:

| Feld | Bedeutung |
| --- | --- |
| `id` | dauerhaft, eindeutig, klein geschrieben; zugleich der Dateiname |
| `licenses` | Lizenz der Funktion **und** des Images als SPDX-Ausdruck; mitgelieferte Bibliotheken können das Image zu GPL machen |
| `image.digest` | das Image, das gestartet wird; das Tag dient nur Menschen |
| `run` | wie die Funktion startet und zugleich, **welche Rechte sie verlangt** |
| `run.env` | Umgebung; OMP setzt Platzhalter wie `{{port}}`, `{{registryHost}}`, `{{mxlDomain}}` ein. Namen mit `OMP_` am Anfang sind reserviert |

Texte wie `summary` brauchen immer Englisch (`en`); Deutsch (`de`) ist willkommen.

**Verlangen Sie so wenig wie möglich.** Der Administrator sieht jedes Recht vor dem Import:

| Angabe | Was der Administrator gewähren soll |
| --- | --- |
| `mxlAccess` | alle Medienflüsse des Rechners lesen und schreiben |
| `hostNetwork` | alles erreichen, was der Rechner erreicht, beliebige Ports öffnen |
| `contract: "omp"` | Zugangsschlüssel der Plattform |
| `mediaRead` | die Medienordner lesen |
| `gpu` | Zugriff auf die Grafikkarten |
| `keepId`, `dataDir`, `extraPort` | Benutzerkennung des Dienstes, eigener Speicher, zweiter Port |

Für weitere Host-Ordner, Geräte, Capabilities oder Podman-Optionen gibt es kein Feld, und es ist keines geplant. Braucht Ihre Funktion so etwas, öffnen Sie ein Issue.

## 3. Prüfen

```
omp-directory check -online my-function.json
```

Es gelten dieselben Regeln wie in OMP. Zum echten Ausprobieren laden Sie die Datei in OMP unter **Administration › Funktionsverzeichnis › Datei laden …** und importieren sie.

## 4. Veröffentlichen

- **In diesem Verzeichnis:** Datei in `functions/` legen und einen Pull Request öffnen. Die Prüfung läuft automatisch; nach dem Übernehmen steht der Eintrag im
  veröffentlichten Verzeichnis.
- **Selbst:** Datei unter einer beliebigen HTTPS-Adresse ablegen (etwa die Raw-Ansicht einer Datei in Ihrem Repository) und die Adresse weitergeben. In OMP wird sie
  als Quelle hinzugefügt.

## Neue Version, Rückruf

- **Neue Version:** oben in `versions` einfügen, ältere unverändert lassen. Administratoren sehen ein Update und entscheiden selbst.
- **Rückruf:** in der Version `"withdrawn": {"en": "Grund"}` ergänzen. Das ist die einzige erlaubte Änderung an einer veröffentlichten Version.
- **Das Image muss** unter seinem Digest **verfügbar bleiben**, solange die Version gelistet ist. Achten Sie darauf, dass Ihre Registry alte Images nicht aufräumt.

Bitte keine personenbezogenen Daten wie E-Mail-Adressen in einen Eintrag schreiben.
