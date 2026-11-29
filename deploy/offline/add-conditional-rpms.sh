#!/usr/bin/env bash
# LÄUFT AUF DEM rpm-BUILD-SYSTEM: lädt bedingte Abhängigkeiten nach ("(passt-selinux = … if selinux-policy-targeted)").
# dnf download zieht sie nur, wenn die Bedingung auf dem BUILD-System erfüllt ist (der Container hat keine SELinux-Richtlinie,
# eine Standardinstallation schon). Deshalb: alle bedingten Namen aller Pakete im Verzeichnis nachladen, bis nichts Neues kommt.
#   add-conditional-rpms.sh VERZEICHNIS ARCH
set -euo pipefail
DIR="${1:?Verzeichnis}"; ARCH="${2:-$(uname -m)}"; seen=" "
for round in 1 2 3 4 5; do
  names="$(rpm -qp --requires "$DIR"/*.rpm 2>/dev/null | grep -E '^\(.* if ' | sed -E 's/ if .*//; s/^\(+//' | awk '{print $1}' | sort -u || true)"
  new=""
  for n in $names; do case "$seen" in *" $n "*) ;; *) seen="$seen$n "; new="$new $n" ;; esac; done
  [ -n "$new" ] || break
  for n in $new; do
    dnf -q download --resolve --alldeps --destdir "$DIR" --arch "$ARCH,noarch" "$n" >/dev/null 2>&1 || echo "    (bedingte Abhängigkeit $n nicht ladbar — übersprungen)" >&2
  done
done
