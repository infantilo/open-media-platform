# Entwurf: Synchron mitlaufendes Playout zu einer Fremdliste (Kap. 112)

Stand 2026-12-01. Entwurf; der Umsetzungsstand je Schritt steht in `UMSETZUNG.md`, Kapitel 112 (dort auch, was offen ist). Baut auf Kap. 74 (`ENTWURF-FREMDPLAYLIST-UND-DURCHLAUF.md`: Adapter,
Watchfolder, Schattenliste) auf. Echte Sendelisten bleiben außerhalb des Repos; Tests nutzen anonymisierte Fixtures.

**Ziel:** OMP spielt parallel zur führenden Automation dieselbe Liste, schaltet selbst und gleicht laufend ab, ohne das
laufende Event unnötig zu stören.

## 1. Befund aus 4 Listen zu je 5 aufeinanderfolgenden Ständen (2026-12-01)

Zeitraum nur 49 s bis gut 2 min: Es änderten sich ausschließlich Laufzeitzustände, abgelaufene Events fielen oben heraus.
Einfügen, Löschen, Verschieben und Zeitänderungen kommen nicht vor und sind damit **ungeprüft**. Je Kanal gibt es zwei
Listen (Haupt/Reserve): Haupt-Events in Planungsschlüssel, Medium, Titel und Startzeit gleich, UIDs verschieden.

Im Kap.-74-Code gefundene Fehler (F1, F2, F5 mit den Echtdateien nachgestellt; F3 aus den Zeitstempeln; F4, F6 aus dem Code):

| Nr. | Fehler |
|---|---|
| F1 | Kinder eines Events im Zustand „Ending“ haben keine Zeiten mehr → Dauer wird 0 („bis Ende“): Scheinänderung am laufenden Event |
| F2 | Event mit Endart „Hold“ bekommt trotzdem eine Dauer und würde selbst weiterschalten |
| F3 | Alarm „veraltet“ bei 120 s; zwischen zwei Dateien lagen real 121 s |
| F4 | Abgleich erkennt weder Umsortieren noch Änderungen an Merkmalen (Untertitel, AFD, …) |
| F5 | Kommentar wandert als Notiz an ein anderes Event → Scheinänderung |
| F6 | Positionsbestimmung zieht die Uhr dem Zustand vor; bei überzogenem Live ggf. falsches Event |

Nicht übernommen werden außerdem: SOM, Segmente, VPS, AFD, Regional-Trigger (die letzten drei ohne Meldung im Bericht),
Audio-Preset, Audio-Shuffle, Loudness, Untertitel-ID, Asset-Bezug. Das Zusatzfeld „layer“ landet in den Grafikdaten.
Alle Logo-Auflösungen zeigen auf denselben Grafik-Node. Bildrate fest 25.

## 2. Entscheidungen (Nutzer 2026-12-01)

1. **Sync-Modus:** OMP schaltet **selbst nach Uhr** und gleicht mit der Fremdliste ab.
2. **Regional-Trigger (START/STOP):** steuern einen zweiten Playout-Channel, der eine Regionalliste spielt.
3. **Untertitel:** externer Untertitel-Generator, angesteuert über sein Automationsprotokoll.
4. **Sendesegmente:** kommen im Zielbild aus dem MAM; vorerst werden sie in OMP bei der Eingangskontrolle abgesteckt.
5. Eine lange Mitschrift der Dateien folgt eventuell später; das Konzept hängt nicht daran.

## 3. Sync-Modus

Dritter Plugin-Modus `sync` neben `off` und `shadow` (Standard bleibt aus). Der Abgleich ist eine **reine Funktion**
(Fremdliste, OMP-Zustand, Uhr → Liste von Operationen + Abweichungen), angewendet als Einzeloperationen. Nie `load`.

**Zeit.** OMP startet Events nach eigener Uhr aus Fixzeiten, Reihenfolge und Dauern. Verschiebt die Fremdliste die Startzeit
eines künftigen Events, wird sie übernommen. Zustände der Fremdliste lösen keinen Take aus, mit einer Ausnahme:

**Hold/manuelles Weiterschalten.** Das Ende steht nicht in der Uhr. OMP hält und folgt, sobald die Fremdliste das Folge-Event
als `Preroll`/`Running` meldet (mit dessen geplanter Startzeit, falls noch in der Zukunft). Die Verspätung ist durch
Schreib- und Lesezeit der Datei begrenzt; dafür Prüftakt und Einschwingzeit klein (Ziel < 1 s) und die Verspätung messen und
protokollieren. Wie früh die Fremdautomation bei manuellem Take schreibt, ist **unbekannt** (Mitschrift nötig).

**Schutzregeln.**

