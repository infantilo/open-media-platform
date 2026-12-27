# Entwurf: Kommentatorplatz im Browser (Remote-Kommentar mit niedriger Latenz)

Status: **K1–K6 gebaut am 2026-12-27** (UMSETZUNG Kap. 136, Messwerte in `docs/decisions.md`). Abweichung: Der 10-ms-Takt (K2) wurde verworfen.
Der Text unten ist der Stand der Prüfung **vor** dem Bau.
Zahlen sind als **[Code]** (aus dem Quelltext abgeleitet), **[gemessen]** oder **[Schätzung]** gekennzeichnet.

## 1. Ziel

Ein Kommentator oder Präsentator sitzt zu Hause oder am Veranstaltungsort, sieht und hört das Programm (Ausgang des Bildmischers)
und spricht dazu, mit so wenig Verzögerung wie möglich. Zuerst der Browser-Weg, ohne Installation. Drei Dinge getrennt betrachten:

1. **Eigenhören** nie über das Netz. Zurück kommt nur Programm ohne die eigene Stimme, plus Regie.
2. **Passung von Kommentar und Bild auf Sendung** löst nicht die niedrige Latenz, sondern eine Verzögerung des Programms (§5).
3. **Gesprächsfähigkeit** (Dialog mit Studio, Regie, zweitem Kommentator): Nur hier zählt jede Millisekunde, und zwar im **Ton**.

## 2. Was es schon gibt (Korrektur des früheren Entwurfs)

**Der Tonweg ist im Wesentlichen fertig, er liegt in `omp-intercom`, nicht im Gateway.** Nicht noch einmal bauen.

| Baustein | Stand | Stelle |
|---|---|---|
| Ton-Gast per Browser, nur Ton, Opus in beide Richtungen in einer Verbindung, dazu Datenkanal | vorhanden | `omp-intercom/src/peer.rs`, `POST /offer?token=` |
| Mikrofon → MXL (Mix-Ausgang `mic_out`), MXL → Gast (Programmeingang `ret_in`) | vorhanden | `mxl_io.rs`, `admin.rs::create_audio_guest` |
| Dasselbe mit Absenkung bei Regie (IFB, 12 dB) und je Leitung eines Events | vorhanden | `admin.rs::create_event_return`, Rolle `event.return.create`, `mode="guest"` |
| N-1-Bus am Tonmischer anlegen und verbinden | vorhanden | MCR `intercom.go::Ensure`, `aux.<id>.setN1` |
| Mehrere Plätze, neue Sitzung ersetzt alte, Ablaufzeit, Widerruf | vorhanden | `main.rs::offer`, `admin.rs` (Standard je 4 Ein- und Ausgänge) |
| Programmbild per WHEP, mehrere Zuschauer | vorhanden, **je Zuschauer ein x264-Encoder** | `omp-webrtc-gateway/src/monitor.rs` |
| Bild + Intercom + Kamera auf einer Seite | vorhanden, aber nur ausgehend von der Kameraseite (iframe) | `camera.html` (`monitorBase`, `icUrl`) |
| Verzögerung für Bild **und** Ton, im Betrieb änderbar | vorhanden | **`omp-avdelay`** (Bild in ganzen Bildern, Ton samplegenau) |
| Messmittel: Tonprüfung, Tonschleife, Zeitstempel im Bild | vorhanden | `tools/intercom-e2e/`, `omp-mediaio/src/tsstrip.rs`, `/clock`, `/latency` |

**Es fehlt:** eine Kommentatorseite (Bild ohne Kamera, Mikrofon dauernd offen, Räuspertaste), das Trimmen der Puffer, ein gemeinsamer
Encoder, das Anlegen eines Platzes in einem Schritt, das Einmessen und der belastbare Weg durchs Internet.

**Was am alten Entwurf nicht stimmte:**
- „Nur-Audio nein“, „Plätze nein“, „Programm minus Kommentator nein“ galt nur für das Gateway. Das Intercom kann es.
- `omp-audio-delay` ist für den Laufzeitausgleich falsch: Es ist die Sendeverzögerung fürs Radio (Sekunden, Dump, Wiederaufbau mit
  Tonhöhenänderung), nur Ton. Richtig ist `omp-avdelay`.
