# Entwurf: Latenzausgleich für getrennte Tonwege

Stand: 2026-12-03 · Status: **Entwurf, nichts umgesetzt.** Entscheidungen in §5.

## 1. Ist-Stand (im Code gelesen)

- `latencybudget.go` / `delayassignment.go` rechnen nur mit der **Video**-Latenz des Katalogs. Alle Verbindungen gelten als ein Graph.
- Ist `targetLatencyFrames` gesetzt, wird ein Pfad mit einer Rolle ohne deklarierte Video-Latenz abgelehnt.
- `Connection` kennt keine Medienart; sie ergibt sich erst beim Verbinden aus dem Format des Receivers.
- Audio-Latenz deklarieren: `omp-audio-mixer`, `omp-playout-buffer`, `omp-lowlat-mixer`.
- Verzögern können: `omp-avdelay`, `omp-playout-buffer` (Bild und Ton), `omp-video-mixer-me`, `omp-scaler` (nur Bild).
- `setOutputDelay` kennt **einen** Wert je Rolle.

## 2. Ziel

Ton, der neben dem Bild läuft (Quelle → Tonmischer → Senke), kommt mit demselben Versatz an wie das Bild.
Zeitstempel bleiben unverändert, es wird nur später bereitgestellt (Entscheidung aus ENTWURF-SYNCHRONISATION.md).

## 3. Vorschlag

1. **Medienart je Verbindung:** optionales Feld `Connection.media` (`video`, `audio`, `av`). Ohne Angabe aus dem Katalog
   abgeleitet; ist sie nicht eindeutig, gilt die Verbindung wie heute (Bild) und die Start-Vorschau nennt sie.
2. **Zwei Rechnungen:** Pfade je Medienart. Audio-Latenz in Bilddauern des Programmformats, aufgerundet.
3. **Katalog:** Audio-Latenz für alle Nodes im Tonweg nachtragen, nur mit gemessenen Werten. Fehlt sie: Warnung, kein
   Ausgleich auf diesem Tonweg, **keine** Ablehnung des Starts.
4. **Zuweisung:** wie heute an die späteste fähige Rolle des Pfads. `setOutputDelay` bekommt optional `audioFrames`;
   ohne das Feld verhält sich ein Node wie bisher.
5. **Tonmischer als Verzögerer** (zweiter Schritt): Er kann je Kanal verzögern. Für den Ausgleich wäre ein eigener
   Ausgangs-Delay nötig, damit die Einstellung des Bedieners nicht überschrieben wird.

## 4. Stufen und Prüfung

| Stufe | Inhalt | Prüfung |
|---|---|---|
| T1 | Medienart, getrennte Rechnung, nur Warnung in der Start-Vorschau | Go-Tests mit parallelem Bild-/Tonweg |
| T2 | Audio-Latenz messen und eintragen | Messung je Node mit Marker-Signal |
| T3 | `audioFrames` in A/V-Delay und Playout-Puffer, Zuweisung | Livetest: Versatz am Ende ≤ 1 Bild |
| T4 | Ausgangs-Delay im Tonmischer | wie T3 |

## 5. Offene Entscheidungen

1. Reicht zunächst T1 (sichtbar machen), oder gleich bis T3? **Empfehlung:** T1 und T2, dann anhand der Messwerte.
2. Darf die Automatik einen Wert setzen, wo der Bediener schon eine Verzögerung eingestellt hat?
   **Empfehlung:** nein, der Ausgleich ist ein eigener, getrennt angezeigter Anteil.
