# Entwurf: SoMe Cuts (Social-Media-Schnitt)

Status: Entwurf, nicht gebaut. Anregung eines Anwenders (technischer Produzent), Dezember 2026. Baut auf News Cut (Kap. 116) auf.

## Ziel

Aus laufenden („wachsenden“) oder fertigen Quellen schnell kurze Ausschnitte für soziale Medien erzeugen und als MP4 herunterladen.

## Stufe 1 – einfach

- In/Out aus einem wachsenden Clip markieren (wie im Quellplayer von News Cut).
- Ausschnitt mit Namen in eine Liste legen, die Liste wächst.
- „Alle herunterladen“: je Eintrag ein MP4 (ein ffmpeg-Auftrag je Eintrag über den Dispatcher, Sperrmatrix beachten), ZIP bei mehreren.
- Kein Projekt, keine Zeitleiste; Liste ist ein einfacher Datensatz je Benutzer.

## Stufe 2 – erweitert

- Oberfläche wie News Cut, aber mit wählbarem Format: 16:9, 9:16 (1080×1920), 1:1 (1080×1080).
- Dynamische OGraf-Grafiken (Grafikspur G1, bestehende Renderkette über Chromium) im gewählten Format; Vorlagen mit Auflösungsangabe (`renderRequirements`) beachten.
- Ausschnitt/Reframing je Clip als Rechteck (Position, Zoom) in der Zeitleiste einstellbar.
- Ausgabe MP4 je Format, Voreinstellungen (Bitrate, Lautheit) je Plattform.

## Stufe 3 – KI-Reframing (später)

- Automatischer Ausschnitt 16:9 → 9:16 über Gesichts-/Objektverfolgung; Ergebnis ist nur ein Vorschlag für das Rechteck aus Stufe 2, immer von Hand korrigierbar.
- Eigener Fachdienst (Slot), austauschbar; läuft lokal, keine Cloud ohne ausdrückliche Einstellung.

## Offene Fragen

- Eigener Reiter oder Betriebsart von News Cut? (Empfehlung: Betriebsart, gleiche Projekte und Rechte.)
- Wo landen die fertigen Dateien (Katalog als Asset oder nur Download)?
- Rechte: eigene Rolle „SoMe“ oder bestehende News-Cut-Rollen?
