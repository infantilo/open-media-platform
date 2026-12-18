# PTP-Simulator (Entwicklungswerkzeug)

Spielt einen PTPv2-Grandmaster (IEEE 1588-2008, UDP/IPv4, Multicast 224.0.1.129, Ports 319/320) nach und speist nach
Zeitplan Fehler ein. Dazu eine Gegenstelle mit der **GStreamer-PtpClock** (dieselbe Uhr wie in den OMP-Nodes).
Läuft **ohne root** in einem eigenen Netzwerk-Namespace (`unshare -rn`, nur Loopback): kein Einfluss auf das Netz oder
laufende Nodes. Voraussetzung: Python 3 mit `gi` (GstNet) und GStreamers `gst-ptp-helper` (sind auf dem Entwicklungsrechner da).

```sh
tools/ptp-sim/run.sh "<Szenario>" [Sekunden]
tools/ptp-sim/run.sh "8:step=5ms;20:silence=6;32:gm=00aabbccddeeff01;32:step=-2ms" 45
```

Aktionen (`<Sekunde>:<Aktion>`, mit `;` getrennt): `step` (Zeitsprung), `drift` (ppm), `jitter`, `loss` (0..1), `gm` (andere
clockIdentity), `class`, `prio1`, `domain`, `silence` (Sekunden), `stop`. Einzelheiten: `python3 tools/ptp-sim/ptp_sim.py --help`.

Einzeln (z. B. um einen eigenen Prüfling im selben Namespace zu starten):
`unshare -rn sh -c 'ip link set lo up; ip link set lo multicast on; ip route add 224.0.0.0/4 dev lo; python3 ptp_sim.py & <Prüfling>'`.

## Was es belegt – und was nicht

- Belegt (2026-12-18, Loopback): Die PtpClock synchronisiert auf den Simulator; ein Zeitsprung von 5 ms kommt innerhalb einer
  Sekunde im Slave an; ein Grandmaster-Wechsel mit −2 ms Sprung wird nachgezogen.
- Beobachtung: Schweigt der Master (oder wechselt er die Domain), bleibt `is_synced()` der PtpClock wahr (die Uhr läuft im
  Holdover weiter). Die Überwachung in den Gateways (`ptpmon.rs`) stützt sich deshalb zusätzlich auf die Frische der Messungen:
  nach 10 s ohne Messung gilt der Master als weg (`ptp.state` = „PTP-Master meldet sich nicht mehr“), nach weiteren 5 s kommt
  der Alarm. Mit dem Simulator bestätigt (Schweigen 18 s, falsche Domain 20 s, jeweils Wiederkehr erkannt).
- Gateway-Lauf im Namespace: `OMP_PTP_DOMAIN=0 OMP_MXL_DOMAIN=<tmp> omp-2110-gateway` (die Registrierung am Orchestrator schlägt
  dort fehl, die Node-API unter `localhost:9400` antwortet trotzdem; `libmxl` über `deploy/dev/mxl.env` im Pfad).
  Geprüft: Zeitsprung (`ptp.discontinuityNs`), Grandmaster-Wechsel (`ptp.gmid`, Zustand „hat gewechselt“), Master-Schweigen.
- RTP-Zeitstempel (`rtp-ts-test.sh`, 2026-12-18): `omp-source` → `omp-2110-gateway` (Ausgang) → RTP-Mitschnitt im Namespace, Master =
  Simulator, eine kleine Ersatz-Registry (`fake_registry.py`) statt des Orchestrators. Die Differenz „RTP-Zeitstempel − PTP-Zeit“
  bleibt stabil bei etwa −1…−4 ms (Pipeline-Laufzeit). Ein Master-Sprung von 20 ms verschiebt sie innerhalb von 2 s auf etwa
  +18 ms (kurzes Überschwingen auf ~27 ms beim Nachführen): Die Zeitstempel sind wirklich an die PTP-Zeit gebunden (ST 2059-1).
  Aufruf: `. deploy/dev/mxl.env; tools/ptp-sim/rtp-ts-test.sh "26:step=20ms" 24` (Auflösung klein halten: `W=480 H=270`; bei
  1080p überlastet die Loopback-Strecke den Rechner und die Zeitstempel laufen der Uhr hinterher).
- Nicht geprüft: die Alarme selbst im Orchestrator (nur Einheitentest), der Eingang (`ingest.labelSource=rtp`), die Genauigkeit.
- **Nicht** belegt: Genauigkeit. Die Zeitstempel entstehen per Software beim Senden (Abweichung ±100…200 µs auf Loopback), es
  gibt keine Hardware-Zeitstempel. Aussagen zu den Grenzen von ST 2059 sind damit nicht möglich.

## Stufe 2: zwei Rechner (Namespaces) mit echtem ptp4l

`two-hosts/two-hosts.sh <bin-Verzeichnis> <Ausgabe>` startet zwei Netz-Namespaces über `veth` (ohne root, `unshare -rn`), in beiden
`ptp4l` (linuxptp 3.1.1, Software-Zeitstempel; A `priority1 100`, B `200`) und nimmt danach `pmc`-Ausgaben beider Seiten auf.
Ergebnis (2026-12-18): BMCA wählt A als Grandmaster, B geht über UNCALIBRATED (~30 s) nach SLAVE, Offset wenige hundert ns bis µs,
Pfadlaufzeit ~3 µs (Software-Zeitstempel, also keine Aussage über Hardware). Die echten `pmc`-Ausgaben liegen als Testdaten in
`host-agent/internal/telemetry/testdata/` und werden vom Parser des Host-Agenten (`TestParsePMCRealOutput`) gelesen: Master und
SLAVE gelten als synchron, UNCALIBRATED nicht. Nicht geprüft: der Host-Agent selbst gegen den Dienst, die Spalte „Takt“ im
Orchestrator.

Failover (`FAILOVER=1 two-hosts.sh …`, 2026-12-18): Wird Master A beendet, übernimmt B nach dem Announce-Timeout (unter 25 s) selbst
die Grandmaster-Rolle (Port MASTER, `stepsRemoved 0`, **neue** Grandmaster-ID). Für die Gateways heißt das: Die Uhr springt auf
die ID von B, der Alarm „Grandmaster gewechselt“ ist die richtige Meldung. Aufnahme: `testdata/pmc-failover-master.txt`.
