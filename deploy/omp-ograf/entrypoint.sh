#!/bin/sh
# Vorlagen liegen im Datenvolumen (/data): eigene Vorlagen überleben Neustart und Update. Mitgelieferte werden nur
# ergänzt, wenn es den Ordner noch nicht gibt — Änderungen des Betreibers werden nie überschrieben.
set -eu
dir="${OMP_OGRAF_TEMPLATES:-/data/templates}"
mkdir -p "$dir"
# Bewusst OHNE -a/--preserve: unter SELinux würde das private Etikett dieses Containers mitkopiert und der nächste
# Container dürfte die Vorlagen nicht lesen. Erst vollständig kopieren, dann umbenennen (Abbruch hinterlässt nichts Halbes).
for t in /opt/ograf-templates/*; do
  [ -e "$t" ] || continue
  dst="$dir/$(basename "$t")"
  [ ! -e "$dst" ] || continue
  rm -rf "$dir/.seeding"
  cp -R "$t" "$dir/.seeding"
  mv "$dir/.seeding" "$dst"
done
exec /opt/omp/omp-ograf "$@"
