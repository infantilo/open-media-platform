#!/usr/bin/env bash
# Hebt fs.inotify.max_user_instances dauerhaft an. Jeder MXL-Kontext eines Node belegt eine Instanz, alle Prozesse und
# Container eines Benutzers teilen sich das Kontingent; mit der Kernel-Vorgabe 128 starten ab einigen Dutzend Nodes keine
# weiteren (nur allgemeine Fehlermeldung von MXL). Ein bereits ausreichender Wert bleibt. Braucht sudo.
# OMP_SYSCTL_DIR / OMP_INOTIFY_FILE: nur für Tests.
#   inotify-limit.sh          einrichten
#   inotify-limit.sh --check  nur prüfen (Ausgang 0 = ausreichend oder nicht feststellbar, 1 = zu klein)
set -euo pipefail
WANT=1024
NEED=512
DIR="${OMP_SYSCTL_DIR:-/etc/sysctl.d}"
FILE="${OMP_INOTIFY_FILE:-/proc/sys/fs/inotify/max_user_instances}"
cur=""; [ -r "$FILE" ] && cur="$(cat "$FILE")"
if [ "${1:-}" = "--check" ]; then [ -z "$cur" ] || [ "$cur" -ge "$NEED" ]; exit; fi
if [ -n "$cur" ] && [ "$cur" -ge "$NEED" ]; then echo "fs.inotify.max_user_instances = $cur: ausreichend / sufficient"; exit 0; fi
SUDO=sudo; [ -w "$DIR" ] && SUDO=""
printf '# OpenMediaPlatform: eine inotify-Instanz je MXL-Kontext\nfs.inotify.max_user_instances = %s\n' "$WANT" | $SUDO tee "$DIR/90-omp-inotify.conf" >/dev/null
if [ -z "${OMP_SYSCTL_DIR:-}" ]; then $SUDO sysctl -q -p "$DIR/90-omp-inotify.conf"; fi
echo "fs.inotify.max_user_instances = $WANT ($DIR/90-omp-inotify.conf)"
