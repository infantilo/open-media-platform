#!/usr/bin/env bash
# Erlaubt große UDP-Empfangspuffer für ST 2110 / AES67 (net.core.rmem_max, dauerhaft). Ein bereits größerer Wert bleibt.
# Braucht sudo. OMP_SYSCTL_DIR / OMP_RMEM_FILE: nur für Tests.
#   rtp-buffers.sh          einrichten
#   rtp-buffers.sh --check  nur prüfen (Ausgang 0 = ausreichend oder nicht feststellbar, 1 = zu klein)
set -euo pipefail
WANT=33554432
NEED=16777216   # entspricht DEFAULT_RCVBUF in nodes/omp-mediaio/src/kbypass.rs
DIR="${OMP_SYSCTL_DIR:-/etc/sysctl.d}"
FILE="${OMP_RMEM_FILE:-/proc/sys/net/core/rmem_max}"
cur=""; [ -r "$FILE" ] && cur="$(cat "$FILE")"
enough() { [ -z "$cur" ] || [ "$cur" -ge "$NEED" ]; }
if [ "${1:-}" = "--check" ]; then enough; exit; fi
if [ -n "$cur" ] && [ "$cur" -ge "$NEED" ]; then echo "net.core.rmem_max = $cur: ausreichend / sufficient"; exit 0; fi
SUDO=sudo; [ -w "$DIR" ] && SUDO=""
printf '# OpenMediaPlatform: UDP-Empfangspuffer fuer ST 2110 / AES67\nnet.core.rmem_max = %s\n' "$WANT" | $SUDO tee "$DIR/90-omp-rtp.conf" >/dev/null
if [ -z "${OMP_SYSCTL_DIR:-}" ]; then $SUDO sysctl -q -p "$DIR/90-omp-rtp.conf"; fi
echo "net.core.rmem_max = $WANT ($DIR/90-omp-rtp.conf)"