- `/offer` ist **kein WHIP**: Es antwortet `sendrecv` mit Datenkanal; ein WHIP-Endpunkt antwortet `recvonly` (RFC 9725 §4.2).
  Für die eigene Seite ist das ein Vorteil: eine Verbindung statt zwei. WHIP braucht es erst für fremde Sender (K7).
- TURN ist nicht generell nötig (§6).

**Grundsatz für Ton und Bild:** getrennte Verbindungen (Ton: Intercom, Bild: Gateway). In *einer* synchronisierten Verbindung hält
der Browser den Ton zurück, bis das langsamere Bild da ist. Folge: Der Programmton kommt etwas vor dem Bild an. Regie und Dialog
dürfen nie auf das Bild warten.

## 3. Aufbau

```
              ┌─ WHEP, nur Bild ── omp-webrtc-gateway (monitor) ◄── PGM Bild ───┐
Kommentator-  │                                                                 ├── PGM vor der Verzögerung
seite ────────┤                     ret_in ◄── PGM Ton ohne Kommentar ──────────┘
(omp-intercom)└─ Opus hin/zurück ── omp-intercom
                                    mic_out ──────────────────────────► Endmischung ──► Sendung
                                    PGM Bild + Ton ──► omp-avdelay (D) ──────▲
```

- **Der Rückweg wird vor der Verzögerung und vor dem Kommentar abgegriffen.** Dann enthält er die eigene Stimme von Natur aus nicht:
  kein N-1-Bus nötig, und der Umweg über den Tonmischer entfällt (dessen Ausgleich kostet 30 ms Leselatenz + 40 ms Mischreserve
  [Code, `omp-audio-mixer/src/pipeline.rs`]). Ist das nicht möglich (ein einziger Mischer), bleibt der N-1-Bus.
- Mehrere Kommentatoren hören einander über einen gemeinsamen Intercom-Kanal; dessen Mix-minus zieht die eigene Stimme ab.
- **Kein neuer Node.** Seite, Zugang und Ton gehören zum Intercom, das Bild zum Gateway.

## 4. Latenzbudget und Maßnahmen je Stufe

### Ton (der kritische Weg)

| Stufe | Heute | Maßnahme | Danach |
|---|---|---|---|
| Aufnahme im Browser | Echounterdrückung und Rauschfilter an | mit Kopfhörer `echoCancellation`, `noiseSuppression`, `autoGainControl` = `false`, `channelCount: 1`; „Lautsprecher“-Schalter schaltet die Echounterdrückung ein | gerätebestimmt, 5–30 ms [Schätzung] |
| Opus-Rahmen vom Browser | 20 ms | `a=ptime:10` in die Antwort (Audio-Abschnitt) einsetzen | 10 ms |
| Jitterpuffer Node (`webrtcbin latency`) | fest 40 ms [Code] | je Platz 10/20/40/80, Standard 20 | 20 ms |
| Warten auf den Mischtakt | 20-ms-Takt: 0–20, Mittel 10 ms [Code] | `FRAME` 960 → 480 | Mittel 5 ms |
| MXL-Schreiben | Blöcke zu 10 ms [Code] | – | 10 ms |
| **Programmeingang (`pull_input`)** | **Ring darf dauerhaft bis 120 ms stehen, kein Abbau** (`MAX_RING_FRAMES = 6`) [Code] | dasselbe Kürzen wie in `Peer::pull_frame` (Minimum-Fenster) | ≤ 10 ms Rest |
| Opus-Rahmen zum Browser | 20 ms | 10 ms (folgt aus `FRAME`) | 10 ms |
| Jitterpuffer Browser | keine Vorgabe | `receiver.jitterBufferTarget = 0` (Rückfall `playoutDelayHint = 0`) | 20–60 ms je nach Netz [Schätzung] |
| Ausgabe | Gerät | kabelgebundener Kopfhörer; Funkkopfhörer kosten oft über 100 ms [Schätzung] | 5–30 ms |

- **DTX aus:** Heute steht in der Antwort `usedtx=1`; das kann Wortanfänge anschneiden. Für Kommentarplätze `usedtx=0`, sonst wie bisher.
- **FEC bleibt an** (`useinbandfec`). Sie wirkt nur mit Rahmen ab 10 ms und steckt im *folgenden* Paket (RFC 6716 §2.1.7): Der
  Puffer muss also mindestens einen Rahmen länger sein. 10 ms Puffer heißt praktisch ohne FEC; daher Standard 20.
