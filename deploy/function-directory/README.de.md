# Funktionsverzeichnis für OpenMediaPlatform

*[English](README.md)*

Eine Liste von Medienfunktionen unabhängiger Autoren, die als Container-Nodes in
[OpenMediaPlatform](https://github.com/infantilo/open-media-platform) (OMP) laufen. Es ist ein einfaches Git-Repository: eine JSON-Datei je Funktion, eine
kostenlose Prüfung bei jedem Pull Request und eine statische Seite als Ergebnis. Kein Server, kein Konto, keine Gebühr. Die Images bleiben bei ihren Autoren.

## Was „gelistet“ heißt

- Der Eintrag ist formal gültig: Das Format stimmt, das Image gibt es unter dem genannten Digest, die Lizenzfelder sind ausgefüllt, und früher
  veröffentlichte Versionen wurden nicht verändert.
- Es heißt **nicht**, dass jemand den Code geprüft, die Funktion getestet, nach Schadsoftware gesucht hat oder sie empfiehlt. Das entscheidet jeder für
  seine eigene Installation. Lizenzangaben stammen von den Autoren; `confirmedByAuthor: false` heißt, dass jemand anderes sie eingetragen hat.
- Der Digest stellt sicher, dass genau das gelistete Image läuft. Ob dieses Image gut ist, sagt er nicht.

## Für Administratoren

In OMP: **Administration › Funktionsverzeichnis › Adresse hinzufügen …** und die Adresse der veröffentlichten `index.json` eintragen, zum Beispiel
`https://<owner>.github.io/<repository>/index.json`. Danach suchen, Einzelheiten ansehen, importieren. Vor jedem Import zeigt OMP, was die Funktion
darf (etwa alle Medienflüsse lesen und schreiben oder das Host-Netz benutzen), und tut nichts ohne Ihre Bestätigung.

- **Kein Internet am Standort:** auf einem Rechner mit Internet und Podman `omp-directory pack -o <ordner> .` ausführen, den Ordner mitnehmen und am
  Orchestrator `OMP_FUNCTION_DIRECTORIES=<ordner>` setzen. Die Images sind dabei und werden gegen den Digest geprüft.
- **Eigenes Verzeichnis** (Firma, privat): dieses Repository kopieren oder die Ausgabe von `omp-directory build` auf einen beliebigen Webserver legen. OMP kann
  mehrere Verzeichnisse zugleich benutzen. An einer geschützten Adresse kann OMP sich nicht anmelden; dafür einen geklonten Ordner angeben oder die Datei im Browser laden.

## Für Autoren

Siehe [CONTRIBUTING.de.md](CONTRIBUTING.de.md) ([English](CONTRIBUTING.md)): eine Datei ausfüllen, mit einem Befehl prüfen, Pull Request öffnen. Sie können die
Datei auch selbst hosten und Administratoren die Adresse geben; dafür brauchen Sie dieses Verzeichnis nicht.

## Ein Problem melden

Öffnen Sie hier ein Issue, wenn ein Eintrag falsch, irreführend oder schädlich ist. Sicherheitslücken in einer Funktion melden Sie deren Autor. Die Betreuer können eine
Version als `withdrawn` (zurückgezogen) kennzeichnen: OMP lehnt den Import dann ab und warnt, wo sie importiert ist, sobald der Administrator die Quelle neu
lädt. OMP beendet oder entfernt nichts von selbst.

## Für Betreuer

- Die Prüfung läuft ohne Geheimnisse und nur mit Leserechten. Lesen Sie jeden neuen Eintrag vor dem Übernehmen: Kommt der Pull Request vom Autor des Projekts, oder
  steht `confirmedByAuthor` auf `false`? Gibt sich Kennung oder Name als fremdes Projekt aus? Passen die verlangten Rechte zum Zweck?
- Veröffentlichte Versionen nie ändern; eine neue ergänzen oder `withdrawn` setzen. Die Prüfung erzwingt das.
- Den Branch `main` schützen (Änderungen nur per Pull Request mit erfolgreicher Prüfung). Wer dort schreiben darf, bestimmt, was Administratoren angeboten wird.

Den Aufbau der Dateien beschreibt [README.md](README.md#contents).
