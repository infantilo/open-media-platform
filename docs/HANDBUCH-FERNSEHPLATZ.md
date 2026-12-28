# Fernseh-Mehrkanalplatz — Benutzerhandbuch

Dieses Handbuch beschreibt den Workflow **TEST Mehrkanal**: eine Person betreut **drei Sendekanäle** (Mehrkanal A, B, C)
mit Playlist-Automation, Bild- und Tonmischer. Die allgemeinen Grundlagen stehen im
[Benutzerhandbuch](BENUTZERHANDBUCH.md).

Englische Fassung: [TV-DESK-MANUAL.md](TV-DESK-MANUAL.md).

Inhalt:
1. [Was zum Platz gehört](#1-was-zum-platz-gehört)
2. [Anmelden und Platz öffnen](#2-anmelden-und-platz-öffnen)
3. [Die Mehrkanal-Übersicht](#3-die-mehrkanal-übersicht)
4. [Die Playlist eines Kanals](#4-die-playlist-eines-kanals)
5. [Der Bildmischer](#5-der-bildmischer)
6. [Der Tonmischer](#6-der-tonmischer)
7. [Arbeitsabläufe](#7-arbeitsabläufe)
8. [Wenn etwas nicht geht](#8-wenn-etwas-nicht-geht)
9. [Für die Technik](#9-für-die-technik)

---

## 1. Was zum Platz gehört

Je Kanal (A, B, C):

| Rolle | Aufgabe |
|---|---|
| `channel-x` | Playout-Automation: Playlist, Sendesteuerung |
| `channel-x-player-1`, `-2` | zwei Abspieler im Wechsel (laufendes und nächstes Event) |
| `channel-x-mixer` | Bildmischer des Kanals |
| `channel-x-audio` | Tonmischer des Kanals |

Dazu **ein** Mehrkanal-Platz (`multichannel-desk`) mit der Übersicht über alle drei Kanäle. Er ist das Hauptwerkzeug; die
übrigen Fenster braucht man zum Eingreifen.

## 2. Anmelden und Platz öffnen

Nach der Anmeldung wählen Sie auf der Startseite die Kachel des Workflows. Die Fenster erscheinen nur, wenn der Workflow
läuft, und nur für die Rollen, die Sie bedienen dürfen.

![Platz mit Kanal A: oben die Übersicht, unten Bild- und Tonmischer, rechts die Playlist-Automation](screenshots/platz-tv-konsole.png)

Die Übersicht liegt groß oben, die Mischer darunter, die Automationen rechts. Mit allen drei Kanälen sind die unteren
Fenster schmal — **das □ am Fensterkopf macht ein Fenster bildschirmfüllend**, ein zweiter Klick stellt zurück. Unten in der
Leiste liegen die Player (ohne eigene Oberfläche, aber mit Vorschaubild). *⊞ Alle anordnen* stellt die Grundanordnung
wieder her; eigene Anordnungen lassen sich unter *Layouts* speichern. Ein zweiter Bildschirm: ⧉ lagert ein Fenster aus.

## 3. Die Mehrkanal-Übersicht

![Mehrkanal-Übersicht mit drei Kanälen: A sendet; B und C zeigen Warnungen, weil ihre Abspieler im Beispiel gestoppt sind](screenshots/platz-tv-uebersicht.png)

### 3.1 Kopfleiste

Reiter **Übersicht** und je Kanal einen Reiter mit Ampel und Restzeit. Ampel: **grün** läuft, **rot** steht oder braucht
Aufmerksamkeit, **grau** nicht verbunden.

Tastatur: **Alt+←/→** oder **Alt+1…9** wechselt den Kanal, **Alt+0** führt zur Übersicht.

### 3.2 Leiste „Mehrkanal-Übersicht“

| Element | Wirkung |
|---|---|
| 10 / 30 / 60 min | Zeitfenster der Zeitleisten |
| Gesamt-Timeline | alle Kanäle als Spuren auf einer gemeinsamen Uhrzeit-Achse |
| Warnungen | Events mit Sendeplan-Warnungen oder fehlgeschlagenen Child Events hervorheben |
| Child Events | Grafiken, Trigger und Ton als eigene Spuren zeigen |
| Alle wählen / Keine | Kanäle für den Gruppen-Start an- oder abwählen |
| Gruppen-Start: Next, Take, Next Live, Hold, Auto | wirkt auf alle angekreuzten Kanäle; bei mehr als einem mit Rückfrage |

**Nächste Handlung** nennt über alle Kanäle, was als Nächstes von Hand zu tun ist. Gelb unter einer Minute, rot unter
15 Sekunden oder wenn ein Kanal bereits wartet.

### 3.3 Kanalkachel

Titel des laufenden Events mit großer Restzeit, Fortschrittsbalken, die Zähler **Next Live**, **Next Manual**,
**Next Missing**, der Titel „Danach“, die Zeitleiste (rote Linie = jetzt) und darunter Anzahl Events, Restlaufzeit der
Playlist und Ende. Rot schraffierte Blöcke: die Quelle dieses Events fehlt. **Bearbeiten** öffnet die volle Playlist des
Kanals, **AUTO** zeigt den Betriebsmodus.

## 4. Die Playlist eines Kanals

![Playlist-Fenster von Kanal A, bildschirmfüllend (im Beispielbild ohne Abspieler, daher „NICHT VERBUNDEN“)](screenshots/platz-tv-playout.png)

Die Kopfzeile zeigt Uhr, Zustand (**ON AIR** / **STANDBY**), Verbindung zum Abspieler (**VERBUNDEN** mit Kanal A oder B,
sonst **NICHT VERBUNDEN**) und den Channel-Namen. Darunter fünf Zähler: nächstes Event, nächstes Live-Event, nächstes
Fix-Event, nächstes Event ohne Quelle, nächstes manuelles Event (⚙ blendet einzelne aus).

Reiter: **Sendung**, **Carts**, **Trigger & Werbung**, **Pullliste**, **Parallelkanal**, **Konfiguration**.

### 4.1 Sendesteuerung

| Taste | Wirkung |
|---|---|
| **TAKE** | das vorbereitete Event auf Sendung nehmen |
| **▶▶ Next** | sofort zum nächsten Event, auch im Hold-Modus |
| **▶ Live** | zum nächsten Live-Event springen (nur, wenn eines geplant ist) |
| **■ Stop** | Hauptkanal sofort auf Schwarzbild (die Playlist bleibt); mit Rückfrage |
| Modus **Auto** / **Hold** | Auto: läuft von selbst weiter. Hold: wartet nach jedem Event auf Next |

### 4.2 Playlist

Spalten: Nummer, Titel, Dauer, Zeit, Rest. Das laufende Event ist grün, das vorbereitete gelb. ✓ heißt „Medium
bereit“, ⇄ steht für eine Ton-Zuordnung.

| Symbol links | Wirkung |
|---|---|
| ＋ | neues Event |
| 📂 | Medien aus der Bibliothek hinzufügen |
| ✓ | Bereitschaft der Asset-Events prüfen |
| ▶ (grün) | gewähltes Event jetzt starten |
| ⎘ ✂ 📋 🗑 | kopieren (Strg+C), ausschneiden (Strg+X), einfügen (Strg+V), löschen (Entf) |

Je Zeile: ⠿ ziehen zum Umsortieren, ▶ sofort senden, ✎ bearbeiten, ✕ entfernen. Das laufende Event lässt sich nicht
ausschneiden.

Über der Liste: **Suchen**, **Laden …** (ersetzt die Liste aus einer Datei), **Anhängen …**, **Speichern** (Datei
herunterladen), **Timeline** (Zeitleiste mit Child Events).

## 5. Der Bildmischer

![Bildmischer von Kanal A: PGM- und PST-Reihe, Übergänge rechts](screenshots/platz-tv-bildmischer.png)

Die Automation schaltet den Mischer selbst. Von Hand eingreifen:

- **PGM** (rot) = auf Sendung, **PST** (grün) = Vorschau. Quelle in der PST-Reihe wählen, dann **CUT** (hart) oder **AUTO**
  (mit Übergang). **BLK** ist Schwarz.
- Dauer: **6F, 12F, 25F, 50F**. Übergang: **MIX**, **V-FD**, **F→C**, **C→F**, **Slide**, **Push**, **Paternoster**.
- **NEXT TRANSITION**: *BKGD* (Hintergrund), *KEY 1*, *DSK* (Grafik).
- **⇄ PGM/PST** tauscht, **❄ Freeze** friert ein, *PST Monitor / PGM Monitor* zeigen die Bilder.
- *Workflow sources automatically*: die Quellen des Workflows erscheinen von selbst.

Beim nächsten Event schaltet die Automation den Mischer wieder selbst.

**Tastatur** (Mischerfenster vorher anklicken): **A…L** = PGM, **Y…M** = PST, **Leertaste** = CUT, **Enter am Ziffernblock** = AUTO, **Q** = DSK, **1–9** = PIP-Szenen. Volle Liste und eigene Belegung: Benutzerhandbuch, „Bedienung per Tastatur“.

## 6. Der Tonmischer

![Tonmischer von Kanal A: Kanalzüge mit „AFV“ (Ton folgt Bild) und Programmsumme](screenshots/platz-tv-tonmischer.png)

- Je Abspieler liegen Kanalzüge (mehrere Tonspuren je Player). Kanäle mit **AFV** folgen dem Bild: der Ton des Players auf
  Sendung ist offen.
- **MUTE** rot: Kanal stumm. Kanäle der anderen Kanäle (B, C) stehen stumm im Mischer und gehören nicht zu diesem Programm.
- Fader, PFL, SOLO und die Klangbearbeitung oben wie in der [Audiomischer-Konsole](BENUTZERHANDBUCH.md#10a-audiomischer-konsole).

## 7. Arbeitsabläufe

**Schichtbeginn**

1. Übersicht prüfen: alle Kanäle grün, kein „Next Missing“.
2. Je Kanal Playlist laden und mit ✓ die Bereitschaft prüfen.
3. Kanäle ankreuzen → *Take* (Gruppen-Start) oder je Kanal **TAKE**.

**Laufender Betrieb**

- „Nächste Handlung“ und die Restzeiten beobachten.
- Live-Schalte: rechtzeitig die externe Quelle prüfen, dann *▶ Live* bzw. *Take*.
- Programmänderung: Kanal *Bearbeiten* → Event einfügen, verschieben, löschen.

**Störung**

1. Nichts auf Sendung / falsches Bild: im Playlist-Fenster **Next** oder ▶ beim richtigen Event.
2. Hilft das nicht: im Bildmischer die richtige Quelle per **CUT** legen.
3. Kein Ton: im Tonmischer MUTE und AFV des sendenden Players prüfen.
4. Technik informieren; Uhrzeit merken (*Support → Was war los?* zeigt, was rundherum passiert ist).

## 8. Wenn etwas nicht geht

| Beobachtung | Prüfen |
|---|---|
| Playlist-Fenster zeigt „NICHT VERBUNDEN“ | laufen die beiden Player des Kanals? Technik |
| Zeitleiste rot schraffiert, „Next Missing“ | Medium oder Quelle fehlt |
| Fenster bleiben leer oder reagieren zäh | Rechner überlastet (siehe 9) |
| Keine Kanalkacheln | Rechte auf die Channels fehlen |

## 9. Für die Technik

![Mehrkanal-Workflow im Flow Editor: je Kanal Automation, zwei Player, Bild- und Tonmischer, dazu die Mehrkanal-Übersicht](screenshots/workflow-tv-mehrkanal.png)

*Drei Kanäle in einem Workflow (Flow Editor, **Optimal anordnen**). Es braucht keine Leitungen: Jede Automation (`channel-a`) steuert die Rollen, deren Name mit ihrem beginnt (`channel-a-player-1`, `channel-a-mixer`, `channel-a-audio`). Ein Haupt- und Parallelkanal ist im [Benutzerhandbuch 5e](BENUTZERHANDBUCH.md#5e-fremdplaylist-mitlauf-havarie-und-sendefreigabe) beschrieben.*


- **Rechte:** *Bedienen* auf den Workflow (Rolle `*`) oder auf einzelne Rollen. Der Mehrkanal-Platz zeigt nur die
  Channels, die die Person bedienen darf.
- **Rechenbedarf:** Der volle Platz sind 16 Nodes, darunter drei Bildmischer und sechs Abspieler. Auf einer VM mit 6 GB
  RAM und ohne GPU ist er **nicht** betreibbar (Systemlast über 40, Fenster laden nicht). Für den Betrieb aller drei
  Kanäle braucht es einen entsprechend starken Host oder mehrere Hosts.
- Die Bilder in diesem Handbuch sind deshalb mit reduziertem Aufbau entstanden (Kanal A vollständig, B und C nur mit
  Automation).