- **10 ms ist das Minimum im Browser.** Die in Chromium verwendete Bibliothek kennt beim Senden nur 10/20/40/60 (120) ms und rundet
  kleinere `ptime` auf 10 auf. Das alte „5–10 ms“ ist für Profil A nicht erreichbar. Andere Browser: am Gerät prüfen.
- 10-ms-Rahmen verdoppeln die Paketrate (100/s je Richtung). Bei schmalen Leitungen 20 ms wählbar lassen.
- Der Rückweg ist heute **mono** (Programm wird zusammengemischt), `mic_out` trägt die Stimme durch die Lage-Kennlinie mit −3 dB je
  Kanal [Code]. Fürs Kommentieren genügt das; am Mischer einpegeln.

### Bild

| Stufe | Heute | Maßnahme |
|---|---|---|
| Leser (`MxlVideoInput`) | `videorate` hält jedes Bild bis zum nächsten: 1 Periode, 40 ms bei 25/s [Code, beim Viewer gemessen] | `input.emit_immediately()` in `connect_video` |
| Encoder-Zweig | zweites `videorate`: noch einmal 1 Periode [Code] | `max-rate=<fps>` (schließt `drop-only` ein) und **keine** Bildrate in den Caps dahinter, sonst friert es ein |
| x264 | `zerolatency`, `ultrafast`, `bframes=0`, IDR jede Sekunde, VBV-Vorgabe 600 ms | `vbv-buf-capacity` 100, `key-int-max` 10 s, IDR nur auf Anforderung (PLI, neuer Zuschauer), `min-force-key-unit-interval` 250 ms: keine sekündlichen Datenspitzen |
| Verluste | keine Wiederholung | `do-nack=true` am Video-Transceiver; hilft bei kurzer Umlaufzeit |
| Bitrate | fest 4 Mbit/s, **keine Regelung** (`rtpgccbwe` ist nicht installiert) | je Instanz einstellbar; Richtwert zu Hause 2–3 Mbit/s bei 720p |
| Browser | `jitterBufferTarget = 0` vorhanden | beibehalten, Wert aus `getStats()` anzeigen |

Erwartung ohne Netz: etwa 80 ms weniger bei 25/s, bei 50/s etwa 40 ms. Bildrate 50/s halbiert alle Periodenanteile, kostet aber doppelt CPU.

### Was der Browser nicht kann (ehrlich)

- Puffer sind nur Wünsche: `jitterBufferTarget` nimmt 0–4000 ms, der Browser wählt den wirklichen Wert selbst.
- Keine Kontrolle über Audiotreiber, Funkkopfhörer, Bildschirm. `AudioContext.outputLatency` ist nur eine Angabe des Geräts.
- **Eigenhören über WebAudio ist verzögert** (Aufnahme + Ausgabe) und klingt schnell nach Kammfilter. Standard **aus**; empfohlen ist
  ein Headset oder Interface mit direktem Mithören. Regler nur als Notlösung.
- Tab im Hintergrund, Energiesparen, Anruf auf dem Handy: Aussetzer möglich. Wake Lock hilft nur gegen das Abschalten des Schirms.
- „Absolut niedrigste Latenz“ liefert der Browser nicht; dafür sind Profil B und C da (§8).

Zielwerte **ohne Netzlaufzeit und Audiogeräte**: Ton je Richtung ≤ 60 ms, Bild MXL → Browser ≤ 100 ms. Über echtes Internet kommt
je Richtung die halbe Umlaufzeit dazu. Das sind Ziele, keine Messwerte.

## 5. Laufzeitausgleich auf Sendung

Der Kommentar passt zum Bild, wenn das Programm vor der Endmischung um **D = Bildlaufzeit zum Kommentator + Tonlaufzeit zurück**
verzögert wird (nicht um die Umlaufzeit des Tons allein).

- Umsetzung mit `omp-avdelay`: `delay.videoFrames` = auf ganze Bilder aufgerundetes D, `delay.audioMs` = derselbe Wert in ms.
  Obergrenze Bild 25 Bilder (`OMP_AVDELAY_MAX_VIDEO_FRAMES`, bis 250).
