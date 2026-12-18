#!/bin/sh
# Prüft, ob die RTP-Zeitstempel des 2110-Gateways (Ausgang) an die PTP-Zeit gebunden sind: Quelle → Gateway → RTP im Namespace,
# Master = Simulator. Aufruf (mit gesetztem Pfad zu libmxl: `. deploy/dev/mxl.env`):
#   tools/ptp-sim/rtp-ts-test.sh "<Szenario>" [Sekunden]
set -eu
dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$dir/../.." && pwd)
exec unshare -rn sh -c '
  ip link set lo up; ip link set lo multicast on; ip route add 224.0.0.0/4 dev lo 2>/dev/null || true
  D=$(mktemp -d); trap "kill 0" EXIT
  python3 "$0/ptp_sim.py" --scenario "$1" >"$D/sim.log" 2>&1 &
  OMP_REGISTRY_URL=http://127.0.0.1:8010 OMP_MXL_DOMAIN=$D OMP_PORT=9320 "$2/nodes/target/release/omp-source" >"$D/src.log" 2>&1 &
  sleep 6
  FLOW=$(grep -l "video" "$D"/*.mxl-flow/flow_def.json 2>/dev/null | head -1 | xargs -r dirname | xargs -r basename | sed "s/.mxl-flow//")
  echo "[test] Video-Flow: ${FLOW:-?}"
  FLOW=$FLOW python3 "$0/fake_registry.py" &
  sleep 1
  OMP_PTP_DOMAIN=0 OMP_MXL_DOMAIN=$D OMP_PORT=9400 OMP_2110_GATEWAY_WIDTH=${W:-480} OMP_2110_GATEWAY_HEIGHT=${H:-270} OMP_2110_GATEWAY_DIRECTION=output "$2/nodes/target/release/omp-2110-gateway" >"$D/gw.log" 2>&1 &
  sleep 10
  for RID in $(curl -s localhost:9400/x-nmos/connection/v1.1/single/receivers/ | python3 -c "import sys,json;print(*[r.strip(\"/\") for r in json.load(sys.stdin)])"); do
    echo "[test] Empfänger $RID:"
    curl -s -X PATCH localhost:9400/x-nmos/connection/v1.1/single/receivers/$RID/staged -H "Content-Type: application/json" \
      -d "{\"sender_id\":\"fake-sender\",\"master_enable\":true,\"activation\":{\"mode\":\"activate_immediate\"}}" | head -c 160; echo
  done
  sleep 3
  python3 "$0/rtp_probe.py" "$3"
  echo "--- Simulator:"; cat "$D/sim.log"; echo "--- Gateway:"; grep -v "registration failed" "$D/gw.log" | head -20 | cut -c1-200; echo "--- Quelle:"; grep -v "registration failed" "$D/src.log" | head -8 | cut -c1-160
' "$dir" "${1:-}" "$root" "${2:-30}"
