#!/usr/bin/env bash
# LÄUFT IM ROCKY-BUILD-CONTAINER: installiert die Laufzeit-Pakete und prüft jedes Element aus required-gst-elements.txt.
# Bricht vor dem langen Build ab, wenn im späteren Paket etwas fehlen würde.   check-gst-elements.sh VERZ_MIT_EIGENEN_RPMS
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=packages.sh
. "$HERE/packages.sh"
want="$RUNTIME_PKGS_dnf"; [ "${OMP_RPMFUSION:-0}" != 1 ] || want="$want $RUNTIME_PKGS_dnf_rpmfusion"
# shellcheck disable=SC2086
dnf -y -q install --setopt=install_weak_deps=False --setopt=strict=0 $want "$1"/*.rpm >/dev/null
missing=""
for e in $(grep -v '^#' "$HERE/required-gst-elements.txt"); do gst-inspect-1.0 "$e" >/dev/null 2>&1 || missing="$missing $e"; done
if [ -n "$missing" ]; then
  [ "${OMP_RPMFUSION:-0}" = 1 ] || { echo "Warnung: ohne RPM Fusion fehlen:$missing" >&2; exit 0; }
  echo "FEHLER: GStreamer-Elemente fehlen:$missing" >&2; exit 1
fi
echo "    alle benötigten GStreamer-Elemente vorhanden"
