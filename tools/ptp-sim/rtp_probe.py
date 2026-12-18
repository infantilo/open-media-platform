#!/usr/bin/env python3
"""Hört den RTP-Videostrom des 2110-Gateways (Ausgang) ab und vergleicht jeden RTP-Zeitstempel mit der erwarteten PTP-Zeit
(Systemuhr + 37 s TAI, 90 kHz, modulo 2^32 nach ST 2059-1). Meldet je Sekunde den Mittelwert der Differenz in ms.
Die Differenz enthält die Laufzeit der Pipeline (Bild → Paket), sie ist also nicht null, sondern soll **stabil** sein; ein Zeitsprung
des Masters (Simulator `step=`) zeigt sich als Sprung derselben Größe, wenn die Zeitstempel wirklich an die PTP-Zeit gebunden sind.
Aufruf: rtp_probe.py [Sekunden] [Gruppe] [Port]"""
import socket, struct, sys, time

secs = float(sys.argv[1]) if len(sys.argv) > 1 else 30
group = sys.argv[2] if len(sys.argv) > 2 else "239.1.1.1"
port = int(sys.argv[3]) if len(sys.argv) > 3 else 6000
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("", port))
s.setsockopt(socket.IPPROTO_IP, socket.IP_ADD_MEMBERSHIP, socket.inet_aton(group) + socket.inet_aton("127.0.0.1"))
s.settimeout(1.0)
t0 = time.monotonic(); last = t0; acc = []; seen = set(); n = 0
while time.monotonic() - t0 < secs:
    try:
        d = s.recv(2048)
    except socket.timeout:
        print(f"[probe] {time.monotonic()-t0:5.1f}s keine Pakete", flush=True)
        continue
    if len(d) < 12 or d[0] >> 6 != 2:
        continue
    ts = struct.unpack(">I", d[4:8])[0]
    n += 1
    if ts in seen:   # ein Bild = viele Pakete mit demselben Zeitstempel
        continue
    seen.add(ts)
    exp = ((time.time_ns() + 37 * 10**9) * 90000 // 10**9) & 0xFFFFFFFF
    diff = ((ts - exp + 2**31) & 0xFFFFFFFF) - 2**31
    acc.append(diff / 90.0)
    if time.monotonic() - last >= 1.0:
        print(f"[probe] {time.monotonic()-t0:5.1f}s Bilder={len(acc):2d} Differenz Ø {sum(acc)/len(acc):9.2f} ms (min {min(acc):8.2f}, max {max(acc):8.2f}) Pakete={n}", flush=True)
        acc = []; last = time.monotonic(); seen = set(list(seen)[-4:])
