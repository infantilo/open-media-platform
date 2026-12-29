#!/usr/bin/env python3
"""Verträglichkeitsprobe für rollierende Updates (Kapitel 153).

Der aktuelle Stand wendet seine Migrationen auf eine frische Datenbank an; danach läuft die letzte veröffentlichte
Version (höchstes Tag v*) gegen dieses Schema und übt die Kernabläufe. Nutzt die eigene Umgebung der Ausfallprobe.
"""
import argparse
import os
import shutil
import signal
import sys

import drill
from drill import ROOT, DrillError, log, sh, wait


def previous_tag():
    tags = sh("git", "-C", ROOT, "tag", "--list", "v[0-9]*", "--sort=-version:refname").split()
    if not tags:
        raise DrillError("kein Versions-Tag gefunden (flacher Klon? fetch-depth: 0)")
    return tags[0]


def build_tag(tag, work):
    src = os.path.join(work, "previous")
    sh("git", "-C", ROOT, "worktree", "add", "--detach", "--force", src, tag)
    try:
        log(f"baue {tag}")
        sh("go", "build", "-o", os.path.join(work, "bin", "orchestrator-previous"), ".", cwd=os.path.join(src, "orchestrator"))
    finally:
        sh("git", "-C", ROOT, "worktree", "remove", "--force", src, check=False)


def core_flows(d):
    """Anmeldung, Lesen der Kernlisten, Workflow anlegen, starten, stoppen, löschen."""
    d.token = d.api(1, "POST", "/api/v1/auth/login", {"username": "pruefer", "password": drill.PASSWORD}, auth=False)["token"]
    for path in ("workflows", "instances", "hosts", "auth/users", "cluster/status"):
        d.api(1, "GET", f"/api/v1/{path}")
    before = d.api(1, "GET", "/api/v1/workflows")
    if "bestand" not in [w["name"] for w in before]:
        raise DrillError("die Vorversion sieht den mit dem neuen Stand angelegten Workflow nicht")
    for wid in (next(w["id"] for w in before if w["name"] == "bestand"), d.api(1, "POST", "/api/v1/workflows", {
            "name": "alt", "definition": {"roles": [{"name": "r", "nodeType": "drill-node"}], "connections": []}})["id"]):
        status = lambda: d.api(1, "GET", f"/api/v1/workflows/{wid}")["status"]  # noqa: E731
        d.api(1, "POST", f"/api/v1/workflows/{wid}/start", {}, timeout=60)
        wait("Start mit der Vorversion", lambda: status() == "started", 60)
        d.api(1, "POST", f"/api/v1/workflows/{wid}/stop", {}, timeout=60)
        wait("Stopp mit der Vorversion", lambda: status() == "stopped", 60)
        d.api(1, "DELETE", f"/api/v1/workflows/{wid}")


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--work", default=os.path.join(ROOT, ".run", "compat-check"))
    ap.add_argument("--previous", default="", help="Tag oder Commit statt des höchsten Versions-Tags")
    ap.add_argument("--extra-sql", default="", help="zusätzliche Änderung am Schema (Gegenprobe der Probe)")
    args = ap.parse_args()
    work = os.path.abspath(args.work)
    shutil.rmtree(work, ignore_errors=True)
    d = drill.Drill(work)
    os.makedirs(d.logs, exist_ok=True)
    signal.signal(signal.SIGTERM, lambda *a: sys.exit(1))
    ok = False
    try:
        d.build()
        tag = args.previous or previous_tag()
        build_tag(tag, work)
        d.start_services()
        with open(os.path.join(work, "catalog.json"), "w") as f:
            drill.json.dump([{"type": "drill-node", "label": "Drill Node", "runner": "process",
                              "command": [os.path.join(work, "bin", "drill-node")], "env": d.env()}], f)
        log("aktueller Stand: Schema anlegen und Bestand erzeugen")
        d.start_orchestrator(1)
        wait("Leader", lambda: d.leader() == 1, 60)
        d.api(1, "POST", "/api/v1/auth/users", {"username": "pruefer", "password": drill.PASSWORD}, auth=False)
        d.token = d.api(1, "POST", "/api/v1/auth/login", {"username": "pruefer", "password": drill.PASSWORD}, auth=False)["token"]
        d.api(1, "POST", "/api/v1/workflows", {"name": "bestand", "definition": {
            "roles": [{"name": "r", "nodeType": "drill-node"}], "connections": []}})
        d.kill("orchestrator-1", signal.SIGTERM)
        if args.extra_sql:
            d.psql(0, args.extra_sql)
        log(f"{tag} gegen das neue Schema")
        current = os.path.join(work, "bin", "orchestrator")
        os.replace(os.path.join(work, "bin", "orchestrator-previous"), current)
        d.start_orchestrator(1)
        wait("Leader", lambda: d.leader() == 1, 60)
        core_flows(d)
        ok = True
    except Exception as e:  # noqa: BLE001
        log(f"FEHLER: {e}")
    finally:
        d.cleanup()
    log("VERTRÄGLICH" if ok else f"NICHT VERTRÄGLICH — Protokolle in {d.logs}")
    if not ok:
        sys.exit(1)
    shutil.rmtree(os.path.join(work, "bin"), ignore_errors=True)


if __name__ == "__main__":
    main()
