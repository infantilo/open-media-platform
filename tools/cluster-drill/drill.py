#!/usr/bin/env python3
"""Ausfallprobe für den Orchestrator-Cluster (Kapitel 150).

Baut eine eigene kleine Anlage auf (drei Orchestratoren, PostgreSQL mit Standby, NATS, NMOS-Registry, drei
Host-Agents, Mock-Nodes), stört sie nacheinander und prüft nach jeder Störung die Regeln des Betriebs.

Benutzt ausschließlich eigene Ports (ab 27000), Verzeichnisse (--work) und Container (omp-drill-*). Beendet werden
nur selbst gestartete Prozesse; Node-Prozesse werden an ihrem Programmpfad im Arbeitsverzeichnis erkannt.
"""
import argparse
import http.server
import json
import os
import shutil
import signal
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
RUNTIME = os.environ.get("OMP_DRILL_RUNTIME") or shutil.which("podman") or shutil.which("docker")

PG_PORTS = (27432, 27433)
NATS_PORTS = (27222, 27223, 27224)  # drei Knoten: JetStream verlangt für Replikate einen Verbund
NATS_ROUTES = (27322, 27323, 27324)
NATS = [f"omp-drill-nats{n}" for n in (1, 2, 3)]
REG_PORT, REG_WS = 27010, 27011
HTTP = {n: 27100 + n for n in (1, 2, 3)}
RAFT = {n: 27200 + n for n in (1, 2, 3)}
HOOK_PORT = 27300
CONTAINERS = ["omp-drill-pg1", "omp-drill-pg2", *NATS, "omp-drill-registry"]
HOSTS = ["drill-a", "drill-b", "drill-c"]
PASSWORD = "Drill-Passwort-2026!"
TRANSITIONAL = {"starting", "stopping", "pausing"}


class DrillError(Exception):
    pass


def log(msg):
    print(time.strftime("%H:%M:%S"), msg, flush=True)


def sh(*cmd, check=True, cwd=None, env=None):
    r = subprocess.run(cmd, cwd=cwd, env=env, capture_output=True, text=True)
    if check and r.returncode != 0:
        raise DrillError(f"{' '.join(cmd)}: {r.stderr.strip() or r.stdout.strip()}")
    return r.stdout.strip()


def images():
    out = {}
    with open(os.path.join(ROOT, "deploy", "images.env")) as f:
        for line in f:
            line = line.strip()
            if line and not line.startswith("#") and "=" in line:
                k, v = line.split("=", 1)
                out[k.strip()] = v.strip().strip('"')
    return out


def wait(what, fn, timeout=60, every=0.5):
    end = time.time() + timeout
    last = None
    while time.time() < end:
        try:
            v = fn()
            if v:
                return v
        except Exception as e:  # noqa: BLE001 - bis zum Ablauf wiederholen
            last = e
        time.sleep(every)
    raise DrillError(f"Zeitüberschreitung: {what}" + (f" ({last})" if last else ""))


class Hook(http.server.BaseHTTPRequestHandler):
    alerts = []

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        try:
            Hook.alerts.append((time.time(), json.loads(body)))
        except ValueError:
            pass
        self.send_response(204)
        self.end_headers()

    def log_message(self, *a):
        pass