| Event | Erlaubt |
|---|---|
| läuft | nie neu laden, nie neu starten; nur Ende verschieben; Kinder nur hinzufügen/beenden, bestehende unverändert lassen. Medium/Quelle anders → Alarm, Bediener entscheidet |
| gecuet / innerhalb Sperrfenster (Standard 10 s) | neu cuen nur bei Wechsel von Medium, Quelle oder SOM und wenn die Zeit reicht, sonst Alarm |
| künftig | einfügen, entfernen, verschieben, ändern |
| gelaufen | nichts |
| vom Bediener in OMP geändert | bleibt, Abweichung wird angezeigt |

Verschwindet das laufende Event aus einer gültigen Datei oder ist die Datei unplausibel (z. B. große Teile fehlen), läuft
die Sendung unverändert weiter und es gibt einen Alarm. Bleiben Dateien aus, läuft OMP mit dem letzten Stand nach Uhr weiter.

**Abweichung.** Läuft in OMP länger als eine Toleranz ein anderes Event als in der Fremdliste: Alarm; Aufholen nur an der
nächsten Event-Grenze oder per Bedienung, nie mitten im Event.

**Identität.** Haupt-Events über den Planungsschlüssel (UID nur ersatzweise), dadurch Wechsel zwischen Haupt- und
Reserveliste ohne Neuaufbau. Kinder über (Eltern, Typ, Medienkennung, Versatz). Zuordnung Fremdschlüssel ↔ OMP-Item
dauerhaft speichern, damit ein Neustart nichts doppelt anlegt.

**Neustart/Einstieg.** Beim Einschalten mitten in einem Event wird an der passenden Stelle eingestiegen (SOM + verstrichene
Zeit); das braucht eine Startposition am Player.

## 4. Medien, Segmente, Pullliste, Housekeeping

- Medienkennung → Asset (Kap. 21) als Asset-Bezug; damit greifen Preflight und automatisches Bereitstellen am Player.
- Segment: Liste nennt Segmentart und Ordnungsnummer, keine Marken. Quelle der Marken: Segmente der freigegebenen
  Conform-Revision (Frames, In inklusiv, Out exklusiv) → `somMs`/`eomMs`; später MAM-Adapter hinter derselben Schnittstelle.
  Prüfung: Segmentlänge gegen Dauer in der Liste (±1 Frame). Fehlt das Segment: nicht bereit, **nicht** die ganze Datei spielen.
  Offen: Nummerierung (beobachtet 0 und 1) und Segmentart „User“; Umgang mit dem Timecode-Anfang (SOM 10:00:00:00).
- Pullliste: je Channel alle künftigen Events mit fehlendem Medium/Segment/Untertitel/Grafik, mit erster Sendezeit; Oberfläche,
  API und CSV.
- Housekeeping: Player-Bestand nach Bedarf aller Listen (auch Fremdliste, Regionalliste) halten, nur Ungebrauchtes nach
  Frist in den Papierkorb.

## 5. Grafik, Audio, Trigger, Untertitel, Format

- **Grafik/Logo:** Vorlagen-ID und Feldnamen identisch zur Quelle (OGraf); Werte nach Vorlagenschema typisieren; Zuordnung
  Logo-Art → Ausgang/Grafik-Node je Channel; „transparent“-Kennungen = Logo aus.
- **Voiceover/Audio-Preset:** Abbildung auf Voiceover bzw. Tonmischer-Befehl. Beispieldatei mit Voiceover fehlt.
- **Regional-Trigger:** Merkmal → Child `CHANNEL_TRIGGER` an den Regional-Channel (Start/Stopp seiner Liste, zeitgenau).
  Benannte Trigger haben im Automator noch keinen Handler. Offen: Herkunft der Regionalliste, Bedeutung „Delay“.
- **Untertitel:** eigener Node als Treiber des externen Generators: ID vorankündigen, beim Take mit Timecode starten,
  beim Ende stoppen, Rückmeldung/Fehler als Alarm, Reserve-Instanz. Braucht das Handbuch des Automationsprotokolls in der
  eingesetzten Version und einen Test gegen ein echtes oder nachgebildetes Gerät; vorher nichts erfinden.
- **VPS, AFD/4:3→16:9, Loudness, Audio-Shuffle:** je Merkmal abbilden oder im Bericht nennen. ARC-Wahl am Player nach AFD.

## 6. Offene Fragen

1. Handbuch/Version des Untertitel-Automationsprotokolls; Quelle des Timecodes.
2. Regionalliste: eigene Datei/Kennung? Was bedeutet „START (Delay)“?
3. Segmentnummerierung, Segmentart „User“, SOM-Bezug.
4. Beispiele mit Voiceover, 4:3 und redaktionellen Änderungen.
