# Dokumentation

Im Hauptordner liegen die zentralen Dokumente und alles, was von Code, Tests oder Skripten
per Pfad gelesen wird.

| Ort | Inhalt |
|---|---|
| `BENUTZERHANDBUCH.md` / `USER-MANUAL.md` | Bedienung (Deutsch / English), gleiche Abschnittsnummern |
| `HANDBUCH.md` / `MANUAL.md` | Betrieb (Deutsch / English), gleiche Abschnittsnummern |
| `INSTALLATION.md`, `betrieb/` | Installation, Offline-Paket, Absichern, Störungen, Cloud |
| `FEHLERCODES.md` | Fehlercodes (wird per `go run ./cmd/errcodedoc` erzeugt, nicht von Hand ändern) |
| `END-GOAL-FEATURES.md`, `decisions.md` | Zielbild und Entscheidungsprotokoll |
| `funktionen/` | Funktionsbeschreibungen (Playout-Automation, Untertitel-ASR, Gebärdensprache, MXL-Stack) und die Anleitung, eine eigene Funktion einzubinden (`EIGENE-FUNKTION-EINBINDEN.md` / `ADD-YOUR-OWN-FUNCTION.md`) oder ein Funktionsverzeichnis zu veröffentlichen (`VERZEICHNIS-VEROEFFENTLICHEN.md` / `PUBLISH-A-DIRECTORY.md`) |
| `entwuerfe/` | Entwürfe und Pläne (`ENTWURF-*`, Radio-Plan, Ingest-Plan) |
| `contracts/` | Verträge für Nodes und Gateways (`CONTRACT-*`) |
| `entwicklung/` | Node-Tutorial (auch: Microservice mit KI bauen), Module schreiben, IS-12/14-Zuordnung, Doku-Index |
| `LIZENZ-INVENTAR.md`, `RECHTLICHE-HINWEISE.md` | Lizenzen der Abhängigkeiten, rechtliche Hinweise |
| `berichte/` | Abschluss-, Audit- und Konformitätsberichte |
| `ebu-diagrams/` | Architekturgrafiken und die EBU-Präsentation |
| `screenshots/`, `hero.png` | Bilder (`hero.html` ist die Quelle des Hero-Bilds) |
| `examples/`, `midi/`, `bcp-007-03/`, `descriptor-v0.schema.json` | Beispiele, Prüfwerte und Schemas (von Tests eingebunden, Pfade nicht ändern) |
