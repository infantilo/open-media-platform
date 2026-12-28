#!/usr/bin/env python3
"""Demo ORF2 / ORF2E: Hauptkanal und Parallelkanal in einem Workflow (BENUTZERHANDBUCH 5e-1).

ORF2 sendet die Playlist. ORF2E sendet dasselbe Signal und ersetzt das Event ohne Europa-Rechte durch eine Hinweistafel.
Legt an (gegen einen LAUFENDEN Stack, nur Standardbibliothek; Testclips mit ffmpeg):
  Workflow „Demo ORF2 / ORF2E“  je Kanal Automation, zwei Player, Bild- und Tonmischer, Viewer (480p25)
  Channels ORF2 und ORF2E, Testclips orf2-demo-*.mxf und orf2e-hinweis.mxf im Medienverzeichnis
Mit --start wird gestartet, die Playlist geladen und der Parallelkanal eingerichtet; gesendet wird mit TAKE bei ORF2.

  python3 tools/orf2e-demo/setup.py [--start] [--base http://localhost:8000] [--media data/media]
"""
import argparse, json, os, subprocess, time, urllib.error, urllib.request

ap = argparse.ArgumentParser()
ap.add_argument("--base", default="http://localhost:8000")
ap.add_argument("--user", default="admin")
ap.add_argument("--password", default="adminpass123")
ap.add_argument("--media", default=os.path.join(os.path.dirname(__file__), "..", "..", "data", "media"))
ap.add_argument("--start", action="store_true")
a = ap.parse_args()
BASE, TOKEN = a.base.rstrip("/"), ""
WF_NAME = "Demo ORF2 / ORF2E"
MAIN, PARALLEL = "ORF2", "ORF2E"
CLIPS = [  # Datei, Sekunden, Tonfrequenz, Einblendung, Hintergrund
    ("orf2-demo-magazin.mxf", 30, 440, "ORF2  Magazin", "0x1f4e79"),
    ("orf2-demo-spielfilm.mxf", 30, 660, "ORF2  Spielfilm - nur Inland", "0x7a1f1f"),
    ("orf2-demo-sport.mxf", 30, 550, "ORF2  Sport", "0x1f5e2e"),
    ("orf2e-hinweis.mxf", 20, 220, "ORF2E  Aus rechtlichen Gruenden nicht verfuegbar", "0x333333"),
]
FONT = "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"


