#!/usr/bin/env python3
"""Live-Prüfung Kapitel 109 Stufe D: (1) D1 — führt der Standby einen geplanten Schnitt im SELBEN Bild aus wie der Primär?
(Messung über den Parameter takeAtLog der beiden Mischer: Rasterindex des Bildes, auf dem der Wechsel am Compositor liegt.)
(2) D3 — löst der Divergenz-Monitor bei verschiedenen Bildern wirklich Alarm aus und hebt ihn wieder auf? (Alarm-Ereignisse über
den Ereignisstrom /api/v1/events.) Rollen: src (omp-source, Testbild; der Mischer wechselt zwischen ihm und Schwarz), p (Mischer), s (Live-Standby), sel (omp-failover).
Nur Standardbibliothek. Der Workflow wird am Ende gestoppt und gelöscht."""
import argparse, json, os, tempfile, threading, time, urllib.request

ap = argparse.ArgumentParser()
ap.add_argument("--base", default="http://localhost:8000")
ap.add_argument("--user", default="admin")
ap.add_argument("--password", default="adminpass123")
ap.add_argument("--cuts", type=int, default=12)
args = ap.parse_args()


def call(method, url, body=None, token=None):
    req = urllib.request.Request(url, method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json", **({"Authorization": f"Bearer {token}"} if token else {})})
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            d = r.read()
            return json.loads(d) if d else None
    except urllib.error.HTTPError as e:
        raise RuntimeError(f"{method} {url}: {e.code} {e.read().decode('utf-8', 'replace')[:300]}")


tok = call("POST", f"{args.base}/api/v1/auth/login", {"username": args.user, "password": args.password})["token"]
api = lambda m, p, b=None: call(m, f"{args.base}{p}", b, tok)


def wait(fn, what, timeout=60):
    end = time.time() + timeout
    while time.time() < end:
        try:
            v = fn()
        except Exception:
            v = None
        if v:
            return v
        time.sleep(0.3)
    raise RuntimeError(f"Zeitüberschreitung: {what}")


fmt = "480p25"
definition = {
    "roles": [
        {"name": "src", "nodeType": "omp-source", "format": fmt},
        {"name": "p", "nodeType": "omp-video-mixer-me", "format": fmt},
        {"name": "s", "nodeType": "omp-video-mixer-me", "standbyFor": "p", "standbyLive": True, "format": fmt},
        {"name": "sel", "nodeType": "omp-failover", "env": {"OMP_FAILOVER_VIDEO": "1", "OMP_FAILOVER_WIDTH": "848", "OMP_FAILOVER_HEIGHT": "480",
                                                              "OMP_FAILOVER_FPS": "25", "OMP_FAILOVER_PROFILE": "redundancy"}},
    ],
    "connections": [
        {"fromRole": "src", "toRole": "p"},
        {"fromRole": "p", "fromSender": "PGM", "toRole": "sel", "toReceiver": "Hauptsignal Bild"},
        {"fromRole": "s", "fromSender": "PGM", "toRole": "sel", "toReceiver": "Notquelle 1 Bild"},
    ],
}
alarms = []
stop_sse = threading.Event()


def sse():
    req = urllib.request.Request(f"{args.base}/api/v1/events", headers={"Authorization": f"Bearer {tok}", "Accept": "text/event-stream"})
    try:
        with urllib.request.urlopen(req, timeout=300) as r:
            for raw in r:
                if stop_sse.is_set():
                    return
                line = raw.decode("utf-8", "replace").strip()
                if line.startswith("data:") and "Redundanz" in line:
                    alarms.append((time.time(), line[5:].strip()))
    except Exception:
        pass


threading.Thread(target=sse, daemon=True).start()
wf = api("POST", "/api/v1/workflows", {"name": "FO Live-Test 109 D", "definition": definition})
wid = wf["id"]
ok = True
try:
    api("POST", f"/api/v1/workflows/{wid}/start")
    wf = wait(lambda: (lambda w: w if w["status"] == "started" else None)(api("GET", f"/api/v1/workflows/{wid}")), "Workflow gestartet", 120)
    rt = wf["runtime"]
    nodes = {n["id"]: n for n in api("GET", "/api/v1/nodes")}
    node = lambda r: nodes[rt[r]["nodeId"]]
    param = lambda n, name: api("GET", f"/api/v1/nodes/{n['id']}/params/{name}").get("value")
    method = lambda n, m, b: api("POST", f"/api/v1/nodes/{n['id']}/methods/{m}", b)
    v1 = next(x for x in node("src")["senders"] if x["format"].endswith("video"))
    v2 = {"id": ""}  # leere Sender-ID = Schwarz am Mischer
    method(node("p"), "crosspoint.take", {"senderId": v1["id"]})
    time.sleep(6)
    print("Start ok; Divergenz-Ausgangslage:", json.loads(param(node("sel"), "divergence"))["state"])

    # ---- D1: abwechselnd Testbild/Schwarz am Primär nehmen (wird mit gemeinsamem takeAt gespiegelt); danach Rasterindizes vergleichen
    for i in range(args.cuts):
        method(node("p"), "crosspoint.take", {"senderId": (v2 if i % 2 == 0 else v1)["id"]})
        time.sleep(1.5)
    time.sleep(1)
    rd = lambda r: json.loads(param(node(r), "takeAtLog"))
    P, S = rd("p"), rd("s")
    cold, P, S = (P[0], S[0]), P[1:], S[1:]
    print(f"D1   (der erste Take nach dem Start, auf noch kalten Zweigen, getrennt: Rasterindex Standby − Primär = {cold[1]['frameIndex'] - cold[0]['frameIndex']})")
    print(f"D1   Wechsel mit takeAt protokolliert: Primär {len(P)}, Standby {len(S)} (erwartet je {args.cuts})")
    n_same_at = sum(1 for a, b in zip(P, S) if a['at'] == b['at'])
    offs = [b['frameIndex'] - a['frameIndex'] for a, b in zip(P, S)]
    print(f"D1   gleiches takeAt: {n_same_at}/{min(len(P), len(S))}; Rasterindex Standby − Primär je Schnitt: {offs}")
    d1 = len(P) == len(S) == args.cuts and n_same_at == len(P) and all(o == 0 for o in offs)
    print("D1   ERGEBNIS:", "BELEGT — alle Schnitte im selben Bild" if d1 else "NICHT BELEGT")
    ok &= d1

    # ---- D3: Standby bekommt NUR einen Befehl (nicht gespiegelt) -> anderes Bild -> Alarm; danach zurück -> Aufhebung
    method(node("p"), "crosspoint.take", {"senderId": v1["id"]})
    time.sleep(4)
    st0 = json.loads(param(node("sel"), "divergence"))
    print("D3   vor dem Eingriff:", st0["state"], "windowDiverged", st0["windowDiverged"])
    alarms.clear()
    t0 = time.time()
    method(node("s"), "crosspoint.take", {"senderId": v2["id"]})  # direkt am Standby: wird nicht gespiegelt
    t_div = None
    while time.time() - t0 < 15:
        if json.loads(param(node("sel"), "divergence"))["state"] == "diverged":
            t_div = time.time() - t0
            break
        time.sleep(0.2)
    st1 = json.loads(param(node("sel"), "divergence"))
    print(f"D3   Zustand 'diverged' nach {t_div and round(t_div, 2)} s; maxDiff {st1['maxDiff']} (Schwelle {st1['threshold']})")
    time.sleep(1)
    got_raise = any('"divergence"' in a[1] or 'divergence"' in a[1] for a in alarms)
    t1 = time.time()
    method(node("s"), "crosspoint.take", {"senderId": v1["id"]})
    t_ok = None
    while time.time() - t1 < 20:
        if json.loads(param(node("sel"), "divergence"))["state"] == "ok":
            t_ok = time.time() - t1
            break
        time.sleep(0.2)
    time.sleep(1)
    print(f"D3   zurück auf 'ok' nach {t_ok and round(t_ok, 2)} s")
    raised = [a for a in alarms if "nicht mehr dasselbe Bild" in a[1] and "node-alert" in a[1]]
    cleared = [a for a in alarms if "stimmen wieder" in a[1]]
    print(f"D3   Ereignisse: Alarm gemeldet {len(raised)}x ({[round(a[0] - t0, 2) for a in raised]} s nach Eingriff), Aufhebung {len(cleared)}x ({[round(a[0] - t1, 2) for a in cleared]} s nach Rückstellung)")
    d3 = t_div is not None and t_ok is not None and len(raised) >= 1 and len(cleared) >= 1
    print("D3   ERGEBNIS:", "BELEGT — Alarm ausgelöst und aufgehoben" if d3 else "NICHT BELEGT")
    ok &= d3
finally:
    stop_sse.set()
    try:
        api("POST", f"/api/v1/workflows/{wid}/stop")
        wait(lambda: api("GET", f"/api/v1/workflows/{wid}")["status"] == "stopped", "Workflow gestoppt", 60)
        time.sleep(1)
        api("DELETE", f"/api/v1/workflows/{wid}")
    except Exception as e:
        print("Aufräumen:", e)
raise SystemExit(0 if ok else 1)
