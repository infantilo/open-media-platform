#!/usr/bin/env python3
"""Probe für die Zulieferung (docs/contracts/CONTRACT-SCHEDULE-FEED.md), nur Standardbibliothek.

  OMP_TOKEN=ompsv_… python3 probe.py <basis-url> <kanal-id> send [vorlauf-sekunden]
  … replace <blockKey> <dauer-ms>      Werbeblock durch ein Event ersetzen
  … revert <blockKey>                  Standard wiederherstellen
  … status | withdraw

Die Probe legt nur den eigenen Abschnitt "probe" an und entfernt ihn mit withdraw wieder.
"""
import datetime as dt
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request


def call(method, url, body=None):
    req = urllib.request.Request(url, method=method, data=json.dumps(body).encode() if body else None,
                                 headers={"Authorization": "Bearer " + os.environ["OMP_TOKEN"], "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=20) as res:
            return res.status, json.load(res)
    except urllib.error.HTTPError as e:
        return e.code, json.load(e)


def playlist(lead_s):
    start = (dt.datetime.now(dt.timezone.utc) + dt.timedelta(seconds=lead_s)).strftime("%Y-%m-%dT%H:%M:%SZ")

    def clip(key, title, media, ms, **more):
        return {"externalKey": key, "type": "clip", "title": title, "mediaId": media, "durationMs": ms, **more}

    return {"schema": "omp-feed/1", "source": "probe", "revision": int(time.time()), "startAt": start,
            "events": [clip("probe-show", "Probe Magazin", "PROBE-SHOW", 60000),
                       clip("probe-ad/1", "Standardspot 1", "PROBE-A", 30000, blockKey="probe-ad"),
                       clip("probe-ad/2", "Standardspot 2", "PROBE-B", 30000, blockKey="probe-ad"),
                       clip("probe-trailer", "Probe Trailer", "PROBE-T", 10000, replaceable=True)],
            "blocks": [{"blockKey": "probe-ad", "kind": "commercial", "replaceable": True}]}


def main(argv):
    if len(argv) < 3:
        print(__doc__)
        return 2
    base = f"{argv[0].rstrip('/')}/api/v1/playout/channels/{argv[1]}/feed"
    cmd, args = argv[2], argv[3:]
    if cmd == "send":
        answer = call("PUT", base + "/parts/probe", playlist(int(args[0]) if args else 3600))
    elif cmd == "replace":
        key, ms = args[0], int(args[1])
        answer = call("PUT", f"{base}/blocks/{urllib.parse.quote(key, safe='')}/replacement",
                      {"replacementId": "probe-r", "revision": int(time.time()),
                       "events": [{"externalKey": "probe-r/1", "type": "clip", "title": "Ersatzspot", "mediaId": "PROBE-R", "durationMs": ms}]})
    elif cmd == "revert":
        answer = call("DELETE", f"{base}/blocks/{urllib.parse.quote(args[0], safe='')}/replacement")
    elif cmd == "status":
        print(*call("GET", base + "/parts"))
        answer = call("GET", base + "/blocks")
    elif cmd == "withdraw":
        answer = call("DELETE", base + "/parts/probe")
    else:
        print(__doc__)
        return 2
    print(answer[0], json.dumps(answer[1], ensure_ascii=False))
    return 0 if answer[0] < 300 else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