- Mehrere Plätze: D des langsamsten; die schnelleren Stimmen um die Differenz verzögern.
- **Vor der Sendung einstellen und festhalten**, mit Reserve. Nie automatisch im Betrieb: Jede Bildänderung wiederholt oder verwirft Bilder.
- D geht in die Sendelatenz ein und betrifft Tally, Dialog und Schaltzeiten. Ohne Ausgleich liegt der Kommentar um D hinter dem Bild.
- **Präsentator im Bild** (Kamera zurück): Bild und Stimme kommen heute auf zwei Wegen (Kamera-Gateway und Intercom) mit
  verschiedener Laufzeit an, sie sind **nicht lippensynchron**. Das braucht einen eigenen Abgleich und ist nicht Teil von K1–K6.

## 6. Netz und Sicherheit

**Erreichbarkeit.** Hat der Server eine öffentliche Adresse oder weitergeleitete UDP-Ports, genügt das für die meisten
Heimanschlüsse; der Kommentator baut nach außen auf. TURN (am besten TLS über TCP 443) ist die Rückfallebene für Netze, die UDP
sperren. TURN und ICE-TCP erhöhen bei Verlust die Latenz deutlich, deshalb nur Rückfall, im Panel sichtbar machen.

**Befunde im heutigen Code** (vor dem Betrieb über das Internet zu beheben):

1. Das Gateway kennt nur **einen** festen UDP-Port (`OMP_WEBRTC_ICE_PORT`, min = max). Hinter Portweiterleitung ist damit nur
   **ein** Zuschauer möglich. Bereich wie im Intercom übernehmen (`OMP_WEBRTC_ICE_PORTS=min-max`), alten Namen weiter annehmen.
2. Gateway-Einladungen haben **keine Ablaufzeit** (Intercom-Gäste schon).
3. `DELETE /whep/<id>` prüft nur, ob *irgendein* gültiges Token vorliegt: Ein Zuschauer kann die (fortlaufend nummerierten) Sitzungen
   anderer beenden. Sitzung an ihr Token binden, sonst 404.
4. Tote WHEP-Sitzungen räumt nur der nächste `POST` ab; bis dahin läuft ihr Encoder. In den Monitor-Takt übernehmen.
5. **Ein Intercom-Gast sieht alle Teilnehmernamen und darf jeden rufen**, auch Anbindungen (`kind = "port"`). Ein Ruf dorthin läge auf
   einem Mischerkanal, also womöglich auf Sendung. Für Kommentarplätze: keine Teilnehmerliste, `call` abweisen; Anbindungen generell nie als Rufziel.
6. Tokens stehen in der Adresse (`?token=`) und damit in Verlauf und Proxy-Logs. Neue Seite: Token im Fragment (`#…`), zum Node als
   `Authorization: Bearer`.

**Nur eigener Mix:** wird serverseitig erzwungen (`talk_allowed`/`listen` kommen aus der Konfiguration, nicht vom Browser). So lassen.

**TLS:** Das Mikrofon verlangt einen sicheren Kontext. Das selbst signierte Zertifikat müsste der Gast für **zwei** Ports (Intercom,
Gateway) bestätigen, und ein `fetch` zum zweiten scheitert ohne Rückfrage. Für Externe ist ein vertrauenswürdiges Zertifikat Pflicht:
Dateien `<host>.crt`/`<host>.key` in `OMP_HTTPS_CERT_DIR` oder ein Reverse-Proxy. `OMP_WEBRTC_GATEWAY_OPEN_ACCESS` für Kommentarplätze nie nutzen.

**TURN-Zugangsdaten** kurzlebig je Sitzung erzeugen, nie fest in die Seite schreiben.

## 7. Bauschritte

Regeln: UMSETZUNG §0. Je Schritt eigenes Unterkapitel dort, Texte de/en, Handbücher und `catalog.json`/`node-options.json` im selben
Arbeitsgang. Builds nur `-p <paket>`, gedrosselt.

### K1 – Kommentatorseite auf vorhandenem Ton- und Bildweg, mit Messung (erster Schritt)

Bewusst **ohne** Änderung an Puffern: erst eine benutzbare Seite und Ausgangswerte.

- **Neu `nodes/omp-intercom/src/commentary.html`**, ausgeliefert als `GET /commentary` (`main.rs`: `extra_route`, `public_route`). Die Seite
  ist statisch und enthält nichts Geheimes. Adresse:
  `https://<intercom>/commentary#t=<Gast-Token>&pic=<Gateway-Basis>&pt=<Gateway-Token>`. `pic` nur als `http:`/`https:`-URL annehmen
  (Parsen wie `icUrl` in `camera.html`); ohne `pic` läuft die Seite nur mit Ton.
