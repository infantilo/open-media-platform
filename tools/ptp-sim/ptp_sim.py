#!/usr/bin/env python3
"""PTP-Simulator (IEEE 1588-2008, PTPv2 über UDP/IPv4): spielt einen Grandmaster nach und speist Fehler nach Zeitplan ein.

Zweck: Logik, Alarme und Umschaltverhalten testen (Kap. 115 PTP-Überwachung, Gateways mit PTP-Zeitbasis, Korrelation), ohne
Hardware und ohne `ptp4l`. NICHT geeignet für Genauigkeitsaussagen: Zeitstempel kommen per Software aus dem Sendeaufruf, es gibt
keine Hardware-Zeitstempel (damit auch keine Aussage zu den Jitter-Grenzen von ST 2059).

Meldungen: Announce, Sync + Follow_Up (Zwei-Schritt), Delay_Resp auf Delay_Req (Multicast 224.0.1.129, Ports 319/320).
Zeitbasis: Systemuhr + 37 s (TAI) + eingespeister Versatz/Drift.

Zeitplan (`--scenario`, Einträge durch `;` getrennt, `<Sekunde seit Start>:<Aktion>`):
  step=<Zahl>[ns|us|ms|s]   Zeitsprung der Master-Zeit (kumulativ)       drift=<ppm>   Frequenzfehler ab jetzt
  jitter=<Zahl>[ns|us|ms]   Zufallsabweichung je Zeitstempel (±)         loss=<0..1>   Anteil verlorener Sync/Announce
  gm=<hex>                  anderer Grandmaster (clockIdentity)           class=<n>     clockClass (6 = synchron, 248 = frei)
  prio1=<n>                 priority1 (BMCA)                              domain=<n>    andere Domain (Slaves verlieren den Master)
  silence=<Sekunden>        Master schweigt (Holdover beim Slave)         stop          beenden
Beispiel: --scenario "20:step=5ms;40:gm=00aabbccddeeff01;60:silence=8;80:stop"
"""
import argparse, os, random, re, socket, struct, sys, threading, time

GROUP = "224.0.1.129"
EVENT_PORT, GENERAL_PORT = 319, 320
TAI_OFFSET_NS = 37 * 10**9
SYNC, DELAY_REQ, FOLLOW_UP, DELAY_RESP, ANNOUNCE = 0x0, 0x1, 0x8, 0x9, 0xB
CONTROL = {SYNC: 0, DELAY_REQ: 1, FOLLOW_UP: 2, DELAY_RESP: 3, ANNOUNCE: 5}
UNITS = {"ns": 1, "us": 10**3, "ms": 10**6, "s": 10**9, "": 1}


def parse_ns(text):
    m = re.fullmatch(r"(-?[0-9.]+)\s*(ns|us|ms|s)?", text.strip())
    if not m:
        raise ValueError(f"Zeitangabe? {text!r}")
    return int(float(m.group(1)) * UNITS[m.group(2) or ""])


def parse_scenario(text):
    """→ sortierte Liste (Sekunde, Schlüssel, Wert)."""
    out = []
    for item in filter(None, (p.strip() for p in text.split(";"))):
        at, _, act = item.partition(":")
        key, _, val = act.partition("=")
        out.append((float(at), key.strip(), val.strip()))
    return sorted(out, key=lambda e: e[0])


def ts10(ns):
    sec, nsec = divmod(ns, 10**9)
    return struct.pack(">HII", (sec >> 32) & 0xFFFF, sec & 0xFFFFFFFF, nsec)


def header(mtype, length, domain, clock_id, port, seq, log_interval, flags=0x0200, correction=0):
    return struct.pack(">BBHBBHq4s8sHHBb", mtype, 2, length, domain, 0, flags, correction, b"\0" * 4,
                       clock_id, port, seq, CONTROL[mtype], log_interval)


