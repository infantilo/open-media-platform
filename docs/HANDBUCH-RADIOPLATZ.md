# Radio-Moderationsplatz — Benutzerhandbuch

Dieses Handbuch beschreibt den Workflow **Radio-Moderationsplatz**: eine Person moderiert, fährt Musik und Meldungen und hört
dabei das Programm ab. Die allgemeinen Grundlagen (Anmelden, Rollen, Workflows) stehen im [Benutzerhandbuch](BENUTZERHANDBUCH.md).

Englische Fassung: [RADIO-DESK-MANUAL.md](RADIO-DESK-MANUAL.md).

Inhalt:
1. [Was zum Platz gehört](#1-was-zum-platz-gehört)
2. [Signalweg](#2-signalweg)
3. [Anmelden und Platz öffnen](#3-anmelden-und-platz-öffnen)
4. [Vor der Sendung](#4-vor-der-sendung)
5. [Die Radio-Automation](#5-die-radio-automation)
6. [Der Moderationsmischer](#6-der-moderationsmischer)
7. [Mikrofon](#7-mikrofon)
8. [Abhören](#8-abhören)
9. [Rotlicht, Cough-Taste, Studio-Logik und GPIO](#9-rotlicht-cough-taste-studio-logik-und-gpio)
10. [Ablauf einer Sendung](#10-ablauf-einer-sendung)
11. [Wenn etwas nicht geht](#11-wenn-etwas-nicht-geht)
12. [Für die Technik: Einrichten und Startzustand](#12-für-die-technik-einrichten-und-startzustand)

---

## 1. Was zum Platz gehört

| Rolle | Aufgabe | Bedienfenster |
|---|---|---|
| Radio Automation | Sendung, Playlist, Übergänge, Meldungen, Hotkeys | ja |
| Segue Player | spielt Musik, Jingles und Sprache aus Dateien ab | nein (arbeitet im Hintergrund) |
| Presenter Mixer | Ton mischen: Musik und Moderation | ja |
| Microphone | Mikrofon über Browser oder Handy | ja (Einladung) |
| Audio Monitor | Programm mithören | ja |
| Studio Logic | Rotlicht, Cough-Taste, Studio-Übergabe | ja |
| GPIO | Taster, Lampen und Relais (auch als Simulator) | ja |

## 2. Signalweg

```
Radio Automation ──(steuert)──▶ Segue Player ──▶ Mischer, Kanal „Musik“ ─┐
Mikrofon (Browser/Handy) ───────────────────────▶ Mischer, Kanal „Moderation“ ─┼─▶ Programmsumme ──▶ Audio Monitor
Studio Logic ◀──(liest Kanalzustand)── Mischer                             │
Studio Logic ──▶ GPIO (Rotlicht)         Cough-Taster ──▶ GPIO ──▶ Studio Logic
```

Der Platz erzeugt den Programmton. Er ist damit noch nicht „auf dem Sender“: Zuspielung an Sender, Stream oder Aufnahme
verbindet die Technik zusätzlich an die Programmsumme des Mischers (Ausgang „Presenter Mixer Sender 1“).

## 3. Anmelden und Platz öffnen

Melden Sie sich mit Ihrem Bediener-Konto an. Wer nur diesen Platz bedienen darf, landet direkt auf der Bedienoberfläche.
Sind Ihnen mehrere Workflows zugewiesen, wählen Sie auf der Startseite die Kachel **Radio-Moderationsplatz**. Die Fenster
erscheinen nur, wenn der Workflow **läuft** — gestartet wird er von der Technik (Reiter *Workflows*).

![Radio-Platz: links die Automation mit Playlist, in der Mitte der Mischer, rechts Abhören, GPIO, Mikrofon und Studio-Logik](screenshots/platz-radio-konsole.png)

**Fenster anordnen.** Jedes Fenster lässt sich am Titel verschieben und an der Ecke unten rechts in der Größe ändern. Oben
rechts stehen *Einrasten*, *Anpassen*, *Layouts* (mit 💾 speichern) und **⊞ Alle anordnen**. Ist die Anordnung verrutscht
oder sieht anders aus als im Bild, hilft *Alle anordnen*. Am Fensterkopf: ⧉ in eigenes Fenster auslagern, ▁ minimieren,
□ bildschirmfüllend. Die Anordnung wird je Browser gemerkt.

Die Segue-Player-Taste unten in der Leiste holt das Fenster eines Nodes ohne eigene Oberfläche bei Bedarf hervor.

## 4. Vor der Sendung

1. **Mikrofon verbinden** (Abschnitt [7](#7-mikrofon)) und Pegel prüfen.
2. **Abhören starten** (Abschnitt [8](#8-abhören)). Kopfhörer verwenden — Lautsprecher am offenen Mikrofon pfeifen.
3. **Sendung laden**: in der Automation Reiter *Planung* → Sendung wählen → *Auf Sendung laden*, oder *Laden* im Reiter
   *Sendebetrieb*.
4. Im Mischer: Kanal **Musik** offen (MUTE nicht rot), Fader bei 0 dB; Kanal **Moderation** stumm, bis Sie sprechen.

## 5. Die Radio-Automation

![Radio-Automation bildschirmfüllend: Meldungen, Reiter, Uhr, Playlist, Steuertasten, Hotkeys und die Abspielkarten M1/M2](screenshots/platz-radio-automation.png)

### 5.1 Kopfzeile

| Feld | Bedeutung |
|---|---|
| Zustand | *leer* (nichts geladen), *geladen*, *läuft* |
| Segue-Player (Ziel) | welcher Player abspielt — nicht ändern |
| Vorlauf (s) | so weit im Voraus gehen die Elemente an den Player (Standard 30 s) |
| Automatisch laden und zum Sendebeginn starten | lädt eine freigegebene Sendung selbst und startet sie zur Sendezeit |
| Vorlauf (min) | so viele Minuten vor Sendebeginn wird geladen |

### 5.2 Meldungen (Verkehr, Gefahr, Nachrichten)

Oben liegen die Meldungstasten, zum Beispiel **Geisterfahrer**, **Verkehrsmeldung**, **Nachrichten**.

- Zeitpunkt wählen: **Sofort**, **Zum nächsten Musikende** oder **Um** eine Uhrzeit. Gefahrenmeldungen starten immer
  sofort und verdrängen andere Meldungen.
- Rechts steht, ob eine Meldung läuft oder geplant ist. **Ende** schließt sie regulär ab, **Abbrechen** kehrt sofort
  zum Programm zurück.
- **Meldungen bearbeiten** stellt je Meldung Jingle, Quelle, Höchstdauer, Absenkung des Programms und die Rückkehr ein.
  Fehlt ein Jingle, startet die Meldung ohne ihn.

### 5.3 Reiter

| Reiter | Inhalt |
|---|---|
| Sendebetrieb | die laufende Sendung (dieser Abschnitt) |
| Planung | Wochenplan, Sendungen anlegen, freigeben, laden |
| Playlist | die Playlist als Tabelle mit Marken und Pegeln |
| Übergänge | Blenden zwischen den Titeln, Übergangs-Editor |
| Moderation | Moderationskarten und Notizen |
| Protokoll | was tatsächlich gesendet wurde |

Die Reiter außer *Sendebetrieb* sind mit Bildern im Benutzerhandbuch beschrieben
([Radio: Sendebetrieb](BENUTZERHANDBUCH.md#5e-2-radio-sendeverzögerung-automation-studio-und-lautheit)).

### 5.4 Playlist

Jede Zeile zeigt Startzeit, Art (♪ Jingle, ♬ Titel, 🎙 Gesprochenes), Titel, Datei, die Marken **Intro** und **Outro**
(Segue-Punkt) und die Dauer.

| Farbe / Status | Bedeutung |
|---|---|
| rot, „spielt“ | läuft gerade |
| grün, „bereit“ | kommt als Nächstes |
| blass, „gespielt“ | schon gesendet |

*Intro* ist die Zeit, in der Sie über den Titelanfang sprechen können, bevor der Gesang beginnt. Am *Outro* startet der
nächste Titel.

### 5.5 Steuertasten

| Taste | Wirkung |
|---|---|
| **Start** | Playlist ab jetzt abspielen |
| **Stopp** | Wiedergabe beenden (mit kurzer Blende) |
| **Laden** | Sendung in die Automation laden (nur, wenn nichts läuft) |
| Cue, Reset, Übergang | vorbereiten, zurücksetzen, Übergang von Hand |
| Navigator, Bearbeiten, Planung | Hilfsfenster zur Playlist und zu den Sendungen |
| Modtext, Teleprompter, Protokoll | Moderationstext, Laufschrift, gesendete Elemente |

**PFL** (rechts): eine Zeile in der Playlist anklicken, um sie vorab nur für sich anzuhören.

### 5.6 Hotkeys

Frei belegbare Sofort-Tasten für Jingles, Teaser oder Effekte. Ein Klick spielt sofort über den Player, zusätzlich zur
Playlist. *Bearbeiten → + Taste* legt neue Tasten an (höchstens 64).

### 5.7 Abspielkarten M1 und M2

Unten zeigen zwei Karten den laufenden und den nächsten Titel mit Restzeit und Wellenform, dazwischen zählt
**„Nächstes in …“** bis zum nächsten Start.

## 6. Der Moderationsmischer

![Moderationsmischer: oben die Einstellungen des gewählten Kanals, unten die Kanalzüge und die Summe](screenshots/platz-radio-mischer.png)

- **Unten** je ein Kanalzug: **Musik** (vom Segue-Player) und **Moderation** (Mikrofon), rechts **MASTER**.
- **MUTE** rot = Kanal stumm. Zum Sprechen den Kanal *Moderation* öffnen, danach wieder schließen.
- **Fader**: ziehen; Doppelklick = 0 dB. **SOLO** bzw. **PFL** hört einen Kanal vorab (siehe Abschnitt [8](#8-abhören)).
- **Oben** stehen die Einstellungen des angewählten Kanals: Quelle, Trim, Gate und Kompressor, Equalizer, Sends.
  Für die normale Sendung muss hier nichts verändert werden.
- **LIM** oben rechts ist der Begrenzer auf der Summe.

Ein Kanal **ohne Quelle** spielt einen Prüfton. Erscheint nach einem Umbau ein solcher Kanal, stumm schalten oder
entfernen.

## 7. Mikrofon

![Mikrofon: Basis-Adresse, Einladung erzeugen](screenshots/platz-radio-mikrofon.png)

1. Im Fenster **Microphone** bei Bedarf eine Bezeichnung eintragen und **+ Neue Einladung** wählen.
2. Den angezeigten Link öffnen oder den QR-Code mit dem Handy scannen.
3. Beim ersten Mal die Zertifikatswarnung bestätigen (das Zertifikat ist selbst erzeugt).
4. Mikrofon (und Kamera) erlauben, dann **Verbinden**.

Ohne gültige Einladung nimmt das Mikrofon keine Verbindung an. Eine Einladung lässt sich jederzeit widerrufen.
Die **Basis-URL** muss vom Handy aus erreichbar sein; stimmt sie nicht, ändert die Technik sie in diesem Feld.

## 8. Abhören

![Audio Monitor: Quelle wählen, Abhören starten, Lautstärke, Schnellwahl und Kanalmodus](screenshots/platz-radio-monitor.png)

1. **▶ Abhören starten** — Browser geben Ton erst nach einem Klick frei.
2. Lautstärke am Drehregler. Der Ton läuft weiter, auch wenn Sie das Fenster verlassen.
3. Voreingestellt ist die **Programmsumme** (*Presenter Mixer Sender 1*). Zum Vorhören einzelner Kanäle mit PFL/SOLO die
   Quelle **Presenter Mixer Monitor** wählen.
4. *Schnellwahl → Belegen* legt häufige Quellen auf Tasten. *Kanäle* schaltet Stereo, Mono, nur links, nur rechts.

## 9. Rotlicht, Cough-Taste, Studio-Logik und GPIO

![Studio-Logik: Mikrofongruppe „Moderator“ mit Sendelampe und Cough-Taste, darunter die Studio-Übergabe](screenshots/platz-radio-logik.png)

- Die Gruppe **Moderator** beobachtet den Mikrofonkanal. Ist er offen, leuchtet die Lampe und der Ausgang 1 (Rotlicht)
  wird geschaltet; ist er zu, steht „zu“.
- **Cough (halten)**: Solange die Taste gedrückt ist, ist das Mikrofon stumm (Husten, Räuspern). Loslassen öffnet wieder.
  Ohne Loslassen endet die Stummschaltung nach der Höchstdauer (15 s). Ein Taster am Eingang 1 wirkt genauso.
- **Studio-Übergabe**: nur, wenn mehrere Studios eingerichtet sind (*Anbieten* → *Annehmen*).
- Das Fenster **GPIO** zeigt Ein- und Ausgänge. Ohne angeschlossene Hardware lassen sich Taster dort simulieren.

## 10. Ablauf einer Sendung

1. Mikrofon verbinden, Abhören starten.
2. Sendung laden, **Start** (oder automatischer Start zur Sendezeit).
3. Vor der Moderation: Countdown und *Intro* der nächsten Zeile beachten.
4. Kanal **Moderation** öffnen → sprechen → schließen. Die Musik läuft weiter; bei Bedarf den Fader *Musik* absenken.
5. Husten: *Cough* halten.
6. Verkehrs- oder Gefahrenmeldung: Meldungstaste, danach *Ende*.
7. Sendungsende: **Stopp**, Mikrofon schließen.

## 11. Wenn etwas nicht geht

| Beobachtung | Prüfen |
|---|---|
| Kein Ton im Kopfhörer | *Abhören starten* gedrückt? Quelle im Monitor richtig? Lautstärke? |
| Musik läuft in der Automation, aber nicht im Mischer | Kanal *Musik*: MUTE, Fader, Quelle *Programm* |
| Mikrofon stumm | Handy verbunden? Kanal *Moderation* offen? Cough-Taste gedrückt? |
| Prüfton auf Sendung | ein Kanal ohne Quelle ist offen → stumm schalten |
| Playlist leer, Zustand „leer“ | Sendung laden (Abschnitt 4) |
| Fenster fehlen oder sind klein | *⊞ Alle anordnen*; Workflow läuft? Rechte? |
| Ton knackst oder stockt | Rechner überlastet → Technik informieren |

## 12. Für die Technik: Einrichten und Startzustand

![Der Workflow „Radio-Moderationsplatz“ im Flow Editor: sieben Rollen, verbunden ist Moderationsmischer → Audio Monitor](screenshots/workflow-radio.png)

*Aufbau im Flow Editor (Reiter *Flow Editor*, Workflow öffnen, **Optimal anordnen**): je Kachel eine Rolle mit Name und Node-Typ. Rollen im Katalog links auf die Fläche holen, Ausgang auf Eingang ziehen, **Speichern**.*


- **Vorlage:** Reiter *Workflows* → **Vorlagen…** → „Radio-Moderationsplatz“. Sie enthält alle
  Rollen und die Verbindung Mischer → Audio Monitor.
- **Kanäle:** Der Mischer legt beim Start je einen Kanal für den Segue-Player (offen) und das Mikrofon (stumm) an. Welche
  reinen Ton-Rollen er selbst anlegt, bestimmt die Rollen-Einstellung `OMP_AUDIO_MIXER_AUTO_AUDIO_ROLES`.
- **Studio-Logik:** die Mikrofongruppe auf den Mikrofonkanal legen (im laufenden Platz heißt er intern `ch2`).
- **Rechte:** *Administration → Rollenbindungen*: Konto, Workflow „Radio-Moderationsplatz“, Rolle `*`, Recht *Bedienen*.
- **Startzustand:** Wird der laufende Workflow im Flow Editor mit **Im Workflow speichern** gesichert, startet der Platz
  künftig immer mit genau diesem Stand (Kanäle, geladene Sendung, Hotkeys). Änderungen während der Sendung sind nach
  einem Stop/Start dann verworfen ([Benutzerhandbuch 4.0](BENUTZERHANDBUCH.md#40-laufenden-workflow-ändern-und-startzustand-speichern)).
- Die Demo-Sendung liegt als Vorlage „Demo-Morgensendung“ unter *Planung*; die Tondateien unter `data/media/radio-demo`.
