# Entwurf: Kommentatoren-Gateway (WHIP/WHEP für Sprechstellen im Browser)

Status: Entwurf. Schritt 1 ist gebaut (siehe unten), der Rest nicht.

## Ziel

Eine Sprechstelle im Browser (Kommentator) verbindet sich direkt per WebRTC mit OMP: Sie sieht und hört das Programm (WHEP),
sendet Mikrofon und optional Kamera (WHIP) und nutzt den Intercom. Die Gegenseite ist `omp-webrtc-gateway` zusammen mit
`omp-intercom`. Sprechstellen, die dem WHIP/WHEP-Ablauf folgen (RFC 9725, WHEP-Entwurf der IETF), laufen dann ohne Anpassung.

## Ablauf der Sprechstelle

- Ein-/Ausgang: `POST` mit `application/sdp` (vollständiges Offer, ohne Trickle), Antwort `201` mit SDP-Answer und `Location`.
- Ende: `DELETE <Location>`; Sitzungen müssen zusätzlich selbst auslaufen (ICE-Consent).
- Token als `Authorization: Bearer …`, keine Zugangsdaten in der URL.
- CORS mit `Authorization` im `Allow-Headers` und `Location` im `Expose-Headers`; die Seite läuft unter https, das Gateway muss
  ebenfalls https mit vertrauenswürdigem Zertifikat sprechen (kein Mixed Content).
- WHEP: zwei `recvonly`-Transceiver (Video, dann Audio); das PGM nur als Bild (eine Video-m-Line).
- Medien zur Sprechstelle: H.264 ohne B-Frames, IDR kurz nach PLI/FIR, Opus 48 kHz mit FEC. Von der Sprechstelle: Opus (mono),
  optional VP8/H.264-Kamera.
- WHIP je Kommentatorplatz: ein neuer POST ersetzt die laufende Sitzung. Ohne Sender liefert der Rückkanal Stille.

## Ist-Stand `omp-webrtc-gateway` (Dezember 2026)

| Punkt | Stand | Schritt |
|---|---|---|
| Signalisierung (SDP, 201, Nicht-Trickle) | vorhanden | – |
| Token | `?token=` und jetzt auch `Authorization: Bearer` | 1 (gebaut) |
| `Location`-Header, `Expose-Headers`, `Allow-Headers: Authorization` | gebaut (im SDK) | 1 (gebaut) |
| `GET /health` | gebaut, ohne Anmeldung | 1 (gebaut) |
| PGM nur als Bild | Offer-gesteuert (je m-Line), zu prüfen | 1b |
| Mehrere WHEP-Zuschauer gleichzeitig | gebaut: Sitzungen mit Nummer (`Location: /whep/<id>`, `DELETE /whep/<id>`), höchstens `OMP_WEBRTC_GATEWAY_MAX_VIEWERS` (Standard 4), `503` darüber; **je Zuschauer ein eigener x264-Encoder** (nur Unit-Tests, kein Live-Lauf). Offen: einmal kodieren, an alle verteilen | 2 (gebaut, ohne gemeinsamen Encoder) |
| WHIP je Kommentatorplatz | nein: eine Kamera je Node, ein Endpunkt | 3 |
| Nur-Audio-WHIP (kein Video) | nein: das Offer muss H.264 und Opus enthalten | 3 |
| Programm minus Kommentator je Sprecher | nein | 4 |
| ICE über TCP (Port 443), öffentliche Kandidaten | nein (`ice-tcp` aus) | 5 |

## Zielbild für Schritt 3 und 4

```
Sprechstelle ──WHIP (Opus)──► Gateway ──MXL-Audiofluss je Platz──► omp-intercom (Teilnehmer, Mix-minus)
Sprechstelle ◄─WHEP (Opus+H.264)── Gateway ◄─MXL── omp-intercom (Programm minus eigener Ton, IFB)
```

- Das Gateway mischt nicht selbst. Der Mix-minus kommt aus `omp-intercom`, der ihn ohnehin pro Teilnehmer rechnet (Programm als
  Teilnehmer mit `is_program`, IFB-Absenkung beim Sprechen).
- Ein Platz ist eine Einladung (Token) mit Platznummer; Endpunkte `/whip/<platz>` und `/whep/<platz>` plus `/whep/pgm`.
- Je Platz höchstens eine WHIP-Sitzung (Ersetzen bei neuem POST), beliebig viele WHEP-Zuschauer; ein Encoder, Verteilen über `tee`.

## Messung und Ziele

Gesucht: Weg MXL → Sprechstelle höchstens etwa 100 ms (ohne Netz), Rückweg zurück nach MXL höchstens etwa 80 ms mit
Jitterpuffer. Messverfahren wie beim Handy-Gateway (Testton, Schleife, Uhr im Bild). Unter Last auf dem Zielrechner nachmessen,
ohne Hardware-PTP nur als Näherung.

## Offene Fragen

- Eigener Node für Kommentatorplätze oder Betriebsart des Gateways (`OMP_WEBRTC_GATEWAY_DIRECTION=commentary`)?
- Einladungen: je Platz und Sendung, mit Ablaufzeit; Verwaltung im Orchestrator oder im Intercom-Admin?
- Betrieb hinter https: Zertifikat und Reverse-Proxy (Port 443, ICE-TCP) – wer terminiert TLS?
- Kamera der Sprechstelle: nach MXL als Video oder verwerfen?