class Sim:
    def __init__(self, a):
        self.domain, self.clock_id = a.domain, bytes.fromhex(a.clock_id)
        self.prio1, self.prio2, self.clock_class = a.priority1, 128, a.clock_class
        self.offset_ns, self.drift_ppm, self.jitter_ns, self.loss = 0, 0.0, 0, 0.0
        self.silence_until = 0.0
        self.t0 = time.monotonic()
        self.base = time.time_ns()
        self.seq = {SYNC: 0, ANNOUNCE: 0}
        self.verbose = a.verbose
        self.ev = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        self.gen = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        for s, port in ((self.ev, EVENT_PORT), (self.gen, GENERAL_PORT)):
            s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_LOOP, 1)
            s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_TTL, 1)
            s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_IF, socket.inet_aton(a.address))
            s.bind(("", port))
            s.setsockopt(socket.IPPROTO_IP, socket.IP_ADD_MEMBERSHIP, socket.inet_aton(GROUP) + socket.inet_aton(a.address))

    def now_ns(self):
        """Master-Zeit (TAI) mit eingespeistem Versatz und Drift."""
        el = time.monotonic() - self.t0
        return self.base + int(el * 1e9) + TAI_OFFSET_NS + self.offset_ns + int(el * self.drift_ppm * 1e3)

    def stamp(self):
        return self.now_ns() + (random.randint(-self.jitter_ns, self.jitter_ns) if self.jitter_ns else 0)

    def silent(self):
        return time.monotonic() < self.silence_until

    def lost(self):
        return self.silent() or random.random() < self.loss

    def send(self, sock, port, data):
        sock.sendto(data, (GROUP, port))

    def announce(self):
        if self.lost():
            return
        gm = self.clock_id
        body = ts10(0) + struct.pack(">hB", 37, 0) + struct.pack(">BBBHB", self.prio1, self.clock_class, 0x21, 0x4E5D, self.prio2) + gm + struct.pack(">HB", 0, 0xA0)
        # clockAccuracy 0x21 = 100 ns, Varianz 0x4E5D (Vorgabe für synchrone Master), timeSource 0xA0 = interne Oszillatoren
        flags = 0x0008 | 0x0004 | 0x0010  # PTP_TIMESCALE, UTC_OFFSET_VALID, TIME_TRACEABLE
        data = header(ANNOUNCE, 64, self.domain, self.clock_id, 1, self.seq[ANNOUNCE] & 0xFFFF, 0, flags=flags) + body
        self.seq[ANNOUNCE] += 1
        self.send(self.gen, GENERAL_PORT, data)

    def sync(self):
        if self.lost():
            self.seq[SYNC] += 1
            return
        seq = self.seq[SYNC] & 0xFFFF
        self.seq[SYNC] += 1
        t1 = self.stamp()
        self.send(self.ev, EVENT_PORT, header(SYNC, 44, self.domain, self.clock_id, 1, seq, -3) + ts10(0))
        self.send(self.gen, GENERAL_PORT, header(FOLLOW_UP, 44, self.domain, self.clock_id, 1, seq, -3, flags=0x0000) + ts10(t1))

    def serve_delay(self):
        while True:
            data, _ = self.ev.recvfrom(256)
            t2 = self.stamp()
            if len(data) < 44 or data[0] & 0x0F != DELAY_REQ or data[4] != self.domain or self.silent():
                continue
            if data[20:28] == self.clock_id:
                continue  # eigene Meldung
            resp = header(DELAY_RESP, 54, self.domain, self.clock_id, 1, struct.unpack(">H", data[30:32])[0], 0x7F, flags=0x0000)
            self.send(self.gen, GENERAL_PORT, resp + ts10(t2) + data[20:30])

    def apply(self, key, val):
        if key == "step": self.offset_ns += parse_ns(val)
        elif key == "drift": self.drift_ppm = float(val); self.base_adjust()
        elif key == "jitter": self.jitter_ns = abs(parse_ns(val))
        elif key == "loss": self.loss = float(val)
        elif key == "gm": self.clock_id = bytes.fromhex(val)
        elif key == "class": self.clock_class = int(val)
        elif key == "prio1": self.prio1 = int(val)
        elif key == "domain": self.domain = int(val)
        elif key == "silence": self.silence_until = time.monotonic() + float(val)
        elif key == "stop": os._exit(0)
        else: raise ValueError(f"unbekannte Aktion {key!r}")
        print(f"[ptp-sim] {time.monotonic() - self.t0:6.1f}s {key}={val}", flush=True)

    def base_adjust(self):
        pass

    def run(self, scenario):
        threading.Thread(target=self.serve_delay, daemon=True).start()
        pending = list(scenario)
        next_sync = next_ann = time.monotonic()
        print(f"[ptp-sim] Master {self.clock_id.hex()} Domain {self.domain} Klasse {self.clock_class}", flush=True)
        while True:
            now = time.monotonic()
            while pending and now - self.t0 >= pending[0][0]:
                _, k, v = pending.pop(0)
                self.apply(k, v)
            if now >= next_ann:
                self.announce(); next_ann += 1.0
            if now >= next_sync:
                self.sync(); next_sync += 0.125
            time.sleep(max(0.0, min(next_ann, next_sync) - time.monotonic()))


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--address", default="127.0.0.1", help="Adresse der Schnittstelle für Multicast (Vorgabe: Loopback)")
    p.add_argument("--domain", type=int, default=0)
    p.add_argument("--clock-id", default="00163efffe000001", help="clockIdentity des Masters (16 Hex-Zeichen)")
    p.add_argument("--clock-class", type=int, default=6)
    p.add_argument("--priority1", type=int, default=128)
    p.add_argument("--scenario", default="", help="Zeitplan, s. oben")
    p.add_argument("--verbose", action="store_true")
    a = p.parse_args()
    Sim(a).run(parse_scenario(a.scenario))


if __name__ == "__main__":
    main()
