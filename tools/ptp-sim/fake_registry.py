#!/usr/bin/env python3
"""Minimale IS-04-Registry für Tests im Namespace (kein Orchestrator erreichbar): nimmt Registrierungen und Herzschläge an und
liefert auf `GET /x-nmos/query/v1.3/senders/<id>` einen Sender mit dem Flow aus der Umgebungsvariable FLOW."""
import json, os, sys
from http.server import BaseHTTPRequestHandler, HTTPServer

FLOW = os.environ.get("FLOW", "")


class H(BaseHTTPRequestHandler):
    def _send(self, code, obj):
        body = json.dumps(obj).encode()
        self.send_response(code); self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(body))); self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        n = int(self.headers.get("Content-Length", 0)); self.rfile.read(n)
        self._send(201 if "resource" in self.path else 200, {})

    def do_GET(self):
        if "/senders/" in self.path:
            sid = self.path.rsplit("/", 1)[1]
            self._send(200, {"id": sid, "version": "0:0", "label": "fake", "description": "", "tags": {}, "flow_id": FLOW,
                             "transport": "urn:x-nmos:transport:mxl", "device_id": "dev", "manifest_href": None,
                             "interface_bindings": [], "subscription": {"receiver_id": None, "active": True}})
        else:
            self._send(200, [])

    def log_message(self, *a):
        pass


HTTPServer(("127.0.0.1", 8010), H).serve_forever()