- **`POST`/`DELETE /offer`** nehmen zusätzlich `Authorization: Bearer` (in `extra_route_ext`, dort liegen die Header vor; Vorbild
  `path_with_bearer` im Gateway). `?token=` bleibt.
- Ton: Aufbau wie `panel.html` (eine Verbindung, Datenkanal `ctl`, Ping alle 2 s), Aufnahmefilter aus (§4), `jitterBufferTarget = 0`.
  Nach jedem Verbinden `{"t":"talk","ch":…,"on":true}` für jeden Kanal mit `talk_allowed`: Der Node beginnt jede Sitzung mit
  geschlossener Taste (`reset_runtime`). Der Sprechweg ist also erst nach Klick auf „Platz einnehmen“ offen.
- Bild: WHEP wie `monitor.html`, aber **nur Video** im Offer; Abbau über den `Location`-Header (`DELETE /whep/<id>`). Bildausfall trennt nie den Ton;
  beide verbinden getrennt neu.
- Bedienung: großes Bild, **Räuspern** (halten = `{"t":"mute","on":true}`, loslassen = aus, auch bei Fokusverlust), Zustand Mikrofon
  offen/gesperrt, Mikrofonpegel (`me.mic_db`), Lautstärke Programm/Regie, Schalter „Lautsprecher“. Eckig und matt, keine Layoutsprünge, keine JS-Dialoge.
- Anzeige aus `getStats()`: Umlaufzeit (`currentRoundTripTime`), Jitterpuffer Ton und Bild (`jitterBufferDelay / jitterBufferEmittedCount`,
  Differenz zweier Abfragen), Verluste, Verbindungsart (direkt/Relais). Für Tests als `window.__kom` bereitstellen.
- **Neu `tools/commentary-e2e/e2e.mjs`**, baut auf `tools/intercom-e2e/` (`cdp.mjs`, `inject.js`, Ablauf `ton-gast.mjs`) auf. `inject.js` erwartet
  `<audio id="out">` und `#go`: IDs übernehmen.

Prüfkriterien (Workflow `omp-source` 1280×720/25 mit Zeitstempel-Streifen, Gateway `monitor`, Intercom; **ein** Tab):
1. Ton-Gast anlegen, Seite öffnen: Ton und Bild `connected`, Bildzähler steigt, Mikrofon-Ton erscheint am Flow von `mic_out`.
2. Programmton auf `ret_in`: Der Gast hört ihn. Eigener Ton ohne Schleife: Pegel < 0,005.
3. Räuspern: Pegel an `mic_out` fällt auf 0 und kommt zurück.
4. Gateway-Sitzung beenden: Ton läuft ohne Unterbrechung weiter. Falsches Token: 401 und verständliche Meldung.
5. Ausgangswerte ausgeben und in `docs/decisions.md` festhalten: Tonschleife, Bildlaufzeit, Jitterpuffer (Median, p95, je ≥ 15 Werte).
6. Bestehende `tools/intercom-e2e/e2e.mjs` und Unit-Tests bleiben grün.

**Messen im headless Chromium**
- *Tonschleife:* `mic_out` per IS-05 auf den eigenen `ret_in` legen (macht `ton-gast.mjs` schon), Ton einschalten, Ankunft messen. Beide
  Zeitpunkte liegen im selben Tab, kein Uhrenabgleich. Davon die Referenz `__loopbackRef` (Browser ohne Node) abziehen. Achtung: Die
  Referenz lag bei 228 ms, der Node-Anteil bei 16–140 ms je nach Last [gemessen 2026-10-21]. **Nur Vorher/Nachher im selben Lauf ist
  aussagekräftig**, nie der Absolutwert.
- *Bild:* Streifen der Quelle (`OMP_SOURCE_TIMESTAMP_STRIP=1`) mit `requestVideoFrameCallback` lesen (`readStrip` in `monitor.html`), `/latency` trennt
  den Anteil bis hinter den Encoder ab. Ohne Bildschirm, also nicht Glas-zu-Glas.
- *Netz:* `tc` ist nicht installiert. Verlust über das DevTools-Protokoll (`Network.emulateNetworkConditions`, `packetLoss`; als veraltet
  markiert, Nachfolger `emulateNetworkConditionsByRule`). Erst gelten lassen, wenn `packetsLost` wirklich steigt, sonst ein kleines
  UDP-Relais im Testskript. Laufzeit und Jitter ebenso nur mit Relais.
