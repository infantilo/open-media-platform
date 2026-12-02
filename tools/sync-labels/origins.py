#!/usr/bin/env python3
"""Woher stammen die Zeitetiketten je Node-Ausgang? (ENTWURF-SYNCHRONISATION S1, Bild/Ton/Daten)

Startet je Kandidat ein Testbild (mit Testton) und den Kandidaten, verbindet passende Ein- und Ausgänge und liest die
vom Schreiber festgehaltene Herkunft aus `GET /api/v1/admin/mxl/flows` (`origin` übernommen, `pts` eigener Takt,
`clock` Uhr). Startet und löscht nur eigene Instanzen.

    python3 -I tools/sync-labels/origins.py [Node-Typ ...]
"""
import json, os, sys, time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import measure as m

CANDIDATES = ["omp-normalizer", "omp-scaler", "omp-switcher", "omp-video-mixer-me", "omp-audio-mixer", "omp-audio-delay",
              "omp-audio-matrix", "omp-audio-split", "omp-avdelay", "omp-playout-buffer", "omp-multiviewer-custom",
              "omp-ograf", "omp-failover"]
KIND = lambda item: item.get("format", "").rsplit(":", 1)[-1]


def origins(node_type):
    made = []
    try:
        src_i, _, src = m.start("omp-source", "sync-quelle")
        made.append(src_i)
        i, node, reg = m.start(node_type, "sync-pruefling")
        made.append(i)
        time.sleep(3)
        reg = next(n for n in m.api("GET", "/nodes") if n["id"] == node["id"])
        senders = {KIND(s): s for s in src["senders"]}
        connected = []
        for r in reg.get("receivers") or []:
            kind = KIND(r)
            if kind in senders and kind not in connected:
                m.api("POST", "/graph/edges", {"from": senders[kind]["id"], "to": r["id"]})
                connected.append(kind)
        if node_type == "omp-switcher" and "video" in senders:
            time.sleep(2)
            m.api("POST", f"/nodes/{node['id']}/methods/select", {"senderId": senders["video"]["id"]})
        if node_type == "omp-video-mixer-me" and "video" in senders:
            time.sleep(2)
            m.api("POST", f"/nodes/{node['id']}/methods/crosspoint.take", {"senderId": senders["video"]["id"]})
        time.sleep(9)
        reg = next(n for n in m.api("GET", "/nodes") if n["id"] == node["id"])
        listing = m.api("GET", "/admin/mxl/flows")
        flows = {f["id"]: f for f in (listing.get("flows") if isinstance(listing, dict) else listing) or []}
        out = []
        for s in reg.get("senders") or []:
            f = flows.get(s.get("flow_id"))
            out.append(f"{KIND(s)}={'kein Flow' if f is None else f.get('timeOrigin') or 'unbekannt'}")
        return {"verbunden": connected, "ausgaenge": sorted(out)}
    finally:
        for i in reversed(made):
            m.api("DELETE", f"/instances/{i}")
        time.sleep(3)


if __name__ == "__main__":
    m.TOKEN = m.api("POST", "/auth/login", {"username": os.environ.get("OMP_USER", "admin"), "password": os.environ.get("OMP_PASSWORD", "adminpass123")})["token"]
    for c in sys.argv[1:] or CANDIDATES:
        try:
            print(c, json.dumps(origins(c), ensure_ascii=False), flush=True)
        except Exception as e:
            print(c, "FEHLER", repr(e), flush=True)
