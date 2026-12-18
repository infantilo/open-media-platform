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
- Beobachtung: Schweigt der Master 6 s lang, bleibt `is_synced()` der PtpClock wahr (die Uhr läuft im Holdover weiter). Ein
  Alarm „Master weg“ darf sich deshalb nicht allein auf `is_synced()` stützen.
- **Nicht** belegt: Genauigkeit. Die Zeitstempel entstehen per Software beim Senden (Abweichung ±100…200 µs auf Loopback), es
  gibt keine Hardware-Zeitstempel. Aussagen zu den Grenzen von ST 2059 sind damit nicht möglich.
