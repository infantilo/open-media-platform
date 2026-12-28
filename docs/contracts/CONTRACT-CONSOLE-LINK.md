# Vertrag: omp-console-link — Anbindung externer Tonpulte und Audio-DSP-Cores

Stand 2026-12-28. **Nur gegen den eigenen Simulator geprüft, an keinem Gerät.** Der Simulator bildet unsere Lesart der
Herstellerdoku ab; Pfade, Pegelraten, Verbindungsgrenze und Rechte eines Tokens sind am Gerät zu bestätigen.

## Zweck

Steuerung und Spiegel für Pulte bzw. Cores mit JSON-Parameterbaum über WebSocket (`ws`/`wss`, Pfad `/api/ws`, Nachrichten
`auth`, `get`, `set`, `subscribe`, `update`, `rpc`). Der Node überträgt keinen Ton; dafür dienen die AES67-Gateways.

## Regeln

1. **Das Pult ist die Wahrheit.** Beim Verbinden wird nur gelesen. `/state` enthält nur Konfiguration.
2. **Standard „Nur lesen“.** Fernbedienung, Szenen und Logik sind einzeln freizugeben
   (`POST /api/v1/nodes/{id}/console-access`, Konfigurationsrecht am Node).
3. **Die Hand gewinnt.** Meldet das Gerät während einer Fernbewegung einen Wert, den der Node nicht gesendet hat
   (Abweichung > 0,6 dB), endet die Bewegung; Fernwerte dieses Faders werden 1 s verworfen.
4. **Unbekannt ist nicht „aus“.** Ohne Verbindung haben `channel.<id>.*` keinen Wert; Befehle scheitern mit Klartext.
   Die Studio-Logik behält dann den letzten Stand (Rotlicht bleibt).
5. **Kanal-ID = Quelle** (`s<sourceid>`), nicht Faderplatz. Liegt die Quelle auf keinem Fader, ist sie nicht bedienbar.
6. Höchstens 20 Werte je Sekunde und Fader. Blenden rechnet der Node (nicht das Gerät).
7. Offene Befehle verfallen beim Verbindungsabbruch.

## Parameter (nur lesen)

`target`, `link` (`off`, `connecting`, `online`, `denied`, `lost`, `busy`), `accessMode`, `device`, `mixState`, `channels`,
`levelsUrl`, `scenes`, `logics`, `sdps`, `config`, `lastError`; je Kanal `channel.<id>.onAir|mute|gain|pfl`.
`mixState`, `channel.<id>.setGain|setMute|setPfl` und `levelsUrl` entsprechen dem Audiomischer — Studio-Logik, MIDI-Pult
und Stream Deck arbeiten damit ohne Anpassung. `auxBuses` ist leer.

## Methoden

| Methode | Argumente | Freigabe |
|---|---|---|
| `setTarget` | `target` (Host[:Port]), `tls` | — |
| `setConfig` | `json`: `mixer`, `onAir` (`faderstart`, `onFader`, `logic:<id>`), `logics`, `meters` | — |
| `channel.<id>.setGain` / `.setMute` / `.setPfl` | `db` / `muted` / `enabled` | Steuern |
| `channel.<id>.fadeTo` | `db`, `ms` (0–30000) | Steuern |
| `activateScene` | `sceneId` | Steuern + Szenen |
| `setLogic` | `id`, `value` | Steuern + Logik, Eintrag freigegeben |
| `loadSdps` | `module` | — (liest die Sendeströme des AES67-Moduls) |

`db` −60 ist „aus“ (Gerät −160); sonst gilt der Wertebereich, den das Gerät meldet.

## Umgebung

| Variable | Bedeutung |
|---|---|
| `OMP_CONSOLE_LINK_TARGET`, `_TLS` | Anfangsziel; später im Bedienfeld |
| `OMP_CONSOLE_LINK_TOKEN_FILE` | Token des Geräts (Datei); ohne Datei wird kein `auth` gesendet |
| `OMP_CONSOLE_LINK_CA_FILE` | zusätzliche CA (PEM) für `wss` |
| `OMP_CONSOLE_LINK_SIM` | `1`: eingebauter Simulator |

## Nicht enthalten

Snapshots speichern, EQ/Dynamik fernsteuern, Wahlschalter/Kreuzschiene, Backup/Restore, Phantomspeisung, Ember+, andere
Binärprotokolle, IS-05-Verbindung des AES67-Moduls zu unseren Gateways (die Gateways lesen SDP bzw. SAP beim Start).

## Prüfliste am echten Gerät (offen)

Pegelrate und -einheit · Verbindungsgrenze · gleichzeitige Bedienung am Motorfader · ob der Faderstart die Sendung abbildet ·
Rechte eines Tokens · Quellenwechsel am Fader · Neustart des Cores · `wss` mit Hauszertifikat · AES67 gegen das Gateway ·
Pfad des AES67-Moduls (`/modules/<n>/`) und Aufbau von `/streams/tx-streams`.