class Drill:
    def __init__(self, work):
        self.work = work
        self.logs = os.path.join(work, "logs")
        self.procs = {}
        self.token = None
        self.wf = None
        self.hosts = {}  # Label -> Host-ID
        self.pg_primary = 0

    # --- Prozesse und Container -------------------------------------------------

    def spawn(self, name, cmd, env, cwd):
        os.makedirs(cwd, exist_ok=True)
        base = {k: v for k, v in os.environ.items() if not k.startswith("OMP_")}
        base.update(env)
        with open(os.path.join(self.logs, name + ".log"), "a") as out:
            self.procs[name] = subprocess.Popen(cmd, cwd=cwd, env=base, stdout=out, stderr=subprocess.STDOUT,
                                                start_new_session=True)

    def kill(self, name, sig=signal.SIGKILL, group=False):
        p = self.procs.get(name)
        if not p or p.poll() is not None:
            return
        try:
            if group:
                os.killpg(p.pid, sig)
            else:
                p.send_signal(sig)
        except ProcessLookupError:
            return
        if sig in (signal.SIGKILL, signal.SIGTERM):
            try:
                p.wait(timeout=20)
            except subprocess.TimeoutExpired:
                p.kill()

    def node_processes(self):
        """Mock-Nodes dieser Probe: {Instanz-ID: [(pid, label)]}."""
        binary = os.path.join(self.work, "bin", "drill-node")
        out = {}
        for pid in filter(str.isdigit, os.listdir("/proc")):
            try:
                if os.readlink(f"/proc/{pid}/exe").split(" (deleted)")[0] != binary:
                    continue
                with open(f"/proc/{pid}/environ", "rb") as f:
                    env = dict(e.split("=", 1) for e in f.read().decode(errors="replace").split("\0") if "=" in e)
            except OSError:
                continue
            out.setdefault(env.get("OMP_INSTANCE_ID", "?"), []).append((int(pid), env.get("OMP_LABEL", "")))
        return out

    def cleanup(self):
        for name in list(self.procs):
            self.kill(name, signal.SIGCONT)
            self.kill(name, group=True)
        for procs in self.node_processes().values():
            for pid, _ in procs:
                try:
                    os.kill(pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
        for c in CONTAINERS:
            with open(os.path.join(self.logs, c + ".log"), "w") as f:
                r = subprocess.run([RUNTIME, "logs", "--tail", "400", c], capture_output=True, text=True)
                f.write(r.stdout + r.stderr)
            sh(RUNTIME, "rm", "-f", "-v", c, check=False)

    # --- Aufbau -----------------------------------------------------------------

    def build(self):
        bin_dir = os.path.join(self.work, "bin")
        os.makedirs(bin_dir, exist_ok=True)
        for name, src in (("orchestrator", "orchestrator"), ("host-agent", "host-agent"), ("drill-node", "nodes/mock")):
            log(f"baue {name}")
            sh("go", "build", "-o", os.path.join(bin_dir, name), ".", cwd=os.path.join(ROOT, src))

    def start_services(self):
        img = images()
        for c in CONTAINERS:
            sh(RUNTIME, "rm", "-f", "-v", c, check=False)
        log("starte PostgreSQL, NATS, Registry")
        sh(RUNTIME, "run", "-d", "--name", "omp-drill-pg1", "--network", "host", "-e", "POSTGRES_PASSWORD=omp",
           "-e", "POSTGRES_USER=omp", "-e", "POSTGRES_DB=omp", img["POSTGRES_IMAGE"], "-p", str(PG_PORTS[0]),
           "-c", "wal_level=replica", "-c", "max_wal_senders=5")
        wait("PostgreSQL", lambda: self.psql(0, "select 1") == "1", 90)
        sh(RUNTIME, "exec", "omp-drill-pg1", "sh", "-c",
           'echo "host replication omp 127.0.0.1/32 trust" >> "$PGDATA/pg_hba.conf"')
        self.psql(0, "select pg_reload_conf()")
        sh(RUNTIME, "run", "-d", "--name", "omp-drill-pg2", "--network", "host", "--user", "postgres",
           "--entrypoint", "sh", img["POSTGRES_IMAGE"], "-c",
           f"mkdir -p /tmp/pg && chmod 700 /tmp/pg && pg_basebackup -h 127.0.0.1 -p {PG_PORTS[0]} -U omp -D /tmp/pg -R "
           f"-X stream && exec postgres -D /tmp/pg -p {PG_PORTS[1]} -k /tmp")
        wait("PostgreSQL-Standby", lambda: self.psql(1, "select pg_is_in_recovery()") == "t", 90)
        routes = ",".join(f"nats://127.0.0.1:{p}" for p in NATS_ROUTES)
        for i, name in enumerate(NATS):
            sh(RUNTIME, "run", "-d", "--name", name, "--network", "host", img["NATS_IMAGE"], "-js", "--server_name", name,
               "-a", "127.0.0.1", "-p", str(NATS_PORTS[i]), "--cluster_name", "drill",
               "--cluster", f"nats://127.0.0.1:{NATS_ROUTES[i]}", "--routes", routes)
        reg = os.path.join(self.work, "registry.json")
        with open(reg, "w") as f:
            json.dump({"pri": 100, "logging_level": 0, "http_port": REG_PORT, "query_ws_port": REG_WS,
                       "label": "omp-drill-registry", "registration_expiry_interval": 20}, f)
        sh(RUNTIME, "run", "-d", "--name", "omp-drill-registry", "--network", "host", "-v",
           f"{reg}:/home/registry.json:ro,Z", "-e", "RUN_NODE=FALSE", img["NMOS_REGISTRY_IMAGE"])
        wait("Registry", lambda: urllib.request.urlopen(f"http://127.0.0.1:{REG_PORT}/x-nmos/", timeout=2), 60)

    def psql(self, n, query):
        args = [RUNTIME, "exec", "-e", "PGPASSWORD=omp", f"omp-drill-pg{n + 1}", "psql", "-h", "127.0.0.1" if n == 0 else "/tmp",
                "-p", str(PG_PORTS[n]), "-U", "omp", "-d", "omp", "-tAc", query]
        return sh(*args)

    def env(self):
        return {
            "OMP_NATS_URL": ",".join(f"nats://127.0.0.1:{p}" for p in NATS_PORTS),
            "OMP_REGISTRY_URL": f"http://127.0.0.1:{REG_PORT}",
        }

    def start_orchestrator(self, n, join=False):
        home = os.path.join(self.work, f"o{n}")
        env = self.env()
        env.update({
            "OMP_LISTEN": f"127.0.0.1:{HTTP[n]}",
            "OMP_ORCHESTRATOR_URL": f"http://127.0.0.1:{HTTP[n]}",
            "OMP_NODE_ID": f"drill-{n}",
            "OMP_RAFT_LISTEN": f"127.0.0.1:{RAFT[n]}",
            "OMP_RAFT_DATA_DIR": os.path.join(home, "raft"),
            "OMP_CLUSTER_JOIN": "true" if join else "false",
            "OMP_POSTGRES_URL": f"postgres://omp:omp@127.0.0.1:{PG_PORTS[0]},127.0.0.1:{PG_PORTS[1]}/omp"
                                "?sslmode=disable&target_session_attrs=read-write&connect_timeout=3",
            "OMP_UI_DIR": os.path.join(ROOT, "ui"),
            "OMP_CATALOG_PATH": os.path.join(self.work, "catalog.json"),
            "OMP_ALERT_WEBHOOK_URL": f"http://127.0.0.1:{HOOK_PORT}/",
            "OMP_BACKUP_INTERVAL_HOURS": "0",
            "OMP_SUPERVISOR_URL": "http://127.0.0.1:9",
        })
        env.update(getattr(self, "extra_env", {}))
        # cwd zwei Ebenen unter dem Heimatverzeichnis: die Vorgaben "../data", "../.run" bleiben darin.
        self.spawn(f"orchestrator-{n}", [os.path.join(self.work, "bin", "orchestrator")], env, os.path.join(home, "cwd"))
        wait(f"Orchestrator {n}", lambda: self.api(n, "GET", "/healthz", auth=False) is not None, 90)

    def start_agent(self, label, token=None):
        home = os.path.join(self.work, label)
        env = self.env()
        env.update({
            "OMP_ORCHESTRATOR_URL": f"http://127.0.0.1:{HTTP[1]}",
            "OMP_HOST_AGENT_LABEL": label,
            "OMP_HOST_AGENT_STATE_FILE": os.path.join(home, "state.json"),
            "OMP_HOST_AGENT_CATALOG_PATH": os.path.join(self.work, "catalog.json"),
            "OMP_HOST_AGENT_NET_IFACE": "off",
            "OMP_HOST_AGENT_GPU_INDEX": "off",
            "OMP_HOST_AGENT_NO_SYSTEMD_RUN": "1",
        })
        if token:
            env["OMP_HOST_AGENT_BOOTSTRAP_TOKEN"] = token
        self.spawn(label, [os.path.join(self.work, "bin", "host-agent")], env, home)

    # --- API --------------------------------------------------------------------

    def api(self, n, method, path, body=None, auth=True, timeout=10, headers=None):
        req = urllib.request.Request(f"http://127.0.0.1:{HTTP[n]}{path}", method=method,
                                     data=None if body is None else json.dumps(body).encode())
        req.add_header("Content-Type", "application/json")
        for k, v in (headers or {}).items():
            req.add_header(k, v)
        if auth and self.token:
            req.add_header("Authorization", "Bearer " + self.token)
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                raw = r.read()
        except urllib.error.HTTPError as e:
            e.msg = f"{e.msg} bei {method} {path} an Orchestrator {n}: {e.read(300).decode(errors='replace').strip()}"
            raise
        try:
            return json.loads(raw) if raw else {}
        except ValueError:
            return raw.decode(errors="replace")

    def alive(self):
        return [n for n in HTTP if self.procs.get(f"orchestrator-{n}") and self.procs[f"orchestrator-{n}"].poll() is None
                and n != getattr(self, "paused", None)]

    def leader(self):
        for n in self.alive():
            try:
                if self.api(n, "GET", "/api/v1/cluster/status", timeout=3).get("isLeader"):
                    return n
            except Exception:  # noqa: BLE001
                pass
        return None

    def follower(self):
        lead = wait("Leader", self.leader, 60)
        return next(n for n in self.alive() if n != lead)

    def metric(self, series, members=None):
        """Summe einer Kennzahl über die erreichbaren Orchestratoren (jeder meldet seine eigene Sicht)."""
        total = 0.0
        for n in members or self.alive():
            for line in self.api(n, "GET", "/metrics", auth=False).splitlines():
                if line.startswith(series + " ") or line.startswith(series + "{"):
                    total += float(line.rsplit(" ", 1)[1])
        return total

    def expect_metric(self, what, series, above=0.0, timeout=30):
        wait(f"{what}: Kennzahl {series} > {above:g}", lambda: self.metric(series) > above, timeout, 1)

    def workflow(self):
        return self.api(self.follower(), "GET", f"/api/v1/workflows/{self.wf}")

    def setup(self):
        with open(os.path.join(self.work, "catalog.json"), "w") as f:
            json.dump([{"type": "drill-node", "label": "Drill Node", "runner": "process",
                        "command": [os.path.join(self.work, "bin", "drill-node")], "env": self.env()}], f)
        log("starte Orchestratoren")
        self.start_orchestrator(1)
        wait("erster Leader", lambda: self.leader() == 1, 60)
        self.api(1, "POST", "/api/v1/auth/users", {"username": "pruefer", "password": PASSWORD}, auth=False)
        self.token = self.api(1, "POST", "/api/v1/auth/login", {"username": "pruefer", "password": PASSWORD}, auth=False)["token"]
        for n in (2, 3):
            self.start_orchestrator(n, join=True)
            self.api(1, "POST", "/api/v1/cluster/join",
                     {"nodeId": f"drill-{n}", "raftAddr": f"127.0.0.1:{RAFT[n]}", "httpAddr": f"http://127.0.0.1:{HTTP[n]}"})
        wait("drei Mitglieder", lambda: len(self.api(1, "GET", "/api/v1/cluster/status")["peers"]) == 3, 60)
        log("starte Host-Agents")
        for label in HOSTS:
            token = self.api(self.follower(), "POST", "/api/v1/admin/hosts/bootstrap-tokens", {})["token"]
            self.start_agent(label, token)
        self.hosts = wait("Hosts online", self.online_hosts, 90)

    def online_hosts(self):
        found = {h["label"]: h["id"] for h in self.api(self.follower(), "GET", "/api/v1/hosts") if h.get("label") in HOSTS and h.get("metrics")}
        return found if len(found) == len(HOSTS) else None

    # --- Regeln -----------------------------------------------------------------

    def violations(self, expect_status, maintenance=None):
        wf = self.workflow()
        out = []
        if wf["status"] in TRANSITIONAL:
            out.append(f"Workflow hängt im Übergangszustand {wf['status']}")
        elif wf["status"] != expect_status:
            out.append(f"Workflow ist {wf['status']} statt {expect_status}: {wf.get('error', '')}")
        runtime = wf.get("runtime") or {}
        owned = {rt["instanceId"]: role for role, rt in runtime.items() if rt.get("instanceId")}
        procs = self.node_processes()
        by_label = {}
        for iid, ps in procs.items():
            if len(ps) > 1:
                out.append(f"Instanz {iid} läuft {len(ps)}-mal")
            by_label.setdefault(ps[0][1], []).append(iid)
            if iid not in owned:
                out.append(f"Node-Prozess ohne Besitzer: {iid} ({ps[0][1]})")
        for label, ids in by_label.items():
            if len(ids) > 1:
                out.append(f"Rolle {label}: {len(ids)} aktive Instanzen")
        if expect_status == "started":
            for role in wf["definition"]["roles"]:
                rt = runtime.get(role["name"]) or {}
                if rt.get("instanceId") not in procs:
                    out.append(f"Rolle {role['name']} läuft nicht")
        if maintenance:
            for role, rt in runtime.items():
                if rt.get("hostId") == maintenance:
                    out.append(f"Rolle {role} liegt auf dem Host in Wartung")
        listed = {i["id"] for i in self.api(self.follower(), "GET", "/api/v1/instances")}
        out += [f"Instanz {iid} fehlt in der Instanzliste" for iid in owned if expect_status == "started" and iid not in listed]
        return out

    def settle(self, what, expect_status="started", maintenance=None, timeout=90):
        """Wartet, bis alle Regeln gelten, und prüft, dass sie das auch kurz darauf noch tun."""
        last = []

        def ok():
            last[:] = self.violations(expect_status, maintenance)
            return not last

        try:
            wait(what, ok, timeout, 1)
            time.sleep(5)
            last[:] = self.violations(expect_status, maintenance)
            if last:
                raise DrillError("Regel wieder verletzt")
        except DrillError as e:
            raise DrillError(f"{what}: {e}\n  " + "\n  ".join(last or ["keine Antwort"])) from None

    def expect_alert(self, since, what, *kinds, timeout=60):
        try:
            wait(what, lambda: any(t >= since and a.get("kind") in kinds for t, a in Hook.alerts), timeout)
        except DrillError:
            got = sorted({a.get("kind") for t, a in Hook.alerts if t >= since})
            raise DrillError(f"{what}: kein Alarm {'/'.join(kinds)} (gekommen: {got})") from None

    # --- Störungen --------------------------------------------------------------

    def create_workflow(self):
        roles = [{"name": r, "nodeType": "drill-node", "hostId": self.hosts[h]}
                 for r, h in (("quelle", "drill-a"), ("ziel", "drill-b"))]
        self.wf = self.api(self.follower(), "POST", "/api/v1/workflows",
                           {"name": "drill", "definition": {"roles": roles, "connections": []}})["id"]

    def action(self, verb, headers=None):
        self.api(self.follower(), "POST", f"/api/v1/workflows/{self.wf}/{verb}", {}, timeout=90, headers=headers)

    def logged(self, needle, *names):
        out = []
        for name in names:
            with open(os.path.join(self.logs, name + ".log"), errors="replace") as f:
                out += [line for line in f if needle in line]
        return out

    def step_start_via_follower(self):
        """Ereignisstrom und Start über ein Mitglied, das nicht Leader ist."""
        req = urllib.request.Request(f"http://127.0.0.1:{HTTP[self.follower()]}/api/v1/events")
        req.add_header("Authorization", "Bearer " + self.token)
        events = urllib.request.urlopen(req, timeout=60)
        self.create_workflow()
        trace = os.urandom(16).hex()  # W3C traceparent: die Kennung gilt für den ganzen Start
        self.action("start", {"traceparent": f"00-{trace}-{os.urandom(8).hex()}-01"})
        wait("Ereignis über Weiterleitung", lambda: events.readline().startswith(b"data:"), 30)
        events.close()
        self.settle("Start")
        orchestrators = [f"orchestrator-{n}" for n in HTTP]
        for what, names in (("start begins", orchestrators), ("start ends", orchestrators), ("starting instance", orchestrators),
                            ("command received", ["drill-a"]), ("command received", ["drill-b"])):
            if not any(what in line for line in self.logged(trace, *names)):
                raise DrillError(f"Start-Kennung fehlt in {names}: {what}")
        for role, rt in (self.workflow().get("runtime") or {}).items():
            want = self.hosts[{"quelle": "drill-a", "ziel": "drill-b"}[role]]
            if rt.get("hostId") != want:
                raise DrillError(f"Rolle {role} läuft nicht auf ihrem Host ({rt.get('hostId') or 'lokal beim Leader'})")

    def restart_member(self, n):
        self.start_orchestrator(n)
        # Erst weiter, wenn jedes Mitglied den Leader kennt: vorher weist es Änderungen zu Recht mit 503 ab.
        wait("Mitglied zurück", lambda: self.leader() is not None and all(
            self.api(m, "GET", "/api/v1/cluster/status").get("leaderHttpAddr") for m in self.alive()), 60)

    def step_leader_killed(self):
        old = self.leader()
        since = time.time()
        term = self.metric("omp_cluster_term", [old])
        self.kill(f"orchestrator-{old}")
        wait("neuer Leader", self.leader, 60)
        self.expect_metric("Leader beendet", "omp_cluster_term", term * len(self.alive()))
        self.expect_metric("Leader beendet", "omp_cluster_member_lost_total")
        self.settle("Leader beendet")
        self.expect_alert(since, "Leader beendet", "cluster-member-lost")
        self.restart_member(old)
        self.settle("Mitglied zurück")

    def step_leader_paused(self):
        old = self.leader()
        since = time.time()
        term = self.metric("omp_cluster_term", [old])
        self.paused = old
        self.kill(f"orchestrator-{old}", signal.SIGSTOP)
        wait("neuer Leader", self.leader, 60)
        self.expect_metric("Leader angehalten", "omp_cluster_term", term * len(self.alive()))
        self.settle("Leader angehalten")
        self.expect_alert(since, "Leader angehalten", "cluster-member-lost")
        self.kill(f"orchestrator-{old}", signal.SIGCONT)
        self.paused = None
        time.sleep(10)  # der alte Leader darf jetzt nichts mehr tun
        self.settle("alter Leader wieder da")
        log(f"  Alarme: {sorted({a.get('kind') for t, a in Hook.alerts if t >= since})}")

    def step_bus_cut(self):
        since = time.time()
        cuts = self.metric("omp_bus_disconnects_total")
        before = set(self.node_processes())
        # Anhalten per Signal: "podman pause" geht ohne root nicht überall (cgroup v1).
        pids = [int(sh(RUNTIME, "inspect", "-f", "{{.State.Pid}}", c)) for c in NATS]
        for pid in pids:
            os.kill(pid, signal.SIGSTOP)
        try:
            # Der Leader muss den hängenden Bus melden, sonst beenden die Host-Agents nach 30 s ihre Nodes.
            wait("/healthz meldet den Bus als ausgefallen",
                 lambda: self.api(self.leader(), "GET", "/healthz", auth=False).get("bus") == "down", 20)
            time.sleep(45)
            if set(self.node_processes()) != before:
                raise DrillError("Nodes wurden beendet, obwohl nur der Bus hing")
        finally:
            for pid in pids:
                os.kill(pid, signal.SIGCONT)
        self.expect_metric("Bus getrennt", "omp_bus_disconnects_total", cuts)
        self.settle("Bus wieder da", timeout=120)
        self.expect_alert(since, "Bus getrennt", "bus-lost", "bus-down", "nats-disconnected", "host-offline")

    def step_database_switched(self):
        since = time.time()
        failures = self.metric("omp_db_probe_failures_total")
        sh(RUNTIME, "stop", "-t", "2", "omp-drill-pg1")
        sh(RUNTIME, "exec", "-u", "postgres", "omp-drill-pg2", "pg_ctl", "promote", "-D", "/tmp/pg")
        self.pg_primary = 1
        wait("neue Primärdatenbank", lambda: self.psql(1, "select pg_is_in_recovery()") == "f", 30)
        wait("API mit neuer Datenbank", lambda: self.workflow()["id"], 60)
        self.action("stop")
        self.settle("Stop nach Datenbankwechsel", "stopped")
        self.action("start")
        self.settle("Start nach Datenbankwechsel")
        self.expect_metric("Datenbankwechsel", "omp_db_probe_failures_total", failures)
        self.expect_metric("Vorgänge", 'omp_operations_total{operation="start",result="ok"}')
        log(f"  Alarme: {sorted({a.get('kind') for t, a in Hook.alerts if t >= since})}")

    def step_api_description(self):
        """Kap. 154: ein Client, der nur docs/api/openapi.json kennt, legt einen Workflow an, startet und stoppt ihn."""
        with open(os.path.join(ROOT, "docs", "api", "openapi.json")) as f:
            spec = json.load(f)
        ops = {op["operationId"]: (m.upper(), p) for p, methods in spec["paths"].items() for m, op in methods.items()}

        def conforms(value, schema, where):
            if "$ref" in schema:
                schema = spec["components"]["schemas"][schema["$ref"].rsplit("/", 1)[1]]
            if value is None or "type" not in schema:
                return
            want = {"object": dict, "array": list, "string": str, "boolean": bool, "integer": int, "number": (int, float)}[schema["type"]]
            if not isinstance(value, want):
                raise DrillError(f"{where}: {schema['type']} erwartet, {type(value).__name__} bekommen")
            if isinstance(value, list):
                for i, v in enumerate(value):
                    conforms(v, schema["items"], f"{where}[{i}]")
            elif isinstance(value, dict):
                for k, v in value.items():
                    if "properties" in schema and k not in schema["properties"]:
                        raise DrillError(f"{where}.{k} steht nicht in der Beschreibung")
                    conforms(v, schema.get("properties", {}).get(k, schema.get("additionalProperties", {})), f"{where}.{k}")

        def call(op, body=None, **params):
            method, path = ops[op]
            out = self.api(self.leader(), method, path.format(**params), body, timeout=60)
            described = spec["paths"][path][method.lower()]["responses"]["200"]["content"]["application/json"]["schema"]
            conforms(out, described, op)
            return out

        wid = call("createWorkflow", {"name": "beschreibung", "definition": {
            "roles": [{"name": "r", "nodeType": "drill-node"}], "connections": []}})["id"]
        status = lambda: call("getWorkflow", id=wid)["status"]  # noqa: E731
        call("startWorkflow", id=wid)
        wait("Start laut Beschreibung", lambda: status() == "started", 60)
        for op in ("listNodes", "getGraph", "listInstances", "listHosts", "listCatalog", "listSlots", "listAssets", "listWorkflows", "getVersion"):
            call(op)
        call("stopWorkflow", {"confirm": True}, id=wid)
        wait("Stopp laut Beschreibung", lambda: status() == "stopped", 60)
        call("deleteWorkflow", id=wid)

    def step_maintenance(self):
        target = self.hosts["drill-a"]
        self.api(self.follower(), "POST", f"/api/v1/admin/hosts/{target}/maintenance", {}, timeout=90)
        self.expect_metric("Wartung", "omp_hosts_maintenance")
        since = time.time()
        old = self.leader()
        self.kill(f"orchestrator-{old}")
        wait("neuer Leader", self.leader, 60)
        def rejected():  # der neue Leader muss die Wartung kennen: ein Start auf den Host wird mit 409 abgewiesen
            try:
                self.api(self.alive()[0], "POST", "/api/v1/instances", {"type": "drill-node", "hostId": target})
            except urllib.error.HTTPError as e:
                if e.code == 503:  # dieses Mitglied kennt den neuen Leader noch nicht
                    return None
                return e.code
            raise SystemExit("neuer Leader startet auf einem Host in Wartung")

        try:
            code = wait("Antwort zum Start auf dem Wartungshost", rejected, 30)
        except SystemExit as e:
            raise DrillError(str(e)) from None
        if code != 409:
            raise DrillError(f"Start auf dem Wartungshost: {code} statt 409")
        log("  Start auf Wartungshost abgewiesen (409)")
        self.restart_member(old)
        self.action("stop")
        self.settle("Stop in Wartung", "stopped")
        try:
            self.action("start")
        except urllib.error.HTTPError as e:
            log(f"  Start mit fest zugeordneter Rolle abgewiesen ({e.code})")
        time.sleep(5)
        if any(rt.get("hostId") == target and rt.get("instanceId") in self.node_processes()
               for rt in (self.workflow().get("runtime") or {}).values()):
            raise DrillError("Wartungshost hat etwas Neues bekommen")
        self.api(self.follower(), "DELETE", f"/api/v1/admin/hosts/{target}/maintenance", timeout=90)
        if self.workflow()["status"] != "stopped":
            self.action("stop")
            self.settle("Aufräumen nach Wartung", "stopped")
        self.action("start")
        self.settle("Start nach Wartung")
        log(f"  Alarme: {sorted({a.get('kind') for t, a in Hook.alerts if t >= since})}")

    def step_leader_change_during_start_and_stop(self):
        for verb, expect in (("stop", "stopped"), ("start", "started")):
            old = self.leader()
            call = threading.Thread(target=lambda: self._quiet(verb), daemon=True)
            call.start()
            time.sleep(0.3)
            self.kill(f"orchestrator-{old}")
            wait("neuer Leader", self.leader, 60)
            call.join(timeout=100)
            self.restart_member(old)
            try:
                self.settle(f"Führungswechsel während {verb}", expect, timeout=60)
            except DrillError:
                # Ein abgebrochener Aufruf darf scheitern, aber nicht hängen: erneut ausführen muss genügen.
                if self.workflow()["status"] in TRANSITIONAL:
                    raise
                log(f"  {verb} wird wiederholt ({self.workflow()['status']})")
                self.action(verb)
                self.settle(f"Führungswechsel während {verb} (wiederholt)", expect)
            self.check_operations()

    def check_operations(self):
        """Kap. 156: jeder Vorgang ist eindeutig abgeschlossen, mit Schritten und – wenn nicht gelungen – Ursache."""
        def finished():
            ops = self.api(self.leader(), "GET", f"/api/v1/workflows/{self.wf}/operations")
            return ops if ops and all(o["state"] != "running" for o in ops) else None

        ops = wait("alle Vorgänge abgeschlossen", finished, 60)
        for o in ops:
            if o["state"] != "done" and not o.get("error"):
                raise DrillError(f"Vorgang ohne Ursache: {o}")
        log(f"  Vorgang {ops[0]['kind']}: {ops[0]['state']} {ops[0].get('error', '')}")

    def _quiet(self, verb):
        try:
            self.action(verb)
        except Exception as e:  # noqa: BLE001
            log(f"  {verb} abgebrochen: {e}")

    def step_role_missing(self):
        """Kap. 156: fehlt eine Instanz, kommt ein Alarm; ohne Erlaubnis wird nichts neu gestartet."""
        if self.workflow()["status"] != "started":
            self.action("start")
            self.settle("Start", "started")
        gone = next(iter(self.workflow()["runtime"].values()))["instanceId"]
        self.api(self.follower(), "DELETE", f"/api/v1/instances/{gone}", timeout=30)

        wait("Alarm role-missing", lambda: any(a.get("kind") == "role-missing" for _, a in Hook.alerts), 100)
        time.sleep(10)
        wf = self.workflow()
        if gone not in [rt.get("instanceId") for rt in wf["runtime"].values()] or not wf.get("missingRoles"):
            raise DrillError(f"ohne Erlaubnis geheilt: {wf['runtime']}")
        # Ausgangslage für die folgenden Schritte: alle Rollen laufen.
        self.action("stop")
        self.settle("Stopp", "stopped")
        self.action("start")
        self.settle("Start", "started")

    def step_host_lost(self):
        since = time.time()
        rt = self.workflow()["runtime"]["quelle"]
        label = next(k for k, v in self.hosts.items() if v == rt["hostId"])
        procs = self.node_processes().get(rt["instanceId"], [])
        self.kill(label)  # der Rechner ist weg: Agent und seine Nodes
        for pid, _ in procs:
            os.kill(pid, signal.SIGKILL)
        self.expect_metric("Host verloren", 'omp_hosts{state="offline"}', timeout=60)
        self.expect_alert(since, "Host verloren", "host-offline", "host-lost", "failover", "failover-failed", timeout=90)
        self.settle("Host verloren", maintenance=rt["hostId"], timeout=120)
        self.start_agent(label)
        self.settle("Host zurück", timeout=60)

    def dump(self):
        """Stand der Anlage beim Fehler: Workflow, Instanzen, Node-Prozesse mit ihrem Elternprozess."""
        state = {}
        try:
            n = self.alive()[0]
            state["workflow"] = self.api(n, "GET", f"/api/v1/workflows/{self.wf}")
            state["instances"] = self.api(n, "GET", "/api/v1/instances")
        except Exception as e:  # noqa: BLE001
            state["error"] = str(e)
        names = {p.pid: name for name, p in self.procs.items()}
        state["nodes"] = []
        for iid, ps in self.node_processes().items():
            for pid, label in ps:
                with open(f"/proc/{pid}/stat") as f:
                    parent = int(f.read().rsplit(")", 1)[1].split()[1])
                state["nodes"].append({"instance": iid, "pid": pid, "label": label, "parent": names.get(parent, parent)})
        with open(os.path.join(self.logs, "state.json"), "w") as f:
            json.dump(state, f, indent=1)

    def step_local_agent(self):
        """Kap. 157: führt der Agent dieses Rechners die lokalen Instanzen aus, überstehen sie einen Neustart."""
        label, host_id = next(iter(self.hosts.items()))
        self.extra_env = {"OMP_LOCAL_AGENT_HOST": label}
        for n in list(self.alive()):
            self.kill(f"orchestrator-{n}", signal.SIGTERM)
            self.restart_member(n)
        inst = self.api(self.leader(), "POST", "/api/v1/instances", {"type": "drill-node", "hostId": ""}, timeout=60)
        if inst.get("hostId") or inst.get("delegate") != host_id:
            raise DrillError(f"nicht als lokal über den Agenten geführt: {inst}")

        def process():
            return self.node_processes().get(inst["id"], [])

        pid = wait("Node-Prozess", process, 30)[0][0]
        with open(f"/proc/{pid}/stat") as f:
            parent = int(f.read().rsplit(")", 1)[1].split()[1])
        if parent != self.procs[label].pid:
            raise DrillError(f"Node ist kein Kind des Agenten ({parent})")
        for n in list(self.alive()):
            self.kill(f"orchestrator-{n}", signal.SIGTERM)
            self.restart_member(n)
        time.sleep(15)  # länger als der erste Abgleich mit dem Agenten
        if [p for p, _ in process()] != [pid]:
            raise DrillError(f"Prozess nach Neustart des Orchestrators geändert: {process()}")
        self.api(self.leader(), "DELETE", f"/api/v1/instances/{inst['id']}", timeout=30)
        wait("Instanz beendet", lambda: not process(), 30)

    # --- Ablauf -----------------------------------------------------------------

    def run(self, only):
        hook = http.server.ThreadingHTTPServer(("127.0.0.1", HOOK_PORT), Hook)
        threading.Thread(target=hook.serve_forever, daemon=True).start()
        self.start_services()
        self.setup()
        steps = ["start_via_follower", "api_description", "leader_killed", "leader_paused", "bus_cut", "maintenance",
                 "leader_change_during_start_and_stop", "role_missing", "host_lost", "database_switched", "local_agent"]
        failed = []
        for name in steps:
            if only and name != "start_via_follower" and name not in only:
                continue
            log(f"== {name}")
            try:
                getattr(self, "step_" + name)()
            except Exception as e:  # noqa: BLE001
                log(f"FEHLER in {name}: {e}")
                failed.append(name)
                self.dump()
                break  # danach ist der Zustand der Anlage unbestimmt
        hook.shutdown()
        with open(os.path.join(self.logs, "alerts.json"), "w") as f:
            json.dump(Hook.alerts, f, indent=1)
        return failed


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--work", default=os.path.join(ROOT, ".run", "cluster-drill"))
    ap.add_argument("--keep", action="store_true", help="Arbeitsverzeichnis auch bei Erfolg behalten")
    ap.add_argument("--no-build", action="store_true", help="vorhandene Programme im Arbeitsverzeichnis verwenden")
    ap.add_argument("--only", default="", help="nur diese Schritte (Kommaliste); der Start läuft immer")
    args = ap.parse_args()
    work = os.path.abspath(args.work)
    if not RUNTIME:
        sys.exit("weder podman noch docker gefunden")
    os.makedirs(work, exist_ok=True)
    for entry in os.listdir(work):
        if not (args.no_build and entry == "bin"):
            p = os.path.join(work, entry)
            shutil.rmtree(p) if os.path.isdir(p) else os.remove(p)
    drill = Drill(work)
    os.makedirs(drill.logs, exist_ok=True)
    signal.signal(signal.SIGTERM, lambda *a: sys.exit(1))
    began = time.time()
    failed = ["Aufbau"]
    try:
        if not args.no_build:
            drill.build()
        failed = drill.run(set(filter(None, args.only.split(","))))
    except Exception as e:  # noqa: BLE001
        log(f"FEHLER: {e}")
    finally:
        drill.cleanup()
    log(f"Dauer {time.time() - began:.0f} s")
    if failed:
        log(f"DURCHGEFALLEN: {', '.join(failed)} — Protokolle in {drill.logs}")
        sys.exit(1)
    log("BESTANDEN")
    if not args.keep:
        shutil.rmtree(os.path.join(work, "logs"), ignore_errors=True)


if __name__ == "__main__":
    main()
