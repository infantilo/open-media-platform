#!/bin/sh
# PTP-Simulator mit Gegenstelle in einem eigenen Netzwerk-Namespace (ohne root/sudo; Ports 319/320 sind dort frei).
# Aufruf: tools/ptp-sim/run.sh "<Szenario>" [Sekunden]      Beispiel: run.sh "10:step=5ms;20:gm=00aabbccddeeff01" 40
# Der Namespace ist nur ein Loopback: er stört weder das Netz noch laufende OMP-Nodes.
set -eu
dir=$(cd "$(dirname "$0")" && pwd)
scen=${1:-}
secs=${2:-30}
exec unshare -rn sh -c '
  ip link set lo up; ip link set lo multicast on; ip route add 224.0.0.0/4 dev lo 2>/dev/null || true
  python3 "$0/ptp_sim.py" --scenario "$1" &
  sim=$!
  sleep 1
  python3 "$0/ptp_check.py" "$2"; rc=$?
  kill $sim 2>/dev/null; exit $rc
' "$dir" "$scen" "$secs"
