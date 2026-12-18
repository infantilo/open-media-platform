#!/usr/bin/env python3
"""Gegenstelle zum Simulator: eine GStreamer-PtpClock (dieselbe Uhr wie in den OMP-Nodes) folgt dem Master und meldet jede
Sekunde Synchronzustand und Abweichung gegen die erwartete Master-Zeit (Systemuhr + 37 s TAI). Zeigt, ob Sprünge, Drift
und Master-Wechsel im Slave ankommen. Aufruf: ptp_check.py [Sekunden] [Domain]   (Schnittstelle lo)"""
import sys, time
import gi
gi.require_version("Gst", "1.0"); gi.require_version("GstNet", "1.0")
from gi.repository import Gst, GstNet

Gst.init(None)
secs = float(sys.argv[1]) if len(sys.argv) > 1 else 30
domain = int(sys.argv[2]) if len(sys.argv) > 2 else 0
GstNet.ptp_init(0x0000000000000001, ["lo"])
clock = GstNet.PtpClock.new("ptp-check", domain)
print(f"[check] warte auf Synchronisation (Domain {domain}) …", flush=True)
ok = clock.wait_for_sync(10 * Gst.SECOND)
print(f"[check] synchron nach Wartezeit: {ok}", flush=True)
t0 = time.monotonic()
while time.monotonic() - t0 < secs:
    expected = time.time_ns() + 37 * 10**9
    t = clock.get_time()
    synced = clock.is_synced() if hasattr(clock, "is_synced") else None
    print(f"[check] {time.monotonic()-t0:5.1f}s synced={synced} abweichung={(t - expected)/1e3:10.1f} µs", flush=True)
    time.sleep(1)
