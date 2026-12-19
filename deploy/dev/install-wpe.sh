#!/usr/bin/env bash
# Installiert das GStreamer-WPE-WebKit-Plugin (`wpesrc`) für omp-ograf
# (K5-Teil-1, Variante A — Go-Entscheidung K5-Teil-0, docs/decisions.md
# 2026-07-15: Paketierung war entgegen der ursprünglichen Sorge in
# docs/END-GOAL-FEATURES.md §5.3 kein Problem, nur nicht vorinstalliert).
# Idempotent (apt install auf ein bereits installiertes Paket ist ein
# No-Op).
set -euo pipefail

sudo apt-get update
# Neuere Distributionen (z. B. Ubuntu 24.04/26.04) liefern kein WPE mehr: verständlich abbrechen statt „Unable to locate package“.
if ! apt-cache show gstreamer1.0-wpe >/dev/null 2>&1; then
  cat >&2 <<'MSG'
Diese Distribution liefert gstreamer1.0-wpe nicht. Der Grafik-Node läuft hier nur als Container-Paket:
  (cd nodes && cargo build --release -p omp-ograf)
  sh deploy/container/build.sh omp-ograf
  OMP_IMPORT_TYPE=omp-ograf-pkg sh deploy/container/import.sh omp-ograf
MSG
  exit 1
fi
sudo apt-get install -y gstreamer1.0-wpe libwpebackend-fdo-1.0-1

gst-inspect-1.0 wpesrc > /dev/null
echo "wpesrc registriert."
