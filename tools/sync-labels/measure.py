#!/usr/bin/env python3
"""Welche Nodes reichen die Ursprungszeit (MXL-Grain-Index) weiter? (ENTWURF-SYNCHRONISATION S1)

Aufbau je Kandidat: Testbild -> zwei Scaler -> Kandidat. Durchgereichte Ursprungszeit sammelt Rückstand an:
`Kopfindex - Index(letzter Schreibzeitpunkt)` eines Ausgangs-Flows ist dann negativ (Alter des Inhalts in Bildern).
Wer neu nach der Uhr etikettiert, liegt bei etwa 0. Startet und löscht nur eigene Instanzen.
Mit SYNC_D>0 schreibt der zweite Scaler zusätzlich in die Zukunft (heutiges setOutputDelay).

Aufruf (Orchestrator läuft, MXL-Umgebung wie dort):
    python3 -I tools/sync-labels/measure.py [Kandidat ...]
Umgebung: OMP_URL, OMP_USER, OMP_PASSWORD, OMP_MXL_DOMAIN, MXL_INFO_BIN, LD_LIBRARY_PATH
"""
import json, os, re, subprocess, sys, time, urllib.request

BASE = os.environ.get("OMP_URL", "http://localhost:8000") + "/api/v1"
DOMAIN = os.environ.get("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl")
MXL_INFO = os.environ.get("MXL_INFO_BIN", "third_party/mxl/build/Linux-GCC-Release/tools/mxl-info/mxl-info")
D, FPS = int(os.environ.get("SYNC_D", "0")), 25
CANDIDATES = ["omp-normalizer", "omp-scaler", "omp-switcher", "omp-video-mixer-me", "omp-multiviewer-custom", "omp-multiviewer"]
TOKEN = ""


def api(method, path, body=None):
    req = urllib.request.Request(BASE + path, method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json", **({"Authorization": "Bearer " + TOKEN} if TOKEN else {})})
    try:
        with urllib.request.urlopen(req, timeout=20) as r:
            raw = r.read()
            return json.loads(raw) if raw else {}
    except urllib.error.HTTPError as e:
        print(f"  {method} {path}: {e.code} {e.read()[:200]!r}")
        return None


def wait_for(what, fn, seconds=30):
    for _ in range(seconds * 2):
        v = fn()
        if v:
            return v
        time.sleep(0.5)
    raise RuntimeError("nicht erschienen: " + what)


def start(node_type, label):
    inst = api("POST", "/instances", {"type": node_type, "label": label})
    node = wait_for(label, lambda: next((n for n in api("GET", "/graph")["nodes"] if n.get("instanceId") == inst["id"]), None))
    reg = wait_for(label + " (Registry)", lambda: next((n for n in api("GET", "/nodes") if n["id"] == node["id"]), None))
    return inst["id"], node, reg


def video(items):
    return [x for x in items or [] if x.get("format", "").endswith(":video")]


def offsets(flow_id):
    """Mehrere Stichproben: Kopfindex minus Index des letzten Schreibzeitpunkts, in Bildern."""
    out = []
    for _ in range(6):
        p = subprocess.run([MXL_INFO, "-d", DOMAIN, "-f", flow_id], capture_output=True, text=True)
        head = re.search(r"Head index:\s*(\d+)", p.stdout)
        last = re.search(r"Last write time:\s*(\d+)", p.stdout)
        if head and last and int(last[1]):
            out.append(int(head[1]) - int(last[1]) * FPS // 1_000_000_000)
        time.sleep(0.7)
    return sorted(out)


def median(v):
    return v[len(v) // 2] if v else None


def measure(candidate):
    made = []
    try:
        src_i, src_n, src_r = start("omp-source", "sync-quelle")
        made.append(src_i)
        sc_i, sc_n, sc_r = start("omp-scaler", "sync-versatz")
        made.append(sc_i)
        api("POST", "/graph/edges", {"from": video(src_r["senders"])[0]["id"], "to": video(sc_r["receivers"])[0]["id"]})
        time.sleep(3)
        first = video(sc_r["senders"])[0]
        sc_i, sc_n, sc_r = start("omp-scaler", "sync-versatz-2")
        made.append(sc_i)
        api("POST", "/graph/edges", {"from": first["id"], "to": video(sc_r["receivers"])[0]["id"]})
        api("POST", f"/nodes/{sc_n['id']}/methods/setOutputDelay", {"frames": D})
        time.sleep(4)
        feed = video(sc_r["senders"])[0]
        i, node, reg = start(candidate, "sync-pruefling")
        made.append(i)
        recv = video(reg.get("receivers"))
        if recv:
            api("POST", "/graph/edges", {"from": feed["id"], "to": recv[0]["id"]})
        if candidate == "omp-switcher":
            time.sleep(3)
            api("POST", f"/nodes/{node['id']}/methods/select", {"senderId": feed["id"]})
        if candidate == "omp-video-mixer-me":
            time.sleep(3)
            api("POST", f"/nodes/{node['id']}/methods/crosspoint.take", {"senderId": feed["id"]})
        if candidate == "omp-multiviewer-custom":
            time.sleep(2)
            api_node = f"/nodes/{node['id']}/state"
            api("POST", api_node, {"state": {"canvasWidth": 640, "canvasHeight": 360, "pips": [
                {"id": "p", "senderId": feed["id"], "x": 0, "y": 0, "width": 640, "height": 360, "umd": ""}]}})
        # Ein Multiviewer-Programmausgang läuft nur, solange jemand liest; sonst bleibt er geparkt.
        time.sleep(8)
        reg = next(n for n in api("GET", "/nodes") if n["id"] == node["id"])
        src_off = median(offsets(video(src_r["senders"])[0]["flow_id"]))
        feed_off = median(offsets(feed["flow_id"]))
        results = [(s["label"], median(offsets(s["flow_id"]))) for s in video(reg.get("senders")) if s.get("flow_id")]
        return {"quelle": src_off, "eingangPruefling": feed_off, "pruefling": results}
    finally:
        for i in reversed(made):
            api("DELETE", f"/instances/{i}")
        time.sleep(3)


def main():
    global TOKEN
    TOKEN = api("POST", "/auth/login", {"username": os.environ.get("OMP_USER", "admin"), "password": os.environ.get("OMP_PASSWORD", "adminpass123")})["token"]
    for c in sys.argv[1:] or CANDIDATES:
        try:
            r = measure(c)
            print(c, json.dumps(r, ensure_ascii=False), flush=True)
        except Exception as e:  # nächsten Kandidaten trotzdem messen
            print(c, "FEHLER", repr(e), flush=True)


if __name__ == "__main__":
    main()