- *Nicht prüfbar:* Echounterdrückung, Audiogeräte, Funkkopfhörer, Handy, Mobilfunk. `inject.js` ersetzt `getUserMedia`; ob die Seite
  die Filter wirklich abschaltet, im Test an den übergebenen Constraints prüfen.

### K2 – Ton trimmen

- `mxl_io.rs`: Ring des Programmeingangs kürzen (`TrimState` aus `peer.rs` in ein gemeinsames Modul mit Unit-Test).
- `peer.rs`: Parameter je Sitzung (`latency_ms`, `ptime`, `dtx`); `a=ptime` per Textfunktion in die Antwort (wie `ice::rewrite_candidates`, mit Test).
- `admin.rs`: Gast bekommt `kind = "commentary"` und `latency_ms` (10–80, Standard 20); Vorgabe je Gast, nicht vom Browser wählbar.
- `mix.rs`, `hub.rs`, `encpool.rs`, `mxl_io.rs`, `peer.rs`: `FRAME` 480; **alle** in Takten gezählten Zeiten mitziehen (Haltezeit 160 ms, Absenkkurven, Stille-Nachlauf
  240 ms, Zustand 10 Hz, Reaper, feste `20_000_000` ns, `MAX_*_FRAMES`, `TrimState`-Fenster). Gilt für alle Sprechstellen.
- Prüfung: Tonschleife im selben Lauf vorher/nachher, Ziel mindestens 40 ms weniger; `late_ticks` < 5 in 60 s; CPU des Nodes mit 4 Gästen
  höchstens das 1,5-Fache (`tools/intercom-e2e/cpu.mjs`), sonst Takt 20 ms behalten und nur den Rest übernehmen; bei 2 % Verlust keine längere Lücke als 60 ms.

### K3 – Bild trimmen und einmal kodieren

- `monitor.rs`: `emit_immediately()`, `max-rate` statt Bildrate in den Caps, x264-Werte und `do-nack` nach §4. **Zuerst nur das, messen, dann** der gemeinsame Encoder.
- Gemeinsam: `video_tee → queue(1, leaky) → Wandlung → x264enc → h264parse → tee`; je Sitzung nur `queue → rtph264pay(pt) → webrtcbin`.
  Der Encoder entsteht mit dem ersten und verschwindet mit dem letzten Zuschauer. Die Fallen im Code beachten (Tee-Pad blocken, keine Profil-Caps vor
  dem Payloader, IDR nach `connected`). Eine Warteschlange, die kodierte Bilder verwirft, muss danach einen IDR anfordern.
- `MAX_VIEWERS` darf danach höher sein (Standard 8), Grenze ist die Leitung.
- Prüfung: Bildlaufzeit mindestens 40 ms kürzer; 3 Zuschauer kosten höchstens das 1,3-Fache an Node-CPU gegenüber einem; Abmelden eines Zuschauers stört
  die anderen nicht; neuer Zuschauer sieht binnen 1 s ein Bild; nach 60 s ohne Zuschauer kein Encoder-Thread; Quellwechsel (IS-05) läuft weiter.

### K4 – Platz in einem Schritt anlegen, Zugang absichern

- Intercom-Admin (`ui/modules/intercom/intercom-admin.ts`): „Kommentarplatz anlegen“ ruft `guest.create` mit `"audio": true, "kind": "commentary"` (Kanal mit IFB
  wie `create_event_return`), holt am gewählten Gateway eine Einladung und zeigt **einen** Link samt QR. Widerruf beendet beides sofort. Kanäle für Regie und Mitkommentatoren wählbar.
- Gateway: Befunde 2, 3, 4 aus §6 (`invite.rs`: optional `expires_at_ms`, alte Dateien gelten weiter). Intercom: Befund 5.
- `CONTRACT-INTERCOM.md`: optionales Feld `kind`; Dienste ohne es bleiben gültig (`serviceconformance`).
- Prüfung: abgelaufenes und widerrufenes Token je 401, laufende Sitzung endet; fremdes Token kann eine Sitzung nicht löschen (404); Gast erhält keine Teilnehmerliste und
  ein von Hand gesendetes `call` bewirkt nichts (Unit-Tests und E2E).

### K5 – Einmessen und Ausgleich

