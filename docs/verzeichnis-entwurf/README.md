# Funktionsverzeichnis — Entwurf

**Status: Entwurf zur Diskussion.** Nichts davon ist in OpenMediaPlatform (OMP) eingebaut; es gibt noch keinen Client. Dieser Ordner legt nur das
Dateiformat fest und enthält die drei bisher getesteten Funktionen aus [mxl-stack](https://github.com/LeeO86/mxl-stack) als Beispiel.

## Ziel

Ein freies, Git-basiertes Verzeichnis von Medienfunktionen **Dritter**, die als Container-Nodes in OMP laufen. OMP liefert diese Funktionen nicht aus und
hostet sie nicht: das Verzeichnis verweist nur auf Projekt, Autor, Lizenz und ein fest gepinntes Image. Der Betreiber entscheidet selbst, was er einbindet.

Wichtig für Autoren (Rückmeldung von LeeO86): klare Namensnennung, sichtbare Lizenzen, feste Versionen.

## Aufbau

```
index.json                    Liste aller Funktionen (id, Name, neueste Version, Lizenzen)
functions/<id>.json           ein Eintrag je Funktion, mit mehreren Versionen
schema/function-entry.schema.json, schema/index.schema.json    JSON Schema (2020-12)
images/<archive>.tar          optional, nur für Offline-Betrieb (nicht im Git; siehe unten)
```

Ein Eintrag enthält: Autor und Projekt, Lizenz der Funktion **und** des Images (können abweichen), Status (vorerst nur `community`), je Version das Image
mit **Pflicht-Digest**, die getestete OMP-Version und den fertigen Katalogeintrag. Der Katalogeintrag ist derselbe wie heute in `deploy/mxl-stack/catalog.json`,
nur mit `image` als `repository@digest`.

## Regeln

- **Gepinnt:** gestartet wird immer `repository@sha256:…`, nie ein bewegliches Tag. Ein Update ist eine neue Version im Eintrag, kein stilles Nachziehen.
- **Nie automatisch:** Hinzufügen, Aktualisieren und Start nur nach ausdrücklicher Zustimmung eines Administrators. Der Dialog zeigt Autor, Lizenzen,
  Status und was die Funktion bekommt (Host-Netz, Schreibzugriff auf die MXL-Domain).
- **Keine Gewähr:** `community` heißt nicht geprüft und nicht unterstützt. Einen Status `reviewed` gibt es bewusst noch nicht; er kommt erst mit einem Prüfprozess und benannten Verantwortlichen.
- **Lizenz sichtbar:** `licenses.function`, `licenses.image` (SPDX), Link auf den Lizenztext. `verified: true` erst, wenn der Autor bestätigt hat.
- **Beiträge** per Pull Request; eine CI prüft Schema, Digest-Format, `catalog.image == repository@digest` und dass Lizenzfelder gesetzt sind.

## Offline-Betrieb (Pflicht-Anforderung)

Viele Betreiber haben keinen Internetzugang. Das Verzeichnis muss deshalb ohne Netz nutzbar sein. Dafür gibt es drei gleichwertige Quellen, die ein
Administrator einstellt (`OMP_DIRECTORY_SOURCES`, später auch im UI), in dieser Reihenfolge abgefragt:

1. **Lokaler Ordner** mit demselben Aufbau (z. B. von USB-Stick oder Netzlaufwerk, `file:///srv/omp-directory/`).
2. **Eigener Mirror** per HTTPS im internen Netz (derselbe Aufbau, nur statische Dateien).
3. **Das öffentliche Git-Repository** (nur wenn Netz da ist).

Images offline:

- Entscheidung: ein `podman save`-Archiv je Version. Es liegt als `images/<archive>.tar` neben dem Verzeichnis (Ausgabe von `podman save`), je Version eingetragen in `offline.archive` mit `archiveSha256`.
- Beim Hinzufügen prüft OMP: Archiv vorhanden → SHA-256 stimmt → `podman load` → der geladene Digest muss dem Eintrag entsprechen. Erst dann wird der
  Katalogeintrag aufgenommen. Ohne Archiv und ohne Netz meldet OMP klar, welche Datei fehlt.
- Ein Hilfsskript `directory-pack` (später) holt auf einem Rechner mit Netz Verzeichnis und Images und legt sie als Ordner/Tarball für den Transfer ab; es
  prüft dabei Digest und Lizenzfelder. Die Archive liegen nie im Git-Repo selbst.
- Der Offline-Rechner braucht für die Weitergabe der Archive die Lizenzbedingungen des Autors (z. B. Quellangebot bei GPL-Images). Das Pack-Skript
  schreibt `licenses` und Projektlinks als `NOTICE.txt` neben die Archive.

Der Import-Weg ist in jedem Fall derselbe Admin-Vorgang wie heute (`POST /api/v1/catalog` mit dem `catalog`-Teil), nur komfortabler und mit Prüfungen.

## Signatur und Vertrauen (auch offline)

Offline ist das Verzeichnis nur dann vertrauenswürdig, wenn es sich **ohne Netz** prüfen lässt. Entscheidung: signiert von Anfang an mit [minisign](https://jedisct1.github.io/minisign/).

- Im Verzeichnis liegt `SHA256SUMS` (SHA-256 von `index.json`, `functions/*.json` und `images/*.tar`) und `SHA256SUMS.minisig`. `index.json` nennt die Schlüssel-ID im Feld `signing`.
- Der öffentliche Schlüssel des Verzeichnisses liegt im OMP-Paket (`deploy/directory-trust/`); ein Administrator kann weitere Schlüssel hinterlegen (eigener Mirror, eigene Einträge).
- Prüfreihenfolge des Clients, immer gleich für Ordner, Mirror und Git: (1) Signatur von `SHA256SUMS` gegen einen bekannten Schlüssel, (2) SHA-256 jeder gelesenen Datei gegen `SHA256SUMS`, (3) bei Images zusätzlich der geladene Digest gegen den Eintrag. Schlägt ein Schritt fehl, wird nichts aufgenommen.
- Zusätzlich werden die Git-Tags des öffentlichen Repositories signiert. Das ist für Git-Nutzer, die Prüfung im Client stützt sich aber auf minisign, weil sie ohne Git und ohne Netz funktioniert.
- Eine Quelle ohne Signatur ist nur nach ausdrücklicher Freigabe durch den Administrator zulässig (Entwicklung), mit deutlichem Hinweis im Dialog.
- Der Schlüssel des Verzeichnisses schützt die **Einträge**, nicht den Inhalt der Images: das Image selbst ist durch den Digest fest bestimmt, nicht durch eine Signatur des Autors.
- Offen: Schlüsselerzeugung und -verwahrung, Rotation (zweiter Schlüssel im Paket), Widerruf eines Eintrags (Sperrliste im signierten Index).

## Sicherheit

Ein Eintrag startet fremden Code mit Host-Netz und Schreibzugriff auf die MXL-Domain. Deshalb: fester Digest, signiertes Verzeichnis, Zustimmung des Administrators, keine Auto-Updates.

## Offene Fragen an LeeO86 und für uns

- Lizenz je Funktion: die Einzel-Repositories zeigen auf GitHub keine Lizenzdatei, nur mxl-stack ist als MIT ausgewiesen. Alle Einträge stehen auf
  `verified: false`, bis LeeO86 bestätigt.
- Digests: aus einem lokalen Pull am 2026-12-09 übernommen, vor Veröffentlichung gegen die Registry gegenprüfen.
- `sourceRepo`: Namen der Einzel-Repositories sind angenommen und zu bestätigen.
- Wer pflegt Einträge: der Autor selbst per Pull Request, oder wir für ihn? Und wer signiert die Verzeichnisstände?
- Namens-/Markennutzung im Verzeichnis (siehe `docs/RECHTLICHE-HINWEISE.md`).
- Eigenes Repository und Name (`omp-function-directory`?) — bis dahin bleibt der Entwurf in diesem Ordner.
- Mehrere Architekturen (`arch`) und Multi-Image-Funktionen (z. B. mit MediaMTX-Vorschau) sind im Schema noch nicht abgebildet.