def call(method, path, body=None):
    req = urllib.request.Request(BASE + path, method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json", **({"Authorization": f"Bearer {TOKEN}"} if TOKEN else {})})
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            d = r.read()
            return json.loads(d) if d else None
    except urllib.error.HTTPError as e:
        raise SystemExit(f"{method} {path} → {e.code}: {e.read().decode()[:300]}")


def wait_for(fn, timeout, what):
    end = time.time() + timeout
    while time.time() < end:
        v = fn()
        if v:
            return v
        time.sleep(1)
    raise SystemExit(f"Zeitüberschreitung: {what}")


def clip(name, seconds, freq, text, color):
    path = os.path.join(a.media, name)
    if os.path.exists(path):
        return
    draw = f"drawtext=fontfile={FONT}:text='{text}':fontcolor=white:fontsize=30:x=(w-tw)/2:y=(h-th)/2," \
           f"drawtext=fontfile={FONT}:text='%{{pts\\:hms}}':fontcolor=white:fontsize=24:x=(w-tw)/2:y=h-60"
    subprocess.run(["nice", "-n", "15", "ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-threads", "1",
                    "-f", "lavfi", "-i", f"color=c={color}:size=640x360:rate=25:duration={seconds},format=yuv422p",
                    "-f", "lavfi", "-i", f"sine=frequency={freq}:sample_rate=48000:duration={seconds},volume=-23dB",
                    "-vf", draw, "-c:v", "mpeg2video", "-pix_fmt", "yuv422p", "-b:v", "8M", "-g", "12", "-bf", "0",
                    "-c:a", "pcm_s24le", "-timecode", "01:00:00:00", "-f", "mxf", path + ".tmp"], check=True)
    os.replace(path + ".tmp", path)


os.makedirs(a.media, exist_ok=True)
for c in CLIPS:
    clip(*c)
TOKEN = call("POST", "/api/v1/auth/login", {"username": a.user, "password": a.password})["token"]

roles, connections = [], []
for ch in (MAIN, PARALLEL):
    roles += [{"name": ch, "nodeType": "omp-playout-automation"},
              {"name": f"{ch}-player-1", "nodeType": "omp-channel-player"}, {"name": f"{ch}-player-2", "nodeType": "omp-channel-player"},
              {"name": f"{ch}-mixer", "nodeType": "omp-video-mixer-me"}, {"name": f"{ch}-audio", "nodeType": "omp-audio-mixer"},
              {"name": f"{ch}-viewer", "nodeType": "omp-viewer"}]
    connections.append({"fromRole": f"{ch}-mixer", "fromSender": "PGM", "toRole": f"{ch}-viewer", "toReceiver": "Receiver 1"})
wf = next((w for w in call("GET", "/api/v1/workflows") if w["name"] == WF_NAME), None)
if not wf:
    wf = call("POST", "/api/v1/workflows", {"name": WF_NAME, "definition": {
        "roles": roles, "connections": connections, "settings": {"programFormat": "480p25"}}})
    print("Workflow angelegt:", wf["id"])
channels = {c["name"] for c in call("GET", "/api/v1/playout/channels")}
for ch in (MAIN, PARALLEL):
    if ch not in channels:
        call("POST", "/api/v1/playout/channels", {"name": ch, "timezone": "Europe/Vienna", "workflowId": wf["id"], "role": ch, "config": {}})
        print("Channel angelegt:", ch)
if not a.start:
    raise SystemExit(0)

if call("GET", f"/api/v1/workflows/{wf['id']}")["status"] == "stopped":
    call("POST", f"/api/v1/workflows/{wf['id']}/start")
rt = wait_for(lambda: (lambda w: w["status"] == "started" and all(w["runtime"].get(r["name"], {}).get("nodeId") for r in roles) and w["runtime"])(
    call("GET", f"/api/v1/workflows/{wf['id']}")), 240, "Workflow gestartet")
ids = {ch: rt[ch]["nodeId"] for ch in (MAIN, PARALLEL)}


def param(nid, name):
    v = call("GET", f"/api/v1/nodes/{nid}/params/{name}")["value"]
    return json.loads(v) if isinstance(v, str) and v[:1] in "[{" else v


def method(nid, name, body=None):
    return call("POST", f"/api/v1/nodes/{nid}/methods/{name}", body or {})


def online(nid):
    return next((n for n in call("GET", "/api/v1/nodes") if n["id"] == nid and n.get("online")), None)


for ch in (MAIN, PARALLEL):
    wait_for(lambda: online(ids[ch]), 90, ch + " online")
    # Fremdliste vorbereitet, aber aus: die Merkmale der Sendeliste setzen die Marken des Parallelkanals.
    call("PATCH", f"/api/v1/nodes/{ids[ch]}/plugins/foreign-mpl3", {"config": {
        "channelKey": "5002", "mode": "sync", "parallelStart": "ORF2E START", "parallelStop": "ORF2E STOP"}})
time.sleep(8)
for ch in (MAIN, PARALLEL):
    wait_for(lambda ch=ch: method(ids[ch], "setupMixers") or True, 60, ch + " Mischer einrichten")

main = ids[MAIN]
if not param(main, "items"):
    for label, file in [("Magazin", "orf2-demo-magazin.mxf"), ("Spielfilm (ohne Europa-Rechte)", "orf2-demo-spielfilm.mxf"), ("Sport", "orf2-demo-sport.mxf")]:
        method(main, "append", {"label": label, "file": file, "durationMs": 30000})
    film = next(i for i in param(main, "items") if i["label"].startswith("Spielfilm"))
    method(main, "updateItem", {"itemId": film["id"], "patchJson": json.dumps({"parallelMark": "both"})})

# Programmsignal über den Namen („Node · Sender“): Sender-IDs ändern sich bei jedem Neustart.
wait_for(lambda: any(s.get("nodeLabel") == f"{MAIN}-mixer" and s["label"] == "PGM" for s in call("GET", "/api/v1/sources?mediaType=video")), 90, "Programmsignal")
method(ids[PARALLEL], "parallel.configure", {"configJson": json.dumps({
    "enabled": True, "main": f"node:{MAIN}", "mainSource": f"live:{MAIN}-mixer · PGM", "notice": "file:orf2e-hinweis.mxf",
    "defaultReplacement": "notice", "fallback": "notice"})})
time.sleep(10)
warn = param(ids[PARALLEL], "parallel").get("warnings")
if warn:
    print("WARNUNG:", warn)
print("Playlist ORF2:", [i["label"] for i in param(main, "items")])
print("Parallelkanal:", json.dumps(param(ids[PARALLEL], "parallel"), ensure_ascii=False)[:900])
print("Bereit. TAKE im Panel der Automation „ORF2“; die Bilder zeigen die Viewer ORF2-viewer und ORF2E-viewer.")