- Seite: „Einmessen“ (nur vor der Sendung, vom Bediener freigegeben): Node schleift das Mikrofon des Platzes kurz auf dessen Rückweg, die Seite sendet Prüftöne und
  misst die Tonschleife; Bildlaufzeit über `/clock` und einen Zeitstempel-Streifen, den das Gateway nur im Messbetrieb einblendet (`tsstrip::draw_luma8`).
- Aus einer Schleife folgen die Einzelrichtungen nicht sicher; Tonlaufzeit zurück = halbe Schleife ist eine Näherung und so zu beschriften.
- Anzeige im Panel: Vorschlag für D in ms und Bildern; „Übernehmen“ setzt `omp-avdelay`. Kein Nachregeln auf Sendung.
- Prüfung: `omp-source` mit Marker, Seite antwortet automatisch auf jedes weiße Bild mit einem Ton; in der Endmischung liegt der Ton nach Übernahme höchstens
  ±1 Bild neben dem Bild (`through_latency_probe`), vorher um D daneben.

### K6 – Internet

- Gateway: Portbereich (Befund 1). Beide Nodes: TURN über `add-turn-server`, an den Browser als `iceServers` (bei WHEP im `Link`-Header, `rel="ice-server"`),
  Zugangsdaten mit Ablauf aus einem Geheimnis im Orchestrator. ICE-TCP nur bei Bedarf einschalten (`ice.rs` schaltet es bei festem Port ab und streicht TCP-Kandidaten).
- Anleitung und Preflight für ein vertrauenswürdiges Zertifikat; Warnung in der Bedienoberfläche bei selbst signiertem.
- Prüfung auf der VM: zwei Zuschauer gleichzeitig bei festem Bereich; mit lokalem TURN-Server (noch nicht installiert) und `iceTransportPolicy: "relay"` fließen Ton und Bild. **Offen
  bis zum echten Test:** Heimanschluss, Mobilfunk, Handy, Kopfhörer.

### K7 – nur bei Bedarf

WHIP `/whip/<platz>` für fremde Sender, Lippensynchronität für Präsentatoren im Bild, Mithören über WebAudio, Profil B.

## 8. Spätere Profile (keine Zusagen, Richtwerte geschätzt)

| Profil | Einsatz | Weg |
|---|---|---|
| B | Veranstaltungsort, eigener Rechner, gute Leitung | eigener Client ohne Browserpuffer, Opus 2,5–5 ms oder PCM, Hardware-Encoder |
| C | Standort mit eigener Glasfaser | vorhandenes 2110-/AES67-Gateway, JPEG XS über RTP (RFC 9134); PTP nötig |

SRT und RIST arbeiten mit einem Puffer vom Mehrfachen der Umlaufzeit; für Zuspielungen gut, für den Gesprächsweg ungeeignet.

## 9. Normen (nachgeprüft 2026-12-27)

| Norm | Stand und was hier zählt |
|---|---|
| RFC 9725 (WHIP) | `POST` → `201` + `Location`, `DELETE`, Bearer; Endpunkt antwortet `recvonly`; nur Ton ist zulässig; STUN/TURN per `Link` |
| draft-ietf-wish-whep-05 (WHEP) | **noch kein RFC**: Internet-Draft vom Oktober 2026, beim IESG eingereicht, Überarbeitung verlangt. Version nennen, Änderungen möglich |
| RFC 7587 (Opus in RTP) | `ptime`, `maxptime`, `usedtx`, `useinbandfec` sind Wünsche des **Empfängers**; `usedtx` und `useinbandfec` sind ohne Angabe 0 |
| RFC 6716 (Opus) | Rahmen 2,5–60 ms; FEC steckt in einem späteren Paket |
| RFC 7675 (Consent) | WHIP verlangt es zur Erkennung abgerissener Sitzungen |
| `jitterBufferTarget` | W3C-Erweiterung zu WebRTC, 0–4000 ms, nur Zielwunsch; `playoutDelayHint` ist der ältere Name in Chromium |
| EBU Tech 3326 Rev. 4 (2014) | Opus nur **optional** (§3.3.3), für Zweiwegverbindungen ist SIP Pflicht. Der Browser-Weg ist damit **nicht** konform; relevant erst bei Kopplung mit fremden Audiocodecs |

Nicht im Normtext nachgeprüft: RFC 9134 (nur in §8 genannt).
