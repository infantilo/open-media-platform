#!/usr/bin/env python3
"""Störungsübungen: stellt mit eigenen Testinstanzen Störungen her und prüft, ob „Warum?“ und der Störungsfall sie richtig
benennen. Legt nur Instanzen mit dem Vorsatz „ZZ Drill“ an und räumt sie ab; fremde Instanzen bleiben unberührt.

    OMP_USER=admin OMP_PASSWORD=… python3 deploy/dev/fault-drill.py
"""
import json, os, signal, sys, time, urllib.request

BASE = os.environ.get("OMP_URL", "http://localhost:8000") + "/api/v1"
TOKEN = ""
made = []


def req(method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    r = urllib.request.Request(BASE + path, data=data, method=method, headers={"Authorization": "Bearer " + TOKEN, "Content-Type": "application/json"})
    with urllib.request.urlopen(r, timeout=60) as resp:
        raw = resp.read()
    return json.loads(raw) if raw[:1] in (b"{", b"[") else raw


def start(kind, label, options=None):
    body = {"type": kind, "label": "ZZ Drill " + label}
    if options:
        body["options"] = options
    i = req("POST", "/instances", body)["id"]
    made.append(i)
    return i


def node(instance, timeout=40):
    """Der Node einer Instanz, sobald er seine Anschlüsse gemeldet hat."""
    end = time.time() + timeout
    last = None
    while time.time() < end:
        for n in req("GET", "/graph")["nodes"]:
            if n.get("instanceId") == instance and n["health"] == "ok" and (n["inputs"] or n["outputs"]):
                if last == (len(n["inputs"]), len(n["outputs"])):
                    return n
                last = (len(n["inputs"]), len(n["outputs"]))
        time.sleep(2)
    raise SystemExit("Node erscheint nicht: " + instance)


def port(n, side):
    return [p for p in n[side] if p["format"].endswith("video")][0]["id"]


def pid(instance):
    return [i for i in req("GET", "/instances") if i["id"] == instance][0]["pid"]


results = []


def expect(case, n, allowed, wait=40):
    end = time.time() + wait
    w = {}
    while time.time() < end:
        w = req("GET", f"/nodes/{n['id']}/why?lang=de")
        if w["rule"] in allowed:
            break
        time.sleep(2)
    ok = w.get("rule") in allowed
    results.append(ok)
    print(f"{'OK  ' if ok else 'FEHL'} {case}: {w.get('rule')} ({w.get('confidence')}) – {w.get('headline')}")
    return w


def main():
    global TOKEN
    TOKEN = req("POST", "/auth/login", {"username": os.environ.get("OMP_USER", "admin"), "password": os.environ["OMP_PASSWORD"]})["token"]
    try:
        source, viewer = start("omp-source", "Quelle"), start("omp-viewer", "Viewer")
        src, view = node(source), node(viewer)
        expect("ohne Verbindung", view, {"not-connected"})
        req("POST", "/graph/edges", {"from": port(src, "outputs"), "to": port(view, "inputs")})
        expect("alles läuft", view, {"healthy"})

        os.kill(pid(source), signal.SIGSTOP)
        try:
            expect("Quelle angehalten", view, {"source-stalled", "node-unhealthy"})
            end = time.time() + 45
            found = []
            while time.time() < end and not found:
                found = [i for i in req("GET", "/incidents") if i["state"] != "closed" and i["rootLabel"].startswith("ZZ Drill")]
                time.sleep(3)
            results.append(len(found) >= 1)
            print(f"{'OK  ' if found else 'FEHL'} Störungsfall angelegt: {[i['result']['headline'] for i in found]}")
        finally:
            os.kill(pid(source), signal.SIGCONT)
        expect("Quelle läuft wieder", view, {"healthy"})

        os.kill(pid(viewer), signal.SIGSTOP)
        try:
            expect("Abnehmer hängt", view, {"node-unhealthy", "node-gone", "loss-in-node"})
        finally:
            os.kill(pid(viewer), signal.SIGCONT)
        view = node(viewer)
        expect("Abnehmer läuft wieder", view, {"healthy"})

        edge = [e for e in req("GET", "/graph")["edges"] if e["toReceiver"] == port(view, "inputs")]
        req("DELETE", "/graph/edges/" + edge[0]["id"])
        expect("Verbindung getrennt", view, {"not-connected"})

        delay = start("omp-avdelay", "Delay", {"OMP_WIDTH": "1280", "OMP_HEIGHT": "720"})
        dn = node(delay)
        req("POST", "/graph/edges", {"from": port(src, "outputs"), "to": port(dn, "inputs")})
        expect("falsches Format", dn, {"format-rejected"})

        req("POST", "/graph/edges", {"from": port(src, "outputs"), "to": port(view, "inputs")})
        expect("neu verbunden", view, {"healthy"})
        os.kill(pid(source), signal.SIGKILL)
        expect("Quelle abgestürzt", view, {"node-unhealthy", "source-gone", "no-writer", "source-stalled", "not-connected"})
    finally:
        for i in made:
            try:
                req("DELETE", "/instances/" + i)
            except Exception as e:  # beim Aufräumen nicht abbrechen
                print("Aufräumen:", i, e)
    print(f"\n{sum(results)} von {len(results)} richtig")
    sys.exit(0 if all(results) else 1)


if __name__ == "__main__":
    main()
